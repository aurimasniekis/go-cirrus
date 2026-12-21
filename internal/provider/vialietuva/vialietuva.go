// Package vialietuva is the adapter of Via Lietuva's road weather stations:
// the automatic stations along Lithuania's state roads, published as open
// data (CC BY 4.0) on eismoinfo.lt.
//
// One request returns the latest reading of every station (about 170):
// road surface temperature and state, friction, freezing point, air
// temperature, dew point, wind, visibility and precipitation type. Cirrus
// shows them as readings near locations: a road station stands by the road,
// so its numbers say what the road is like, not what a location's weather is.
//
// The feed's precipitation amount gives no unit or period, so Cirrus leaves
// it out and keeps the precipitation type. Wind direction is one of eight
// named sectors, stored as the sector's middle (south-east: 135°).
package vialietuva

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/aurimasniekis/go-cirrus/internal/fetch"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
)

// Type is the adapter's type name.
const Type = "via_lietuva"

const (
	base = "https://eismoinfo.lt"
	path = "/weather-conditions-service"
)

// Adapter is the Via Lietuva road weather adapter.
type Adapter struct{}

// Info implements provider.Adapter.
func (Adapter) Info() provider.Info {
	return provider.Info{
		Type: Type, Name: "Via Lietuva road weather",
		Description: "Via Lietuva's automatic road weather stations along Lithuania's state roads (about 170): road surface " +
			"temperature and state, friction, freezing point, air temperature, wind and visibility, every few minutes. " +
			"Shown as readings near locations, not as a location's own weather.",
		Website: "https://eismoinfo.lt", DocsURL: "https://eismoinfo.lt/open-data",
		TermsURL:    "https://maps.eismoinfo.lt/portal/apps/sites/#/npp/pages/rights",
		Attribution: "Road weather: © AB Via Lietuva, eismoinfo.lt, CC BY 4.0",
		License:     "CC BY 4.0", LicenseURL: "https://creativecommons.org/licenses/by/4.0/",
		Coverage:    "Lithuania's state roads",
		Credentials: provider.CredentialsNone,
		Usage: "No key. Open data of Via Lietuva under CC BY 4.0: the source must be named wherever the data is shown. " +
			"One request returns every station; Cirrus asks every 10 minutes. Provided as is, without a promise of availability.",
		DefaultEndpoint: base,
		Limits:          fetch.Limits{PerSecond: 0.2, Burst: 2, MinTTL: 4 * time.Minute},
		Covers:          covers,
		Capabilities: []provider.CapabilitySpec{
			{Capability: provider.NearbyReadings, Mode: provider.Native, Classification: weather.Observed,
				Notes:    "Road weather stations within the radius of a location; the latest reading of each, every few minutes",
				Interval: 10 * time.Minute, FreshFor: 40 * time.Minute, StaleFor: 3 * time.Hour},
		},
	}
}

// covers is Lithuania's bounding box.
func covers(lat, lon float64, country string) bool {
	if country != "" {
		return strings.EqualFold(country, "LT")
	}
	return lat >= 53.85 && lat <= 56.5 && lon >= 20.9 && lon <= 26.9
}

// Open implements provider.Adapter.
func (Adapter) Open(d provider.Deps) (provider.Client, error) { return &Client{d: d}, nil }

// Client is a Via Lietuva instance.
type Client struct{ d provider.Deps }

// station is one entry of the feed. Numbers come as strings; a missing
// measurement is null or "".
type station struct {
	ID          string  `json:"id"`
	Device      string  `json:"irenginys"`
	Road        string  `json:"numeris"`
	RoadName    string  `json:"pavadinimas"`
	Km          string  `json:"kilometras"`
	MeasuredAt  string  `json:"surinkimo_data_unix"`
	Lat         string  `json:"lat"`
	Lng         string  `json:"lng"`
	AirTemp     *string `json:"oro_temperatura"`
	SurfaceTemp *string `json:"dangos_temperatura"`
	DewPoint    *string `json:"rasos_taskas"`
	Freezing    *string `json:"uzsalimo_taskas"`
	Friction    *string `json:"sukibimo_koeficientas"`
	Visibility  *string `json:"matomumas"`
	Wind        *string `json:"vejo_greitis_vidut"`
	Gust        *string `json:"vejo_greitis_maks"`
	WindDir     *string `json:"vejo_kryptis"`
	Surface     *string `json:"kelio_danga"`
	Precip      *string `json:"krituliu_tipas"`
	Warnings    []struct {
		Code string `json:"kodas"`
		Text string `json:"pavadinimas"`
	} `json:"perspejimai"`
}

