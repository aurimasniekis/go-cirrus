package collector

import (
	"context"
	"database/sql"
	"errors"
	"net/netip"
	"sync"
	"time"

	"github.com/aurimasniekis/go-x/apperr"
	"github.com/aurimasniekis/go-x/sqlitedb"
	"github.com/aurimasniekis/go-x/ulid"

	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/fetch"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
)

// maxBackfillDays bounds one backfill.
const maxBackfillDays = 3660

// Backfill fetches past data a day (or, for modeled history, a week) at a
// time.
type Backfill struct {
	ID         string              `json:"id"`
	LocationID string              `json:"location_id"`
	ProviderID string              `json:"provider_id"`
	Capability provider.Capability `json:"capability" enum:"historical_observations,historical_modeled"`
	From       string              `json:"from" doc:"First local date"`
	To         string              `json:"to" doc:"Last local date"`
	NextDate   string              `json:"next_date"`
	Status     string              `json:"status" enum:"pending,running,done,failed,cancelled"`
	DaysDone   int                 `json:"days_done"`
	DaysTotal  int                 `json:"days_total"`
	Records    int                 `json:"records"`
	Error      string              `json:"error,omitempty"`
	CreatedBy  string              `json:"created_by,omitempty"`
	CreatedAt  time.Time           `json:"created_at"`
	UpdatedAt  time.Time           `json:"updated_at"`
}

const backfillCols = `id, location_id, provider_id, capability, from_date, to_date, next_date, status, days_done, days_total, records, error,
	created_by, created_at, updated_at`

func scanBackfill(r interface{ Scan(...any) error }) (Backfill, error) {
	var b Backfill
	var cap string
	var created, updated int64
	err := r.Scan(&b.ID, &b.LocationID, &b.ProviderID, &cap, &b.From, &b.To, &b.NextDate, &b.Status, &b.DaysDone, &b.DaysTotal, &b.Records,
		&b.Error, &b.CreatedBy, &created, &updated)
	b.Capability = provider.Capability(cap)
	b.CreatedAt, b.UpdatedAt = time.UnixMilli(created).UTC(), time.UnixMilli(updated).UTC()
	return b, err
}

// StartBackfill queues the fetching of past data. It checks what the
// provider can give: how far back, and that the capability is offered.
func (c *Collector) StartBackfill(ctx context.Context, l catalog.Location, p catalog.Provider, cap provider.Capability, from, to string) (Backfill, error) {
	var v apperr.Validation
	v.Check(cap == provider.HistoricalObservations || cap == provider.HistoricalModeled, "capability", "historical_observations or historical_modeled")
	v.Check(p.Usable, "provider", "%s cannot be used: %s", p.Slug, p.Problem)
	v.Check(p.Info.Has(cap), "provider", "%s does not offer %s", p.Slug, cap)
	dates, err := weather.Dates(from, to, l.Zone())
	v.Check(err == nil, "from", "dates are YYYY-MM-DD, from before to")
	v.Check(len(dates) <= maxBackfillDays, "from", "at most %d days at once", maxBackfillDays)
	today := weather.LocalDate(time.Now(), l.Zone())
	v.Check(to <= today, "to", "cannot be in the future")
	if err := v.Err(); err != nil {
		return Backfill{}, err
	}
	if cap == provider.HistoricalObservations {
		cl, err := c.cat.Client(ctx, p)
		if err != nil {
			return Backfill{}, err
		}
		if or, ok := cl.(provider.ObservationReader); ok {
			oldest := weather.LocalDate(time.Now().Add(-or.ObservationHistory()), l.Zone())
			if from < oldest {
				return Backfill{}, apperr.New(apperr.CodeInvalid, "%s keeps observations from %s", p.Slug, oldest)
			}
		}
	}
	id, err := ulid.NewPrefixed("bf")
	if err != nil {
		return Backfill{}, err
	}
	err = c.st.Tx(ctx, "backfill.create", func(tx *sqlitedb.Tx) error {
		now := tx.NowMillis()
		if _, err := tx.ExecContext(ctx, `INSERT INTO backfills (id, location_id, provider_id, capability, from_date, to_date, next_date, status,
			days_total, created_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, 'pending', ?, ?, ?, ?)`, id, l.ID, p.ID, string(cap), from, to,
			from, len(dates), store.ActorName(ctx), now, now); err != nil {
			return err
		}
		return c.st.Record(ctx, tx, store.Change{Kind: "backfill", Action: "create", ID: id, Name: l.Slug,
			Details: map[string]any{"provider": p.Slug, "capability": cap, "from": from, "to": to}})
	})
	if err != nil {
		return Backfill{}, err
	}
	select {
	case c.wake <- struct{}{}:
	default:
	}
	return c.Backfill(ctx, id)
}

