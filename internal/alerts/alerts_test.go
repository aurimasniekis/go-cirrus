package alerts_test

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aurimasniekis/go-x/audit"
	"github.com/aurimasniekis/go-x/sqlitedb"

	"github.com/aurimasniekis/go-cirrus/internal/alerts"
	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/fetch"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/provider/builtin"
	"github.com/aurimasniekis/go-cirrus/internal/provider/providertest"
	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/storetest"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
)

type env struct {
	ctx     context.Context
	cat     *catalog.Catalog
	svc     *alerts.Service
	alarm   catalog.Provider
	vilnius catalog.Location
	now     time.Time
	changes []alerts.Change
}

func setup(t *testing.T) *env {
	st := storetest.Open(t)
	feed, err := os.ReadFile("../provider/meteoalarm/testdata/feeds-lithuania.json")
	if err != nil {
		t.Fatal(err)
	}
	fc := fetch.New(fetch.Options{Transport: providertest.Transport(func(*http.Request) (int, string) { return 200, string(feed) })})
	e := &env{ctx: store.Unconfirmed(store.WithActor(context.Background(), audit.Actor{Kind: audit.KindUser, ID: "u", Name: "u"}))}
	e.cat = catalog.New(st, builtin.Registry(), fc, slog.New(slog.DiscardHandler))
	e.svc = alerts.New(st, e.cat)
	e.now = time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	e.svc.SetClock(func() time.Time { return e.now })
	e.svc.Changed = func(_ context.Context, _ *sqlitedb.Tx, c alerts.Change) error {
		e.changes = append(e.changes, c)
		return nil
	}
	e.alarm, _ = e.cat.CreateProvider(e.ctx, catalog.ProviderInput{Type: "meteoalarm"})
	e.vilnius, err = e.cat.CreateLocation(e.ctx, catalog.LocationInput{Name: "Vilnius", Latitude: 54.6872, Longitude: 25.2797, Timezone: "Europe/Vilnius"})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestRecordedFeed(t *testing.T) {
	e := setup(t)
	cl, _ := e.cat.Client(e.ctx, e.alarm)
	list, err := cl.(provider.AlertReader).Alerts(e.ctx, "LT")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Ingest(e.ctx, e.alarm, "LT", list); err != nil {
		t.Fatal(err)
	}
	all, _ := e.svc.List(e.ctx, alerts.Filter{})
	if len(all) != 18 {
		t.Fatalf("%d stored", len(all))
	}
	inForce, _ := e.svc.List(e.ctx, alerts.Filter{InForce: true})
	for _, a := range inForce {
		if a.Expires != nil && !a.Expires.After(e.now) {
			t.Errorf("expired warning in force: %s %v", a.Identifier, a.Expires)
		}
		if a.Notice == "" || a.Attribution == "" || a.Authority == "" {
			t.Errorf("warning without the required attribution: %+v", a)
		}
	}
	// Every warning stored says how it covers Vilnius, when it does.
	mine, _ := e.svc.List(e.ctx, alerts.Filter{LocationIDs: []string{e.vilnius.ID}})
	for _, a := range mine {
		if len(a.Locations) == 0 || a.Locations[0].Match != "region" {
			t.Errorf("%s: %+v", a.Identifier, a.Locations)
		}
	}
	if len(mine) == 0 {
		t.Error("no recorded warning covers Vilnius (county LT010)")
	}
	// Repeating the same feed changes nothing.
	n, _ := e.svc.Ingest(e.ctx, e.alarm, "LT", list)
	if n != 0 {
		t.Errorf("%d changes on an identical feed", n)
	}
}

func warning(id string, sent time.Time, msg string, refs ...string) weather.Alert {
	return weather.Alert{ProviderID: id, MsgType: msg, References: refs, Event: "Wind", Severity: "moderate", Level: "yellow", Sent: sent,
		Onset: sent, Expires: sent.Add(12 * time.Hour), Authority: "LHMT", Instruction: "Secure loose objects.",
		Areas: []weather.AlertArea{{Description: "Vilniaus apskritis", Geocodes: map[string]string{"EMMA_ID": "LT010"}}}}
}

// Countries whose feeds carry NUTS2, NUTS3 or FIPS codes and no EMMA_ID reach
// the locations inside those areas; a code of another type never matches.
func TestMatchByTypedCodes(t *testing.T) {
	e := setup(t)
	places := []struct {
		name, country, typ, code string
		lat, lon                 float64
	}{
		{"Brussels", "BE", "NUTS2", "BE10", 50.8503, 4.3517},
		{"Sofia", "BG", "NUTS3", "BG411", 42.6977, 23.3219},
		{"Paris", "FR", "NUTS3", "FR101", 48.8566, 2.3522},
		{"Budapest", "HU", "NUTS2", "HU10", 47.4979, 19.0402},
		{"Dublin", "IE", "FIPS", "EI07", 53.3498, -6.2603},
	}
	ids := map[string]string{}
	for _, p := range places {
		l, err := e.cat.CreateLocation(e.ctx, catalog.LocationInput{Name: p.name, Latitude: p.lat, Longitude: p.lon})
		if err != nil {
			t.Fatal(err)
		}
		ids[p.name] = l.ID
	}
	t0 := e.now.Add(-time.Hour)
	for _, p := range places {
		w := warning("w-"+p.name, t0, "Alert")
		w.Areas = []weather.AlertArea{{Description: p.name, Geocodes: map[string]string{p.typ: p.code}}}
		if _, err := e.svc.Ingest(e.ctx, e.alarm, p.country, []weather.Alert{w}); err != nil {
			t.Fatal(err)
		}
	}
	// A NUTS3 code spelled like Vilnius's EMMA_ID is not Vilnius.
	w := warning("w-wrong-type", t0, "Alert")
	w.Areas = []weather.AlertArea{{Description: "x", Geocodes: map[string]string{"NUTS3": "LT010"}}}
	if _, err := e.svc.Ingest(e.ctx, e.alarm, "LT", []weather.Alert{w}); err != nil {
		t.Fatal(err)
	}
	covered := map[string][]string{}
	for _, ch := range e.changes {
		for _, l := range ch.Locations {
			covered[ch.Alert.Identifier] = append(covered[ch.Alert.Identifier], l.Name)
		}
	}
	for _, p := range places {
		if got := covered["w-"+p.name]; len(got) != 1 || got[0] != p.name {
			t.Errorf("%s warning reached %v", p.name, got)
		}
	}
	if got := covered["w-wrong-type"]; len(got) != 0 {
		t.Errorf("a NUTS3 code matched by its spelling: %v", got)
	}
}

// A region bound by hand is one bare EMMA_ID; warnings carrying its NUTS or
// FIPS codes still reach the location, and no alias is stored as a binding.
func TestManualBindMatchesAliasesAndBindingsHaveNoAliasRows(t *testing.T) {
	e := setup(t)
	// A place outside Brussels, bound by hand to Brussels's area.
	l, err := e.cat.CreateLocation(e.ctx, catalog.LocationInput{Name: "Elsewhere", Latitude: 50.9, Longitude: 5.0})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.cat.Bind(e.ctx, l.ID, catalog.BindInput{Provider: e.alarm.Slug, Kind: "region", Code: "BE004"}); err != nil {
		t.Fatal(err)
	}
	w := warning("w-be", e.now.Add(-time.Hour), "Alert")
	w.Areas = []weather.AlertArea{{Description: "Brussels", Geocodes: map[string]string{"NUTS2": "BE10"}}}
	if _, err := e.svc.Ingest(e.ctx, e.alarm, "BE", []weather.Alert{w}); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, ch := range e.changes {
		for _, x := range ch.Locations {
			got = append(got, x.Name)
		}
	}
	if len(got) != 1 || got[0] != "Elsewhere" {
		t.Errorf("manual BE bind: warning reached %v", got)
	}
	// The same on a rematch.
	if err := e.svc.Rematch(e.ctx); err != nil {
		t.Fatal(err)
	}
	// An automatic binding lists one row per area, whatever its aliases.
	b, err := e.cat.Location(e.ctx, "elsewhere")
	if err != nil {
		t.Fatal(err)
	}
	brussels, err := e.cat.CreateLocation(e.ctx, catalog.LocationInput{Name: "Brussels", Latitude: 50.8503, Longitude: 4.3517})
	if err != nil {
		t.Fatal(err)
	}
	for _, loc := range []catalog.Location{b, brussels} {
		regions := 0
		for _, x := range loc.Bindings {
			if x.Kind == "region" {
				regions++
				if strings.Contains(x.Code, ":") {
					t.Errorf("%s: alias binding %q", loc.Name, x.Code)
				}
			}
		}
		if regions != 1 {
			t.Errorf("%s: %d region bindings, want 1", loc.Name, regions)
		}
	}
}

func TestLifecycle(t *testing.T) {
	e := setup(t)
	t0 := e.now.Add(-time.Hour)
	if _, err := e.svc.Ingest(e.ctx, e.alarm, "LT", []weather.Alert{warning("w1", t0, "Alert")}); err != nil {
		t.Fatal(err)
	}
	if len(e.changes) != 1 || e.changes[0].To != alerts.Active || len(e.changes[0].Locations) != 1 {
		t.Fatalf("issued: %+v", e.changes)
	}
	w1 := e.changes[0].Alert
	if w1.Instruction != "Secure loose objects." {
		t.Error("instruction changed")
	}

	// An update supersedes w1 and continues its thread.
	_, _ = e.svc.Ingest(e.ctx, e.alarm, "LT", []weather.Alert{warning("w1", t0, "Alert"), warning("w2", t0.Add(30*time.Minute), "Update", "w1")})
	got, _ := e.svc.Get(e.ctx, w1.ID)
	if got.Status != alerts.Superseded {
		t.Fatalf("w1 %s", got.Status)
	}
	w2, _ := e.svc.List(e.ctx, alerts.Filter{InForce: true})
	if len(w2) != 1 || w2[0].ThreadID != "w1" {
		t.Fatalf("%+v", w2)
	}

	// The feed drops w2: missing, not cancelled; withdrawn after the grace.
	_, _ = e.svc.Ingest(e.ctx, e.alarm, "LT", nil)
	got, _ = e.svc.Get(e.ctx, w2[0].ID)
	if got.Status != alerts.Active || got.MissingSince == nil {
		t.Fatalf("after one empty feed: %s %v", got.Status, got.MissingSince)
	}
	e.now = e.now.Add(31 * time.Minute)
	_, _ = e.svc.Ingest(e.ctx, e.alarm, "LT", nil)
	got, _ = e.svc.Get(e.ctx, w2[0].ID)
	if got.Status != alerts.Withdrawn {
		t.Fatalf("after the grace period: %s", got.Status)
	}
	hist, _ := e.svc.History(e.ctx, got.ID)
	if last := hist[len(hist)-1]; last.To != alerts.Withdrawn || last.Note == "" {
		t.Errorf("history %+v", hist)
	}

	// An all-clear ends what it references.
	_, _ = e.svc.Ingest(e.ctx, e.alarm, "LT", []weather.Alert{warning("w3", e.now, "Alert")})
	_, _ = e.svc.Ingest(e.ctx, e.alarm, "LT", []weather.Alert{warning("w3", e.now, "Alert"), warning("w4", e.now.Add(time.Minute), "AllClear", "w3")})
	if inForce, _ := e.svc.List(e.ctx, alerts.Filter{InForce: true}); len(inForce) != 0 {
		t.Fatalf("in force after the all-clear: %+v", inForce)
	}

	// Time passes: sweep expires.
	_, _ = e.svc.Ingest(e.ctx, e.alarm, "LT", []weather.Alert{warning("w5", e.now, "Alert")})
	e.now = e.now.Add(13 * time.Hour)
	if n, _ := e.svc.Sweep(e.ctx); n != 1 {
		t.Fatalf("swept %d", n)
	}
}

// Alias codes are static adapter data: disabling the provider (which
// triggers a rematch) must not drop the matches that depend on them.
func TestRematchKeepsAliasMatchesOfDisabledProvider(t *testing.T) {
	e := setup(t)
	l, err := e.cat.CreateLocation(e.ctx, catalog.LocationInput{Name: "Elsewhere", Latitude: 50.9, Longitude: 5.0})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.cat.Bind(e.ctx, l.ID, catalog.BindInput{Provider: e.alarm.Slug, Kind: "region", Code: "BE004"}); err != nil {
		t.Fatal(err)
	}
	w := warning("w-be", e.now.Add(-time.Hour), "Alert")
	w.Areas = []weather.AlertArea{{Description: "Brussels", Geocodes: map[string]string{"NUTS2": "BE10"}}}
	if _, err := e.svc.Ingest(e.ctx, e.alarm, "BE", []weather.Alert{w}); err != nil {
		t.Fatal(err)
	}
	count := func() int {
		list, err := e.svc.List(e.ctx, alerts.Filter{InForce: true, LocationIDs: []string{l.ID}})
		if err != nil {
			t.Fatal(err)
		}
		return len(list)
	}
	if count() != 1 {
		t.Fatalf("before: %d in force at the location, want 1", count())
	}
	off := false
	if _, err := e.cat.UpdateProvider(e.ctx, e.alarm.Slug, catalog.ProviderInput{Enabled: &off}, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Rematch(e.ctx); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 1 {
		t.Errorf("after disabling and rematching: %d, want 1", n)
	}
}
