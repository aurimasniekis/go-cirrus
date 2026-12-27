package catalog

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"github.com/aurimasniekis/go-x/apperr"
	"github.com/aurimasniekis/go-x/sqlitedb"
	"github.com/aurimasniekis/go-x/ulid"

	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/settings"
	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
)

// Location kinds and privacy levels.
const (
	KindSaved     = "saved"
	KindTemporary = "temporary"

	PrivacyExact       = "exact"
	PrivacyApproximate = "approximate"
	PrivacyPrivate     = "private"
)

// Location is a place weather is collected for.
type Location struct {
	ID          string   `json:"id"`
	Slug        string   `json:"slug"`
	Aliases     []string `json:"aliases"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Latitude    float64  `json:"latitude"`
	Longitude   float64  `json:"longitude"`
	Elevation   *float64 `json:"elevation,omitempty" doc:"Metres above sea level"`
	Timezone    string   `json:"timezone"`
	Country     string   `json:"country" doc:"ISO 3166-1 alpha-2"`
	Admin       string   `json:"admin"`
	Kind        string   `json:"kind" enum:"saved,temporary"`
	Privacy     string   `json:"privacy" enum:"exact,approximate,private" doc:"exact: coordinates may be shown to clients; approximate: rounded to about 1 km; private: never shown outside management"`
	Tags        []string `json:"tags"`
	Collect     bool     `json:"collect" doc:"Collect weather for this location"`
	// Sources lists, per capability, provider slugs in order of preference;
	// the first available one answers, the next ones are fallbacks.
	Sources map[provider.Capability][]string `json:"sources"`
	// Collection lists, per provider slug, what is collected from it;
	// providers not listed collect everything they offer for the location.
	Collection map[string][]provider.Capability `json:"collection"`
	Position   int                              `json:"position"`
	ExpiresAt  *time.Time                       `json:"expires_at,omitempty"`
	RemovedAt  *time.Time                       `json:"removed_at,omitempty"`
	CreatedAt  time.Time                        `json:"created_at"`
	UpdatedAt  time.Time                        `json:"updated_at"`
	Version    int64                            `json:"version"`
	Bindings   []Binding                        `json:"bindings"`
}

// VersionOf implements the API's versioned resources.
func (l Location) VersionOf() any { return l.Version }

// Zone returns the location's time zone.
func (l Location) Zone() *time.Location { return weather.ZoneOr(l.Timezone) }

// Binding is what a provider calls a location.
type Binding struct {
	ProviderID string   `json:"provider_id"`
	Provider   string   `json:"provider" doc:"Provider slug"`
	Kind       string   `json:"kind" enum:"place,station,region"`
	Code       string   `json:"code"`
	Name       string   `json:"name"`
	Latitude   *float64 `json:"latitude,omitempty"`
	Longitude  *float64 `json:"longitude,omitempty"`
	DistanceM  *float64 `json:"distance_m,omitempty" doc:"Distance from the location"`
	Auto       bool     `json:"auto" doc:"Chosen by Cirrus (nearest); false: chosen by hand"`
}

// LocationInput creates or changes a location.
type LocationInput struct {
	Slug        string                           `json:"slug,omitempty" maxLength:"63" doc:"Defaults to one made from the name"`
	Name        string                           `json:"name" minLength:"1" maxLength:"100"`
	Description string                           `json:"description,omitempty" maxLength:"1000"`
	Latitude    float64                          `json:"latitude" minimum:"-90" maximum:"90"`
	Longitude   float64                          `json:"longitude" minimum:"-180" maximum:"180"`
	Elevation   *float64                         `json:"elevation,omitempty"`
	Timezone    string                           `json:"timezone,omitempty" doc:"IANA zone; defaults to the general setting"`
	Country     string                           `json:"country,omitempty" doc:"ISO 3166-1 alpha-2; found from the coordinates in Europe"`
	Admin       string                           `json:"admin,omitempty" maxLength:"100"`
	Kind        string                           `json:"kind,omitempty" enum:"saved,temporary"`
	Privacy     string                           `json:"privacy,omitempty" enum:"exact,approximate,private"`
	Tags        []string                         `json:"tags,omitempty"`
	Collect     *bool                            `json:"collect,omitempty"`
	Sources     map[provider.Capability][]string `json:"sources,omitempty"`
	Collection  map[string][]provider.Capability `json:"collection,omitempty"`
	Position    *int                             `json:"position,omitempty"`
}

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

// ValidSlug reports whether s is a slug.
func ValidSlug(s string) bool { return slugRe.MatchString(s) }

// Slugify makes a slug from a name: Šiauliai becomes siauliai.
func Slugify(s string) string {
	plain, _, err := transform.String(transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC), s)
	if err != nil {
		plain = s
	}
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(plain) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case r == 'ł':
			b.WriteByte('l')
			dash = false
		default:
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 40 {
		out = strings.Trim(out[:40], "-")
	}
	if out == "" {
		out = "location"
	}
	return out
}

const locationCols = `id, slug, name, description, latitude, longitude, elevation, timezone, country, admin, kind, privacy, tags, collect,
	sources, collection, position, expires_at, removed_at, created_at, updated_at, version`

func scanLocation(r interface{ Scan(...any) error }) (Location, error) {
	var l Location
	var elev sql.NullFloat64
	var tags, sources, collection string
	var expires, removed, created, updated int64
	if err := r.Scan(&l.ID, &l.Slug, &l.Name, &l.Description, &l.Latitude, &l.Longitude, &elev, &l.Timezone, &l.Country, &l.Admin,
		&l.Kind, &l.Privacy, &tags, &l.Collect, &sources, &collection, &l.Position, &expires, &removed, &created, &updated, &l.Version); err != nil {
		return l, err
	}
	if elev.Valid {
		l.Elevation = &elev.Float64
	}
	l.Tags, l.Sources, l.Collection = []string{}, map[provider.Capability][]string{}, map[string][]provider.Capability{}
	for _, f := range []struct {
		raw string
		v   any
	}{{tags, &l.Tags}, {sources, &l.Sources}, {collection, &l.Collection}} {
		if err := json.Unmarshal([]byte(f.raw), f.v); err != nil {
			return l, err
		}
	}
	l.ExpiresAt, l.RemovedAt = ms(expires), ms(removed)
	l.CreatedAt, l.UpdatedAt = time.UnixMilli(created).UTC(), time.UnixMilli(updated).UTC()
	l.Aliases, l.Bindings = []string{}, []Binding{}
	return l, nil
}

// LocationFilter narrows Locations.
type LocationFilter struct {
	IncludeRemoved bool
	// Kind is saved, temporary or "" for both.
	Kind string
	IDs  []string
}

// Locations lists locations, by position then name.
func (c *Catalog) Locations(ctx context.Context, f LocationFilter) ([]Location, error) {
	q := `SELECT ` + locationCols + ` FROM locations WHERE 1 = 1`
	var args []any
	if !f.IncludeRemoved {
		q += ` AND removed_at = 0`
	}
	if f.Kind != "" {
		q += ` AND kind = ?`
		args = append(args, f.Kind)
	}
	rows, err := c.st.Read().QueryContext(ctx, q+` ORDER BY position, name`, args...)
	list, err := store.Collect(rows, err, func(r *sql.Rows) (Location, error) { return scanLocation(r) })
	if err != nil {
		return nil, err
	}
	if f.IDs != nil {
		list = slices.DeleteFunc(list, func(l Location) bool { return !slices.Contains(f.IDs, l.ID) })
	}
	return list, c.fillAll(ctx, list)
}

func (c *Catalog) fillAll(ctx context.Context, list []Location) error {
	idx := map[string]int{}
	for i := range list {
		idx[list[i].ID] = i
	}
	rows, err := c.st.Read().QueryContext(ctx, `SELECT alias, location_id FROM location_aliases ORDER BY alias`)
	type alias struct{ alias, loc string }
	aliases, err := store.Collect(rows, err, func(r *sql.Rows) (alias, error) {
		var a alias
		return a, r.Scan(&a.alias, &a.loc)
	})
	if err != nil {
		return err
	}
	for _, a := range aliases {
		if i, ok := idx[a.loc]; ok {
			list[i].Aliases = append(list[i].Aliases, a.alias)
		}
	}
	rows, err = c.st.Read().QueryContext(ctx, `SELECT b.location_id, b.provider_id, p.slug, b.kind, b.code, b.name, b.latitude, b.longitude,
		b.distance_m, b.auto FROM location_bindings b JOIN providers p ON p.id = b.provider_id ORDER BY p.slug, b.kind, b.code`)
	type bind struct {
		loc string
		b   Binding
	}
	binds, err := store.Collect(rows, err, func(r *sql.Rows) (bind, error) {
		var x bind
		var lat, lon, dist sql.NullFloat64
		err := r.Scan(&x.loc, &x.b.ProviderID, &x.b.Provider, &x.b.Kind, &x.b.Code, &x.b.Name, &lat, &lon, &dist, &x.b.Auto)
		x.b.Latitude, x.b.Longitude, x.b.DistanceM = nullPtr(lat), nullPtr(lon), nullPtr(dist)
		return x, err
	})
	if err != nil {
		return err
	}
	for _, b := range binds {
		if i, ok := idx[b.loc]; ok {
			list[i].Bindings = append(list[i].Bindings, b.b)
		}
	}
	return nil
}

func nullPtr(n sql.NullFloat64) *float64 {
	if !n.Valid {
		return nil
	}
	return &n.Float64
}

// Location returns a location by ID, slug or alias, removed ones included.
func (c *Catalog) Location(ctx context.Context, ref string) (Location, error) {
	l, err := scanLocation(c.st.Read().QueryRowContext(ctx, `SELECT `+locationCols+` FROM locations
		WHERE id = ?1 OR slug = ?1 OR id = (SELECT location_id FROM location_aliases WHERE alias = ?1)`, ref))
	if errors.Is(err, sql.ErrNoRows) {
		return l, apperr.New(apperr.CodeNotFound, "location %q not found", ref)
	}
	if err != nil {
		return l, err
	}
	list := []Location{l}
	err = c.fillAll(ctx, list)
	return list[0], err
}

// ActiveLocation is Location without removed ones.
func (c *Catalog) ActiveLocation(ctx context.Context, ref string) (Location, error) {
	l, err := c.Location(ctx, ref)
	if err == nil && l.RemovedAt != nil {
		return l, apperr.New(apperr.CodeNotFound, "location %q was removed", ref)
	}
	return l, err
}

func (c *Catalog) normalize(ctx context.Context, in *LocationInput) error {
	var v apperr.Validation
	in.Name = strings.TrimSpace(in.Name)
	if in.Slug == "" {
		in.Slug = Slugify(in.Name)
	}
	in.Slug = strings.TrimSpace(strings.ToLower(in.Slug))
	v.Check(in.Name != "" && len(in.Name) <= 100, "name", "1 to 100 characters")
	v.Check(ValidSlug(in.Slug), "slug", "must be lowercase letters, digits, - or _")
	v.Check(weather.ValidCoordinates(in.Latitude, in.Longitude), "latitude", "coordinates out of range")
	if in.Timezone == "" {
		g, err := settings.Get[settings.General](ctx, c.st.Read())
		if err != nil {
			return err
		}
		in.Timezone = g.Timezone
	}
	_, err := weather.LoadZone(in.Timezone)
	v.Check(err == nil, "timezone", "%q is not an IANA time zone such as Europe/Vilnius", in.Timezone)
	in.Country = strings.ToUpper(strings.TrimSpace(in.Country))
	if in.Country == "" {
		in.Country = c.countryOf(in.Latitude, in.Longitude)
	}
	v.Check(in.Country == "" || len(in.Country) == 2, "country", "must be a two-letter code")
	if in.Kind == "" {
		in.Kind = KindSaved
	}
	v.Check(in.Kind == KindSaved || in.Kind == KindTemporary, "kind", "saved or temporary")
	if in.Privacy == "" {
		in.Privacy = PrivacyApproximate
	}
	v.Check(slices.Contains([]string{PrivacyExact, PrivacyApproximate, PrivacyPrivate}, in.Privacy), "privacy", "exact, approximate or private")
	if in.Tags == nil {
		in.Tags = []string{}
	}
	for i, t := range in.Tags {
		in.Tags[i] = strings.TrimSpace(t)
		v.Check(in.Tags[i] != "" && len(in.Tags[i]) <= 50, "tags", "tags are 1 to 50 characters")
	}
	provs, err := c.Providers(ctx)
	if err != nil {
		return err
	}
	bySlug := map[string]Provider{}
	for _, p := range provs {
		bySlug[p.Slug] = p
	}
	if in.Sources == nil {
		in.Sources = map[provider.Capability][]string{}
	}
	for cap, list := range in.Sources {
		for _, slug := range list {
			p, ok := bySlug[slug]
			v.Check(ok, "sources", "provider %q not found", slug)
			v.Check(!ok || p.Info.Has(cap), "sources", "%s does not offer %s", slug, cap)
		}
	}
	if in.Collection == nil {
		in.Collection = map[string][]provider.Capability{}
	}
	for slug, caps := range in.Collection {
		p, ok := bySlug[slug]
		v.Check(ok, "collection", "provider %q not found", slug)
		for _, cap := range caps {
			v.Check(!ok || p.Info.Has(cap), "collection", "%s does not offer %s", slug, cap)
		}
	}
	return v.Err()
}

// countryOf guesses the country of a point from the warning areas of any
// provider that can locate them.
func (c *Catalog) countryOf(lat, lon float64) string {
	for _, info := range c.registry.Infos() {
		a, _ := c.registry.Get(info.Type)
		cl, err := a.Open(provider.Deps{Info: info, Fetch: c.fetch})
		if err != nil {
			continue
		}
		if loc, ok := cl.(provider.RegionLocator); ok {
			for _, r := range loc.Locate(lat, lon) {
				if r.Country != "" {
					return r.Country
				}
			}
		}
	}
	return ""
}

func locJSON(in LocationInput) (tags, sources, collection string, err error) {
	var b []byte
	if b, err = json.Marshal(in.Tags); err != nil {
		return
	}
	tags = string(b)
	if b, err = json.Marshal(in.Sources); err != nil {
		return
	}
	sources = string(b)
	b, err = json.Marshal(in.Collection)
	return tags, sources, string(b), err
}

// CreateLocation adds a location. A removed location with the same slug is
// brought back with its history.
func (c *Catalog) CreateLocation(ctx context.Context, in LocationInput) (Location, error) {
	if err := c.normalize(ctx, &in); err != nil {
		return Location{}, err
	}
	tags, sources, collection, err := locJSON(in)
	if err != nil {
		return Location{}, err
	}
	collect := in.Collect == nil || *in.Collect
	expires := int64(0)
	if in.Kind == KindTemporary {
		col, err := settings.Get[settings.Collection](ctx, c.st.Read())
		if err != nil {
			return Location{}, err
		}
		expires = time.Now().Add(time.Duration(col.TemporaryHours) * time.Hour).UnixMilli()
	}
	var id string
	err = c.st.Tx(ctx, "location.create", func(tx *sqlitedb.Tx) error {
		now := tx.NowMillis()
		var removed int64
		var version int64
		err := tx.QueryRowContext(ctx, `SELECT id, removed_at, version FROM locations WHERE slug = ?`, in.Slug).Scan(&id, &removed, &version)
		if errors.Is(err, sql.ErrNoRows) {
			// The slug may be a former slug of a removed location: that
			// location comes back under it, with its history, and its
			// later slug becomes an alias.
			var cur string
			aerr := tx.QueryRowContext(ctx, `SELECT l.id, l.slug, l.removed_at, l.version FROM location_aliases a JOIN locations l ON l.id = a.location_id
				WHERE a.alias = ?`, in.Slug).Scan(&id, &cur, &removed, &version)
			switch {
			case aerr == nil && removed == 0:
				return apperr.New(apperr.CodeAlreadyExists, "%q is an alias of another location", in.Slug)
			case aerr == nil:
				if _, err := tx.ExecContext(ctx, `DELETE FROM location_aliases WHERE alias = ?`, in.Slug); err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, `INSERT INTO location_aliases (alias, location_id) VALUES (?, ?) ON CONFLICT DO NOTHING`,
					cur, id); err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, `UPDATE locations SET slug = ? WHERE id = ?`, in.Slug, id); err != nil {
					return err
				}
				err = nil
			case !errors.Is(aerr, sql.ErrNoRows):
				return aerr
			}
		}
		switch {
		case err == nil && removed == 0:
			return apperr.New(apperr.CodeAlreadyExists, "a location with slug %q exists", in.Slug)
		case err == nil:
			if _, err := tx.ExecContext(ctx, `UPDATE locations SET name = ?, description = ?, latitude = ?, longitude = ?, elevation = ?, timezone = ?,
				country = ?, admin = ?, kind = ?, privacy = ?, tags = ?, collect = ?, sources = ?, collection = ?, expires_at = ?, removed_at = 0,
				updated_at = ?, version = version + 1 WHERE id = ?`, in.Name, in.Description, in.Latitude, in.Longitude, in.Elevation, in.Timezone,
				in.Country, in.Admin, in.Kind, in.Privacy, tags, collect, sources, collection, expires, now, id); err != nil {
				return err
			}
			if in.Position != nil {
				if _, err := tx.ExecContext(ctx, `UPDATE locations SET position = ? WHERE id = ?`, *in.Position, id); err != nil {
					return err
				}
			}
			return c.st.Record(ctx, tx, store.Change{Kind: "location", Action: "restore", ID: id, Name: in.Slug, Version: version + 1,
				Details: map[string]any{"kind": in.Kind}})
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		var alias string
		if tx.QueryRowContext(ctx, `SELECT location_id FROM location_aliases WHERE alias = ?`, in.Slug).Scan(&alias) == nil {
			return apperr.New(apperr.CodeAlreadyExists, "%q is an alias of another location", in.Slug)
		}
		if id, err = ulid.NewPrefixed("loc"); err != nil {
			return err
		}
		pos := 0
		if in.Position != nil {
			pos = *in.Position
		} else if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(position), 0) + 1 FROM locations`).Scan(&pos); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO locations (id, slug, name, description, latitude, longitude, elevation, timezone, country,
			admin, kind, privacy, tags, collect, sources, collection, position, expires_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, in.Slug, in.Name, in.Description, in.Latitude, in.Longitude,
			in.Elevation, in.Timezone, in.Country, in.Admin, in.Kind, in.Privacy, tags, collect, sources, collection, pos, expires, now, now); err != nil {
			return err
		}
		// Coordinates are personal data: the audit log keeps only the name.
		return c.st.Record(ctx, tx, store.Change{Kind: "location", Action: "create", ID: id, Name: in.Slug, Version: 1,
			Details: map[string]any{"kind": in.Kind, "country": in.Country}})
	})
	if err != nil {
		return Location{}, err
	}
	// Follows from the stored location, as after a move or a new binding below.
	if err := c.AutoBind(store.Unconfirmed(ctx), id); err != nil {
		c.log.Warn("binding stations failed", "location", in.Slug, "error", err)
	}
	c.changed()
	return c.Location(ctx, id)
}

