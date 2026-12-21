package metno

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/provider/providertest"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
)

var vilnius = weather.Target{Latitude: 54.68721234, Longitude: 25.27979876, Timezone: "Europe/Vilnius"}

func TestRecordedForecast(t *testing.T) {
	var query string
	c := providertest.Open(t, Adapter{}, provider.Config{}, "", func(r *http.Request) (int, string) {
		query = r.URL.RawQuery
		return 200, providertest.Fixture(t, "locationforecast-complete-vilnius.json")
	})
	set, err := c.(provider.ForecastReader).Forecast(context.Background(), vilnius)
	if err != nil {
		t.Fatal(err)
	}
	if query != "lat=54.6872&lon=25.2798" {
		t.Errorf("coordinates not truncated to 4 decimals: %s", query)
	}
	if set.IssuedAt.IsZero() || len(set.Hourly) != 84 {
		t.Fatalf("issued %v, %d points", set.IssuedAt, len(set.Hourly))
	}
	// Period totals sit at the end of their period.
	first, second := set.Hourly[0], set.Hourly[1]
	if _, ok := first.Values[weather.Precipitation]; ok {
		t.Error("the first point carries a period that started before the forecast")
	}
	if _, ok := second.Values[weather.Precipitation]; !ok || second.IntervalSeconds != 3600 || second.Condition == "" {
		t.Errorf("second point %+v", second)
	}
	if _, ok := second.Values[weather.PrecipitationProbability]; !ok {
		t.Error("Vilnius has precipitation probability in the Nordic area")
	}
	six := 0
	for _, p := range set.Hourly {
		if p.IntervalSeconds == 6*3600 {
			six++
		}
	}
	if six == 0 {
		t.Error("no 6-hour periods")
	}
	// No hour may be counted twice in a day's total.
	day := set.Daily[2]
	from, to, _ := weather.DayBounds(day.Date, weather.ZoneOr("Europe/Vilnius"))
	_, covered, _ := weather.Accumulate(set.Hourly, weather.Precipitation, from, to)
	if covered > to.Sub(from) {
		t.Errorf("%s covers %v", day.Date, covered)
	}
	last := set.Hourly[len(set.Hourly)-1]
	if last.Time.Sub(set.Hourly[0].Time) < 8*24*time.Hour {
		t.Errorf("horizon only %v", last.Time.Sub(set.Hourly[0].Time))
	}
}

func TestSymbols(t *testing.T) {
	cases := map[string]weather.Condition{
		"clearsky_day": weather.ConditionClear, "fair_night": weather.ConditionMostlyClear, "partlycloudy_polartwilight": weather.ConditionPartlyCloudy,
		"cloudy": weather.ConditionCloudy, "fog": weather.ConditionFog, "lightrain": weather.ConditionRain, "heavyrainshowers_day": weather.ConditionHeavyRain,
		"lightssleetshowersandthunder_day": weather.ConditionThunderstorm, "heavysnow": weather.ConditionHeavySnow, "lightsnowshowers_night": weather.ConditionSnow,
		"sleet": weather.ConditionSleet, "mystery": weather.ConditionUnknown,
	}
	for code, want := range cases {
		if got := Condition(code); got != want {
			t.Errorf("%s → %s, want %s", code, got, want)
		}
	}
}

func TestLive(t *testing.T) {
	c := providertest.Live(t, Adapter{}, provider.Config{})
	if _, err := c.(provider.ForecastReader).Forecast(context.Background(), vilnius); err != nil {
		t.Fatal(err)
	}
}
