package publish

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/aurimasniekis/go-x/sqlitedb"

	"github.com/aurimasniekis/go-cirrus/internal/alerts"
	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/rules"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
	"github.com/aurimasniekis/go-cirrus/internal/wxview"
)

// LocationData is a location as events show it.
type LocationData struct {
	ID        string   `json:"id"`
	Slug      string   `json:"slug"`
	Name      string   `json:"name"`
	Timezone  string   `json:"timezone"`
	Latitude  *float64 `json:"latitude,omitempty" doc:"Absent for private locations; rounded for approximate ones"`
	Longitude *float64 `json:"longitude,omitempty"`
	Tags      []string `json:"tags"`
}

// LocationOf shapes a location for an event.
func LocationOf(l catalog.Location) LocationData {
	lat, lon := l.PublicCoordinates(l.Privacy)
	return LocationData{ID: l.ID, Slug: l.Slug, Name: l.Name, Timezone: l.Timezone, Latitude: lat, Longitude: lon, Tags: l.Tags}
}

// AlertData is a warning as published. Text is as issued.
type AlertData struct {
	Location    LocationData `json:"location"`
	ID          string       `json:"id"`
	Identifier  string       `json:"identifier"`
	ThreadID    string       `json:"thread_id"`
	Status      string       `json:"status"`
	Previous    string       `json:"previous_status,omitempty"`
	Event       string       `json:"event"`
	Headline    string       `json:"headline,omitempty"`
	Description string       `json:"description,omitempty"`
	Instruction string       `json:"instruction,omitempty"`
	Severity    string       `json:"severity"`
	Level       string       `json:"level,omitempty"`
	Type        string       `json:"type,omitempty"`
	Language    string       `json:"language,omitempty"`
	Authority   string       `json:"authority" doc:"Issuing service"`
	Sent        time.Time    `json:"sent" doc:"Time of issue"`
	Onset       *time.Time   `json:"onset,omitempty"`
	Expires     *time.Time   `json:"expires,omitempty"`
	Web         string       `json:"web,omitempty"`
	Provider    string       `json:"provider"`
	Attribution string       `json:"attribution"`
	Notice      string       `json:"notice,omitempty"`
}

// AlertChanged publishes a warning's status change to each location it
// covers.
func (p *Publisher) AlertChanged(ctx context.Context, tx *sqlitedb.Tx, c alerts.Change) error {
	// Only what a consumer could have seen in force is updated or ended: a
	// warning first read when it was already over (an ended or superseded
	// one still in the feed) publishes nothing.
	action := ""
	switch {
	case alerts.InForce(c.To) && (c.From == "" || c.From == alerts.Withdrawn):
		action = "issued"
	case alerts.InForce(c.To):
		action = "updated"
	case !alerts.InForce(c.From):
	case c.To == alerts.Superseded:
		action = "updated"
	default:
		action = "ended"
	}
	if action == "" {
		return nil
	}
	a := c.Alert
	for i := range c.Locations {
		l := c.Locations[i]
		data := AlertData{Location: LocationOf(l), ID: a.ID, Identifier: a.Identifier, ThreadID: a.ThreadID, Status: c.To, Previous: c.From,
			Event: a.Event, Headline: a.Headline, Description: a.Description, Instruction: a.Instruction, Severity: a.Severity, Level: a.Level,
			Type: a.Type, Language: a.Language, Authority: a.Authority, Sent: a.Sent, Onset: a.Onset, Expires: a.Expires, Web: a.Web,
			Provider: a.Provider, Attribution: a.Attribution, Notice: a.Notice}
		summary := fmt.Sprintf("%s: %s (%s) — %s", l.Name, a.Event, a.Severity, c.To)
		if err := p.Emit(ctx, tx, Event{Domain: DomainAlert, Action: action, Location: &l, RefID: a.ID, Summary: summary, Data: data}); err != nil {
			return err
		}
	}
	return nil
}

