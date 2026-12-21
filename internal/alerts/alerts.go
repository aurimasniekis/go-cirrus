// Package alerts keeps official weather warnings: as issued, through their
// life, and matched to locations.
//
// Lifecycle (CAP): an Alert is upcoming until its onset, then active until
// it expires. An Update supersedes the warnings it references; an update
// that gives the all-clear (how LHMT ends warnings) ends them; a Cancel
// cancels them. A warning that disappears from its feed while still in
// force is not cancelled by that: after a grace period it is marked
// withdrawn, which says only that the feed stopped carrying it.
//
// Warning text is stored and shown exactly as the issuer wrote it, in every
// language it came in. Cirrus never writes or rewrites warnings.
package alerts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/aurimasniekis/go-x/apperr"
	"github.com/aurimasniekis/go-x/sqlitedb"
	"github.com/aurimasniekis/go-x/ulid"

	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/settings"
	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
)

// Statuses.
const (
	Upcoming   = "upcoming"
	Active     = "active"
	Expired    = "expired"
	Ended      = "ended"
	Cancelled  = "cancelled"
	Superseded = "superseded"
	Withdrawn  = "withdrawn"
)

// InForce reports whether a status is upcoming or active.
func InForce(status string) bool { return status == Upcoming || status == Active }

// Change is a status change of a warning, for events.
type Change struct {
	Alert     Alert
	From, To  string
	Locations []catalog.Location
}

// Service keeps warnings.
type Service struct {
	st  *store.Store
	cat *catalog.Catalog
	now func() time.Time
	// Log receives debug lines (nil: none).
	Log *slog.Logger
	// Changed is called in the transaction of each status change.
	Changed func(ctx context.Context, tx *sqlitedb.Tx, c Change) error
}

// New returns a service.
func New(st *store.Store, cat *catalog.Catalog) *Service {
	return &Service{st: st, cat: cat, now: time.Now}
}

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// Alert is a stored warning.
type Alert struct {
	ID           string              `json:"id"`
	Provider     string              `json:"provider" doc:"Provider slug"`
	ProviderID   string              `json:"-"`
	Identifier   string              `json:"identifier" doc:"The issuer's identifier (CAP)"`
	ThreadID     string              `json:"thread_id" doc:"Identifier of the first warning of its chain of updates"`
	Country      string              `json:"country"`
	Status       string              `json:"status" enum:"upcoming,active,expired,ended,cancelled,superseded,withdrawn"`
	MsgType      string              `json:"msg_type" doc:"Alert, Update, Cancel or AllClear"`
	Sender       string              `json:"sender"`
	Authority    string              `json:"authority" doc:"The issuing service, which must be shown with the warning"`
	Event        string              `json:"event"`
	Headline     string              `json:"headline,omitempty"`
	Description  string              `json:"description,omitempty"`
	Instruction  string              `json:"instruction,omitempty" doc:"As issued; never generated or changed by Cirrus"`
	Severity     string              `json:"severity" enum:"extreme,severe,moderate,minor,unknown"`
	Certainty    string              `json:"certainty,omitempty"`
	Urgency      string              `json:"urgency,omitempty"`
	Level        string              `json:"level,omitempty"`
	Type         string              `json:"type,omitempty"`
	Language     string              `json:"language,omitempty"`
	Web          string              `json:"web,omitempty"`
	Sent         time.Time           `json:"sent" doc:"Time of issue"`
	Effective    *time.Time          `json:"effective,omitempty"`
	Onset        *time.Time          `json:"onset,omitempty"`
	Expires      *time.Time          `json:"expires,omitempty"`
	Areas        []weather.AlertArea `json:"areas"`
	Translations []weather.AlertText `json:"translations"`
	References   []string            `json:"references"`
	FirstSeenAt  time.Time           `json:"first_seen_at"`
	LastSeenAt   time.Time           `json:"last_seen_at"`
	MissingSince *time.Time          `json:"missing_since,omitempty" doc:"The feed stopped carrying the warning at this time"`
	UpdatedAt    time.Time           `json:"updated_at"`
	// Locations are the slugs of the locations the warning covers.
	Locations   []AlertLocation `json:"locations"`
	Attribution string          `json:"attribution"`
	Notice      string          `json:"notice,omitempty" doc:"Text the provider's terms require next to the warning"`
}

