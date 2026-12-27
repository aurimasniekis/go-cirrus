package collector_test

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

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
)

func fixture(t *testing.T, pkg, name string) string {
	b, err := os.ReadFile(filepath.Join("..", "provider", pkg, "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// recorded answers every provider from the adapters' recorded responses.
func recorded(t *testing.T, mu *sync.Mutex, requests map[string]int) providertest.Handler {
	return func(r *http.Request) (int, string) {
		mu.Lock()
		requests[r.URL.Host+r.URL.Path]++
		mu.Unlock()
		switch {
		case r.URL.Host == "api.open-meteo.com":
			return 200, fixture(t, "openmeteo", "forecast.json")
		case strings.HasSuffix(r.URL.Path, "/stations"):
			return 200, fixture(t, "meteolt", "stations.json")
		case strings.HasSuffix(r.URL.Path, "/places"):
			return 200, fixture(t, "meteolt", "places.json")
		case strings.HasSuffix(r.URL.Path, "/forecasts/long-term"):
			return 200, fixture(t, "meteolt", "forecast-long-term-vilnius.json")
		case strings.HasSuffix(r.URL.Path, "/observations/latest"):
			return 200, fixture(t, "meteolt", "observations-latest-vilniaus-ams.json")
		case strings.Contains(r.URL.Path, "/observations/2026-12-20"), strings.Contains(r.URL.Path, "/observations/2026-12-21"):
			return 200, fixture(t, "meteolt", "observations-latest-vilniaus-ams.json")
		case strings.HasPrefix(r.URL.Path, "/api/v1/warnings/feeds-lithuania"):
			return 200, fixture(t, "meteoalarm", "feeds-lithuania.json")
		}
		return 404, `{}`
	}
}

func TestCollectEndToEnd(t *testing.T) {
	st := storetest.Open(t)
	var mu sync.Mutex
	requests := map[string]int{}
	fc := fetch.New(fetch.Options{UserAgent: "test", Transport: providertest.Transport(recorded(t, &mu, requests))})
	log := slog.New(slog.DiscardHandler)
	cat := catalog.New(st, builtin.Registry(), fc, log)
	wx := wxstore.New(st)
	ctx := store.Unconfirmed(store.WithActor(context.Background(), audit.Actor{Kind: audit.KindUser, ID: "u", Name: "alice"}))
	om, _ := cat.CreateProvider(ctx, catalog.ProviderInput{Type: "open_meteo"})
	lt, _ := cat.CreateProvider(ctx, catalog.ProviderInput{Type: "meteo_lt", Config: provider.Config{RatePerMinute: 6000}})
	_, _ = cat.CreateProvider(ctx, catalog.ProviderInput{Type: "meteoalarm"})
	loc, err := cat.CreateLocation(ctx, catalog.LocationInput{Name: "Vilnius", Latitude: 54.6872, Longitude: 25.2797, Timezone: "Europe/Vilnius",
		Collection: map[string][]provider.Capability{"open-meteo": {provider.HourlyForecast, provider.CurrentModeled}}})
	if err != nil {
		t.Fatal(err)
	}

	c := collector.New(st, cat, wx, log)
	var alerts []weather.Alert
	var collected []collector.Result
	c.Hooks.Alerts = func(_ context.Context, _ catalog.Provider, cc string, list []weather.Alert) (int, error) {
		if cc != "LT" {
			t.Errorf("warnings of %s", cc)
		}
		alerts = list
		return len(list), nil
	}
	c.Hooks.Collected = func(_ context.Context, r collector.Result) { mu.Lock(); collected = append(collected, r); mu.Unlock() }
	due := func() {
		if err := c.Plan(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Write().ExecContext(ctx, `UPDATE collection_jobs SET next_run_at = 0`); err != nil {
			t.Fatal(err)
		}
		if err := c.RunDue(ctx); err != nil {
			t.Fatal(err)
		}
	}
	due() // stations load; Meteo.lt current fails until a station is bound
	due()

	jobs, err := c.Jobs(ctx, loc.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range jobs {
		if j.LastOutcome != "ok" && j.LastOutcome != "unchanged" {
			t.Errorf("%s %s: %s %s", j.Provider, j.Capability, j.LastOutcome, j.LastError)
		}
	}
	if len(jobs) != 4 { // open-meteo current + forecast, meteo-lt current + forecast
		t.Errorf("%d location jobs", len(jobs))
	}
	loc, _ = cat.Location(ctx, loc.ID)
	if tgt := loc.Target(lt.ID); tgt.Station != "vilniaus-ams" || tgt.Place != "vilnius" {
		t.Fatalf("Meteo.lt bindings %+v", tgt)
	}
	obs, _ := wx.Observations(ctx, wxstore.ObservationQuery{LocationID: loc.ID, ProviderIDs: []string{lt.ID}})
	if len(obs) < 20 {
		t.Fatalf("%d Meteo.lt observations: the 24 recent hours should be stored", len(obs))
	}
	if cur, _ := wx.LatestObservation(ctx, loc.ID, om.ID, weather.ModeledCurrent); cur == nil {
		t.Error("no modeled current conditions from Open-Meteo")
	}
	for _, p := range []catalog.Provider{om, lt} {
		if snap, _ := wx.LatestForecast(ctx, loc.ID, p.ID); snap == nil || len(snap.Hourly) == 0 || len(snap.Daily) == 0 {
			t.Errorf("no forecast from %s", p.Slug)
		}
	}
	if sums, _ := wx.Summaries(ctx, loc.ID, nil, "2026-12-01", "2026-12-31"); len(sums) == 0 {
		t.Error("no daily summaries")
	}
	if len(alerts) != 18 {
		t.Errorf("%d warnings ingested", len(alerts))
	}
	// Repeating a round: the forecast is unchanged and deduplicated.
	due()
	var snaps int
	_ = st.Read().QueryRowContext(ctx, `SELECT COUNT(*) FROM forecast_snapshots`).Scan(&snaps)
	if snaps != 2 {
		t.Errorf("%d snapshots after an identical round", snaps)
	}
	p, _ := cat.Provider(ctx, lt.ID)
	if p.Health != catalog.HealthOK {
		t.Errorf("Meteo.lt health %s (%s): a missing binding is not the provider's fault", p.Health, p.LastError)
	}
	if len(collected) == 0 {
		t.Error("the Collected hook was not called")
	}
	// Backfill: a day without data (404) is skipped, the rest is stored.
	if _, err := c.StartBackfill(ctx, loc, p, provider.HistoricalObservations, "2016-01-01", "2016-01-02"); err == nil {
		t.Error("a backfill beyond the provider's ten years was accepted")
	}
	bf, err := c.StartBackfill(ctx, loc, p, provider.HistoricalObservations, "2026-12-19", "2026-12-20")
	if err != nil {
		t.Fatal(err)
	}
	// The initial backfill of the location (7 days) runs first: one
	// backfill at a time per provider.
	for range 15 {
		c.StepBackfills(ctx)
	}
	bf, _ = c.Backfill(ctx, bf.ID)
	if bf.Status != "done" || bf.DaysDone != 2 {
		t.Fatalf("backfill %+v", bf)
	}
	if ua := collector.UserAgentFor("cirrus/1.0", "ops@example.com"); ua != "cirrus/1.0 (+https://github.com/aurimasniekis/go-cirrus; ops@example.com)" {
		t.Error(ua)
	}
}