// RuleData is a rule trigger or resolution as published.
type RuleData struct {
	Location   LocationData            `json:"location"`
	Rule       string                  `json:"rule" doc:"Rule slug"`
	RuleName   string                  `json:"rule_name"`
	Severity   string                  `json:"severity"`
	State      string                  `json:"state"`
	Previous   string                  `json:"previous_state"`
	Conditions []rules.ConditionResult `json:"conditions"`
}

// RuleChanged publishes a rule's trigger or resolution, if the rule
// publishes.
func (p *Publisher) RuleChanged(ctx context.Context, tx *sqlitedb.Tx, e rules.Event) error {
	if !e.Rule.Publish {
		return nil
	}
	action := "resolved"
	if e.To == rules.StateActive {
		action = "triggered"
	}
	l := e.Location
	data := RuleData{Location: LocationOf(l), Rule: e.Rule.Slug, RuleName: e.Rule.Name, Severity: e.Rule.Severity, State: e.To, Previous: e.From,
		Conditions: e.Eval.Conditions}
	return p.Emit(ctx, tx, Event{Domain: DomainRule, Action: action, Location: &l, RefID: e.Rule.ID,
		Summary: fmt.Sprintf("%s: %s %s", l.Name, e.Rule.Name, action), Data: data})
}

// ProviderData is a provider health change as published.
type ProviderData struct {
	Provider string `json:"provider"`
	Name     string `json:"name"`
	Health   string `json:"health"`
	Previous string `json:"previous_health"`
	Error    string `json:"error,omitempty"`
}

// ProviderHealth publishes a provider becoming failing or recovering.
func (p *Publisher) ProviderHealth(ctx context.Context, pr catalog.Provider, before, after string, cause error) error {
	action := ""
	switch {
	case after == catalog.HealthFailing:
		action = "failing"
	case after == catalog.HealthOK && before == catalog.HealthFailing:
		action = "recovered"
	}
	if action == "" {
		return nil
	}
	data := ProviderData{Provider: pr.Slug, Name: pr.Name, Health: after, Previous: before}
	if cause != nil {
		data.Error = truncate(cause.Error(), 300)
	}
	return p.st.Tx(ctx, "publish.provider", func(tx *sqlitedb.Tx) error {
		return p.Emit(ctx, tx, Event{Domain: DomainProvider, Action: action, Key: pr.Slug, RefID: pr.ID,
			Summary: fmt.Sprintf("%s is %s", pr.Name, action), Data: data})
	})
}

// ForecastData is a new forecast as published.
type ForecastData struct {
	Location    LocationData   `json:"location"`
	Provider    string         `json:"provider"`
	Model       string         `json:"model,omitempty"`
	IssuedAt    *time.Time     `json:"issued_at,omitempty"`
	RetrievedAt time.Time      `json:"retrieved_at"`
	Today       *wxview.Day    `json:"today,omitempty" doc:"Today's forecast, canonical units"`
	Next        []wxview.Day   `json:"next_days" doc:"The following days, canonical units"`
	Attribution string         `json:"attribution"`
	Hourly      []wxview.Point `json:"next_hours" doc:"The next 12 hours, canonical units"`
}

// ForecastUpdated publishes a provider's new forecast for a location.
func (p *Publisher) ForecastUpdated(ctx context.Context, l catalog.Location, pr catalog.Provider, fc wxview.Forecast) error {
	data := ForecastData{Location: LocationOf(l), Provider: pr.Slug, Model: fc.Model, IssuedAt: fc.IssuedAt, RetrievedAt: fc.RetrievedAt,
		Attribution: pr.Info.Attribution, Next: []wxview.Day{}, Hourly: fc.Hourly}
	if len(data.Hourly) > 12 {
		data.Hourly = data.Hourly[:12]
	}
	for i, d := range fc.Daily {
		if i == 0 {
			day := d
			data.Today = &day
		} else if i <= 3 {
			data.Next = append(data.Next, d)
		}
	}
	return p.st.Tx(ctx, "publish.forecast", func(tx *sqlitedb.Tx) error {
		return p.Emit(ctx, tx, Event{Domain: DomainWeather, Action: "forecast_updated", Location: &l, RefID: pr.ID,
			Summary: fmt.Sprintf("%s: new forecast from %s", l.Name, pr.Name), Data: data})
	})
}

