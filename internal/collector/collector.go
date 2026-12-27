// Package collector schedules and runs the collection of weather: one job
// per location, provider instance and capability (per country for
// warnings), plus backfills of past data.
//
// Jobs follow the catalog: Plan derives the wanted jobs from the locations
// and the usable provider instances and brings the collection_jobs table in
// line. Each job runs at its interval, with jitter so providers are not hit
// on the hour; failures back off exponentially up to the interval, and a
// provider's Retry-After is honoured.
package collector

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/aurimasniekis/go-x/sqlitedb"
	"github.com/aurimasniekis/go-x/ulid"

	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/fetch"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/settings"
	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
	"github.com/aurimasniekis/go-cirrus/internal/wxstore"
)

// Job capabilities: daily forecasts come with hourly ones and pollen with
// air quality, so they have no job of their own.
//
//nolint:gochecknoglobals // read-only list
var jobCapabilities = []provider.Capability{provider.CurrentObservation, provider.CurrentModeled, provider.HourlyForecast, provider.AirQuality,
	provider.WeatherAlerts}

const (
	sitesEvery = 24 * time.Hour
	minBackoff = time.Minute
	tick       = 5 * time.Second
)

// Result is what a successful job collected.
type Result struct {
	Location   *catalog.Location
	Provider   catalog.Provider
	Capability provider.Capability
	Records    int
	// Outcome is ok or unchanged.
	Outcome string
	// Snapshot is the stored forecast snapshot, for forecasts.
	Snapshot int64
}

// Hooks are told what collection did.
type Hooks struct {
	// Collected follows every successful job (weather events, rules).
	Collected func(ctx context.Context, r Result)
	// Alerts ingests the warnings read for a country.
	Alerts func(ctx context.Context, p catalog.Provider, country string, list []weather.Alert) (int, error)
	// Health follows a change of a provider's health.
	Health func(ctx context.Context, p catalog.Provider, before, after string, cause error)
}

// Collector runs jobs.
type Collector struct {
	st    *store.Store
	cat   *catalog.Catalog
	wx    *wxstore.Store
	log   *slog.Logger
	Hooks Hooks
	// UserAgent is the product part of the User-Agent ("cirrus/1.2.3").
	UserAgent string

	wake    chan struct{}
	mu      sync.Mutex
	running map[string]bool
	planned bool
}

// New returns a collector.
func New(st *store.Store, cat *catalog.Catalog, wx *wxstore.Store, log *slog.Logger) *Collector {
	return &Collector{st: st, cat: cat, wx: wx, log: log, wake: make(chan struct{}, 1), running: map[string]bool{}, UserAgent: "cirrus"}
}

