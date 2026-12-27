// Package wxstore keeps collected weather: observations, forecast
// snapshots, air quality and daily summaries. Metric columns follow the
// registry of package weather; a NULL column is an unknown value.
package wxstore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/aurimasniekis/go-x/sqlitedb"

	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
)

// Store reads and writes weather.
type Store struct{ st *store.Store }

// New returns a store.
func New(st *store.Store) *Store { return &Store{st: st} }

// DB returns the database.
func (s *Store) DB() *store.Store { return s.st }

type metricCols struct {
	metrics []weather.Metric
	names   string // "temperature, dew_point, ..."
	marks   string // "?, ?, ..."
	sets    string // "temperature = excluded.temperature, ..."
	differ  string // "temperature IS NOT excluded.temperature OR ..."
}

func colsOf(scope weather.Scope) metricCols {
	ms := weather.Metrics(scope)
	c := metricCols{metrics: ms}
	var names, marks, sets, differ []string
	for _, m := range ms {
		names = append(names, string(m))
		marks = append(marks, "?")
		sets = append(sets, fmt.Sprintf("%s = excluded.%s", m, m))
		differ = append(differ, fmt.Sprintf("%s IS NOT excluded.%s", m, m))
	}
	c.names, c.marks, c.sets, c.differ = strings.Join(names, ", "), strings.Join(marks, ", "), strings.Join(sets, ", "), strings.Join(differ, " OR ")
	return c
}

//nolint:gochecknoglobals // computed once from the registry
var (
	pointCols = colsOf(weather.ScopePoint)
	dailyCols = colsOf(weather.ScopeDaily)
	airCols   = colsOf(weather.ScopeAir)
)

func (c metricCols) args(v weather.Values) []any {
	out := make([]any, len(c.metrics))
	for i, m := range c.metrics {
		if x, ok := v[m]; ok {
			out[i] = x
		}
	}
	return out
}

func (c metricCols) dest() ([]sql.NullFloat64, []any) {
	vals := make([]sql.NullFloat64, len(c.metrics))
	ptrs := make([]any, len(vals))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	return vals, ptrs
}

func (c metricCols) values(vals []sql.NullFloat64) weather.Values {
	v := weather.Values{}
	for i, n := range vals {
		if n.Valid {
			v[c.metrics[i]] = n.Float64
		}
	}
	return v
}

