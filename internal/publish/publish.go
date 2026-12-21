// Package publish turns what happens in Cirrus into events: significant
// weather changes, official warnings, rule triggers and provider health.
// Each event is written in the transaction of the change that caused it,
// to the outbox (relayed to Pulse) and to the delivery queue of matching
// webhooks, so none is lost and none is sent for a change that rolled back.
//
// Subjects follow Pulse's grammar: <prefix>.<domain>.<action>.<key>, such
// as evt.cirrus.rule.triggered.home, where the key is the location slug
// (or the provider slug for provider events). Coordinates in payloads
// follow the location's privacy setting.
package publish

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/aurimasniekis/go-x/outbox"
	"github.com/aurimasniekis/go-x/sqlitedb"
	"github.com/aurimasniekis/go-x/ulid"

	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/settings"
	"github.com/aurimasniekis/go-cirrus/internal/store"
)

// Domains of events.
const (
	DomainWeather  = "weather"
	DomainAlert    = "alert"
	DomainRule     = "rule"
	DomainProvider = "provider"
)

// TypeInfo documents one event type.
type TypeInfo struct {
	Type        string `json:"type" doc:"CloudEvents type, such as cirrus.rule.triggered.v1"`
	Name        string `json:"name" doc:"Short name used in webhook filters, such as rule.triggered"`
	Subject     string `json:"subject" doc:"Subject pattern; <prefix> is the configured prefix"`
	Description string `json:"description"`
}

// Types is the catalog of published events.
//
//nolint:gochecknoglobals // read-only catalog
var Types = []TypeInfo{
	{"cirrus.weather.conditions_changed.v1", "weather.conditions_changed", "<prefix>.weather.conditions_changed.<location>",
		"The current weather condition of a location changed (such as cloudy to snow)."},
	{"cirrus.weather.precipitation_started.v1", "weather.precipitation_started", "<prefix>.weather.precipitation_started.<location>",
		"Precipitation began at a location, by measurement or modeled current conditions."},
	{"cirrus.weather.precipitation_stopped.v1", "weather.precipitation_stopped", "<prefix>.weather.precipitation_stopped.<location>",
		"Precipitation ended at a location."},
	{"cirrus.weather.forecast_updated.v1", "weather.forecast_updated", "<prefix>.weather.forecast_updated.<location>",
		"A provider issued a new forecast for a location (identical re-fetches publish nothing)."},
	{"cirrus.alert.issued.v1", "alert.issued", "<prefix>.alert.issued.<location>", "An official warning covering the location was issued."},
	{"cirrus.alert.updated.v1", "alert.updated", "<prefix>.alert.updated.<location>", "A warning changed status (upcoming to active, or superseded by an update)."},
	{"cirrus.alert.ended.v1", "alert.ended", "<prefix>.alert.ended.<location>",
		"A warning expired, was ended by an all-clear, was cancelled by its issuer, or was withdrawn from the feed (status says which)."},
	{"cirrus.rule.triggered.v1", "rule.triggered", "<prefix>.rule.triggered.<location>", "A rule's conditions started holding at a location."},
	{"cirrus.rule.resolved.v1", "rule.resolved", "<prefix>.rule.resolved.<location>", "A rule's conditions stopped holding at a location."},
	{"cirrus.provider.failing.v1", "provider.failing", "<prefix>.provider.failing.<provider>", "Requests to a provider started failing repeatedly."},
	{"cirrus.provider.recovered.v1", "provider.recovered", "<prefix>.provider.recovered.<provider>", "A failing provider answered again."},
	{"cirrus.webhook.test.v1", "webhook.test", "", "Sent by the Test button of a webhook; never to Pulse."},
}

// Event is one event to publish.
type Event struct {
	// Domain and Action make the name (rule.triggered).
	Domain, Action string
	// Location is the location it concerns, if any; Key replaces the
	// location slug in the subject otherwise (a provider slug).
	Location *catalog.Location
	Key      string
	// RefID is the ID of the rule, warning or provider concerned.
	RefID string
	// Summary is a short line for the events screen.
	Summary string
	Data    any
	Time    time.Time
}

// Name is domain.action.
func (e Event) Name() string { return e.Domain + "." + e.Action }

// Type is the CloudEvents type.
func (e Event) Type() string { return "cirrus." + e.Name() + ".v1" }

// Envelope is the body of a webhook delivery: the CloudEvents attributes
// Pulse also sets, around the data.
type Envelope struct {
	ID          string    `json:"id"`
	Source      string    `json:"source"`
	Type        string    `json:"type"`
	Subject     string    `json:"subject"`
	Time        time.Time `json:"time"`
	SpecVersion string    `json:"specversion"`
	Data        any       `json:"data"`
}

// Publisher writes events.
type Publisher struct {
	st    *store.Store
	log   *slog.Logger
	relay *outbox.Relay
	// Webhooks are woken after a commit that queued deliveries.
	wakeWebhooks func()
	// Now is the clock (tests).
	Now func() time.Time
}

// NewPublisher returns a publisher.
func NewPublisher(st *store.Store, log *slog.Logger) *Publisher {
	return &Publisher{st: st, log: log, Now: time.Now}
}

// SetRelay makes enqueued messages publish without waiting for a timer.
func (p *Publisher) SetRelay(r *outbox.Relay) { p.relay = r }

// SubjectToken makes a string safe as one subject token.
func SubjectToken(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "_"
	}
	return b.String()
}

// Subject returns an event's subject under a prefix.
func Subject(prefix string, e Event) string {
	key := e.Key
	if e.Location != nil {
		key = e.Location.Slug
	}
	return prefix + "." + e.Domain + "." + SubjectToken(e.Action) + "." + SubjectToken(key)
}

