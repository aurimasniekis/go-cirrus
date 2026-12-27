// Package catalog holds what Cirrus collects weather for and from: provider
// instances, locations, and the stations, places and warning areas that
// bind one to the other.
package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/aurimasniekis/go-x/apperr"
	"github.com/aurimasniekis/go-x/sqlitedb"
	"github.com/aurimasniekis/go-x/ulid"

	"github.com/aurimasniekis/go-cirrus/internal/fetch"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/settings"
	"github.com/aurimasniekis/go-cirrus/internal/store"
)

// Health of a provider instance.
const (
	HealthUnknown  = "unknown"
	HealthOK       = "ok"
	HealthDegraded = "degraded"
	HealthFailing  = "failing"
)

// failingAfter is how many failures in a row make an instance failing.
const failingAfter = 3

// Provider is a configured provider instance.
type Provider struct {
	ID      string          `json:"id"`
	Slug    string          `json:"slug"`
	Type    string          `json:"type"`
	Name    string          `json:"name"`
	Enabled bool            `json:"enabled"`
	Config  provider.Config `json:"config"`
	// HasAPIKey says a key is stored; the key itself is never returned.
	HasAPIKey       bool       `json:"has_api_key"`
	APIKeyHint      string     `json:"api_key_hint,omitempty" doc:"Last characters of the stored key"`
	TermsAcceptedAt *time.Time `json:"terms_accepted_at,omitempty"`
	TermsAcceptedBy string     `json:"terms_accepted_by,omitempty"`
	// Usable is false while something keeps the instance from being used:
	// disabled, a missing required key, or terms nobody accepted.
	Usable              bool       `json:"usable"`
	Problem             string     `json:"problem,omitempty" doc:"Why the instance cannot be used"`
	Health              string     `json:"health" enum:"unknown,ok,degraded,failing"`
	LastSuccessAt       *time.Time `json:"last_success_at,omitempty"`
	LastError           string     `json:"last_error,omitempty"`
	LastErrorAt         *time.Time `json:"last_error_at,omitempty"`
	ConsecutiveFailures int        `json:"consecutive_failures"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
	Version             int64      `json:"version"`
	// Info describes the adapter.
	Info provider.Info `json:"-"`
}

// VersionOf implements the API's versioned resources.
func (p Provider) VersionOf() any { return p.Version }

// ProviderInput creates or changes an instance.
type ProviderInput struct {
	Slug    string          `json:"slug,omitempty" maxLength:"63" doc:"Defaults to the type"`
	Type    string          `json:"type" doc:"Adapter type, such as open_meteo"`
	Name    string          `json:"name,omitempty" maxLength:"100" doc:"Defaults to the provider's name"`
	Enabled *bool           `json:"enabled,omitempty"`
	Config  provider.Config `json:"config"`
	// APIKey replaces the stored key; empty keeps it.
	APIKey      string `json:"api_key,omitempty" writeOnly:"true" maxLength:"500" doc:"Leave out to keep the stored key"`
	ClearAPIKey bool   `json:"clear_api_key,omitempty" writeOnly:"true"`
	// AcceptTerms records that the person making the request read and
	// accepted the provider's terms of service.
	AcceptTerms bool `json:"accept_terms,omitempty" doc:"I have read and accept the provider's terms of service (recorded with my name)"`
}

// Catalog is the store of providers and locations.
type Catalog struct {
	st       *store.Store
	registry *provider.Registry
	fetch    *fetch.Client
	log      *slog.Logger

	mu      sync.Mutex
	clients map[string]openClient
	// Changed is called after a provider or location changes (wake the
	// collector).
	Changed func()
}

type openClient struct {
	client  provider.Client
	version int64
}

// New returns a catalog.
func New(st *store.Store, reg *provider.Registry, f *fetch.Client, log *slog.Logger) *Catalog {
	return &Catalog{st: st, registry: reg, fetch: f, log: log, clients: map[string]openClient{}}
}

// Registry returns the adapters.
func (c *Catalog) Registry() *provider.Registry { return c.registry }

// Fetch returns the shared fetch client.
func (c *Catalog) Fetch() *fetch.Client { return c.fetch }

func (c *Catalog) changed() {
	if c.Changed != nil {
		c.Changed()
	}
}

const providerCols = `id, slug, type, name, enabled, config, secret IS NOT NULL, secret_hint, terms_accepted_at, terms_accepted_by,
	health, last_success_at, last_error, last_error_at, consecutive_failures, created_at, updated_at, version`

func ms(v int64) *time.Time {
	if v == 0 {
		return nil
	}
	t := time.UnixMilli(v).UTC()
	return &t
}

func (c *Catalog) scanProvider(r interface{ Scan(...any) error }) (Provider, error) {
	var p Provider
	var cfg string
	var accepted, success, errAt, created, updated int64
	if err := r.Scan(&p.ID, &p.Slug, &p.Type, &p.Name, &p.Enabled, &cfg, &p.HasAPIKey, &p.APIKeyHint, &accepted, &p.TermsAcceptedBy,
		&p.Health, &success, &p.LastError, &errAt, &p.ConsecutiveFailures, &created, &updated, &p.Version); err != nil {
		return p, err
	}
	if err := json.Unmarshal([]byte(cfg), &p.Config); err != nil {
		return p, err
	}
	p.TermsAcceptedAt, p.LastSuccessAt, p.LastErrorAt = ms(accepted), ms(success), ms(errAt)
	p.CreatedAt, p.UpdatedAt = time.UnixMilli(created).UTC(), time.UnixMilli(updated).UTC()
	if a, ok := c.registry.Get(p.Type); ok {
		p.Info = a.Info()
	}
	p.Usable, p.Problem = usable(p)
	return p, nil
}

func usable(p Provider) (bool, string) {
	switch {
	case p.Info.Type == "":
		return false, "this version of Cirrus has no adapter of type " + p.Type
	case !p.Enabled:
		return false, "disabled"
	case p.Info.Credentials == provider.CredentialsRequired && !p.HasAPIKey:
		return false, "needs an API key"
	case p.Info.TermsAcceptance && p.TermsAcceptedAt == nil:
		return false, "a person must read and accept the provider's terms of service first"
	}
	return true, ""
}

// Providers lists the instances.
func (c *Catalog) Providers(ctx context.Context) ([]Provider, error) {
	rows, err := c.st.Read().QueryContext(ctx, `SELECT `+providerCols+` FROM providers ORDER BY name, slug`)
	return store.Collect(rows, err, func(r *sql.Rows) (Provider, error) { return c.scanProvider(r) })
}

// Provider returns an instance by ID or slug.
func (c *Catalog) Provider(ctx context.Context, ref string) (Provider, error) {
	p, err := c.scanProvider(c.st.Read().QueryRowContext(ctx, `SELECT `+providerCols+` FROM providers WHERE id = ? OR slug = ?`, ref, ref))
	if errors.Is(err, sql.ErrNoRows) {
		return p, apperr.New(apperr.CodeNotFound, "provider %q not found", ref)
	}
	return p, err
}

func (c *Catalog) validateProvider(ctx context.Context, in *ProviderInput, creating bool) (provider.Info, error) {
	var v apperr.Validation
	a, ok := c.registry.Get(in.Type)
	if !ok {
		types := []string{}
		for _, i := range c.registry.Infos() {
			types = append(types, i.Type)
		}
		v.Check(false, "type", "unknown provider type %q; one of %s", in.Type, strings.Join(types, ", "))
		return provider.Info{}, v.Err()
	}
	info := a.Info()
	if creating && in.Slug == "" {
		in.Slug = Slugify(strings.ReplaceAll(in.Type, "_", "-"))
	}
	if in.Name == "" {
		in.Name = info.Name
	}
	in.Slug = strings.TrimSpace(in.Slug)
	v.Check(ValidSlug(in.Slug), "slug", "must be lowercase letters, digits, - or _")
	v.Check(len(in.Name) <= 100, "name", "at most 100 characters")
	for _, ep := range []string{in.Config.Endpoint, in.Config.AirQualityEndpoint} {
		if ep != "" {
			if err := c.checkEndpoint(ctx, ep); err != nil {
				v.Check(false, "config.endpoint", "%s", err.Error())
			}
		}
	}
	for _, cap := range in.Config.Capabilities {
		v.Check(info.Has(cap), "config.capabilities", "%s does not offer %s", info.Name, cap)
	}
	for cap, m := range in.Config.Intervals {
		v.Check(info.Has(cap), "config.intervals", "%s does not offer %s", info.Name, cap)
		v.Check(m >= 1 && m <= 7*24*60, "config.intervals", "intervals are 1 to 10080 minutes")
	}
	if in.Config.Model != "" && len(info.Models) > 0 {
		v.Check(slices.Contains(info.Models, in.Config.Model), "config.model", "one of %s", strings.Join(info.Models, ", "))
	}
	for i, cc := range in.Config.Countries {
		in.Config.Countries[i] = strings.ToUpper(strings.TrimSpace(cc))
		v.Check(len(in.Config.Countries[i]) == 2, "config.countries", "%q is not a two-letter country code", cc)
	}
	v.Check(in.APIKey == "" || !in.ClearAPIKey, "clear_api_key", "give a new key or remove it, not both")
	v.Check(in.APIKey == "" || info.Credentials != provider.CredentialsNone, "api_key", "%s takes no key", info.Name)
	v.Check(!strings.ContainsAny(in.APIKey, "\r\n"), "api_key", "must be one line")
	return info, v.Err()
}

// checkEndpoint applies the network rules to a custom endpoint.
func (c *Catalog) checkEndpoint(ctx context.Context, raw string) error {
	nw, err := settings.Get[settings.Network](ctx, c.st.Read())
	if err != nil {
		return err
	}
	probe := fetch.New(fetch.Options{AllowPrivate: prefixes(nw.AllowedNetworks), AllowHTTP: nw.AllowHTTP})
	return probe.Check(raw)
}

func prefixes(list []string) []netip.Prefix {
	out := []netip.Prefix{}
	for _, s := range list {
		if p, err := netip.ParsePrefix(s); err == nil {
			out = append(out, p)
		}
	}
	return out
}

func keyContext(id string) []byte { return []byte("provider:" + id) }

func hint(key string) string {
	if len(key) <= 8 {
		return "…"
	}
	return "…" + key[len(key)-4:]
}

// CreateProvider adds an instance.
func (c *Catalog) CreateProvider(ctx context.Context, in ProviderInput) (Provider, error) {
	if _, err := c.validateProvider(ctx, &in, true); err != nil {
		return Provider{}, err
	}
	id, err := ulid.NewPrefixed("prv")
	if err != nil {
		return Provider{}, err
	}
	cfg, err := json.Marshal(in.Config)
	if err != nil {
		return Provider{}, err
	}
	var sealed []byte
	if in.APIKey != "" {
		if sealed, err = c.st.Keys.Seal(store.KeySecret, keyContext(id), []byte(in.APIKey)); err != nil {
			return Provider{}, err
		}
	}
	enabled := in.Enabled == nil || *in.Enabled
	err = c.st.Tx(ctx, "provider.create", func(tx *sqlitedb.Tx) error {
		now := tx.NowMillis()
		accepted, by := int64(0), ""
		if in.AcceptTerms {
			accepted, by = now, store.ActorName(ctx)
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO providers (id, slug, type, name, enabled, config, secret, secret_hint, terms_accepted_at,
			terms_accepted_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, in.Slug, in.Type, in.Name, enabled, string(cfg), sealed, hintOf(in.APIKey), accepted, by, now, now)
		if isUnique(err) {
			return apperr.New(apperr.CodeAlreadyExists, "a provider with slug %q exists", in.Slug)
		}
		if err != nil {
			return err
		}
		details := map[string]any{"type": in.Type, "enabled": enabled}
		if in.APIKey != "" {
			details["api_key"] = "set"
		}
		if in.AcceptTerms {
			details["terms"] = "accepted"
		}
		return c.st.Record(ctx, tx, store.Change{Kind: "provider", Action: "create", ID: id, Name: in.Slug, Version: 1, Details: details})
	})
	if err != nil {
		return Provider{}, err
	}
	c.rebindAll(ctx)
	c.changed()
	return c.Provider(ctx, id)
}

func hintOf(key string) string {
	if key == "" {
		return ""
	}
	return hint(key)
}

func isUnique(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// UpdateProvider changes an instance. The type cannot change.
func (c *Catalog) UpdateProvider(ctx context.Context, ref string, in ProviderInput, check func(Provider) error) (Provider, error) {
	cur, err := c.Provider(ctx, ref)
	if err != nil {
		return cur, err
	}
	if in.Type == "" {
		in.Type = cur.Type
	}
	if in.Type != cur.Type {
		return cur, apperr.New(apperr.CodeInvalid, "the type of a provider cannot change; add another provider")
	}
	if in.Slug == "" {
		in.Slug = cur.Slug
	}
	if _, err := c.validateProvider(ctx, &in, false); err != nil {
		return cur, err
	}
	cfg, err := json.Marshal(in.Config)
	if err != nil {
		return cur, err
	}
	var sealed []byte
	if in.APIKey != "" {
		if sealed, err = c.st.Keys.Seal(store.KeySecret, keyContext(cur.ID), []byte(in.APIKey)); err != nil {
			return cur, err
		}
	}
	enabled := cur.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	err = c.st.Tx(ctx, "provider.update", func(tx *sqlitedb.Tx) error {
		now, err := c.scanProvider(tx.QueryRowContext(ctx, `SELECT `+providerCols+` FROM providers WHERE id = ?`, cur.ID))
		if err != nil {
			return err
		}
		if check != nil {
			if err := check(now); err != nil {
				return err
			}
		}
		ok, err := store.Changed(ctx, tx, `UPDATE providers SET slug = ?, name = ?, enabled = ?, config = ?, updated_at = ?, version = version + 1
			WHERE id = ? AND version = ?`, in.Slug, in.Name, enabled, string(cfg), tx.NowMillis(), cur.ID, now.Version)
		if isUnique(err) {
			return apperr.New(apperr.CodeAlreadyExists, "a provider with slug %q exists", in.Slug)
		}
		if err != nil {
			return err
		}
		if !ok {
			return apperr.ErrConflict
		}
		details := map[string]any{"enabled": enabled}
		switch {
		case sealed != nil:
			details["api_key"] = "replaced"
			_, err = tx.ExecContext(ctx, `UPDATE providers SET secret = ?, secret_hint = ? WHERE id = ?`, sealed, hint(in.APIKey), cur.ID)
		case in.ClearAPIKey:
			details["api_key"] = "removed"
			_, err = tx.ExecContext(ctx, `UPDATE providers SET secret = NULL, secret_hint = '' WHERE id = ?`, cur.ID)
		}
		if err != nil {
			return err
		}
		if in.AcceptTerms && now.TermsAcceptedAt == nil {
			details["terms"] = "accepted"
			if _, err := tx.ExecContext(ctx, `UPDATE providers SET terms_accepted_at = ?, terms_accepted_by = ? WHERE id = ?`,
				tx.NowMillis(), store.ActorName(ctx), cur.ID); err != nil {
				return err
			}
		}
		return c.st.Record(ctx, tx, store.Change{Kind: "provider", Action: "update", ID: cur.ID, Name: in.Slug, Version: now.Version + 1, Details: details})
	})
	if err != nil {
		return cur, err
	}
	c.Invalidate(cur.ID)
	c.rebindAll(ctx)
	c.changed()
	return c.Provider(ctx, cur.ID)
}

// DeleteProvider removes an instance with its jobs and bindings. Collected
// weather stays: history names the instance by ID.
func (c *Catalog) DeleteProvider(ctx context.Context, ref string) error {
	p, err := c.Provider(ctx, ref)
	if err != nil {
		return err
	}
	err = c.st.Tx(ctx, "provider.delete", func(tx *sqlitedb.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM providers WHERE id = ?`, p.ID); err != nil {
			return err
		}
		return c.st.Record(ctx, tx, store.Change{Kind: "provider", Action: "delete", ID: p.ID, Name: p.Slug, Details: map[string]any{"type": p.Type}})
	})
	if err != nil {
		return err
	}
	c.Invalidate(p.ID)
	c.changed()
	return nil
}

