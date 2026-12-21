// Package settings holds what administrators configure while Cirrus runs:
// one JSON document per section, with a section's secret sealed apart and
// never returned.
package settings

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/aurimasniekis/go-pulse/pkg/pulse"
	"github.com/nats-io/jwt/v2"

	"github.com/aurimasniekis/go-x/apperr"
	"github.com/aurimasniekis/go-x/sqlitedb"

	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
)

// General are the defaults for people and display.
type General struct {
	ServiceName string `json:"service_name" maxLength:"100"`
	Timezone    string `json:"timezone" doc:"IANA zone used where a location has none, such as for the audit log"`
	// DefaultLocation is the slug of the location shown first and used by
	// MCP tools when none is named.
	DefaultLocation string `json:"default_location" maxLength:"100" doc:"Slug of the location shown first and used when none is named"`
	DateFormat      string `json:"date_format" enum:"iso,eu,us" doc:"iso: 2026-03-12; eu: 12/03/2026; us: 03/12/2026"`
	TimeFormat      string `json:"time_format" enum:"24h,12h"`
	WeekStart       string `json:"week_start" enum:"monday,sunday,saturday"`
	// Contact identifies the operator to providers that ask for it in the
	// User-Agent (MET Norway): an email address or a URL.
	Contact string `json:"contact" maxLength:"200" doc:"Email or URL sent in the User-Agent so providers can reach the operator (MET Norway requires one)"`
}

// Units are the units weather is shown in. Cirrus stores canonical units
// (°C, m/s, mm, cm, hPa, m) and converts when it answers.
type Units struct {
	Preset string `json:"preset" enum:"metric,imperial,canonical,custom" doc:"metric: °C, m/s, mm, hPa, km; imperial: °F, mph, in; canonical: °C, m/s, mm; custom: the fields below"`
	weather.UnitPrefs
}

// Collection is how weather is collected.
type Collection struct {
	Concurrency int `json:"concurrency" minimum:"1" maximum:"32" doc:"Requests to providers run at once"`
	// SnapshotSpacingMinutes is the least time between two kept forecast
	// snapshots of a location and provider: a newer fetch within it
	// replaces the latest.
	SnapshotSpacingMinutes int `json:"snapshot_spacing_minutes" minimum:"15" maximum:"1440" doc:"Least time between kept forecast snapshots; a newer fetch within it replaces the latest"`
	// InitialBackfillDays fetches past observations when a location is
	// added (where the provider has them).
	InitialBackfillDays int  `json:"initial_backfill_days" minimum:"0" maximum:"366" doc:"Days of past observations fetched when a location is added"`
	AutoBindStations    bool `json:"auto_bind_stations" doc:"Choose the nearest station and forecast place for new locations"`
	// MaxStationKm is how far a station may be to be chosen automatically.
	MaxStationKm   int `json:"max_station_km" minimum:"1" maximum:"500" doc:"Farthest station chosen automatically"`
	TemporaryHours int `json:"temporary_hours" minimum:"1" maximum:"720" doc:"How long a temporary location (made by an MCP client) is kept"`
	// AlertMissingMinutes is how long a warning may be absent from its
	// feed, before it counts as withdrawn (a feed can omit an item briefly).
	AlertMissingMinutes int `json:"alert_missing_minutes" minimum:"5" maximum:"1440" doc:"How long a warning may be absent from its feed before it is treated as withdrawn"`
}

// Retention says how long history is kept. 0 keeps forever.
type Retention struct {
	ObservationsDays int `json:"observations_days" minimum:"0" doc:"Observations and daily summaries; 0: forever"`
	SnapshotsDays    int `json:"snapshots_days" minimum:"0" doc:"Forecast snapshots (forecast accuracy needs them); 0: forever"`
	AirQualityDays   int `json:"air_quality_days" minimum:"0" doc:"Air quality and pollen; 0: forever"`
	AlertsDays       int `json:"alerts_days" minimum:"0" doc:"Ended warnings; 0: forever"`
	RuleHistoryDays  int `json:"rule_history_days" minimum:"0" doc:"Rule state changes; 0: forever"`
	AttemptsDays     int `json:"attempts_days" minimum:"1" doc:"Collection attempts"`
	AuditDays        int `json:"audit_days" minimum:"0" doc:"Audit events; 0: forever"`
	DeliveriesDays   int `json:"deliveries_days" minimum:"0" doc:"Webhook deliveries and published events; 0: forever"`
	RequestsDays     int `json:"requests_days" minimum:"0" doc:"The MCP request log; 0: forever"`
	RemovedDays      int `json:"removed_locations_days" minimum:"0" doc:"Removed locations and their history are deleted after this many days; 0: kept"`
}

