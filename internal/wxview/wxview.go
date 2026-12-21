// Package wxview answers questions about the weather of locations from
// what was collected: current conditions, forecasts, comparisons, history
// and forecast accuracy.
//
// Every answer says where each value came from (provider, classification,
// time) and how fresh it is. Sources are chosen per capability by the
// location's preference with fallback; current conditions may combine
// metrics of several sources, each labelled. Forecasts are never averaged
// across providers: one provider answers, and comparisons show providers
// side by side.
package wxview

import (
	"context"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/settings"
	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
	"github.com/aurimasniekis/go-cirrus/internal/wxstore"
)

// Service answers weather questions.
type Service struct {
	st  *store.Store
	cat *catalog.Catalog
	wx  *wxstore.Store
	now func() time.Time
}

// New returns a service.
func New(st *store.Store, cat *catalog.Catalog, wx *wxstore.Store) *Service {
	return &Service{st: st, cat: cat, wx: wx, now: time.Now}
}

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// Units returns the configured presentation units.
func (s *Service) Units(ctx context.Context) weather.UnitPrefs {
	u, err := settings.Get[settings.Units](ctx, s.st.Read())
	if err != nil {
		return weather.MetricUnits
	}
	return u.Prefs()
}

// Source describes a provider's contribution to an answer.
type Source struct {
	Provider       string                 `json:"provider" doc:"Provider slug"`
	ProviderName   string                 `json:"provider_name"`
	Classification weather.Classification `json:"classification,omitempty"`
	Time           *time.Time             `json:"time,omitempty" doc:"Time of the data: observation time or forecast issue/retrieval"`
	Freshness      weather.Freshness      `json:"freshness" enum:"fresh,stale,expired,unavailable"`
	Station        string                 `json:"station,omitempty"`
	StationName    string                 `json:"station_name,omitempty"`
	DistanceM      *float64               `json:"distance_m,omitempty" doc:"Distance of the station from the location"`
	Used           bool                   `json:"used" doc:"Some value of the answer comes from this source"`
	Note           string                 `json:"note,omitempty"`
	Attribution    string                 `json:"attribution"`
}

// MetricValue is one value with its provenance.
type MetricValue struct {
	Value          float64                `json:"value"`
	Unit           string                 `json:"unit"`
	Provider       string                 `json:"provider"`
	Classification weather.Classification `json:"classification"`
	Time           time.Time              `json:"time"`
	Freshness      weather.Freshness      `json:"freshness" enum:"fresh,stale,expired,unavailable"`
}

// LocationRef names a location in answers.
type LocationRef struct {
	ID       string `json:"id"`
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	Timezone string `json:"timezone"`
}

func refOf(l catalog.Location) LocationRef {
	return LocationRef{ID: l.ID, Slug: l.Slug, Name: l.Name, Timezone: l.Timezone}
}

// Current is the conditions now.
type Current struct {
	Location LocationRef `json:"location"`
	// Time is the time of the primary source's data.
	Time           *time.Time                     `json:"time,omitempty"`
	Classification weather.Classification         `json:"classification,omitempty" doc:"Of the primary source: observed (measured) or modeled_current"`
	Condition      weather.Condition              `json:"condition,omitempty"`
	ConditionText  string                         `json:"condition_text,omitempty"`
	Freshness      weather.Freshness              `json:"freshness" enum:"fresh,stale,expired,unavailable"`
	Values         map[weather.Metric]MetricValue `json:"values"`
	Sources        []Source                       `json:"sources"`
	IsDay          *bool                          `json:"is_day,omitempty"`
}

// freshness of data of a capability from a provider.
func freshness(p catalog.Provider, cap provider.Capability, at, now time.Time) weather.Freshness {
	spec, ok := p.Info.Spec(cap)
	if !ok || spec.FreshFor == 0 {
		spec.FreshFor, spec.StaleFor = time.Hour, 6*time.Hour
	}
	return weather.FreshnessOf(now.Sub(at), spec.FreshFor, spec.StaleFor)
}

