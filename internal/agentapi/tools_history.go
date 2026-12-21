package agentapi

import (
	"context"
	"slices"
	"time"

	"github.com/aurimasniekis/go-x/apperr"

	"github.com/aurimasniekis/go-cirrus/internal/alerts"
	"github.com/aurimasniekis/go-cirrus/internal/clients"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/rules"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
	"github.com/aurimasniekis/go-cirrus/internal/wxview"
)

// HistoryIn asks for past weather.
type HistoryIn struct {
	Where
	UnitsIn
	From           string   `json:"from" doc:"First local date, 2026-05-01"`
	To             string   `json:"to" doc:"Last local date"`
	Interval       string   `json:"interval,omitempty" enum:"1h,1d" doc:"1h: observations; 1d: daily summaries. Default 1d"`
	Metrics        []string `json:"metrics,omitempty" doc:"Default: the main metrics of the interval"`
	Classification string   `json:"classification,omitempty" enum:"observed,modeled_current,reanalysis" doc:"Only data of this kind (hourly)"`
	Provider       string   `json:"provider,omitempty"`
}

// HistoryOut is past weather with its coverage.
type HistoryOut struct {
	wxview.History
	Coverage    float64  `json:"coverage" doc:"Share of the requested days (1d) or hours (1h) with data"`
	Missing     []string `json:"missing" doc:"Dates without data"`
	Attribution []string `json:"attribution"`
	Notes       []string `json:"notes,omitempty"`
}

// StatisticsIn asks for statistics of a period.
type StatisticsIn struct {
	Where
	UnitsIn
	From     string   `json:"from"`
	To       string   `json:"to"`
	Metrics  []string `json:"metrics,omitempty" doc:"Daily metrics; default temperature_min/max/mean, precipitation_sum, wind_speed_max, snowfall_sum"`
	Provider string   `json:"provider,omitempty"`
}

// StatisticsOut wraps statistics.
type StatisticsOut struct {
	wxview.Statistics
	Attribution []string `json:"attribution"`
	Notes       []string `json:"notes,omitempty"`
}

// Period is a range of local dates.
type Period struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// ComparePeriodsIn compares two periods.
type ComparePeriodsIn struct {
	Where
	UnitsIn
	A       Period   `json:"period_a"`
	B       Period   `json:"period_b"`
	Metrics []string `json:"metrics,omitempty"`
}

// Difference is B minus A of one statistic.
type Difference struct {
	Metric weather.Metric `json:"metric"`
	Unit   string         `json:"unit"`
	Mean   *float64       `json:"mean_delta,omitempty"`
	Sum    *float64       `json:"sum_delta,omitempty"`
	Max    *float64       `json:"max_delta,omitempty"`
	Min    *float64       `json:"min_delta,omitempty"`
}

// ComparePeriodsOut compares two periods.
type ComparePeriodsOut struct {
	A           wxview.Statistics `json:"period_a"`
	B           wxview.Statistics `json:"period_b"`
	Differences []Difference      `json:"differences" doc:"period_b minus period_a"`
	Attribution []string          `json:"attribution"`
	Notes       []string          `json:"notes,omitempty"`
}

// HistoricalForecastIn asks for a past forecast.
type HistoricalForecastIn struct {
	Where
	UnitsIn
	At       string   `json:"at" doc:"The time to look back to: the forecast that was current then, RFC 3339"`
	Provider string   `json:"provider,omitempty"`
	Hours    int      `json:"hours,omitempty" minimum:"1" maximum:"240" doc:"Hours after at; default 48"`
	Metrics  []string `json:"metrics,omitempty"`
}

// CompareForecastsIn compares providers.
type CompareForecastsIn struct {
	Where
	UnitsIn
	Metrics []string `json:"metrics,omitempty" maxItems:"4" doc:"Point metrics; default temperature, precipitation, wind_speed"`
	Date    string   `json:"date,omitempty" doc:"Only this local date; default the next hours"`
	Hours   int      `json:"hours,omitempty" minimum:"1" maximum:"240" doc:"Default 48"`
	// Providers limits the comparison.
	Providers []string `json:"providers,omitempty"`
}

