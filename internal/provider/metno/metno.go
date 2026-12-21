// Package metno is the adapter of MET Norway's Locationforecast 2.0: a
// worldwide forecast (hourly for about 60 hours, then 6-hourly to 10 days),
// with precipitation probability inside MET's Nordic model area.
//
// MET Norway's period blocks (next_1_hours, next_6_hours) cover the period
// after their time stamp; Cirrus stores them on the point at the period's
// end, its own convention. The terms ask for identification (User-Agent),
// at most four decimals of coordinates, no request before Expires, and
// revalidation with If-Modified-Since; the fetch layer does all of these.
package metno

import (
	"context"
	"encoding/json"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/aurimasniekis/go-cirrus/internal/fetch"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
)

// Type is the adapter's type name.
const Type = "met_norway"

const base = "https://api.met.no/weatherapi"

// Adapter is the MET Norway adapter.
type Adapter struct{}

// Info implements provider.Adapter.
func (Adapter) Info() provider.Info {
	h := time.Hour
	return provider.Info{
		Type: Type, Name: "MET Norway",
		Description: "The Norwegian Meteorological Institute's Locationforecast: worldwide hourly forecasts, with " +
			"precipitation and thunder probabilities in the Nordic and Baltic model area.",
		Website: "https://api.met.no", DocsURL: "https://api.met.no/weatherapi/locationforecast/2.0/documentation",
		TermsURL:    "https://api.met.no/doc/TermsOfService",
		Attribution: "Data from MET Norway (NLOD 2.0, CC BY 4.0)", License: "NLOD 2.0 / CC BY 4.0",
		LicenseURL:  "https://api.met.no/doc/License",
		Coverage:    "Worldwide; precipitation probability in the Nordic model area",
		Credentials: provider.CredentialsNone,
		Usage: "No key, but the terms must be accepted by a person before use. Requests must identify the application and a contact " +
			"(set the contact under Settings → General). Under 20 requests a second; identical requests no more than every 30 minutes " +
			"in the Nordic area and 3 hours elsewhere, never before Expires. Credit \"MET Norway\" where the data is shown.",
		DefaultEndpoint: base,
		TermsAcceptance: true,
		Limits:          fetch.Limits{PerSecond: 5, Burst: 5, MinTTL: 30 * time.Minute},
		Capabilities: []provider.CapabilitySpec{
			{Capability: provider.HourlyForecast, Mode: provider.Native, Classification: weather.Forecast,
				Notes: "Hourly for about 60 hours, then 6-hourly to 10 days", Interval: h, FreshFor: 3 * h, StaleFor: 12 * h},
			{Capability: provider.DailyForecast, Mode: provider.DerivedMode, Classification: weather.Derived,
				Notes: "Days computed by Cirrus from the hourly forecast", Interval: h, FreshFor: 4 * h, StaleFor: 12 * h},
			{Capability: provider.UVIndex, Mode: provider.Native, Classification: weather.Forecast, Notes: "Clear-sky UV index, first 60 hours"},
		},
		Rank: map[provider.Capability]int{provider.HourlyForecast: 60, provider.DailyForecast: 30},
	}
}

// Open implements provider.Adapter.
func (Adapter) Open(d provider.Deps) (provider.Client, error) { return &Client{d: d}, nil }

// Client is a MET Norway instance.
type Client struct{ d provider.Deps }

// Check implements provider.Client.
func (c *Client) Check(ctx context.Context) error {
	_, err := c.fetch(ctx, weather.Target{Latitude: 59.9139, Longitude: 10.7522})
	return err
}

func (c *Client) fetch(ctx context.Context, t weather.Target) (*doc, error) {
	q := url.Values{}
	// The terms allow at most four decimals.
	q.Set("lat", strconv.FormatFloat(math.Round(t.Latitude*1e4)/1e4, 'f', -1, 64))
	q.Set("lon", strconv.FormatFloat(math.Round(t.Longitude*1e4)/1e4, 'f', -1, 64))
	if t.Elevation != nil {
		q.Set("altitude", strconv.Itoa(int(math.Round(*t.Elevation))))
	}
	resp, err := c.d.Fetch.Get(ctx, fetch.Request{Provider: c.d.ID, URL: strings.TrimRight(c.d.Endpoint(), "/") + "/locationforecast/2.0/complete?" + q.Encode(),
		Limits: c.d.Limits(), Timeout: c.d.Timeout()})
	if err != nil {
		return nil, err
	}
	var d doc
	if err := json.Unmarshal(resp.Body, &d); err != nil {
		return nil, &fetch.Error{Kind: fetch.ErrBadResponse, Status: resp.Status, Msg: err.Error()}
	}
	return &d, nil
}

type period struct {
	Summary struct {
		SymbolCode string `json:"symbol_code"`
	} `json:"summary"`
	Details map[string]*float64 `json:"details"`
}

type doc struct {
	Properties struct {
		Meta struct {
			UpdatedAt time.Time `json:"updated_at"`
		} `json:"meta"`
		Timeseries []struct {
			Time time.Time `json:"time"`
			Data struct {
				Instant struct {
					Details map[string]*float64 `json:"details"`
				} `json:"instant"`
				Next1  *period `json:"next_1_hours"`
				Next6  *period `json:"next_6_hours"`
				Next12 *period `json:"next_12_hours"`
			} `json:"data"`
		} `json:"timeseries"`
	} `json:"properties"`
}