// UpdateLocation changes a location. A new slug keeps the old one as an
// alias, so links and rules that name it keep working.
func (c *Catalog) UpdateLocation(ctx context.Context, ref string, in LocationInput, check func(Location) error) (Location, error) {
	cur, err := c.ActiveLocation(ctx, ref)
	if err != nil {
		return cur, err
	}
	if in.Slug == "" {
		in.Slug = cur.Slug
	}
	if in.Kind == "" {
		in.Kind = cur.Kind
	}
	if err := c.normalize(ctx, &in); err != nil {
		return cur, err
	}
	tags, sources, collection, err := locJSON(in)
	if err != nil {
		return cur, err
	}
	collect := cur.Collect
	if in.Collect != nil {
		collect = *in.Collect
	}
	pos := cur.Position
	if in.Position != nil {
		pos = *in.Position
	}
	moved := weather.Distance(cur.Latitude, cur.Longitude, in.Latitude, in.Longitude) > 50
	err = c.st.Tx(ctx, "location.update", func(tx *sqlitedb.Tx) error {
		now, err := scanLocation(tx.QueryRowContext(ctx, `SELECT `+locationCols+` FROM locations WHERE id = ?`, cur.ID))
		if err != nil {
			return err
		}
		now.Aliases, now.Bindings = cur.Aliases, cur.Bindings
		if check != nil {
			if err := check(now); err != nil {
				return err
			}
		}
		if in.Slug != now.Slug {
			var other string
			if tx.QueryRowContext(ctx, `SELECT id FROM locations WHERE slug = ?1 UNION SELECT location_id FROM location_aliases WHERE alias = ?1`,
				in.Slug).Scan(&other) == nil && other != cur.ID {
				return apperr.New(apperr.CodeAlreadyExists, "%q names another location", in.Slug)
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM location_aliases WHERE alias = ?`, in.Slug); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO location_aliases (alias, location_id) VALUES (?, ?)`, now.Slug, cur.ID); err != nil {
				return err
			}
		}
		kind := in.Kind
		ok, err := store.Changed(ctx, tx, `UPDATE locations SET slug = ?, name = ?, description = ?, latitude = ?, longitude = ?, elevation = ?,
			timezone = ?, country = ?, admin = ?, kind = ?, privacy = ?, tags = ?, collect = ?, sources = ?, collection = ?, position = ?,
			expires_at = CASE WHEN ? = 'saved' THEN 0 ELSE expires_at END, updated_at = ?, version = version + 1 WHERE id = ? AND version = ?`,
			in.Slug, in.Name, in.Description, in.Latitude, in.Longitude, in.Elevation, in.Timezone, in.Country, in.Admin, kind, in.Privacy,
			tags, collect, sources, collection, pos, kind, tx.NowMillis(), cur.ID, now.Version)
		if err != nil {
			return err
		}
		if !ok {
			return apperr.ErrConflict
		}
		if moved {
			// Automatic bindings follow the location; manual ones stay.
			if _, err := tx.ExecContext(ctx, `DELETE FROM location_bindings WHERE location_id = ? AND auto = 1`, cur.ID); err != nil {
				return err
			}
		}
		details := map[string]any{}
		if in.Slug != now.Slug {
			details["slug"] = map[string]string{"from": now.Slug, "to": in.Slug}
		}
		if moved {
			details["moved"] = true
		}
		return c.st.Record(ctx, tx, store.Change{Kind: "location", Action: "update", ID: cur.ID, Name: in.Slug, Version: now.Version + 1, Details: details})
	})
	if err != nil {
		return cur, err
	}
	if moved {
		if err := c.AutoBind(store.Unconfirmed(ctx), cur.ID); err != nil {
			c.log.Warn("binding stations failed", "location", in.Slug, "error", err)
		}
	}
	c.changed()
	return c.Location(ctx, cur.ID)
}