// CompareForecastsOut lines forecasts up.
type CompareForecastsOut struct {
	Location    LocationView        `json:"location"`
	Comparisons []wxview.Comparison `json:"comparisons"`
	Unsupported []string            `json:"unsupported" doc:"Providers that cannot forecast for this location"`
	Attribution []string            `json:"attribution"`
	Notes       []string            `json:"notes,omitempty"`
}

// AccuracyIn asks for forecast accuracy.
type AccuracyIn struct {
	Where
	Metric string `json:"metric,omitempty" doc:"temperature (default), wind_speed, precipitation, precipitation_probability, ..."`
	From   string `json:"from,omitempty" doc:"First local date; default 30 days ago"`
	To     string `json:"to,omitempty" doc:"Last local date; default yesterday"`
}

// ChangesIn asks how the forecast changed.
type ChangesIn struct {
	Where
	UnitsIn
	Provider string   `json:"provider,omitempty"`
	Since    string   `json:"since,omitempty" doc:"Compare with the forecast current at this time; default the previous distinct forecast"`
	Metrics  []string `json:"metrics,omitempty"`
	Hours    int      `json:"hours,omitempty" minimum:"1" maximum:"240" doc:"Default 48"`
}

func (a *api) history() {
	tag := "History"
	tool(a, "get_weather_history", "/history/weather", "Get past weather: hourly observations or daily summaries",
		"Says which days are missing and what kind of data each row is (observed, modeled, reanalysis).", tag,
		func(ctx context.Context, c clients.Client, in *HistoryIn) (*HistoryOut, error) {
			r, err := a.resolve(ctx, c, in.Where)
			if err != nil {
				return nil, err
			}
			l := r.loc
			if err := historyFrom(c, l, in.From, time.Now()); err != nil {
				return nil, err
			}
			res := "daily"
			if in.Interval == "1h" {
				res = "hourly"
			}
			dates, err := weather.Dates(in.From, in.To, l.Zone())
			if err != nil {
				return nil, apperr.New(apperr.CodeInvalid, "from and to must be local dates, from before to")
			}
			if res == "hourly" && len(dates) > 31 || len(dates) > 3660 {
				return nil, apperr.New(apperr.CodeInvalid, "too long: hourly history covers at most 31 days, daily at most 10 years")
			}
			metrics, err := metricsOf(in.Metrics, weather.ScopePoint, weather.ScopeDaily)
			if err != nil {
				return nil, err
			}
			if len(metrics) == 0 {
				metrics = defaultDaily[:5]
				if res == "hourly" {
					metrics = []weather.Metric{weather.Temperature, weather.Precipitation, weather.WindSpeed, weather.Humidity, weather.PressureMSL}
				}
			}
			o := wxview.HistoryOptions{From: in.From, To: in.To, Resolution: res, Provider: in.Provider, Metrics: metrics, Units: in.prefs(ctx, a.Deps)}
			if in.Classification != "" {
				o.Classifications = []weather.Classification{weather.Classification(in.Classification)}
			}
			h, err := a.View.History(ctx, l, o)
			if err != nil {
				return nil, err
			}
			out := &HistoryOut{History: h, Missing: []string{}, Attribution: attributions(h.Sources), Notes: r.notes}
			have := map[string]bool{}
			hours := map[int64]bool{}
			for _, row := range h.Rows {
				if row.Date != "" {
					have[row.Date] = true
				}
				if row.Time != nil {
					have[weather.LocalDate(row.Time.Add(-time.Second), l.Zone())] = true
					hours[row.Time.Unix()] = true
				}
			}
			for _, d := range dates {
				if !have[d] {
					out.Missing = append(out.Missing, d)
				}
			}
			if res == "hourly" {
				out.Coverage = weather.Round(float64(len(hours))/float64(24*len(dates)), 3)
			} else {
				out.Coverage = weather.Round(float64(len(dates)-len(out.Missing))/float64(len(dates)), 3)
			}
			if out.Coverage < 1 {
				out.Notes = append(out.Notes, "Some of the period has no data: missing values are absent, never zero.")
			}
			return out, nil
		})
	tool(a, "get_weather_statistics", "/history/statistics", "Get statistics of a period: extremes, means, totals and day counts",
		"Computed from daily summaries of observations.", tag,
		func(ctx context.Context, c clients.Client, in *StatisticsIn) (*StatisticsOut, error) {
			r, err := a.resolve(ctx, c, in.Where)
			if err != nil {
				return nil, err
			}
			st, err := a.stats(ctx, c, r, Period{in.From, in.To}, in.Metrics, in.Provider, in.prefs(ctx, a.Deps))
			if err != nil {
				return nil, err
			}
			return &StatisticsOut{Statistics: st, Attribution: attributions(st.Sources), Notes: r.notes}, nil
		})
	tool(a, "compare_weather_periods", "/history/compare", "Compare the weather of two periods, such as this May and last May", "", tag,
		func(ctx context.Context, c clients.Client, in *ComparePeriodsIn) (*ComparePeriodsOut, error) {
			r, err := a.resolve(ctx, c, in.Where)
			if err != nil {
				return nil, err
			}
			units := in.prefs(ctx, a.Deps)
			sa, err := a.stats(ctx, c, r, in.A, in.Metrics, "", units)
			if err != nil {
				return nil, err
			}
			sb, err := a.stats(ctx, c, r, in.B, in.Metrics, "", units)
			if err != nil {
				return nil, err
			}
			out := &ComparePeriodsOut{A: sa, B: sb, Differences: []Difference{}, Attribution: attributions(sa.Sources, sb.Sources), Notes: r.notes}
			sub := func(x, y *float64) *float64 {
				if x == nil || y == nil {
					return nil
				}
				d := weather.Round(*y-*x, 2)
				return &d
			}
			for i, s := range sa.Stats {
				if i >= len(sb.Stats) {
					break
				}
				t := sb.Stats[i]
				out.Differences = append(out.Differences, Difference{Metric: s.Metric, Unit: s.Unit, Mean: sub(s.Mean, t.Mean), Sum: sub(s.Sum, t.Sum),
					Max: sub(s.Max, t.Max), Min: sub(s.Min, t.Min)})
			}
			if len(sa.Missing) > 0 || len(sb.Missing) > 0 {
				out.Notes = append(out.Notes, "A period has days without data, which makes totals smaller than they were: see missing_dates.")
			}
			if sa.Provider != "" && sb.Provider != "" && sa.Provider != sb.Provider {
				out.Notes = append(out.Notes, "The periods come from different providers ("+sa.Provider+", "+sb.Provider+"); differences include theirs.")
			}
			return out, nil
		})
	tool(a, "get_historical_forecast", "/history/forecast", "Get the forecast as it was at a past time", "", tag,
		func(ctx context.Context, c clients.Client, in *HistoricalForecastIn) (*ForecastOut, error) {
			r, err := a.resolve(ctx, c, in.Where)
			if err != nil {
				return nil, err
			}
			l := r.loc
			at, err := parseTime(in.At, l.Zone())
			if err != nil {
				return nil, err
			}
			if err := historyFrom(c, l, weather.LocalDate(at, l.Zone()), time.Now()); err != nil {
				return nil, err
			}
			metrics, err := metricsOf(in.Metrics, weather.ScopePoint, weather.ScopeDaily)
			if err != nil {
				return nil, err
			}
			if len(metrics) == 0 {
				metrics = append(slices.Clone(defaultHourly), defaultDaily...)
			}
			hours := in.Hours
			if hours == 0 {
				hours = 48
			}
			fc, err := a.View.ForecastAt(ctx, l, in.Provider, at, wxview.ForecastOptions{Hours: hours, Days: 10, Metrics: metrics, Units: in.prefs(ctx, a.Deps)})
			if err != nil {
				return nil, err
			}
			out := &ForecastOut{Location: locationView(c, l, a.defaultSlug(ctx)), Source: fc.Source, IssuedAt: fc.IssuedAt, RetrievedAt: fc.RetrievedAt,
				Hourly: fc.Hourly, Daily: fc.Daily, Units: fc.Units, Attribution: attributions(fc.Considered), Notes: r.notes}
			if fc.Source.Freshness == weather.Unavailable {
				out.Notes = append(out.Notes, "No forecast was stored from before that time.")
			}
			return out, nil
		})
	tool(a, "compare_forecasts", "/forecasts/compare", "Compare the forecasts of several providers",
		"Values are aligned by hour; the spread is the lowest and highest forecast, not an average.", "Comparison",
		func(ctx context.Context, c clients.Client, in *CompareForecastsIn) (*CompareForecastsOut, error) {
			r, err := a.resolve(ctx, c, in.Where)
			if err != nil {
				return nil, err
			}
			l := r.loc
			metrics, err := metricsOf(in.Metrics, weather.ScopePoint)
			if err != nil {
				return nil, err
			}
			if len(metrics) == 0 {
				metrics = []weather.Metric{weather.Temperature, weather.Precipitation, weather.WindSpeed}
			}
			hours, from, to := in.Hours, time.Time{}, time.Time{}
			if hours == 0 {
				hours = 48
			}
			if in.Date != "" {
				start, end, err := weather.DayBounds(in.Date, l.Zone())
				if err != nil {
					return nil, apperr.New(apperr.CodeInvalid, "date must be a local date")
				}
				from, to = start, end
				hours = max(int(time.Until(end).Hours())+1, 1)
			}
			provs, err := a.Catalog.Providers(ctx)
			if err != nil {
				return nil, err
			}
			out := &CompareForecastsOut{Location: locationView(c, l, a.defaultSlug(ctx)), Comparisons: []wxview.Comparison{},
				Unsupported: unsupported(provs, l, provider.HourlyForecast), Notes: r.notes}
			for _, m := range metrics {
				cmp, err := a.View.Compare(ctx, l, m, hours)
				if err != nil {
					return nil, err
				}
				keep := cmp.Series[:0]
				for _, s := range cmp.Series {
					if len(in.Providers) > 0 && !slices.Contains(in.Providers, s.Source.Provider) {
						continue
					}
					if !from.IsZero() {
						pts := s.Points[:0]
						for _, p := range s.Points {
							if p.Time.After(from) && !p.Time.After(to) {
								pts = append(pts, p)
							}
						}
						s.Points = pts
					}
					keep = append(keep, s)
					out.Attribution = append(out.Attribution, s.Source.Attribution)
				}
				cmp.Series = keep
				if !from.IsZero() {
					sp := cmp.Spread[:0]
					for _, p := range cmp.Spread {
						if p.Time.After(from) && !p.Time.After(to) {
							sp = append(sp, p)
						}
					}
					cmp.Spread = sp
					for slug, days := range cmp.Daily {
						for d := range days {
							if d != in.Date {
								delete(days, d)
							}
						}
						cmp.Daily[slug] = days
					}
				}
				out.Comparisons = append(out.Comparisons, cmp)
			}
			slices.Sort(out.Attribution)
			out.Attribution = slices.Compact(out.Attribution)
			if len(out.Comparisons) > 0 && len(out.Comparisons[0].Series) < 2 {
				out.Notes = append(out.Notes, "Fewer than two providers have a forecast for this location: nothing to compare.")
			}
			out.Notes = append(out.Notes, "Accumulations over steps longer than an hour are left out of the comparison (null).")
			return out, nil
		})
	tool(a, "get_forecast_accuracy", "/forecasts/accuracy", "Get how accurate each provider's forecasts have been here",
		"Forecasts are scored against measured observations by lead time: MAE, bias, RMSE, and the Brier score for precipitation probability.",
		"Comparison",
		func(ctx context.Context, c clients.Client, in *AccuracyIn) (*wxview.Accuracy, error) {
			r, err := a.resolve(ctx, c, in.Where)
			if err != nil {
				return nil, err
			}
			l := r.loc
			now := time.Now()
			from, to := in.From, in.To
			if from == "" {
				from = weather.LocalDate(now.AddDate(0, 0, -30), l.Zone())
			}
			if to == "" {
				to = weather.LocalDate(now.AddDate(0, 0, -1), l.Zone())
			}
			if err := historyFrom(c, l, from, now); err != nil {
				return nil, err
			}
			m := weather.Metric(in.Metric)
			if m == "" {
				m = weather.Temperature
			}
			if !weather.Known(m, weather.ScopePoint) {
				return nil, apperr.New(apperr.CodeInvalid, "metric must be a point metric such as temperature")
			}
			acc, err := a.View.Accuracy(ctx, l, m, from, to)
			return &acc, err
		})
	tool(a, "get_forecast_changes", "/forecasts/changes", "Get how a provider's forecast changed since an earlier one", "", "Comparison",
		func(ctx context.Context, c clients.Client, in *ChangesIn) (*wxview.Changes, error) {
			r, err := a.resolve(ctx, c, in.Where)
			if err != nil {
				return nil, err
			}
			var since *time.Time
			if in.Since != "" {
				t, err := parseTime(in.Since, r.loc.Zone())
				if err != nil {
					return nil, err
				}
				if err := historyFrom(c, r.loc, weather.LocalDate(t, r.loc.Zone()), time.Now()); err != nil {
					return nil, err
				}
				since = &t
			}
			metrics, err := metricsOf(in.Metrics, weather.ScopePoint)
			if err != nil {
				return nil, err
			}
			ch, err := a.View.ForecastChanges(ctx, r.loc, in.Provider, since, metrics, in.Hours, in.prefs(ctx, a.Deps))
			return &ch, err
		})
}