func msOf(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func timeOf(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}

// Record is a stored observation.
type Record struct {
	weather.Observation
	LocationID  string    `json:"location_id"`
	ProviderID  string    `json:"provider_id"`
	RetrievedAt time.Time `json:"retrieved_at"`
	Revision    int       `json:"revision"`
}

// PutResult counts what a write did.
type PutResult struct {
	Inserted int `json:"inserted"`
	Revised  int `json:"revised"`
	Same     int `json:"same"`
}

// PutObservations stores observations. One already stored with other
// values replaces the row and counts a revision (providers correct data).
func (s *Store) PutObservations(ctx context.Context, locationID, providerID string, obs []weather.Observation, retrieved time.Time) (PutResult, error) {
	var r PutResult
	if len(obs) == 0 {
		return r, nil
	}
	q := `INSERT INTO observations (location_id, provider_id, classification, station, observed_at, interval_s, model, condition, condition_code,
		condition_text, ` + pointCols.names + `, retrieved_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ` + pointCols.marks + `, ?)
		ON CONFLICT (location_id, provider_id, classification, station, observed_at) DO UPDATE SET interval_s = excluded.interval_s,
		model = excluded.model, condition = excluded.condition, condition_code = excluded.condition_code, condition_text = excluded.condition_text,
		` + pointCols.sets + `, retrieved_at = excluded.retrieved_at, revision = revision + 1
		WHERE condition IS NOT excluded.condition OR ` + pointCols.differ
	err := s.st.Tx(ctx, "observations.put", func(tx *sqlitedb.Tx) error {
		for _, o := range obs {
			if o.Time.IsZero() || len(o.Values) == 0 && o.Condition == "" {
				continue
			}
			var existed int
			_ = tx.QueryRowContext(ctx, `SELECT 1 FROM observations WHERE location_id = ? AND provider_id = ? AND classification = ? AND station = ?
				AND observed_at = ?`, locationID, providerID, o.Classification, o.Station, o.Time.UnixMilli()).Scan(&existed)
			args := []any{locationID, providerID, string(o.Classification), o.Station, o.Time.UnixMilli(), o.IntervalSeconds, o.Model,
				string(o.Condition), o.ConditionCode, o.ConditionText}
			args = append(append(args, pointCols.args(o.Values)...), retrieved.UnixMilli())
			res, err := tx.ExecContext(ctx, q, args...)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			switch {
			case existed == 0:
				r.Inserted++
			case n > 0:
				r.Revised++
			default:
				r.Same++
			}
		}
		return nil
	})
	return r, err
}

// ObservationQuery selects observations.
type ObservationQuery struct {
	LocationID      string
	ProviderIDs     []string
	Classifications []weather.Classification
	From, To        time.Time
	// Latest returns only the newest row (with Limit 1 per provider in
	// LatestObservations).
	Desc  bool
	Limit int
}

const obsSelect = `SELECT location_id, provider_id, classification, station, observed_at, interval_s, model, condition, condition_code, condition_text,
	retrieved_at, revision, `

// Observations lists observations in time order.
func (s *Store) Observations(ctx context.Context, q ObservationQuery) ([]Record, error) {
	sqlq := obsSelect + pointCols.names + ` FROM observations WHERE location_id = ?`
	args := []any{q.LocationID}
	if len(q.ProviderIDs) > 0 {
		sqlq += ` AND provider_id IN (` + marks(len(q.ProviderIDs)) + `)`
		for _, p := range q.ProviderIDs {
			args = append(args, p)
		}
	}
	if len(q.Classifications) > 0 {
		sqlq += ` AND classification IN (` + marks(len(q.Classifications)) + `)`
		for _, c := range q.Classifications {
			args = append(args, string(c))
		}
	}
	if !q.From.IsZero() {
		sqlq += ` AND observed_at >= ?`
		args = append(args, q.From.UnixMilli())
	}
	if !q.To.IsZero() {
		sqlq += ` AND observed_at <= ?`
		args = append(args, q.To.UnixMilli())
	}
	if q.Desc {
		sqlq += ` ORDER BY observed_at DESC`
	} else {
		sqlq += ` ORDER BY observed_at`
	}
	if q.Limit > 0 {
		sqlq += fmt.Sprintf(` LIMIT %d`, q.Limit)
	}
	rows, err := s.st.Read().QueryContext(ctx, sqlq, args...)
	return store.Collect(rows, err, scanRecord)
}

func scanRecord(r *sql.Rows) (Record, error) {
	var rec Record
	var cls, cond string
	var at, retrieved int64
	vals, ptrs := pointCols.dest()
	dest := append([]any{&rec.LocationID, &rec.ProviderID, &cls, &rec.Station, &at, &rec.IntervalSeconds, &rec.Model, &cond, &rec.ConditionCode,
		&rec.ConditionText, &retrieved, &rec.Revision}, ptrs...)
	if err := r.Scan(dest...); err != nil {
		return rec, err
	}
	rec.Classification, rec.Condition = weather.Classification(cls), weather.Condition(cond)
	rec.Time, rec.RetrievedAt = timeOf(at), timeOf(retrieved)
	rec.Values = pointCols.values(vals)
	return rec, nil
}

func marks(n int) string { return strings.TrimSuffix(strings.Repeat("?, ", n), ", ") }

// LatestObservation returns the newest observation of a provider with one
// of the classifications, or nil.
func (s *Store) LatestObservation(ctx context.Context, locationID, providerID string, cls ...weather.Classification) (*Record, error) {
	list, err := s.Observations(ctx, ObservationQuery{LocationID: locationID, ProviderIDs: []string{providerID}, Classifications: cls, Desc: true, Limit: 1})
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// Snapshot is a stored forecast.
type Snapshot struct {
	ID          int64                   `json:"id"`
	LocationID  string                  `json:"location_id"`
	ProviderID  string                  `json:"provider_id"`
	Model       string                  `json:"model,omitempty"`
	IssuedAt    *time.Time              `json:"issued_at,omitempty" doc:"When the provider issued the forecast, when it says"`
	RetrievedAt time.Time               `json:"retrieved_at"`
	LastSeenAt  time.Time               `json:"last_seen_at" doc:"Last fetch that returned this same forecast"`
	FirstValid  time.Time               `json:"first_valid"`
	LastValid   time.Time               `json:"last_valid"`
	HourlyCount int                     `json:"hourly_count"`
	DailyCount  int                     `json:"daily_count"`
	Hourly      []weather.ForecastPoint `json:"-"`
	Daily       []weather.DailyPoint    `json:"-"`
}

// Reference is the time a forecast counts from: its issue time when
// known, else when it was fetched.
func (s Snapshot) Reference() time.Time {
	if s.IssuedAt != nil {
		return *s.IssuedAt
	}
	return s.RetrievedAt
}

// Outcomes of PutForecast.
const (
	SnapshotNew       = "new"
	SnapshotReplaced  = "replaced"
	SnapshotUnchanged = "unchanged"
)

func contentHash(set weather.ForecastSet) (string, error) {
	type hp struct {
		T int64
		I int
		C weather.Condition
		V weather.Values
	}
	type dp struct {
		D string
		C weather.Condition
		V weather.Values
	}
	var h []hp
	for _, p := range set.Hourly {
		h = append(h, hp{p.Time.Unix(), p.IntervalSeconds, p.Condition, p.Values})
	}
	var d []dp
	for _, p := range set.Daily {
		d = append(d, dp{p.Date, p.Condition, p.Values})
	}
	raw, err := json.Marshal(struct {
		M string
		H []hp
		D []dp
	}{set.Model, h, d})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16]), nil
}