func (c *Client) feed(ctx context.Context) ([]station, error) {
	resp, err := c.d.Fetch.Get(ctx, fetch.Request{Provider: c.d.ID, URL: strings.TrimRight(c.d.Endpoint(), "/") + path,
		Limits: c.d.Limits(), Timeout: c.d.Timeout()})
	if err != nil {
		return nil, err
	}
	var list []station
	if err := json.Unmarshal(resp.Body, &list); err != nil {
		return nil, &fetch.Error{Kind: fetch.ErrBadResponse, Status: resp.Status, Msg: err.Error()}
	}
	return list, nil
}

// Check implements provider.Client.
func (c *Client) Check(ctx context.Context) error {
	list, err := c.feed(ctx)
	if err == nil && len(list) == 0 {
		return &fetch.Error{Kind: fetch.ErrBadResponse, Msg: "the feed lists no stations"}
	}
	return err
}

// Sensors implements provider.SensorLister.
func (c *Client) Sensors(ctx context.Context) ([]weather.Sensor, error) {
	list, err := c.feed(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]weather.Sensor, 0, len(list))
	for _, s := range list {
		lat, okLat := num(&s.Lat)
		lon, okLon := num(&s.Lng)
		if s.ID == "" || !okLat || !okLon {
			continue
		}
		out = append(out, weather.Sensor{Code: s.ID, Kind: weather.RoadSensor, Name: strings.TrimSpace(s.Device), Detail: detail(s),
			Latitude: lat, Longitude: lon})
	}
	return out, nil
}

// detail places a station on its road: "A19 Vilniaus pietinis aplinkkelis, km 2.78".
func detail(s station) string {
	d := strings.TrimSpace(strings.TrimSpace(s.Road) + " " + strings.TrimSpace(s.RoadName))
	if km := strings.TrimSpace(s.Km); km != "" {
		if d != "" {
			d += ", "
		}
		d += "km " + km
	}
	return d
}

// Readings implements provider.ReadingReader: the latest reading of every
// station (the feed has no other kind of answer).
func (c *Client) Readings(ctx context.Context, _ []weather.Sensor) ([]weather.Reading, error) {
	list, err := c.feed(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]weather.Reading, 0, len(list))
	for _, s := range list {
		if r, ok := reading(s); ok {
			out = append(out, r)
		}
	}
	return out, nil
}

func reading(s station) (weather.Reading, bool) {
	sec, err := strconv.ParseInt(strings.TrimSpace(s.MeasuredAt), 10, 64)
	if s.ID == "" || err != nil || sec <= 0 {
		return weather.Reading{}, false
	}
	r := weather.Reading{Sensor: s.ID, Time: time.Unix(sec, 0).UTC(), Values: weather.Values{}, States: map[string]weather.State{}}
	set := func(m weather.Metric, p *string) {
		if x, ok := num(p); ok {
			r.Values[m] = x
		}
	}
	set(weather.Temperature, s.AirTemp)
	set(weather.RoadSurfaceTemperature, s.SurfaceTemp)
	set(weather.DewPoint, s.DewPoint)
	set(weather.RoadFreezingPoint, s.Freezing)
	set(weather.Visibility, s.Visibility)
	set(weather.WindSpeed, s.Wind)
	set(weather.WindGust, s.Gust)
	if x, ok := num(s.Friction); ok && x >= 0 && x <= 1 {
		r.Values[weather.RoadFriction] = x
	}
	if s.WindDir != nil {
		if deg, ok := sectors[norm(*s.WindDir)]; ok {
			r.Values[weather.WindDirection] = deg
		}
	}
	if s.Surface != nil && strings.TrimSpace(*s.Surface) != "" {
		r.States["road_surface"] = weather.State{Code: surfaces[norm(*s.Surface)], Text: strings.TrimSpace(*s.Surface)}
	}
	if s.Precip != nil && strings.TrimSpace(*s.Precip) != "" {
		r.States["precipitation"] = weather.State{Code: precipitationOf(*s.Precip), Text: strings.TrimSpace(*s.Precip)}
	}
	for _, w := range s.Warnings {
		text := strings.TrimSpace(w.Text)
		if en, ok := notices[strings.TrimSpace(w.Code)]; ok {
			text = en
		}
		if text != "" {
			r.Notices = append(r.Notices, weather.Notice{Code: strings.TrimSpace(w.Code), Text: text})
		}
	}
	if len(r.States) == 0 {
		r.States = nil
	}
	return r, true
}