func (a *api) stats(ctx context.Context, c clients.Client, r resolved, p Period, names []string, prov string, units weather.UnitPrefs) (wxview.Statistics, error) {
	if err := historyFrom(c, r.loc, p.From, time.Now()); err != nil {
		return wxview.Statistics{}, err
	}
	dates, err := weather.Dates(p.From, p.To, r.loc.Zone())
	if err != nil || len(dates) > 3660 {
		return wxview.Statistics{}, apperr.New(apperr.CodeInvalid, "a period is two local dates, from before to, at most 10 years apart")
	}
	metrics, err := metricsOf(names, weather.ScopeDaily)
	if err != nil {
		return wxview.Statistics{}, err
	}
	return a.View.Statistics(ctx, r.loc, p.From, p.To, prov, metrics, units)
}

// -------------------------------------------------------- warnings, windows

// AlertsIn asks for warnings.
type AlertsIn struct {
	Location string `json:"location,omitempty" doc:"Only this location; default every location of the client"`
	// IncludeEnded adds warnings that ended in the last days.
	IncludeEnded bool `json:"include_ended,omitempty" doc:"Also warnings that ended in the last 3 days"`
}

// AlertsOut lists warnings.
type AlertsOut struct {
	Alerts []alerts.Alert `json:"alerts" doc:"Text exactly as the authority issued it"`
	Notice string         `json:"notice"`
	Notes  []string       `json:"notes,omitempty"`
}

