// Package meteolt is the adapter of the Lithuanian Hydrometeorological
// Service's open API (api.meteo.lt): station observations (hourly, ten years
// back), place forecasts (about seven days, issued eight times a day) and
// the lists of stations and forecast places.
//
// Meteo.lt names places and stations by code, so a location is bound to its
// nearest forecast place and observation station (or ones chosen by hand).
// Its forecast steps grow from one hour to three and six; precipitation and
// gusts are totals and maxima over each step. The documentation does not say
// whether a step ends or starts at its time stamp; Cirrus treats it as
// ending there, the usual convention of numerical weather prediction.
package meteolt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/aurimasniekis/go-cirrus/internal/fetch"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
)

// Type is the adapter's type name.
const Type = "meteo_lt"

const base = "https://api.meteo.lt/v1"

// timeLayout is Meteo.lt's UTC time format, without an offset.
const timeLayout = "2006-01-02 15:04:05"

// Adapter is the Meteo.lt adapter.
type Adapter struct{}

// Info implements provider.Adapter.
func (Adapter) Info() provider.Info {
	h := time.Hour
	return provider.Info{
		Type: Type, Name: "Meteo.lt (LHMT)",
		Description: "The Lithuanian Hydrometeorological Service: measurements from 52 automatic stations (hourly, ten years back, " +
			"snow depth included), forecasts for 2,400 places in Lithuania, and the water level and temperature of about 95 river " +
			"and lake gauges.",
		Website: "https://www.meteo.lt", DocsURL: "https://api.meteo.lt/", TermsURL: "https://api.meteo.lt/",
		Attribution: "Data source: Lithuanian Hydrometeorological Service under the Ministry of Environment (LHMT), meteo.lt, CC BY-SA 4.0",
		License:     "CC BY-SA 4.0", LicenseURL: "https://creativecommons.org/licenses/by-sa/4.0/",
		Coverage:    "Lithuania (and forecast places near its borders)",
		Credentials: provider.CredentialsNone,
		Usage: "No key. At most 180 requests a minute and 20,000 a day per IP address; exceeding them may get the address blocked. " +
			"Responses are not cacheable, so Cirrus polls on its own schedule. The source must be named wherever the data is shown; " +
			"adapted data shared onward stays CC BY-SA 4.0.",
		DefaultEndpoint: base,
		Limits:          fetch.Limits{PerSecond: 1, Burst: 5, MinTTL: 5 * time.Minute},
		Covers:          covers,
		Capabilities: []provider.CapabilitySpec{
			{Capability: provider.CurrentObservation, Mode: provider.Native, Classification: weather.Observed,
				Notes: "Hourly station measurements, about 20 minutes after the hour", Interval: 20 * time.Minute, FreshFor: 2 * h, StaleFor: 6 * h},
			{Capability: provider.HourlyForecast, Mode: provider.Native, Classification: weather.Forecast,
				Notes: "1-hour steps for about 52 hours, then 3 and 6; no precipitation probability", Interval: h, FreshFor: 4 * h, StaleFor: 12 * h},
			{Capability: provider.DailyForecast, Mode: provider.DerivedMode, Classification: weather.Derived,
				Notes: "Days computed by Cirrus from the hourly forecast", Interval: h, FreshFor: 4 * h, StaleFor: 12 * h},
			{Capability: provider.HistoricalObservations, Mode: provider.Native, Classification: weather.Observed,
				Notes: "Hourly measurements for the last ten years"},
			{Capability: provider.WeatherStations, Mode: provider.Native},
			{Capability: provider.NearbyReadings, Mode: provider.Native, Classification: weather.Observed,
				Notes:    "River and lake gauges within the radius of a location: hourly water level and temperature, the last 24 hours each time",
				Interval: h, FreshFor: 3 * h, StaleFor: 12 * h},
		},
		Rank: map[provider.Capability]int{provider.CurrentObservation: 100, provider.HourlyForecast: 80, provider.DailyForecast: 40,
			provider.HistoricalObservations: 100},
	}
}

// covers is Lithuania's bounding box, with a margin for border places.
func covers(lat, lon float64, country string) bool {
	if country != "" {
		return strings.EqualFold(country, "LT")
	}
	return lat >= 53.85 && lat <= 56.5 && lon >= 20.9 && lon <= 26.9
}

// Open implements provider.Adapter.
func (Adapter) Open(d provider.Deps) (provider.Client, error) { return &Client{d: d}, nil }

// Client is a Meteo.lt instance.
type Client struct{ d provider.Deps }

