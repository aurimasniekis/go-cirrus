// Package openmeteo is the Open-Meteo adapter: current modeled conditions,
// hourly and daily forecasts, reanalysis history (archive API), air quality
// and pollen (air quality API) and place search (geocoding API).
//
// Open-Meteo reports precipitation, gusts and probabilities as totals or
// maxima of the preceding hour and instant values at the time stamp, which
// is Cirrus's own convention, so values map without shifting.
package openmeteo

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/aurimasniekis/go-cirrus/internal/fetch"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
)

// Type is the adapter's type name.
const Type = "open_meteo"

const (
	forecastBase   = "https://api.open-meteo.com"
	archiveBase    = "https://archive-api.open-meteo.com"
	airBase        = "https://air-quality-api.open-meteo.com"
	geocodingBase  = "https://geocoding-api.open-meteo.com"
	customerPrefix = "customer-"
)

// Adapter is the Open-Meteo adapter.
type Adapter struct{}

// Info implements provider.Adapter.
func (Adapter) Info() provider.Info {
	h := time.Hour
	return provider.Info{
		Type: Type, Name: "Open-Meteo",
		Description: "Worldwide forecasts from national weather models (best match by default), reanalysis history back to 1940, " +
			"air quality and European pollen from CAMS, and place search.",
		Website: "https://open-meteo.com", DocsURL: "https://open-meteo.com/en/docs", TermsURL: "https://open-meteo.com/en/terms",
		Attribution: "Weather data by Open-Meteo.com (CC BY 4.0)", License: "CC BY 4.0", LicenseURL: "https://creativecommons.org/licenses/by/4.0/",
		Coverage:    "Worldwide; pollen in Europe only",
		Credentials: provider.CredentialsOptional,
		Usage: "Free for non-commercial use: under 10,000 calls a day, 5,000 an hour and 600 a minute. Commercial use needs an API key " +
			"(customer-api.open-meteo.com) or a self-hosted instance. Data is CC BY 4.0: storing and sharing is allowed with attribution.",
		DefaultEndpoint: forecastBase,
		Limits:          fetch.Limits{PerSecond: 2, Burst: 5, MinTTL: 5 * time.Minute},
		Models: []string{"best_match", "ecmwf_ifs025", "icon_seamless", "gfs_seamless", "meteofrance_seamless", "ukmo_seamless",
			"gem_seamless", "jma_seamless", "metno_seamless", "knmi_seamless", "dmi_seamless"},
		Capabilities: []provider.CapabilitySpec{
			{Capability: provider.CurrentModeled, Mode: provider.Native, Classification: weather.ModeledCurrent,
				Notes: "15-minute model estimate, not a measurement", Interval: 15 * time.Minute, FreshFor: 45 * time.Minute, StaleFor: 3 * h},
			{Capability: provider.HourlyForecast, Mode: provider.Native, Classification: weather.Forecast,
				Notes: "7 days hourly; no issue time is published, so retrieval time is the reference", Interval: h, FreshFor: 3 * h, StaleFor: 12 * h},
			{Capability: provider.DailyForecast, Mode: provider.Native, Classification: weather.Forecast,
				Notes: "10 days, local calendar days", Interval: 3 * h, FreshFor: 6 * h, StaleFor: 24 * h},
			{Capability: provider.HistoricalModeled, Mode: provider.Separate, Classification: weather.Reanalysis,
				Notes: "ERA5 reanalysis from 1940, about 5 days behind; modeled, not measured", Interval: 24 * h, FreshFor: 2 * 24 * h, StaleFor: 7 * 24 * h},
			{Capability: provider.AirQuality, Mode: provider.Separate, Classification: weather.ModeledCurrent,
				Notes: "CAMS model; European and US AQI", Interval: h, FreshFor: 3 * h, StaleFor: 12 * h},
			{Capability: provider.Pollen, Mode: provider.Separate, Classification: weather.ModeledCurrent,
				Notes: "CAMS European pollen, in season", Interval: 3 * h, FreshFor: 6 * h, StaleFor: 24 * h, Regional: "Europe"},
			{Capability: provider.UVIndex, Mode: provider.Native, Classification: weather.Forecast},
			{Capability: provider.LocationSearch, Mode: provider.Separate},
		},
		Rank: map[provider.Capability]int{provider.CurrentModeled: 50, provider.HourlyForecast: 50, provider.DailyForecast: 60,
			provider.AirQuality: 50, provider.Pollen: 50, provider.HistoricalModeled: 50},
	}
}

