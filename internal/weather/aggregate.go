package weather

import (
	"math"
	"slices"
	"time"
)

// PointOf turns an observation into a point (they share the accumulation
// convention).
func PointOf(o Observation) ForecastPoint {
	return ForecastPoint{Time: o.Time, IntervalSeconds: o.IntervalSeconds, Values: o.Values, Condition: o.Condition, ConditionCode: o.ConditionCode}
}

// Accumulate sums the accumulation metric m over points whose periods lie in
// [from, to), skipping periods that overlap one already counted (so 1 h and
// 6 h totals of the same hours are never added together) or that straddle
// the bounds. It returns the total, the seconds covered and whether any
// value was found.
func Accumulate(points []ForecastPoint, m Metric, from, to time.Time) (sum float64, covered time.Duration, ok bool) {
	type span struct {
		start, end time.Time
		v          float64
	}
	var spans []span
	for _, p := range points {
		v, has := p.Values[m]
		if !has || p.IntervalSeconds <= 0 {
			continue
		}
		s, e := p.Start(), p.Time
		if s.Before(from) || e.After(to) {
			continue
		}
		spans = append(spans, span{s, e, v})
	}
	// Shorter periods first at equal start: finer data wins.
	slices.SortFunc(spans, func(a, b span) int {
		if c := a.start.Compare(b.start); c != 0 {
			return c
		}
		return a.end.Compare(b.end)
	})
	var last time.Time
	for _, s := range spans {
		if s.start.Before(last) {
			continue
		}
		sum += s.v
		covered += s.end.Sub(s.start)
		last, ok = s.end, true
	}
	return sum, covered, ok
}

// CircularMean averages directions in degrees, weighted (by speed, say);
// it returns false when the directions cancel out or there are none.
func CircularMean(dirs, weights []float64) (float64, bool) {
	var x, y float64
	for i, d := range dirs {
		w := 1.0
		if weights != nil {
			w = weights[i]
		}
		r := d * math.Pi / 180
		x += w * math.Cos(r)
		y += w * math.Sin(r)
	}
	if len(dirs) == 0 || math.Hypot(x, y) < 1e-9 {
		return 0, false
	}
	deg := math.Atan2(y, x) * 180 / math.Pi
	if deg < 0 {
		deg += 360
	}
	return math.Mod(deg, 360), true
}

// stats collects an instant metric's values.
type stats struct {
	n             int
	min, max, sum float64
}

func (s *stats) add(v float64) {
	if s.n == 0 || v < s.min {
		s.min = v
	}
	if s.n == 0 || v > s.max {
		s.max = v
	}
	s.n++
	s.sum += v
}

