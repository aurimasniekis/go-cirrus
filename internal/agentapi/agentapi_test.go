package agentapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aurimasniekis/go-x/audit"
	"github.com/aurimasniekis/go-x/mcpserver"

	"github.com/aurimasniekis/go-cirrus/internal/agentapi"
	"github.com/aurimasniekis/go-cirrus/internal/alerts"
	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/clients"
	"github.com/aurimasniekis/go-cirrus/internal/fetch"
	"github.com/aurimasniekis/go-cirrus/internal/provider/builtin"
	"github.com/aurimasniekis/go-cirrus/internal/rules"
	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/storetest"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
	"github.com/aurimasniekis/go-cirrus/internal/wxstore"
	"github.com/aurimasniekis/go-cirrus/internal/wxview"
)

type env struct {
	ctx     context.Context
	st      *store.Store
	srv     *httptest.Server
	cl      *clients.Service
	cat     *catalog.Catalog
	home    catalog.Location
	cabin   catalog.Location
	collect *fakeCollector
	tools   []string
	hapiDoc []byte
}

type fakeCollector struct{ calls int }

func (f *fakeCollector) Ensure(context.Context, string, time.Duration) (int, error) {
	f.calls++
	return 0, nil
}

func setup(t *testing.T) *env {
	st := storetest.Open(t)
	e := &env{st: st, ctx: store.Unconfirmed(store.WithActor(context.Background(), audit.Actor{Kind: audit.KindUser, ID: "u", Name: "u"})), collect: &fakeCollector{}}
	e.cat = catalog.New(st, builtin.Registry(), fetch.New(fetch.Options{}), slog.New(slog.DiscardHandler))
	wx := wxstore.New(st)
	view := wxview.New(st, e.cat, wx)
	al := alerts.New(st, e.cat)
	om, _ := e.cat.CreateProvider(e.ctx, catalog.ProviderInput{Type: "open_meteo"})
	var err error
	e.home, err = e.cat.CreateLocation(e.ctx, catalog.LocationInput{Name: "Home", Latitude: 54.68723, Longitude: 25.27977, Timezone: "Europe/Vilnius"})
	if err != nil {
		t.Fatal(err)
	}
	e.cabin, _ = e.cat.CreateLocation(e.ctx, catalog.LocationInput{Name: "Cabin", Latitude: 55.1, Longitude: 26.1, Timezone: "Europe/Vilnius"})
	now := time.Now().Truncate(time.Hour)
	if _, err := wx.PutObservations(e.ctx, e.home.ID, om.ID, []weather.Observation{{Time: time.Now().Add(-10 * time.Minute), Classification: weather.ModeledCurrent,
		IntervalSeconds: 900, Values: weather.Values{weather.Temperature: 18.4, weather.WindSpeed: 3.2}, Condition: weather.ConditionPartlyCloudy}},
		now); err != nil {
		t.Fatal(err)
	}
	var hourly []weather.ForecastPoint
	for h := 1; h <= 48; h++ {
		hourly = append(hourly, weather.ForecastPoint{Time: now.Add(time.Duration(h) * time.Hour), IntervalSeconds: 3600,
			Values: weather.Values{weather.Temperature: 20, weather.Precipitation: 0, weather.PrecipitationProbability: 10, weather.WindSpeed: 3,
				weather.CloudCover: 50}})
	}
	if _, _, err := wx.PutForecast(e.ctx, e.home.ID, om.ID, weather.ForecastSet{Hourly: hourly}, now, time.Hour); err != nil {
		t.Fatal(err)
	}
	e.cl, err = clients.New(st, e.cat)
	if err != nil {
		t.Fatal(err)
	}
	ru := rules.New(st, e.cat, rules.ServiceInputs{View: view, Warnings: al})
	mux := http.NewServeMux()
	hapi, tools := agentapi.Mount(mux, agentapi.Deps{Store: st, Catalog: e.cat, View: view, Alerts: al, Rules: ru, Clients: e.cl, Collector: e.collect}, "test")
	e.tools = tools
	e.cl.Tools = tools
	e.hapiDoc, _ = json.Marshal(hapi.OpenAPI())
	e.srv = httptest.NewServer(mux)
	t.Cleanup(e.srv.Close)
	return e
}