func (c *Client) get(ctx context.Context, path string, fresh bool, v any) error {
	resp, err := c.d.Fetch.Get(ctx, fetch.Request{Provider: c.d.ID, URL: strings.TrimRight(c.d.Endpoint(), "/") + path,
		Limits: c.d.Limits(), Timeout: c.d.Timeout(), Fresh: fresh})
	if err != nil {
		return err
	}
	if err := json.Unmarshal(resp.Body, v); err != nil {
		return &fetch.Error{Kind: fetch.ErrBadResponse, Status: resp.Status, Msg: err.Error()}
	}
	return nil
}

// Check implements provider.Client.
func (c *Client) Check(ctx context.Context) error {
	var p place
	return c.get(ctx, "/places/vilnius", true, &p)
}

type coordinates struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type place struct {
	Code                   string      `json:"code"`
	Name                   string      `json:"name"`
	AdministrativeDivision string      `json:"administrativeDivision"`
	CountryCode            string      `json:"countryCode"`
	Coordinates            coordinates `json:"coordinates"`
}

// Places implements provider.PlaceLister.
func (c *Client) Places(ctx context.Context) ([]weather.Place, error) {
	var list []place
	if err := c.get(ctx, "/places", false, &list); err != nil {
		return nil, err
	}
	out := make([]weather.Place, 0, len(list))
	for _, p := range list {
		out = append(out, weather.Place{Name: p.Name, Latitude: p.Coordinates.Latitude, Longitude: p.Coordinates.Longitude,
			Country: p.CountryCode, Admin: p.AdministrativeDivision, Code: p.Code, Provider: Type, Timezone: "Europe/Vilnius"})
	}
	return out, nil
}

// Stations implements provider.StationLister.
func (c *Client) Stations(ctx context.Context) ([]weather.Station, error) {
	var list []struct {
		Code        string      `json:"code"`
		Name        string      `json:"name"`
		Coordinates coordinates `json:"coordinates"`
	}
	if err := c.get(ctx, "/stations", false, &list); err != nil {
		return nil, err
	}
	out := make([]weather.Station, 0, len(list))
	for _, s := range list {
		out = append(out, weather.Station{Code: s.Code, Name: s.Name, Latitude: s.Coordinates.Latitude, Longitude: s.Coordinates.Longitude})
	}
	return out, nil
}

type observation struct {
	Time          string   `json:"observationTimeUtc"`
	AirTemp       *float64 `json:"airTemperature"`
	FeelsLike     *float64 `json:"feelsLikeTemperature"`
	WindSpeed     *float64 `json:"windSpeed"`
	WindGust      *float64 `json:"windGust"`
	WindDirection *float64 `json:"windDirection"`
	CloudCover    *float64 `json:"cloudCover"`
	Pressure      *float64 `json:"seaLevelPressure"`
	Humidity      *float64 `json:"relativeHumidity"`
	Precipitation *float64 `json:"precipitation"`
	SnowDepth     *float64 `json:"snowDepth"`
	ConditionCode *string  `json:"conditionCode"`
}

type observations struct {
	Station struct {
		Code string `json:"code"`
	} `json:"station"`
	Observations []observation `json:"observations"`
}

func (o observation) convert(station string) (weather.Observation, bool) {
	t, err := time.ParseInLocation(timeLayout, o.Time, time.UTC)
	if err != nil {
		return weather.Observation{}, false
	}
	v := weather.Values{}
	v.Set(weather.Temperature, o.AirTemp)
	v.Set(weather.ApparentTemperature, o.FeelsLike)
	v.Set(weather.WindSpeed, o.WindSpeed)
	v.Set(weather.WindGust, o.WindGust)
	v.Set(weather.WindDirection, o.WindDirection)
	v.Set(weather.CloudCover, o.CloudCover)
	v.Set(weather.PressureMSL, o.Pressure)
	v.Set(weather.Humidity, o.Humidity)
	v.Set(weather.Precipitation, o.Precipitation)
	v.Set(weather.SnowDepth, o.SnowDepth)
	obs := weather.Observation{Time: t, Classification: weather.Observed, IntervalSeconds: 3600, Values: v, Station: station, WindHeight: 10}
	if o.ConditionCode != nil {
		obs.ConditionCode = *o.ConditionCode
		obs.Condition = Condition(*o.ConditionCode)
		obs.ConditionText = Description(*o.ConditionCode)
	}
	return obs, true
}

func needStation(t weather.Target) error {
	if t.Station == "" {
		return errors.New("no Meteo.lt station is bound to this location")
	}
	return nil
}