// Open implements provider.Adapter.
func (a Adapter) Open(d provider.Deps) (provider.Client, error) {
	if d.Config.Model != "" && !contains(a.Info().Models, d.Config.Model) {
		return nil, fmt.Errorf("open-meteo has no model %q", d.Config.Model)
	}
	return &Client{d: d}, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Client is an Open-Meteo instance.
type Client struct{ d provider.Deps }

// base returns the URL of one of Open-Meteo's services, honoring a custom
// endpoint and the commercial hosts when an API key is set.
func (c *Client) base(service string) string {
	switch service {
	case "air":
		if c.d.Config.AirQualityEndpoint != "" {
			return strings.TrimRight(c.d.Config.AirQualityEndpoint, "/")
		}
	default:
		if c.d.Config.Endpoint != "" && service == "forecast" {
			return strings.TrimRight(c.d.Config.Endpoint, "/")
		}
	}
	b := map[string]string{"forecast": forecastBase, "archive": archiveBase, "air": airBase, "geocoding": geocodingBase}[service]
	if c.d.APIKey != "" && c.d.Config.Endpoint == "" {
		b = strings.Replace(b, "https://", "https://"+customerPrefix, 1)
	}
	return b
}

func (c *Client) get(ctx context.Context, service, path string, q url.Values, fresh bool) ([]byte, time.Time, error) {
	if c.d.APIKey != "" {
		q.Set("apikey", c.d.APIKey)
	}
	resp, err := c.d.Fetch.Get(ctx, fetch.Request{Provider: c.d.ID, URL: c.base(service) + path + "?" + q.Encode(), Limits: c.d.Limits(),
		Timeout: c.d.Timeout(), Fresh: fresh})
	if err != nil {
		return nil, time.Time{}, err
	}
	var e struct {
		Error  bool   `json:"error"`
		Reason string `json:"reason"`
	}
	if json.Unmarshal(resp.Body, &e) == nil && e.Error {
		return nil, time.Time{}, &fetch.Error{Kind: fetch.ErrBadResponse, Status: resp.Status, Msg: e.Reason}
	}
	return resp.Body, resp.Fetched, nil
}

func coords(q url.Values, t weather.Target) {
	q.Set("latitude", strconv.FormatFloat(t.Latitude, 'f', 4, 64))
	q.Set("longitude", strconv.FormatFloat(t.Longitude, 'f', 4, 64))
	if t.Elevation != nil {
		q.Set("elevation", strconv.FormatFloat(*t.Elevation, 'f', 0, 64))
	}
	tz := t.Timezone
	if tz == "" {
		tz = "auto"
	}
	q.Set("timezone", tz)
	q.Set("timeformat", "unixtime")
	q.Set("wind_speed_unit", "ms")
}

// Check implements provider.Client.
func (c *Client) Check(ctx context.Context) error {
	q := url.Values{}
	coords(q, weather.Target{Latitude: 54.6872, Longitude: 25.2797, Timezone: "UTC"})
	q.Set("current", "temperature_2m")
	_, _, err := c.get(ctx, "forecast", "/v1/forecast", q, true)
	return err
}

// series maps Open-Meteo variables to metrics and unit factors.
type series struct {
	name   string
	metric weather.Metric
	factor float64
}

//nolint:gochecknoglobals // read-only tables
var (
	pointVars = []series{
		{"temperature_2m", weather.Temperature, 1}, {"apparent_temperature", weather.ApparentTemperature, 1},
		{"dew_point_2m", weather.DewPoint, 1}, {"relative_humidity_2m", weather.Humidity, 1},
		{"pressure_msl", weather.PressureMSL, 1}, {"surface_pressure", weather.SurfacePressure, 1},
		{"cloud_cover", weather.CloudCover, 1}, {"visibility", weather.Visibility, 1},
		{"wind_speed_10m", weather.WindSpeed, 1}, {"wind_gusts_10m", weather.WindGust, 1},
		{"wind_direction_10m", weather.WindDirection, 1}, {"precipitation", weather.Precipitation, 1},
		{"rain", weather.Rain, 1}, {"snowfall", weather.Snowfall, 1},
		// Open-Meteo gives snow depth in meters.
		{"snow_depth", weather.SnowDepth, 100},
		{"precipitation_probability", weather.PrecipitationProbability, 1}, {"uv_index", weather.UVIndex, 1},
		{"sunshine_duration", weather.SunshineDuration, 1}, {"shortwave_radiation", weather.SolarRadiation, 1},
		{"is_day", weather.IsDay, 1},
	}
	currentVars = []series{
		{"temperature_2m", weather.Temperature, 1}, {"apparent_temperature", weather.ApparentTemperature, 1},
		{"relative_humidity_2m", weather.Humidity, 1}, {"pressure_msl", weather.PressureMSL, 1},
		{"surface_pressure", weather.SurfacePressure, 1}, {"cloud_cover", weather.CloudCover, 1},
		{"wind_speed_10m", weather.WindSpeed, 1}, {"wind_gusts_10m", weather.WindGust, 1},
		{"wind_direction_10m", weather.WindDirection, 1}, {"precipitation", weather.Precipitation, 1},
		{"rain", weather.Rain, 1}, {"snowfall", weather.Snowfall, 1}, {"is_day", weather.IsDay, 1},
	}
	dailyVars = []series{
		{"temperature_2m_max", weather.TemperatureMax, 1}, {"temperature_2m_min", weather.TemperatureMin, 1},
		{"temperature_2m_mean", weather.TemperatureMean, 1},
		{"apparent_temperature_max", weather.ApparentTemperatureMax, 1}, {"apparent_temperature_min", weather.ApparentTemperatureMin, 1},
		{"precipitation_sum", weather.PrecipitationSum, 1}, {"rain_sum", weather.RainSum, 1}, {"snowfall_sum", weather.SnowfallSum, 1},
		// Open-Meteo counts hours; Cirrus stores durations in seconds.
		{"precipitation_hours", weather.PrecipitationHours, 3600},
		{"precipitation_probability_max", weather.PrecipitationProbabilityMax, 1},
		{"wind_speed_10m_max", weather.WindSpeedMax, 1}, {"wind_gusts_10m_max", weather.WindGustMax, 1},
		{"wind_direction_10m_dominant", weather.WindDirectionDominant, 1}, {"uv_index_max", weather.UVIndexMax, 1},
		{"sunshine_duration", weather.SunshineDurationSum, 1}, {"daylight_duration", weather.DaylightDuration, 1},
	}
	airVars = []series{
		{"european_aqi", weather.EuropeanAQI, 1}, {"us_aqi", weather.USAQI, 1}, {"pm2_5", weather.PM25, 1}, {"pm10", weather.PM10, 1},
		{"nitrogen_dioxide", weather.NitrogenDioxide, 1}, {"ozone", weather.Ozone, 1}, {"sulphur_dioxide", weather.SulphurDioxide, 1},
		{"carbon_monoxide", weather.CarbonMonoxide, 1}, {"uv_index", weather.UVIndex, 1},
		{"alder_pollen", weather.AlderPollen, 1}, {"birch_pollen", weather.BirchPollen, 1}, {"grass_pollen", weather.GrassPollen, 1},
		{"mugwort_pollen", weather.MugwortPollen, 1}, {"olive_pollen", weather.OlivePollen, 1}, {"ragweed_pollen", weather.RagweedPollen, 1},
	}
)

func names(vars []series, extra ...string) string {
	out := make([]string, 0, len(vars)+len(extra))
	for _, v := range vars {
		out = append(out, v.name)
	}
	return strings.Join(append(out, extra...), ",")
}

// block is a time-indexed block of an Open-Meteo response: "time" plus one
// array per variable, null for missing values.
type block map[string]json.RawMessage

func (b block) times() ([]int64, error) {
	var ts []int64
	if raw, ok := b["time"]; ok {
		if err := json.Unmarshal(raw, &ts); err != nil {
			return nil, err
		}
	}
	return ts, nil
}

func (b block) floats(name string) []*float64 {
	raw, ok := b[name]
	if !ok {
		return nil
	}
	var vs []*float64
	if json.Unmarshal(raw, &vs) != nil {
		return nil
	}
	return vs
}

func (b block) values(vars []series, i int) weather.Values {
	v := weather.Values{}
	for _, s := range vars {
		col := b.floats(s.name)
		if i < len(col) && col[i] != nil && !math.IsNaN(*col[i]) {
			v[s.metric] = weather.Round(*col[i]*s.factor, 3)
		}
	}
	return v
}

func (b block) code(i int) (weather.Condition, string) {
	col := b.floats("weather_code")
	if i >= len(col) || col[i] == nil {
		return "", ""
	}
	n := int(*col[i])
	return weather.WMO(n), strconv.Itoa(n)
}

type response struct {
	Latitude  float64         `json:"latitude"`
	Longitude float64         `json:"longitude"`
	Elevation float64         `json:"elevation"`
	Timezone  string          `json:"timezone"`
	Current   json.RawMessage `json:"current"`
	Hourly    block           `json:"hourly"`
	Daily     block           `json:"daily"`
}

func (c *Client) model() string {
	if c.d.Config.Model == "" {
		return "best_match"
	}
	return c.d.Config.Model
}

// Forecast implements provider.ForecastReader. The same response carries the
// current model estimate.
func (c *Client) Forecast(ctx context.Context, t weather.Target) (weather.ForecastSet, error) {
	q := url.Values{}
	coords(q, t)
	q.Set("hourly", names(pointVars, "weather_code"))
	q.Set("daily", names(dailyVars, "weather_code", "sunrise", "sunset"))
	q.Set("current", names(currentVars, "weather_code"))
	q.Set("forecast_days", "10")
	q.Set("forecast_hours", "168")
	if c.d.Config.Model != "" {
		q.Set("models", c.d.Config.Model)
	}
	body, fetched, err := c.get(ctx, "forecast", "/v1/forecast", q, false)
	if err != nil {
		return weather.ForecastSet{}, err
	}
	return parseForecast(body, t, fetched, c.model())
}

func parseForecast(body []byte, t weather.Target, fetched time.Time, model string) (weather.ForecastSet, error) {
	var r response
	if err := json.Unmarshal(body, &r); err != nil {
		return weather.ForecastSet{}, badResponse(err)
	}
	set := weather.ForecastSet{Model: model}
	ts, err := r.Hourly.times()
	if err != nil {
		return set, badResponse(err)
	}
	for i, sec := range ts {
		cond, code := r.Hourly.code(i)
		set.Hourly = append(set.Hourly, weather.ForecastPoint{Time: time.Unix(sec, 0).UTC(), IntervalSeconds: 3600,
			Values: r.Hourly.values(pointVars, i), Condition: cond, ConditionCode: code})
	}
	loc := weather.ZoneOr(r.Timezone)
	if t.Timezone != "" {
		loc = weather.ZoneOr(t.Timezone)
	}
	ds, err := r.Daily.times()
	if err != nil {
		return set, badResponse(err)
	}
	rises, sets := r.Daily.floats("sunrise"), r.Daily.floats("sunset")
	for i, sec := range ds {
		cond, code := r.Daily.code(i)
		d := weather.DailyPoint{Date: time.Unix(sec, 0).In(loc).Format(weather.DateLayout), Values: r.Daily.values(dailyVars, i),
			Condition: cond, ConditionCode: code}
		if i < len(rises) && rises[i] != nil && *rises[i] > 0 {
			x := time.Unix(int64(*rises[i]), 0).UTC()
			d.Sunrise = &x
		}
		if i < len(sets) && sets[i] != nil && *sets[i] > 0 {
			x := time.Unix(int64(*sets[i]), 0).UTC()
			d.Sunset = &x
		}
		set.Daily = append(set.Daily, d)
	}
	if len(r.Current) > 0 {
		if cur, ok := parseCurrent(r.Current, model); ok {
			set.Current = &cur
		}
	}
	if len(set.Hourly) == 0 && len(set.Daily) == 0 {
		return set, &fetch.Error{Kind: fetch.ErrBadResponse, Msg: "the forecast has no hours or days"}
	}
	return set, nil
}

func parseCurrent(raw json.RawMessage, model string) (weather.Observation, bool) {
	var m map[string]*float64
	if json.Unmarshal(raw, &m) != nil {
		return weather.Observation{}, false
	}
	tp := m["time"]
	if tp == nil {
		return weather.Observation{}, false
	}
	o := weather.Observation{Time: time.Unix(int64(*tp), 0).UTC(), Classification: weather.ModeledCurrent, Values: weather.Values{}, Model: model}
	if iv := m["interval"]; iv != nil {
		o.IntervalSeconds = int(*iv)
	}
	for _, s := range currentVars {
		if p := m[s.name]; p != nil {
			o.Values[s.metric] = weather.Round(*p*s.factor, 3)
		}
	}
	if p := m["weather_code"]; p != nil {
		o.Condition, o.ConditionCode = weather.WMO(int(*p)), strconv.Itoa(int(*p))
		o.ConditionText = weather.WMOText(int(*p))
	}
	return o, true
}

// Current implements provider.CurrentReader.
func (c *Client) Current(ctx context.Context, t weather.Target) (weather.Observation, error) {
	q := url.Values{}
	coords(q, t)
	q.Set("current", names(currentVars, "weather_code"))
	if c.d.Config.Model != "" {
		q.Set("models", c.d.Config.Model)
	}
	body, _, err := c.get(ctx, "forecast", "/v1/forecast", q, false)
	if err != nil {
		return weather.Observation{}, err
	}
	var r response
	if err := json.Unmarshal(body, &r); err != nil {
		return weather.Observation{}, badResponse(err)
	}
	o, ok := parseCurrent(r.Current, c.model())
	if !ok {
		return o, &fetch.Error{Kind: fetch.ErrBadResponse, Msg: "no current conditions in the response"}
	}
	return o, nil
}

// History implements provider.HistoryReader: hourly ERA5-based reanalysis.
func (c *Client) History(ctx context.Context, t weather.Target, from, to time.Time) ([]weather.Observation, error) {
	loc := weather.ZoneOr(t.Timezone)
	q := url.Values{}
	coords(q, t)
	q.Set("start_date", from.In(loc).Format(weather.DateLayout))
	q.Set("end_date", to.In(loc).Format(weather.DateLayout))
	vars := []series{}
	for _, s := range pointVars {
		switch s.metric {
		case weather.PrecipitationProbability, weather.UVIndex, weather.Visibility, weather.IsDay:
			continue // not in the archive
		}
		vars = append(vars, s)
	}
	q.Set("hourly", names(vars, "weather_code"))
	body, _, err := c.get(ctx, "archive", "/v1/archive", q, false)
	if err != nil {
		return nil, err
	}
	var r response
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, badResponse(err)
	}
	ts, err := r.Hourly.times()
	if err != nil {
		return nil, badResponse(err)
	}
	var out []weather.Observation
	for i, sec := range ts {
		v := r.Hourly.values(vars, i)
		if _, ok := v[weather.Temperature]; !ok {
			continue // the archive's last days are null until ERA5 catches up
		}
		at := time.Unix(sec, 0).UTC()
		if at.Before(from) || at.After(to) {
			continue
		}
		cond, code := r.Hourly.code(i)
		out = append(out, weather.Observation{Time: at, Classification: weather.Reanalysis, IntervalSeconds: 3600, Values: v,
			Condition: cond, ConditionCode: code, Model: "era5"})
	}
	return out, nil
}

