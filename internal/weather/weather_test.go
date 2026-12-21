package weather

import (
	"math"
	"testing"
	"time"
)

func near(a, b, eps float64) bool { return math.Abs(a-b) <= eps }

func TestUnitRoundTrip(t *testing.T) {
	cases := []struct {
		q    Quantity
		u    Unit
		v    float64
		want float64
	}{
		{QTemperature, Fahrenheit, -40, -40},
		{QTemperature, Fahrenheit, 0, 32},
		{QTemperature, Fahrenheit, -3, 26.6},
		{QSpeed, KmPerHour, 5.5, 19.8},
		{QSpeed, Knots, 10, 19.438},
		{QSpeed, MilesPerHour, 10, 22.369},
		{QPrecipitation, Inches, 25.4, 1},
		{QSnow, Inches, 2.54, 1},
		{QPressure, InchesHg, 1013.25, 29.921},
		{QDistance, Kilometers, 10000, 10},
	}
	for _, c := range cases {
		got := FromCanonical(c.q, c.u, c.v)
		if !near(got, c.want, 0.01) {
			t.Errorf("%s %v→%s = %v, want %v", c.q, c.v, c.u, got, c.want)
		}
		if back := ToCanonical(c.q, c.u, got); !near(back, c.v, 1e-9) {
			t.Errorf("%s round trip %v → %v", c.q, c.v, back)
		}
	}
	if d := ConvertDelta(QTemperature, Fahrenheit, 1); !near(d, 1.8, 1e-9) {
		t.Errorf("a 1 °C change is %v °F", d)
	}
}

func TestUnitPrefsValidate(t *testing.T) {
	if err := ImperialUnits.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := (UnitPrefs{Temperature: "kelvin"}).Validate(); err == nil {
		t.Fatal("kelvin accepted")
	}
	if u := (UnitPrefs{}).For(QSpeed); u != MetersPerSecond {
		t.Fatalf("empty prefs give %s", u)
	}
}

func TestDayBoundsAcrossDST(t *testing.T) {
	loc, err := LoadZone("Europe/Vilnius")
	if err != nil {
		t.Fatal(err)
	}
	for date, hours := range map[string]float64{"2026-03-29": 23, "2026-10-25": 25, "2026-06-15": 24} {
		from, to, err := DayBounds(date, loc)
		if err != nil {
			t.Fatal(err)
		}
		if got := to.Sub(from).Hours(); got != hours {
			t.Errorf("%s has %v hours, want %v", date, got, hours)
		}
	}
	from, _, _ := DayBounds("2026-06-15", loc)
	if want := time.Date(2026, 6, 14, 21, 0, 0, 0, time.UTC); !from.Equal(want) {
		t.Errorf("Vilnius day starts at %v, want %v", from, want)
	}
}

func hourly(start time.Time, n int, f func(i int) Values) []ForecastPoint {
	out := make([]ForecastPoint, n)
	for i := range out {
		out[i] = ForecastPoint{Time: start.Add(time.Duration(i+1) * time.Hour), IntervalSeconds: 3600, Values: f(i)}
	}
	return out
}

func TestAccumulateSkipsOverlaps(t *testing.T) {
	start := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	pts := hourly(start, 6, func(int) Values { return Values{Precipitation: 1} })
	// A 6-hour total of the same hours must not be added again.
	pts = append(pts, ForecastPoint{Time: start.Add(6 * time.Hour), IntervalSeconds: 6 * 3600, Values: Values{Precipitation: 6}})
	sum, covered, ok := Accumulate(pts, Precipitation, start, start.Add(24*time.Hour))
	if !ok || sum != 6 || covered != 6*time.Hour {
		t.Fatalf("sum %v covered %v ok %v; want 6 over 6h", sum, covered, ok)
	}
	// A period straddling the bounds is left out.
	sum, _, _ = Accumulate(pts, Precipitation, start.Add(30*time.Minute), start.Add(24*time.Hour))
	if sum != 5 {
		t.Fatalf("straddling period counted: %v", sum)
	}
}

