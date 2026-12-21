package wxview

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
	"github.com/aurimasniekis/go-cirrus/internal/wxstore"
)

// maxHistoryDays bounds one history request.
const maxHistoryDays = 3700

// HistoryOptions select history.
type HistoryOptions struct {
	From, To string // local dates
	// Resolution is hourly (observations) or daily (summaries).
	Resolution string
	// Provider limits to one provider (slug).
	Provider string
	Metrics  []weather.Metric
	// Classifications limits hourly rows (observed, modeled_current,
	// reanalysis).
	Classifications []weather.Classification
	Canonical       bool
	// Units overrides the configured units (zero: configured).
	Units weather.UnitPrefs
}

// HistoryRow is an hour or a day of history.
type HistoryRow struct {
	Time           *time.Time                 `json:"time,omitempty"`
	Date           string                     `json:"date,omitempty"`
	Provider       string                     `json:"provider"`
	Classification weather.Classification     `json:"classification"`
	Station        string                     `json:"station,omitempty"`
	Condition      weather.Condition          `json:"condition,omitempty"`
	Values         map[weather.Metric]float64 `json:"values"`
	Coverage       *float64                   `json:"coverage,omitempty" doc:"Days: share of the day the observations cover"`
	Revision       int                        `json:"revision,omitempty" doc:"Hours: corrections the provider made"`
}

// History is past weather.
type History struct {
	Location   LocationRef               `json:"location"`
	From       string                    `json:"from"`
	To         string                    `json:"to"`
	Resolution string                    `json:"resolution" enum:"hourly,daily"`
	Rows       []HistoryRow              `json:"rows"`
	Units      map[weather.Metric]string `json:"units"`
	Sources    []Source                  `json:"sources"`
}

// History lists past weather of a location.
func (s *Service) History(ctx context.Context, l catalog.Location, o HistoryOptions) (History, error) {
	loc := l.Zone()
	if o.To == "" {
		o.To = weather.LocalDate(s.now(), loc)
	}
	if o.From == "" {
		from, _, _ := weather.DayBounds(o.To, loc)
		o.From = weather.LocalDate(from.AddDate(0, 0, -6), loc)
	}
	dates, err := weather.Dates(o.From, o.To, loc)
	if err != nil {
		return History{}, fmt.Errorf("dates: %w", err)
	}
	if len(dates) > maxHistoryDays {
		return History{}, fmt.Errorf("at most %d days at once", maxHistoryDays)
	}
	if o.Resolution == "" {
		o.Resolution = "daily"
		if len(dates) <= 3 {
			o.Resolution = "hourly"
		}
	}
	units := s.Units(ctx)
	if o.Units != (weather.UnitPrefs{}) {
		units = o.Units
	}
	if o.Canonical {
		units = weather.CanonicalUnits
	}
	provs, err := s.providers(ctx)
	if err != nil {
		return History{}, err
	}
	slugByID := map[string]catalog.Provider{}
	var ids []string
	for _, p := range provs {
		slugByID[p.ID] = p
		if o.Provider == "" || p.Slug == o.Provider {
			ids = append(ids, p.ID)
		}
	}
	if o.Provider != "" && len(ids) == 0 {
		return History{}, fmt.Errorf("provider %q not found", o.Provider)
	}
	out := History{Location: refOf(l), From: o.From, To: o.To, Resolution: o.Resolution, Rows: []HistoryRow{}, Sources: []Source{}}
	seen := map[weather.Metric]bool{}
	used := map[string]bool{}
	slug := func(id string) string {
		if p, ok := slugByID[id]; ok {
			return p.Slug
		}
		return id // a deleted provider: history keeps its ID
	}
	if o.Resolution == "hourly" {
		from, _, _ := weather.DayBounds(o.From, loc)
		_, to, _ := weather.DayBounds(o.To, loc)
		cls := o.Classifications
		if len(cls) == 0 {
			cls = []weather.Classification{weather.Observed, weather.Reanalysis, weather.ModeledCurrent}
		}
		recs, err := s.wx.Observations(ctx, wxstore.ObservationQuery{LocationID: l.ID, ProviderIDs: ids, Classifications: cls, From: from, To: to})
		if err != nil {
			return out, err
		}
		for _, r := range recs {
			t := r.Time
			out.Rows = append(out.Rows, HistoryRow{Time: &t, Provider: slug(r.ProviderID), Classification: r.Classification, Station: r.Station,
				Condition: r.Condition, Values: convert(r.Values, o.Metrics, units, seen), Revision: r.Revision})
			used[r.ProviderID] = true
		}
	} else {
		sums, err := s.wx.Summaries(ctx, l.ID, ids, o.From, o.To)
		if err != nil {
			return out, err
		}
		for _, sm := range sums {
			cov := sm.Coverage
			out.Rows = append(out.Rows, HistoryRow{Date: sm.Date, Provider: slug(sm.ProviderID), Classification: sm.Classification,
				Condition: sm.Condition, Values: convert(sm.Values, o.Metrics, units, seen), Coverage: &cov})
			used[sm.ProviderID] = true
		}
	}
	out.Units = map[weather.Metric]string{}
	for m := range seen {
		out.Units[m] = weather.Symbol(units.For(weather.MustInfo(m).Quantity))
	}
	for id := range used {
		if p, ok := slugByID[id]; ok {
			src := sourceOf(p)
			src.Used, src.Freshness = true, weather.Fresh
			out.Sources = append(out.Sources, src)
		}
	}
	sort.Slice(out.Sources, func(i, j int) bool { return out.Sources[i].Provider < out.Sources[j].Provider })
	return out, nil
}

