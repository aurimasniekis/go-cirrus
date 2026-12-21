// Package weather is Cirrus's normalized weather model: metrics and their
// canonical units, data classifications, condition taxonomy, unit conversion
// and the value types every provider produces and every reader consumes.
//
// A measurement that is not known is absent, never zero: Values is a map in
// which a missing key means "unknown" and a present 0 means zero.
package weather

import (
	"fmt"
	"slices"
)

// Metric names one measured or predicted quantity, such as temperature.
// The same name is the database column, the JSON key and the rule metric.
type Metric string

// Quantity is the physical dimension of a metric; it decides the canonical
// unit and the presentation units it can be converted to.
type Quantity string

// Quantities.
const (
	QTemperature   Quantity = "temperature"   // °C
	QSpeed         Quantity = "speed"         // m/s
	QDirection     Quantity = "direction"     // degrees, meteorological (from)
	QPrecipitation Quantity = "precipitation" // mm of water
	QSnow          Quantity = "snow"          // cm of snow
	QPressure      Quantity = "pressure"      // hPa
	QDistance      Quantity = "distance"      // m
	QPercent       Quantity = "percent"       // %
	QIndex         Quantity = "index"         // dimensionless index (UV, AQI)
	QConcentration Quantity = "concentration" // µg/m³
	QPollen        Quantity = "pollen"        // grains/m³
	QDuration      Quantity = "duration"      // seconds
	QIrradiance    Quantity = "irradiance"    // W/m²
	QBoolean       Quantity = "boolean"       // 0 or 1
	QLevel         Quantity = "level"         // cm (a water level against its gauge's zero)
	QRatio         Quantity = "ratio"         // dimensionless 0 to 1 (road friction)
)

// Kind says how values of a metric combine over time.
type Kind string

// Kinds.
const (
	// Instant values hold at a moment (temperature at 12:00).
	Instant Kind = "instant"
	// Accumulation values are totals over the point's interval (mm of rain
	// in the hour ending at valid time); they sum over adjacent intervals.
	Accumulation Kind = "accumulation"
	// Probability values are chances of an event in the interval; they
	// never sum or average into a calibrated probability.
	Probability Kind = "probability"
	// Extreme values are maxima or minima over the interval (gusts, daily
	// maximum temperature).
	Extreme Kind = "extreme"
	// Angle values are directions; they average as vectors, not numbers.
	Angle Kind = "angle"
)

// Scope says where a metric appears.
type Scope string

// Scopes.
const (
	ScopePoint Scope = "point" // observations and hourly forecasts
	ScopeDaily Scope = "daily" // daily forecasts and summaries
	ScopeAir   Scope = "air"   // air quality and pollen
	// ScopeSensor metrics are readings of sensors near a location (a road
	// weather station, a river gauge): extra local numbers, never a
	// location's own conditions. Sensors also report point metrics.
	ScopeSensor Scope = "sensor"
)

// MetricInfo describes a metric.
type MetricInfo struct {
	Key      Metric   `json:"key"`
	Name     string   `json:"name"`
	Quantity Quantity `json:"quantity"`
	Kind     Kind     `json:"kind"`
	Scope    Scope    `json:"scope"`
	// Higher is the direction a "max" aggregation means for an extreme
	// (true for gusts and maxima, false for minima).
	Higher bool `json:"-"`
}

// Point metrics: observations, current conditions and hourly forecasts.
const (
	Temperature              Metric = "temperature"
	ApparentTemperature      Metric = "apparent_temperature"
	DewPoint                 Metric = "dew_point"
	Humidity                 Metric = "humidity"
	PressureMSL              Metric = "pressure_msl"
	SurfacePressure          Metric = "surface_pressure"
	CloudCover               Metric = "cloud_cover"
	Visibility               Metric = "visibility"
	WindSpeed                Metric = "wind_speed"
	WindGust                 Metric = "wind_gust"
	WindDirection            Metric = "wind_direction"
	Precipitation            Metric = "precipitation"
	Rain                     Metric = "rain"
	Snowfall                 Metric = "snowfall"
	SnowDepth                Metric = "snow_depth"
	PrecipitationProbability Metric = "precipitation_probability"
	ThunderProbability       Metric = "thunder_probability"
	UVIndex                  Metric = "uv_index"
	SunshineDuration         Metric = "sunshine_duration"
	SolarRadiation           Metric = "solar_radiation"
	IsDay                    Metric = "is_day"
)

