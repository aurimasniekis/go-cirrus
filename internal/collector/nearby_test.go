package collector_test

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aurimasniekis/go-x/audit"

	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/collector"
	"github.com/aurimasniekis/go-cirrus/internal/fetch"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/provider/builtin"
	"github.com/aurimasniekis/go-cirrus/internal/provider/providertest"
	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/storetest"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
	"github.com/aurimasniekis/go-cirrus/internal/wxstore"
	"github.com/aurimasniekis/go-cirrus/internal/wxview"
)

// TestNearbyReadings collects road weather stations and river gauges near
// two locations: Vilnius, about 10 km from the Galvė road station on the
// southern bypass, and Birštonas, about 6 km from the Nemajūnai gauge on the
// Nemunas. Only sensors within 25 km of a location are asked or kept.
func TestNearbyReadings(t *testing.T) {
	st := storetest.Open(t)
	var mu sync.Mutex
	requests := map[string]int{}
	handler := func(r *http.Request) (int, string) {
		mu.Lock()
		requests[r.URL.Path]++
		mu.Unlock()
		switch {
		case r.URL.Host == "eismoinfo.lt" && r.URL.Path == "/weather-conditions-service":
			return 200, fixture(t, "vialietuva", "weather-conditions.json")
		case strings.HasSuffix(r.URL.Path, "/hydro-stations"):
			return 200, fixture(t, "meteolt", "hydro-stations.json")
		case strings.HasSuffix(r.URL.Path, "/hydro-stations/nemajunu-vms/observations/measured/latest"):
			return 200, fixture(t, "meteolt", "hydro-latest-nemajunu-vms.json")
		}
		return 404, `{}`
	}
	fc := fetch.New(fetch.Options{UserAgent: "test", Transport: providertest.Transport(handler)})
	log := slog.New(slog.DiscardHandler)
	cat := catalog.New(st, builtin.Registry(), fc, log)
	wx := wxstore.New(st)
	ctx := store.Unconfirmed(store.WithActor(context.Background(), audit.Actor{Kind: audit.KindUser, ID: "u", Name: "alice"}))
	fast := provider.Config{RatePerMinute: 6000}
	road, err := cat.CreateProvider(ctx, catalog.ProviderInput{Type: "via_lietuva", Config: fast})
	if err != nil {
		t.Fatal(err)
	}
	// Meteo.lt collects only its river gauges here.
	lt, err := cat.CreateProvider(ctx, catalog.ProviderInput{Type: "meteo_lt",
		Config: provider.Config{RatePerMinute: 6000, Capabilities: []provider.Capability{provider.NearbyReadings}}})
	if err != nil {
		t.Fatal(err)
	}
	vilnius, err := cat.CreateLocation(ctx, catalog.LocationInput{Name: "Vilnius", Latitude: 54.6872, Longitude: 25.2797, Timezone: "Europe/Vilnius"})
	if err != nil {
		t.Fatal(err)
	}
	birstonas, err := cat.CreateLocation(ctx, catalog.LocationInput{Name: "Birštonas", Latitude: 54.6056, Longitude: 24.0303, Timezone: "Europe/Vilnius"})
	if err != nil {
		t.Fatal(err)
	}

	c := collector.New(st, cat, wx, log)
	if err := c.Plan(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Write().ExecContext(ctx, `UPDATE collection_jobs SET next_run_at = 0`); err != nil {
		t.Fatal(err)
	}
	if err := c.RunDue(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := st.Read().QueryRowContext(ctx, `SELECT COUNT(*) FROM collection_jobs WHERE capability = 'nearby_readings' AND scope = 'provider'
		AND last_outcome = 'ok'`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("%d nearby jobs ran well (%v)", n, err)
	}
	if requests["/v1/hydro-stations/anyksciu-vms/observations/measured/latest"] > 0 {
		t.Error("a gauge far from every location was asked")
	}
	if requests["/v1/hydro-stations/nemajunu-vms/observations/measured/latest"] != 1 {
		t.Errorf("requests %v", requests)
	}
	// The road feed lists three stations; only Galvė is near a location.
	rows, err := st.Read().QueryContext(ctx, `SELECT DISTINCT code FROM sensor_readings WHERE provider_id = ?`, road.ID)
	codes, err := store.Collect(rows, err, func(r *sql.Rows) (string, error) {
		var s string
		return s, r.Scan(&s)
	})
	if err != nil || len(codes) != 1 || codes[0] != "511" {
		t.Fatalf("road readings kept for %v (%v)", codes, err)
	}

	view := wxview.New(st, cat, wx)
	view.SetClock(func() time.Time { return time.Date(2026, 12, 21, 11, 20, 0, 0, time.UTC) })
	near, err := view.Nearby(ctx, vilnius, wxview.NearbyQuery{RadiusM: 15_000}, weather.MetricUnits)
	if err != nil {
		t.Fatal(err)
	}
	if len(near.Sensors) != 1 {
		t.Fatalf("Vilnius: %+v", near.Sensors)
	}
	galve := near.Sensors[0]
	if galve.Kind != weather.RoadSensor || galve.Code != "511" || galve.Direction != "SW" || galve.DistanceM < 9000 || galve.DistanceM > 11000 {
		t.Errorf("Galvė %+v", galve)
	}
	if galve.Freshness != weather.Fresh || galve.Values[weather.RoadSurfaceTemperature] != 5.3 || galve.States["road_surface"].Code != "wet" {
		t.Errorf("Galvė reading %+v", galve)
	}
	if near.Units[weather.RoadSurfaceTemperature] != "°C" || near.Units[weather.Visibility] != "km" {
		t.Errorf("units %v", near.Units)
	}
	if len(near.Sources) != 2 || near.Sources[0].Attribution == "" {
		t.Errorf("sources %+v", near.Sources)
	}

	near, err = view.Nearby(ctx, birstonas, wxview.NearbyQuery{RadiusM: 10_000}, weather.ImperialUnits)
	if err != nil {
		t.Fatal(err)
	}
	if len(near.Sensors) != 1 || near.Sensors[0].Code != "nemajunu-vms" {
		t.Fatalf("Birštonas: %+v", near.Sensors)
	}
	gauge := near.Sensors[0]
	// 39.2 cm at 11:00 against 40.3 cm the nearest to a day before (12:00):
	// 1.1 cm lower, 0.43 in.
	if got := gauge.Change24h[weather.WaterLevel]; got != -0.4 {
		t.Errorf("change of the water level %v in", got)
	}
	if near.Units[weather.WaterLevel] != "in" || near.Units[weather.WaterTemperature] != "°F" {
		t.Errorf("units %v", near.Units)
	}

	h, err := view.SensorHistory(ctx, birstonas, "meteo-lt", "nemajunu-vms", time.Time{}, time.Time{}, weather.MetricUnits)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Readings) != 24 || h.Readings[0].Values[weather.WaterLevel] != 40.3 || h.Source.Provider != lt.Slug {
		t.Errorf("history %d readings, first %+v", len(h.Readings), h.Readings[0])
	}
	if _, err := view.SensorHistory(ctx, vilnius, "meteo-lt", "nemajunu-vms", time.Time{}, time.Time{}, weather.MetricUnits); err == nil {
		t.Error("a gauge 80 km away is not near Vilnius")
	}
}
