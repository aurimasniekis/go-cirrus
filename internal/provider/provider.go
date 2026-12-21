// Package provider defines weather provider adapters: what each declares
// about itself (capabilities, coverage, attribution, limits) and the narrow
// interfaces a client implements for each capability it supports. Adding a
// provider means adding an adapter here; collection, aggregation, rules, MCP
// and the web app read only these interfaces.
package provider

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/aurimasniekis/go-cirrus/internal/fetch"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
)

// Capability is a category of data a provider supplies.
type Capability string

// Capabilities.
const (
	CurrentObservation     Capability = "current_observation"
	CurrentModeled         Capability = "current_modeled"
	HourlyForecast         Capability = "hourly_forecast"
	DailyForecast          Capability = "daily_forecast"
	MinuteForecast         Capability = "minute_forecast"
	PrecipitationNowcast   Capability = "precipitation_nowcast"
	HistoricalObservations Capability = "historical_observations"
	HistoricalModeled      Capability = "historical_modeled"
	HistoricalForecasts    Capability = "historical_forecasts"
	WeatherAlerts          Capability = "weather_alerts"
	AirQuality             Capability = "air_quality"
	Pollen                 Capability = "pollen"
	UVIndex                Capability = "uv_index"
	ClimateNormals         Capability = "climate_normals"
	WeatherStations        Capability = "weather_stations"
	LocationSearch         Capability = "location_search"
	ReverseGeocoding       Capability = "reverse_geocoding"
	// NearbyReadings are the latest readings of a provider's sensors near
	// locations (road weather stations, river gauges): extra local
	// numbers, never a location's own conditions.
	NearbyReadings Capability = "nearby_readings"
)

// Collected are the capabilities Cirrus collects on a schedule, in the order
// a collection round runs them.
//
//nolint:gochecknoglobals // read-only list
var Collected = []Capability{CurrentObservation, CurrentModeled, HourlyForecast, DailyForecast, AirQuality, Pollen, WeatherAlerts}

// Mode says how a provider supplies a capability.
type Mode string

// Modes.
const (
	// Native: the provider supplies it directly.
	Native Mode = "native"
	// DerivedMode: Cirrus computes it from what the provider supplies
	// (daily forecasts from hourly ones).
	DerivedMode Mode = "derived"
	// Separate: a separate service of the provider supplies it.
	Separate Mode = "separate"
)

// CapabilitySpec is one capability as an adapter declares it.
type CapabilitySpec struct {
	Capability     Capability             `json:"capability"`
	Mode           Mode                   `json:"mode" enum:"native,derived,separate"`
	Classification weather.Classification `json:"classification,omitempty"`
	Notes          string                 `json:"notes,omitempty"`
	// Interval is how often Cirrus collects it by default.
	Interval time.Duration `json:"-"`
	// FreshFor is how long collected data counts as fresh; StaleFor how
	// long as stale before it is expired.
	FreshFor time.Duration `json:"-"`
	StaleFor time.Duration `json:"-"`
	// Regional is set when only some areas are covered (pollen in Europe).
	Regional string `json:"regional,omitempty"`
}

// Credentials says whether a provider needs an API key.
type Credentials string

// Credential needs.
const (
	CredentialsNone     Credentials = "none"
	CredentialsOptional Credentials = "optional"
	CredentialsRequired Credentials = "required"
)