// AirQuality implements provider.AirQualityReader.
func (c *Client) AirQuality(ctx context.Context, t weather.Target) (weather.AirQuality, error) {
	q := url.Values{}
	coords(q, t)
	q.Del("wind_speed_unit")
	q.Set("current", names(airVars))
	q.Set("hourly", names(airVars))
	q.Set("forecast_days", "4")
	body, _, err := c.get(ctx, "air", "/v1/air-quality", q, false)
	if err != nil {
		return weather.AirQuality{}, err
	}
	var r response
	if err := json.Unmarshal(body, &r); err != nil {
		return weather.AirQuality{}, badResponse(err)
	}
	aq := weather.AirQuality{Model: "cams"}
	ts, err := r.Hourly.times()
	if err != nil {
		return aq, badResponse(err)
	}
	for i, sec := range ts {
		v := r.Hourly.values(airVars, i)
		if len(v) == 0 {
			continue
		}
		aq.Hourly = append(aq.Hourly, weather.ForecastPoint{Time: time.Unix(sec, 0).UTC(), IntervalSeconds: 3600, Values: v})
	}
	var cur map[string]*float64
	if len(r.Current) > 0 && json.Unmarshal(r.Current, &cur) == nil && cur["time"] != nil {
		o := weather.Observation{Time: time.Unix(int64(*cur["time"]), 0).UTC(), Classification: weather.ModeledCurrent, Values: weather.Values{}, Model: "cams"}
		for _, s := range airVars {
			if p := cur[s.name]; p != nil {
				o.Values[s.metric] = weather.Round(*p, 3)
			}
		}
		aq.Current = &o
	}
	return aq, nil
}

