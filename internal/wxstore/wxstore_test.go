package wxstore_test

import (
	"context"
	"database/sql"
	"slices"
	"testing"
	"time"

	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/storetest"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
	"github.com/aurimasniekis/go-cirrus/internal/wxstore"
)

// The metric columns of the migration must match the registry.
func TestSchemaMatchesRegistry(t *testing.T) {
	st := storetest.Open(t)
	fixed := map[string][]string{
		"observations": {"location_id", "provider_id", "classification", "station", "observed_at", "interval_s", "model", "condition", "condition_code",
			"condition_text", "retrieved_at", "revision"},
		"forecast_hourly": {"snapshot_id", "valid_at", "interval_s", "condition", "condition_code"},
		"forecast_daily":  {"snapshot_id", "date", "condition", "condition_code", "sunrise", "sunset", "derived", "coverage"},
		"daily_summaries": {"location_id", "provider_id", "date", "classification", "condition", "coverage", "hours", "computed_at"},
		"air_quality":     {"location_id", "provider_id", "valid_at", "classification", "retrieved_at"},
	}
	scope := map[string]weather.Scope{"observations": weather.ScopePoint, "forecast_hourly": weather.ScopePoint, "forecast_daily": weather.ScopeDaily,
		"daily_summaries": weather.ScopeDaily, "air_quality": weather.ScopeAir}
	for table, skip := range fixed {
		rows, err := st.Read().QueryContext(t.Context(), `SELECT name FROM pragma_table_info(?)`, table)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close() //nolint:errcheck // test
		var got []string
		for rows.Next() {
			var n string
			_ = rows.Scan(&n)
			if !slices.Contains(skip, n) {
				got = append(got, n)
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		var want []string
		for _, m := range weather.Metrics(scope[table]) {
			want = append(want, string(m))
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s columns\n got %v\nwant %v", table, got, want)
		}
	}
}

func f(v float64) *float64 { return &v }

func TestObservationsRevisionsAndMissing(t *testing.T) {
	s := wxstore.New(storetest.Open(t))
	ctx := store.System(context.Background(), "test")
	at := time.Date(2026, 12, 21, 8, 0, 0, 0, time.UTC)
	o := weather.Observation{Time: at, Classification: weather.Observed, Station: "vilniaus-ams", IntervalSeconds: 3600,
		Values: weather.Values{weather.Temperature: -2.5, weather.Precipitation: 0}}
	r, err := s.PutObservations(ctx, "loc", "prv", []weather.Observation{o}, at)
	if err != nil || r.Inserted != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	if r, _ = s.PutObservations(ctx, "loc", "prv", []weather.Observation{o}, at); r.Same != 1 {
		t.Fatalf("same data: %+v", r)
	}
	o.Values = weather.Values{weather.Temperature: -2.7, weather.Precipitation: 0}
	if r, _ = s.PutObservations(ctx, "loc", "prv", []weather.Observation{o}, at); r.Revised != 1 {
		t.Fatalf("corrected data: %+v", r)
	}
	got, err := s.LatestObservation(ctx, "loc", "prv", weather.Observed)
	if err != nil || got == nil {
		t.Fatal(err)
	}
	if got.Revision != 2 || got.Values[weather.Temperature] != -2.7 {
		t.Fatalf("%+v", got)
	}
	if v, ok := got.Values[weather.Precipitation]; !ok || v != 0 {
		t.Error("a measured zero was lost")
	}
	if _, ok := got.Values[weather.Humidity]; ok {
		t.Error("an unknown value came back as a number")
	}
}

func TestSnapshotsDedupAndThin(t *testing.T) {
	st := storetest.Open(t)
	s := wxstore.New(st)
	ctx := store.System(context.Background(), "test")
	t0 := time.Date(2026, 12, 21, 6, 0, 0, 0, time.UTC)
	set := func(temp float64, issued time.Time) weather.ForecastSet {
		return weather.ForecastSet{IssuedAt: issued, Model: "m", Hourly: []weather.ForecastPoint{
			{Time: t0.Add(time.Hour), IntervalSeconds: 3600, Values: weather.Values{weather.Temperature: temp}},
			{Time: t0.Add(2 * time.Hour), IntervalSeconds: 3600, Values: weather.Values{weather.Temperature: temp + 1}},
		}, Daily: []weather.DailyPoint{{Date: "2026-12-21", Values: weather.Values{weather.TemperatureMax: temp + 3}, Coverage: 1}}}
	}
	spacing := 3 * time.Hour
	id1, out, err := s.PutForecast(ctx, "loc", "prv", set(1, t0), t0, spacing)
	if err != nil || out != wxstore.SnapshotNew {
		t.Fatal(out, err)
	}
	if id, out, _ := s.PutForecast(ctx, "loc", "prv", set(1, t0), t0.Add(time.Hour), spacing); out != wxstore.SnapshotUnchanged || id != id1 {
		t.Fatal("same forecast not deduplicated", out)
	}
	if id, out, _ := s.PutForecast(ctx, "loc", "prv", set(2, time.Time{}), t0.Add(2*time.Hour), spacing); out != wxstore.SnapshotReplaced || id != id1 {
		t.Fatal("a change within the spacing should replace the latest", out)
	}
	id2, out, _ := s.PutForecast(ctx, "loc", "prv", set(3, t0.Add(4*time.Hour)), t0.Add(4*time.Hour), spacing)
	if out != wxstore.SnapshotNew || id2 == id1 {
		t.Fatal("a forecast after the spacing should start a snapshot", out)
	}
	latest, err := s.LatestForecast(ctx, "loc", "prv")
	if err != nil || latest.ID != id2 || len(latest.Hourly) != 2 || len(latest.Daily) != 1 || latest.Daily[0].Values[weather.TemperatureMax] != 6 {
		t.Fatalf("%+v %v", latest, err)
	}
	old, _ := s.SnapshotAt(ctx, "loc", "prv", t0.Add(3*time.Hour))
	if old.ID != id1 || old.Hourly[0].Values[weather.Temperature] != 2 {
		t.Fatalf("snapshot at 09:00: %+v", old)
	}
	vals, err := s.ForecastValues(ctx, "loc", "prv", weather.Temperature, t0, t0.Add(3*time.Hour))
	if err != nil || len(vals) != 4 {
		t.Fatalf("%d forecast values, %v", len(vals), err)
	}
	var n int
	_ = st.Read().QueryRowContext(ctx, `SELECT COUNT(*) FROM forecast_hourly`).Scan(&n)
	if n != 4 {
		t.Fatalf("%d hourly rows: the replaced snapshot left rows", n)
	}
	var nullDew sql.NullFloat64
	_ = st.Read().QueryRowContext(ctx, `SELECT dew_point FROM forecast_hourly LIMIT 1`).Scan(&nullDew)
	if nullDew.Valid {
		t.Error("missing dew point stored as a number")
	}
}

func TestSummaries(t *testing.T) {
	s := wxstore.New(storetest.Open(t))
	ctx := store.System(context.Background(), "test")
	loc := weather.ZoneOr("Europe/Vilnius")
	var obs []weather.Observation
	start := time.Date(2026, 12, 20, 0, 0, 0, 0, loc)
	for h := 1; h <= 24; h++ {
		obs = append(obs, weather.Observation{Time: start.Add(time.Duration(h) * time.Hour), Classification: weather.Observed, IntervalSeconds: 3600,
			Values: weather.Values{weather.Temperature: float64(h) - 12, weather.Precipitation: 0.5}})
	}
	if _, err := s.PutObservations(ctx, "loc", "prv", obs, time.Now()); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Summarize(ctx, "loc", "prv", []string{"2026-12-20"}, 54.68, 25.28, loc); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	list, err := s.Summaries(ctx, "loc", nil, "2026-12-20", "2026-12-20")
	if err != nil || len(list) != 1 {
		t.Fatal(err)
	}
	d := list[0]
	if d.Values[weather.TemperatureMin] != -11 || d.Values[weather.TemperatureMax] != 11 || d.Values[weather.PrecipitationSum] != 12 || d.Coverage < 0.99 {
		t.Fatalf("%+v", d)
	}
	_ = f
}
