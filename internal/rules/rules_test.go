package rules_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/aurimasniekis/go-x/audit"
	"github.com/aurimasniekis/go-x/sqlitedb"

	"github.com/aurimasniekis/go-cirrus/internal/alerts"
	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/fetch"
	"github.com/aurimasniekis/go-cirrus/internal/provider/builtin"
	"github.com/aurimasniekis/go-cirrus/internal/rules"
	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/storetest"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
	"github.com/aurimasniekis/go-cirrus/internal/wxview"
)

type fake struct {
	temp   *float64
	fresh  weather.Freshness
	rain   []float64
	alerts []alerts.Alert
	now    *time.Time
}

func (f *fake) Current(context.Context, catalog.Location) (wxview.Current, error) {
	c := wxview.Current{Freshness: f.fresh, Values: map[weather.Metric]wxview.MetricValue{}}
	if f.temp != nil {
		c.Values[weather.Temperature] = wxview.MetricValue{Value: *f.temp, Provider: "meteo-lt", Time: *f.now}
	}
	return c, nil
}

func (f *fake) Forecast(context.Context, catalog.Location) (wxview.Forecast, error) {
	fc := wxview.Forecast{Source: wxview.Source{Provider: "open-meteo"}}
	for i, r := range f.rain {
		fc.Hourly = append(fc.Hourly, wxview.Point{Time: f.now.Add(time.Duration(i+1) * time.Hour), IntervalSeconds: 3600,
			Values: map[weather.Metric]float64{weather.Precipitation: r}})
	}
	return fc, nil
}

func (f *fake) Alerts(context.Context, catalog.Location) ([]alerts.Alert, error) {
	return f.alerts, nil
}

type env struct {
	ctx    context.Context
	svc    *rules.Service
	in     *fake
	now    time.Time
	events []rules.Event
	loc    catalog.Location
}

func setup(t *testing.T) *env {
	st := storetest.Open(t)
	cat := catalog.New(st, builtin.Registry(), fetch.New(fetch.Options{}), slog.New(slog.DiscardHandler))
	e := &env{ctx: store.Unconfirmed(store.WithActor(context.Background(), audit.Actor{Kind: audit.KindUser, ID: "u", Name: "u"})),
		now: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)}
	e.in = &fake{fresh: weather.Fresh, now: &e.now}
	e.svc = rules.New(st, cat, e.in)
	e.svc.SetClock(func() time.Time { return e.now })
	e.svc.Changed = func(_ context.Context, _ *sqlitedb.Tx, ev rules.Event) error {
		e.events = append(e.events, ev)
		return nil
	}
	var err error
	e.loc, err = cat.CreateLocation(e.ctx, catalog.LocationInput{Name: "Home", Latitude: 54.68, Longitude: 25.28, Timezone: "Europe/Vilnius"})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *env) set(v float64) { e.in.temp = &v }

func (e *env) state(t *testing.T, slug string) rules.State {
	list, err := e.svc.States(e.ctx, slug, "")
	if err != nil || len(list) != 1 {
		t.Fatalf("%v %v", list, err)
	}
	return list[0]
}