// Info describes an adapter.
type Info struct {
	Type        string `json:"type"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Website     string `json:"website"`
	DocsURL     string `json:"docs_url"`
	TermsURL    string `json:"terms_url"`
	// Attribution is the text to show wherever the provider's data appears.
	Attribution string `json:"attribution"`
	License     string `json:"license"`
	LicenseURL  string `json:"license_url,omitempty"`
	// Notice is text the provider's terms require next to its data (such as
	// MeteoAlarm's disclaimer), shown with warnings in the UI and tools.
	Notice string `json:"notice,omitempty"`
	// Coverage describes where the provider has data.
	Coverage     string           `json:"coverage"`
	Credentials  Credentials      `json:"credentials" enum:"none,optional,required"`
	Capabilities []CapabilitySpec `json:"capabilities"`
	// Limits are the default request limits, from the provider's terms.
	Limits fetch.Limits `json:"-"`
	// Usage summarizes the terms that matter: quotas, caching, storage.
	Usage string `json:"usage"`
	// Models lists selectable weather models; empty when there is no choice.
	Models []string `json:"models,omitempty"`
	// DefaultEndpoint is the API base URL; an instance may override it.
	DefaultEndpoint string `json:"default_endpoint"`
	// Covers reports whether a point is in the provider's area; nil: worldwide.
	Covers func(lat, lon float64, country string) bool `json:"-"`
	// TermsAcceptance means a person must accept the provider's terms
	// before an instance is used (Cirrus records who and when).
	TermsAcceptance bool `json:"terms_acceptance"`
	// Recommended ranks the adapter among those covering a location for a
	// capability (higher first), so national services win where they exist.
	Rank map[Capability]int `json:"-"`
}

// Spec returns the declaration of a capability.
func (i Info) Spec(c Capability) (CapabilitySpec, bool) {
	for _, s := range i.Capabilities {
		if s.Capability == c {
			return s, true
		}
	}
	return CapabilitySpec{}, false
}

// Has reports whether the adapter declares a capability.
func (i Info) Has(c Capability) bool {
	_, ok := i.Spec(c)
	return ok
}

// CoversPoint reports whether the adapter has data for a point.
func (i Info) CoversPoint(lat, lon float64, country string) bool {
	return i.Covers == nil || i.Covers(lat, lon, country)
}

// Config is an instance's adjustable configuration.
type Config struct {
	// Endpoint replaces the API base URL (a self-hosted or commercial
	// endpoint).
	Endpoint string `json:"endpoint,omitempty" maxLength:"500" doc:"API base URL; empty: the provider's public endpoint"`
	// AirQualityEndpoint replaces the air quality API base URL.
	AirQualityEndpoint string `json:"air_quality_endpoint,omitempty" maxLength:"500"`
	Model              string `json:"model,omitempty" maxLength:"100" doc:"Weather model, for providers that offer several"`
	// Countries limit a warnings provider to these ISO country codes.
	Countries []string `json:"countries,omitempty" doc:"Warning feeds to read (ISO 3166-1 alpha-2); empty: those of configured locations"`
	Language  string   `json:"language,omitempty" maxLength:"10" doc:"Preferred language of warning texts, such as en or lt"`
	// TimeoutSeconds bounds each request.
	TimeoutSeconds int `json:"timeout_seconds,omitempty" minimum:"0" maximum:"120"`
	// RatePerMinute caps requests; 0 uses the provider's default.
	RatePerMinute float64 `json:"rate_per_minute,omitempty" minimum:"0" maximum:"6000"`
	// Intervals override collection intervals, in minutes, by capability.
	Intervals map[Capability]int `json:"intervals,omitempty" doc:"Collection interval in minutes by capability"`
	// Capabilities limits what is collected from this instance; empty: all.
	Capabilities []Capability `json:"capabilities,omitempty" doc:"Capabilities to use; empty: all the provider supports"`
}

// Deps are what an adapter's client needs.
type Deps struct {
	// ID is the instance's ID: the fetch client's rate-limit key.
	ID     string
	Fetch  *fetch.Client
	Config Config
	// APIKey is the instance's decrypted credential, "" if none.
	APIKey string
	// Info is the adapter's description.
	Info Info
}

// Limits returns the request limits of an instance.
func (d Deps) Limits() fetch.Limits {
	l := d.Info.Limits
	if d.Config.RatePerMinute > 0 {
		l.PerSecond = d.Config.RatePerMinute / 60
		if l.Burst < 1 {
			l.Burst = 1
		}
	}
	return l
}

// Timeout returns the request timeout of an instance.
func (d Deps) Timeout() time.Duration {
	if d.Config.TimeoutSeconds > 0 {
		return time.Duration(d.Config.TimeoutSeconds) * time.Second
	}
	return 20 * time.Second
}

// Endpoint returns the base URL of an instance.
func (d Deps) Endpoint() string {
	if d.Config.Endpoint != "" {
		return d.Config.Endpoint
	}
	return d.Info.DefaultEndpoint
}

// Adapter is a provider type.
type Adapter interface {
	Info() Info
	// Open returns a client for an instance.
	Open(d Deps) (Client, error)
}

// Client is an open provider instance. It implements the readers of the
// capabilities it supports.
type Client interface {
	// Check makes one cheap request to show the configuration works.
	Check(ctx context.Context) error
}

// CurrentReader reports conditions now: an observation or a model estimate.
type CurrentReader interface {
	Current(ctx context.Context, t weather.Target) (weather.Observation, error)
}

// RecentReader is implemented by clients whose latest-conditions request
// returns several recent observations (Meteo.lt returns 24 hours): the
// collector stores them all, so short outages leave no gaps.
type RecentReader interface {
	Recent(ctx context.Context, t weather.Target) ([]weather.Observation, error)
}

// ForecastReader reports hourly and daily forecasts.
type ForecastReader interface {
	Forecast(ctx context.Context, t weather.Target) (weather.ForecastSet, error)
}

// ObservationReader reports a station's measurements in a period.
type ObservationReader interface {
	Observations(ctx context.Context, t weather.Target, from, to time.Time) ([]weather.Observation, error)
	// ObservationHistory is how far back observations can be asked for.
	ObservationHistory() time.Duration
}

// HistoryReader reports modeled conditions (reanalysis) in a period.
type HistoryReader interface {
	History(ctx context.Context, t weather.Target, from, to time.Time) ([]weather.Observation, error)
}

// AirQualityReader reports air quality and pollen.
type AirQualityReader interface {
	AirQuality(ctx context.Context, t weather.Target) (weather.AirQuality, error)
}

// AlertReader reports the official warnings in force for a country.
type AlertReader interface {
	Alerts(ctx context.Context, country string) ([]weather.Alert, error)
}

// StationLister lists a provider's stations.
type StationLister interface {
	Stations(ctx context.Context) ([]weather.Station, error)
}

// PlaceLister lists a provider's own forecast places (Meteo.lt), which
// targets must name.
type PlaceLister interface {
	Places(ctx context.Context) ([]weather.Place, error)
}

// PlaceSearcher searches places by name.
type PlaceSearcher interface {
	Search(ctx context.Context, query string, limit int) ([]weather.Place, error)
}

// RegionLister lists warning areas of a country and can locate a point.
type RegionLister interface {
	Regions(ctx context.Context, country string) ([]Region, error)
}

// RegionLocator is implemented by clients that can tell which of their
// warning areas contain a point without a request (embedded geometry).
type RegionLocator interface {
	Locate(lat, lon float64) []Region
}

// SensorLister lists the sensors whose readings Cirrus shows near
// locations.
type SensorLister interface {
	Sensors(ctx context.Context) ([]weather.Sensor, error)
}

// ReadingReader reports the latest readings of sensors: those of the list,
// which are near some location. A provider whose one request answers for
// every sensor may return them all; Cirrus keeps those it knows.
type ReadingReader interface {
	Readings(ctx context.Context, sensors []weather.Sensor) ([]weather.Reading, error)
}

// Region is a provider's warning area.
type Region struct {
	// Type is the kind of code ("EMMA_ID", "NUTS3", "FIPS", ...); empty
	// means the provider's primary kind.
	Type    string `json:"type,omitempty"`
	Code    string `json:"code"`
	Name    string `json:"name"`
	Country string `json:"country"`
}

// PrimaryRegionType is the code type of a provider's own warning areas;
// bindings store its codes bare.
const PrimaryRegionType = "EMMA_ID"

// RegionKey writes a warning area as one string: the bare code for the
// primary type and "TYPE:code" for any other, so codes of different types
// never meet (a NUTS3 code is not an EMMA_ID). Bindings store only the
// primary form; the others are matched through RegionAliaser.
func RegionKey(typ, code string) string {
	if typ == "" || typ == PrimaryRegionType {
		return code
	}
	return typ + ":" + code
}

// RegionAliaser is implemented by clients whose warning areas are also known
// by codes of other types (NUTS2, NUTS3, FIPS). Bindings store only the
// primary code; warnings are matched against it and its aliases.
type RegionAliaser interface {
	// RegionAliases returns the RegionKeys other than code itself by which
	// the area with the primary code is known (none if it is unknown).
	RegionAliases(code string) []string
}

// Key is the region's RegionKey.
func (r Region) Key() string { return RegionKey(r.Type, r.Code) }

// Registry holds the adapters.
type Registry struct {
	adapters map[string]Adapter
}

// NewRegistry returns a registry of adapters.
func NewRegistry(as ...Adapter) *Registry {
	r := &Registry{adapters: map[string]Adapter{}}
	for _, a := range as {
		t := a.Info().Type
		if _, dup := r.adapters[t]; dup {
			panic(fmt.Sprintf("provider: type %q registered twice", t))
		}
		r.adapters[t] = a
	}
	return r
}

// Get returns an adapter by type.
func (r *Registry) Get(typ string) (Adapter, bool) {
	a, ok := r.adapters[typ]
	return a, ok
}

// Infos lists every adapter's description, by name.
func (r *Registry) Infos() []Info {
	out := make([]Info, 0, len(r.adapters))
	for _, a := range r.adapters {
		out = append(out, a.Info())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Supports reports whether a client implements a capability's reader.
func Supports(c Client, cap Capability) bool {
	switch cap {
	case CurrentObservation, CurrentModeled:
		_, ok := c.(CurrentReader)
		return ok
	case HourlyForecast, DailyForecast:
		_, ok := c.(ForecastReader)
		return ok
	case HistoricalObservations:
		_, ok := c.(ObservationReader)
		return ok
	case HistoricalModeled:
		_, ok := c.(HistoryReader)
		return ok
	case AirQuality, Pollen:
		_, ok := c.(AirQualityReader)
		return ok
	case UVIndex: // in air quality data or in the forecast
		_, aq := c.(AirQualityReader)
		_, fc := c.(ForecastReader)
		return aq || fc
	case WeatherAlerts:
		_, ok := c.(AlertReader)
		return ok
	case WeatherStations:
		_, ok := c.(StationLister)
		return ok
	case LocationSearch:
		_, ok := c.(PlaceSearcher)
		return ok
	case NearbyReadings:
		_, list := c.(SensorLister)
		_, read := c.(ReadingReader)
		return list && read
	}
	return false
}

// Enabled reports whether an instance uses a capability: the adapter
// declares it and the configuration does not leave it out.
func Enabled(info Info, cfg Config, cap Capability) bool {
	return info.Has(cap) && (len(cfg.Capabilities) == 0 || slices.Contains(cfg.Capabilities, cap))
}

// Interval is how often an instance collects a capability.
func Interval(info Info, cfg Config, cap Capability) time.Duration {
	if m, ok := cfg.Intervals[cap]; ok && m > 0 {
		return time.Duration(m) * time.Minute
	}
	if s, ok := info.Spec(cap); ok && s.Interval > 0 {
		return s.Interval
	}
	return time.Hour
}