// DeriveDay summarizes the points of one local day. Instant values count
// when their time falls in the day; accumulations when their period lies
// inside it. Sun times come from the solar equations.
func DeriveDay(points []ForecastPoint, date string, lat, lon float64, loc *time.Location) (DailyPoint, bool) {
	from, to, err := DayBounds(date, loc)
	if err != nil {
		return DailyPoint{}, false
	}
	d := DailyPoint{Date: date, Values: Values{}, Derived: true}
	var temp, app, hum, pres, wind, gust, prob, uv stats
	var dirs, dirW []float64
	conds := map[Condition]int{}
	var worstWet Condition
	var instantCovered int
	wetHours := 0
	for _, p := range points {
		inDay := !p.Time.Before(from) && p.Time.Before(to)
		inPeriod := !p.Start().Before(from) && !p.Time.After(to)
		if inDay {
			instantCovered++
			if v, ok := p.Values[Temperature]; ok {
				temp.add(v)
			}
			if v, ok := p.Values[ApparentTemperature]; ok {
				app.add(v)
			}
			if v, ok := p.Values[Humidity]; ok {
				hum.add(v)
			}
			if v, ok := p.Values[PressureMSL]; ok {
				pres.add(v)
			}
			if v, ok := p.Values[WindSpeed]; ok {
				wind.add(v)
				if dir, ok := p.Values[WindDirection]; ok {
					dirs, dirW = append(dirs, dir), append(dirW, math.Max(v, 0.1))
				}
			}
			if v, ok := p.Values[UVIndex]; ok {
				uv.add(v)
			}
			if p.Condition != "" && p.Condition != ConditionUnknown {
				h := p.Time.In(loc).Hour()
				if h >= 6 && h < 22 {
					conds[p.Condition]++
				}
				if p.Condition.Wet() && p.Condition.Severity() > worstWet.Severity() {
					worstWet = p.Condition
				}
			}
		}
		if inPeriod {
			if v, ok := p.Values[WindGust]; ok {
				gust.add(v)
			}
			if v, ok := p.Values[PrecipitationProbability]; ok {
				prob.add(v)
			}
			if v, ok := p.Values[Precipitation]; ok && p.IntervalSeconds == 3600 && v >= 0.1 {
				wetHours++
			}
		}
	}
	if instantCovered == 0 && gust.n == 0 && prob.n == 0 {
		return d, false
	}
	set := func(m Metric, s stats, f func(stats) float64) {
		if s.n > 0 {
			d.Values[m] = Round(f(s), 2)
		}
	}
	minOf := func(s stats) float64 { return s.min }
	maxOf := func(s stats) float64 { return s.max }
	mean := func(s stats) float64 { return s.sum / float64(s.n) }
	set(TemperatureMin, temp, minOf)
	set(TemperatureMax, temp, maxOf)
	set(TemperatureMean, temp, mean)
	set(ApparentTemperatureMin, app, minOf)
	set(ApparentTemperatureMax, app, maxOf)
	set(HumidityMean, hum, mean)
	set(PressureMean, pres, mean)
	set(WindSpeedMax, wind, maxOf)
	set(WindGustMax, gust, maxOf)
	set(PrecipitationProbabilityMax, prob, maxOf)
	set(UVIndexMax, uv, maxOf)
	if dir, ok := CircularMean(dirs, dirW); ok {
		d.Values[WindDirectionDominant] = math.Round(dir)
	}
	dayLen := to.Sub(from)
	var covered time.Duration
	for _, x := range []struct{ point, day Metric }{{Precipitation, PrecipitationSum}, {Rain, RainSum}, {Snowfall, SnowfallSum}, {SunshineDuration, SunshineDurationSum}} {
		if sum, c, ok := Accumulate(points, x.point, from, to); ok {
			d.Values[x.day] = Round(sum, 2)
			if x.point == Precipitation {
				covered = c
			}
		}
	}
	if covered > 0 {
		d.Values[PrecipitationHours] = float64(wetHours) * 3600
		d.Coverage = Round(covered.Seconds()/dayLen.Seconds(), 3)
	} else if instantCovered > 0 {
		d.Coverage = Round(math.Min(1, float64(instantCovered)*3600/dayLen.Seconds()), 3)
	}
	// The day's condition: the worst wet condition when it rained enough to
	// matter, otherwise the most common daytime condition.
	total, _ := d.Values.Get(PrecipitationSum)
	pmax, _ := d.Values.Get(PrecipitationProbabilityMax)
	switch {
	case worstWet != "" && (total >= 0.5 || pmax >= 50):
		d.Condition = worstWet
	case len(conds) > 0:
		best, n := ConditionUnknown, 0
		for _, c := range Conditions {
			if conds[c] > n {
				best, n = c, conds[c]
			}
		}
		d.Condition = best
	}
	if st, err := Sun(date, lat, lon, loc); err == nil {
		d.Sunrise, d.Sunset = st.Sunrise, st.Sunset
		d.Values[DaylightDuration] = math.Round(st.Daylight)
	}
	return d, true
}

// DeriveDaily summarizes points into local days, in order.
func DeriveDaily(points []ForecastPoint, lat, lon float64, loc *time.Location) []DailyPoint {
	seen := map[string]bool{}
	var dates []string
	for _, p := range points {
		for _, t := range []time.Time{p.Time, p.Start()} {
			if d := LocalDate(t, loc); !seen[d] {
				seen[d] = true
				dates = append(dates, d)
			}
		}
	}
	slices.Sort(dates)
	var out []DailyPoint
	for _, date := range dates {
		if d, ok := DeriveDay(points, date, lat, lon, loc); ok {
			out = append(out, d)
		}
	}
	return out
}
