package wxview_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aurimasniekis/go-cirrus/internal/weather"
	"github.com/aurimasniekis/go-cirrus/internal/wxview"
)

func f64(v float64) *float64 { return &v }

func TestFindWindows(t *testing.T) {
	f := setup(t)
	// 2026-12-21 in Vilnius: sunrise ≈ 08:59, sunset ≈ 15:57 local (UTC+2).
	start := time.Date(2026, 12, 21, 6, 0, 0, 0, time.UTC) // 08:00 local
	f.now = start
	var hourly []weather.ForecastPoint
	for h := 1; h <= 12; h++ {
		v := weather.Values{weather.Temperature: 2, weather.WindSpeed: 3, weather.PrecipitationProbability: 10}
		switch h {
		case 4: // 09:00–10:00 local: windy
			v[weather.WindSpeed] = 9
		case 8: // no PoP for 13:00–14:00
			delete(v, weather.PrecipitationProbability)
		}
		hourly = append(hourly, weather.ForecastPoint{Time: start.Add(time.Duration(h) * time.Hour), IntervalSeconds: 3600, Values: v})
	}
	if _, _, err := f.wx.PutForecast(f.ctx, f.loc.ID, f.om.ID, weather.ForecastSet{Hourly: hourly}, start, time.Hour); err != nil {
		t.Fatal(err)
	}
	q := wxview.WindowQuery{From: start, To: start.Add(12 * time.Hour), Duration: 2 * time.Hour, Conditions: map[weather.Metric]wxview.Range{
		weather.WindSpeed: {Max: f64(5.5)}, weather.PrecipitationProbability: {Max: f64(20)}, weather.Temperature: {Min: f64(0)}}}
	w, err := f.view.FindWindows(f.ctx, f.loc, q, weather.MetricUnits)
	if err != nil {
		t.Fatal(err)
	}
	// Each step covers the hour ending at its time: windy 11–12, PoP
	// missing 15–16. Runs (local): 08–11, 12–15, 16–20.
	starts := func(w wxview.Windows) string {
		var out []string
		for _, x := range w.Windows {
			out = append(out, x.Start.Format("15:04")+"/"+strconv.Itoa(x.DurationMinutes))
		}
		return strings.Join(out, " ")
	}
	if got := starts(w); got != "08:00/180 12:00/180 16:00/240" {
		t.Fatalf("windows %s", got)
	}
	if len(w.Limitations) == 0 {
		t.Error("the missing PoP hour is not reported")
	}
	// Daylight only (sunrise 08:59, sunset 15:57 local): 09–11 and 12–15.
	q.DaylightOnly = true
	if w, _ = f.view.FindWindows(f.ctx, f.loc, q, weather.MetricUnits); starts(w) != "09:00/120 12:00/180" {
		t.Fatalf("daylight %s", starts(w))
	}
	q.DaylightOnly, q.Duration = false, 4*time.Hour
	if w, _ = f.view.FindWindows(f.ctx, f.loc, q, weather.MetricUnits); starts(w) != "16:00/240" || w.Windows[0].Ranges[weather.Temperature] != [2]float64{2, 2} {
		t.Fatalf("4h %s", starts(w))
	}
	// Later, in the middle of an hour, the past is no window: the first run
	// starts now and is shorter by the minutes gone.
	f.now = start.Add(46*time.Minute + 30*time.Second)
	q.Duration = 2 * time.Hour
	if w, _ = f.view.FindWindows(f.ctx, f.loc, q, weather.MetricUnits); starts(w) != "08:46/134 12:00/180 16:00/240" {
		t.Fatalf("mid-hour %s", starts(w))
	}
}

func TestForecastChangesAndAt(t *testing.T) {
	f := setup(t)
	mk := func(temp float64) weather.ForecastSet {
		var hourly []weather.ForecastPoint
		for h := 1; h <= 24; h++ {
			hourly = append(hourly, weather.ForecastPoint{Time: f.now.Add(time.Duration(h) * time.Hour), IntervalSeconds: 3600,
				Values: weather.Values{weather.Temperature: temp}})
		}
		return weather.ForecastSet{Hourly: hourly}
	}
	early := f.now.Add(-6 * time.Hour)
	if _, _, err := f.wx.PutForecast(f.ctx, f.loc.ID, f.om.ID, mk(1), early, time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.wx.PutForecast(f.ctx, f.loc.ID, f.om.ID, mk(3.5), f.now.Add(-time.Minute), time.Hour); err != nil {
		t.Fatal(err)
	}
	ch, err := f.view.ForecastChanges(f.ctx, f.loc, "", nil, []weather.Metric{weather.Temperature}, 24, weather.MetricUnits)
	if err != nil {
		t.Fatal(err)
	}
	if len(ch.Metrics) != 1 || ch.Metrics[0].MeanDelta != 2.5 || len(ch.Metrics[0].Changes) != 24 || ch.Before == nil {
		t.Fatalf("%+v", ch)
	}
	at, err := f.view.ForecastAt(f.ctx, f.loc, "open-meteo", early.Add(time.Minute), wxview.ForecastOptions{Hours: 48})
	if err != nil || at.Source.Provider != "open-meteo" || len(at.Hourly) == 0 || at.Hourly[0].Values[weather.Temperature] != 1 {
		t.Fatalf("%+v %v", at, err)
	}
}

func TestStatistics(t *testing.T) {
	f := setup(t)
	loc := f.loc.Zone()
	for d := 1; d <= 3; d++ {
		day := time.Date(2026, 12, d, 0, 0, 0, 0, loc)
		for h := 1; h <= 24; h++ {
			at := day.Add(time.Duration(h) * time.Hour)
			f.observe(t, f.lt, weather.Observed, at, weather.Values{weather.Temperature: float64(d) - 3 + float64(h%3), weather.Precipitation: 0.1 * float64(d)})
		}
	}
	dates := []string{"2026-12-01", "2026-12-02", "2026-12-03"}
	if _, err := f.wx.Summarize(f.ctx, f.loc.ID, f.lt.ID, dates, f.loc.Latitude, f.loc.Longitude, loc); err != nil {
		t.Fatal(err)
	}
	st, err := f.view.Statistics(f.ctx, f.loc, "2026-12-01", "2026-12-05", "", nil, weather.MetricUnits)
	if err != nil {
		t.Fatal(err)
	}
	if st.DaysTotal != 5 || st.DaysWithData != 3 || len(st.Missing) != 2 || st.Provider != "meteo-lt" {
		t.Fatalf("%+v", st)
	}
	var sum *float64
	for _, s := range st.Stats {
		if s.Metric == weather.PrecipitationSum {
			sum = s.Sum
		}
	}
	// Precipitation ending at midnight belongs to the day before (2.4 + 4.8
	// + 7.2 mm), but the midnight temperature to its own date, so 3
	// December has a frosty reading from the 2nd's loop.
	if sum == nil || *sum != 14.4 || st.Counts["wet_days"] != 3 || st.Counts["frost_days"] != 3 {
		t.Fatalf("sum %v counts %v", sum, st.Counts)
	}
}
