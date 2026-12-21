package wxview

import (
	"context"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
	"github.com/aurimasniekis/go-cirrus/internal/wxstore"
)

// --- air quality ---

// AirPoint is air quality at a time.
type AirPoint struct {
	Time           time.Time                  `json:"time"`
	Classification weather.Classification     `json:"classification"`
	Values         map[weather.Metric]float64 `json:"values"`
}

// Air is air quality, pollen and UV of a location.
type Air struct {
	Location   LocationRef               `json:"location"`
	Source     Source                    `json:"source"`
	Current    *AirPoint                 `json:"current,omitempty"`
	Hourly     []AirPoint                `json:"hourly"`
	Units      map[weather.Metric]string `json:"units"`
	Fallback   bool                      `json:"fallback"`
	Considered []Source                  `json:"considered"`
}

// AirQuality answers current air quality and its forecast for the next
// hours from the first source with fresh enough data.
func (s *Service) AirQuality(ctx context.Context, l catalog.Location, hours int, only []weather.Metric) (Air, error) {
	now := s.now()
	if hours <= 0 {
		hours = 24
	}
	out := Air{Location: refOf(l), Hourly: []AirPoint{}, Units: map[weather.Metric]string{}, Considered: []Source{}}
	provs, err := s.providers(ctx)
	if err != nil {
		return out, err
	}
	for i, p := range l.SourcesFor(provider.AirQuality, provs) {
		src := sourceOf(p)
		recs, err := s.wx.AirQuality(ctx, l.ID, []string{p.ID}, now.Add(-3*time.Hour), now.Add(time.Duration(hours)*time.Hour))
		if err != nil {
			return out, err
		}
		if len(recs) == 0 {
			src.Note = "nothing collected yet"
			out.Considered = append(out.Considered, src)
			continue
		}
		latest := recs[0].RetrievedAt
		for _, r := range recs {
			if r.RetrievedAt.After(latest) {
				latest = r.RetrievedAt
			}
		}
		src.Time, src.Freshness = &latest, freshness(p, provider.AirQuality, latest, now)
		if src.Freshness == weather.Expired {
			out.Considered = append(out.Considered, src)
			continue
		}
		src.Used = true
		out.Considered = append(out.Considered, src)
		out.Source, out.Fallback = src, i > 0
		seen := map[weather.Metric]bool{}
		for _, r := range recs {
			pt := AirPoint{Time: r.Time, Classification: r.Classification, Values: convert(r.Values, only, weather.CanonicalUnits, seen)}
			if !r.Time.After(now) {
				// The latest value at or before now is current.
				out.Current = &pt
				continue
			}
			out.Hourly = append(out.Hourly, pt)
		}
		for m := range seen {
			out.Units[m] = weather.Symbol(weather.CanonicalUnits.For(weather.MustInfo(m).Quantity))
		}
		return out, nil
	}
	out.Source = Source{Freshness: weather.Unavailable}
	return out, nil
}

// --- the forecast as it was ---

// ForecastAt answers the forecast a provider had issued at a past time,
// from the hours following it.
func (s *Service) ForecastAt(ctx context.Context, l catalog.Location, providerSlug string, at time.Time, o ForecastOptions) (Forecast, error) {
	out := Forecast{Location: refOf(l), Hourly: []Point{}, Daily: []Day{}, Considered: []Source{}}
	provs, err := s.providers(ctx)
	if err != nil {
		return out, err
	}
	units := s.Units(ctx)
	if o.Units != (weather.UnitPrefs{}) {
		units = o.Units
	}
	for _, p := range l.SourcesFor(provider.HourlyForecast, provs) {
		if providerSlug != "" && p.Slug != providerSlug {
			continue
		}
		src := sourceOf(p)
		src.Classification = weather.Forecast
		snap, err := s.wx.SnapshotAt(ctx, l.ID, p.ID, at)
		if err != nil {
			return out, err
		}
		if snap == nil {
			src.Note = "no forecast stored from before that time"
			out.Considered = append(out.Considered, src)
			continue
		}
		ref := snap.Reference()
		src.Time, src.Used, src.Freshness = &ref, true, weather.Fresh
		out.Considered = append(out.Considered, src)
		out.Source, out.Model, out.IssuedAt, out.RetrievedAt = src, snap.Model, snap.IssuedAt, snap.RetrievedAt
		fill(&out, snap, o, units, at, l.Zone())
		return out, nil
	}
	out.Source = Source{Freshness: weather.Unavailable}
	return out, nil
}