func TestMissingIsNotZero(t *testing.T) {
	loc := time.UTC
	start := time.Date(2026, 6, 15, 0, 0, 0, 0, loc)
	dry := hourly(start, 24, func(int) Values { return Values{Temperature: 20, Precipitation: 0} })
	unknown := hourly(start, 24, func(int) Values { return Values{Temperature: 20} })
	d1, _ := DeriveDay(dry, "2026-06-15", 54.7, 25.3, loc)
	d2, _ := DeriveDay(unknown, "2026-06-15", 54.7, 25.3, loc)
	if v, ok := d1.Values[PrecipitationSum]; !ok || v != 0 {
		t.Errorf("a dry day reports %v (known %v)", v, ok)
	}
	if v, ok := d2.Values[PrecipitationSum]; ok {
		t.Errorf("a day without precipitation data reports %v", v)
	}
}

func TestDeriveDayTemperaturesBelowZero(t *testing.T) {
	loc := ZoneOr("Europe/Vilnius")
	from, _, _ := DayBounds("2026-01-15", loc)
	pts := make([]ForecastPoint, 0, 24)
	for i := range 24 {
		pts = append(pts, ForecastPoint{Time: from.Add(time.Duration(i) * time.Hour), IntervalSeconds: 3600,
			Values: Values{Temperature: -10 + float64(i)/2, Snowfall: 0.2}, Condition: ConditionSnow})
	}
	d, ok := DeriveDay(pts, "2026-01-15", 54.7, 25.3, loc)
	if !ok || d.Values[TemperatureMin] != -10 || d.Values[TemperatureMax] != 1.5 {
		t.Fatalf("got %+v", d.Values)
	}
	// The first point's period starts the evening before and is not counted.
	if got := d.Values[SnowfallSum]; !near(got, 4.6, 1e-9) {
		t.Errorf("snowfall %v, want 23 hours of 0.2", got)
	}
	if d.Sunrise == nil || d.Sunset == nil || !d.Sunrise.Before(*d.Sunset) {
		t.Errorf("sun times %v %v", d.Sunrise, d.Sunset)
	}
}

func TestCircularMeanCrossesNorth(t *testing.T) {
	got, ok := CircularMean([]float64{350, 10}, nil)
	if !ok || !(near(got, 0, 1e-6) || near(got, 360, 1e-6)) {
		t.Fatalf("mean of 350 and 10 is %v", got)
	}
	if _, ok := CircularMean([]float64{90, 270}, nil); ok {
		t.Fatal("opposite directions have a mean")
	}
}

func TestSunVilnius(t *testing.T) {
	loc := ZoneOr("Europe/Vilnius")
	st, err := Sun("2026-06-21", 54.6872, 25.2797, loc)
	if err != nil || st.Sunrise == nil {
		t.Fatal(err)
	}
	// Published: sunrise 04:42, sunset 22:00 local on the solstice.
	rise := st.Sunrise.In(loc)
	set := st.Sunset.In(loc)
	if rise.Hour() != 4 || rise.Minute() < 35 || rise.Minute() > 50 {
		t.Errorf("sunrise %v", rise)
	}
	if set.Hour() != 21 && set.Hour() != 22 {
		t.Errorf("sunset %v", set)
	}
	polar, _ := Sun("2026-06-21", 78.2, 15.6, time.UTC)
	if polar.Polar != "day" {
		t.Errorf("Svalbard in June: %+v", polar)
	}
}

func TestDistanceAndPolygon(t *testing.T) {
	// Vilnius – Kaunas is about 92 km.
	if d := Distance(54.6872, 25.2797, 54.8985, 23.9036); d < 88000 || d > 95000 {
		t.Errorf("Vilnius–Kaunas %v m", d)
	}
	square := [][2]float64{{54, 25}, {54, 26}, {55, 26}, {55, 25}}
	if !InPolygon(54.5, 25.5, square) || InPolygon(53.9, 25.5, square) {
		t.Error("point in polygon")
	}
}

func TestWMOUnknownCode(t *testing.T) {
	if WMO(42) != ConditionUnknown || WMO(0) != ConditionClear || WMO(99) != ConditionHail {
		t.Error("WMO mapping")
	}
}