// Current implements provider.CurrentReader: the latest hourly measurement
// of the bound station.
func (c *Client) Current(ctx context.Context, t weather.Target) (weather.Observation, error) {
	if err := needStation(t); err != nil {
		return weather.Observation{}, err
	}
	var r observations
	if err := c.get(ctx, "/stations/"+url.PathEscape(t.Station)+"/observations/latest", false, &r); err != nil {
		return weather.Observation{}, err
	}
	for i := len(r.Observations) - 1; i >= 0; i-- {
		if o, ok := r.Observations[i].convert(t.Station); ok && len(o.Values) > 0 {
			return o, nil
		}
	}
	return weather.Observation{}, &fetch.Error{Kind: fetch.ErrBadResponse, Msg: "the station reported no measurements in the last 24 hours"}
}

// Recent implements provider.RecentReader: the last 24 hours of the bound
// station.
func (c *Client) Recent(ctx context.Context, t weather.Target) ([]weather.Observation, error) {
	if err := needStation(t); err != nil {
		return nil, err
	}
	var r observations
	if err := c.get(ctx, "/stations/"+url.PathEscape(t.Station)+"/observations/latest", false, &r); err != nil {
		return nil, err
	}
	var out []weather.Observation
	for _, raw := range r.Observations {
		if o, ok := raw.convert(t.Station); ok && len(o.Values) > 0 {
			out = append(out, o)
		}
	}
	return out, nil
}

// ObservationHistory implements provider.ObservationReader.
func (c *Client) ObservationHistory() time.Duration { return 10*365*24*time.Hour - 48*time.Hour }

// Observations implements provider.ObservationReader: one request per UTC
// day; a day without data (404) is skipped.
func (c *Client) Observations(ctx context.Context, t weather.Target, from, to time.Time) ([]weather.Observation, error) {
	if err := needStation(t); err != nil {
		return nil, err
	}
	var out []weather.Observation
	day := time.Date(from.UTC().Year(), from.UTC().Month(), from.UTC().Day(), 0, 0, 0, 0, time.UTC)
	for ; !day.After(to); day = day.AddDate(0, 0, 1) {
		var r observations
		err := c.get(ctx, "/stations/"+url.PathEscape(t.Station)+"/observations/"+day.Format(weather.DateLayout), false, &r)
		if errors.Is(err, fetch.ErrNotFound) {
			continue
		}
		if err != nil {
			return out, err
		}
		for _, raw := range r.Observations {
			if o, ok := raw.convert(t.Station); ok && !o.Time.Before(from) && !o.Time.After(to) {
				out = append(out, o)
			}
		}
	}
	return out, nil
}

type forecast struct {
	Place      place  `json:"place"`
	CreatedUTC string `json:"forecastCreationTimeUtc"`
	Timestamps []struct {
		Time          string   `json:"forecastTimeUtc"`
		AirTemp       *float64 `json:"airTemperature"`
		FeelsLike     *float64 `json:"feelsLikeTemperature"`
		WindSpeed     *float64 `json:"windSpeed"`
		WindGust      *float64 `json:"windGust"`
		WindDirection *float64 `json:"windDirection"`
		CloudCover    *float64 `json:"cloudCover"`
		Pressure      *float64 `json:"seaLevelPressure"`
		Humidity      *float64 `json:"relativeHumidity"`
		Precipitation *float64 `json:"totalPrecipitation"`
		ConditionCode *string  `json:"conditionCode"`
	} `json:"forecastTimestamps"`
}

// Forecast implements provider.ForecastReader. Days are derived from the
// steps by Cirrus.
func (c *Client) Forecast(ctx context.Context, t weather.Target) (weather.ForecastSet, error) {
	if t.Place == "" {
		return weather.ForecastSet{}, errors.New("no Meteo.lt forecast place is bound to this location")
	}
	var r forecast
	if err := c.get(ctx, "/places/"+url.PathEscape(t.Place)+"/forecasts/long-term", false, &r); err != nil {
		return weather.ForecastSet{}, err
	}
	return parseForecast(r, t)
}