// --- forecast changes ---

// Change is how a forecast value moved between two forecasts.
type Change struct {
	Time   time.Time `json:"time"`
	Before float64   `json:"before"`
	After  float64   `json:"after"`
	Delta  float64   `json:"delta"`
}

// MetricChanges are the changes of one metric.
type MetricChanges struct {
	Metric    weather.Metric `json:"metric"`
	Unit      string         `json:"unit"`
	MaxDelta  float64        `json:"max_abs_delta" doc:"Largest change, absolute"`
	MeanDelta float64        `json:"mean_delta" doc:"Average change: positive means the newer forecast is higher"`
	Changes   []Change       `json:"changes" doc:"Hours that changed by at least the threshold"`
}

// Changes compares a provider's latest forecast with an earlier one.
type Changes struct {
	Location LocationRef       `json:"location"`
	Provider string            `json:"provider"`
	Before   *wxstore.Snapshot `json:"before"`
	After    *wxstore.Snapshot `json:"after"`
	Metrics  []MetricChanges   `json:"metrics"`
	Note     string            `json:"note,omitempty"`
}

// ForecastChanges compares the latest forecast of a provider (the first
// forecast source when empty) with the one it had at since (default: the
// previous distinct forecast), over the next hours.
func (s *Service) ForecastChanges(ctx context.Context, l catalog.Location, providerSlug string, since *time.Time, metrics []weather.Metric,
	hours int, units weather.UnitPrefs) (Changes, error) {
	now := s.now()
	out := Changes{Location: refOf(l), Metrics: []MetricChanges{}}
	provs, err := s.providers(ctx)
	if err != nil {
		return out, err
	}
	// The named provider, else the first source with a forecast.
	var p *catalog.Provider
	var after *wxstore.Snapshot
	for _, x := range l.SourcesFor(provider.HourlyForecast, provs) {
		if providerSlug != "" && x.Slug != providerSlug {
			continue
		}
		snap, err := s.wx.LatestForecast(ctx, l.ID, x.ID)
		if err != nil {
			return out, err
		}
		if snap != nil {
			x := x
			p, after = &x, snap
			break
		}
	}
	if p == nil {
		out.Note = "no forecast collected yet"
		return out, nil
	}
	out.Provider = p.Slug
	var before *wxstore.Snapshot
	if since != nil {
		before, err = s.wx.SnapshotAt(ctx, l.ID, p.ID, *since)
	} else {
		var list []wxstore.Snapshot
		list, err = s.wx.Snapshots(ctx, l.ID, p.ID, time.Time{}, now, 2)
		if err == nil && len(list) == 2 {
			before, err = s.wx.SnapshotByID(ctx, list[1].ID)
		}
	}
	if err != nil {
		return out, err
	}
	if before == nil || before.ID == after.ID {
		out.After = after
		out.Note = "no earlier forecast to compare with"
		return out, nil
	}
	out.Before, out.After = before, after
	if len(metrics) == 0 {
		metrics = []weather.Metric{weather.Temperature, weather.Precipitation, weather.PrecipitationProbability, weather.WindSpeed}
	}
	if hours <= 0 {
		hours = 48
	}
	until := now.Add(time.Duration(hours) * time.Hour)
	old := map[int64]weather.ForecastPoint{}
	for _, pt := range before.Hourly {
		old[pt.Time.Unix()] = pt
	}
	for _, m := range metrics {
		info, ok := weather.Info(m)
		if !ok || info.Scope != weather.ScopePoint {
			continue
		}
		u := units.For(info.Quantity)
		mc := MetricChanges{Metric: m, Unit: weather.Symbol(u), Changes: []Change{}}
		threshold := changeThreshold(info)
		var sum float64
		n := 0
		for _, pt := range after.Hourly {
			if pt.Time.Before(now) || pt.Time.After(until) {
				continue
			}
			o, ok := old[pt.Time.Unix()]
			if !ok || o.IntervalSeconds != pt.IntervalSeconds {
				continue
			}
			a, ok1 := pt.Values[m]
			b, ok2 := o.Values[m]
			if !ok1 || !ok2 {
				continue
			}
			av, bv := present(info, u, a), present(info, u, b)
			d := weather.Round(av-bv, 2)
			sum += d
			n++
			mc.MaxDelta = math.Max(mc.MaxDelta, math.Abs(d))
			if math.Abs(a-b) >= threshold {
				mc.Changes = append(mc.Changes, Change{Time: pt.Time, Before: bv, After: av, Delta: d})
			}
		}
		if n == 0 {
			continue
		}
		mc.MeanDelta = weather.Round(sum/float64(n), 2)
		out.Metrics = append(out.Metrics, mc)
	}
	return out, nil
}