// AlertLocation is a location a warning covers.
type AlertLocation struct {
	Location string `json:"location" doc:"Location slug"`
	Match    string `json:"match" enum:"region,polygon,country" doc:"How the location was matched: its warning area, the warning's polygon, or the whole country"`
}

// statusOf is the status of a warning by its own content.
func statusOf(a weather.Alert, now time.Time) string {
	switch {
	case a.MsgType == "Cancel":
		return Cancelled
	case a.MsgType == "AllClear":
		return Ended
	case !a.Expires.IsZero() && !a.Expires.After(now):
		return Expired
	case !a.Onset.IsZero() && a.Onset.After(now):
		return Upcoming
	}
	return Active
}

func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func tp(v int64) *time.Time {
	if v == 0 {
		return nil
	}
	t := time.UnixMilli(v).UTC()
	return &t
}

// ingestBatch is how many warnings one transaction stores.
const ingestBatch = 50

// Ingest stores the warnings read from a country's feed and reports how
// many changed. Warnings in force that the feed no longer carries are
// marked missing, then withdrawn after the grace period.
func (s *Service) Ingest(ctx context.Context, p catalog.Provider, country string, list []weather.Alert) (int, error) {
	now := s.now()
	col, err := settings.Get[settings.Collection](ctx, s.st.Read())
	if err != nil {
		return 0, err
	}
	locs, err := s.cat.Locations(ctx, catalog.LocationFilter{})
	if err != nil {
		return 0, err
	}
	// Oldest first, so a referenced warning is known before its update.
	slices.SortStableFunc(list, func(a, b weather.Alert) int { return a.Sent.Compare(b.Sent) })
	changed := 0
	seen := make(map[string]bool, len(list))
	// A big feed (thousands of warnings) is stored in batches, each its own
	// transaction, so the write lock is never held for the whole feed.
	for start := 0; start < len(list); start += ingestBatch {
		batch := list[start:min(start+ingestBatch, len(list))]
		n, err := s.ingestBatch(ctx, p, country, batch, now, locs, seen)
		changed += n
		if err != nil {
			return changed, err
		}
	}
	err = s.st.Tx(ctx, "alerts.ingest", func(tx *sqlitedb.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT provider_alert_id, missing_since FROM weather_alerts WHERE provider_id = ? AND country = ?
			AND status IN ('upcoming', 'active')`, p.ID, country)
		type miss struct {
			id    string
			since int64
		}
		inForce, err := store.Collect(rows, err, func(r *sql.Rows) (miss, error) {
			var m miss
			return m, r.Scan(&m.id, &m.since)
		})
		if err != nil {
			return err
		}
		grace := time.Duration(col.AlertMissingMinutes) * time.Minute
		for _, m := range inForce {
			if seen[m.id] {
				continue
			}
			if m.since == 0 {
				if _, err := tx.ExecContext(ctx, `UPDATE weather_alerts SET missing_since = ? WHERE provider_id = ? AND provider_alert_id = ?`,
					now.UnixMilli(), p.ID, m.id); err != nil {
					return err
				}
				continue
			}
			if now.Sub(time.UnixMilli(m.since)) >= grace {
				n, err := s.transition(ctx, tx, p.ID, m.id, Withdrawn, "no longer in the provider's feed (not a cancellation by the issuer)", false)
				if err != nil {
					return err
				}
				changed += n
			}
		}
		return nil
	})
	return changed, err
}

// ingestBatch stores some of a feed's warnings in one transaction.
func (s *Service) ingestBatch(ctx context.Context, p catalog.Provider, country string, list []weather.Alert, now time.Time,
	locs []catalog.Location, seen map[string]bool) (int, error) {
	changed := 0
	err := s.st.Tx(ctx, "alerts.ingest", func(tx *sqlitedb.Tx) error {
		changed = 0
		for _, a := range list {
			if a.ProviderID == "" {
				continue
			}
			seen[a.ProviderID] = true
			n, err := s.upsert(ctx, tx, p, country, a, now, locs)
			if err != nil {
				return err
			}
			changed += n
			// The warnings it references are over.
			to := Superseded
			switch a.MsgType {
			case "Cancel":
				to = Cancelled
			case "AllClear":
				to = Ended
			}
			for _, ref := range a.References {
				n, err := s.transition(ctx, tx, p.ID, ref, to, "by "+a.MsgType+" "+a.ProviderID, true)
				if err != nil {
					return err
				}
				changed += n
			}
		}
		return nil
	})
	return changed, err
}

func (s *Service) upsert(ctx context.Context, tx *sqlitedb.Tx, p catalog.Provider, country string, a weather.Alert, now time.Time,
	locs []catalog.Location) (int, error) {
	status := statusOf(a, now)
	thread := a.ProviderID
	for _, ref := range a.References {
		var t string
		if tx.QueryRowContext(ctx, `SELECT thread_id FROM weather_alerts WHERE provider_id = ? AND provider_alert_id = ?`, p.ID, ref).Scan(&t) == nil {
			thread = t
			break
		}
		thread = ref
	}
	areas, _ := json.Marshal(nonNil(a.Areas))
	trans, _ := json.Marshal(nonNilT(a.Translations))
	refs, _ := json.Marshal(nonNilS(a.References))
	raw, _ := json.Marshal(a)
	var id, cur string
	err := tx.QueryRowContext(ctx, `SELECT id, status FROM weather_alerts WHERE provider_id = ? AND provider_alert_id = ?`, p.ID, a.ProviderID).Scan(&id, &cur)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if id, err = ulid.NewPrefixed("wrn"); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO weather_alerts (id, provider_id, provider_alert_id, thread_id, country, status, msg_type, sender,
			authority, event, headline, description, instruction, severity, certainty, urgency, level, type, language, web, sent_at, effective_at,
			onset_at, expires_at, areas, translations, references_ids, raw, first_seen_at, last_seen_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, p.ID, a.ProviderID, thread, country, status, a.MsgType, a.Sender, a.Authority, a.Event, a.Headline, a.Description, a.Instruction,
			a.Severity, a.Certainty, a.Urgency, a.Level, a.Type, a.Language, a.Web, ms(a.Sent), ms(a.Effective), ms(a.Onset), ms(a.Expires),
			string(areas), string(trans), string(refs), string(raw), now.UnixMilli(), now.UnixMilli(), now.UnixMilli()); err != nil {
			return 0, err
		}
		matched, err := s.match(ctx, tx, id, p, country, a, locs)
		if err != nil {
			return 0, err
		}
		if len(matched) == 0 && InForce(status) && s.Log != nil {
			// Once per warning (at its first sight), never per poll.
			s.Log.DebugContext(ctx, "warning matches no location", "provider", p.Slug, "warning", a.ProviderID, "country", country,
				"areas", areaCodes(a))
		}
		if err := s.history(ctx, tx, id, "", status, "first seen"); err != nil {
			return 0, err
		}
		// Warnings first seen already over (the feed keeps old items) are
		// recorded quietly.
		if InForce(status) || status == Ended || status == Cancelled {
			return 1, s.notify(ctx, tx, id, "", status, matched)
		}
		return 0, nil
	case err != nil:
		return 0, err
	}
	// Known: refresh. A warning that ended stays ended (a later feed copy
	// of the original does not bring it back).
	next := status
	if !InForce(cur) && cur != Expired && cur != Withdrawn {
		next = cur
	}
	if cur == Withdrawn && InForce(status) {
		next = status // it came back
	}
	if _, err := tx.ExecContext(ctx, `UPDATE weather_alerts SET last_seen_at = ?, missing_since = 0, expires_at = ?, onset_at = ?, raw = ?, areas = ?,
		translations = ? WHERE id = ?`, now.UnixMilli(), ms(a.Expires), ms(a.Onset), string(raw), string(areas), string(trans), id); err != nil {
		return 0, err
	}
	if next == cur {
		return 0, nil
	}
	return s.setStatus(ctx, tx, id, cur, next, "")
}

// areaCodes lists a warning's area geocodes as TYPE:code (for logs).
func areaCodes(a weather.Alert) []string {
	var out []string
	for _, ar := range a.Areas {
		for typ, code := range ar.Geocodes {
			out = append(out, typ+":"+code)
		}
	}
	slices.Sort(out)
	return out
}

// match links a warning to the locations it covers: by the provider's
// warning area of the location, by polygon, or (without areas) by country.
func (s *Service) match(ctx context.Context, tx *sqlitedb.Tx, alertID string, p catalog.Provider, country string, a weather.Alert,
	locs []catalog.Location) ([]catalog.Location, error) {
	var out []catalog.Location
	for _, l := range locs {
		if l.Country != "" && country != "" && !strings.EqualFold(l.Country, country) {
			continue
		}
		how := ""
		regions := l.Regions(p.ID)
		for _, ar := range a.Areas {
			for typ, code := range ar.Geocodes {
				// By (type, code): a NUTS3 code never equals an EMMA_ID.
				if slices.Contains(regions, provider.RegionKey(typ, code)) {
					how = "region"
				}
			}
			if how == "" {
				for _, ring := range ar.Polygons {
					if weather.InPolygon(l.Latitude, l.Longitude, ring) {
						how = "polygon"
					}
				}
			}
		}
		if how == "" && len(a.Areas) == 0 && strings.EqualFold(l.Country, country) {
			how = "country"
		}
		if how == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO weather_alert_locations (alert_id, location_id, match) VALUES (?, ?, ?)`,
			alertID, l.ID, how); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}

func (s *Service) transition(ctx context.Context, tx *sqlitedb.Tx, providerID, providerAlertID, to, note string, onlyInForce bool) (int, error) {
	var id, cur string
	err := tx.QueryRowContext(ctx, `SELECT id, status FROM weather_alerts WHERE provider_id = ? AND provider_alert_id = ?`, providerID, providerAlertID).Scan(&id, &cur)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if cur == to || onlyInForce && !InForce(cur) && cur != Expired && cur != Withdrawn {
		return 0, nil
	}
	return s.setStatus(ctx, tx, id, cur, to, note)
}

func (s *Service) setStatus(ctx context.Context, tx *sqlitedb.Tx, id, from, to, note string) (int, error) {
	if _, err := tx.ExecContext(ctx, `UPDATE weather_alerts SET status = ?, updated_at = ?, version = version + 1 WHERE id = ?`, to, s.now().UnixMilli(), id); err != nil {
		return 0, err
	}
	if err := s.history(ctx, tx, id, from, to, note); err != nil {
		return 0, err
	}
	locs, err := s.locationsOf(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	return 1, s.notify(ctx, tx, id, from, to, locs)
}

func (s *Service) history(ctx context.Context, tx *sqlitedb.Tx, id, from, to, note string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO weather_alert_history (alert_id, at, from_status, to_status, note) VALUES (?, ?, ?, ?, ?)`,
		id, s.now().UnixMilli(), from, to, note)
	return err
}

func (s *Service) locationsOf(ctx context.Context, tx *sqlitedb.Tx, alertID string) ([]catalog.Location, error) {
	rows, err := tx.QueryContext(ctx, `SELECT location_id FROM weather_alert_locations WHERE alert_id = ?`, alertID)
	ids, err := store.Collect(rows, err, func(r *sql.Rows) (string, error) {
		var id string
		return id, r.Scan(&id)
	})
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	return s.cat.Locations(ctx, catalog.LocationFilter{IDs: ids})
}

func (s *Service) notify(ctx context.Context, tx *sqlitedb.Tx, id, from, to string, locs []catalog.Location) error {
	if err := s.st.Notify(ctx, tx, store.Change{Kind: "weather_alert", Action: "update", ID: id}); err != nil {
		return err
	}
	if s.Changed == nil {
		return nil
	}
	a, err := s.get(ctx, tx, id)
	if err != nil {
		return err
	}
	return s.Changed(ctx, tx, Change{Alert: a, From: from, To: to, Locations: locs})
}

// Sweep moves warnings along by time: upcoming ones whose onset passed
// become active, those whose expiry passed expire.
func (s *Service) Sweep(ctx context.Context) (int, error) {
	now := s.now().UnixMilli()
	n := 0
	err := s.st.Tx(ctx, "alerts.sweep", func(tx *sqlitedb.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id, status, onset_at, expires_at FROM weather_alerts WHERE status IN ('upcoming', 'active')`)
		type row struct {
			id, status    string
			onset, expiry int64
		}
		list, err := store.Collect(rows, err, func(r *sql.Rows) (row, error) {
			var x row
			return x, r.Scan(&x.id, &x.status, &x.onset, &x.expiry)
		})
		if err != nil {
			return err
		}
		for _, x := range list {
			to := x.status
			switch {
			case x.expiry > 0 && x.expiry <= now:
				to = Expired
			case x.status == Upcoming && x.onset <= now:
				to = Active
			}
			if to == x.status {
				continue
			}
			if _, err := s.setStatus(ctx, tx, x.id, x.status, to, ""); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}

// Rematch links the warnings in force to locations again (after a location
// was added or moved).
func (s *Service) Rematch(ctx context.Context) error {
	locs, err := s.cat.Locations(ctx, catalog.LocationFilter{})
	if err != nil {
		return err
	}
	provs, err := s.cat.Providers(ctx)
	if err != nil {
		return err
	}
	byID := map[string]catalog.Provider{}
	for _, p := range provs {
		byID[p.ID] = p
	}
	return s.st.Tx(ctx, "alerts.rematch", func(tx *sqlitedb.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id, provider_id, country, raw FROM weather_alerts WHERE status IN ('upcoming', 'active')`)
		type row struct{ id, pid, country, raw string }
		list, err := store.Collect(rows, err, func(r *sql.Rows) (row, error) {
			var x row
			return x, r.Scan(&x.id, &x.pid, &x.country, &x.raw)
		})
		if err != nil {
			return err
		}
		for _, x := range list {
			var a weather.Alert
			if json.Unmarshal([]byte(x.raw), &a) != nil {
				continue
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM weather_alert_locations WHERE alert_id = ?`, x.id); err != nil {
				return err
			}
			if _, err := s.match(ctx, tx, x.id, byID[x.pid], x.country, a, locs); err != nil {
				return err
			}
		}
		return nil
	})
}