// Daily metrics: daily forecasts and daily summaries of observations.
const (
	TemperatureMin              Metric = "temperature_min"
	TemperatureMax              Metric = "temperature_max"
	TemperatureMean             Metric = "temperature_mean"
	ApparentTemperatureMin      Metric = "apparent_temperature_min"
	ApparentTemperatureMax      Metric = "apparent_temperature_max"
	PrecipitationSum            Metric = "precipitation_sum"
	RainSum                     Metric = "rain_sum"
	SnowfallSum                 Metric = "snowfall_sum"
	PrecipitationHours          Metric = "precipitation_hours"
	PrecipitationProbabilityMax Metric = "precipitation_probability_max"
	WindSpeedMax                Metric = "wind_speed_max"
	WindGustMax                 Metric = "wind_gust_max"
	WindDirectionDominant       Metric = "wind_direction_dominant"
	UVIndexMax                  Metric = "uv_index_max"
	SunshineDurationSum         Metric = "sunshine_duration_sum"
	DaylightDuration            Metric = "daylight_duration"
	HumidityMean                Metric = "humidity_mean"
	PressureMean                Metric = "pressure_mean"
)

// Air quality and pollen metrics.
const (
	EuropeanAQI     Metric = "european_aqi"
	USAQI           Metric = "us_aqi"
	PM25            Metric = "pm2_5"
	PM10            Metric = "pm10"
	NitrogenDioxide Metric = "nitrogen_dioxide"
	Ozone           Metric = "ozone"
	SulphurDioxide  Metric = "sulphur_dioxide"
	CarbonMonoxide  Metric = "carbon_monoxide"
	AlderPollen     Metric = "alder_pollen"
	BirchPollen     Metric = "birch_pollen"
	GrassPollen     Metric = "grass_pollen"
	MugwortPollen   Metric = "mugwort_pollen"
	OlivePollen     Metric = "olive_pollen"
	RagweedPollen   Metric = "ragweed_pollen"
)

// Sensor metrics: readings of road weather stations and river gauges.
const (
	RoadSurfaceTemperature Metric = "road_surface_temperature"
	RoadFreezingPoint      Metric = "road_freezing_point"
	RoadFriction           Metric = "road_friction"
	WaterLevel             Metric = "water_level"
	WaterTemperature       Metric = "water_temperature"
)

//nolint:gochecknoglobals // read-only registry
var registry = []MetricInfo{
	{Temperature, "Temperature", QTemperature, Instant, ScopePoint, false},
	{ApparentTemperature, "Feels like", QTemperature, Instant, ScopePoint, false},
	{DewPoint, "Dew point", QTemperature, Instant, ScopePoint, false},
	{Humidity, "Humidity", QPercent, Instant, ScopePoint, false},
	{PressureMSL, "Pressure (sea level)", QPressure, Instant, ScopePoint, false},
	{SurfacePressure, "Surface pressure", QPressure, Instant, ScopePoint, false},
	{CloudCover, "Cloud cover", QPercent, Instant, ScopePoint, false},
	{Visibility, "Visibility", QDistance, Instant, ScopePoint, false},
	{WindSpeed, "Wind speed", QSpeed, Instant, ScopePoint, false},
	{WindGust, "Wind gusts", QSpeed, Extreme, ScopePoint, true},
	{WindDirection, "Wind direction", QDirection, Angle, ScopePoint, false},
	{Precipitation, "Precipitation", QPrecipitation, Accumulation, ScopePoint, false},
	{Rain, "Rain", QPrecipitation, Accumulation, ScopePoint, false},
	{Snowfall, "Snowfall", QSnow, Accumulation, ScopePoint, false},
	{SnowDepth, "Snow depth", QSnow, Instant, ScopePoint, false},
	{PrecipitationProbability, "Precipitation probability", QPercent, Probability, ScopePoint, false},
	{ThunderProbability, "Thunderstorm probability", QPercent, Probability, ScopePoint, false},
	{UVIndex, "UV index", QIndex, Instant, ScopePoint, false},
	{SunshineDuration, "Sunshine", QDuration, Accumulation, ScopePoint, false},
	{SolarRadiation, "Solar radiation", QIrradiance, Instant, ScopePoint, false},
	{IsDay, "Daylight", QBoolean, Instant, ScopePoint, false},

	{TemperatureMin, "Minimum temperature", QTemperature, Extreme, ScopeDaily, false},
	{TemperatureMax, "Maximum temperature", QTemperature, Extreme, ScopeDaily, true},
	{TemperatureMean, "Mean temperature", QTemperature, Instant, ScopeDaily, false},
	{ApparentTemperatureMin, "Minimum feels like", QTemperature, Extreme, ScopeDaily, false},
	{ApparentTemperatureMax, "Maximum feels like", QTemperature, Extreme, ScopeDaily, true},
	{PrecipitationSum, "Precipitation total", QPrecipitation, Accumulation, ScopeDaily, false},
	{RainSum, "Rain total", QPrecipitation, Accumulation, ScopeDaily, false},
	{SnowfallSum, "Snowfall total", QSnow, Accumulation, ScopeDaily, false},
	{PrecipitationHours, "Hours with precipitation", QDuration, Accumulation, ScopeDaily, false},
	{PrecipitationProbabilityMax, "Max precipitation probability", QPercent, Probability, ScopeDaily, true},
	{WindSpeedMax, "Max wind speed", QSpeed, Extreme, ScopeDaily, true},
	{WindGustMax, "Max wind gusts", QSpeed, Extreme, ScopeDaily, true},
	{WindDirectionDominant, "Dominant wind direction", QDirection, Angle, ScopeDaily, false},
	{UVIndexMax, "Max UV index", QIndex, Extreme, ScopeDaily, true},
	{SunshineDurationSum, "Sunshine total", QDuration, Accumulation, ScopeDaily, false},
	{DaylightDuration, "Daylight", QDuration, Instant, ScopeDaily, false},
	{HumidityMean, "Mean humidity", QPercent, Instant, ScopeDaily, false},
	{PressureMean, "Mean pressure", QPressure, Instant, ScopeDaily, false},

	{EuropeanAQI, "European AQI", QIndex, Instant, ScopeAir, false},
	{USAQI, "US AQI", QIndex, Instant, ScopeAir, false},
	{PM25, "PM2.5", QConcentration, Instant, ScopeAir, false},
	{PM10, "PM10", QConcentration, Instant, ScopeAir, false},
	{NitrogenDioxide, "Nitrogen dioxide", QConcentration, Instant, ScopeAir, false},
	{Ozone, "Ozone", QConcentration, Instant, ScopeAir, false},
	{SulphurDioxide, "Sulphur dioxide", QConcentration, Instant, ScopeAir, false},
	{CarbonMonoxide, "Carbon monoxide", QConcentration, Instant, ScopeAir, false},
	{AlderPollen, "Alder pollen", QPollen, Instant, ScopeAir, false},
	{BirchPollen, "Birch pollen", QPollen, Instant, ScopeAir, false},
	{GrassPollen, "Grass pollen", QPollen, Instant, ScopeAir, false},
	{MugwortPollen, "Mugwort pollen", QPollen, Instant, ScopeAir, false},
	{OlivePollen, "Olive pollen", QPollen, Instant, ScopeAir, false},
	{RagweedPollen, "Ragweed pollen", QPollen, Instant, ScopeAir, false},

	{RoadSurfaceTemperature, "Road surface temperature", QTemperature, Instant, ScopeSensor, false},
	{RoadFreezingPoint, "Road freezing point", QTemperature, Instant, ScopeSensor, false},
	{RoadFriction, "Road friction", QRatio, Instant, ScopeSensor, false},
	{WaterLevel, "Water level", QLevel, Instant, ScopeSensor, false},
	{WaterTemperature, "Water temperature", QTemperature, Instant, ScopeSensor, false},
}