// RulesIn asks for rule states.
type RulesIn struct {
	Location        string `json:"location,omitempty"`
	IncludeInactive bool   `json:"include_inactive,omitempty" doc:"Also rules that do not hold now"`
}

// RuleView is a rule's state at a location.
type RuleView struct {
	Rule        string                  `json:"rule"`
	Name        string                  `json:"name"`
	Severity    string                  `json:"severity"`
	Location    string                  `json:"location"`
	State       string                  `json:"state" enum:"unknown,inactive,pending,active"`
	Since       time.Time               `json:"since"`
	Conditions  []rules.ConditionResult `json:"conditions"`
	LastTrigger *time.Time              `json:"last_triggered_at,omitempty"`
}

// RulesOut lists rule states.
type RulesOut struct {
	Rules []RuleView `json:"rules"`
}

// WindowsIn asks for weather windows.
type WindowsIn struct {
	Where
	UnitsIn
	From            string                          `json:"from,omitempty" doc:"Default now"`
	To              string                          `json:"to,omitempty" doc:"Default 48 hours after from"`
	DurationMinutes int                             `json:"duration_minutes" minimum:"15" maximum:"10080"`
	Conditions      map[weather.Metric]wxview.Range `json:"conditions" doc:"Per point metric, min and/or max in the request's units: {\"temperature\": {\"min\": 15, \"max\": 27}, \"precipitation_probability\": {\"max\": 20}, \"wind_speed\": {\"max\": 5.5}}"`
	DaylightOnly    bool                            `json:"daylight_only,omitempty"`
	Limit           int                             `json:"limit,omitempty" minimum:"1" maximum:"20" doc:"Default 5"`
	Provider        string                          `json:"provider,omitempty"`
}