func (s *Service) providers(ctx context.Context) ([]catalog.Provider, error) {
	return s.cat.Providers(ctx)
}

func sourceOf(p catalog.Provider) Source {
	return Source{Provider: p.Slug, ProviderName: p.Name, Attribution: p.Info.Attribution, Freshness: weather.Unavailable}
}

func station(l catalog.Location, p catalog.Provider, src *Source) {
	for _, b := range l.Bindings {
		if b.ProviderID == p.ID && b.Kind == "station" {
			src.StationName, src.DistanceM = b.Name, b.DistanceM
		}
	}
}

// Current answers the conditions now. Measured observations come first
// while they are not expired, then modeled current conditions; metrics the
// primary source lacks are filled from the next sources, each labelled.
func (s *Service) Current(ctx context.Context, l catalog.Location) (Current, error) {
	return s.CurrentIn(ctx, l, s.Units(ctx))
}

// CurrentIn is Current in the given units (canonical units for rules).
func (s *Service) CurrentIn(ctx context.Context, l catalog.Location, units weather.UnitPrefs) (Current, error) {
	now := s.now()
	provs, err := s.providers(ctx)
	if err != nil {
		return Current{}, err
	}
	out := Current{Location: refOf(l), Values: map[weather.Metric]MetricValue{}, Sources: []Source{}, Freshness: weather.Unavailable}
	type cand struct {
		p   catalog.Provider
		cap provider.Capability
		rec *wxstore.Record
		fr  weather.Freshness
	}
	var cands []cand
	for _, cap := range []provider.Capability{provider.CurrentObservation, provider.CurrentModeled} {
		cls := weather.Observed
		if cap == provider.CurrentModeled {
			cls = weather.ModeledCurrent
		}
		for _, p := range l.SourcesFor(cap, provs) {
			src := sourceOf(p)
			src.Classification = cls
			rec, err := s.wx.LatestObservation(ctx, l.ID, p.ID, cls)
			if err != nil {
				return out, err
			}
			if rec == nil {
				src.Note = "nothing collected yet"
				out.Sources = append(out.Sources, src)
				continue
			}
			t := rec.Time
			src.Time, src.Station = &t, rec.Station
			station(l, p, &src)
			src.Freshness = freshness(p, cap, rec.Time, now)
			out.Sources = append(out.Sources, src)
			if src.Freshness != weather.Expired {
				cands = append(cands, cand{p, cap, rec, src.Freshness})
			}
		}
	}
	// Fresh data of any kind before stale data; measured before modeled.
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].fr.Rank() < cands[j].fr.Rank() })
	for i, c := range cands {
		if i == 0 {
			t := c.rec.Time
			out.Time, out.Classification, out.Condition, out.ConditionText, out.Freshness = &t, c.rec.Classification, c.rec.Condition,
				c.rec.ConditionText, c.fr
			if out.ConditionText == "" && c.rec.Condition != "" {
				out.ConditionText = c.rec.Condition.Label()
			}
		}
		used := false
		for m, v := range c.rec.Values {
			if _, have := out.Values[m]; have || !weather.Known(m, weather.ScopePoint) {
				continue
			}
			info := weather.MustInfo(m)
			u := units.For(info.Quantity)
			out.Values[m] = MetricValue{Value: present(info, u, v), Unit: weather.Symbol(u), Provider: c.p.Slug, Classification: c.rec.Classification,
				Time: c.rec.Time, Freshness: c.fr}
			used = true
		}
		if out.Condition == "" && c.rec.Condition != "" {
			out.Condition, out.ConditionText = c.rec.Condition, c.rec.Condition.Label()
			used = true
		}
		for k := range out.Sources {
			if out.Sources[k].Provider == c.p.Slug && out.Sources[k].Classification == c.rec.Classification && used {
				out.Sources[k].Used = true
			}
		}
	}
	day := weather.IsDaylight(now, l.Latitude, l.Longitude, l.Zone())
	out.IsDay = &day
	return out, nil
}

