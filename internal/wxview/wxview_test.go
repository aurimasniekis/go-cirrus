package wxview_test

import (
	"context"
	"log/slog"
	"math"
	"testing"
	"time"

	"github.com/aurimasniekis/go-x/audit"

	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/fetch"
	"github.com/aurimasniekis/go-cirrus/internal/provider/builtin"
	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/storetest"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
	"github.com/aurimasniekis/go-cirrus/internal/wxstore"
	"github.com/aurimasniekis/go-cirrus/internal/wxview"
)

type fixture struct {
	ctx    context.Context
	cat    *catalog.Catalog
	wx     *wxstore.Store
	view   *wxview.Service
	om, lt catalog.Provider
	loc    catalog.Location
	now    time.Time
}

func setup(t *testing.T) *fixture {
	st := storetest.Open(t)
	f := &fixture{ctx: store.WithActor(context.Background(), audit.Actor{Kind: audit.KindUser, ID: "u", Name: "u"}), wx: wxstore.New(st)}
	f.cat = catalog.New(st, builtin.Registry(), fetch.New(fetch.Options{}), slog.New(slog.DiscardHandler))
	f.view = wxview.New(st, f.cat, f.wx)
	f.now = time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	f.view.SetClock(func() time.Time { return f.now })
	f.om, _ = f.cat.CreateProvider(f.ctx, catalog.ProviderInput{Type: "open_meteo"})
	f.lt, _ = f.cat.CreateProvider(f.ctx, catalog.ProviderInput{Type: "meteo_lt"})
	var err error
	f.loc, err = f.cat.CreateLocation(f.ctx, catalog.LocationInput{Name: "Vilnius", Latitude: 54.6872, Longitude: 25.2797, Timezone: "Europe/Vilnius"})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) observe(t *testing.T, p catalog.Provider, cls weather.Classification, at time.Time, v weather.Values) {
	if _, err := f.wx.PutObservations(f.ctx, f.loc.ID, p.ID, []weather.Observation{{Time: at, Classification: cls, IntervalSeconds: 3600, Values: v,
		Condition: weather.ConditionCloudy}}, at); err != nil {
		t.Fatal(err)
	}
}

func TestCurrentPrefersFreshMeasurementsAndLabelsEveryValue(t *testing.T) {
	f := setup(t)
	f.observe(t, f.lt, weather.Observed, f.now.Add(-30*time.Minute), weather.Values{weather.Temperature: -1.2, weather.WindSpeed: 5})
	f.observe(t, f.om, weather.ModeledCurrent, f.now.Add(-10*time.Minute), weather.Values{weather.Temperature: -0.4, weather.WindSpeed: 4,
		weather.UVIndex: 0.3})
	cur, err := f.view.Current(f.ctx, f.loc)
	if err != nil {
		t.Fatal(err)
	}
	if cur.Classification != weather.Observed || cur.Freshness != weather.Fresh {
		t.Fatalf("primary %s %s", cur.Classification, cur.Freshness)
	}
	temp := cur.Values[weather.Temperature]
	if temp.Value != -1.2 || temp.Provider != "meteo-lt" || temp.Classification != weather.Observed {
		t.Errorf("temperature %+v", temp)
	}
	if ws := cur.Values[weather.WindSpeed]; ws.Value != 5 || ws.Unit != "m/s" {
		t.Errorf("wind %+v", ws)
	}
	if uv := cur.Values[weather.UVIndex]; uv.Provider != "open-meteo" || uv.Classification != weather.ModeledCurrent {
		t.Errorf("UV should be filled from the model, labelled: %+v", uv)
	}

	// Measurements 7 hours old are expired: the model answers.
	f.now = f.now.Add(7 * time.Hour)
	f.observe(t, f.om, weather.ModeledCurrent, f.now.Add(-5*time.Minute), weather.Values{weather.Temperature: -3})
	cur, _ = f.view.Current(f.ctx, f.loc)
	if cur.Classification != weather.ModeledCurrent || cur.Values[weather.Temperature].Value != -3 {
		t.Fatalf("expired measurements still answer: %+v", cur.Values[weather.Temperature])
	}
}

func TestForecastFallsBackAndNeverMixes(t *testing.T) {
	f := setup(t)
	set := weather.ForecastSet{Hourly: []weather.ForecastPoint{{Time: f.now.Add(time.Hour), IntervalSeconds: 3600,
		Values: weather.Values{weather.Temperature: 2, weather.PrecipitationProbability: 40}}}}
	if _, _, err := f.wx.PutForecast(f.ctx, f.loc.ID, f.om.ID, set, f.now.Add(-time.Hour), time.Hour); err != nil {
		t.Fatal(err)
	}
	fc, err := f.view.Forecast(f.ctx, f.loc, wxview.ForecastOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// Meteo.lt is preferred for Lithuania but has nothing: Open-Meteo answers.
	if fc.Source.Provider != "open-meteo" || !fc.Fallback || len(fc.Hourly) != 1 || len(fc.Considered) != 2 {
		t.Fatalf("%+v", fc)
	}
	if fc.Hourly[0].Values[weather.PrecipitationProbability] != 40 {
		t.Errorf("%+v", fc.Hourly[0])
	}
}

func TestAccuracy(t *testing.T) {
	f := setup(t)
	issued := f.now.Add(-48 * time.Hour)
	var hourly []weather.ForecastPoint
	for h := 1; h <= 30; h++ {
		at := issued.Add(time.Duration(h) * time.Hour)
		hourly = append(hourly, weather.ForecastPoint{Time: at, IntervalSeconds: 3600, Values: weather.Values{weather.Temperature: 1,
			weather.PrecipitationProbability: 100}})
		// Measured 2 °C below the forecast, with rain every other hour.
		rain := 0.0
		if h%2 == 0 {
			rain = 0.4
		}
		f.observe(t, f.lt, weather.Observed, at, weather.Values{weather.Temperature: -1, weather.Precipitation: rain})
	}
	if _, _, err := f.wx.PutForecast(f.ctx, f.loc.ID, f.om.ID, weather.ForecastSet{IssuedAt: issued, Hourly: hourly}, issued, time.Hour); err != nil {
		t.Fatal(err)
	}
	acc, err := f.view.Accuracy(f.ctx, f.loc, weather.Temperature, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if acc.Truth != "meteo-lt" {
		t.Fatalf("truth %q %s", acc.Truth, acc.Note)
	}
	var om wxview.ProviderAccuracy
	for _, r := range acc.Results {
		if r.Provider == "open-meteo" {
			om = r
		}
	}
	s := om.Scores[0]
	if s.N != 23 || *s.MAE != 2 || *s.Bias != 2 || *s.RMSE != 2 {
		t.Fatalf("0-24h %+v", s)
	}
	pop, _ := f.view.Accuracy(f.ctx, f.loc, weather.PrecipitationProbability, "", "")
	for _, r := range pop.Results {
		if r.Provider == "open-meteo" && (r.Scores[0].Brier == nil || math.Abs(*r.Scores[0].Brier-0.522) > 0.01) {
			t.Errorf("Brier %+v", r.Scores[0])
		}
	}
}