// Pulse is the connection to the event bus.
type Pulse struct {
	Enabled bool   `json:"enabled"`
	URL     string `json:"url" doc:"NATS URL of Pulse, such as tls://pulse.example.com:4222"`
	// Prefix starts every subject: evt.cirrus by default.
	Prefix string `json:"prefix" doc:"Subject prefix of published events"`
	// WeatherEvents publishes significant changes of current conditions.
	WeatherEvents bool `json:"weather_events" doc:"Publish significant weather changes (condition, precipitation start and stop, new forecasts)"`
	AlertEvents   bool `json:"alert_events" doc:"Publish official warnings issued, updated and ended"`
	RuleEvents    bool `json:"rule_events" doc:"Publish rules triggered and resolved"`
	// SystemEvents publishes provider failures and recoveries.
	SystemEvents bool `json:"system_events" doc:"Publish provider failures and recoveries"`
	// CA is Pulse's certificate authority when it is not publicly trusted.
	CA               string `json:"ca,omitempty" maxLength:"16384" doc:"PEM certificate of Pulse's CA, when it is not publicly trusted"`
	Credentials      string `json:"credentials,omitempty" writeOnly:"true" maxLength:"16384" doc:"A NATS .creds file for Cirrus; leave out to keep the stored one"`
	ClearCredentials bool   `json:"clear_credentials,omitempty" writeOnly:"true" doc:"Remove the stored credentials"`
	HasCredentials   bool   `json:"has_credentials" readOnly:"true" doc:"Credentials are stored"`
}

// Network are the network rules of outbound requests to providers with a
// custom endpoint and to webhooks.
type Network struct {
	// AllowedNetworks lists private ranges destinations may be in. Public
	// addresses are always allowed.
	AllowedNetworks []string `json:"allowed_networks" doc:"Private address ranges providers and webhooks may use, such as 10.0.0.0/8"`
	AllowHTTP       bool     `json:"allow_http" doc:"Allow plain http:// URLs (only on a trusted network)"`
}

// Webhooks is kept for the copied webhook code: the network rules of
// webhooks are those of Network.
type Webhooks = Network

// Section is a settings section type.
type Section interface {
	General | Units | Collection | Retention | Pulse | Network
}

// Name is the stored name of a section type.
func Name[T Section]() string {
	var v T
	switch any(v).(type) {
	case General:
		return "general"
	case Units:
		return "units"
	case Collection:
		return "collection"
	case Retention:
		return "retention"
	case Pulse:
		return "pulse"
	}
	return "network"
}

// Default returns the values of a new installation.
func Default[T Section]() T {
	var v T
	switch p := any(&v).(type) {
	case *General:
		*p = General{ServiceName: "Cirrus", Timezone: ServerZone(), DateFormat: "iso", TimeFormat: "24h", WeekStart: "monday"}
	case *Units:
		*p = Units{Preset: "metric", UnitPrefs: weather.MetricUnits}
	case *Collection:
		*p = Collection{Concurrency: 4, SnapshotSpacingMinutes: 180, InitialBackfillDays: 7, AutoBindStations: true, MaxStationKm: 50,
			TemporaryHours: 24, AlertMissingMinutes: 30}
	case *Retention:
		*p = Retention{ObservationsDays: 0, SnapshotsDays: 180, AirQualityDays: 90, AlertsDays: 365, RuleHistoryDays: 365, AttemptsDays: 7,
			AuditDays: 365, DeliveriesDays: 30, RequestsDays: 30, RemovedDays: 0}
	case *Pulse:
		*p = Pulse{URL: "nats://127.0.0.1:4222", Prefix: "evt.cirrus", WeatherEvents: true, AlertEvents: true, RuleEvents: true, SystemEvents: true}
	case *Network:
		*p = Network{AllowedNetworks: []string{}}
	}
	return v
}