func present(info weather.MetricInfo, u weather.Unit, v float64) float64 {
	return weather.Round(weather.FromCanonical(info.Quantity, u, v), weather.Decimals(info.Quantity, u))
}

// Point is a forecast hour as answered.
type Point struct {
	Time            time.Time                  `json:"time"`
	IntervalSeconds int                        `json:"interval_seconds" doc:"Accumulations cover the interval ending at time"`
	Condition       weather.Condition          `json:"condition,omitempty"`
	Values          map[weather.Metric]float64 `json:"values"`
}

// Day is a forecast day as answered.
type Day struct {
	Date      string                     `json:"date"`
	Condition weather.Condition          `json:"condition,omitempty"`
	Values    map[weather.Metric]float64 `json:"values"`
	Sunrise   *time.Time                 `json:"sunrise,omitempty"`
	Sunset    *time.Time                 `json:"sunset,omitempty"`
	Derived   bool                       `json:"derived" doc:"Computed by Cirrus from the hourly forecast"`
	Coverage  float64                    `json:"coverage" doc:"Share of the day the forecast covers"`
}

// Forecast is one provider's forecast.
type Forecast struct {
	Location    LocationRef               `json:"location"`
	Source      Source                    `json:"source"`
	Model       string                    `json:"model,omitempty"`
	IssuedAt    *time.Time                `json:"issued_at,omitempty"`
	RetrievedAt time.Time                 `json:"retrieved_at"`
	Fallback    bool                      `json:"fallback" doc:"The preferred source had nothing usable; a fallback answered"`
	Hourly      []Point                   `json:"hourly"`
	Daily       []Day                     `json:"daily"`
	Units       map[weather.Metric]string `json:"units"`
	// Considered lists the sources tried, in order.
	Considered []Source `json:"considered"`
	// Supplements name the metrics the answering source lacks entirely and
	// another source filled in, at the same times and intervals.
	Supplements []Supplement `json:"supplements"`
}

// Supplement is a metric of a forecast taken from another source.
type Supplement struct {
	Metric weather.Metric `json:"metric"`
	Daily  bool           `json:"daily,omitempty" doc:"A daily metric, rather than hourly"`
	Source Source         `json:"source"`
}

// ProviderOf names the provider (slug) whose values of m the forecast
// holds: a supplement's, or else the answering source's.
func (f Forecast) ProviderOf(m weather.Metric, daily bool) string {
	for _, x := range f.Supplements {
		if x.Metric == m && x.Daily == daily {
			return x.Source.Provider
		}
	}
	return f.Source.Provider
}

// ForecastOptions narrow a forecast.
type ForecastOptions struct {
	// Provider asks for one provider (slug); empty: by preference.
	Provider string
	Hours    int
	Days     int
	Metrics  []weather.Metric
	// Canonical answers in stored units (for rules and tools).
	Canonical bool
	// Units overrides the configured units (zero: configured).
	Units weather.UnitPrefs
	// Alone answers only the chosen source's metrics: nothing is
	// supplemented from the location's other sources.
	Alone bool
}