// changeThreshold is the canonical change worth listing hour by hour.
func changeThreshold(info weather.MetricInfo) float64 {
	switch info.Quantity {
	case weather.QTemperature:
		return 1
	case weather.QSpeed:
		return 2
	case weather.QPrecipitation:
		return 0.5
	case weather.QPercent:
		return 20
	}
	return math.SmallestNonzeroFloat64
}

// --- statistics of a period ---

// Stat summarizes one daily metric over a period.
type Stat struct {
	Metric  weather.Metric `json:"metric"`
	Unit    string         `json:"unit"`
	Days    int            `json:"days" doc:"Days with a value"`
	Min     *float64       `json:"min,omitempty"`
	MinDate string         `json:"min_date,omitempty"`
	Max     *float64       `json:"max,omitempty"`
	MaxDate string         `json:"max_date,omitempty"`
	Mean    *float64       `json:"mean,omitempty"`
	Sum     *float64       `json:"sum,omitempty" doc:"Accumulations only"`
}

// Statistics summarizes the days of a period.
type Statistics struct {
	Location       LocationRef            `json:"location"`
	From           string                 `json:"from"`
	To             string                 `json:"to"`
	DaysTotal      int                    `json:"days_total"`
	DaysWithData   int                    `json:"days_with_data"`
	Missing        []string               `json:"missing_dates" doc:"Dates without a summary"`
	Provider       string                 `json:"provider,omitempty"`
	Classification weather.Classification `json:"classification,omitempty"`
	Stats          []Stat                 `json:"stats"`
	Counts         map[string]int         `json:"counts" doc:"wet_days (≥1 mm), frost_days (min < 0 °C), ice_days (max < 0 °C), warm_days (max ≥ 25 °C), hot_days (max ≥ 30 °C)"`
	Sources        []Source               `json:"sources"`
}