//nolint:gochecknoglobals // built once from registry
var byKey = func() map[Metric]MetricInfo {
	m := make(map[Metric]MetricInfo, len(registry))
	for _, r := range registry {
		m[r.Key] = r
	}
	return m
}()

// Info returns the description of a metric.
func Info(m Metric) (MetricInfo, bool) {
	i, ok := byKey[m]
	return i, ok
}

// MustInfo is Info for metrics known at compile time.
func MustInfo(m Metric) MetricInfo {
	i, ok := byKey[m]
	if !ok {
		panic(fmt.Sprintf("weather: unknown metric %q", m))
	}
	return i
}

// Metrics returns every metric of a scope, in registry order.
func Metrics(s Scope) []Metric {
	var out []Metric
	for _, r := range registry {
		if r.Scope == s {
			out = append(out, r.Key)
		}
	}
	return out
}

// All returns the whole registry.
func All() []MetricInfo { return slices.Clone(registry) }

// Known reports whether m is a metric of scope s.
func Known(m Metric, s Scope) bool {
	i, ok := byKey[m]
	return ok && i.Scope == s
}

// Values holds measurements by metric. A missing key is unknown; zero is a
// real value. Values are in canonical units.
type Values map[Metric]float64

// Get returns a value and whether it is known.
func (v Values) Get(m Metric) (float64, bool) {
	x, ok := v[m]
	return x, ok
}

// Ptr returns a value as a pointer, nil when unknown (for database columns).
func (v Values) Ptr(m Metric) *float64 {
	x, ok := v[m]
	if !ok {
		return nil
	}
	return &x
}

// Set stores a value when p is not nil.
func (v Values) Set(m Metric, p *float64) {
	if p != nil {
		v[m] = *p
	}
}

// Clone copies v.
func (v Values) Clone() Values {
	out := make(Values, len(v))
	for k, x := range v {
		out[k] = x
	}
	return out
}

// Only returns the values of the listed metrics (all when empty).
func (v Values) Only(ms []Metric) Values {
	if len(ms) == 0 {
		return v
	}
	out := Values{}
	for _, m := range ms {
		if x, ok := v[m]; ok {
			out[m] = x
		}
	}
	return out
}

// Equal reports whether two value sets hold the same values to a precision
// of 1e-6 (stored values are rounded on input).
func (v Values) Equal(o Values) bool {
	if len(v) != len(o) {
		return false
	}
	for k, x := range v {
		y, ok := o[k]
		if !ok || x-y > 1e-6 || y-x > 1e-6 {
			return false
		}
	}
	return true
}