// Forecast answers the forecast of the first source with a usable one.
func (s *Service) Forecast(ctx context.Context, l catalog.Location, o ForecastOptions) (Forecast, error) {
	now := s.now()
	provs, err := s.providers(ctx)
	if err != nil {
		return Forecast{}, err
	}
	units := s.Units(ctx)
	if o.Units != (weather.UnitPrefs{}) {
		units = o.Units
	}
	if o.Canonical {
		units = weather.CanonicalUnits
	}
	out := Forecast{Location: refOf(l), Hourly: []Point{}, Daily: []Day{}, Considered: []Source{}, Supplements: []Supplement{}}
	sources := l.SourcesFor(provider.HourlyForecast, provs)
	if o.Provider != "" {
		sources = nil
		for _, p := range provs {
			if p.Slug == o.Provider {
				sources = []catalog.Provider{p}
			}
		}
	}
	for i, p := range sources {
		src := sourceOf(p)
		src.Classification = weather.Forecast
		snap, err := s.wx.LatestForecast(ctx, l.ID, p.ID)
		if err != nil {
			return out, err
		}
		if snap == nil {
			src.Note = "nothing collected yet"
			out.Considered = append(out.Considered, src)
			continue
		}
		ref := snap.LastSeenAt
		src.Time = &ref
		src.Freshness = freshness(p, provider.HourlyForecast, snap.LastSeenAt, now)
		if src.Freshness == weather.Expired && o.Provider == "" {
			out.Considered = append(out.Considered, src)
			continue
		}
		src.Used = true
		out.Considered = append(out.Considered, src)
		out.Source, out.Model, out.IssuedAt, out.RetrievedAt, out.Fallback = src, snap.Model, snap.IssuedAt, snap.RetrievedAt, i > 0
		fill(&out, snap, o, units, now, l.Zone())
		if o.Provider == "" && !o.Alone {
			if err := s.supplement(ctx, l, &out, sources[i+1:], o, units, now); err != nil {
				return out, err
			}
		}
		return out, nil
	}
	out.Source = Source{Freshness: weather.Unavailable}
	return out, nil
}

// supplement fills the metrics the answering source has at no hour (or no
// day) from the location's further sources, in order. Values join only at
// the same time and the same interval (the same local date for days), so
// a supplied metric always means what it means at its source; the first
// source that has a metric supplies all of it.
func (s *Service) supplement(ctx context.Context, l catalog.Location, out *Forecast, rest []catalog.Provider, o ForecastOptions, units weather.UnitPrefs, now time.Time) error {
	if len(rest) == 0 || (len(out.Hourly) == 0 && len(out.Daily) == 0) {
		return nil
	}
	haveH, haveD := map[weather.Metric]bool{}, map[weather.Metric]bool{}
	hour := map[int64]int{}
	for i, p := range out.Hourly {
		hour[p.Time.UnixMilli()] = i
		for m := range p.Values {
			haveH[m] = true
		}
	}
	day := map[string]int{}
	for i, d := range out.Daily {
		day[d.Date] = i
		for m := range d.Values {
			haveD[m] = true
		}
	}
	wanted := func(m weather.Metric, have map[weather.Metric]bool) bool {
		if _, ok := weather.Info(m); !ok || (len(o.Metrics) > 0 && !contains(o.Metrics, m)) {
			return false
		}
		// A part of a total the source gives would contradict it.
		for _, whole := range partOf[m] {
			if have[whole] {
				return false
			}
		}
		return true
	}
	for _, p := range rest {
		snap, err := s.wx.LatestForecast(ctx, l.ID, p.ID)
		if err != nil {
			return err
		}
		if snap == nil {
			continue
		}
		src := sourceOf(p)
		src.Classification = weather.Forecast
		ref := snap.LastSeenAt
		src.Time = &ref
		src.Freshness = freshness(p, provider.HourlyForecast, snap.LastSeenAt, now)
		if src.Freshness == weather.Expired {
			continue
		}
		addedH, addedD := map[weather.Metric]bool{}, map[weather.Metric]bool{}
		for _, sp := range snap.Hourly {
			i, ok := hour[sp.Time.UnixMilli()]
			if !ok || out.Hourly[i].IntervalSeconds != sp.IntervalSeconds {
				continue
			}
			for m, x := range sp.Values {
				if haveH[m] || !wanted(m, haveH) {
					continue
				}
				info := weather.MustInfo(m)
				out.Hourly[i].Values[m] = present(info, units.For(info.Quantity), x)
				addedH[m] = true
			}
		}
		for _, sd := range snap.Daily {
			i, ok := day[sd.Date]
			if !ok {
				continue
			}
			for m, x := range sd.Values {
				if haveD[m] || !wanted(m, haveD) {
					continue
				}
				info := weather.MustInfo(m)
				out.Daily[i].Values[m] = present(info, units.For(info.Quantity), x)
				addedD[m] = true
			}
		}
		if len(addedH)+len(addedD) > 0 {
			src.Used = true
			used := src
			used.Note = "supplements metrics the answering source lacks"
			out.Considered = append(out.Considered, used)
		}
		for _, m := range sortedMetrics(addedH) {
			haveH[m] = true
			out.Supplements = append(out.Supplements, Supplement{Metric: m, Source: src})
		}
		for _, m := range sortedMetrics(addedD) {
			haveD[m] = true
			out.Supplements = append(out.Supplements, Supplement{Metric: m, Daily: true, Source: src})
		}
		for m := range addedH {
			out.Units[m] = weather.Symbol(units.For(weather.MustInfo(m).Quantity))
		}
		for m := range addedD {
			out.Units[m] = weather.Symbol(units.For(weather.MustInfo(m).Quantity))
		}
	}
	return nil
}