// Statistics summarizes a period from the daily summaries of the first
// observation source with data (measured before modeled).
func (s *Service) Statistics(ctx context.Context, l catalog.Location, from, to, providerSlug string, metrics []weather.Metric,
	units weather.UnitPrefs) (Statistics, error) {
	out := Statistics{Location: refOf(l), From: from, To: to, Missing: []string{}, Stats: []Stat{}, Counts: map[string]int{}, Sources: []Source{}}
	h, err := s.History(ctx, l, HistoryOptions{From: from, To: to, Resolution: "daily", Provider: providerSlug, Canonical: true})
	if err != nil {
		return out, err
	}
	out.Sources = h.Sources
	dates, err := weather.Dates(from, to, l.Zone())
	if err != nil {
		return out, err
	}
	out.DaysTotal = len(dates)
	// One row per date: the first provider (by preference) with one.
	byDate := map[string]HistoryRow{}
	for _, r := range h.Rows {
		if _, ok := byDate[r.Date]; !ok {
			byDate[r.Date] = r
			if out.Provider == "" {
				out.Provider, out.Classification = r.Provider, r.Classification
			}
		}
	}
	for _, d := range dates {
		if _, ok := byDate[d]; !ok {
			out.Missing = append(out.Missing, d)
		}
	}
	out.DaysWithData = len(byDate)
	if len(metrics) == 0 {
		metrics = []weather.Metric{weather.TemperatureMin, weather.TemperatureMax, weather.TemperatureMean, weather.PrecipitationSum,
			weather.WindSpeedMax, weather.SnowfallSum}
	}
	for _, m := range metrics {
		info, ok := weather.Info(m)
		if !ok || info.Scope != weather.ScopeDaily {
			continue
		}
		u := units.For(info.Quantity)
		st := Stat{Metric: m, Unit: weather.Symbol(u)}
		var sum float64
		for _, d := range dates {
			r, ok := byDate[d]
			if !ok {
				continue
			}
			v, ok := r.Values[m]
			if !ok {
				continue
			}
			st.Days++
			sum += v
			if st.Min == nil || v < *st.Min {
				x := v
				st.Min, st.MinDate = &x, d
			}
			if st.Max == nil || v > *st.Max {
				x := v
				st.Max, st.MaxDate = &x, d
			}
		}
		if st.Days == 0 {
			out.Stats = append(out.Stats, st)
			continue
		}
		pr := func(x float64) *float64 { y := present(info, u, x); return &y }
		st.Min, st.Max, st.Mean = pr(*st.Min), pr(*st.Max), pr(sum/float64(st.Days))
		if info.Kind == weather.Accumulation {
			st.Sum = pr(sum)
		}
		out.Stats = append(out.Stats, st)
	}
	for _, r := range byDate {
		if v, ok := r.Values[weather.PrecipitationSum]; ok && v >= 1 {
			out.Counts["wet_days"]++
		}
		if v, ok := r.Values[weather.TemperatureMin]; ok && v < 0 {
			out.Counts["frost_days"]++
		}
		if v, ok := r.Values[weather.TemperatureMax]; ok {
			switch {
			case v < 0:
				out.Counts["ice_days"]++
			case v >= 30:
				out.Counts["hot_days"]++
				out.Counts["warm_days"]++
			case v >= 25:
				out.Counts["warm_days"]++
			}
		}
	}
	return out, nil
}

// --- weather windows ---

// Range bounds a metric; nil ends are open. Values are canonical.
type Range struct {
	Min *float64 `json:"min,omitempty"`
	Max *float64 `json:"max,omitempty"`
}

// WindowQuery asks for periods of suitable weather.
type WindowQuery struct {
	From, To     time.Time
	Duration     time.Duration
	Conditions   map[weather.Metric]Range
	DaylightOnly bool
	Limit        int
	Provider     string
}

// Window is a period that meets every condition.
type Window struct {
	Start           time.Time                     `json:"start"`
	End             time.Time                     `json:"end"`
	DurationMinutes int                           `json:"duration_minutes"`
	Ranges          map[weather.Metric][2]float64 `json:"ranges" doc:"Lowest and highest forecast value of each metric within the window"`
}

// Windows is the answer to a window query.
type Windows struct {
	Location    LocationRef               `json:"location"`
	Windows     []Window                  `json:"windows"`
	Units       map[weather.Metric]string `json:"units"`
	Source      Source                    `json:"source"`
	Limitations []string                  `json:"limitations"`
}

