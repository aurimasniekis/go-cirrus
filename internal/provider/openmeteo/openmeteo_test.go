package openmeteo

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/provider/providertest"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
)

var vilnius = weather.Target{Latitude: 54.6872, Longitude: 25.2797, Timezone: "Europe/Vilnius", Country: "LT"}

func TestParseRecordedForecast(t *testing.T) {
	body, err := os.ReadFile("testdata/forecast.json")
	if err != nil {
		t.Fatal(err)
	}
	set, err := parseForecast(body, vilnius, time.Now(), "best_match")
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Hourly) != 168 || len(set.Daily) != 10 {
		t.Fatalf("%d hours, %d days", len(set.Hourly), len(set.Daily))
	}
	h := set.Hourly[0]
	for _, m := range []weather.Metric{weather.Temperature, weather.Humidity, weather.WindSpeed, weather.Precipitation, weather.PrecipitationProbability, weather.SnowDepth} {
		if _, ok := h.Values[m]; !ok {
			t.Errorf("first hour lacks %s", m)
		}
	}
	if h.IntervalSeconds != 3600 || h.Condition == "" || h.ConditionCode == "" {
		t.Errorf("first hour %+v", h)
	}
	d := set.Daily[0]
	loc := weather.ZoneOr("Europe/Vilnius")
	start, _, _ := weather.DayBounds(d.Date, loc)
	if d.Sunrise == nil || d.Sunset == nil || !d.Sunrise.After(start) {
		t.Errorf("day %s sun %v %v", d.Date, d.Sunrise, d.Sunset)
	}
	if v, ok := d.Values[weather.PrecipitationHours]; ok && int(v)%3600 != 0 {
		t.Errorf("precipitation hours not converted to seconds: %v", v)
	}
	if set.Current == nil || set.Current.Classification != weather.ModeledCurrent || set.Current.IntervalSeconds != 900 {
		t.Fatalf("current %+v", set.Current)
	}
}

func TestNullsAreMissing(t *testing.T) {
	body := `{"timezone":"UTC","hourly":{"time":[1797804000,1797807600],"temperature_2m":[1.5,null],"precipitation":[0,null],"weather_code":[61,null]}}`
	set, err := parseForecast([]byte(body), weather.Target{}, time.Now(), "best_match")
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := set.Hourly[0].Values[weather.Precipitation]; !ok || v != 0 {
		t.Errorf("a zero became %v/%v", v, ok)
	}
	if _, ok := set.Hourly[1].Values[weather.Temperature]; ok {
		t.Error("a null became a value")
	}
	if set.Hourly[1].Condition != "" {
		t.Errorf("a null code became %q", set.Hourly[1].Condition)
	}
}

func TestErrorBody(t *testing.T) {
	c := clientFor(t, func(*http.Request) (int, string) {
		return 400, `{"error":true,"reason":"Cannot initialize WeatherVariable from invalid String value x"}`
	})
	_, err := c.Forecast(context.Background(), vilnius)
	if err == nil || !strings.Contains(err.Error(), "invalid String") {
		t.Fatalf("got %v", err)
	}
}

func TestCommercialHostWithAPIKey(t *testing.T) {
	var host, key string
	c := clientFor(t, func(r *http.Request) (int, string) {
		host, key = r.URL.Host, r.URL.Query().Get("apikey")
		return 200, `{"current":{"time":1797841800,"interval":900,"temperature_2m":5}}`
	})
	c.d.APIKey = "k123"
	if _, err := c.Current(context.Background(), vilnius); err != nil {
		t.Fatal(err)
	}
	if host != "customer-api.open-meteo.com" || key != "k123" {
		t.Fatalf("host %s key %s", host, key)
	}
}

func clientFor(t *testing.T, f providertest.Handler) *Client {
	t.Helper()
	return providertest.Open(t, Adapter{}, provider.Config{}, "", f).(*Client)
}

// Live checks the real API (CIRRUS_LIVE=1); it never runs in CI.
func TestLive(t *testing.T) {
	c := providertest.Live(t, Adapter{}, provider.Config{}).(*Client)
	ctx := context.Background()
	set, err := c.Forecast(ctx, vilnius)
	if err != nil || len(set.Hourly) < 100 || set.Current == nil {
		t.Fatalf("forecast: %v (%d hours)", err, len(set.Hourly))
	}
	aq, err := c.AirQuality(ctx, vilnius)
	if err != nil || len(aq.Hourly) == 0 {
		t.Fatalf("air quality: %v", err)
	}
	hist, err := c.History(ctx, vilnius, time.Now().AddDate(0, 0, -30), time.Now().AddDate(0, 0, -23))
	if err != nil || len(hist) < 24*6 {
		t.Fatalf("history: %v (%d)", err, len(hist))
	}
	places, err := c.Search(ctx, "Kaunas", 5)
	if err != nil || len(places) == 0 || places[0].Country != "LT" {
		t.Fatalf("search: %v %+v", err, places)
	}
}