// partOf names, for a metric that is a part or a consequence of another,
// the metrics it must agree with: a supplement never pairs another model's
// rain with the answering source's total precipitation.
var partOf = map[weather.Metric][]weather.Metric{
	weather.Rain:               {weather.Precipitation},
	weather.Snowfall:           {weather.Precipitation},
	weather.RainSum:            {weather.PrecipitationSum},
	weather.SnowfallSum:        {weather.PrecipitationSum},
	weather.PrecipitationHours: {weather.PrecipitationSum},
}

func sortedMetrics(set map[weather.Metric]bool) []weather.Metric {
	out := make([]weather.Metric, 0, len(set))
	for m := range set {
		out = append(out, m)
	}
	slices.Sort(out)
	return out
}

func fill(out *Forecast, snap *wxstore.Snapshot, o ForecastOptions, units weather.UnitPrefs, now time.Time, loc *time.Location) {
	hours, days := o.Hours, o.Days
	if hours <= 0 {
		hours = 48
	}
	if days <= 0 {
		days = 10
	}
	until := now.Add(time.Duration(hours) * time.Hour)
	ms := map[weather.Metric]bool{}
	for _, p := range snap.Hourly {
		// The hour now in progress is included: its period ends after now.
		if !p.Time.After(now.Add(-time.Hour)) || p.Time.After(until) {
			continue
		}
		pt := Point{Time: p.Time, IntervalSeconds: p.IntervalSeconds, Condition: p.Condition, Values: convert(p.Values, o.Metrics, units, ms)}
		out.Hourly = append(out.Hourly, pt)
	}
	today := weather.LocalDate(now, loc)
	for _, d := range snap.Daily {
		if d.Date < today || len(out.Daily) >= days {
			continue
		}
		out.Daily = append(out.Daily, Day{Date: d.Date, Condition: d.Condition, Values: convert(d.Values, o.Metrics, units, ms), Sunrise: d.Sunrise,
			Sunset: d.Sunset, Derived: d.Derived, Coverage: d.Coverage})
	}
	out.Units = map[weather.Metric]string{}
	for m := range ms {
		out.Units[m] = weather.Symbol(units.For(weather.MustInfo(m).Quantity))
	}
}

func convert(v weather.Values, only []weather.Metric, units weather.UnitPrefs, seen map[weather.Metric]bool) map[weather.Metric]float64 {
	out := map[weather.Metric]float64{}
	for m, x := range v {
		if len(only) > 0 && !contains(only, m) {
			continue
		}
		info, ok := weather.Info(m)
		if !ok {
			continue
		}
		out[m] = present(info, units.For(info.Quantity), x)
		seen[m] = true
	}
	return out
}

func contains(list []weather.Metric, m weather.Metric) bool {
	for _, x := range list {
		if x == m {
			return true
		}
	}
	return false
}

