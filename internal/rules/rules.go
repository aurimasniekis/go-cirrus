package rules

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/aurimasniekis/go-x/apperr"
	"github.com/aurimasniekis/go-x/sqlitedb"
	"github.com/aurimasniekis/go-x/ulid"

	"github.com/aurimasniekis/go-cirrus/internal/alerts"
	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
	"github.com/aurimasniekis/go-cirrus/internal/wxview"
)

// States of a rule at a location.
const (
	StateUnknown  = "unknown"
	StateInactive = "inactive"
	StatePending  = "pending"
	StateActive   = "active"
)

// Rule is a stored rule.
type Rule struct {
	ID          string     `json:"id"`
	Slug        string     `json:"slug"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Enabled     bool       `json:"enabled"`
	Locations   []string   `json:"locations" doc:"Location slugs; empty: every saved location"`
	Definition  Definition `json:"definition"`
	Severity    string     `json:"severity" enum:"info,minor,moderate,severe,extreme" doc:"How serious a trigger is, for consumers of events"`
	Publish     bool       `json:"publish" doc:"Publish triggered and resolved events"`
	Summary     []string   `json:"summary" doc:"The conditions, in words"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	Version     int64      `json:"version"`
}

// VersionOf implements the API's versioned resources.
func (r Rule) VersionOf() any { return r.Version }

// Input creates or changes a rule.
type Input struct {
	Slug        string     `json:"slug,omitempty" maxLength:"63"`
	Name        string     `json:"name" minLength:"1" maxLength:"100"`
	Description string     `json:"description,omitempty" maxLength:"1000"`
	Enabled     *bool      `json:"enabled,omitempty"`
	Locations   []string   `json:"locations,omitempty" doc:"Location slugs; empty: every saved location"`
	Definition  Definition `json:"definition"`
	Severity    string     `json:"severity,omitempty" enum:"info,minor,moderate,severe,extreme"`
	Publish     *bool      `json:"publish,omitempty"`
}

// State is a rule's state at a location.
type State struct {
	Rule            string     `json:"rule" doc:"Rule slug"`
	Location        string     `json:"location" doc:"Location slug"`
	State           string     `json:"state" enum:"unknown,inactive,pending,active"`
	Since           time.Time  `json:"since"`
	PendingSince    *time.Time `json:"pending_since,omitempty"`
	LastValue       *float64   `json:"last_value,omitempty" doc:"Value of the first metric condition, canonical unit"`
	LastEvaluatedAt *time.Time `json:"last_evaluated_at,omitempty"`
	LastTriggeredAt *time.Time `json:"last_triggered_at,omitempty"`
	LastResolvedAt  *time.Time `json:"last_resolved_at,omitempty"`
	TriggerCount    int        `json:"trigger_count"`
	Details         Evaluation `json:"details"`
}

// Event is a state change, for publishing.
type Event struct {
	Rule     Rule
	Location catalog.Location
	From, To string
	Eval     Evaluation
}

// Inputs give rules the weather they test.
type Inputs interface {
	Current(ctx context.Context, l catalog.Location) (wxview.Current, error)
	Forecast(ctx context.Context, l catalog.Location) (wxview.Forecast, error)
	Alerts(ctx context.Context, l catalog.Location) ([]alerts.Alert, error)
}

// ServiceInputs reads inputs from the weather and warning services, in
// canonical units.
type ServiceInputs struct {
	View     *wxview.Service
	Warnings *alerts.Service
}

// Current implements Inputs.
func (s ServiceInputs) Current(ctx context.Context, l catalog.Location) (wxview.Current, error) {
	return s.View.CurrentIn(ctx, l, weather.CanonicalUnits)
}

// Forecast implements Inputs.
func (s ServiceInputs) Forecast(ctx context.Context, l catalog.Location) (wxview.Forecast, error) {
	return s.View.Forecast(ctx, l, wxview.ForecastOptions{Hours: 240, Days: 10, Canonical: true})
}