func (e *env) client(t *testing.T, in clients.Input) string {
	in.Enabled = new(bool)
	*in.Enabled = true
	c, err := e.cl.Create(e.ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	return c.Token
}

func (e *env) call(t *testing.T, token, path string, in any) (int, map[string]any) {
	b, _ := json.Marshal(in)
	req, _ := http.NewRequest(http.MethodPost, e.srv.URL+agentapi.Prefix+path, bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestToolsAreReadOnlyMCPTools(t *testing.T) {
	e := setup(t)
	tools, err := mcpserver.FromOpenAPI(e.hapiDoc)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 20 || len(e.tools) != 20 {
		t.Fatalf("%d tools from the document, %d registered", len(tools), len(e.tools))
	}
	for _, tl := range tools {
		if tl.Class != mcpserver.ClassRead {
			t.Errorf("%s is %s", tl.Name, tl.Class)
		}
	}
}

func TestGrantsDisclosureAndLimits(t *testing.T) {
	e := setup(t)
	locs := []string{"home"}
	tok := e.client(t, clients.Input{Name: "Assistant", Locations: &locs, HistoryDays: new(int)})
	if code, _ := e.call(t, "nope", "/locations/list", struct{}{}); code != http.StatusUnauthorized {
		t.Fatalf("bad token: %d", code)
	}
	code, out := e.call(t, tok, "/locations/list", struct{}{})
	list, _ := out["locations"].([]any)
	if code != 200 || len(list) != 1 {
		t.Fatalf("%d %v", code, out)
	}
	home := list[0].(map[string]any)
	// Approximate by default: rounded to 0.01°.
	if home["slug"] != "home" || home["latitude"].(float64) != 54.69 {
		t.Errorf("home %v", home)
	}
	// Not granted and not existing look the same.
	c1, o1 := e.call(t, tok, "/weather/current", map[string]any{"location": "cabin"})
	c2, o2 := e.call(t, tok, "/weather/current", map[string]any{"location": "atlantis"})
	if c1 != 404 || c2 != 404 || o1["detail"] != o2["detail"] {
		t.Fatalf("ungranted %d %v / missing %d %v", c1, o1, c2, o2)
	}
	// Default: the only granted location.
	code, out = e.call(t, tok, "/weather/current", map[string]any{"units": "imperial"})
	conds, _ := out["conditions"].(map[string]any)
	if code != 200 || conds["temperature"].(float64) != 65.1 || out["freshness"] != "fresh" {
		t.Fatalf("%d %v", code, out)
	}
	if code, _ := e.call(t, tok, "/weather/current", map[string]any{"latitude": 51.5, "longitude": -0.12}); code != http.StatusForbidden {
		t.Fatalf("arbitrary point without permission: %d", code)
	}
	if code, _ := e.call(t, tok, "/history/weather", map[string]any{"from": "2026-01-01", "to": "2026-01-02"}); code != http.StatusForbidden {
		t.Fatalf("history with history_days 0: %d", code)
	}
	code, out = e.call(t, tok, "/weather/forecast", map[string]any{"metrics": []string{"temperature"}})
	hourly, _ := out["hourly"].([]any)
	if code != 200 || len(hourly) != 24 {
		t.Fatalf("forecast %d %d %v", code, len(hourly), out["notes"])
	}
	if v := hourly[0].(map[string]any)["values"].(map[string]any); len(v) != 1 {
		t.Errorf("metrics not trimmed: %v", v)
	}
	code, out = e.call(t, tok, "/windows/find", map[string]any{"duration_minutes": 120, "conditions": map[string]any{
		"temperature": map[string]any{"min": 15, "max": 27}, "precipitation_probability": map[string]any{"max": 20}}})
	if w, _ := out["windows"].([]any); code != 200 || len(w) != 1 {
		t.Fatalf("windows %d %v", code, out)
	}
	code, out = e.call(t, tok, "/weather/summary", map[string]any{})
	if code != 200 || out["text"] == "" {
		t.Fatalf("summary %d %v", code, out)
	}
	t.Logf("summary: %s", out["text"])
}

func TestArbitraryAndToolLimits(t *testing.T) {
	e := setup(t)
	tok := e.client(t, clients.Input{Name: "Explorer", ArbitraryLocations: true, Coordinates: clients.CoordinatesHidden,
		Tools: []string{"get_current_weather", "list_locations"}})
	code, out := e.call(t, tok, "/weather/current", map[string]any{"latitude": 51.5072, "longitude": -0.1276, "timezone": "Europe/London"})
	if code != 200 || e.collect.calls != 1 {
		t.Fatalf("%d %v calls %d", code, out, e.collect.calls)
	}
	loc := out["location"].(map[string]any)
	if loc["latitude"] != nil || loc["kind"] != "temporary" || loc["timezone"] != "Europe/London" {
		t.Errorf("location %v", loc)
	}
	// The temporary location is not one of the client's locations.
	_, out = e.call(t, tok, "/locations/list", struct{}{})
	if l, _ := out["locations"].([]any); len(l) != 0 {
		t.Errorf("listed %v", l)
	}
	if code, _ := e.call(t, tok, "/weather/forecast", map[string]any{"latitude": 51.5, "longitude": -0.12}); code != http.StatusForbidden {
		t.Fatalf("tool outside the client's tools: %d", code)
	}
	// The same point again reuses the location.
	e.call(t, tok, "/weather/current", map[string]any{"latitude": 51.5068, "longitude": -0.1281})
	temps, _ := e.cat.Locations(e.ctx, catalog.LocationFilter{Kind: catalog.KindTemporary})
	if len(temps) != 1 {
		t.Fatalf("%d temporary locations", len(temps))
	}
}

// TestNearbyReadingsKeepCoordinatesPrivate: a sensor's position is public,
// so its exact distance and direction would give away the location's. Each
// client learns them only as precisely as it may know the location.
func TestNearbyReadingsKeepCoordinatesPrivate(t *testing.T) {
	e := setup(t)
	road, err := e.cat.CreateProvider(e.ctx, catalog.ProviderInput{Type: "via_lietuva"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.cat.CreateLocation(e.ctx, catalog.LocationInput{Name: "Office", Latitude: 54.6872, Longitude: 25.2797, Timezone: "Europe/Vilnius",
		Privacy: catalog.PrivacyExact})
	if err != nil {
		t.Fatal(err)
	}
	wx := wxstore.New(e.st)
	now := time.Now().Truncate(time.Minute)
	galve := weather.Sensor{Code: "511", Kind: weather.RoadSensor, Name: "Galvė", Detail: "A19, km 2.78", Latitude: 54.632776, Longitude: 25.152007}
	if _, err := wx.PutSensors(e.ctx, road.ID, []weather.Sensor{galve}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := wx.PutReadings(e.ctx, road.ID, []weather.Reading{{Sensor: galve.Code, Time: now.Add(-5 * time.Minute),
		Values:  weather.Values{weather.RoadSurfaceTemperature: -1.2, weather.Temperature: 0.4},
		States:  map[string]weather.State{"road_surface": {Code: weather.SurfaceIce, Text: "Ledas"}},
		Notices: []weather.Notice{{Code: "KR001", Text: "Slippery"}}}}, now); err != nil {
		t.Fatal(err)
	}
	all := []string{"office"}
	sensor := func(level string) map[string]any {
		t.Helper()
		tok := e.client(t, clients.Input{Name: "C " + level, Locations: &all, Coordinates: level})
		code, out := e.call(t, tok, "/weather/nearby", map[string]any{"location": "office", "radius_km": 15})
		list, _ := out["sensors"].([]any)
		if code != 200 || len(list) != 1 {
			t.Fatalf("%s: %d %v", level, code, out)
		}
		return list[0].(map[string]any)
	}
	exact := sensor(clients.CoordinatesExact)
	if d := exact["distance_m"].(float64); d < 9000 || d > 11000 || exact["latitude"] == nil || exact["direction"] != "SW" {
		t.Errorf("exact %v", exact)
	}
	if exact["values"].(map[string]any)["road_surface_temperature"] != -1.2 ||
		exact["states"].(map[string]any)["road_surface"].(map[string]any)["code"] != "ice" {
		t.Errorf("reading %v", exact)
	}
	approx := sensor(clients.CoordinatesApproximate)
	if d := approx["distance_m"].(float64); math.Mod(d, 1000) != 0 || d < exact["distance_m"].(float64) || approx["latitude"] != nil || approx["direction"] != "SW" {
		t.Errorf("approximate %v", approx)
	}
	hidden := sensor(clients.CoordinatesHidden)
	if _, ok := hidden["distance_m"]; ok || hidden["direction"] != nil || hidden["latitude"] != nil || hidden["name"] != "Galvė" {
		t.Errorf("hidden %v", hidden)
	}
}
