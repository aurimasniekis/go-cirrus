package agentapi

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/aurimasniekis/go-x/apperr"
	"github.com/aurimasniekis/go-x/mcpserver"

	"github.com/aurimasniekis/go-cirrus/internal/alerts"
	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/clients"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/rules"
	"github.com/aurimasniekis/go-cirrus/internal/settings"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
	"github.com/aurimasniekis/go-cirrus/internal/wxview"
)

type body[T any] struct{ Body T }

func tool[I, O any](a *api, id, path, summary, desc, tag string, h func(ctx context.Context, c clients.Client, in *I) (*O, error)) {
	add(a, huma.Operation{OperationID: id, Method: http.MethodPost, Path: path, Summary: summary, Description: desc, Tags: []string{tag}},
		mcpserver.ClassRead, func(ctx context.Context, c clients.Client, in *body[I]) (*body[O], error) {
			out, err := h(ctx, c, &in.Body)
			if err != nil {
				return nil, err
			}
			return &body[O]{Body: *out}, nil
		})
}

func (a *api) defaultSlug(ctx context.Context) string {
	g, _ := settings.Get[settings.General](ctx, a.Store.Read())
	return g.DefaultLocation
}

// ---------------------------------------------------------------- discovery

// LocationsOut lists locations.
type LocationsOut struct {
	Locations []LocationView `json:"locations"`
	// Arbitrary says whether other points may be asked about.
	Arbitrary bool `json:"arbitrary_locations" doc:"Coordinates and places that are not saved locations may be asked about"`
}

// LocationIn names a location.
type LocationIn struct {
	Where
}

// SourceView is a provider a location uses for a capability.
type SourceView struct {
	Capability string   `json:"capability"`
	Providers  []string `json:"providers" doc:"In order of preference: the first available answers"`
}

// LocationOut is one location in detail.
type LocationOut struct {
	Location LocationView     `json:"location"`
	Sources  []SourceView     `json:"sources"`
	Stations []StationView    `json:"stations,omitempty"`
	Sun      weather.SunTimes `json:"sun_today"`
	Notes    []string         `json:"notes,omitempty"`
}

// StationView is the station a provider measures a location at.
type StationView struct {
	Provider  string   `json:"provider"`
	Name      string   `json:"name"`
	DistanceM *float64 `json:"distance_m,omitempty"`
	Manual    bool     `json:"manual,omitempty" doc:"Chosen by the owner instead of the nearest"`
}

// SearchIn searches locations and places.
type SearchIn struct {
	Query string `json:"query" minLength:"2" maxLength:"100" doc:"Name of a place or location"`
	Limit int    `json:"limit,omitempty" minimum:"1" maximum:"20" doc:"Default 5"`
}

