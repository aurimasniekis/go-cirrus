package meteolt

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aurimasniekis/go-cirrus/internal/fetch"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/provider/providertest"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
)

var target = weather.Target{Latitude: 54.6872, Longitude: 25.2797, Timezone: "Europe/Vilnius", Country: "LT", Place: "vilnius", Station: "vilniaus-ams"}

func recorded(t *testing.T) provider.Client {
	return providertest.Open(t, Adapter{}, provider.Config{}, "", func(r *http.Request) (int, string) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/places/vilnius/forecasts/long-term"):
			return 200, providertest.Fixture(t, "forecast-long-term-vilnius.json")
		case strings.HasSuffix(r.URL.Path, "/observations/latest"):
			return 200, providertest.Fixture(t, "observations-latest-vilniaus-ams.json")
		case strings.HasSuffix(r.URL.Path, "/observations/2016-12-01"):
			return 404, providertest.Fixture(t, "observations-2016-12-01-vilniaus-ams.json")
		case strings.HasSuffix(r.URL.Path, "/observations/2016-12-02"):
			f := providertest.Fixture(t, "observations-latest-vilniaus-ams.json")
			return 200, strings.NewReplacer("2026-12-20 ", "2016-12-02 ", "2026-12-21 ", "2016-12-02 ").Replace(f)
		case strings.HasSuffix(r.URL.Path, "/stations"):
			return 200, providertest.Fixture(t, "stations.json")
		case strings.HasSuffix(r.URL.Path, "/places"):
			return 200, providertest.Fixture(t, "places.json")
		}
		return 404, `{"error":{"code":404,"message":"Not Found"}}`
	})
}

func TestForecastSteps(t *testing.T) {
	set, err := recorded(t).(provider.ForecastReader).Forecast(context.Background(), target)
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 12, 21, 5, 17, 33, 0, time.UTC); !set.IssuedAt.Equal(want) {
		t.Errorf("issued %v", set.IssuedAt)
	}
	if len(set.Hourly) != 85 {
		t.Fatalf("%d steps", len(set.Hourly))
	}
	steps := map[int]int{}
	for _, p := range set.Hourly {
		steps[p.IntervalSeconds]++
		if _, ok := p.Values[weather.PrecipitationProbability]; ok {
			t.Fatal("Meteo.lt has no precipitation probability")
		}
	}
	if steps[3600] == 0 || steps[3*3600] == 0 || steps[6*3600] == 0 {
		t.Errorf("steps %v", steps)
	}
	if len(set.Daily) < 7 || !set.Daily[0].Derived {
		t.Fatalf("days %+v", set.Daily)
	}
	for _, d := range set.Daily[1:6] {
		if _, ok := d.Values[weather.PrecipitationSum]; !ok {
			t.Errorf("%s has no precipitation total", d.Date)
		}
		// 3-hour steps straddle local midnight in Vilnius and are not split.
		if d.Coverage < 0.85 {
			t.Errorf("%s covered %v", d.Date, d.Coverage)
		}
	}
}

func TestCurrentIsAStationMeasurement(t *testing.T) {
	o, err := recorded(t).(provider.CurrentReader).Current(context.Background(), target)
	if err != nil {
		t.Fatal(err)
	}
	if o.Classification != weather.Observed || o.Station != "vilniaus-ams" || o.Time.Hour() != 8 {
		t.Fatalf("%+v", o)
	}
	if _, ok := o.Values[weather.SnowDepth]; !ok {
		t.Error("snow depth missing")
	}
	if o.Condition == "" || o.ConditionText == "" {
		t.Errorf("condition %q %q", o.Condition, o.ConditionText)
	}
}

func TestMissingDaysAreSkipped(t *testing.T) {
	c := recorded(t).(provider.ObservationReader)
	from := time.Date(2016, 12, 1, 0, 0, 0, 0, time.UTC)
	obs, err := c.Observations(context.Background(), target, from, from.Add(47*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(obs) == 0 || obs[0].Time.Day() != 2 {
		t.Fatalf("got %d observations", len(obs))
	}
}

func TestNoStation(t *testing.T) {
	_, err := recorded(t).(provider.CurrentReader).Current(context.Background(), weather.Target{})
	if err == nil {
		t.Fatal("no error without a station")
	}
}

func TestListsAndCoverage(t *testing.T) {
	c := recorded(t)
	st, err := c.(provider.StationLister).Stations(context.Background())
	if err != nil || len(st) != 52 {
		t.Fatalf("%d stations, %v", len(st), err)
	}
	pl, err := c.(provider.PlaceLister).Places(context.Background())
	if err != nil || len(pl) != 2444 {
		t.Fatalf("%d places, %v", len(pl), err)
	}
	info := Adapter{}.Info()
	if !info.CoversPoint(54.6872, 25.2797, "") || info.CoversPoint(59.9, 10.7, "") || info.CoversPoint(54.7, 25.3, "PL") {
		t.Error("coverage")
	}
}

func TestRateLimited(t *testing.T) {
	c := providertest.Open(t, Adapter{}, provider.Config{}, "", func(*http.Request) (int, string) { return 429, "" })
	_, err := c.(provider.CurrentReader).Current(context.Background(), target)
	if !errors.Is(err, fetch.ErrRateLimited) {
		t.Fatalf("got %v", err)
	}
}

func TestConditionCodes(t *testing.T) {
	for _, code := range []string{"clear", "partly-cloudy", "variable-cloudiness", "cloudy-with-sunny-intervals", "cloudy", "rain-showers",
		"light-rain-at-times", "rain-at-times", "light-rain", "rain", "heavy-rain", "thunder", "isolated-thunderstorms", "thunderstorms",
		"heavy-rain-with-thunderstorms", "sleet-showers", "sleet-at-times", "light-sleet", "sleet", "freezing-rain", "hail", "snow-showers",
		"light-snow-at-times", "snow-at-times", "light-snow", "snow", "heavy-snow", "snowstorm", "fog", "squall"} {
		if Condition(code) == weather.ConditionUnknown || Description(code) == "" {
			t.Errorf("code %q unmapped", code)
		}
	}
	if Condition("something-new") != weather.ConditionUnknown {
		t.Error("an unknown code was guessed")
	}
}

func TestLive(t *testing.T) {
	c := providertest.Live(t, Adapter{}, provider.Config{})
	ctx := context.Background()
	if _, err := c.(provider.ForecastReader).Forecast(ctx, target); err != nil {
		t.Fatal(err)
	}
	if _, err := c.(provider.CurrentReader).Current(ctx, target); err != nil {
		t.Fatal(err)
	}
}