//nolint:gochecknoglobals // read-only table
var instant = map[string]weather.Metric{
	"air_temperature": weather.Temperature, "apparent_air_temperature": weather.ApparentTemperature,
	"dew_point_temperature": weather.DewPoint, "relative_humidity": weather.Humidity,
	"air_pressure_at_sea_level": weather.PressureMSL, "cloud_area_fraction": weather.CloudCover,
	"wind_speed": weather.WindSpeed, "wind_speed_of_gust": weather.WindGust, "wind_from_direction": weather.WindDirection,
	"ultraviolet_index_clear_sky": weather.UVIndex,
}

// Forecast implements provider.ForecastReader.
func (c *Client) Forecast(ctx context.Context, t weather.Target) (weather.ForecastSet, error) {
	d, err := c.fetch(ctx, t)
	if err != nil {
		return weather.ForecastSet{}, err
	}
	return parse(d, t)
}

func parse(d *doc, t weather.Target) (weather.ForecastSet, error) {
	set := weather.ForecastSet{Model: "met_locationforecast", IssuedAt: d.Properties.Meta.UpdatedAt.UTC()}
	ts := d.Properties.Timeseries
	points := map[int64]*weather.ForecastPoint{}
	at := func(tm time.Time) *weather.ForecastPoint {
		k := tm.Unix()
		if p := points[k]; p != nil {
			return p
		}
		p := &weather.ForecastPoint{Time: tm.UTC(), Values: weather.Values{}}
		points[k] = p
		return p
	}
	for i, e := range ts {
		p := at(e.Time)
		for name, m := range instant {
			if v := e.Data.Instant.Details[name]; v != nil {
				p.Values[m] = *v
			}
		}
		if i+1 >= len(ts) {
			continue
		}
		// The period after this time stamp ends at the next one: put its
		// totals there, from the block of that length.
		step := ts[i+1].Time.Sub(e.Time)
		var blk *period
		switch step {
		case time.Hour:
			blk = e.Data.Next1
		case 6 * time.Hour:
			blk = e.Data.Next6
		case 12 * time.Hour:
			blk = e.Data.Next12
		}
		if blk == nil {
			continue
		}
		end := at(ts[i+1].Time)
		end.IntervalSeconds = int(step.Seconds())
		if v := blk.Details["precipitation_amount"]; v != nil {
			end.Values[weather.Precipitation] = *v
		}
		if v := blk.Details["probability_of_precipitation"]; v != nil {
			end.Values[weather.PrecipitationProbability] = *v
		}
		if v := blk.Details["probability_of_thunder"]; v != nil {
			end.Values[weather.ThunderProbability] = *v
		}
		if code := blk.Summary.SymbolCode; code != "" {
			end.ConditionCode, end.Condition = code, Condition(code)
		}
	}
	for _, p := range points {
		set.Hourly = append(set.Hourly, *p)
	}
	sort.Slice(set.Hourly, func(i, j int) bool { return set.Hourly[i].Time.Before(set.Hourly[j].Time) })
	if len(set.Hourly) == 0 {
		return set, &fetch.Error{Kind: fetch.ErrBadResponse, Msg: "the forecast has no time steps"}
	}
	// The first point's period would start before the forecast: it has none.
	if set.Hourly[0].IntervalSeconds == 0 && len(set.Hourly) > 1 {
		set.Hourly[0].IntervalSeconds = int(set.Hourly[1].Time.Sub(set.Hourly[0].Time).Seconds())
	}
	set.Daily = weather.DeriveDaily(set.Hourly, t.Latitude, t.Longitude, weather.ZoneOr(t.Timezone))
	return set, nil
}

// Condition maps a MET Norway symbol code (with or without its _day,
// _night or _polartwilight suffix).
func Condition(code string) weather.Condition {
	base := code
	for _, s := range []string{"_day", "_night", "_polartwilight"} {
		base = strings.TrimSuffix(base, s)
	}
	base = strings.TrimSpace(base)
	switch {
	case base == "clearsky":
		return weather.ConditionClear
	case base == "fair":
		return weather.ConditionMostlyClear
	case base == "partlycloudy":
		return weather.ConditionPartlyCloudy
	case base == "cloudy":
		return weather.ConditionCloudy
	case base == "fog":
		return weather.ConditionFog
	case strings.Contains(base, "thunder"):
		return weather.ConditionThunderstorm
	case strings.Contains(base, "sleet"):
		return weather.ConditionSleet
	case strings.HasPrefix(base, "heavysnow"):
		return weather.ConditionHeavySnow
	case strings.Contains(base, "snow"):
		return weather.ConditionSnow
	case strings.HasPrefix(base, "heavyrain"):
		return weather.ConditionHeavyRain
	case strings.HasPrefix(base, "lightrain"):
		return weather.ConditionRain
	case strings.Contains(base, "rain"):
		return weather.ConditionRain
	}
	return weather.ConditionUnknown
}
