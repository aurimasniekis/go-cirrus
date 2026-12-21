package alerts_test

import (
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/aurimasniekis/go-cirrus/internal/alerts"
	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/fetch"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/provider/providertest"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
)

func germanFeed(t *testing.T, e *env) []weather.Alert {
	t.Helper()
	body, err := os.ReadFile("../provider/meteoalarm/testdata/feeds-germany.json")
	if err != nil {
		t.Fatal(err)
	}
	fc := fetch.New(fetch.Options{Transport: providertest.Transport(func(*http.Request) (int, string) { return 200, string(body) })})
	cat := catalog.New(e.st, e.cat.Registry(), fc, nil)
	cl, err := cat.Client(e.ctx, e.alarm)
	if err != nil {
		t.Fatal(err)
	}
	list, err := cl.(provider.AlertReader).Alerts(e.ctx, "DE")
	if err != nil || len(list) != 3 {
		t.Fatalf("%d warnings, %v", len(list), err)
	}
	return list
}

// A German warning covers a Bavarian location and no Lithuanian one, and a
// warning whose areas cannot be resolved covers nothing.
func TestForeignWarningsDoNotMatch(t *testing.T) {
	e := setup(t)
	kaunas, err := e.cat.CreateLocation(e.ctx, catalog.LocationInput{Name: "Kaunas", Latitude: 54.8985, Longitude: 23.9036, Timezone: "Europe/Vilnius"})
	if err != nil {
		t.Fatal(err)
	}
	starnberg, err := e.cat.CreateLocation(e.ctx, catalog.LocationInput{Name: "Starnberg", Latitude: 47.9965, Longitude: 11.3386, Timezone: "Europe/Berlin"})
	if err != nil {
		t.Fatal(err)
	}
	if starnberg.Country != "DE" || kaunas.Country != "LT" {
		t.Fatalf("countries %q %q", starnberg.Country, kaunas.Country)
	}
	if _, err := e.svc.Ingest(e.ctx, e.alarm, "DE", germanFeed(t, e)); err != nil {
		t.Fatal(err)
	}
	for _, loc := range []catalog.Location{e.vilnius, kaunas} {
		if got, _ := e.svc.List(e.ctx, alerts.Filter{LocationIDs: []string{loc.ID}}); len(got) != 0 {
			t.Errorf("%s has German warnings: %d", loc.Name, len(got))
		}
	}
	got, _ := e.svc.List(e.ctx, alerts.Filter{LocationIDs: []string{starnberg.ID}})
	if len(got) != 1 || got[0].Areas[0].Description != "Kreis Starnberg" || got[0].Locations[0].Match != "region" {
		t.Fatalf("Starnberg: %+v", got)
	}
}

// A warning for a marine area covers only locations inside it, not an
// inland city.
func TestMarineAreaDoesNotCoverInlandCity(t *testing.T) {
	e := setup(t)
	kaunas, _ := e.cat.CreateLocation(e.ctx, catalog.LocationInput{Name: "Kaunas", Latitude: 54.8985, Longitude: 23.9036, Timezone: "Europe/Vilnius"})
	w := warning("sea1", e.now.Add(-time.Hour), "Alert")
	w.Areas = []weather.AlertArea{{Description: "South Eastern Baltic", Geocodes: map[string]string{"EMMA_ID": "LT801"}}}
	if _, err := e.svc.Ingest(e.ctx, e.alarm, "LT", []weather.Alert{w}); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.svc.List(e.ctx, alerts.Filter{LocationIDs: []string{kaunas.ID}}); len(got) != 0 {
		t.Errorf("marine warning covers Kaunas: %+v", got)
	}
}

// Links made by an older, looser rule are dropped by Rematch.
func TestRematchDropsWrongLinks(t *testing.T) {
	e := setup(t)
	kaunas, _ := e.cat.CreateLocation(e.ctx, catalog.LocationInput{Name: "Kaunas", Latitude: 54.8985, Longitude: 23.9036, Timezone: "Europe/Vilnius"})
	w := warning("w1", e.now.Add(-time.Hour), "Alert")
	if _, err := e.svc.Ingest(e.ctx, e.alarm, "LT", []weather.Alert{w}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.Write().ExecContext(e.ctx, `INSERT INTO weather_alert_locations (alert_id, location_id, match) SELECT id, ?, 'country' FROM weather_alerts`, kaunas.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.svc.List(e.ctx, alerts.Filter{LocationIDs: []string{kaunas.ID}}); len(got) != 1 {
		t.Fatal("setup: wrong link not stored")
	}
	if err := e.svc.Rematch(e.ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.svc.List(e.ctx, alerts.Filter{LocationIDs: []string{kaunas.ID}}); len(got) != 0 {
		t.Errorf("wrong link kept: %+v", got)
	}
	if got, _ := e.svc.List(e.ctx, alerts.Filter{LocationIDs: []string{e.vilnius.ID}}); len(got) != 1 {
		t.Errorf("right link lost: %+v", got)
	}
}