// Invalidate forgets the open client of an instance.
func (c *Catalog) Invalidate(id string) {
	c.mu.Lock()
	delete(c.clients, id)
	c.mu.Unlock()
}

// InvalidateAll forgets every open client (network rules changed).
func (c *Catalog) InvalidateAll() {
	c.mu.Lock()
	c.clients = map[string]openClient{}
	c.mu.Unlock()
}

// ErrUnusable is returned for an instance that cannot be used now.
var ErrUnusable = errors.New("provider cannot be used")

// Client opens an instance, with its decrypted key.
func (c *Catalog) Client(ctx context.Context, p Provider) (provider.Client, error) {
	if !p.Usable {
		return nil, fmt.Errorf("%w: %s: %s", ErrUnusable, p.Slug, p.Problem)
	}
	c.mu.Lock()
	oc, ok := c.clients[p.ID]
	c.mu.Unlock()
	if ok && oc.version == p.Version {
		return oc.client, nil
	}
	a, _ := c.registry.Get(p.Type)
	key := ""
	if p.HasAPIKey {
		var sealed []byte
		if err := c.st.Read().QueryRowContext(ctx, `SELECT secret FROM providers WHERE id = ?`, p.ID).Scan(&sealed); err != nil {
			return nil, err
		}
		plain, err := c.st.Keys.Open(store.KeySecret, keyContext(p.ID), sealed)
		if err != nil {
			return nil, fmt.Errorf("open the key of %s: %w", p.Slug, err)
		}
		key = string(plain)
	}
	cl, err := a.Open(provider.Deps{ID: p.ID, Fetch: c.fetch, Config: p.Config, APIKey: key, Info: p.Info})
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.clients[p.ID] = openClient{client: cl, version: p.Version}
	c.mu.Unlock()
	return cl, nil
}