// RemoveLocation stops collecting for a location and hides it. Its history
// stays (deleted by retention, if configured, or by PurgeLocation).
func (c *Catalog) RemoveLocation(ctx context.Context, ref string) error {
	l, err := c.ActiveLocation(ctx, ref)
	if err != nil {
		return err
	}
	err = c.st.Tx(ctx, "location.delete", func(tx *sqlitedb.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE locations SET removed_at = ?, version = version + 1, updated_at = ? WHERE id = ?`,
			tx.NowMillis(), tx.NowMillis(), l.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM collection_jobs WHERE location_id = ?`, l.ID); err != nil {
			return err
		}
		return c.st.Record(ctx, tx, store.Change{Kind: "location", Action: "delete", ID: l.ID, Name: l.Slug, Details: map[string]any{"history": "kept"}})
	})
	if err != nil {
		return err
	}
	c.changed()
	return nil
}

// historyTables hold weather by location.
//
//nolint:gochecknoglobals // read-only table
var historyTables = []string{"observations", "forecast_snapshots", "daily_summaries", "air_quality", "weather_alert_locations", "weather_rule_states",
	"weather_rule_history"}

// PurgeLocation deletes a removed location and all its history.
func (c *Catalog) PurgeLocation(ctx context.Context, ref string) error {
	l, err := c.Location(ctx, ref)
	if err != nil {
		return err
	}
	if l.RemovedAt == nil {
		return apperr.New(apperr.CodePrecondition, "remove the location before deleting its history")
	}
	return c.st.Tx(ctx, "location.purge", func(tx *sqlitedb.Tx) error {
		for _, t := range historyTables {
			if _, err := tx.ExecContext(ctx, `DELETE FROM `+t+` WHERE location_id = ?`, l.ID); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM locations WHERE id = ?`, l.ID); err != nil {
			return err
		}
		return c.st.Record(ctx, tx, store.Change{Kind: "location", Action: "purge", ID: l.ID, Name: l.Slug, Details: map[string]any{"history": "deleted"}})
	})
}

// ExpireTemporary removes temporary locations past their time.
func (c *Catalog) ExpireTemporary(ctx context.Context) error {
	rows, err := c.st.Read().QueryContext(ctx, `SELECT id FROM locations WHERE kind = 'temporary' AND removed_at = 0 AND expires_at > 0 AND expires_at < ?`,
		time.Now().UnixMilli())
	ids, err := store.Collect(rows, err, func(r *sql.Rows) (string, error) {
		var id string
		return id, r.Scan(&id)
	})
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := c.RemoveLocation(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// BindInput chooses a provider's place, station or region by hand.
type BindInput struct {
	Provider string `json:"provider" doc:"Provider slug"`
	Kind     string `json:"kind" enum:"place,station,region"`
	// Code is the provider's code; empty returns the binding to automatic.
	Code string `json:"code" doc:"Station, place or region code; empty: choose automatically again"`
}

// Bind sets a manual binding (or, with an empty code, an automatic one).
func (c *Catalog) Bind(ctx context.Context, ref string, in BindInput) (Location, error) {
	l, err := c.ActiveLocation(ctx, ref)
	if err != nil {
		return l, err
	}
	p, err := c.Provider(ctx, in.Provider)
	if err != nil {
		return l, err
	}
	if !slices.Contains([]string{"place", "station", "region"}, in.Kind) {
		return l, apperr.New(apperr.CodeInvalid, "kind must be place, station or region")
	}
	var site *Site
	if in.Code != "" && in.Kind != "region" {
		s, err := c.site(ctx, p.ID, in.Kind, in.Code)
		if err != nil {
			return l, err
		}
		site = &s
	}
	err = c.st.Tx(ctx, "location.bind", func(tx *sqlitedb.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM location_bindings WHERE location_id = ? AND provider_id = ? AND kind = ?`, l.ID, p.ID, in.Kind); err != nil {
			return err
		}
		if in.Code != "" {
			var lat, lon, dist any
			name := in.Code
			if site != nil {
				lat, lon, name = site.Latitude, site.Longitude, site.Name
				dist = weather.Distance(l.Latitude, l.Longitude, site.Latitude, site.Longitude)
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO location_bindings (location_id, provider_id, kind, code, name, latitude, longitude,
				distance_m, auto, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, ?)`, l.ID, p.ID, in.Kind, in.Code, name, lat, lon, dist, tx.NowMillis()); err != nil {
				return err
			}
		}
		return c.st.Record(ctx, tx, store.Change{Kind: "location", Action: "bind", ID: l.ID, Name: l.Slug, Version: l.Version,
			Details: map[string]any{"provider": p.Slug, "kind": in.Kind, "code": in.Code}})
	})
	if err != nil {
		return l, err
	}
	if in.Code == "" {
		if err := c.AutoBind(store.Unconfirmed(ctx), l.ID); err != nil {
			return l, err
		}
	}
	c.changed()
	return c.Location(ctx, l.ID)
}

// Site is a provider's station or forecast place.
type Site struct {
	ProviderID string   `json:"provider_id"`
	Kind       string   `json:"kind" enum:"place,station"`
	Code       string   `json:"code"`
	Name       string   `json:"name"`
	Latitude   float64  `json:"latitude"`
	Longitude  float64  `json:"longitude"`
	Elevation  *float64 `json:"elevation,omitempty"`
	Country    string   `json:"country,omitempty"`
	Admin      string   `json:"admin,omitempty"`
	DistanceM  float64  `json:"distance_m,omitempty"`
}

func (c *Catalog) site(ctx context.Context, providerID, kind, code string) (Site, error) {
	s := Site{ProviderID: providerID, Kind: kind, Code: code}
	var elev sql.NullFloat64
	err := c.st.Read().QueryRowContext(ctx, `SELECT name, latitude, longitude, elevation, country, admin FROM provider_sites
		WHERE provider_id = ? AND kind = ? AND code = ?`, providerID, kind, code).Scan(&s.Name, &s.Latitude, &s.Longitude, &elev, &s.Country, &s.Admin)
	if errors.Is(err, sql.ErrNoRows) {
		return s, apperr.New(apperr.CodeNotFound, "the provider has no %s %q (its list may not be loaded yet)", kind, code)
	}
	s.Elevation = nullPtr(elev)
	return s, err
}

// Sites lists a provider's stations or places, nearest to a point first
// when one is given.
func (c *Catalog) Sites(ctx context.Context, providerID, kind string, near *[2]float64, limit int) ([]Site, error) {
	rows, err := c.st.Read().QueryContext(ctx, `SELECT code, name, latitude, longitude, elevation, country, admin FROM provider_sites
		WHERE provider_id = ? AND kind = ?`, providerID, kind)
	list, err := store.Collect(rows, err, func(r *sql.Rows) (Site, error) {
		s := Site{ProviderID: providerID, Kind: kind}
		var elev sql.NullFloat64
		err := r.Scan(&s.Code, &s.Name, &s.Latitude, &s.Longitude, &elev, &s.Country, &s.Admin)
		s.Elevation = nullPtr(elev)
		return s, err
	})
	if err != nil {
		return nil, err
	}
	if near != nil {
		for i := range list {
			list[i].DistanceM = math.Round(weather.Distance(near[0], near[1], list[i].Latitude, list[i].Longitude))
		}
		sort.Slice(list, func(i, j int) bool { return list[i].DistanceM < list[j].DistanceM })
	} else {
		sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	}
	if limit > 0 && len(list) > limit {
		list = list[:limit]
	}
	return list, nil
}

// RefreshSites reloads the stations and places of an instance whose client
// lists them, and reports how many it stored.
func (c *Catalog) RefreshSites(ctx context.Context, p Provider) (int, error) {
	cl, err := c.Client(ctx, p)
	if err != nil {
		return 0, err
	}
	var sites []Site
	if sl, ok := cl.(provider.StationLister); ok {
		list, err := sl.Stations(ctx)
		if err != nil {
			return 0, err
		}
		for _, s := range list {
			sites = append(sites, Site{Kind: "station", Code: s.Code, Name: s.Name, Latitude: s.Latitude, Longitude: s.Longitude, Elevation: s.Elevation})
		}
	}
	if pl, ok := cl.(provider.PlaceLister); ok {
		list, err := pl.Places(ctx)
		if err != nil {
			return 0, err
		}
		for _, s := range list {
			sites = append(sites, Site{Kind: "place", Code: s.Code, Name: s.Name, Latitude: s.Latitude, Longitude: s.Longitude, Elevation: s.Elevation,
				Country: s.Country, Admin: s.Admin})
		}
	}
	if sites == nil {
		return 0, nil
	}
	return len(sites), c.storeSites(ctx, p.ID, sites)
}

// sitesBatch bounds the rows written in one transaction, so a list of
// thousands of places does not hold the database's single writer.
const sitesBatch = 200

// storeSites brings a provider's stored sites in line with list: new and
// changed sites are written in short batches, unchanged ones are left
// alone, and sites the provider no longer lists are deleted (bindings to
// them stay until rebound, so history keeps its station code).
func (c *Catalog) storeSites(ctx context.Context, providerID string, list []Site) error {
	type key struct{ kind, code string }
	rows, err := c.st.Read().QueryContext(ctx, `SELECT kind, code, name, latitude, longitude, elevation, country, admin FROM provider_sites
		WHERE provider_id = ?`, providerID)
	stored, err := store.Collect(rows, err, func(r *sql.Rows) (Site, error) {
		var s Site
		var elev sql.NullFloat64
		err := r.Scan(&s.Kind, &s.Code, &s.Name, &s.Latitude, &s.Longitude, &elev, &s.Country, &s.Admin)
		if elev.Valid {
			s.Elevation = &elev.Float64
		}
		return s, err
	})
	if err != nil {
		return err
	}
	old := make(map[key]Site, len(stored))
	for _, s := range stored {
		old[key{s.Kind, s.Code}] = s
	}
	same := func(a, b Site) bool {
		ea, eb := a.Elevation != nil, b.Elevation != nil
		return a.Name == b.Name && a.Latitude == b.Latitude && a.Longitude == b.Longitude && a.Country == b.Country && a.Admin == b.Admin &&
			ea == eb && (!ea || *a.Elevation == *b.Elevation)
	}
	var changed []Site
	seen := map[key]bool{}
	for _, s := range list {
		k := key{s.Kind, s.Code}
		if !weather.ValidCoordinates(s.Latitude, s.Longitude) || s.Code == "" || seen[k] {
			continue
		}
		seen[k] = true
		if o, ok := old[k]; !ok || !same(o, s) {
			changed = append(changed, s)
		}
	}
	var gone []key
	for k := range old {
		if !seen[k] {
			gone = append(gone, k)
		}
	}
	for len(changed) > 0 || len(gone) > 0 {
		n := min(len(changed), sitesBatch)
		batch := changed[:n]
		changed = changed[n:]
		m := min(len(gone), sitesBatch-n)
		del := gone[:m]
		gone = gone[m:]
		err := c.st.Tx(ctx, "provider.sites", func(tx *sqlitedb.Tx) error {
			now := tx.NowMillis()
			for _, s := range batch {
				if _, err := tx.ExecContext(ctx, `INSERT INTO provider_sites (provider_id, kind, code, name, latitude, longitude, elevation, country,
					admin, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (provider_id, kind, code) DO UPDATE SET name = excluded.name,
					latitude = excluded.latitude, longitude = excluded.longitude, elevation = excluded.elevation, country = excluded.country,
					admin = excluded.admin, updated_at = excluded.updated_at`, providerID, s.Kind, s.Code, s.Name, s.Latitude, s.Longitude,
					s.Elevation, s.Country, s.Admin, now); err != nil {
					return err
				}
			}
			for _, k := range del {
				if _, err := tx.ExecContext(ctx, `DELETE FROM provider_sites WHERE provider_id = ? AND kind = ? AND code = ?`,
					providerID, k.kind, k.code); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// AutoBind chooses, for every usable provider, the nearest station and
// place and the warning areas of a location, where no manual choice exists.
func (c *Catalog) AutoBind(ctx context.Context, locationID string) error {
	l, err := c.Location(ctx, locationID)
	if err != nil {
		return err
	}
	col, err := settings.Get[settings.Collection](ctx, c.st.Read())
	if err != nil {
		return err
	}
	provs, err := c.Providers(ctx)
	if err != nil {
		return err
	}
	manual := map[string]bool{}
	for _, b := range l.Bindings {
		if !b.Auto {
			manual[b.ProviderID+"/"+b.Kind] = true
		}
	}
	type row struct {
		providerID, kind, code, name string
		lat, lon, dist               *float64
	}
	var rows []row
	var cleared []string
	for _, p := range provs {
		if !p.Usable || !p.Info.CoversPoint(l.Latitude, l.Longitude, l.Country) {
			continue
		}
		cl, err := c.Client(ctx, p)
		if err != nil {
			continue
		}
		_, stations := cl.(provider.StationLister)
		_, places := cl.(provider.PlaceLister)
		for kind, has := range map[string]bool{"station": stations, "place": places} {
			if !has || manual[p.ID+"/"+kind] {
				continue
			}
			cleared = append(cleared, p.ID+"/"+kind)
			if kind == "station" && !col.AutoBindStations {
				continue
			}
			near, err := c.Sites(ctx, p.ID, kind, &[2]float64{l.Latitude, l.Longitude}, 1)
			if err != nil || len(near) == 0 {
				continue
			}
			s := near[0]
			if kind == "station" && s.DistanceM > float64(col.MaxStationKm)*1000 {
				continue
			}
			rows = append(rows, row{p.ID, kind, s.Code, s.Name, &s.Latitude, &s.Longitude, &s.DistanceM})
		}
		if rl, ok := cl.(provider.RegionLocator); ok && !manual[p.ID+"/region"] {
			cleared = append(cleared, p.ID+"/region")
			for _, r := range rl.Locate(l.Latitude, l.Longitude) {
				rows = append(rows, row{providerID: p.ID, kind: "region", code: r.Code, name: r.Name})
			}
		}
	}
	return c.st.Tx(ctx, "location.autobind", func(tx *sqlitedb.Tx) error {
		for _, k := range cleared {
			pid, kind, _ := strings.Cut(k, "/")
			if _, err := tx.ExecContext(ctx, `DELETE FROM location_bindings WHERE location_id = ? AND provider_id = ? AND kind = ? AND auto = 1`,
				l.ID, pid, kind); err != nil {
				return err
			}
		}
		for _, r := range rows {
			if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO location_bindings (location_id, provider_id, kind, code, name, latitude, longitude,
				distance_m, auto, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?)`, l.ID, r.providerID, r.kind, r.code, r.name, r.lat, r.lon, r.dist,
				tx.NowMillis()); err != nil {
				return err
			}
		}
		return nil
	})
}

// Target is what a provider needs to know of a location.
func (l Location) Target(providerID string) weather.Target {
	t := weather.Target{Latitude: l.Latitude, Longitude: l.Longitude, Elevation: l.Elevation, Timezone: l.Timezone, Country: l.Country}
	for _, b := range l.Bindings {
		if b.ProviderID != providerID {
			continue
		}
		switch b.Kind {
		case "station":
			t.Station = b.Code
		case "place":
			t.Place = b.Code
		case "region":
			if t.Region == "" {
				t.Region = b.Code
			}
		}
	}
	return t
}

// Regions returns the warning areas a provider assigned a location (its
// primary codes; see provider.RegionAliaser for the others).
func (l Location) Regions(providerID string) []string {
	var out []string
	for _, b := range l.Bindings {
		if b.ProviderID == providerID && b.Kind == "region" {
			out = append(out, b.Code)
		}
	}
	return out
}

// Collects reports whether a location collects a capability from an
// instance: the location collects, the instance is usable, enabled for the
// capability and covers the location, and the location does not leave it
// out.
func (l Location) Collects(p Provider, cap provider.Capability) bool {
	if !l.Collect || l.RemovedAt != nil || !p.Usable || !provider.Enabled(p.Info, p.Config, cap) ||
		!p.Info.CoversPoint(l.Latitude, l.Longitude, l.Country) {
		return false
	}
	if caps, ok := l.Collection[p.Slug]; ok {
		return slices.Contains(caps, cap)
	}
	return true
}

// Sources orders the instances that may answer a capability for a
// location: those the location names, in its order, then the others that
// cover it, by rank. Disabled and unusable instances are left out.
func (l Location) SourcesFor(cap provider.Capability, provs []Provider) []Provider {
	var out []Provider
	seen := map[string]bool{}
	for _, slug := range l.Sources[cap] {
		for _, p := range provs {
			if p.Slug == slug && l.Collects(p, cap) && !seen[p.ID] {
				out = append(out, p)
				seen[p.ID] = true
			}
		}
	}
	var rest []Provider
	for _, p := range provs {
		if !seen[p.ID] && l.Collects(p, cap) {
			rest = append(rest, p)
		}
	}
	sort.SliceStable(rest, func(i, j int) bool { return rest[i].Info.Rank[cap] > rest[j].Info.Rank[cap] })
	return append(out, rest...)
}

// PublicCoordinates returns the coordinates a location may show outside
// management: exact, rounded to 0.01° (about 1 km), or none.
func (l Location) PublicCoordinates(level string) (lat, lon *float64) {
	if l.Privacy == PrivacyPrivate || level == "hidden" {
		return nil, nil
	}
	if l.Privacy == PrivacyApproximate || level == PrivacyApproximate {
		a, b := math.Round(l.Latitude*100)/100, math.Round(l.Longitude*100)/100
		return &a, &b
	}
	a, b := l.Latitude, l.Longitude
	return &a, &b
}

// Temporary returns the temporary location of a point, creating it when
// needed and extending its life when it exists. Points are snapped to
// 0.01° (about 1 km) so nearby questions share one location and its
// collected data. Temporary locations are approximate: their coordinates
// are never disclosed more precisely than that.
//
// timezone is the point's IANA zone when the caller knows it (a geocoder
// does); otherwise a fixed offset from the longitude is used, which has no
// daylight saving time.
func (c *Catalog) Temporary(ctx context.Context, lat, lon float64, name, timezone string) (Location, error) {
	if !weather.ValidCoordinates(lat, lon) {
		return Location{}, apperr.New(apperr.CodeInvalid, "coordinates out of range")
	}
	lat, lon = math.Round(lat*100)/100, math.Round(lon*100)/100
	slug := tempSlug(lat, lon)
	if l, err := c.Location(ctx, slug); err == nil && l.RemovedAt == nil {
		col, err := settings.Get[settings.Collection](ctx, c.st.Read())
		if err != nil {
			return l, err
		}
		if l.Kind == KindTemporary {
			_, err = c.st.Exec(ctx, "location.extend", `UPDATE locations SET expires_at = ? WHERE id = ? AND kind = 'temporary'`,
				time.Now().Add(time.Duration(col.TemporaryHours)*time.Hour).UnixMilli(), l.ID)
		}
		return l, err
	}
	if strings.TrimSpace(name) == "" {
		name = fmt.Sprintf("%.2f, %.2f", lat, lon)
	}
	if len(name) > 100 {
		name = name[:100]
	}
	return c.CreateLocation(ctx, LocationInput{Slug: slug, Name: name, Latitude: lat, Longitude: lon, Kind: KindTemporary,
		Privacy: PrivacyApproximate, Timezone: cmp.Or(timezone, zoneGuess(lon))})
}

func tempSlug(lat, lon float64) string {
	ns, ew := "n", "e"
	if lat < 0 {
		ns, lat = "s", -lat
	}
	if lon < 0 {
		ew, lon = "w", -lon
	}
	return fmt.Sprintf("tmp-%04d%s-%05d%s", int(math.Round(lat*100)), ns, int(math.Round(lon*100)), ew)
}

// zoneGuess is the fixed UTC offset nearest a longitude, as an Etc zone.
func zoneGuess(lon float64) string {
	h := int(math.Round(lon / 15))
	if h == 0 {
		return "UTC"
	}
	// Etc zones have inverted signs.
	return fmt.Sprintf("Etc/GMT%+d", -h)
}