const alertCols = `a.id, a.provider_id, COALESCE(p.slug, a.provider_id), a.provider_alert_id, a.thread_id, a.country, a.status, a.msg_type, a.sender,
	a.authority, a.event, a.headline, a.description, a.instruction, a.severity, a.certainty, a.urgency, a.level, a.type, a.language, a.web, a.sent_at,
	a.effective_at, a.onset_at, a.expires_at, a.areas, a.translations, a.references_ids, a.first_seen_at, a.last_seen_at, a.missing_since,
	a.updated_at, COALESCE(p.type, '')`

func (s *Service) scan(r interface{ Scan(...any) error }) (Alert, error) {
	var a Alert
	var sent, eff, onset, exp, first, last, missing, updated int64
	var areas, trans, refs, typ string
	if err := r.Scan(&a.ID, &a.ProviderID, &a.Provider, &a.Identifier, &a.ThreadID, &a.Country, &a.Status, &a.MsgType, &a.Sender, &a.Authority,
		&a.Event, &a.Headline, &a.Description, &a.Instruction, &a.Severity, &a.Certainty, &a.Urgency, &a.Level, &a.Type, &a.Language, &a.Web, &sent,
		&eff, &onset, &exp, &areas, &trans, &refs, &first, &last, &missing, &updated, &typ); err != nil {
		return a, err
	}
	a.Areas, a.Translations, a.References = []weather.AlertArea{}, []weather.AlertText{}, []string{}
	_ = json.Unmarshal([]byte(areas), &a.Areas)
	_ = json.Unmarshal([]byte(trans), &a.Translations)
	_ = json.Unmarshal([]byte(refs), &a.References)
	a.Sent = time.UnixMilli(sent).UTC()
	a.Effective, a.Onset, a.Expires, a.MissingSince = tp(eff), tp(onset), tp(exp), tp(missing)
	a.FirstSeenAt, a.LastSeenAt, a.UpdatedAt = time.UnixMilli(first).UTC(), time.UnixMilli(last).UTC(), time.UnixMilli(updated).UTC()
	a.Locations = []AlertLocation{}
	if ad, ok := s.cat.Registry().Get(typ); ok {
		info := ad.Info()
		a.Attribution, a.Notice = info.Attribution, info.Notice
	}
	return a, nil
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (s *Service) get(ctx context.Context, q querier, id string) (Alert, error) {
	a, err := s.scan(q.QueryRowContext(ctx, `SELECT `+alertCols+` FROM weather_alerts a LEFT JOIN providers p ON p.id = a.provider_id WHERE a.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return a, apperr.New(apperr.CodeNotFound, "warning %q not found", id)
	}
	if err != nil {
		return a, err
	}
	list := []Alert{a}
	err = s.fillLocations(ctx, q, list)
	return list[0], err
}

// Get returns a warning by ID.
func (s *Service) Get(ctx context.Context, id string) (Alert, error) {
	return s.get(ctx, s.st.Read(), id)
}

// Filter narrows List.
type Filter struct {
	LocationIDs []string
	// InForce returns only upcoming and active warnings.
	InForce bool
	Since   time.Time
	Limit   int
}

// List lists warnings, most severe and newest first.
func (s *Service) List(ctx context.Context, f Filter) ([]Alert, error) {
	q := `SELECT ` + alertCols + ` FROM weather_alerts a LEFT JOIN providers p ON p.id = a.provider_id WHERE 1 = 1`
	var args []any
	if f.InForce {
		q += ` AND a.status IN ('upcoming', 'active')`
	}
	if f.LocationIDs != nil {
		if len(f.LocationIDs) == 0 {
			return []Alert{}, nil
		}
		q += ` AND a.id IN (SELECT alert_id FROM weather_alert_locations WHERE location_id IN (` + strings.TrimSuffix(strings.Repeat("?, ", len(f.LocationIDs)), ", ") + `))`
		for _, id := range f.LocationIDs {
			args = append(args, id)
		}
	}
	if !f.Since.IsZero() {
		q += ` AND a.sent_at >= ?`
		args = append(args, f.Since.UnixMilli())
	}
	q += ` ORDER BY CASE a.status WHEN 'active' THEN 0 WHEN 'upcoming' THEN 1 ELSE 2 END,
		CASE a.severity WHEN 'extreme' THEN 0 WHEN 'severe' THEN 1 WHEN 'moderate' THEN 2 WHEN 'minor' THEN 3 ELSE 4 END, a.sent_at DESC`
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.st.Read().QueryContext(ctx, q+` LIMIT ?`, append(args, limit)...)
	list, err := store.Collect(rows, err, func(r *sql.Rows) (Alert, error) { return s.scan(r) })
	if err != nil {
		return nil, err
	}
	return list, s.fillLocations(ctx, s.st.Read(), list)
}

func (s *Service) fillLocations(ctx context.Context, q querier, list []Alert) error {
	if len(list) == 0 {
		return nil
	}
	idx := map[string]int{}
	var args []any
	for i, a := range list {
		idx[a.ID] = i
		args = append(args, a.ID)
	}
	rows, err := q.QueryContext(ctx, `SELECT m.alert_id, l.slug, m.match FROM weather_alert_locations m JOIN locations l ON l.id = m.location_id
		WHERE l.removed_at = 0 AND m.alert_id IN (`+strings.TrimSuffix(strings.Repeat("?, ", len(args)), ", ")+`) ORDER BY l.position, l.name`, args...)
	type row struct{ alert, slug, match string }
	links, err := store.Collect(rows, err, func(r *sql.Rows) (row, error) {
		var x row
		return x, r.Scan(&x.alert, &x.slug, &x.match)
	})
	if err != nil {
		return err
	}
	for _, x := range links {
		i := idx[x.alert]
		list[i].Locations = append(list[i].Locations, AlertLocation{Location: x.slug, Match: x.match})
	}
	return nil
}

// HistoryEntry is a status change of a warning.
type HistoryEntry struct {
	At   time.Time `json:"at"`
	From string    `json:"from,omitempty"`
	To   string    `json:"to"`
	Note string    `json:"note,omitempty"`
}

// History lists the status changes of a warning.
func (s *Service) History(ctx context.Context, id string) ([]HistoryEntry, error) {
	rows, err := s.st.Read().QueryContext(ctx, `SELECT at, from_status, to_status, note FROM weather_alert_history WHERE alert_id = ? ORDER BY id`, id)
	return store.Collect(rows, err, func(r *sql.Rows) (HistoryEntry, error) {
		var h HistoryEntry
		var at int64
		err := r.Scan(&at, &h.From, &h.To, &h.Note)
		h.At = time.UnixMilli(at).UTC()
		return h, err
	})
}

func nonNil(a []weather.AlertArea) []weather.AlertArea {
	if a == nil {
		return []weather.AlertArea{}
	}
	return a
}

func nonNilT(a []weather.AlertText) []weather.AlertText {
	if a == nil {
		return []weather.AlertText{}
	}
	return a
}

func nonNilS(a []string) []string {
	if a == nil {
		return []string{}
	}
	return a
}