// RegionAliaser returns the warning-area aliases known for the provider's
// type, or nil. Unlike Client it needs no usable instance: aliases are static
// adapter data, so a disabled provider still matches its warnings.
func (c *Catalog) RegionAliaser(p Provider) provider.RegionAliaser {
	a, ok := c.registry.Get(p.Type)
	if !ok {
		return nil
	}
	al, _ := a.(provider.RegionAliaser)
	return al
}

// RecordHealth notes the outcome of a request to an instance and reports
// whether its health changed (for system events).
func (c *Catalog) RecordHealth(ctx context.Context, id string, failure error) (before, after string, err error) {
	err = c.st.Tx(ctx, "provider.health", func(tx *sqlitedb.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT health, consecutive_failures FROM providers WHERE id = ?`, id).Scan(&before, &n); err != nil {
			return err
		}
		now := tx.NowMillis()
		if failure == nil {
			after = HealthOK
			_, err := tx.ExecContext(ctx, `UPDATE providers SET health = ?, consecutive_failures = 0, last_success_at = ? WHERE id = ?`, after, now, id)
			return err
		}
		n++
		after = HealthDegraded
		if n >= failingAfter {
			after = HealthFailing
		}
		msg := failure.Error()
		if len(msg) > 500 {
			msg = msg[:500]
		}
		_, err := tx.ExecContext(ctx, `UPDATE providers SET health = ?, consecutive_failures = ?, last_error = ?, last_error_at = ? WHERE id = ?`,
			after, n, msg, now, id)
		return err
	})
	return before, after, err
}

// seededKey marks that the providers of a new installation were added, so
// deleting them all does not bring them back.
const seededKey = "internal.providers_seeded"

// Seed adds an instance of each given type to a new installation.
func (c *Catalog) Seed(ctx context.Context, types []string) error {
	var done int
	if err := c.st.Read().QueryRowContext(ctx, `SELECT COUNT(*) FROM settings WHERE section = ?`, seededKey).Scan(&done); err != nil || done > 0 {
		return err
	}
	for _, t := range types {
		if _, err := c.CreateProvider(ctx, ProviderInput{Type: t}); err != nil && apperr.CodeOf(err) != apperr.CodeAlreadyExists {
			return fmt.Errorf("add provider %s: %w", t, err)
		}
	}
	_, err := c.st.Exec(ctx, "provider.seed", `INSERT INTO settings (section, value, updated_at) VALUES (?, '{}', ?)`, seededKey, time.Now().UnixMilli())
	return err
}

// rebindAll binds every active location to the sites and warning areas of
// the providers as they now are: a provider added (or enabled, or given a
// new endpoint) after the locations would otherwise know none of them. It
// reads only stored sites and embedded areas, never the network. It follows
// from a change that is stored already, so it confirms nobody.
func (c *Catalog) rebindAll(ctx context.Context) {
	ctx = store.Unconfirmed(ctx)
	locs, err := c.Locations(ctx, LocationFilter{})
	if err != nil {
		c.log.WarnContext(ctx, "list locations to rebind", "error", err)
		return
	}
	for _, l := range locs {
		if err := c.AutoBind(ctx, l.ID); err != nil {
			c.log.WarnContext(ctx, "rebind location", "location", l.Slug, "error", err)
		}
	}
}