// PlaceView is a geocoded place.
type PlaceView struct {
	Name      string  `json:"name"`
	Admin     string  `json:"admin,omitempty"`
	Country   string  `json:"country,omitempty"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Timezone  string  `json:"timezone,omitempty"`
	Source    string  `json:"source" doc:"Provider that found it"`
}

// SearchOut has matching locations, and places when allowed.
type SearchOut struct {
	Locations []LocationView `json:"locations"`
	Places    []PlaceView    `json:"places" doc:"Places that are not saved locations: pass their latitude, longitude and timezone to other tools"`
	Notes     []string       `json:"notes,omitempty"`
}

// ProviderView is a weather source.
type ProviderView struct {
	Slug         string   `json:"slug"`
	Name         string   `json:"name"`
	Type         string   `json:"type"`
	Capabilities []string `json:"capabilities"`
	Health       string   `json:"health" enum:"unknown,ok,degraded,failing"`
	Coverage     string   `json:"coverage"`
	Attribution  string   `json:"attribution"`
	License      string   `json:"license"`
}

// ProvidersOut lists providers and metrics.
type ProvidersOut struct {
	Providers []ProviderView      `json:"providers"`
	Metrics   map[string][]string `json:"metrics" doc:"Metric names by kind: point (current, hourly), daily, air"`
}

func (a *api) discovery() {
	tag := "Discovery"
	tool(a, "list_locations", "/locations/list", "List the locations you can ask about", "Start here: other tools take a location slug.", tag,
		func(ctx context.Context, c clients.Client, _ *struct{}) (*LocationsOut, error) {
			locs, err := a.Clients.Locations(ctx, c)
			if err != nil {
				return nil, err
			}
			def := a.defaultSlug(ctx)
			out := &LocationsOut{Locations: []LocationView{}, Arbitrary: c.ArbitraryLocations}
			for _, l := range locs {
				out.Locations = append(out.Locations, locationView(c, l, def))
			}
			return out, nil
		})
	tool(a, "get_location", "/locations/get", "Get a location: its sources, stations and sun times today", "", tag,
		func(ctx context.Context, c clients.Client, in *LocationIn) (*LocationOut, error) {
			r, err := a.resolve(ctx, c, in.Where)
			if err != nil {
				return nil, err
			}
			l := r.loc
			provs, err := a.Catalog.Providers(ctx)
			if err != nil {
				return nil, err
			}
			out := &LocationOut{Location: locationView(c, l, a.defaultSlug(ctx)), Sources: []SourceView{}, Notes: r.notes}
			for _, cap := range []provider.Capability{provider.CurrentObservation, provider.CurrentModeled, provider.HourlyForecast,
				provider.AirQuality, provider.WeatherAlerts} {
				sv := SourceView{Capability: string(cap), Providers: []string{}}
				for _, p := range l.SourcesFor(cap, provs) {
					sv.Providers = append(sv.Providers, p.Slug)
				}
				if len(sv.Providers) > 0 {
					out.Sources = append(out.Sources, sv)
				}
			}
			for _, b := range l.Bindings {
				if b.Kind == "station" {
					sv := StationView{Provider: b.Provider, Name: b.Name, Manual: !b.Auto}
					// A distance would reveal the location of a private one.
					if lat, _ := c.Disclose(l); lat != nil {
						sv.DistanceM = b.DistanceM
					}
					out.Stations = append(out.Stations, sv)
				}
			}
			out.Sun, _ = weather.Sun(weather.LocalDate(time.Now(), l.Zone()), l.Latitude, l.Longitude, l.Zone())
			return out, nil
		})
	tool(a, "search_locations", "/locations/search", "Find locations, and places by name when allowed",
		"Matches your locations by name, slug or alias; with permission for arbitrary locations also geocodes places.", tag,
		func(ctx context.Context, c clients.Client, in *SearchIn) (*SearchOut, error) {
			limit := in.Limit
			if limit <= 0 {
				limit = 5
			}
			q := strings.ToLower(strings.TrimSpace(in.Query))
			locs, err := a.Clients.Locations(ctx, c)
			if err != nil {
				return nil, err
			}
			def := a.defaultSlug(ctx)
			out := &SearchOut{Locations: []LocationView{}, Places: []PlaceView{}}
			slug := catalog.Slugify(q)
			for _, l := range locs {
				names := append([]string{strings.ToLower(l.Name), l.Slug}, l.Aliases...)
				if slices.ContainsFunc(names, func(n string) bool { return strings.Contains(n, q) || slug != "" && strings.Contains(n, slug) }) {
					out.Locations = append(out.Locations, locationView(c, l, def))
				}
			}
			if !c.ArbitraryLocations {
				out.Notes = append(out.Notes, "This client may ask only about its locations, so places were not searched.")
				return out, nil
			}
			provs, err := a.Catalog.Providers(ctx)
			if err != nil {
				return nil, err
			}
			for _, p := range provs {
				if !p.Usable || !provider.Enabled(p.Info, p.Config, provider.LocationSearch) {
					continue
				}
				cl, err := a.Catalog.Client(ctx, p)
				if err != nil {
					continue
				}
				ps, ok := cl.(provider.PlaceSearcher)
				if !ok {
					continue
				}
				places, err := ps.Search(ctx, in.Query, limit)
				if err != nil {
					out.Notes = append(out.Notes, p.Name+" could not search ("+string(apperr.CodeOf(err))+").")
					continue
				}
				for _, pl := range places {
					out.Places = append(out.Places, PlaceView{Name: pl.Name, Admin: pl.Admin, Country: pl.Country, Latitude: pl.Latitude,
						Longitude: pl.Longitude, Timezone: pl.Timezone, Source: p.Slug})
				}
				break
			}
			out.Notes = append(out.Notes, UntrustedNotice)
			return out, nil
		})
	tool(a, "list_providers", "/providers/list", "List weather sources and the metrics they can report", "", tag,
		func(ctx context.Context, _ clients.Client, _ *struct{}) (*ProvidersOut, error) {
			provs, err := a.Catalog.Providers(ctx)
			if err != nil {
				return nil, err
			}
			out := &ProvidersOut{Providers: []ProviderView{}, Metrics: map[string][]string{}}
			for _, p := range provs {
				if !p.Usable {
					continue
				}
				pv := ProviderView{Slug: p.Slug, Name: p.Name, Type: p.Type, Health: p.Health, Coverage: p.Info.Coverage,
					Attribution: p.Info.Attribution, License: p.Info.License, Capabilities: []string{}}
				for _, s := range p.Info.Capabilities {
					if provider.Enabled(p.Info, p.Config, s.Capability) {
						pv.Capabilities = append(pv.Capabilities, string(s.Capability))
					}
				}
				out.Providers = append(out.Providers, pv)
			}
			for _, s := range []weather.Scope{weather.ScopePoint, weather.ScopeDaily, weather.ScopeAir} {
				for _, m := range weather.Metrics(s) {
					out.Metrics[string(s)] = append(out.Metrics[string(s)], string(m))
				}
			}
			return out, nil
		})
}

// ------------------------------------------------------------------ weather

// CurrentIn asks for current conditions.
type CurrentIn struct {
	Where
	UnitsIn
	Metrics []string `json:"metrics,omitempty" doc:"Only these metrics; default: all available"`
}

// CurrentOut is the conditions now.
type CurrentOut struct {
	Location    LocationView               `json:"location"`
	Condition   weather.Condition          `json:"condition,omitempty"`
	Description string                     `json:"condition_text,omitempty"`
	Conditions  map[weather.Metric]float64 `json:"conditions" doc:"Values in the units below"`
	Units       map[weather.Metric]string  `json:"units"`
	Source      *wxview.Source             `json:"source,omitempty" doc:"The primary source"`
	Provenance  map[weather.Metric]string  `json:"provenance,omitempty" doc:"Metrics that came from another provider than the primary source: provider/classification"`
	ObservedAt  *time.Time                 `json:"observed_at,omitempty"`
	Freshness   weather.Freshness          `json:"freshness" enum:"fresh,stale,expired,unavailable"`
	IsDay       *bool                      `json:"is_day,omitempty"`
	Attribution []string                   `json:"attribution"`
	Notes       []string                   `json:"notes,omitempty"`
}

// ForecastIn asks for a forecast.
type ForecastIn struct {
	Where
	UnitsIn
	Resolution string   `json:"resolution,omitempty" enum:"hourly,daily,both" doc:"Default: hourly for up to 48 hours, daily beyond"`
	From       string   `json:"from,omitempty" doc:"Start, RFC 3339 or a local date; default now"`
	To         string   `json:"to,omitempty" doc:"End, RFC 3339 or a local date; default 24 hours (hourly) or 7 days (daily) from the start"`
	Metrics    []string `json:"metrics,omitempty" doc:"Only these metrics; default: temperature, precipitation, precipitation_probability, wind_speed, wind_gust, cloud_cover (hourly) or the main daily ones. Precipitation only: [\"precipitation\", \"precipitation_probability\"]"`
	Provider   string   `json:"provider,omitempty" doc:"One provider's forecast; default: the location's preferred source with fallback"`
}

// ForecastOut is a forecast trimmed to the request.
type ForecastOut struct {
	Location    LocationView              `json:"location"`
	Source      wxview.Source             `json:"source"`
	IssuedAt    *time.Time                `json:"issued_at,omitempty"`
	RetrievedAt time.Time                 `json:"retrieved_at"`
	Fallback    bool                      `json:"fallback"`
	Hourly      []wxview.Point            `json:"hourly,omitempty" doc:"Each step's accumulations cover the interval ending at its time"`
	Daily       []wxview.Day              `json:"daily,omitempty"`
	Units       map[weather.Metric]string `json:"units"`
	Supplements []wxview.Supplement       `json:"supplements,omitempty" doc:"Metrics the source lacks, filled in from another provider at the same times; cite that provider for them"`
	Attribution []string                  `json:"attribution"`
	Notes       []string                  `json:"notes,omitempty"`
}

var defaultHourly = []weather.Metric{weather.Temperature, weather.Precipitation, weather.PrecipitationProbability, weather.WindSpeed,
	weather.WindGust, weather.CloudCover}

var defaultDaily = []weather.Metric{weather.TemperatureMin, weather.TemperatureMax, weather.PrecipitationSum, weather.PrecipitationProbabilityMax,
	weather.WindSpeedMax, weather.WindGustMax, weather.SnowfallSum, weather.UVIndexMax}

// SummaryOut is a short overview.
type SummaryOut struct {
	Location LocationView `json:"location"`
	// Text is a deterministic one-paragraph summary.
	Text        string                    `json:"text"`
	Now         *CurrentBrief             `json:"now,omitempty"`
	Today       *wxview.Day               `json:"today,omitempty"`
	Tomorrow    *wxview.Day               `json:"tomorrow,omitempty"`
	NextRain    *time.Time                `json:"next_precipitation,omitempty" doc:"Start of the first forecast hour with at least 0.1 mm in the next 24 hours"`
	Alerts      []AlertBrief              `json:"alerts"`
	ActiveRules []string                  `json:"active_rules" doc:"Rules whose conditions hold here now"`
	Units       map[weather.Metric]string `json:"units"`
	Attribution []string                  `json:"attribution"`
	Notes       []string                  `json:"notes,omitempty"`
}

// CurrentBrief is the gist of the conditions now.
type CurrentBrief struct {
	Condition   weather.Condition `json:"condition,omitempty"`
	Temperature *float64          `json:"temperature,omitempty"`
	Apparent    *float64          `json:"apparent_temperature,omitempty"`
	WindSpeed   *float64          `json:"wind_speed,omitempty"`
	Freshness   weather.Freshness `json:"freshness"`
	Source      string            `json:"source,omitempty"`
}

// AlertBrief is the gist of a warning.
type AlertBrief struct {
	ID        string     `json:"id"`
	Event     string     `json:"event"`
	Severity  string     `json:"severity"`
	Status    string     `json:"status"`
	Onset     *time.Time `json:"onset,omitempty"`
	Expires   *time.Time `json:"expires,omitempty"`
	Authority string     `json:"authority"`
}

// AirIn asks for air quality.
type AirIn struct {
	Where
	Hours   int      `json:"hours,omitempty" minimum:"0" maximum:"120" doc:"Forecast hours; default 24"`
	Metrics []string `json:"metrics,omitempty" doc:"Only these: european_aqi, us_aqi, pm2_5, birch_pollen, ...; default all"`
}

// AirOut is air quality, pollen and UV.
type AirOut struct {
	wxview.Air
	UVIndex     *float64 `json:"uv_index,omitempty" doc:"Current UV index"`
	UVIndexMax  *float64 `json:"uv_index_max_today,omitempty"`
	Attribution []string `json:"attribution"`
	Notes       []string `json:"notes,omitempty"`
}

// SunIn asks for sun times.
type SunIn struct {
	Where
	Date string `json:"date,omitempty" doc:"First local date; default today"`
	Days int    `json:"days,omitempty" minimum:"1" maximum:"31" doc:"Default 1"`
}

// SunOut lists sunrise and sunset.
type SunOut struct {
	Location LocationView       `json:"location"`
	Days     []weather.SunTimes `json:"days" doc:"Computed astronomically (NOAA), not from a provider"`
}

func (a *api) weather() {
	tag := "Weather"
	tool(a, "get_current_weather", "/weather/current", "Get the current weather of a location",
		"Measured observations come first while fresh, then modeled current conditions; values from other sources are listed in provenance.", tag,
		func(ctx context.Context, c clients.Client, in *CurrentIn) (*CurrentOut, error) {
			r, err := a.resolve(ctx, c, in.Where)
			if err != nil {
				return nil, err
			}
			only, err := metricsOf(in.Metrics, weather.ScopePoint, weather.ScopeAir)
			if err != nil {
				return nil, err
			}
			cur, err := a.View.CurrentIn(ctx, r.loc, in.prefs(ctx, a.Deps))
			if err != nil {
				return nil, err
			}
			out := &CurrentOut{Location: locationView(c, r.loc, a.defaultSlug(ctx)), Condition: cur.Condition, Description: cur.ConditionText,
				Conditions: map[weather.Metric]float64{}, Units: map[weather.Metric]string{}, Provenance: map[weather.Metric]string{},
				ObservedAt: cur.Time, Freshness: cur.Freshness, IsDay: cur.IsDay, Attribution: attributions(cur.Sources), Notes: r.notes}
			var primary string
			for i := range cur.Sources {
				if cur.Sources[i].Used {
					src := cur.Sources[i]
					out.Source, primary = &src, src.Provider
					break
				}
			}
			for m, v := range cur.Values {
				if len(only) > 0 && !slices.Contains(only, m) {
					continue
				}
				out.Conditions[m], out.Units[m] = v.Value, v.Unit
				if v.Provider != primary {
					out.Provenance[m] = v.Provider + "/" + string(v.Classification)
				}
			}
			switch cur.Freshness {
			case weather.Unavailable:
				out.Notes = append(out.Notes, "No current data has been collected for this location.")
			case weather.Stale:
				out.Notes = append(out.Notes, "The data is stale: newer data could not be collected.")
			}
			return out, nil
		})
	tool(a, "get_weather_forecast", "/weather/forecast", "Get the hourly or daily forecast of a location",
		"One provider's forecast, never mixed: the location's preferred source, else the first fallback with a usable forecast.", tag,
		func(ctx context.Context, c clients.Client, in *ForecastIn) (*ForecastOut, error) {
			r, err := a.resolve(ctx, c, in.Where)
			if err != nil {
				return nil, err
			}
			return a.forecast(ctx, c, r, in)
		})
	tool(a, "get_weather_summary", "/weather/summary", "Get a short overview: now, today, tomorrow, warnings and active rules",
		"The cheapest way to answer \"what's the weather like\".", tag,
		func(ctx context.Context, c clients.Client, in *struct {
			Where
			UnitsIn
		}) (*SummaryOut, error) {
			r, err := a.resolve(ctx, c, in.Where)
			if err != nil {
				return nil, err
			}
			return a.summary(ctx, c, r, in.prefs(ctx, a.Deps))
		})
	tool(a, "get_air_quality", "/weather/air", "Get air quality, pollen and UV index", "Pollen data covers Europe in season only.", tag,
		func(ctx context.Context, c clients.Client, in *AirIn) (*AirOut, error) {
			r, err := a.resolve(ctx, c, in.Where)
			if err != nil {
				return nil, err
			}
			only, err := metricsOf(in.Metrics, weather.ScopeAir)
			if err != nil {
				return nil, err
			}
			air, err := a.View.AirQuality(ctx, r.loc, in.Hours, only)
			if err != nil {
				return nil, err
			}
			out := &AirOut{Air: air, Notes: r.notes, Attribution: attributions(air.Considered)}
			if cur, err := a.View.CurrentIn(ctx, r.loc, weather.CanonicalUnits); err == nil {
				if uv, ok := cur.Values[weather.UVIndex]; ok {
					out.UVIndex = &uv.Value
				}
				out.Attribution = append(out.Attribution, attributions(cur.Sources)...)
			}
			if fc, err := a.View.Forecast(ctx, r.loc, wxview.ForecastOptions{Days: 1, Hours: 1, Metrics: []weather.Metric{weather.UVIndexMax}}); err == nil &&
				len(fc.Daily) > 0 {
				if v, ok := fc.Daily[0].Values[weather.UVIndexMax]; ok {
					out.UVIndexMax = &v
				}
			}
			if air.Source.Freshness == weather.Unavailable {
				out.Notes = append(out.Notes, "No air quality source has data for this location.")
			}
			slices.Sort(out.Attribution)
			out.Attribution = slices.Compact(out.Attribution)
			return out, nil
		})
	tool(a, "get_sun_times", "/weather/sun", "Get sunrise, sunset and daylight", "", tag,
		func(ctx context.Context, c clients.Client, in *SunIn) (*SunOut, error) {
			r, err := a.resolve(ctx, c, in.Where)
			if err != nil {
				return nil, err
			}
			l := r.loc
			date := in.Date
			if date == "" {
				date = weather.LocalDate(time.Now(), l.Zone())
			}
			days := max(in.Days, 1)
			start, err := parseTime(date, l.Zone())
			if err != nil {
				return nil, err
			}
			out := &SunOut{Location: locationView(c, l, a.defaultSlug(ctx)), Days: []weather.SunTimes{}}
			for i := range days {
				st, err := weather.Sun(start.AddDate(0, 0, i).Format(weather.DateLayout), l.Latitude, l.Longitude, l.Zone())
				if err != nil {
					return nil, err
				}
				out.Days = append(out.Days, st)
			}
			return out, nil
		})
}

func (a *api) forecast(ctx context.Context, c clients.Client, r resolved, in *ForecastIn) (*ForecastOut, error) {
	l := r.loc
	now := time.Now()
	from := now
	var err error
	if in.From != "" {
		if from, err = parseTime(in.From, l.Zone()); err != nil {
			return nil, err
		}
	}
	res := in.Resolution
	var to time.Time
	if in.To != "" {
		if to, err = parseTime(in.To, l.Zone()); err != nil {
			return nil, err
		}
		if len(in.To) == len(weather.DateLayout) {
			to = to.AddDate(0, 0, 1) // a date ends at its end
		}
	}
	if res == "" {
		res = "hourly"
		if !to.IsZero() && to.Sub(from) > 48*time.Hour {
			res = "daily"
		}
	}
	if to.IsZero() {
		to = from.Add(24 * time.Hour)
		if res == "daily" {
			to = from.AddDate(0, 0, 7)
		}
	}
	if !to.After(from) {
		return nil, apperr.New(apperr.CodeInvalid, "to must be after from")
	}
	metrics, err := metricsOf(in.Metrics, weather.ScopePoint, weather.ScopeDaily)
	if err != nil {
		return nil, err
	}
	if len(metrics) == 0 {
		metrics = append(slices.Clone(defaultHourly), defaultDaily...)
	}
	hours := int(math.Ceil(to.Sub(now).Hours()))
	fc, err := a.View.Forecast(ctx, l, wxview.ForecastOptions{Provider: in.Provider, Hours: max(hours, 1), Days: 16, Metrics: metrics,
		Units: in.prefs(ctx, a.Deps)})
	if err != nil {
		return nil, err
	}
	out := &ForecastOut{Location: locationView(c, l, a.defaultSlug(ctx)), Source: fc.Source, IssuedAt: fc.IssuedAt, RetrievedAt: fc.RetrievedAt,
		Fallback: fc.Fallback, Units: fc.Units, Supplements: fc.Supplements, Attribution: attributions(fc.Considered), Notes: r.notes}
	if res != "daily" {
		out.Hourly = []wxview.Point{}
		for _, p := range fc.Hourly {
			if p.Time.After(from) && !p.Time.After(to) {
				out.Hourly = append(out.Hourly, p)
			}
		}
		const maxHours = 168
		if len(out.Hourly) > maxHours {
			out.Hourly = out.Hourly[:maxHours]
			out.Notes = append(out.Notes, fmt.Sprintf("Cut to %d hours: ask for daily resolution or a shorter range.", maxHours))
		}
	}
	if res != "hourly" {
		out.Daily = []wxview.Day{}
		first, last := weather.LocalDate(from, l.Zone()), weather.LocalDate(to.Add(-time.Second), l.Zone())
		for _, d := range fc.Daily {
			if d.Date >= first && d.Date <= last {
				out.Daily = append(out.Daily, d)
			}
		}
	}
	switch {
	case fc.Source.Freshness == weather.Unavailable:
		out.Notes = append(out.Notes, "No usable forecast has been collected for this location.")
	case fc.Source.Freshness == weather.Stale:
		out.Notes = append(out.Notes, "The forecast is stale: newer forecasts could not be collected.")
	}
	if fc.Fallback {
		out.Notes = append(out.Notes, "The preferred source had no usable forecast; "+fc.Source.Provider+" answered.")
	}
	if len(fc.Hourly) > 0 && fc.Hourly[len(fc.Hourly)-1].Time.Before(to) && res != "daily" {
		out.Notes = append(out.Notes, "The forecast ends before the end of the requested range.")
	}
	return out, nil
}

func ptrIf(v map[weather.Metric]wxview.MetricValue, m weather.Metric) *float64 {
	if x, ok := v[m]; ok {
		return &x.Value
	}
	return nil
}

func (a *api) summary(ctx context.Context, c clients.Client, r resolved, units weather.UnitPrefs) (*SummaryOut, error) {
	l := r.loc
	out := &SummaryOut{Location: locationView(c, l, a.defaultSlug(ctx)), Alerts: []AlertBrief{}, ActiveRules: []string{}, Units: map[weather.Metric]string{},
		Notes: r.notes}
	var parts []string
	cur, err := a.View.CurrentIn(ctx, l, units)
	if err != nil {
		return nil, err
	}
	out.Attribution = attributions(cur.Sources)
	for _, m := range []weather.Metric{weather.Temperature, weather.WindSpeed, weather.Precipitation} {
		out.Units[m] = weather.Symbol(units.For(weather.MustInfo(m).Quantity))
	}
	if cur.Freshness != weather.Unavailable && cur.Freshness != weather.Expired {
		b := &CurrentBrief{Condition: cur.Condition, Temperature: ptrIf(cur.Values, weather.Temperature), Apparent: ptrIf(cur.Values, weather.ApparentTemperature),
			WindSpeed: ptrIf(cur.Values, weather.WindSpeed), Freshness: cur.Freshness}
		for _, s := range cur.Sources {
			if s.Used {
				b.Source = s.Provider
				break
			}
		}
		out.Now = b
		s := "Now"
		if cur.Condition != "" && cur.Condition != weather.ConditionUnknown {
			s += " " + strings.ToLower(cur.Condition.Label())
		}
		if b.Temperature != nil {
			s += fmt.Sprintf(", %g%s", *b.Temperature, out.Units[weather.Temperature])
		}
		if b.WindSpeed != nil {
			s += fmt.Sprintf(", wind %g %s", *b.WindSpeed, out.Units[weather.WindSpeed])
		}
		if cur.Freshness == weather.Stale {
			s += " (stale)"
		}
		parts = append(parts, s+".")
	} else {
		parts = append(parts, "No current conditions.")
	}
	fc, err := a.View.Forecast(ctx, l, wxview.ForecastOptions{Hours: 24, Days: 2, Units: units,
		Metrics: []weather.Metric{weather.Precipitation, weather.TemperatureMin, weather.TemperatureMax, weather.PrecipitationSum,
			weather.PrecipitationProbabilityMax, weather.WindGustMax}})
	if err != nil {
		return nil, err
	}
	out.Attribution = append(out.Attribution, attributions(fc.Considered)...)
	maps := fc.Units
	for m, u := range maps {
		out.Units[m] = u
	}
	day := func(label string, d wxview.Day) string {
		s := label
		if d.Condition != "" {
			s += " " + strings.ToLower(d.Condition.Label())
		}
		lo, okl := d.Values[weather.TemperatureMin]
		hi, okh := d.Values[weather.TemperatureMax]
		if okl && okh {
			s += fmt.Sprintf(", %g to %g%s", lo, hi, maps[weather.TemperatureMax])
		}
		if p, ok := d.Values[weather.PrecipitationSum]; ok && p > 0 {
			s += fmt.Sprintf(", %g %s precipitation", p, maps[weather.PrecipitationSum])
		}
		if p, ok := d.Values[weather.PrecipitationProbabilityMax]; ok {
			s += fmt.Sprintf(" (chance up to %g%%)", p)
		}
		return s + "."
	}
	if len(fc.Daily) > 0 {
		d := fc.Daily[0]
		out.Today = &d
		parts = append(parts, day("Today", d))
	}
	if len(fc.Daily) > 1 {
		d := fc.Daily[1]
		out.Tomorrow = &d
		parts = append(parts, day("Tomorrow", d))
	}
	for _, p := range fc.Hourly {
		if v, ok := p.Values[weather.Precipitation]; ok && weather.ToCanonical(weather.QPrecipitation, units.Precipitation, v) >= 0.1 {
			start := p.Time.Add(-time.Duration(p.IntervalSeconds) * time.Second)
			out.NextRain = &start
			parts = append(parts, "Precipitation expected from "+start.In(l.Zone()).Format("15:04")+".")
			break
		}
	}
	if len(fc.Hourly) > 0 && out.NextRain == nil {
		parts = append(parts, "No precipitation expected in the next 24 hours.")
	}
	if a.Alerts != nil {
		list, err := a.Alerts.List(ctx, alerts.Filter{LocationIDs: []string{l.ID}, InForce: true})
		if err != nil {
			return nil, err
		}
		for _, x := range list {
			out.Alerts = append(out.Alerts, AlertBrief{ID: x.ID, Event: x.Event, Severity: x.Severity, Status: x.Status, Onset: x.Onset,
				Expires: x.Expires, Authority: x.Authority})
			if x.Attribution != "" {
				out.Attribution = append(out.Attribution, x.Attribution)
			}
		}
		if len(list) > 0 {
			parts = append(parts, fmt.Sprintf("%d official warning(s) in force (get_weather_alerts).", len(list)))
		}
	}
	if a.Rules != nil {
		states, err := a.Rules.States(ctx, "", l.ID)
		if err != nil {
			return nil, err
		}
		for _, s := range states {
			if s.State == rules.StateActive {
				out.ActiveRules = append(out.ActiveRules, s.Rule)
			}
		}
	}
	slices.Sort(out.Attribution)
	out.Attribution = slices.Compact(out.Attribution)
	out.Text = strings.Join(parts, " ")
	return out, nil
}