// LeadBucket groups forecasts by how far ahead they were made.
type LeadBucket struct {
	Label    string `json:"label" doc:"Such as 0-24h"`
	MinHours int    `json:"min_hours"`
	MaxHours int    `json:"max_hours"`
}

//nolint:gochecknoglobals // read-only buckets
var leadBuckets = []LeadBucket{{"0-24h", 0, 24}, {"24-48h", 24, 48}, {"48-72h", 48, 72}, {"72-120h", 72, 120}, {"120-240h", 120, 240}}

// Score is the accuracy of one provider at one lead time.
type Score struct {
	Lead LeadBucket `json:"lead"`
	N    int        `json:"n" doc:"Forecast-observation pairs"`
	MAE  *float64   `json:"mae,omitempty" doc:"Mean absolute error"`
	Bias *float64   `json:"bias,omitempty" doc:"Mean of forecast minus observed (positive: forecasts too high)"`
	RMSE *float64   `json:"rmse,omitempty" doc:"Root mean square error"`
	// Brier scores precipitation probability against observed
	// precipitation (0 is perfect, 0.25 is a constant 50%).
	Brier *float64 `json:"brier,omitempty" doc:"Brier score of precipitation probability; lower is better"`
}

// ProviderAccuracy is a provider's scores.
type ProviderAccuracy struct {
	Provider string  `json:"provider"`
	Scores   []Score `json:"scores"`
}

// Accuracy compares stored forecasts with measured observations.
type Accuracy struct {
	Location LocationRef        `json:"location"`
	Metric   weather.Metric     `json:"metric"`
	Unit     string             `json:"unit" doc:"Unit of MAE, bias and RMSE"`
	From     string             `json:"from"`
	To       string             `json:"to"`
	Truth    string             `json:"truth" doc:"Provider whose measured observations are the reference"`
	Results  []ProviderAccuracy `json:"results"`
	Note     string             `json:"note,omitempty"`
}

// precipThreshold is the observed hourly precipitation that counts as
// "it rained" for the Brier score.
const precipThreshold = 0.1