// PutForecast stores a forecast. The same content as the latest snapshot
// only moves its last_seen_at. Otherwise, a latest snapshot first retrieved
// less than spacing ago is replaced; an older one is kept and a new snapshot
// starts. History so has about one snapshot per spacing, while the latest
// is always current.
func (s *Store) PutForecast(ctx context.Context, locationID, providerID string, set weather.ForecastSet, retrieved time.Time,
	spacing time.Duration) (int64, string, error) {
	sort.Slice(set.Hourly, func(i, j int) bool { return set.Hourly[i].Time.Before(set.Hourly[j].Time) })
	sort.Slice(set.Daily, func(i, j int) bool { return set.Daily[i].Date < set.Daily[j].Date })
	hash, err := contentHash(set)
	if err != nil {
		return 0, "", err
	}
	var first, last int64
	if len(set.Hourly) > 0 {
		first, last = set.Hourly[0].Time.UnixMilli(), set.Hourly[len(set.Hourly)-1].Time.UnixMilli()
	}
	var id int64
	outcome := SnapshotNew
	err = s.st.Tx(ctx, "forecast.put", func(tx *sqlitedb.Tx) error {
		var latestHash string
		var latestCreated int64
		err := tx.QueryRowContext(ctx, `SELECT id, content_hash, created_at FROM forecast_snapshots WHERE location_id = ? AND provider_id = ?
			ORDER BY retrieved_at DESC LIMIT 1`, locationID, providerID).Scan(&id, &latestHash, &latestCreated)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			id = 0
		case err != nil:
			return err
		case latestHash == hash:
			outcome = SnapshotUnchanged
			_, err := tx.ExecContext(ctx, `UPDATE forecast_snapshots SET last_seen_at = ? WHERE id = ?`, retrieved.UnixMilli(), id)
			return err
		case retrieved.Sub(timeOf(latestCreated)) < spacing:
			outcome = SnapshotReplaced
		default:
			id = 0
		}
		if outcome == SnapshotReplaced {
			for _, t := range []string{"forecast_hourly", "forecast_daily"} {
				if _, err := tx.ExecContext(ctx, `DELETE FROM `+t+` WHERE snapshot_id = ?`, id); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, `UPDATE forecast_snapshots SET model = ?, issued_at = ?, retrieved_at = ?, last_seen_at = ?, content_hash = ?,
				first_valid = ?, last_valid = ?, hourly_count = ?, daily_count = ? WHERE id = ?`, set.Model, msOf(set.IssuedAt), retrieved.UnixMilli(),
				retrieved.UnixMilli(), hash, first, last, len(set.Hourly), len(set.Daily), id); err != nil {
				return err
			}
		} else {
			res, err := tx.ExecContext(ctx, `INSERT INTO forecast_snapshots (location_id, provider_id, model, issued_at, created_at, retrieved_at,
				last_seen_at, content_hash, first_valid, last_valid, hourly_count, daily_count) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, locationID,
				providerID, set.Model, msOf(set.IssuedAt), retrieved.UnixMilli(), retrieved.UnixMilli(), retrieved.UnixMilli(), hash, first, last,
				len(set.Hourly), len(set.Daily))
			if err != nil {
				return err
			}
			if id, err = res.LastInsertId(); err != nil {
				return err
			}
		}
		hq := `INSERT OR REPLACE INTO forecast_hourly (snapshot_id, valid_at, interval_s, condition, condition_code, ` + pointCols.names + `)
			VALUES (?, ?, ?, ?, ?, ` + pointCols.marks + `)`
		for _, p := range set.Hourly {
			args := append([]any{id, p.Time.UnixMilli(), p.IntervalSeconds, string(p.Condition), p.ConditionCode}, pointCols.args(p.Values)...)
			if _, err := tx.ExecContext(ctx, hq, args...); err != nil {
				return err
			}
		}
		dq := `INSERT OR REPLACE INTO forecast_daily (snapshot_id, date, condition, condition_code, sunrise, sunset, derived, coverage, ` + dailyCols.names + `)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ` + dailyCols.marks + `)`
		for _, d := range set.Daily {
			args := append([]any{id, d.Date, string(d.Condition), d.ConditionCode, tptr(d.Sunrise), tptr(d.Sunset), d.Derived, d.Coverage},
				dailyCols.args(d.Values)...)
			if _, err := tx.ExecContext(ctx, dq, args...); err != nil {
				return err
			}
		}
		return nil
	})
	return id, outcome, err
}

func tptr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UnixMilli()
}

const snapCols = `id, location_id, provider_id, model, issued_at, retrieved_at, last_seen_at, first_valid, last_valid, hourly_count, daily_count`

func scanSnapshot(r interface{ Scan(...any) error }) (Snapshot, error) {
	var s Snapshot
	var issued, retrieved, seen, first, last int64
	err := r.Scan(&s.ID, &s.LocationID, &s.ProviderID, &s.Model, &issued, &retrieved, &seen, &first, &last, &s.HourlyCount, &s.DailyCount)
	if issued != 0 {
		t := timeOf(issued)
		s.IssuedAt = &t
	}
	s.RetrievedAt, s.LastSeenAt, s.FirstValid, s.LastValid = timeOf(retrieved), timeOf(seen), timeOf(first), timeOf(last)
	return s, err
}

// LatestForecast returns the newest snapshot of a provider with its rows,
// or nil.
func (s *Store) LatestForecast(ctx context.Context, locationID, providerID string) (*Snapshot, error) {
	snap, err := scanSnapshot(s.st.Read().QueryRowContext(ctx, `SELECT `+snapCols+` FROM forecast_snapshots WHERE location_id = ? AND provider_id = ?
		ORDER BY retrieved_at DESC LIMIT 1`, locationID, providerID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &snap, s.loadRows(ctx, &snap)
}

// SnapshotByID returns a snapshot with its rows.
func (s *Store) SnapshotByID(ctx context.Context, id int64) (*Snapshot, error) {
	snap, err := scanSnapshot(s.st.Read().QueryRowContext(ctx, `SELECT `+snapCols+` FROM forecast_snapshots WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &snap, s.loadRows(ctx, &snap)
}

// SnapshotAt returns the snapshot that was current at a time: the newest
// retrieved at or before it.
func (s *Store) SnapshotAt(ctx context.Context, locationID, providerID string, at time.Time) (*Snapshot, error) {
	snap, err := scanSnapshot(s.st.Read().QueryRowContext(ctx, `SELECT `+snapCols+` FROM forecast_snapshots WHERE location_id = ? AND provider_id = ?
		AND retrieved_at <= ? ORDER BY retrieved_at DESC LIMIT 1`, locationID, providerID, at.UnixMilli()))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &snap, s.loadRows(ctx, &snap)
}

func (s *Store) loadRows(ctx context.Context, snap *Snapshot) error {
	rows, err := s.st.Read().QueryContext(ctx, `SELECT valid_at, interval_s, condition, condition_code, `+pointCols.names+`
		FROM forecast_hourly WHERE snapshot_id = ? ORDER BY valid_at`, snap.ID)
	snap.Hourly, err = store.Collect(rows, err, func(r *sql.Rows) (weather.ForecastPoint, error) {
		var p weather.ForecastPoint
		var at int64
		var cond string
		vals, ptrs := pointCols.dest()
		err := r.Scan(append([]any{&at, &p.IntervalSeconds, &cond, &p.ConditionCode}, ptrs...)...)
		p.Time, p.Condition, p.Values = timeOf(at), weather.Condition(cond), pointCols.values(vals)
		return p, err
	})
	if err != nil {
		return err
	}
	rows, err = s.st.Read().QueryContext(ctx, `SELECT date, condition, condition_code, sunrise, sunset, derived, coverage, `+dailyCols.names+`
		FROM forecast_daily WHERE snapshot_id = ? ORDER BY date`, snap.ID)
	snap.Daily, err = store.Collect(rows, err, func(r *sql.Rows) (weather.DailyPoint, error) {
		var d weather.DailyPoint
		var cond string
		var rise, set sql.NullInt64
		vals, ptrs := dailyCols.dest()
		err := r.Scan(append([]any{&d.Date, &cond, &d.ConditionCode, &rise, &set, &d.Derived, &d.Coverage}, ptrs...)...)
		d.Condition, d.Values = weather.Condition(cond), dailyCols.values(vals)
		if rise.Valid {
			t := timeOf(rise.Int64)
			d.Sunrise = &t
		}
		if set.Valid {
			t := timeOf(set.Int64)
			d.Sunset = &t
		}
		return d, err
	})
	return err
}

// Snapshots lists snapshots (without rows), newest first.
func (s *Store) Snapshots(ctx context.Context, locationID, providerID string, from, to time.Time, limit int) ([]Snapshot, error) {
	q := `SELECT ` + snapCols + ` FROM forecast_snapshots WHERE location_id = ?`
	args := []any{locationID}
	if providerID != "" {
		q += ` AND provider_id = ?`
		args = append(args, providerID)
	}
	if !from.IsZero() {
		q += ` AND retrieved_at >= ?`
		args = append(args, from.UnixMilli())
	}
	if !to.IsZero() {
		q += ` AND retrieved_at <= ?`
		args = append(args, to.UnixMilli())
	}
	q += ` ORDER BY retrieved_at DESC`
	if limit > 0 {
		q += fmt.Sprintf(` LIMIT %d`, limit)
	}
	rows, err := s.st.Read().QueryContext(ctx, q, args...)
	return store.Collect(rows, err, func(r *sql.Rows) (Snapshot, error) { return scanSnapshot(r) })
}

// ForecastValue is one forecast of one metric for one time, with the time
// it was made: what accuracy is computed from.
type ForecastValue struct {
	SnapshotID int64
	Reference  time.Time
	ValidAt    time.Time
	Interval   int
	Value      float64
}

// ForecastValues returns every stored forecast of a metric valid in a
// period, from all snapshots of a provider.
func (s *Store) ForecastValues(ctx context.Context, locationID, providerID string, m weather.Metric, from, to time.Time) ([]ForecastValue, error) {
	if !weather.Known(m, weather.ScopePoint) {
		return nil, fmt.Errorf("%s is not an hourly metric", m)
	}
	rows, err := s.st.Read().QueryContext(ctx, `SELECT s.id, CASE WHEN s.issued_at > 0 THEN s.issued_at ELSE s.retrieved_at END, h.valid_at, h.interval_s, h.`+
		string(m)+` FROM forecast_hourly h JOIN forecast_snapshots s ON s.id = h.snapshot_id
		WHERE s.location_id = ? AND s.provider_id = ? AND h.valid_at BETWEEN ? AND ? AND h.`+string(m)+` IS NOT NULL ORDER BY h.valid_at`,
		locationID, providerID, from.UnixMilli(), to.UnixMilli())
	return store.Collect(rows, err, func(r *sql.Rows) (ForecastValue, error) {
		var f ForecastValue
		var ref, at int64
		err := r.Scan(&f.SnapshotID, &ref, &at, &f.Interval, &f.Value)
		f.Reference, f.ValidAt = timeOf(ref), timeOf(at)
		return f, err
	})
}

// AirRecord is stored air quality.
type AirRecord struct {
	ProviderID     string                 `json:"provider_id"`
	Time           time.Time              `json:"time"`
	Classification weather.Classification `json:"classification"`
	Values         weather.Values         `json:"values"`
	RetrievedAt    time.Time              `json:"retrieved_at"`
}

// PutAirQuality stores air quality: current values and the forecast hours.
func (s *Store) PutAirQuality(ctx context.Context, locationID, providerID string, aq weather.AirQuality, retrieved time.Time) (int, error) {
	q := `INSERT INTO air_quality (location_id, provider_id, valid_at, classification, ` + airCols.names + `, retrieved_at)
		VALUES (?, ?, ?, ?, ` + airCols.marks + `, ?) ON CONFLICT (location_id, provider_id, valid_at) DO UPDATE SET
		classification = excluded.classification, ` + airCols.sets + `, retrieved_at = excluded.retrieved_at`
	n := 0
	err := s.st.Tx(ctx, "air_quality.put", func(tx *sqlitedb.Tx) error {
		put := func(t time.Time, cls weather.Classification, v weather.Values) error {
			if t.IsZero() || len(v) == 0 {
				return nil
			}
			args := append([]any{locationID, providerID, t.UnixMilli(), string(cls)}, airCols.args(v)...)
			_, err := tx.ExecContext(ctx, q, append(args, retrieved.UnixMilli())...)
			n++
			return err
		}
		// Forecast hours first: the current value of an hour wins.
		for _, p := range aq.Hourly {
			if err := put(p.Time, weather.Forecast, p.Values); err != nil {
				return err
			}
		}
		if aq.Current != nil {
			return put(aq.Current.Time, aq.Current.Classification, aq.Current.Values)
		}
		return nil
	})
	return n, err
}

// AirQuality lists stored air quality of a period.
func (s *Store) AirQuality(ctx context.Context, locationID string, providerIDs []string, from, to time.Time) ([]AirRecord, error) {
	q := `SELECT provider_id, valid_at, classification, retrieved_at, ` + airCols.names + ` FROM air_quality WHERE location_id = ? AND valid_at BETWEEN ? AND ?`
	args := []any{locationID, from.UnixMilli(), to.UnixMilli()}
	if len(providerIDs) > 0 {
		q += ` AND provider_id IN (` + marks(len(providerIDs)) + `)`
		for _, p := range providerIDs {
			args = append(args, p)
		}
	}
	rows, err := s.st.Read().QueryContext(ctx, q+` ORDER BY valid_at`, args...)
	return store.Collect(rows, err, func(r *sql.Rows) (AirRecord, error) {
		var a AirRecord
		var at, retrieved int64
		var cls string
		vals, ptrs := airCols.dest()
		err := r.Scan(append([]any{&a.ProviderID, &at, &cls, &retrieved}, ptrs...)...)
		a.Time, a.RetrievedAt, a.Classification, a.Values = timeOf(at), timeOf(retrieved), weather.Classification(cls), airCols.values(vals)
		return a, err
	})
}

// Summary is a day summarized from one provider's observations.
type Summary struct {
	weather.DailyPoint
	ProviderID     string                 `json:"provider_id"`
	Classification weather.Classification `json:"classification"`
	Hours          int                    `json:"hours" doc:"Observations the day was computed from"`
	ComputedAt     time.Time              `json:"computed_at"`
}

// Summarize computes and stores the daily summaries of the given local
// dates from a provider's observations (measured first, else modeled).
func (s *Store) Summarize(ctx context.Context, locationID, providerID string, dates []string, lat, lon float64, loc *time.Location) (int, error) {
	n := 0
	for _, date := range dates {
		from, to, err := weather.DayBounds(date, loc)
		if err != nil {
			return n, err
		}
		recs, err := s.Observations(ctx, ObservationQuery{LocationID: locationID, ProviderIDs: []string{providerID}, From: from, To: to.Add(time.Hour)})
		if err != nil {
			return n, err
		}
		byCls := map[weather.Classification][]weather.ForecastPoint{}
		for _, r := range recs {
			if r.Classification == weather.ModeledCurrent {
				continue // modeled snapshots of "now" are not a series
			}
			byCls[r.Classification] = append(byCls[r.Classification], weather.PointOf(r.Observation))
		}
		for _, cls := range []weather.Classification{weather.Observed, weather.Reanalysis} {
			pts := byCls[cls]
			if len(pts) == 0 {
				continue
			}
			day, ok := weather.DeriveDay(pts, date, lat, lon, loc)
			if !ok {
				continue
			}
			args := append([]any{locationID, providerID, date, string(cls), string(day.Condition), day.Coverage, len(pts)}, dailyCols.args(day.Values)...)
			_, err := s.st.Exec(ctx, "daily_summaries.put", `INSERT OR REPLACE INTO daily_summaries (location_id, provider_id, date, classification, condition,
				coverage, hours, `+dailyCols.names+`, computed_at) VALUES (?, ?, ?, ?, ?, ?, ?, `+dailyCols.marks+`, ?)`, append(args, time.Now().UnixMilli())...)
			if err != nil {
				return n, err
			}
			n++
			break
		}
	}
	return n, nil
}

// Summaries lists stored daily summaries.
func (s *Store) Summaries(ctx context.Context, locationID string, providerIDs []string, from, to string) ([]Summary, error) {
	q := `SELECT provider_id, date, classification, condition, coverage, hours, computed_at, ` + dailyCols.names + `
		FROM daily_summaries WHERE location_id = ? AND date BETWEEN ? AND ?`
	args := []any{locationID, from, to}
	if len(providerIDs) > 0 {
		q += ` AND provider_id IN (` + marks(len(providerIDs)) + `)`
		for _, p := range providerIDs {
			args = append(args, p)
		}
	}
	rows, err := s.st.Read().QueryContext(ctx, q+` ORDER BY date, provider_id`, args...)
	return store.Collect(rows, err, func(r *sql.Rows) (Summary, error) {
		var sm Summary
		var cls, cond string
		var computed int64
		vals, ptrs := dailyCols.dest()
		err := r.Scan(append([]any{&sm.ProviderID, &sm.Date, &cls, &cond, &sm.Coverage, &sm.Hours, &computed}, ptrs...)...)
		sm.Classification, sm.Condition, sm.ComputedAt, sm.Values, sm.Derived = weather.Classification(cls), weather.Condition(cond), timeOf(computed),
			dailyCols.values(vals), true
		return sm, err
	})
}