// Prefs returns the unit preferences of the section.
func (u Units) Prefs() weather.UnitPrefs {
	if p, ok := weather.Preset(u.Preset); ok {
		return p
	}
	return u.UnitPrefs
}

// Querier reads settings, inside or outside a transaction.
type Querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Get reads a section.
func Get[T Section](ctx context.Context, q Querier) (T, error) {
	v := Default[T]()
	var raw string
	var secret bool
	err := q.QueryRowContext(ctx, `SELECT value, secret IS NOT NULL FROM settings WHERE section = ?`, Name[T]()).Scan(&raw, &secret)
	if errors.Is(err, sql.ErrNoRows) {
		return v, nil
	}
	if err != nil {
		return v, err
	}
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return v, err
	}
	switch p := any(&v).(type) {
	case *Pulse:
		p.Credentials, p.ClearCredentials, p.HasCredentials = "", false, secret
	}
	return v, nil
}

// sealContext binds a section's secret to the section.
func sealContext(section string) []byte { return []byte("settings:" + section) }

// Secret returns the stored secret of a section, or "".
func Secret[T Section](ctx context.Context, st *store.Store) (string, error) {
	var sealed []byte
	err := st.Read().QueryRowContext(ctx, `SELECT secret FROM settings WHERE section = ?`, Name[T]()).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) || err == nil && len(sealed) == 0 {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	plain, err := st.Keys.Open(store.KeySecret, sealContext(Name[T]()), sealed)
	return string(plain), err
}