// Alerts implements Inputs.
func (s ServiceInputs) Alerts(ctx context.Context, l catalog.Location) ([]alerts.Alert, error) {
	return s.Warnings.List(ctx, alerts.Filter{LocationIDs: []string{l.ID}, InForce: true})
}

// Service keeps and evaluates rules.
type Service struct {
	st     *store.Store
	cat    *catalog.Catalog
	inputs Inputs
	now    func() time.Time
	// Changed is called in the transaction of a state change into or out
	// of active.
	Changed func(ctx context.Context, tx *sqlitedb.Tx, e Event) error
}

// New returns a service.
func New(st *store.Store, cat *catalog.Catalog, in Inputs) *Service {
	return &Service{st: st, cat: cat, inputs: in, now: time.Now}
}

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

const ruleCols = `id, slug, name, description, enabled, locations, definition, severity, publish, created_at, updated_at, version`

func (s *Service) scan(r interface{ Scan(...any) error }, slugs map[string]string) (Rule, error) {
	var x Rule
	var locs, def string
	var created, updated int64
	if err := r.Scan(&x.ID, &x.Slug, &x.Name, &x.Description, &x.Enabled, &locs, &def, &x.Severity, &x.Publish, &created, &updated, &x.Version); err != nil {
		return x, err
	}
	var ids []string
	if err := json.Unmarshal([]byte(locs), &ids); err != nil {
		return x, err
	}
	if err := json.Unmarshal([]byte(def), &x.Definition); err != nil {
		return x, err
	}
	x.Locations = []string{}
	for _, id := range ids {
		if slug, ok := slugs[id]; ok {
			x.Locations = append(x.Locations, slug)
		}
	}
	for _, c := range x.Definition.Conditions {
		x.Summary = append(x.Summary, c.Describe())
	}
	x.CreatedAt, x.UpdatedAt = time.UnixMilli(created).UTC(), time.UnixMilli(updated).UTC()
	return x, nil
}

func (s *Service) slugs(ctx context.Context) (map[string]string, error) {
	locs, err := s.cat.Locations(ctx, catalog.LocationFilter{IncludeRemoved: true})
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, l := range locs {
		out[l.ID] = l.Slug
	}
	return out, nil
}