func TestHysteresisUnitsAndUnknown(t *testing.T) {
	e := setup(t)
	r, err := e.svc.Create(e.ctx, rules.Input{Name: "Hot", Definition: rules.Definition{Conditions: []rules.Condition{{
		Source: rules.SourceCurrent, Metric: weather.Temperature, Operator: rules.OpGT, Value: 86, Unit: weather.Fahrenheit, Hysteresis: 1.8}}}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Summary[0] != "current temperature > 86 °F" {
		t.Errorf("summary %q", r.Summary[0])
	}
	step := func(v *float64, want string) {
		t.Helper()
		e.in.temp = v
		e.now = e.now.Add(time.Minute)
		if err := e.svc.Evaluate(e.ctx, ""); err != nil {
			t.Fatal(err)
		}
		if got := e.state(t, "hot").State; got != want {
			t.Fatalf("at %v: state %s, want %s", deref(v), got, want)
		}
	}
	f := func(x float64) *float64 { return &x }
	step(nil, rules.StateUnknown) // no data is not "false"
	step(f(29), rules.StateInactive)
	step(f(30.5), rules.StateActive) // 86 °F = 30 °C
	step(f(29.5), rules.StateActive) // within the 1 °C hysteresis
	step(nil, rules.StateActive)     // missing data cannot resolve
	step(f(28.9), rules.StateInactive)
	if len(e.events) != 2 || e.events[0].To != rules.StateActive || e.events[1].To != rules.StateInactive {
		t.Fatalf("events %+v", e.events)
	}
	e.in.fresh = weather.Expired
	step(f(35), rules.StateUnknown) // expired data is not used

	// The history says what the rule saw at each change, newest first.
	hist, err := e.svc.History(e.ctx, "hot", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(hist) != 4 || hist[0].To != rules.StateUnknown || hist[1].To != rules.StateInactive {
		t.Fatalf("history %+v", hist)
	}
	if ev := hist[1].Evaluation; ev == nil || len(ev.Conditions) != 1 || ev.Conditions[0].Value == nil || *ev.Conditions[0].Value != 28.9 ||
		ev.Conditions[0].Condition != "current temperature > 86 °F" {
		t.Fatalf("evaluation %+v", hist[1].Evaluation)
	}
	if ev := hist[0].Evaluation; ev == nil || ev.Conditions[0].Reason == "" {
		t.Fatalf("an unknown state says why: %+v", hist[0].Evaluation)
	}
}

func deref(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

func TestForCooldownAndForecast(t *testing.T) {
	e := setup(t)
	_, err := e.svc.Create(e.ctx, rules.Input{Name: "Rain soon", Definition: rules.Definition{ForMinutes: 10, CooldownMinutes: 60,
		Conditions: []rules.Condition{{Source: rules.SourceForecast, Metric: weather.Precipitation, Operator: rules.OpGTE, Value: 5,
			Aggregation: rules.AggSum, WindowHours: 6}}}})
	if err != nil {
		t.Fatal(err)
	}
	run := func(rain []float64, advance time.Duration) string {
		e.in.rain, e.now = rain, e.now.Add(advance)
		if err := e.svc.Evaluate(e.ctx, e.loc.ID); err != nil {
			t.Fatal(err)
		}
		return e.state(t, "rain-soon").State
	}
	wet := []float64{1, 2, 3}
	if s := run(wet, 0); s != rules.StatePending {
		t.Fatalf("first %s", s)
	}
	if s := run(wet, 5*time.Minute); s != rules.StatePending {
		t.Fatalf("after 5 min %s", s)
	}
	if s := run(wet, 6*time.Minute); s != rules.StateActive {
		t.Fatalf("after 11 min %s", s)
	}
	st := e.state(t, "rain-soon")
	if *st.LastValue != 6 || st.TriggerCount != 1 {
		t.Fatalf("%+v", st)
	}
	run([]float64{0}, time.Minute)
	// Again within the cooldown: held pending, not triggered twice.
	run(wet, time.Minute)
	if s := run(wet, 15*time.Minute); s != rules.StatePending {
		t.Fatalf("within cooldown %s", s)
	}
	if s := run(wet, time.Hour); s != rules.StateActive {
		t.Fatalf("after cooldown %s", s)
	}
}

func TestTestHasNoEffects(t *testing.T) {
	e := setup(t)
	e.set(-5)
	def := rules.Definition{Match: "any", Conditions: []rules.Condition{
		{Source: rules.SourceCurrent, Metric: weather.Temperature, Operator: rules.OpLT, Value: 0},
		{Source: rules.SourceAlerts, MinSeverity: "severe"},
	}}
	res, err := e.svc.Test(e.ctx, def, []string{"home"})
	if err != nil || len(res) != 1 || res[0].WouldBe != rules.StateActive {
		t.Fatalf("%+v %v", res, err)
	}
	if st, _ := e.svc.States(e.ctx, "", ""); len(st) != 0 || len(e.events) != 0 {
		t.Fatal("testing a rule stored or published something")
	}
	if _, err := e.svc.Create(e.ctx, rules.Input{Name: "Bad", Definition: rules.Definition{Conditions: []rules.Condition{
		{Source: rules.SourceForecast, Metric: weather.Temperature, Operator: rules.OpGT, Aggregation: rules.AggSum}}}}); err == nil {
		t.Error("summing temperatures was accepted")
	}
}