// Wake makes the collector plan again and run what is due.
func (c *Collector) Wake() {
	c.mu.Lock()
	c.planned = false
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// Job is a scheduled collection.
type Job struct {
	ID                  string              `json:"id"`
	ProviderID          string              `json:"provider_id"`
	Provider            string              `json:"provider" doc:"Provider slug"`
	Capability          provider.Capability `json:"capability"`
	Scope               string              `json:"scope" doc:"Location ID, country:<code> or provider"`
	LocationID          string              `json:"location_id,omitempty"`
	IntervalSeconds     int                 `json:"interval_seconds"`
	NextRunAt           *time.Time          `json:"next_run_at,omitempty"`
	LastRunAt           *time.Time          `json:"last_run_at,omitempty"`
	LastSuccessAt       *time.Time          `json:"last_success_at,omitempty"`
	LastDataAt          *time.Time          `json:"last_data_at,omitempty" doc:"Time of the newest data the job stored"`
	LastOutcome         string              `json:"last_outcome,omitempty"`
	LastError           string              `json:"last_error,omitempty"`
	ConsecutiveFailures int                 `json:"consecutive_failures"`
}

type wanted struct {
	providerID string
	cap        provider.Capability
	scope      string
	locationID string
	interval   time.Duration
}

func key(providerID string, cap provider.Capability, scope string) string {
	return providerID + "|" + string(cap) + "|" + scope
}

// UserAgentFor builds the User-Agent: product, project URL and the
// operator's contact.
func UserAgentFor(product, contact string) string {
	ua := product + " (+https://github.com/aurimasniekis/go-cirrus"
	if contact != "" {
		ua += "; " + contact
	}
	return ua + ")"
}

// Plan brings the jobs in line with the catalog.
func (c *Collector) Plan(ctx context.Context) error {
	g, err := settings.Get[settings.General](ctx, c.st.Read())
	if err != nil {
		return err
	}
	c.cat.Fetch().SetUserAgent(UserAgentFor(c.UserAgent, g.Contact))
	nw, err := settings.Get[settings.Network](ctx, c.st.Read())
	if err != nil {
		return err
	}
	c.cat.Fetch().Configure(prefixes(nw.AllowedNetworks), nw.AllowHTTP)
	provs, err := c.cat.Providers(ctx)
	if err != nil {
		return err
	}
	locs, err := c.cat.Locations(ctx, catalog.LocationFilter{})
	if err != nil {
		return err
	}
	want := map[string]wanted{}
	countries := map[string]map[string]bool{} // provider → countries
	for _, p := range provs {
		if !p.Usable {
			continue
		}
		cl, err := c.cat.Client(ctx, p)
		if err != nil {
			continue
		}
		_, stations := cl.(provider.StationLister)
		_, places := cl.(provider.PlaceLister)
		if stations || places {
			want[key(p.ID, provider.WeatherStations, "provider")] = wanted{p.ID, provider.WeatherStations, "provider", "", sitesEvery}
		}
		if provider.Supports(cl, provider.NearbyReadings) && slices.ContainsFunc(locs, func(l catalog.Location) bool { return nearbyFor(l, p) }) {
			want[key(p.ID, provider.NearbyReadings, "provider")] = wanted{p.ID, provider.NearbyReadings, "provider", "",
				provider.Interval(p.Info, p.Config, provider.NearbyReadings)}
		}
		for _, cc := range p.Config.Countries {
			if countries[p.ID] == nil {
				countries[p.ID] = map[string]bool{}
			}
			countries[p.ID][cc] = true
		}
		for _, l := range locs {
			for _, cap := range jobCapabilities {
				if !l.Collects(p, cap) || !provider.Supports(cl, cap) {
					continue
				}
				if cap == provider.WeatherAlerts {
					if l.Country != "" && len(p.Config.Countries) == 0 {
						if countries[p.ID] == nil {
							countries[p.ID] = map[string]bool{}
						}
						countries[p.ID][l.Country] = true
					}
					continue
				}
				want[key(p.ID, cap, l.ID)] = wanted{p.ID, cap, l.ID, l.ID, provider.Interval(p.Info, p.Config, cap)}
			}
		}
	}
	for _, p := range provs {
		for cc := range countries[p.ID] {
			scope := "country:" + cc
			want[key(p.ID, provider.WeatherAlerts, scope)] = wanted{p.ID, provider.WeatherAlerts, scope, "", provider.Interval(p.Info, p.Config, provider.WeatherAlerts)}
		}
	}
	err = c.st.Tx(ctx, "collector.plan", func(tx *sqlitedb.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id, provider_id, capability, scope, interval_s FROM collection_jobs`)
		type have struct {
			id, key  string
			interval int
		}
		existing, err := store.Collect(rows, err, func(r *sql.Rows) (have, error) {
			var h have
			var pid, cap, scope string
			err := r.Scan(&h.id, &pid, &cap, &scope, &h.interval)
			h.key = key(pid, provider.Capability(cap), scope)
			return h, err
		})
		if err != nil {
			return err
		}
		now := time.Now()
		seen := map[string]bool{}
		for _, h := range existing {
			w, ok := want[h.key]
			if !ok {
				if _, err := tx.ExecContext(ctx, `DELETE FROM collection_jobs WHERE id = ?`, h.id); err != nil {
					return err
				}
				continue
			}
			seen[h.key] = true
			if s := int(w.interval.Seconds()); s != h.interval {
				if _, err := tx.ExecContext(ctx, `UPDATE collection_jobs SET interval_s = ?, next_run_at = MIN(next_run_at, ?) WHERE id = ?`,
					s, now.Add(w.interval).UnixMilli(), h.id); err != nil {
					return err
				}
			}
		}
		for k, w := range want {
			if seen[k] {
				continue
			}
			id, err := ulid.NewPrefixed("job")
			if err != nil {
				return err
			}
			// New jobs start soon, spread over a few seconds.
			first := now.Add(time.Duration(rand.IntN(5000)) * time.Millisecond) //nolint:gosec // scheduling jitter, not security-sensitive
			if _, err := tx.ExecContext(ctx, `INSERT INTO collection_jobs (id, provider_id, capability, scope, location_id, interval_s, next_run_at, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, id, w.providerID, string(w.cap), w.scope, w.locationID, int(w.interval.Seconds()), first.UnixMilli(),
				now.UnixMilli()); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return c.planBackfills(ctx, provs, locs)
}

// planBackfills starts the initial backfill of new locations.
func (c *Collector) planBackfills(ctx context.Context, provs []catalog.Provider, locs []catalog.Location) error {
	col, err := settings.Get[settings.Collection](ctx, c.st.Read())
	if err != nil || col.InitialBackfillDays == 0 {
		return err
	}
	for _, l := range locs {
		if l.Kind != catalog.KindSaved || !l.Collect {
			continue
		}
		for _, p := range provs {
			if !l.Collects(p, provider.HistoricalObservations) {
				continue
			}
			var n int
			if err := c.st.Read().QueryRowContext(ctx, `SELECT COUNT(*) FROM backfills WHERE location_id = ? AND provider_id = ?`, l.ID, p.ID).Scan(&n); err != nil {
				return err
			}
			if n > 0 {
				continue
			}
			to := weather.LocalDate(time.Now(), l.Zone())
			from := weather.LocalDate(time.Now().AddDate(0, 0, -col.InitialBackfillDays), l.Zone())
			if _, err := c.StartBackfill(ctx, l, p, provider.HistoricalObservations, from, to); err != nil {
				c.log.Warn("initial backfill not started", "location", l.Slug, "provider", p.Slug, "error", err)
			}
		}
	}
	return nil
}

// Jobs lists jobs, of one location when locationID is set.
func (c *Collector) Jobs(ctx context.Context, locationID string) ([]Job, error) {
	q := `SELECT j.id, j.provider_id, p.slug, j.capability, j.scope, j.location_id, j.interval_s, j.next_run_at, j.last_run_at, j.last_success_at,
		j.last_data_at, j.last_outcome, j.last_error, j.consecutive_failures FROM collection_jobs j JOIN providers p ON p.id = j.provider_id`
	var args []any
	if locationID != "" {
		q += ` WHERE j.location_id = ?`
		args = append(args, locationID)
	}
	rows, err := c.st.Read().QueryContext(ctx, q+` ORDER BY p.slug, j.capability, j.scope`, args...)
	return store.Collect(rows, err, scanJob)
}

func scanJob(r *sql.Rows) (Job, error) {
	var j Job
	var cap string
	var next, last, success, data int64
	err := r.Scan(&j.ID, &j.ProviderID, &j.Provider, &cap, &j.Scope, &j.LocationID, &j.IntervalSeconds, &next, &last, &success, &data,
		&j.LastOutcome, &j.LastError, &j.ConsecutiveFailures)
	j.Capability = provider.Capability(cap)
	j.NextRunAt, j.LastRunAt, j.LastSuccessAt, j.LastDataAt = tp(next), tp(last), tp(success), tp(data)
	return j, err
}

func tp(ms int64) *time.Time {
	if ms == 0 {
		return nil
	}
	t := time.UnixMilli(ms).UTC()
	return &t
}

// RunNow makes the jobs of a location (or of a provider, or all) due now. The
// caller asks for that; running them is the collector's own work.
func (c *Collector) RunNow(ctx context.Context, locationID, providerID string) (int, error) {
	q := `UPDATE collection_jobs SET next_run_at = 0 WHERE capability != 'weather_stations'`
	var args []any
	if locationID != "" {
		q += ` AND location_id = ?`
		args = append(args, locationID)
	}
	if providerID != "" {
		q += ` AND provider_id = ?`
		args = append(args, providerID)
	}
	n, err := c.st.Exec(ctx, "job.run", q, args...)
	if err != nil {
		return 0, err
	}
	select {
	case c.wake <- struct{}{}:
	default:
	}
	return int(n), nil
}

// Run plans and runs jobs until ctx ends.
func (c *Collector) Run(ctx context.Context) {
	t := time.NewTicker(tick)
	defer t.Stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		c.mu.Lock()
		planned := c.planned
		c.planned = true
		c.mu.Unlock()
		if !planned {
			if err := c.Plan(ctx); err != nil && ctx.Err() == nil {
				c.log.Error("planning collection failed", "error", err)
			}
		}
		c.round(ctx, &wg)
		c.backfillRound(ctx, &wg)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-c.wake:
		}
	}
}

// RunDue runs every due job and waits (tests and the CLI).
func (c *Collector) RunDue(ctx context.Context) error {
	if err := c.Plan(ctx); err != nil {
		return err
	}
	for range 50 {
		var wg sync.WaitGroup
		if c.round(ctx, &wg) == 0 {
			return nil
		}
		wg.Wait()
	}
	return nil
}

// round starts due jobs, up to the concurrency, and reports how many.
func (c *Collector) round(ctx context.Context, wg *sync.WaitGroup) int {
	col, err := settings.Get[settings.Collection](ctx, c.st.Read())
	if err != nil {
		return 0
	}
	rows, err := c.st.Read().QueryContext(ctx, `SELECT j.id, j.provider_id, p.slug, j.capability, j.scope, j.location_id, j.interval_s, j.next_run_at,
		j.last_run_at, j.last_success_at, j.last_data_at, j.last_outcome, j.last_error, j.consecutive_failures
		FROM collection_jobs j JOIN providers p ON p.id = j.provider_id WHERE j.next_run_at <= ? ORDER BY j.next_run_at LIMIT 200`, time.Now().UnixMilli())
	due, err := store.Collect(rows, err, scanJob)
	if err != nil {
		if ctx.Err() == nil {
			c.log.Error("reading due jobs failed", "error", err)
		}
		return 0
	}
	started := 0
	for _, j := range due {
		c.mu.Lock()
		if c.running[j.ID] || len(c.running) >= col.Concurrency {
			c.mu.Unlock()
			continue
		}
		c.running[j.ID] = true
		c.mu.Unlock()
		started++
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				c.mu.Lock()
				delete(c.running, j.ID)
				c.mu.Unlock()
				// A free slot may start a job that waited.
				select {
				case c.wake <- struct{}{}:
				default:
				}
			}()
			c.runJob(ctx, j)
		}()
	}
	return started
}