func parseForecast(r forecast, t weather.Target) (weather.ForecastSet, error) {
	set := weather.ForecastSet{Model: "lhmt"}
	if created, err := time.ParseInLocation(timeLayout, r.CreatedUTC, time.UTC); err == nil {
		set.IssuedAt = created
	}
	var prev time.Time
	for i, s := range r.Timestamps {
		at, err := time.ParseInLocation(timeLayout, s.Time, time.UTC)
		if err != nil {
			return set, &fetch.Error{Kind: fetch.ErrBadResponse, Msg: fmt.Sprintf("bad forecast time %q", s.Time)}
		}
		step := time.Hour
		switch {
		case i > 0:
			step = at.Sub(prev)
		case len(r.Timestamps) > 1:
			if next, err := time.ParseInLocation(timeLayout, r.Timestamps[1].Time, time.UTC); err == nil {
				step = next.Sub(at)
			}
		}
		prev = at
		if step <= 0 {
			return set, &fetch.Error{Kind: fetch.ErrBadResponse, Msg: "forecast times are not in order"}
		}
		v := weather.Values{}
		v.Set(weather.Temperature, s.AirTemp)
		v.Set(weather.ApparentTemperature, s.FeelsLike)
		v.Set(weather.WindSpeed, s.WindSpeed)
		v.Set(weather.WindGust, s.WindGust)
		v.Set(weather.WindDirection, s.WindDirection)
		v.Set(weather.CloudCover, s.CloudCover)
		v.Set(weather.PressureMSL, s.Pressure)
		v.Set(weather.Humidity, s.Humidity)
		v.Set(weather.Precipitation, s.Precipitation)
		p := weather.ForecastPoint{Time: at, IntervalSeconds: int(step.Seconds()), Values: v}
		if s.ConditionCode != nil {
			p.ConditionCode, p.Condition = *s.ConditionCode, Condition(*s.ConditionCode)
		}
		set.Hourly = append(set.Hourly, p)
	}
	if len(set.Hourly) == 0 {
		return set, &fetch.Error{Kind: fetch.ErrBadResponse, Msg: "the forecast has no steps"}
	}
	lat, lon := t.Latitude, t.Longitude
	if lat == 0 && lon == 0 {
		lat, lon = r.Place.Coordinates.Latitude, r.Place.Coordinates.Longitude
	}
	set.Daily = weather.DeriveDaily(set.Hourly, lat, lon, weather.ZoneOr("Europe/Vilnius"))
	if t.Timezone != "" {
		set.Daily = weather.DeriveDaily(set.Hourly, lat, lon, weather.ZoneOr(t.Timezone))
	}
	return set, nil
}

// Condition maps a Meteo.lt condition code (forecast or observation).
func Condition(code string) weather.Condition {
	switch code {
	case "clear":
		return weather.ConditionClear
	case "partly-cloudy":
		return weather.ConditionMostlyClear
	case "variable-cloudiness", "cloudy-with-sunny-intervals":
		return weather.ConditionPartlyCloudy
	case "cloudy":
		return weather.ConditionCloudy
	case "light-rain", "light-rain-at-times", "rain-showers", "rain-at-times", "rain":
		return weather.ConditionRain
	case "heavy-rain":
		return weather.ConditionHeavyRain
	case "thunder", "isolated-thunderstorms", "thunderstorms", "heavy-rain-with-thunderstorms", "squall":
		return weather.ConditionThunderstorm
	case "light-sleet", "sleet", "sleet-showers", "sleet-at-times":
		return weather.ConditionSleet
	case "freezing-rain":
		return weather.ConditionFreezingRain
	case "hail":
		return weather.ConditionHail
	case "light-snow", "snow", "snow-showers", "light-snow-at-times", "snow-at-times":
		return weather.ConditionSnow
	case "heavy-snow", "snowstorm":
		return weather.ConditionHeavySnow
	case "fog":
		return weather.ConditionFog
	}
	return weather.ConditionUnknown
}

// Description is the English text of a Meteo.lt condition code.
func Description(code string) string {
	return map[string]string{
		"clear": "Clear", "partly-cloudy": "Partly cloudy", "variable-cloudiness": "Variable cloudiness",
		"cloudy-with-sunny-intervals": "Cloudy with sunny intervals", "cloudy": "Cloudy", "rain-showers": "Rain showers",
		"light-rain-at-times": "Light rain at times", "rain-at-times": "Rain at times", "light-rain": "Light rain", "rain": "Rain",
		"heavy-rain": "Heavy rain", "thunder": "Thunder", "isolated-thunderstorms": "Short rain with thunder",
		"thunderstorms": "Rain with thunder", "heavy-rain-with-thunderstorms": "Heavy rain with thunder", "sleet-showers": "Sleet showers",
		"sleet-at-times": "Sleet at times", "light-sleet": "Light sleet", "sleet": "Sleet", "freezing-rain": "Freezing rain",
		"hail": "Hail", "snow-showers": "Snow showers", "light-snow-at-times": "Light snow at times", "snow-at-times": "Snow at times",
		"light-snow": "Light snow", "snow": "Snow", "heavy-snow": "Heavy snow", "snowstorm": "Snowstorm", "fog": "Fog", "squall": "Squall",
	}[code]
}