// FindWindows finds continuous periods of the forecast in which every
// condition holds, deterministically: each forecast step covers the period
// ending at its time, a step lacking a metric of a condition never
// qualifies, and windows are the longest qualifying runs.
func (s *Service) FindWindows(ctx context.Context, l catalog.Location, q WindowQuery, units weather.UnitPrefs) (Windows, error) {
	now := s.now()
	out := Windows{Location: refOf(l), Windows: []Window{}, Units: map[weather.Metric]string{}, Limitations: []string{}}
	// The past is no window: the current step counts from now on.
	if q.From.Before(now) {
		q.From = now.Truncate(time.Minute)
	}
	q.To = q.To.Truncate(time.Minute)
	hours := int(math.Ceil(q.To.Sub(now).Hours())) + 1
	fc, err := s.Forecast(ctx, l, ForecastOptions{Provider: q.Provider, Hours: max(hours, 1), Days: 1, Canonical: true})
	if err != nil {
		return out, err
	}
	out.Source = fc.Source
	if len(fc.Hourly) == 0 {
		out.Limitations = append(out.Limitations, "no usable forecast for this location")
		return out, nil
	}
	if fc.Fallback {
		out.Limitations = append(out.Limitations, "the preferred forecast source had nothing usable; "+fc.Source.Provider+" answered")
	}
	if fc.Source.Freshness == weather.Stale {
		out.Limitations = append(out.Limitations, "the forecast is stale")
	}
	metrics := make([]weather.Metric, 0, len(q.Conditions))
	for m := range q.Conditions {
		metrics = append(metrics, m)
		info := weather.MustInfo(m)
		out.Units[m] = weather.Symbol(units.For(info.Quantity))
	}
	sort.Slice(metrics, func(i, j int) bool { return metrics[i] < metrics[j] })
	type slot struct {
		start, end time.Time
		ok         bool
		vals       map[weather.Metric]float64
	}
	var slots []slot
	missing := map[weather.Metric]bool{}
	long := false
	for _, p := range fc.Hourly {
		step := time.Duration(p.IntervalSeconds) * time.Second
		if step <= 0 {
			step = time.Hour
		}
		if step > time.Hour {
			long = true
		}
		start, end := p.Time.Add(-step), p.Time
		if !end.After(q.From) || !start.Before(q.To) {
			continue
		}
		start, end = maxTime(start, q.From), minTime(end, q.To)
		sl := slot{start: start, end: end, ok: true, vals: map[weather.Metric]float64{}}
		for _, m := range metrics {
			v, ok := p.Values[m]
			if !ok {
				missing[m] = true
				sl.ok = false
				continue
			}
			sl.vals[m] = v
			r := q.Conditions[m]
			if r.Min != nil && v < *r.Min || r.Max != nil && v > *r.Max {
				sl.ok = false
			}
		}
		if sl.ok && q.DaylightOnly {
			// The whole slot must be in daylight.
			sl.ok = weather.IsDaylight(start, l.Latitude, l.Longitude, l.Zone()) && weather.IsDaylight(end.Add(-time.Minute), l.Latitude, l.Longitude, l.Zone())
		}
		slots = append(slots, sl)
	}
	for m := range missing {
		out.Limitations = append(out.Limitations, "the forecast lacks "+string(m)+" for some hours; those hours do not qualify")
	}
	if long {
		out.Limitations = append(out.Limitations, "part of the forecast has steps longer than an hour; their values apply to the whole step")
	}
	if last := fc.Hourly[len(fc.Hourly)-1].Time; last.Before(q.To) {
		out.Limitations = append(out.Limitations, "the forecast ends at "+last.In(l.Zone()).Format(time.RFC3339)+", before the end of the period")
	}
	slices.Sort(out.Limitations)
	flush := func(run []slot) {
		if len(run) == 0 {
			return
		}
		start, end := run[0].start, run[len(run)-1].end
		if end.Sub(start) < q.Duration {
			return
		}
		w := Window{Start: start.In(l.Zone()), End: end.In(l.Zone()), DurationMinutes: int(end.Sub(start).Minutes()), Ranges: map[weather.Metric][2]float64{}}
		for _, m := range metrics {
			info := weather.MustInfo(m)
			u := units.For(info.Quantity)
			lo, hi := math.Inf(1), math.Inf(-1)
			for _, sl := range run {
				lo, hi = math.Min(lo, sl.vals[m]), math.Max(hi, sl.vals[m])
			}
			w.Ranges[m] = [2]float64{present(info, u, lo), present(info, u, hi)}
		}
		out.Windows = append(out.Windows, w)
	}
	var run []slot
	for _, sl := range slots {
		if sl.ok && (len(run) == 0 || !sl.start.After(run[len(run)-1].end)) {
			run = append(run, sl)
			continue
		}
		flush(run)
		run = nil
		if sl.ok {
			run = []slot{sl}
		}
	}
	flush(run)
	if q.Limit > 0 && len(out.Windows) > q.Limit {
		out.Windows = out.Windows[:q.Limit]
	}
	return out, nil
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