// Put replaces a section. check sees the current value in the same
// transaction.
func Put[T Section](ctx context.Context, st *store.Store, v T, check func(T) error) (T, error) {
	if err := validate(v); err != nil {
		return v, err
	}
	var secret []byte
	clear := false
	newSecret := ""
	switch p := any(&v).(type) {
	case *Pulse:
		newSecret, clear = p.Credentials, p.ClearCredentials
		p.Credentials, p.ClearCredentials, p.HasCredentials = "", false, false
	case *Units:
		if pre, ok := weather.Preset(p.Preset); ok {
			p.UnitPrefs = pre
		}
	}
	if newSecret != "" {
		sealed, err := st.Keys.Seal(store.KeySecret, sealContext(Name[T]()), []byte(newSecret))
		if err != nil {
			return v, err
		}
		secret = sealed
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return v, err
	}
	err = st.Tx(ctx, "settings.put", func(tx *sqlitedb.Tx) error {
		cur, err := Get[T](ctx, tx)
		if err != nil {
			return err
		}
		if check != nil {
			if err := check(cur); err != nil {
				return err
			}
		}
		// Pulse accepts no connection without credentials: enabling it
		// needs a .creds file, stored or given now.
		if p, ok := any(v).(Pulse); ok && p.Enabled && secret == nil {
			var stored bool
			if err := tx.QueryRowContext(ctx, `SELECT COALESCE(secret IS NOT NULL, 0) FROM settings WHERE section = ?`, Name[T]()).Scan(&stored); err != nil &&
				!errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if !stored || clear {
				var bad apperr.Validation
				bad.Check(false, "credentials", "Pulse needs a NATS credentials file for Cirrus: give one to enable publishing")
				return bad.Err()
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (section, value, updated_at) VALUES (?, ?, ?)
			ON CONFLICT (section) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, Name[T](), string(raw), tx.NowMillis()); err != nil {
			return err
		}
		if secret != nil || clear {
			if _, err := tx.ExecContext(ctx, `UPDATE settings SET secret = ? WHERE section = ?`, secret, Name[T]()); err != nil {
				return err
			}
		}
		details := map[string]any{}
		if secret != nil {
			details["secret"] = "replaced"
		} else if clear {
			details["secret"] = "removed"
		}
		return st.Record(ctx, tx, store.Change{Kind: "settings", Action: "update", ID: Name[T](), Name: Name[T](), Details: details})
	})
	if err != nil {
		return v, err
	}
	return Get[T](ctx, st.Read())
}

// credsProblem says what is wrong with a .creds file for Pulse, or "".
func credsProblem(creds string) string {
	if _, err := jwt.ParseDecoratedJWT([]byte(creds)); err != nil || !strings.Contains(creds, "-----BEGIN NATS USER JWT-----") {
		return "must be a NATS .creds file, with the user's JWT and NKEY seed"
	}
	if _, err := jwt.ParseDecoratedNKey([]byte(creds)); err != nil {
		return "has no user NKEY seed; paste the whole .creds file"
	}
	if _, err := pulse.ClientIDFromCreds([]byte(creds)); err != nil {
		return "is not one Pulse issued: its user JWT has no pulse-client tag"
	}
	return ""
}

func validate(in any) error {
	var v apperr.Validation
	switch s := in.(type) {
	case General:
		_, err := weather.LoadZone(s.Timezone)
		v.Check(err == nil && s.Timezone != "", "timezone", "%q is not an IANA time zone such as Europe/Vilnius", s.Timezone)
		v.Check(strings.TrimSpace(s.ServiceName) != "", "service_name", "must not be empty")
		v.Check(s.Contact == "" || validContact(s.Contact), "contact", "must be an email address or an https URL")
	case Units:
		if s.Preset == "custom" {
			if err := s.UnitPrefs.Validate(); err != nil {
				v.Check(false, "units", "%s", err.Error())
			}
		} else {
			_, ok := weather.Preset(s.Preset)
			v.Check(ok, "preset", "must be metric, imperial, canonical or custom")
		}
	case Pulse:
		u, err := url.Parse(s.URL)
		v.Check(!s.Enabled || err == nil && (u.Scheme == "nats" || u.Scheme == "tls" || u.Scheme == "ws" || u.Scheme == "wss") && u.Host != "" && u.User == nil,
			"url", "must be a URL such as nats://pulse.example.com:4222, without a password")
		v.Check(validPrefix(s.Prefix), "prefix", "must be two or more lowercase subject tokens such as evt.cirrus, without wildcards")
		if s.Credentials != "" {
			v.Check(credsProblem(s.Credentials) == "", "credentials", "%s", credsProblem(s.Credentials))
		}
		v.Check(s.Credentials == "" || !s.ClearCredentials, "clear_credentials", "give new credentials or remove them, not both")
		v.Check(s.CA == "" || strings.Contains(s.CA, "-----BEGIN CERTIFICATE-----"), "ca", "must be a PEM certificate")
	case Network:
		for _, n := range s.AllowedNetworks {
			v.Check(validPrefixCIDR(n), "allowed_networks", "%q is not a range such as 10.0.0.0/8", n)
		}
	}
	return v.Err()
}

// validContact accepts an email address or an http(s) URL, without
// characters that would break a User-Agent header.
func validContact(s string) bool {
	if strings.ContainsAny(s, "()\r\n\"") {
		return false
	}
	if u, err := url.Parse(s); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" {
		return true
	}
	at := strings.IndexByte(s, '@')
	return at > 0 && at < len(s)-3 && !strings.ContainsAny(s, " /") && strings.Contains(s[at:], ".")
}

// validPrefix checks a Pulse subject prefix: lowercase tokens without
// wildcards, at least two (evt.<domain>).
func validPrefix(p string) bool {
	tokens := strings.Split(p, ".")
	if len(tokens) < 2 {
		return false
	}
	for _, t := range tokens {
		if t == "" {
			return false
		}
		for _, r := range t {
			if !tokenRune(r) {
				return false
			}
		}
	}
	return true
}

// Zone returns the configured zone of General, UTC if it is invalid.
func (g General) Zone() *time.Location {
	loc, err := weather.LoadZone(g.Timezone)
	if err != nil {
		return time.UTC
	}
	return loc
}

func validPrefixCIDR(s string) bool {
	_, err := netip.ParsePrefix(s)
	return err == nil
}

// tokenRune reports whether r may appear in a subject token.
func tokenRune(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-'
}