func (c *Collector) runJob(ctx context.Context, j Job) {
	start := time.Now()
	p, err := c.cat.Provider(ctx, j.ProviderID)
	if err != nil {
		return
	}
	res, err := c.execute(ctx, j, p)
	outcome := "ok"
	status := 0
	switch {
	case err == nil:
		outcome = res.Outcome
	case errors.Is(err, fetch.ErrRateLimited):
		outcome, status = "rate_limited", 429
	case errors.Is(err, catalog.ErrUnusable):
		outcome = "skipped"
	default:
		outcome = "error"
		status = fetch.StatusOf(err)
	}
	interval := time.Duration(j.IntervalSeconds) * time.Second
	next := start.Add(interval + jitter(interval))
	failures := 0
	errMsg := ""
	if err != nil && outcome != "skipped" {
		failures = j.ConsecutiveFailures + 1
		errMsg = err.Error()
		backoff := minBackoff << min(failures-1, 10)
		var fe *fetch.Error
		if errors.As(err, &fe) && fe.RetryAfter > backoff {
			backoff = fe.RetryAfter
		}
		if backoff < interval {
			next = start.Add(backoff)
		}
		c.log.Warn("collection failed", "provider", p.Slug, "capability", j.Capability, "scope", scopeLabel(j), "error", err, "failures", failures)
	}
	dataAt := int64(0)
	if res.dataAt.After(time.Time{}) {
		dataAt = res.dataAt.UnixMilli()
	}
	_ = c.st.Tx(ctx, "collector.attempt", func(tx *sqlitedb.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO collection_attempts (job_id, started_at, duration_ms, outcome, status, records, error)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, j.ID, start.UnixMilli(), time.Since(start).Milliseconds(), outcome, status, res.Records, truncate(errMsg, 500)); err != nil {
			return err
		}
		q := `UPDATE collection_jobs SET next_run_at = ?, last_run_at = ?, last_outcome = ?, last_error = ?, consecutive_failures = ?`
		args := []any{next.UnixMilli(), start.UnixMilli(), outcome, truncate(errMsg, 500), failures}
		if err == nil {
			q += `, last_success_at = ?`
			args = append(args, start.UnixMilli())
			if dataAt > 0 {
				q += `, last_data_at = MAX(last_data_at, ?)`
				args = append(args, dataAt)
			}
		}
		_, err := tx.ExecContext(ctx, q+` WHERE id = ?`, append(args, j.ID)...)
		return err
	})
	if outcome == "skipped" || errors.Is(err, context.Canceled) {
		return
	}
	// Errors of our own (a missing binding) say nothing about the provider.
	if err == nil || fetch.StatusOf(err) != 0 || isFetchError(err) {
		before, after, herr := c.cat.RecordHealth(ctx, p.ID, err)
		if herr == nil && before != after && c.Hooks.Health != nil {
			c.Hooks.Health(ctx, p, before, after, err)
		}
	}
	if err == nil && c.Hooks.Collected != nil {
		c.Hooks.Collected(ctx, res.Result)
	}
}