// Comparison sets the forecasts of several providers side by side.
type Comparison struct {
	Location LocationRef               `json:"location"`
	Metric   weather.Metric            `json:"metric"`
	Unit     string                    `json:"unit"`
	Series   []Series                  `json:"series"`
	Spread   []Spread                  `json:"spread" doc:"Lowest and highest forecast per hour: disagreement, not an average"`
	Daily    map[string]map[string]Day `json:"daily" doc:"Per provider slug, per date"`
}

// Series is one provider's values of a metric.
type Series struct {
	Source Source     `json:"source"`
	Points []SeriesPt `json:"points"`
}

// SeriesPt is a value at a time; null when the provider has none.
type SeriesPt struct {
	Time  time.Time `json:"time"`
	Value *float64  `json:"value"`
}

// Spread is the range of forecasts at an hour.
type Spread struct {
	Time      time.Time `json:"time"`
	Min       float64   `json:"min"`
	Max       float64   `json:"max"`
	Providers int       `json:"providers"`
}

// Compare lines up the latest forecasts of every provider of a location.
func (s *Service) Compare(ctx context.Context, l catalog.Location, m weather.Metric, hours int) (Comparison, error) {
	now := s.now()
	units := s.Units(ctx)
	info, ok := weather.Info(m)
	if !ok || info.Scope != weather.ScopePoint {
		m, info = weather.Temperature, weather.MustInfo(weather.Temperature)
	}
	u := units.For(info.Quantity)
	out := Comparison{Location: refOf(l), Metric: m, Unit: weather.Symbol(u), Series: []Series{}, Spread: []Spread{}, Daily: map[string]map[string]Day{}}
	provs, err := s.providers(ctx)
	if err != nil {
		return out, err
	}
	if hours <= 0 {
		hours = 72
	}
	until := now.Add(time.Duration(hours) * time.Hour)
	byTime := map[int64][]float64{}
	for _, p := range l.SourcesFor(provider.HourlyForecast, provs) {
		snap, err := s.wx.LatestForecast(ctx, l.ID, p.ID)
		if err != nil {
			return out, err
		}
		if snap == nil {
			continue
		}
		src := sourceOf(p)
		ref := snap.Reference()
		src.Time, src.Classification, src.Used = &ref, weather.Forecast, true
		src.Freshness = freshness(p, provider.HourlyForecast, snap.LastSeenAt, now)
		ser := Series{Source: src, Points: []SeriesPt{}}
		for _, pt := range snap.Hourly {
			if !pt.Time.After(now.Add(-time.Hour)) || pt.Time.After(until) {
				continue
			}
			sp := SeriesPt{Time: pt.Time}
			// Accumulations over steps longer than an hour are not
			// comparable to hourly ones: left out rather than spread.
			if v, ok := pt.Values[m]; ok && (info.Kind != weather.Accumulation || pt.IntervalSeconds <= 3600) {
				x := present(info, u, v)
				sp.Value = &x
				byTime[pt.Time.Unix()] = append(byTime[pt.Time.Unix()], x)
			}
			ser.Points = append(ser.Points, sp)
		}
		out.Series = append(out.Series, ser)
		days := map[string]Day{}
		dms := map[weather.Metric]bool{}
		for _, d := range snap.Daily {
			if d.Date >= weather.LocalDate(now, l.Zone()) {
				days[d.Date] = Day{Date: d.Date, Condition: d.Condition, Values: convert(d.Values, nil, units, dms), Derived: d.Derived, Coverage: d.Coverage}
			}
		}
		out.Daily[p.Slug] = days
	}
	keys := make([]int64, 0, len(byTime))
	for k := range byTime {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	for _, k := range keys {
		vals := byTime[k]
		if len(vals) < 2 {
			continue
		}
		lo, hi := math.Inf(1), math.Inf(-1)
		for _, v := range vals {
			lo, hi = math.Min(lo, v), math.Max(hi, v)
		}
		out.Spread = append(out.Spread, Spread{Time: time.Unix(k, 0).UTC(), Min: lo, Max: hi, Providers: len(vals)})
	}
	return out, nil
}