// Emit writes an event to Pulse's outbox and to matching webhooks.
func (p *Publisher) Emit(ctx context.Context, tx *sqlitedb.Tx, e Event) error {
	ps, err := settings.Get[settings.Pulse](ctx, tx)
	if err != nil {
		return err
	}
	if e.Time.IsZero() {
		e.Time = p.Now()
	}
	id, err := ulid.NewPrefixed("pev")
	if err != nil {
		return err
	}
	subject := Subject(ps.Prefix, e)
	data, err := json.Marshal(e.Data)
	if err != nil {
		return err
	}
	pulseState := "skipped"
	if ps.Enabled && pulseWants(ps, e) {
		if _, err := outbox.Enqueue(ctx, tx, outbox.Message{ID: id, Subject: subject, Type: e.Type(), Payload: data,
			Headers: map[string]string{"time": e.Time.UTC().Format(time.RFC3339Nano)}}, outbox.WithRelay(p.relay)); err != nil {
			return err
		}
		pulseState = "queued"
	}
	hooks, err := p.matchingWebhooks(ctx, tx, e)
	if err != nil {
		return err
	}
	if len(hooks) > 0 {
		body, err := json.Marshal(Envelope{ID: id, Source: "cirrus", Type: e.Type(), Subject: subject, Time: e.Time.UTC(), SpecVersion: "1.0",
			Data: json.RawMessage(data)})
		if err != nil {
			return err
		}
		for _, h := range hooks {
			did, err := ulid.NewPrefixed("whd")
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO webhook_deliveries (id, webhook_id, event_id, event_type, payload, status, next_attempt_at, created_at)
				VALUES (?, ?, ?, ?, ?, 'pending', ?, ?) ON CONFLICT (webhook_id, event_id) DO NOTHING`,
				did, h, id, e.Name(), body, tx.NowMillis(), tx.NowMillis()); err != nil {
				return err
			}
		}
		if p.wakeWebhooks != nil {
			tx.AfterCommit(p.wakeWebhooks)
		}
	}
	locID := ""
	if e.Location != nil {
		locID = e.Location.ID
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO published_events (id, type, subject, location_id, ref_id, summary, pulse, webhooks, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, e.Type(), subject, locID, e.RefID, truncate(e.Summary, 300), pulseState, len(hooks), tx.NowMillis())
	if err != nil {
		return err
	}
	return p.st.Notify(ctx, tx, store.Change{Kind: "published_event", Action: "create", ID: id})
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func pulseWants(ps settings.Pulse, e Event) bool {
	switch e.Domain {
	case DomainWeather:
		return ps.WeatherEvents
	case DomainAlert:
		return ps.AlertEvents
	case DomainRule:
		return ps.RuleEvents
	case DomainProvider:
		return ps.SystemEvents
	}
	return false
}

func (p *Publisher) matchingWebhooks(ctx context.Context, tx *sqlitedb.Tx, e Event) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, locations, event_types FROM webhooks WHERE enabled = 1`)
	type hook struct {
		id               string
		locations, types []string
	}
	list, err := store.Collect(rows, err, func(r *sql.Rows) (hook, error) {
		var h hook
		var locs, types string
		if err := r.Scan(&h.id, &locs, &types); err != nil {
			return h, err
		}
		_ = json.Unmarshal([]byte(locs), &h.locations)
		_ = json.Unmarshal([]byte(types), &h.types)
		return h, nil
	})
	if err != nil {
		return nil, err
	}
	var out []string
	for _, h := range list {
		if !MatchesType(h.types, e.Name()) {
			continue
		}
		if len(h.locations) > 0 {
			if e.Location == nil {
				continue
			}
			names := append([]string{e.Location.Slug}, e.Location.Aliases...)
			if !slices.ContainsFunc(names, func(n string) bool { return slices.Contains(h.locations, n) }) {
				continue
			}
		}
		out = append(out, h.id)
	}
	return out, nil
}

// MatchesType reports whether a name such as alert.issued matches filters
// such as alert.* (empty: everything but webhook.test).
func MatchesType(filters []string, name string) bool {
	if len(filters) == 0 {
		return name != "webhook.test"
	}
	for _, f := range filters {
		if ok, _ := path.Match(f, name); ok {
			return true
		}
	}
	return false
}

// Published is an event in the log of published events.
type Published struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	Subject   string    `json:"subject"`
	Location  string    `json:"location,omitempty" doc:"Location slug"`
	RefID     string    `json:"ref_id,omitempty"`
	Summary   string    `json:"summary"`
	Pulse     string    `json:"pulse" enum:"queued,skipped"`
	Webhooks  int       `json:"webhooks" doc:"Deliveries queued"`
	CreatedAt time.Time `json:"created_at"`
}

// List returns published events, newest first.
func (p *Publisher) List(ctx context.Context, locationID string, limit int) ([]Published, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := `SELECT e.id, e.type, e.subject, COALESCE(l.slug, ''), e.ref_id, e.summary, e.pulse, e.webhooks, e.created_at FROM published_events e
		LEFT JOIN locations l ON l.id = e.location_id`
	var args []any
	if locationID != "" {
		q += ` WHERE e.location_id = ?`
		args = append(args, locationID)
	}
	rows, err := p.st.Read().QueryContext(ctx, q+` ORDER BY e.created_at DESC, e.rowid DESC LIMIT ?`, append(args, limit)...)
	return store.Collect(rows, err, func(r *sql.Rows) (Published, error) {
		var x Published
		var at int64
		err := r.Scan(&x.ID, &x.Type, &x.Subject, &x.Location, &x.RefID, &x.Summary, &x.Pulse, &x.Webhooks, &at)
		x.CreatedAt = time.UnixMilli(at).UTC()
		return x, err
	})
}