// Backfill returns a backfill.
func (c *Collector) Backfill(ctx context.Context, id string) (Backfill, error) {
	b, err := scanBackfill(c.st.Read().QueryRowContext(ctx, `SELECT `+backfillCols+` FROM backfills WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return b, apperr.New(apperr.CodeNotFound, "backfill %q not found", id)
	}
	return b, err
}

// Backfills lists the backfills of a location (or all), newest first.
func (c *Collector) Backfills(ctx context.Context, locationID string) ([]Backfill, error) {
	q := `SELECT ` + backfillCols + ` FROM backfills`
	var args []any
	if locationID != "" {
		q += ` WHERE location_id = ?`
		args = append(args, locationID)
	}
	rows, err := c.st.Read().QueryContext(ctx, q+` ORDER BY created_at DESC LIMIT 200`, args...)
	return store.Collect(rows, err, func(r *sql.Rows) (Backfill, error) { return scanBackfill(r) })
}

// CancelBackfill stops a backfill; what it stored stays.
func (c *Collector) CancelBackfill(ctx context.Context, id string) (Backfill, error) {
	err := c.st.Tx(ctx, "backfill.cancel", func(tx *sqlitedb.Tx) error {
		ok, err := store.Changed(ctx, tx, `UPDATE backfills SET status = 'cancelled', updated_at = ? WHERE id = ? AND status IN ('pending', 'running')`,
			tx.NowMillis(), id)
		if err != nil {
			return err
		}
		if !ok {
			return apperr.New(apperr.CodePrecondition, "the backfill is not pending or running")
		}
		return c.st.Record(ctx, tx, store.Change{Kind: "backfill", Action: "cancel", ID: id})
	})
	if err != nil {
		return Backfill{}, err
	}
	return c.Backfill(ctx, id)
}

// backfillRound advances each unfinished backfill by one step, one at a
// time per provider so history never crowds out current data.
func (c *Collector) backfillRound(ctx context.Context, wg *sync.WaitGroup) {
	rows, err := c.st.Read().QueryContext(ctx, `SELECT `+backfillCols+` FROM backfills WHERE status IN ('pending', 'running') ORDER BY created_at LIMIT 50`)
	list, err := store.Collect(rows, err, func(r *sql.Rows) (Backfill, error) { return scanBackfill(r) })
	if err != nil {
		return
	}
	seen := map[string]bool{}
	for _, b := range list {
		if seen[b.ProviderID] {
			continue
		}
		seen[b.ProviderID] = true
		k := "backfill:" + b.ProviderID
		c.mu.Lock()
		if c.running[k] {
			c.mu.Unlock()
			continue
		}
		c.running[k] = true
		c.mu.Unlock()
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				c.mu.Lock()
				delete(c.running, k)
				c.mu.Unlock()
			}()
			c.backfillStep(ctx, b)
		}()
	}
}

// StepBackfills runs one step of every unfinished backfill and waits.
func (c *Collector) StepBackfills(ctx context.Context) {
	var wg sync.WaitGroup
	c.backfillRound(ctx, &wg)
	wg.Wait()
}

func (c *Collector) backfillStep(ctx context.Context, b Backfill) {
	fail := func(err error) {
		status := "running"
		// A provider asking to slow down is retried; other errors end it.
		if !errors.Is(err, fetch.ErrRateLimited) && !errors.Is(err, fetch.ErrUnavailable) {
			status = "failed"
		}
		_, _ = c.st.Exec(ctx, "backfill.step", `UPDATE backfills SET status = ?, error = ?, updated_at = ? WHERE id = ?`, status, truncate(err.Error(), 500),
			time.Now().UnixMilli(), b.ID)
	}
	l, err := c.cat.Location(ctx, b.LocationID)
	if err != nil {
		fail(err)
		return
	}
	p, err := c.cat.Provider(ctx, b.ProviderID)
	if err != nil {
		fail(err)
		return
	}
	cl, err := c.cat.Client(ctx, p)
	if err != nil {
		fail(err)
		return
	}
	days := 1
	if b.Capability == provider.HistoricalModeled {
		days = 7
	}
	dates, err := weather.Dates(b.NextDate, b.To, l.Zone())
	if err != nil || len(dates) == 0 {
		fail(errors.New("no dates left"))
		return
	}
	if len(dates) < days {
		days = len(dates)
	}
	chunk := dates[:days]
	from, _, _ := weather.DayBounds(chunk[0], l.Zone())
	_, to, _ := weather.DayBounds(chunk[len(chunk)-1], l.Zone())
	t := l.Target(p.ID)
	var obs []weather.Observation
	switch b.Capability {
	case provider.HistoricalObservations:
		r, ok := cl.(provider.ObservationReader)
		if !ok {
			fail(errors.New(p.Slug + " has no observation history"))
			return
		}
		// Hourly totals of the first hour end at its close: start an hour
		// earlier so the day's first period is complete.
		obs, err = r.Observations(ctx, t, from.Add(time.Hour), to)
	case provider.HistoricalModeled:
		r, ok := cl.(provider.HistoryReader)
		if !ok {
			fail(errors.New(p.Slug + " has no modeled history"))
			return
		}
		obs, err = r.History(ctx, t, from, to)
	}
	if err != nil {
		fail(err)
		return
	}
	res, err := c.wx.PutObservations(ctx, l.ID, p.ID, obs, time.Now())
	if err != nil {
		fail(err)
		return
	}
	if _, err := c.wx.Summarize(ctx, l.ID, p.ID, chunk, l.Latitude, l.Longitude, l.Zone()); err != nil {
		fail(err)
		return
	}
	next, status := "", "running"
	if len(dates) > days {
		next = dates[days]
	} else {
		next, status = b.To, "done"
	}
	_, _ = c.st.Exec(ctx, "backfill.step", `UPDATE backfills SET next_date = ?, status = ?, days_done = days_done + ?, records = records + ?, error = '',
		updated_at = ? WHERE id = ? AND status IN ('pending', 'running')`, next, status, days, res.Inserted+res.Revised, time.Now().UnixMilli(), b.ID)
}

func prefixes(list []string) []netip.Prefix {
	out := []netip.Prefix{}
	for _, s := range list {
		if p, err := netip.ParsePrefix(s); err == nil {
			out = append(out, p)
		}
	}
	return out
}