// ConditionsData is a significant change of current weather.
type ConditionsData struct {
	Location      LocationData                          `json:"location"`
	Condition     weather.Condition                     `json:"condition"`
	ConditionText string                                `json:"condition_text,omitempty"`
	Previous      weather.Condition                     `json:"previous_condition,omitempty"`
	Time          *time.Time                            `json:"time,omitempty"`
	Values        map[weather.Metric]wxview.MetricValue `json:"values" doc:"Canonical units, each with its source"`
}

// conditionHold is the least time between two condition-change events of
// a location, so a condition that flickers is not published each time.
const conditionHold = 30 * time.Minute

// precipitationThreshold is the hourly precipitation (mm) that counts as
// precipitating.
const precipitationThreshold = 0.1

// CurrentChanged compares a location's current conditions with what was
// last published and publishes significant changes: the condition, and
// precipitation starting or stopping.
func (p *Publisher) CurrentChanged(ctx context.Context, l catalog.Location, cur wxview.Current) error {
	if cur.Freshness != weather.Fresh || cur.Condition == "" {
		return nil
	}
	precip := cur.Condition.Wet()
	// A precipitation amount, measured or modeled, outranks the condition
	// text (a gauge measuring nothing under "light rain" means dry).
	if v, ok := cur.Values[weather.Precipitation]; ok {
		precip = v.Value >= precipitationThreshold
	}
	now := p.Now()
	return p.st.Tx(ctx, "publish.current", func(tx *sqlitedb.Tx) error {
		var cond string
		var wasWet bool
		var condAt int64
		err := tx.QueryRowContext(ctx, `SELECT condition, precipitating, condition_at FROM location_event_state WHERE location_id = ?`, l.ID).
			Scan(&cond, &wasWet, &condAt)
		first := errors.Is(err, sql.ErrNoRows)
		if err != nil && !first {
			return err
		}
		data := ConditionsData{Location: LocationOf(l), Condition: cur.Condition, ConditionText: cur.ConditionText, Previous: weather.Condition(cond),
			Time: cur.Time, Values: cur.Values}
		newCond, newCondAt := cond, condAt
		// The first conditions seen are a baseline, not a change.
		if !first && cur.Condition != weather.Condition(cond) && now.Sub(time.UnixMilli(condAt)) >= conditionHold {
			if err := p.Emit(ctx, tx, Event{Domain: DomainWeather, Action: "conditions_changed", Location: &l,
				Summary: fmt.Sprintf("%s: %s → %s", l.Name, weather.Condition(cond).Label(), cur.Condition.Label()), Data: data}); err != nil {
				return err
			}
			newCond, newCondAt = string(cur.Condition), now.UnixMilli()
		}
		if first {
			newCond, newCondAt = string(cur.Condition), now.UnixMilli()
		}
		if !first && precip != wasWet {
			action, what := "precipitation_stopped", "precipitation stopped"
			if precip {
				action, what = "precipitation_started", "precipitation started"
			}
			if err := p.Emit(ctx, tx, Event{Domain: DomainWeather, Action: action, Location: &l, Summary: l.Name + ": " + what, Data: data}); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO location_event_state (location_id, condition, precipitating, condition_at, precipitation_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (location_id) DO UPDATE SET condition = excluded.condition, precipitating = excluded.precipitating,
			condition_at = excluded.condition_at, precipitation_at = CASE WHEN location_event_state.precipitating != excluded.precipitating
			THEN excluded.precipitation_at ELSE location_event_state.precipitation_at END, updated_at = excluded.updated_at`,
			l.ID, newCond, precip, newCondAt, now.UnixMilli(), now.UnixMilli())
		return err
	})
}