func isFetchError(err error) bool {
	var fe *fetch.Error
	return errors.As(err, &fe)
}

func scopeLabel(j Job) string {
	if j.LocationID != "" {
		return "location " + j.LocationID
	}
	return j.Scope
}

func jitter(interval time.Duration) time.Duration {
	span := interval / 10
	if span <= 0 {
		return 0
	}
	return time.Duration(rand.Int64N(int64(span))) //nolint:gosec // scheduling jitter, not security-sensitive
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

type outcome struct {
	Result
	dataAt time.Time
}

func (c *Collector) execute(ctx context.Context, j Job, p catalog.Provider) (outcome, error) {
	out := outcome{Result: Result{Provider: p, Capability: j.Capability, Outcome: "ok"}}
	cl, err := c.cat.Client(ctx, p)
	if err != nil {
		return out, err
	}
	now := time.Now()
	switch j.Capability {
	case provider.WeatherStations:
		n, err := c.cat.RefreshSites(ctx, p)
		if err != nil {
			return out, err
		}
		out.Records = n
		locs, err := c.cat.Locations(ctx, catalog.LocationFilter{})
		if err != nil {
			return out, err
		}
		for _, l := range locs {
			if err := c.cat.AutoBind(ctx, l.ID); err != nil {
				return out, err
			}
		}
		c.Wake()
		return out, nil
	case provider.NearbyReadings:
		return c.nearby(ctx, cl, p, out, now)
	case provider.WeatherAlerts:
		cc := strings.TrimPrefix(j.Scope, "country:")
		r, ok := cl.(provider.AlertReader)
		if !ok {
			return out, fmt.Errorf("%s cannot read warnings", p.Slug)
		}
		list, err := r.Alerts(ctx, cc)
		if err != nil {
			return out, err
		}
		out.Records = len(list)
		if c.Hooks.Alerts != nil {
			if _, err := c.Hooks.Alerts(ctx, p, cc, list); err != nil {
				return out, err
			}
		}
		out.dataAt = now
		return out, nil
	}
	l, err := c.cat.Location(ctx, j.LocationID)
	if err != nil {
		return out, err
	}
	out.Location = &l
	t := l.Target(p.ID)
	switch j.Capability {
	case provider.CurrentObservation, provider.CurrentModeled:
		var obs []weather.Observation
		if rr, ok := cl.(provider.RecentReader); ok && j.Capability == provider.CurrentObservation {
			obs, err = rr.Recent(ctx, t)
		} else if cr, ok := cl.(provider.CurrentReader); ok {
			var o weather.Observation
			if o, err = cr.Current(ctx, t); err == nil {
				obs = []weather.Observation{o}
			}
		}
		if err != nil {
			return out, err
		}
		r, err := c.wx.PutObservations(ctx, l.ID, p.ID, obs, now)
		if err != nil {
			return out, err
		}
		out.Records = r.Inserted + r.Revised
		if out.Records == 0 {
			out.Outcome = "unchanged"
		}
		dates := map[string]bool{}
		for _, o := range obs {
			if o.Time.After(out.dataAt) {
				out.dataAt = o.Time
			}
			if o.Classification == weather.Observed {
				dates[weather.LocalDate(o.Time.Add(-time.Second), l.Zone())] = true
			}
		}
		if len(dates) > 0 {
			ds := make([]string, 0, len(dates))
			for d := range dates {
				ds = append(ds, d)
			}
			slices.Sort(ds)
			if _, err := c.wx.Summarize(ctx, l.ID, p.ID, ds, l.Latitude, l.Longitude, l.Zone()); err != nil {
				return out, err
			}
		}
	case provider.HourlyForecast:
		fr, ok := cl.(provider.ForecastReader)
		if !ok {
			return out, fmt.Errorf("%s cannot forecast", p.Slug)
		}
		set, err := fr.Forecast(ctx, t)
		if err != nil {
			return out, err
		}
		col, err := settings.Get[settings.Collection](ctx, c.st.Read())
		if err != nil {
			return out, err
		}
		id, result, err := c.wx.PutForecast(ctx, l.ID, p.ID, set, now, time.Duration(col.SnapshotSpacingMinutes)*time.Minute)
		if err != nil {
			return out, err
		}
		out.Snapshot, out.Records = id, len(set.Hourly)+len(set.Daily)
		if result == wxstore.SnapshotUnchanged {
			out.Outcome = "unchanged"
		}
		out.dataAt = now
		if !set.IssuedAt.IsZero() {
			out.dataAt = set.IssuedAt
		}
		// A forecast's current block is modeled current conditions.
		if set.Current != nil && !l.Collects(p, provider.CurrentModeled) {
			if _, err := c.wx.PutObservations(ctx, l.ID, p.ID, []weather.Observation{*set.Current}, now); err != nil {
				return out, err
			}
		}
	case provider.AirQuality:
		ar, ok := cl.(provider.AirQualityReader)
		if !ok {
			return out, fmt.Errorf("%s has no air quality", p.Slug)
		}
		aq, err := ar.AirQuality(ctx, t)
		if err != nil {
			return out, err
		}
		n, err := c.wx.PutAirQuality(ctx, l.ID, p.ID, aq, now)
		if err != nil {
			return out, err
		}
		out.Records = n
		out.dataAt = now
		if aq.Current != nil {
			out.dataAt = aq.Current.Time
		}
	default:
		return out, fmt.Errorf("no collection for %s", j.Capability)
	}
	return out, nil
}

// nearbyFor reports whether Cirrus collects a provider's sensor readings for
// a location: a saved one (not an MCP client's temporary question) that
// collects them from the provider.
func nearbyFor(l catalog.Location, p catalog.Provider) bool {
	return l.Kind != catalog.KindTemporary && l.Collects(p, provider.NearbyReadings)
}

// nearby collects the latest readings of a provider's sensors near the
// locations: the sensor list once a day, then the readings of the sensors
// within weather.NearbyRadius of some location.
func (c *Collector) nearby(ctx context.Context, cl provider.Client, p catalog.Provider, out outcome, now time.Time) (outcome, error) {
	sl, okList := cl.(provider.SensorLister)
	rr, okRead := cl.(provider.ReadingReader)
	if !okList || !okRead {
		return out, fmt.Errorf("%s has no sensors", p.Slug)
	}
	known, err := c.wx.Sensors(ctx, p.ID)
	if err != nil {
		return out, err
	}
	if len(known) == 0 || now.Sub(known[0].UpdatedAt) > sitesEvery {
		list, err := sl.Sensors(ctx)
		if err != nil {
			return out, err
		}
		if _, err := c.wx.PutSensors(ctx, p.ID, list, now); err != nil {
			return out, err
		}
		if known, err = c.wx.Sensors(ctx, p.ID); err != nil {
			return out, err
		}
	}
	locs, err := c.cat.Locations(ctx, catalog.LocationFilter{})
	if err != nil {
		return out, err
	}
	var near []weather.Sensor
	for _, s := range known {
		if slices.ContainsFunc(locs, func(l catalog.Location) bool {
			return nearbyFor(l, p) && weather.Distance(l.Latitude, l.Longitude, s.Latitude, s.Longitude) <= weather.NearbyRadius
		}) {
			near = append(near, s.Sensor)
		}
	}
	if len(near) == 0 {
		out.Outcome = "unchanged"
		out.dataAt = now
		return out, nil
	}
	all, err := rr.Readings(ctx, near)
	if err != nil {
		return out, err
	}
	// A feed of every sensor (road weather) is kept only near locations.
	wanted := make(map[string]bool, len(near))
	for _, s := range near {
		wanted[s.Code] = true
	}
	readings := slices.DeleteFunc(all, func(r weather.Reading) bool { return !wanted[r.Sensor] })
	n, err := c.wx.PutReadings(ctx, p.ID, readings, now)
	if err != nil {
		return out, err
	}
	out.Records = n
	for _, r := range readings {
		if r.Time.After(out.dataAt) && !r.Time.After(now.Add(time.Hour)) {
			out.dataAt = r.Time
		}
	}
	if out.dataAt.IsZero() {
		out.dataAt = now
	}
	return out, nil
}

// Ensure collects a location's data now and waits (up to wait) until each
// of its jobs has run once since, for answers about a location that was
// just made (a temporary one). It reports the jobs still pending when the
// wait ended; their data is simply missing from the answer.
func (c *Collector) Ensure(ctx context.Context, locationID string, wait time.Duration) (pending int, err error) {
	// The plan follows the catalog, whoever asks.
	if err := c.Plan(store.Unconfirmed(ctx)); err != nil {
		return 0, err
	}
	jobs, err := c.Jobs(ctx, locationID)
	if err != nil {
		return 0, err
	}
	// Jobs that ran recently enough are not repeated.
	start := time.Now()
	stale := false
	for _, j := range jobs {
		if j.LastRunAt == nil || j.NextRunAt != nil && !j.NextRunAt.After(start) {
			stale = true
		}
	}
	if !stale {
		return 0, nil
	}
	if _, err := c.RunNow(ctx, locationID, ""); err != nil {
		return 0, err
	}
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		jobs, err := c.Jobs(ctx, locationID)
		if err != nil {
			return 0, err
		}
		pending = 0
		for _, j := range jobs {
			if j.LastRunAt == nil || j.LastRunAt.Before(start.Truncate(time.Millisecond)) {
				pending++
			}
		}
		if pending == 0 {
			return 0, nil
		}
		select {
		case <-ctx.Done():
			return pending, ctx.Err()
		case <-deadline.C:
			return pending, nil
		case <-tick.C:
		}
	}
}