// num parses one of the feed's numbers; null, "" and junk are unknown.
func num(p *string) (float64, bool) {
	if p == nil {
		return 0, false
	}
	s := strings.ReplaceAll(strings.TrimSpace(*p), ",", ".")
	if s == "" {
		return 0, false
	}
	x, err := strconv.ParseFloat(s, 64)
	return x, err == nil
}

func norm(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// sectors are the feed's wind directions (genitive Lithuanian names of the
// eight compass points), as the middle of each sector.
//
//nolint:gochecknoglobals // read-only table
var sectors = map[string]float64{
	"šiaurės": 0, "šiaurės rytų": 45, "rytų": 90, "pietryčių": 135,
	"pietų": 180, "pietvakarių": 225, "vakarų": 270, "šiaurės vakarų": 315,
}

// surfaces maps road surface states to Cirrus's codes. Dry, damp and wet
// are the feed's words as seen; the winter states are the Lithuanian terms
// for them, as yet unseen in the feed. Texts not listed keep no code and
// are shown as the provider wrote them.
//
//nolint:gochecknoglobals // read-only table
var surfaces = map[string]string{
	"sausa": weather.SurfaceDry, "drėgna": weather.SurfaceDamp, "šlapia": weather.SurfaceWet,
	"šlapdriba": weather.SurfaceSlush, "snieguota": weather.SurfaceSnow, "sniegas": weather.SurfaceSnow,
	"apledėjusi": weather.SurfaceIce, "ledas": weather.SurfaceIce, "plikledis": weather.SurfaceIce,
	"šerkšnas": weather.SurfaceFrost, "šerkšnota": weather.SurfaceFrost,
}

// precipitationOf names the kind of precipitation of a text such as
// "Trumpalaikis lietus, silpnas" (a short light shower): showers, rain,
// drizzle, sleet, snow, hail, fog or none; "" when not recognized.
func precipitationOf(text string) string {
	t := norm(text)
	switch {
	case strings.Contains(t, "nėra"):
		return "none"
	case strings.Contains(t, "kruša"):
		return "hail"
	case strings.Contains(t, "šlapdriba"):
		return "sleet"
	case strings.Contains(t, "sniegas"):
		return "snow"
	case strings.Contains(t, "trumpalaikis lietus"):
		return "showers"
	case strings.Contains(t, "lietus"):
		return "rain"
	case strings.Contains(t, "dulksna"):
		return "drizzle"
	case strings.Contains(t, "migla"), strings.Contains(t, "rūkas"):
		return "fog"
	}
	return ""
}

// notices are the English texts of the station warnings Cirrus knows;
// others are kept in the provider's words.
//
//nolint:gochecknoglobals // read-only table
var notices = map[string]string{
	"GS":      "Good weather conditions",
	"NMS":     "Uncomplicated weather conditions",
	"PS":      "Satisfactory driving conditions",
	"KR001":   "Rain: light precipitation",
	"KDB_002": "Road surface: damp",
	"KDB_003": "Road surface: wet",
}
