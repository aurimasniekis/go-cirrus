package weather

import (
	"time"
)

// Classification says what kind of information a value is. It survives
// storage, API, MCP, rules and accuracy calculations: modeled data is never
// presented as an observation.
type Classification string

// Classifications.
const (
	// Observed values were measured by a physical station.
	Observed Classification = "observed"
	// ModeledCurrent values are a model's estimate of conditions now.
	ModeledCurrent Classification = "modeled_current"
	// Forecast values predict a future time.
	Forecast Classification = "forecast"
	// Nowcast values predict the next minutes to hours.
	Nowcast Classification = "nowcast"
	// Reanalysis values are a model's reconstruction of the past.
	Reanalysis Classification = "reanalysis"
	// Derived values were computed by Cirrus from other values (a daily
	// summary of hourly forecasts).
	Derived Classification = "derived"
	// ClimateNormal values are long-term averages.
	ClimateNormal Classification = "climate_normal"
)

// Measured reports whether values of this classification are physical
// measurements, usable as ground truth.
func (c Classification) Measured() bool { return c == Observed }

// Freshness says how current data is.
type Freshness string

// Freshness states.
const (
	Fresh       Freshness = "fresh"
	Stale       Freshness = "stale"
	Expired     Freshness = "expired"
	Unavailable Freshness = "unavailable"
)

// Rank orders freshness from best (0) to worst.
func (f Freshness) Rank() int {
	switch f {
	case Fresh:
		return 0
	case Stale:
		return 1
	case Expired:
		return 2
	}
	return 3
}

// FreshnessOf grades data of an age.
func FreshnessOf(age, freshFor, staleFor time.Duration) Freshness {
	switch {
	case age <= freshFor:
		return Fresh
	case age <= staleFor:
		return Stale
	}
	return Expired
}

// Target is where a provider is asked about: a location's coordinates and
// the provider-specific bindings chosen for it.
type Target struct {
	Latitude  float64
	Longitude float64
	// Elevation in meters, when known.
	Elevation *float64
	Timezone  string
	Country   string
	// Place is a provider's own place code (Meteo.lt place).
	Place string
	// Station is a provider's own station code.
	Station string
	// Region is a provider's warning area code (MeteoAlarm EMMA_ID).
	Region string
	// Model selects a provider's weather model, when it offers several.
	Model string
}

// Observation is one measurement or current estimate at a time.
type Observation struct {
	Time           time.Time      `json:"time"`
	Classification Classification `json:"classification"`
	// IntervalSeconds is the length of the period accumulations cover
	// (precipitation in the hour ending at Time); 0 when none.
	IntervalSeconds int       `json:"interval_seconds,omitempty"`
	Values          Values    `json:"values"`
	Condition       Condition `json:"condition,omitempty"`
	// ConditionCode and ConditionText are the provider's own.
	ConditionCode string `json:"condition_code,omitempty"`
	ConditionText string `json:"condition_text,omitempty"`
	// Station identifies the measuring station.
	Station string `json:"station,omitempty"`
	Model   string `json:"model,omitempty"`
	// WindHeight is the height of wind measurements in meters, when given.
	WindHeight float64 `json:"wind_height,omitempty"`
	// Quality is the provider's quality note, if any.
	Quality string `json:"quality,omitempty"`
}

// ForecastPoint is the prediction for one time. Instant values (temperature)
// hold at Time; accumulations (precipitation) and extremes (gusts) and
// probabilities cover the period of IntervalSeconds ending at Time, the
// convention of Open-Meteo and of station observations. Adapters of
// providers that report the period after a time (MET Norway) shift them.
type ForecastPoint struct {
	Time            time.Time `json:"time"`
	IntervalSeconds int       `json:"interval_seconds"`
	Values          Values    `json:"values"`
	Condition       Condition `json:"condition,omitempty"`
	ConditionCode   string    `json:"condition_code,omitempty"`
}

// Start is the start of the period accumulations cover.
func (p ForecastPoint) Start() time.Time {
	return p.Time.Add(-time.Duration(p.IntervalSeconds) * time.Second)
}