// List lists rules.
func (s *Service) List(ctx context.Context) ([]Rule, error) {
	slugs, err := s.slugs(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.st.Read().QueryContext(ctx, `SELECT `+ruleCols+` FROM weather_rules ORDER BY name`)
	return store.Collect(rows, err, func(r *sql.Rows) (Rule, error) { return s.scan(r, slugs) })
}

// Get returns a rule by ID or slug.
func (s *Service) Get(ctx context.Context, ref string) (Rule, error) {
	slugs, err := s.slugs(ctx)
	if err != nil {
		return Rule{}, err
	}
	r, err := s.scan(s.st.Read().QueryRowContext(ctx, `SELECT `+ruleCols+` FROM weather_rules WHERE id = ? OR slug = ?`, ref, ref), slugs)
	if errors.Is(err, sql.ErrNoRows) {
		return r, apperr.New(apperr.CodeNotFound, "rule %q not found", ref)
	}
	return r, err
}

func (s *Service) normalize(ctx context.Context, in *Input) ([]string, error) {
	var v apperr.Validation
	in.Name = strings.TrimSpace(in.Name)
	if in.Slug == "" {
		in.Slug = catalog.Slugify(in.Name)
	}
	v.Check(in.Name != "", "name", "must not be empty")
	v.Check(catalog.ValidSlug(in.Slug), "slug", "must be lowercase letters, digits, - or _")
	if in.Severity == "" {
		in.Severity = "info"
	}
	v.Check(slices.Contains([]string{"info", "minor", "moderate", "severe", "extreme"}, in.Severity), "severity", "info, minor, moderate, severe or extreme")
	if err := in.Definition.Validate(); err != nil {
		return nil, err
	}
	ids := []string{}
	for _, ref := range in.Locations {
		l, err := s.cat.ActiveLocation(ctx, ref)
		if err != nil {
			v.Check(false, "locations", "location %q not found", ref)
			continue
		}
		if !slices.Contains(ids, l.ID) { // two names of one location count once
			ids = append(ids, l.ID)
		}
	}
	return ids, v.Err()
}

// Create adds a rule.
func (s *Service) Create(ctx context.Context, in Input) (Rule, error) {
	ids, err := s.normalize(ctx, &in)
	if err != nil {
		return Rule{}, err
	}
	id, err := ulid.NewPrefixed("rul")
	if err != nil {
		return Rule{}, err
	}
	locs, _ := json.Marshal(ids)
	def, _ := json.Marshal(in.Definition)
	err = s.st.Tx(ctx, "rule.create", func(tx *sqlitedb.Tx) error {
		now := tx.NowMillis()
		_, err := tx.ExecContext(ctx, `INSERT INTO weather_rules (id, slug, name, description, enabled, locations, definition, severity, publish,
			created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, in.Slug, in.Name, in.Description, in.Enabled == nil || *in.Enabled,
			string(locs), string(def), in.Severity, in.Publish == nil || *in.Publish, now, now)
		if err != nil && strings.Contains(err.Error(), "UNIQUE") {
			return apperr.New(apperr.CodeAlreadyExists, "a rule with slug %q exists", in.Slug)
		}
		if err != nil {
			return err
		}
		return s.st.Record(ctx, tx, store.Change{Kind: "rule", Action: "create", ID: id, Name: in.Slug, Version: 1})
	})
	if err != nil {
		return Rule{}, err
	}
	return s.Get(ctx, id)
}

// Update changes a rule. Changing its definition resets its states.
func (s *Service) Update(ctx context.Context, ref string, in Input, check func(Rule) error) (Rule, error) {
	cur, err := s.Get(ctx, ref)
	if err != nil {
		return cur, err
	}
	if in.Slug == "" {
		in.Slug = cur.Slug
	}
	ids, err := s.normalize(ctx, &in)
	if err != nil {
		return cur, err
	}
	enabled, publish := cur.Enabled, cur.Publish
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	if in.Publish != nil {
		publish = *in.Publish
	}
	locs, _ := json.Marshal(ids)
	def, _ := json.Marshal(in.Definition)
	oldDef, _ := json.Marshal(cur.Definition)
	err = s.st.Tx(ctx, "rule.update", func(tx *sqlitedb.Tx) error {
		if check != nil {
			if err := check(cur); err != nil {
				return err
			}
		}
		ok, err := store.Changed(ctx, tx, `UPDATE weather_rules SET slug = ?, name = ?, description = ?, enabled = ?, locations = ?, definition = ?,
			severity = ?, publish = ?, updated_at = ?, version = version + 1 WHERE id = ? AND version = ?`, in.Slug, in.Name, in.Description, enabled,
			string(locs), string(def), in.Severity, publish, tx.NowMillis(), cur.ID, cur.Version)
		if err != nil && strings.Contains(err.Error(), "UNIQUE") {
			return apperr.New(apperr.CodeAlreadyExists, "a rule with slug %q exists", in.Slug)
		}
		if err != nil {
			return err
		}
		if !ok {
			return apperr.ErrConflict
		}
		if string(def) != string(oldDef) {
			if _, err := tx.ExecContext(ctx, `DELETE FROM weather_rule_states WHERE rule_id = ?`, cur.ID); err != nil {
				return err
			}
		}
		return s.st.Record(ctx, tx, store.Change{Kind: "rule", Action: "update", ID: cur.ID, Name: in.Slug, Version: cur.Version + 1})
	})
	if err != nil {
		return cur, err
	}
	return s.Get(ctx, cur.ID)
}

// Delete removes a rule with its states and history.
func (s *Service) Delete(ctx context.Context, ref string) error {
	r, err := s.Get(ctx, ref)
	if err != nil {
		return err
	}
	return s.st.Tx(ctx, "rule.delete", func(tx *sqlitedb.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM weather_rules WHERE id = ?`, r.ID); err != nil {
			return err
		}
		return s.st.Record(ctx, tx, store.Change{Kind: "rule", Action: "delete", ID: r.ID, Name: r.Slug})
	})
}

// ConditionResult is the outcome of one condition.
type ConditionResult struct {
	Condition string   `json:"condition" doc:"The condition, in words"`
	Met       *bool    `json:"met" doc:"null: unknown (data missing)"`
	Value     *float64 `json:"value,omitempty" doc:"Value tested, canonical unit"`
	Source    string   `json:"source,omitempty" doc:"Provider the value came from"`
	Reason    string   `json:"reason,omitempty"`
}

// Evaluation is the outcome of a rule at a location.
type Evaluation struct {
	Met        *bool             `json:"met" doc:"null: unknown"`
	Conditions []ConditionResult `json:"conditions"`
	At         time.Time         `json:"at"`
}

type data struct {
	cur      *wxview.Current
	curErr   error
	fc       *wxview.Forecast
	fcErr    error
	alerts   []alerts.Alert
	alertErr error
}

func (s *Service) load(ctx context.Context, d Definition, l catalog.Location) *data {
	out := &data{}
	need := map[string]bool{}
	for _, c := range d.Conditions {
		need[c.Source] = true
	}
	if need[SourceCurrent] {
		cur, err := s.inputs.Current(ctx, l)
		out.cur, out.curErr = &cur, err
	}
	if need[SourceForecast] || need[SourceDaily] {
		fc, err := s.inputs.Forecast(ctx, l)
		out.fc, out.fcErr = &fc, err
	}
	if need[SourceAlerts] {
		out.alerts, out.alertErr = s.inputs.Alerts(ctx, l)
	}
	return out
}

func boolp(b bool) *bool { return &b }

// evaluate tests a definition; resolving applies hysteresis.
func (s *Service) evaluate(d Definition, in *data, resolving bool, now time.Time) Evaluation {
	ev := Evaluation{At: now, Conditions: []ConditionResult{}}
	unknown, anyTrue, anyFalse := false, false, false
	for _, c := range d.Conditions {
		r := evalCondition(c, d, in, resolving, now)
		switch {
		case r.Met == nil:
			unknown = true
		case *r.Met:
			anyTrue = true
		default:
			anyFalse = true
		}
		ev.Conditions = append(ev.Conditions, r)
	}
	if d.Match == "any" {
		switch {
		case anyTrue:
			ev.Met = boolp(true)
		case !unknown:
			ev.Met = boolp(false)
		}
	} else {
		switch {
		case anyFalse:
			ev.Met = boolp(false)
		case !unknown:
			ev.Met = boolp(true)
		}
	}
	return ev
}

func evalCondition(c Condition, d Definition, in *data, resolving bool, now time.Time) ConditionResult {
	r := ConditionResult{Condition: c.Describe()}
	switch c.Source {
	case SourceCurrent:
		if in.curErr != nil || in.cur == nil || in.cur.Freshness == weather.Unavailable {
			r.Reason = "no current conditions"
			return r
		}
		if in.cur.Freshness == weather.Expired {
			r.Reason = "current conditions are expired"
			return r
		}
		if len(c.Conditions) > 0 {
			if in.cur.Condition == "" || in.cur.Condition == weather.ConditionUnknown {
				r.Reason = "no current weather condition"
				return r
			}
			r.Met = boolp(slices.Contains(c.Conditions, in.cur.Condition))
			return r
		}
		mv, ok := in.cur.Values[c.Metric]
		if !ok {
			r.Reason = "no source reports " + string(c.Metric) + " now"
			return r
		}
		if d.MaxAgeMinutes > 0 && now.Sub(mv.Time) > time.Duration(d.MaxAgeMinutes)*time.Minute {
			r.Reason = "the latest value is older than the rule allows"
			return r
		}
		v := mv.Value
		r.Value, r.Source, r.Met = &v, mv.Provider, boolp(c.test(v, resolving))
	case SourceForecast:
		if in.fcErr != nil || in.fc == nil || len(in.fc.Hourly) == 0 {
			r.Reason = "no forecast"
			return r
		}
		r.Source = in.fc.ProviderOf(c.Metric, false)
		until := now.Add(time.Duration(c.WindowHours) * time.Hour)
		var vals []float64
		anyHit := false
		for _, p := range in.fc.Hourly {
			if p.Time.Before(now) || p.Time.After(until) {
				continue
			}
			if len(c.Conditions) > 0 {
				if slices.Contains(c.Conditions, p.Condition) {
					anyHit = true
				}
				vals = append(vals, 0)
				continue
			}
			if v, ok := p.Values[c.Metric]; ok {
				vals = append(vals, v)
				if c.test(v, resolving) {
					anyHit = true
				}
			}
		}
		if len(vals) == 0 {
			r.Reason = "the forecast has no " + string(c.Metric) + " in the window"
			return r
		}
		if len(c.Conditions) > 0 || c.Aggregation == AggAny {
			r.Met = boolp(anyHit)
			return r
		}
		agg := aggregate(c.Aggregation, vals)
		r.Value, r.Met = &agg, boolp(c.test(agg, resolving))
	case SourceDaily:
		if in.fcErr != nil || in.fc == nil || len(in.fc.Daily) <= c.DayOffset {
			r.Reason = "no daily forecast for that day"
			return r
		}
		day := in.fc.Daily[c.DayOffset]
		v, ok := day.Values[c.Metric]
		if !ok {
			r.Reason = "the daily forecast has no " + string(c.Metric)
			return r
		}
		r.Value, r.Source, r.Met = &v, in.fc.ProviderOf(c.Metric, true), boolp(c.test(v, resolving))
	case SourceAlerts:
		if in.alertErr != nil {
			r.Reason = "warnings could not be read"
			return r
		}
		hit := false
		for _, a := range in.alerts {
			if severityRank[a.Severity] >= severityRank[c.MinSeverity] && (len(c.AlertTypes) == 0 || slices.Contains(c.AlertTypes, a.Type)) {
				hit = true
				r.Source = a.Provider
			}
		}
		r.Met = boolp(hit)
	}
	return r
}

func aggregate(agg string, vals []float64) float64 {
	out := vals[0]
	sum := 0.0
	for _, v := range vals {
		sum += v
		switch agg {
		case AggMax:
			out = math.Max(out, v)
		case AggMin:
			out = math.Min(out, v)
		}
	}
	switch agg {
	case AggSum:
		return sum
	case AggMean:
		return sum / float64(len(vals))
	}
	return out
}

// TestResult is a rule tried at a location without effects.
type TestResult struct {
	Location   string     `json:"location"`
	Evaluation Evaluation `json:"evaluation"`
	// WouldBe is the state the rule would enter from inactive.
	WouldBe string `json:"would_be" enum:"unknown,inactive,pending,active"`
}

// Test evaluates a definition now at locations, storing and publishing
// nothing.
func (s *Service) Test(ctx context.Context, d Definition, locationRefs []string) ([]TestResult, error) {
	if err := d.Validate(); err != nil {
		return nil, err
	}
	locs, err := s.targets(ctx, locationRefs)
	if err != nil {
		return nil, err
	}
	now := s.now()
	out := []TestResult{}
	for _, l := range locs {
		ev := s.evaluate(d, s.load(ctx, d, l), false, now)
		would := StateUnknown
		if ev.Met != nil {
			would = StateInactive
			if *ev.Met {
				would = StateActive
				if d.ForMinutes > 0 {
					would = StatePending
				}
			}
		}
		out = append(out, TestResult{Location: l.Slug, Evaluation: ev, WouldBe: would})
	}
	return out, nil
}

func (s *Service) targets(ctx context.Context, refs []string) ([]catalog.Location, error) {
	if len(refs) == 0 {
		return s.cat.Locations(ctx, catalog.LocationFilter{Kind: catalog.KindSaved})
	}
	var out []catalog.Location
	for _, ref := range refs {
		l, err := s.cat.ActiveLocation(ctx, ref)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}

type stored struct {
	state                         string
	since, pending, trig, resolve int64
	count                         int
}

// Evaluate runs every enabled rule (of one location, when given) and
// applies state changes.
func (s *Service) Evaluate(ctx context.Context, locationID string) error {
	list, err := s.List(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, r := range list {
		if !r.Enabled {
			continue
		}
		locs, err := s.targets(ctx, r.Locations)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, l := range locs {
			if locationID != "" && l.ID != locationID {
				continue
			}
			if err := s.step(ctx, r, l); store.Denied(err) {
				return err // the same for every other rule
			} else if err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

func (s *Service) step(ctx context.Context, r Rule, l catalog.Location) error {
	now := s.now()
	in := s.load(ctx, r.Definition, l)
	return s.st.Tx(ctx, "rule.evaluate", func(tx *sqlitedb.Tx) error {
		var cur stored
		err := tx.QueryRowContext(ctx, `SELECT state, since, pending_since, last_triggered_at, last_resolved_at, trigger_count FROM weather_rule_states
			WHERE rule_id = ? AND location_id = ?`, r.ID, l.ID).Scan(&cur.state, &cur.since, &cur.pending, &cur.trig, &cur.resolve, &cur.count)
		if errors.Is(err, sql.ErrNoRows) {
			cur = stored{state: StateUnknown, since: now.UnixMilli()}
		} else if err != nil {
			return err
		}
		ev := s.evaluate(r.Definition, in, cur.state == StateActive, now)
		next := cur
		switch {
		case ev.Met == nil:
			// Without data an active rule stays active (it cannot be shown
			// to have resolved); others become unknown.
			if cur.state != StateActive {
				next.state, next.pending = StateUnknown, 0
			}
		case *ev.Met:
			switch cur.state {
			case StateActive:
			case StatePending:
				if now.Sub(time.UnixMilli(cur.pending)) >= time.Duration(r.Definition.ForMinutes)*time.Minute {
					next.state = StateActive
				}
			default:
				if r.Definition.ForMinutes > 0 {
					next.state, next.pending = StatePending, now.UnixMilli()
				} else {
					next.state = StateActive
				}
			}
			cool := time.Duration(r.Definition.CooldownMinutes) * time.Minute
			if next.state == StateActive && cur.state != StateActive && cur.trig > 0 && now.Sub(time.UnixMilli(cur.trig)) < cool {
				// Within the cooldown: hold (pending) without triggering.
				next.state = StatePending
				if next.pending == 0 {
					next.pending = now.UnixMilli()
				}
			}
		default:
			next.state, next.pending = StateInactive, 0
		}
		if next.state != cur.state {
			next.since = now.UnixMilli()
		}
		triggered := next.state == StateActive && cur.state != StateActive
		resolved := cur.state == StateActive && next.state == StateInactive
		if triggered {
			next.trig, next.count, next.pending = now.UnixMilli(), cur.count+1, 0
		}
		if resolved {
			next.resolve = now.UnixMilli()
		}
		var value *float64
		for _, c := range ev.Conditions {
			if c.Value != nil {
				value = c.Value
				break
			}
		}
		details, _ := json.Marshal(ev)
		if _, err := tx.ExecContext(ctx, `INSERT INTO weather_rule_states (rule_id, location_id, state, since, pending_since, last_value, last_evaluated_at,
			last_triggered_at, last_resolved_at, trigger_count, details) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (rule_id, location_id) DO UPDATE SET state = excluded.state, since = excluded.since, pending_since = excluded.pending_since,
			last_value = excluded.last_value, last_evaluated_at = excluded.last_evaluated_at, last_triggered_at = excluded.last_triggered_at,
			last_resolved_at = excluded.last_resolved_at, trigger_count = excluded.trigger_count, details = excluded.details`,
			r.ID, l.ID, next.state, next.since, next.pending, value, now.UnixMilli(), next.trig, next.resolve, next.count, string(details)); err != nil {
			return err
		}
		if next.state == cur.state {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO weather_rule_history (rule_id, location_id, at, from_state, to_state, value, details)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, r.ID, l.ID, now.UnixMilli(), cur.state, next.state, value, string(details)); err != nil {
			return err
		}
		if err := s.st.Notify(ctx, tx, store.Change{Kind: "rule_state", Action: "update", ID: r.ID}); err != nil {
			return err
		}
		if (triggered || resolved) && s.Changed != nil {
			return s.Changed(ctx, tx, Event{Rule: r, Location: l, From: cur.state, To: next.state, Eval: ev})
		}
		return nil
	})
}

// States lists the states of rules (of one rule, when given).
func (s *Service) States(ctx context.Context, ruleRef, locationID string) ([]State, error) {
	q := `SELECT r.slug, l.slug, s.state, s.since, s.pending_since, s.last_value, s.last_evaluated_at, s.last_triggered_at, s.last_resolved_at,
		s.trigger_count, s.details FROM weather_rule_states s JOIN weather_rules r ON r.id = s.rule_id JOIN locations l ON l.id = s.location_id
		WHERE l.removed_at = 0`
	var args []any
	if ruleRef != "" {
		q += ` AND (r.id = ? OR r.slug = ?)`
		args = append(args, ruleRef, ruleRef)
	}
	if locationID != "" {
		q += ` AND s.location_id = ?`
		args = append(args, locationID)
	}
	rows, err := s.st.Read().QueryContext(ctx, q+` ORDER BY r.name, l.position`, args...)
	return store.Collect(rows, err, func(r *sql.Rows) (State, error) {
		var st State
		var since, pending, eval, trig, res int64
		var val sql.NullFloat64
		var details string
		err := r.Scan(&st.Rule, &st.Location, &st.State, &since, &pending, &val, &eval, &trig, &res, &st.TriggerCount, &details)
		st.Since = time.UnixMilli(since).UTC()
		st.PendingSince, st.LastEvaluatedAt, st.LastTriggeredAt, st.LastResolvedAt = tp(pending), tp(eval), tp(trig), tp(res)
		if val.Valid {
			st.LastValue = &val.Float64
		}
		_ = json.Unmarshal([]byte(details), &st.Details)
		if st.Details.Conditions == nil {
			st.Details.Conditions = []ConditionResult{}
		}
		return st, err
	})
}

// HistoryEntry is a state change of a rule.
type HistoryEntry struct {
	Rule     string    `json:"rule"`
	Location string    `json:"location"`
	At       time.Time `json:"at"`
	From     string    `json:"from"`
	To       string    `json:"to"`
	Value    *float64  `json:"value,omitempty"`
	// Evaluation is what the rule saw when the state changed: each
	// condition, its value, its source and why it was unknown.
	Evaluation *Evaluation `json:"evaluation,omitempty"`
}

// History lists state changes, newest first.
func (s *Service) History(ctx context.Context, ruleRef string, limit int) ([]HistoryEntry, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	q := `SELECT r.slug, COALESCE(l.slug, h.location_id), h.at, h.from_state, h.to_state, h.value, h.details FROM weather_rule_history h
		JOIN weather_rules r ON r.id = h.rule_id LEFT JOIN locations l ON l.id = h.location_id`
	var args []any
	if ruleRef != "" {
		q += ` WHERE r.id = ? OR r.slug = ?`
		args = append(args, ruleRef, ruleRef)
	}
	rows, err := s.st.Read().QueryContext(ctx, q+` ORDER BY h.id DESC LIMIT ?`, append(args, limit)...)
	return store.Collect(rows, err, func(r *sql.Rows) (HistoryEntry, error) {
		var h HistoryEntry
		var at int64
		var val sql.NullFloat64
		var details string
		err := r.Scan(&h.Rule, &h.Location, &at, &h.From, &h.To, &val, &details)
		h.At = time.UnixMilli(at).UTC()
		if val.Valid {
			h.Value = &val.Float64
		}
		var ev Evaluation
		if json.Unmarshal([]byte(details), &ev) == nil && len(ev.Conditions) > 0 {
			h.Evaluation = &ev
		}
		return h, err
	})
}

func tp(v int64) *time.Time {
	if v == 0 {
		return nil
	}
	t := time.UnixMilli(v).UTC()
	return &t
}