// WindowsOut lists windows.
type WindowsOut struct {
	wxview.Windows
	Location    LocationView `json:"location"`
	Attribution []string     `json:"attribution"`
	Notes       []string     `json:"notes,omitempty"`
}

func (a *api) warnings() {
	tool(a, "get_weather_alerts", "/alerts/list", "Get official weather warnings in force",
		"Warnings from national weather services (through MeteoAlarm), never inferred from forecasts.", "Warnings",
		func(ctx context.Context, c clients.Client, in *AlertsIn) (*AlertsOut, error) {
			locs, err := a.Clients.Locations(ctx, c)
			if err != nil {
				return nil, err
			}
			if in.Location != "" {
				l, err := a.Clients.Location(ctx, c, in.Location)
				if err != nil {
					return nil, err
				}
				locs = locs[:0]
				locs = append(locs, l)
			}
			out := &AlertsOut{Alerts: []alerts.Alert{}, Notice: UntrustedNotice}
			if len(locs) == 0 {
				return out, nil
			}
			ids := make([]string, len(locs))
			slugs := map[string]bool{}
			for i, l := range locs {
				ids[i] = l.ID
				slugs[l.Slug] = true
			}
			f := alerts.Filter{LocationIDs: ids, InForce: !in.IncludeEnded}
			if in.IncludeEnded {
				f.Since = time.Now().AddDate(0, 0, -3)
			}
			list, err := a.Alerts.List(ctx, f)
			if err != nil {
				return nil, err
			}
			for _, x := range list {
				// Only the client's locations are named.
				keep := x.Locations[:0]
				for _, al := range x.Locations {
					if slugs[al.Location] {
						keep = append(keep, al)
					}
				}
				x.Locations = keep
				x.Areas = nil // polygons are large and add nothing for an agent
				out.Alerts = append(out.Alerts, x)
				if x.Notice != "" && !slices.Contains(out.Notes, x.Notice) {
					out.Notes = append(out.Notes, x.Notice)
				}
			}
			return out, nil
		})
	tool(a, "get_active_weather_rules", "/rules/active", "Get the owner's weather rules that hold now",
		"Rules are conditions the owner defined (such as frost tonight); active means they hold, pending that they hold but not yet for long enough.",
		"Warnings",
		func(ctx context.Context, c clients.Client, in *RulesIn) (*RulesOut, error) {
			locs, err := a.Clients.Locations(ctx, c)
			if err != nil {
				return nil, err
			}
			if in.Location != "" {
				l, err := a.Clients.Location(ctx, c, in.Location)
				if err != nil {
					return nil, err
				}
				locs = append(locs[:0], l)
			}
			list, err := a.Rules.List(ctx)
			if err != nil {
				return nil, err
			}
			byID := map[string]rules.Rule{}
			for _, r := range list {
				byID[r.Slug] = r
			}
			out := &RulesOut{Rules: []RuleView{}}
			for _, l := range locs {
				states, err := a.Rules.States(ctx, "", l.ID)
				if err != nil {
					return nil, err
				}
				for _, s := range states {
					r, ok := byID[s.Rule]
					if !ok || !r.Enabled || !in.IncludeInactive && s.State != rules.StateActive && s.State != rules.StatePending {
						continue
					}
					out.Rules = append(out.Rules, RuleView{Rule: r.Slug, Name: r.Name, Severity: r.Severity, Location: l.Slug, State: s.State,
						Since: s.Since, Conditions: s.Details.Conditions, LastTrigger: s.LastTriggeredAt})
				}
			}
			return out, nil
		})
	tool(a, "find_weather_windows", "/windows/find", "Find periods with suitable weather, such as 2 dry hours above 15 °C",
		"Deterministic: forecast steps are tested against every condition; a step lacking a metric never qualifies. Combine with calendar availability.",
		"Scheduling",
		func(ctx context.Context, c clients.Client, in *WindowsIn) (*WindowsOut, error) {
			r, err := a.resolve(ctx, c, in.Where)
			if err != nil {
				return nil, err
			}
			l := r.loc
			if len(in.Conditions) == 0 {
				return nil, apperr.New(apperr.CodeInvalid, "give at least one condition")
			}
			units := in.prefs(ctx, a.Deps)
			q := wxview.WindowQuery{Duration: time.Duration(in.DurationMinutes) * time.Minute, DaylightOnly: in.DaylightOnly, Limit: in.Limit,
				Provider: in.Provider, Conditions: map[weather.Metric]wxview.Range{}}
			if q.Limit == 0 {
				q.Limit = 5
			}
			q.From = time.Now()
			if in.From != "" {
				if q.From, err = parseTime(in.From, l.Zone()); err != nil {
					return nil, err
				}
			}
			q.To = q.From.Add(48 * time.Hour)
			if in.To != "" {
				if q.To, err = parseTime(in.To, l.Zone()); err != nil {
					return nil, err
				}
			}
			if !q.To.After(q.From) || q.To.Sub(q.From) > 16*24*time.Hour {
				return nil, apperr.New(apperr.CodeInvalid, "to must be after from, at most 16 days")
			}
			for m, rg := range in.Conditions {
				info, ok := weather.Info(m)
				if !ok || info.Scope != weather.ScopePoint {
					return nil, apperr.New(apperr.CodeInvalid, "%q is not a point metric", m)
				}
				if rg.Min == nil && rg.Max == nil {
					return nil, apperr.New(apperr.CodeInvalid, "%s needs a min or a max", m)
				}
				u := units.For(info.Quantity)
				conv := func(x *float64) *float64 {
					if x == nil {
						return nil
					}
					y := weather.ToCanonical(info.Quantity, u, *x)
					return &y
				}
				q.Conditions[m] = wxview.Range{Min: conv(rg.Min), Max: conv(rg.Max)}
			}
			w, err := a.View.FindWindows(ctx, l, q, units)
			if err != nil {
				return nil, err
			}
			return &WindowsOut{Windows: w, Location: locationView(c, l, a.defaultSlug(ctx)), Attribution: attributions([]wxview.Source{w.Source}),
				Notes: r.notes}, nil
		})
}