// DailyPoint is the prediction or summary for one local calendar day.
type DailyPoint struct {
	// Date is the local date, YYYY-MM-DD, in the location's zone.
	Date          string     `json:"date"`
	Values        Values     `json:"values"`
	Condition     Condition  `json:"condition,omitempty"`
	ConditionCode string     `json:"condition_code,omitempty"`
	Sunrise       *time.Time `json:"sunrise,omitempty"`
	Sunset        *time.Time `json:"sunset,omitempty"`
	// Derived is set when Cirrus computed the day from hourly values.
	Derived bool `json:"derived,omitempty"`
	// Coverage is the share of the day the hourly values of a derived day
	// cover (1 = all of it); totals of a partial day are partial.
	Coverage float64 `json:"coverage,omitempty"`
}

// ForecastSet is what a provider returns for one forecast request.
type ForecastSet struct {
	// IssuedAt is when the provider issued the forecast, zero when it does
	// not say (Cirrus then uses the retrieval time as the reference).
	IssuedAt time.Time
	Model    string
	Hourly   []ForecastPoint
	Daily    []DailyPoint
	// Current is the model's current estimate when the same response
	// carried one.
	Current *Observation
}

// AirQuality is a set of hourly air quality values.
type AirQuality struct {
	Current *Observation
	Hourly  []ForecastPoint
	Model   string
}

// Alert is an official weather warning, as a provider supplies it. Text is
// kept as the issuer wrote it.
type Alert struct {
	// ProviderID is the warning's identifier at the provider (CAP identifier).
	ProviderID string   `json:"provider_id"`
	References []string `json:"references,omitempty"`
	// MsgType is Alert, Update or Cancel (CAP).
	MsgType     string      `json:"msg_type"`
	Sender      string      `json:"sender,omitempty"`
	Authority   string      `json:"authority,omitempty"`
	Event       string      `json:"event"`
	Headline    string      `json:"headline,omitempty"`
	Description string      `json:"description,omitempty"`
	Instruction string      `json:"instruction,omitempty"`
	Severity    string      `json:"severity" enum:"extreme,severe,moderate,minor,unknown"`
	Certainty   string      `json:"certainty,omitempty"`
	Urgency     string      `json:"urgency,omitempty"`
	Level       string      `json:"level,omitempty" doc:"Awareness level (MeteoAlarm: yellow, orange, red)"`
	Type        string      `json:"type,omitempty" doc:"Awareness type, such as wind or snow-ice"`
	Language    string      `json:"language,omitempty"`
	Web         string      `json:"web,omitempty"`
	Sent        time.Time   `json:"sent"`
	Effective   time.Time   `json:"effective,omitzero"`
	Onset       time.Time   `json:"onset,omitzero"`
	Expires     time.Time   `json:"expires,omitzero"`
	Areas       []AlertArea `json:"areas"`
	// Translations holds the same alert in other languages.
	Translations []AlertText `json:"translations,omitempty"`
}

// AlertText is one language of an alert.
type AlertText struct {
	Language    string `json:"language"`
	Event       string `json:"event,omitempty"`
	Headline    string `json:"headline,omitempty"`
	Description string `json:"description,omitempty"`
	Instruction string `json:"instruction,omitempty"`
}

// AlertArea is one area a warning covers.
type AlertArea struct {
	Description string            `json:"description"`
	Geocodes    map[string]string `json:"geocodes,omitempty" doc:"Such as EMMA_ID or NUTS3"`
	// Polygons are rings of [lat, lon] pairs.
	Polygons [][][2]float64 `json:"polygons,omitempty"`
}

// Station is a provider's measuring station.
type Station struct {
	Code      string   `json:"code"`
	Name      string   `json:"name"`
	Latitude  float64  `json:"latitude"`
	Longitude float64  `json:"longitude"`
	Elevation *float64 `json:"elevation,omitempty"`
}

// Place is a search result.
type Place struct {
	Name      string   `json:"name"`
	Latitude  float64  `json:"latitude"`
	Longitude float64  `json:"longitude"`
	Elevation *float64 `json:"elevation,omitempty"`
	Timezone  string   `json:"timezone,omitempty"`
	Country   string   `json:"country,omitempty" doc:"ISO 3166-1 alpha-2"`
	Admin     string   `json:"admin,omitempty" doc:"Administrative region"`
	// Code is the provider's own identifier of the place.
	Code     string `json:"code,omitempty"`
	Provider string `json:"provider"`
}
