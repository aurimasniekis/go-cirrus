// Package meteoalarm is the adapter of MeteoAlarm, EUMETNET's feed of the
// official warnings of European national weather services (in Lithuania:
// LHMT). It reads the public JSON feed of each country, which carries CAP
// alerts, and keeps every language of an alert.
//
// Some services give areas only as EMMA_ID codes (Lithuania), others only as
// polygons (Norway). Cirrus embeds MeteoAlarm's area geometry, simplified, to
// tell which areas contain a location (see Locate).
//
// MeteoAlarm's terms add to CC BY 4.0: show the issuing service and the time
// of issue, link to meteoalarm.org, keep the original text beside any
// modified one, publish its disclaimer, and redistribute within minutes.
package meteoalarm

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/aurimasniekis/go-cirrus/internal/fetch"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
)

// Type is the adapter's type name.
const Type = "meteoalarm"

const base = "https://feeds.meteoalarm.org"

// Disclaimer is the text MeteoAlarm's terms require next to its warnings.
const Disclaimer = "Time delays between this website and the www.meteoalarm.org website are possible. For the most up-to-date " +
	"awareness information as published by the participating National Meteorological and Hydrological Services, please refer to www.meteoalarm.org."

// Countries maps ISO 3166-1 codes to MeteoAlarm's feed names.
//
//nolint:gochecknoglobals // read-only table
var Countries = map[string]string{
	"AT": "austria", "BA": "bosnia-herzegovina", "BE": "belgium", "BG": "bulgaria", "CH": "switzerland", "CY": "cyprus", "CZ": "czechia",
	"DE": "germany", "DK": "denmark", "EE": "estonia", "ES": "spain", "FI": "finland", "FR": "france", "GB": "united-kingdom",
	"GR": "greece", "HR": "croatia", "HU": "hungary", "IE": "ireland", "IL": "israel", "IS": "iceland", "IT": "italy",
	"LT": "lithuania", "LU": "luxembourg", "LV": "latvia", "MD": "moldova", "ME": "montenegro", "MK": "republic-of-north-macedonia",
	"MT": "malta", "NL": "netherlands", "NO": "norway", "PL": "poland", "PT": "portugal", "RO": "romania", "RS": "serbia",
	"SE": "sweden", "SI": "slovenia", "SK": "slovakia", "UA": "ukraine",
}

// Adapter is the MeteoAlarm adapter.
type Adapter struct{}

// Info implements provider.Adapter.
func (Adapter) Info() provider.Info {
	return provider.Info{
		Type: Type, Name: "MeteoAlarm",
		Description: "Official weather warnings of European national weather services through EUMETNET's MeteoAlarm, " +
			"including the Lithuanian Hydrometeorological Service's.",
		Website: "https://meteoalarm.org", DocsURL: "https://feeds.meteoalarm.org", TermsURL: "https://meteoalarm.org/en/live/page/terms-and-conditions",
		Attribution: "Warnings: EUMETNET – MeteoAlarm (meteoalarm.org) and the issuing national weather service",
		License:     "CC BY 4.0 equivalent, with redistribution requirements",
		Notice:      Disclaimer,
		Coverage:    "Europe (" + strconv.Itoa(len(Countries)) + " countries)",
		Credentials: provider.CredentialsNone,
		Usage: "Public feeds, no key. Show the issuing service, the time of issue and a link to meteoalarm.org; keep the original text " +
			"beside any change; publish MeteoAlarm's disclaimer; redistribute with an average delay under 5 minutes (Cirrus polls every 3).",
		DefaultEndpoint: base,
		Limits:          fetch.Limits{PerSecond: 1, Burst: 3, MinTTL: time.Minute},
		Covers: func(_, _ float64, country string) bool {
			_, ok := Countries[strings.ToUpper(country)]
			return ok
		},
		Capabilities: []provider.CapabilitySpec{
			{Capability: provider.WeatherAlerts, Mode: provider.Native, Notes: "CAP alerts in the issuer's language and English",
				Interval: 3 * time.Minute, FreshFor: 15 * time.Minute, StaleFor: time.Hour},
		},
		Rank: map[provider.Capability]int{provider.WeatherAlerts: 100},
	}
}

// Open implements provider.Adapter.
func (Adapter) Open(d provider.Deps) (provider.Client, error) { return &Client{d: d}, nil }

// Client is a MeteoAlarm instance.
type Client struct{ d provider.Deps }

// Check implements provider.Client.
func (c *Client) Check(ctx context.Context) error {
	_, err := c.Alerts(ctx, "LT")
	return err
}

type capInfo struct {
	Language    string   `json:"language"`
	Event       string   `json:"event"`
	Urgency     string   `json:"urgency"`
	Severity    string   `json:"severity"`
	Certainty   string   `json:"certainty"`
	Effective   string   `json:"effective"`
	Onset       string   `json:"onset"`
	Expires     string   `json:"expires"`
	SenderName  string   `json:"senderName"`
	Headline    string   `json:"headline"`
	Description string   `json:"description"`
	Instruction string   `json:"instruction"`
	Web         string   `json:"web"`
	Response    []string `json:"responseType"`
	Parameter   []struct {
		ValueName string `json:"valueName"`
		Value     string `json:"value"`
	} `json:"parameter"`
	Area []struct {
		AreaDesc string   `json:"areaDesc"`
		Polygon  []string `json:"polygon"`
		Geocode  []struct {
			ValueName string `json:"valueName"`
			Value     string `json:"value"`
		} `json:"geocode"`
	} `json:"area"`
}