// Search implements provider.PlaceSearcher.
func (c *Client) Search(ctx context.Context, query string, limit int) ([]weather.Place, error) {
	q := url.Values{"name": {query}, "count": {strconv.Itoa(limit)}, "language": {"en"}, "format": {"json"}}
	body, _, err := c.get(ctx, "geocoding", "/v1/search", q, false)
	if err != nil {
		return nil, err
	}
	var r struct {
		Results []struct {
			ID          int64    `json:"id"`
			Name        string   `json:"name"`
			Latitude    float64  `json:"latitude"`
			Longitude   float64  `json:"longitude"`
			Elevation   *float64 `json:"elevation"`
			Timezone    string   `json:"timezone"`
			CountryCode string   `json:"country_code"`
			Country     string   `json:"country"`
			Admin1      string   `json:"admin1"`
		} `json:"results"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, badResponse(err)
	}
	out := []weather.Place{}
	for _, p := range r.Results {
		admin := p.Admin1
		if p.Country != "" {
			admin = strings.Trim(admin+", "+p.Country, ", ")
		}
		out = append(out, weather.Place{Name: p.Name, Latitude: p.Latitude, Longitude: p.Longitude, Elevation: p.Elevation, Timezone: p.Timezone,
			Country: p.CountryCode, Admin: admin, Code: strconv.FormatInt(p.ID, 10), Provider: Type})
	}
	return out, nil
}

func badResponse(err error) error {
	return &fetch.Error{Kind: fetch.ErrBadResponse, Status: http.StatusOK, Msg: err.Error()}
}