// Accuracy scores the forecasts of a metric against measured observations
// of the location's preferred station provider. Precipitation probability
// is scored with the Brier score against measured precipitation.
func (s *Service) Accuracy(ctx context.Context, l catalog.Location, m weather.Metric, from, to string) (Accuracy, error) {
	loc := l.Zone()
	if to == "" {
		to = weather.LocalDate(s.now(), loc)
	}
	if from == "" {
		f, _, _ := weather.DayBounds(to, loc)
		from = weather.LocalDate(f.AddDate(0, 0, -29), loc)
	}
	start, _, err := weather.DayBounds(from, loc)
	if err != nil {
		return Accuracy{}, err
	}
	_, end, err := weather.DayBounds(to, loc)
	if err != nil {
		return Accuracy{}, err
	}
	if !weather.Known(m, weather.ScopePoint) {
		return Accuracy{}, fmt.Errorf("%s is not an hourly metric", m)
	}
	units := s.Units(ctx)
	info := weather.MustInfo(m)
	u := units.For(info.Quantity)
	out := Accuracy{Location: refOf(l), Metric: m, Unit: weather.Symbol(u), From: from, To: to, Results: []ProviderAccuracy{}}
	if m == weather.PrecipitationProbability {
		out.Unit = ""
	}
	provs, err := s.providers(ctx)
	if err != nil {
		return out, err
	}
	truthMetric := m
	if m == weather.PrecipitationProbability {
		truthMetric = weather.Precipitation
	}
	var truth map[int64]float64
	for _, p := range l.SourcesFor(provider.CurrentObservation, provs) {
		recs, err := s.wx.Observations(ctx, wxstore.ObservationQuery{LocationID: l.ID, ProviderIDs: []string{p.ID},
			Classifications: []weather.Classification{weather.Observed}, From: start, To: end})
		if err != nil {
			return out, err
		}
		truth = map[int64]float64{}
		for _, r := range recs {
			// Only hourly totals compare with hourly forecasts.
			if v, ok := r.Values[truthMetric]; ok && (info.Kind != weather.Accumulation || r.IntervalSeconds == 3600) {
				truth[r.Time.Unix()] = v
			}
		}
		if len(truth) > 0 {
			out.Truth = p.Slug
			break
		}
	}
	if out.Truth == "" {
		out.Note = "no measured observations in the period: accuracy needs a station provider (such as Meteo.lt)"
		return out, nil
	}
	for _, p := range l.SourcesFor(provider.HourlyForecast, provs) {
		vals, err := s.wx.ForecastValues(ctx, l.ID, p.ID, m, start, end)
		if err != nil {
			return out, err
		}
		pa := ProviderAccuracy{Provider: p.Slug, Scores: []Score{}}
		type acc struct{ n, sumAbs, sum, sumSq float64 }
		agg := make([]acc, len(leadBuckets))
		for _, f := range vals {
			obs, ok := truth[f.ValidAt.Unix()]
			if !ok || (info.Kind == weather.Accumulation && f.Interval != 3600) {
				continue
			}
			lead := f.ValidAt.Sub(f.Reference).Hours()
			for i, b := range leadBuckets {
				if lead < float64(b.MinHours) || lead >= float64(b.MaxHours) {
					continue
				}
				var diff float64
				if m == weather.PrecipitationProbability {
					o := 0.0
					if obs >= precipThreshold {
						o = 1
					}
					diff = f.Value/100 - o
				} else {
					diff = weather.ConvertDelta(info.Quantity, u, f.Value-obs)
					if info.Kind == weather.Angle {
						diff = math.Mod(diff+540, 360) - 180
					}
				}
				agg[i].n++
				agg[i].sumAbs += math.Abs(diff)
				agg[i].sum += diff
				agg[i].sumSq += diff * diff
			}
		}
		for i, b := range leadBuckets {
			a := agg[i]
			sc := Score{Lead: b, N: int(a.n)}
			if a.n > 0 {
				r := func(x float64) *float64 { v := weather.Round(x, 3); return &v }
				if m == weather.PrecipitationProbability {
					sc.Brier = r(a.sumSq / a.n)
				} else {
					sc.MAE, sc.Bias, sc.RMSE = r(a.sumAbs/a.n), r(a.sum/a.n), r(math.Sqrt(a.sumSq/a.n))
				}
			}
			pa.Scores = append(pa.Scores, sc)
		}
		out.Results = append(out.Results, pa)
	}
	return out, nil
}