type feed struct {
	Warnings []struct {
		UUID  string `json:"uuid"`
		Alert struct {
			Identifier string    `json:"identifier"`
			Sender     string    `json:"sender"`
			Sent       string    `json:"sent"`
			Status     string    `json:"status"`
			MsgType    string    `json:"msgType"`
			References string    `json:"references"`
			Info       []capInfo `json:"info"`
		} `json:"alert"`
	} `json:"warnings"`
}

// maxFeed is the response limit for a country feed: the Netherlands feed alone
// passed 16 MiB (about 17,000 warnings, most of them long expired).
const maxFeed = fetch.MaxBodyCeiling

// Alerts implements provider.AlertReader: every alert in the country's feed,
// expired ones included (the alerts service decides what is in force).
func (c *Client) Alerts(ctx context.Context, country string) ([]weather.Alert, error) {
	slug, ok := Countries[strings.ToUpper(country)]
	if !ok {
		return nil, fmt.Errorf("MeteoAlarm has no feed for %q", country)
	}
	resp, err := c.d.Fetch.Get(ctx, fetch.Request{Provider: c.d.ID, URL: strings.TrimRight(c.d.Endpoint(), "/") + "/api/v1/warnings/feeds-" + slug,
		Limits: c.d.Limits(), Timeout: c.d.Timeout(), MaxBody: maxFeed})
	if err != nil {
		return nil, err
	}
	return parse(resp.Body, c.d.Config.Language)
}

func parse(body []byte, lang string) ([]weather.Alert, error) {
	var f feed
	if err := json.Unmarshal(body, &f); err != nil {
		return nil, &fetch.Error{Kind: fetch.ErrBadResponse, Msg: err.Error()}
	}
	out := make([]weather.Alert, 0, len(f.Warnings))
	for _, w := range f.Warnings {
		a := w.Alert
		if a.Status != "" && a.Status != "Actual" {
			continue // exercises and tests
		}
		if len(a.Info) == 0 || a.Identifier == "" {
			continue
		}
		primary := pick(a.Info, lang)
		in := a.Info[primary]
		al := weather.Alert{
			ProviderID: a.Identifier, MsgType: a.MsgType, Sender: a.Sender, Authority: in.SenderName, Event: in.Event,
			Headline: in.Headline, Description: in.Description, Instruction: in.Instruction, Severity: strings.ToLower(in.Severity),
			Certainty: strings.ToLower(in.Certainty), Urgency: strings.ToLower(in.Urgency), Language: in.Language, Web: in.Web,
			Sent: parseTime(a.Sent), Effective: parseTime(in.Effective), Onset: parseTime(in.Onset), Expires: parseTime(in.Expires),
		}
		if al.Severity == "" {
			al.Severity = "unknown"
		}
		if al.Web == "" {
			al.Web = "https://meteoalarm.org"
		}
		// An "all clear" update ends a warning (how LHMT closes them).
		if slices.Contains(in.Response, "AllClear") && al.MsgType == "Update" {
			al.MsgType = "AllClear"
		}
		for _, p := range in.Parameter {
			switch p.ValueName {
			case "awareness_level":
				al.Level = field(p.Value, 1)
			case "awareness_type":
				al.Type = strings.ToLower(field(p.Value, 1))
			}
		}
		for _, ref := range strings.Fields(a.References) {
			// sender,identifier,sent
			if parts := strings.Split(ref, ","); len(parts) >= 2 {
				al.References = append(al.References, parts[1])
			}
		}
		for _, ar := range in.Area {
			area := weather.AlertArea{Description: ar.AreaDesc}
			for _, g := range ar.Geocode {
				if area.Geocodes == nil {
					area.Geocodes = map[string]string{}
				}
				area.Geocodes[g.ValueName] = g.Value
			}
			for _, poly := range ar.Polygon {
				if ring := parsePolygon(poly); len(ring) >= 3 {
					area.Polygons = append(area.Polygons, ring)
				}
			}
			al.Areas = append(al.Areas, area)
		}
		for i, other := range a.Info {
			if i == primary {
				continue
			}
			al.Translations = append(al.Translations, weather.AlertText{Language: other.Language, Event: other.Event, Headline: other.Headline,
				Description: other.Description, Instruction: other.Instruction})
		}
		out = append(out, al)
	}
	return out, nil
}

// pick chooses the info block in the preferred language, else English,
// else the first.
func pick(infos []capInfo, lang string) int {
	for _, want := range []string{lang, "en"} {
		if want == "" {
			continue
		}
		for i, in := range infos {
			if strings.HasPrefix(strings.ToLower(in.Language), strings.ToLower(want)) {
				return i
			}
		}
	}
	return 0
}

// field returns the n-th "; "-separated part ("2; yellow; Moderate").
func field(s string, n int) string {
	parts := strings.Split(s, ";")
	if n < len(parts) {
		return strings.TrimSpace(parts[n])
	}
	return strings.TrimSpace(s)
}

// parsePolygon reads a CAP polygon: "lat,lon lat,lon …".
func parsePolygon(s string) [][2]float64 {
	var ring [][2]float64
	for _, pair := range strings.Fields(s) {
		ll := strings.Split(pair, ",")
		if len(ll) != 2 {
			return nil
		}
		lat, err1 := strconv.ParseFloat(ll[0], 64)
		lon, err2 := strconv.ParseFloat(ll[1], 64)
		if err1 != nil || err2 != nil || !weather.ValidCoordinates(lat, lon) {
			return nil
		}
		ring = append(ring, [2]float64{lat, lon})
	}
	return ring
}

func parseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}
