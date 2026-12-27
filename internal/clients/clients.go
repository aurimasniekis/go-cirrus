// Package clients manages MCP clients: the agents that reach Cirrus's
// weather tools with a bearer token. A client sees the locations it is
// granted (or all saved ones, when allowed), may ask about arbitrary
// coordinates only when allowed, and learns coordinates only as precisely
// as its disclosure level says. Clients are not people: an MCP token never
// reaches the management API.
package clients

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/aurimasniekis/go-x/apperr"
	"github.com/aurimasniekis/go-x/auth/sqlstore"
	"github.com/aurimasniekis/go-x/auth/token"
	"github.com/aurimasniekis/go-x/humakit"
	"github.com/aurimasniekis/go-x/sqlitedb"
	"github.com/aurimasniekis/go-x/ulid"

	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/store"
)

// Coordinate disclosure levels.
const (
	CoordinatesExact       = "exact"
	CoordinatesApproximate = "approximate"
	CoordinatesHidden      = "hidden"
)

// LocationGrant names a location a client may use.
type LocationGrant struct {
	LocationID string `json:"location_id"`
	Location   string `json:"location" doc:"Slug of the location"`
	Name       string `json:"name"`
}

// Client is an MCP client.
type Client struct {
	ID          string   `json:"id"`
	Slug        string   `json:"slug"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Enabled     bool     `json:"enabled"`
	Tools       []string `json:"tools" doc:"Tools the client may call; empty: all"`
	// AllLocations grants every saved location, present and future.
	AllLocations bool `json:"all_locations" doc:"Every saved location, including ones added later"`
	// ArbitraryLocations allows weather of coordinates or place names that
	// are not saved locations.
	ArbitraryLocations bool `json:"arbitrary_locations" doc:"May ask about coordinates and places that are not saved locations"`
	// Coordinates is how precisely the client learns where locations are.
	Coordinates string `json:"coordinates" enum:"exact,approximate,hidden" doc:"exact; approximate (about 1 km); hidden. A location's own privacy still applies."`
	// HistoryDays limits how far back the client may read history.
	HistoryDays   int             `json:"history_days" doc:"How many days of history the client may read; 0: none"`
	RatePerMinute int             `json:"rate_per_minute"`
	ExpiresAt     time.Time       `json:"expires_at,omitzero"`
	LastUsedAt    time.Time       `json:"last_used_at,omitzero"`
	RequestCount  int64           `json:"request_count"`
	Locations     []LocationGrant `json:"locations" doc:"Locations granted one by one"`
	Tokens        []Token         `json:"tokens"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
	Version       int64           `json:"version"`
	// ETag is the tag to send as If-Match when changing this version.
	humakit.ETagField

	// tokenID is the token Authenticate accepted.
	tokenID string
}

// VersionOf is the ETag source.
func (c Client) VersionOf() any { return c.Version }

// Token is one bearer token of a client; the secret is never stored.
type Token struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Hint       string    `json:"hint"`
	CreatedAt  time.Time `json:"created_at"`
	ExpiresAt  time.Time `json:"expires_at,omitzero"`
	LastUsedAt time.Time `json:"last_used_at,omitzero"`
}

// Input creates or changes a client.
type Input struct {
	Name               string    `json:"name" minLength:"1" maxLength:"100"`
	Slug               string    `json:"slug,omitempty" maxLength:"63" doc:"Default: from the name"`
	Description        string    `json:"description,omitempty" maxLength:"1000"`
	Enabled            *bool     `json:"enabled,omitempty" doc:"Default true"`
	Tools              []string  `json:"tools,omitempty" doc:"Tool names; empty: all"`
	AllLocations       bool      `json:"all_locations,omitempty"`
	ArbitraryLocations bool      `json:"arbitrary_locations,omitempty"`
	Coordinates        string    `json:"coordinates,omitempty" enum:"exact,approximate,hidden" doc:"Default approximate"`
	HistoryDays        *int      `json:"history_days,omitempty" minimum:"0" maximum:"36600" doc:"Default 30"`
	Locations          *[]string `json:"locations,omitempty" doc:"Slugs of granted locations; left out: unchanged (none for a new client)"`
	RatePerMinute      *int      `json:"rate_per_minute,omitempty" minimum:"0" maximum:"10000" doc:"Calls a minute; left out: 120; 0: no limit"`
	ExpiresAt          time.Time `json:"expires_at,omitzero" doc:"The client stops working then; empty: never"`
}

// DefaultRate is the default calls a minute of a client.
const DefaultRate = 120

func ptr[T any](v T) *T { return &v }

// Scope is the scope of client tokens: every token grants its client's
// access, nothing more.
type Scope struct{}

// Service manages clients.
type Service struct {
	st      *store.Store
	cat     *catalog.Catalog
	tokens  *token.Manager[Scope]
	records sqlstore.TokenStore[Scope]
	// Tools lists the names a client may be limited to (validation).
	Tools []string

	mu      sync.Mutex
	buckets map[string]*bucket
}

// New returns the service.
func New(st *store.Store, cat *catalog.Catalog) (*Service, error) {
	records := sqlstore.Tokens[Scope](st.DB, sqlstore.WithTables(store.MCPTables))
	tm, err := token.NewManager[Scope](token.MustFormat("cirrus", "mcp"), records,
		token.WithHasher(st.Keys.Hasher(store.KeyMCPToken)), token.WithNeverExpires(true), token.WithTouchEvery(time.Minute))
	if err != nil {
		return nil, err
	}
	return &Service{st: st, cat: cat, tokens: tm, records: records, buckets: map[string]*bucket{}}, nil
}

const cols = `id, slug, name, description, enabled, tools, all_locations, arbitrary_locations, coordinates, history_days, rate_per_minute, expires_at,
	last_used_at, request_count, created_at, updated_at, version`

func scan(r interface{ Scan(...any) error }) (Client, error) {
	var c Client
	var tools string
	var exp, used, created, updated int64
	err := r.Scan(&c.ID, &c.Slug, &c.Name, &c.Description, &c.Enabled, &tools, &c.AllLocations, &c.ArbitraryLocations, &c.Coordinates, &c.HistoryDays,
		&c.RatePerMinute, &exp, &used, &c.RequestCount, &created, &updated, &c.Version)
	if err != nil {
		return c, err
	}
	_ = json.Unmarshal([]byte(tools), &c.Tools)
	if c.Tools == nil {
		c.Tools = []string{}
	}
	if exp > 0 {
		c.ExpiresAt = sqlitedb.FromMillis(exp)
	}
	if used > 0 {
		c.LastUsedAt = sqlitedb.FromMillis(used)
	}
	c.CreatedAt, c.UpdatedAt = sqlitedb.FromMillis(created), sqlitedb.FromMillis(updated)
	return c, nil
}

// List returns every client with grants and tokens.
func (s *Service) List(ctx context.Context) ([]Client, error) {
	rows, err := s.st.Read().QueryContext(ctx, `SELECT `+cols+` FROM mcp_clients ORDER BY name`)
	list, err := store.Collect(rows, err, func(r *sql.Rows) (Client, error) { return scan(r) })
	if err != nil {
		return nil, err
	}
	for i := range list {
		if err := s.fill(ctx, &list[i]); err != nil {
			return nil, err
		}
	}
	return list, nil
}

func (s *Service) fill(ctx context.Context, c *Client) error {
	rows, err := s.st.Read().QueryContext(ctx, `SELECT l.id, l.slug, l.name FROM mcp_location_grants g JOIN locations l ON l.id = g.location_id
		WHERE g.client_id = ? AND l.removed_at = 0 ORDER BY l.position, l.name`, c.ID)
	c.Locations, err = store.Collect(rows, err, func(r *sql.Rows) (LocationGrant, error) {
		var g LocationGrant
		return g, r.Scan(&g.LocationID, &g.Location, &g.Name)
	})
	if err != nil {
		return err
	}
	if c.Locations == nil {
		c.Locations = []LocationGrant{}
	}
	recs, err := s.tokens.List(ctx, token.Filter{OwnerID: c.ID})
	if err != nil {
		return err
	}
	c.Tokens = []Token{}
	for _, r := range recs {
		if r.Revoked() {
			continue
		}
		c.Tokens = append(c.Tokens, Token{ID: r.ID, Name: r.Name, Hint: r.Hint, CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt, LastUsedAt: r.LastUsedAt})
	}
	return nil
}

// Get reads a client by ID or slug.
func (s *Service) Get(ctx context.Context, ref string) (Client, error) {
	c, err := scan(s.st.Read().QueryRowContext(ctx, `SELECT `+cols+` FROM mcp_clients WHERE id = ? OR slug = ?`, ref, ref))
	if errors.Is(err, sql.ErrNoRows) {
		return c, apperr.New(apperr.CodeNotFound, "MCP client %q not found", ref)
	}
	if err != nil {
		return c, err
	}
	return c, s.fill(ctx, &c)
}

// validate checks an input and resolves its locations (nil: unchanged).
func (s *Service) validate(ctx context.Context, in *Input) ([]string, error) {
	var v apperr.Validation
	in.Name = strings.TrimSpace(in.Name)
	v.Check(in.Name != "", "name", "must not be empty")
	if in.Slug == "" {
		in.Slug = catalog.Slugify(in.Name)
	}
	v.Check(catalog.ValidSlug(in.Slug), "slug", "must be lowercase letters, digits, - or _")
	if in.Tools == nil {
		in.Tools = []string{}
	}
	for _, t := range in.Tools {
		v.Check(len(s.Tools) == 0 || slices.Contains(s.Tools, t), "tools", "%q is not a tool", t)
	}
	if in.RatePerMinute == nil {
		in.RatePerMinute = ptr(DefaultRate)
	}
	v.Check(*in.RatePerMinute >= 0 && *in.RatePerMinute <= 10000, "rate_per_minute", "must be 0 (no limit) to 10000")
	if in.Coordinates == "" {
		in.Coordinates = CoordinatesApproximate
	}
	v.Check(slices.Contains([]string{CoordinatesExact, CoordinatesApproximate, CoordinatesHidden}, in.Coordinates), "coordinates",
		"exact, approximate or hidden")
	if in.HistoryDays == nil {
		in.HistoryDays = ptr(30)
	}
	if in.Enabled == nil {
		in.Enabled = ptr(true)
	}
	v.Check(*in.HistoryDays >= 0 && *in.HistoryDays <= 36600, "history_days", "0 to 36600")
	var ids []string
	if in.Locations != nil {
		ids = []string{}
		for _, ref := range *in.Locations {
			l, err := s.cat.ActiveLocation(ctx, ref)
			if err != nil {
				v.Check(false, "locations", "location %q not found", ref)
				continue
			}
			if !slices.Contains(ids, l.ID) {
				ids = append(ids, l.ID)
			}
		}
	}
	return ids, v.Err()
}

func expires(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func setLocations(ctx context.Context, tx *sqlitedb.Tx, clientID string, ids []string) error {
	if ids == nil {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM mcp_location_grants WHERE client_id = ?`, clientID); err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `INSERT INTO mcp_location_grants (client_id, location_id, created_at) VALUES (?, ?, ?)`,
			clientID, id, tx.NowMillis()); err != nil {
			return err
		}
	}
	return nil
}

func details(in Input) map[string]any {
	d := map[string]any{"enabled": *in.Enabled, "tools": in.Tools, "all_locations": in.AllLocations,
		"arbitrary_locations": in.ArbitraryLocations, "coordinates": in.Coordinates, "history_days": *in.HistoryDays,
		"rate_per_minute": *in.RatePerMinute}
	if in.Locations != nil {
		d["locations"] = *in.Locations
	}
	return d
}

// Created is a new client with its first token.
type Created struct {
	Client Client `json:"client"`
	Token  string `json:"token" doc:"Bearer token for the MCP endpoint; shown only now"`
}

// Create adds a client and issues its first token.
func (s *Service) Create(ctx context.Context, in Input) (Created, error) {
	ids, err := s.validate(ctx, &in)
	if err != nil {
		return Created{}, err
	}
	id, err := ulid.NewPrefixed("mcp")
	if err != nil {
		return Created{}, err
	}
	tools, _ := json.Marshal(in.Tools)
	var raw string
	err = s.st.Tx(ctx, "mcp_client.create", func(tx *sqlitedb.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO mcp_clients (id, slug, name, description, enabled, tools, all_locations, arbitrary_locations,
			coordinates, history_days, rate_per_minute, expires_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, in.Slug, in.Name, in.Description, *in.Enabled, string(tools), in.AllLocations, in.ArbitraryLocations, in.Coordinates, *in.HistoryDays,
			*in.RatePerMinute, expires(in.ExpiresAt), tx.NowMillis(), tx.NowMillis())
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return apperr.New(apperr.CodeConflict, "the slug %q is taken", in.Slug)
			}
			return err
		}
		if err := setLocations(ctx, tx, id, ids); err != nil {
			return err
		}
		if raw, _, err = s.tokens.IssueTx(ctx, tx, token.IssueInput[Scope]{OwnerID: id, Name: "initial", NeverExpires: true}); err != nil {
			return err
		}
		return s.st.Record(ctx, tx, store.Change{Kind: "mcp_client", Action: "create", ID: id, Name: in.Name, Version: 1, Details: details(in)})
	})
	if err != nil {
		return Created{}, err
	}
	c, err := s.Get(ctx, id)
	return Created{Client: c, Token: raw}, err
}

// Update changes a client.
func (s *Service) Update(ctx context.Context, ref string, in Input, check func(Client) error) (Client, error) {
	cur, err := s.Get(ctx, ref)
	if err != nil {
		return cur, err
	}
	if check != nil {
		if err := check(cur); err != nil {
			return cur, err
		}
	}
	ids, err := s.validate(ctx, &in)
	if err != nil {
		return cur, err
	}
	tools, _ := json.Marshal(in.Tools)
	err = s.st.Tx(ctx, "mcp_client.update", func(tx *sqlitedb.Tx) error {
		ok, err := store.Changed(ctx, tx, `UPDATE mcp_clients SET slug = ?, name = ?, description = ?, enabled = ?, tools = ?, all_locations = ?,
			arbitrary_locations = ?, coordinates = ?, history_days = ?, rate_per_minute = ?, expires_at = ?, updated_at = ?, version = version + 1
			WHERE id = ? AND version = ?`, in.Slug, in.Name, in.Description, *in.Enabled, string(tools), in.AllLocations, in.ArbitraryLocations,
			in.Coordinates, *in.HistoryDays, *in.RatePerMinute, expires(in.ExpiresAt), tx.NowMillis(), cur.ID, cur.Version)
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return apperr.New(apperr.CodeConflict, "the slug %q is taken", in.Slug)
			}
			return err
		}
		if !ok {
			return apperr.New(apperr.CodeConflict, "the client changed meanwhile; reload and try again")
		}
		if err := setLocations(ctx, tx, cur.ID, ids); err != nil {
			return err
		}
		return s.st.Record(ctx, tx, store.Change{Kind: "mcp_client", Action: "update", ID: cur.ID, Name: in.Name, Version: cur.Version + 1,
			Details: details(in)})
	})
	if err != nil {
		return cur, err
	}
	return s.Get(ctx, cur.ID)
}

// Delete removes a client, its grants and tokens.
func (s *Service) Delete(ctx context.Context, ref string) error {
	cur, err := s.Get(ctx, ref)
	if err != nil {
		return err
	}
	return s.st.Tx(ctx, "mcp_client.delete", func(tx *sqlitedb.Tx) error {
		for _, t := range cur.Tokens {
			if err := s.tokens.RevokeTx(ctx, tx, t.ID); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM mcp_clients WHERE id = ?`, cur.ID); err != nil {
			return err
		}
		return s.st.Record(ctx, tx, store.Change{Kind: "mcp_client", Action: "delete", ID: cur.ID, Name: cur.Name})
	})
}

// IssueToken issues another token for a client.
func (s *Service) IssueToken(ctx context.Context, ref, name string, ttl time.Duration) (string, Token, error) {
	return s.issue(ctx, ref, name, ttl, "")
}

// ReplaceToken issues a token that never expires and revokes the client's
// token oldID in the same change: both happen or neither does. An oldID that is
// empty, or names no working token of the client, leaves nothing to revoke.
func (s *Service) ReplaceToken(ctx context.Context, ref, name, oldID string) (string, Token, error) {
	return s.issue(ctx, ref, name, 0, oldID)
}

func (s *Service) issue(ctx context.Context, ref, name string, ttl time.Duration, replaces string) (string, Token, error) {
	cur, err := s.Get(ctx, ref)
	if err != nil {
		return "", Token{}, err
	}
	if strings.TrimSpace(name) == "" {
		name = "token"
	}
	in := token.IssueInput[Scope]{OwnerID: cur.ID, Name: name, TTL: ttl, NeverExpires: ttl == 0}
	var raw string
	var rec token.Record[Scope]
	err = s.st.Tx(ctx, "mcp_client.issue_token", func(tx *sqlitedb.Tx) (err error) {
		if raw, rec, err = s.tokens.IssueTx(ctx, tx, in); err != nil {
			return err
		}
		if err := s.st.Record(ctx, tx, store.Change{Kind: "mcp_client", Action: "issue_token", ID: cur.ID, Name: cur.Name,
			Details: map[string]any{"token": rec.ID, "name": name}}); err != nil || replaces == "" {
			return err
		}
		old, err := s.records.GetTx(ctx, tx, replaces)
		if errors.Is(err, token.ErrNotFound) || err == nil && (old.OwnerID != cur.ID || old.Revoked()) {
			return nil
		}
		if err != nil {
			return err
		}
		return s.revokeTx(ctx, tx, cur, replaces)
	})
	if err != nil {
		return "", Token{}, err
	}
	return raw, Token{ID: rec.ID, Name: rec.Name, Hint: rec.Hint, CreatedAt: rec.CreatedAt, ExpiresAt: rec.ExpiresAt}, nil
}

// TokenChange renames a token or changes when it expires; nil leaves a field
// as it is.
type TokenChange struct {
	Name *string `json:"name,omitempty" maxLength:"100"`
	// TTLDays counts from now; 0 means the token never expires.
	TTLDays *int `json:"ttl_days,omitempty" minimum:"0" maximum:"3650" doc:"New lifetime counted from now; 0: never expires. Revives an expired token."`
}

// UpdateToken renames a token or changes its expiry, without re-issuing it.
func (s *Service) UpdateToken(ctx context.Context, ref, tokenID string, ch TokenChange) (Token, error) {
	cur, err := s.Get(ctx, ref)
	if err != nil {
		return Token{}, err
	}
	rec, err := s.tokens.Get(ctx, tokenID)
	if err != nil || rec.OwnerID != cur.ID || !rec.RevokedAt.IsZero() {
		return Token{}, apperr.New(apperr.CodeNotFound, "token %q not found", tokenID)
	}
	err = s.st.Tx(ctx, "mcp_client.update_token", func(tx *sqlitedb.Tx) error {
		details := map[string]any{"token": tokenID}
		if ch.Name != nil {
			name := strings.TrimSpace(*ch.Name)
			if name == "" {
				name = "token"
			}
			if err := s.tokens.RenameTx(ctx, tx, tokenID, name); err != nil {
				return tokenError(err)
			}
			details["name"] = name
		}
		if ch.TTLDays != nil {
			var exp time.Time
			if *ch.TTLDays > 0 {
				exp = time.Now().Add(time.Duration(*ch.TTLDays) * 24 * time.Hour)
			}
			if err := s.tokens.SetExpiryTx(ctx, tx, tokenID, exp); err != nil {
				return tokenError(err)
			}
			details["expires_at"] = exp
		}
		return s.st.Record(ctx, tx, store.Change{Kind: "mcp_client", Action: "update_token", ID: cur.ID, Name: cur.Name, Details: details})
	})
	if err != nil {
		return Token{}, err
	}
	rec, err = s.tokens.Get(ctx, tokenID)
	return Token{ID: rec.ID, Name: rec.Name, Hint: rec.Hint, CreatedAt: rec.CreatedAt, ExpiresAt: rec.ExpiresAt, LastUsedAt: rec.LastUsedAt}, err
}

func tokenError(err error) error {
	switch {
	case errors.Is(err, token.ErrNotFound):
		return apperr.New(apperr.CodeNotFound, "token not found")
	case errors.Is(err, token.ErrInvalidName), errors.Is(err, token.ErrInvalidTTL), errors.Is(err, token.ErrInvalidParent):
		return apperr.New(apperr.CodeInvalid, "%s", err)
	}
	return err
}

// RevokeToken revokes one token of a client.
func (s *Service) RevokeToken(ctx context.Context, ref, tokenID string) error {
	cur, err := s.Get(ctx, ref)
	if err != nil {
		return err
	}
	rec, err := s.tokens.Get(ctx, tokenID)
	if err != nil || rec.OwnerID != cur.ID {
		return apperr.New(apperr.CodeNotFound, "token %q not found", tokenID)
	}
	return s.st.Tx(ctx, "mcp_client.revoke_token", func(tx *sqlitedb.Tx) error {
		return s.revokeTx(ctx, tx, cur, tokenID)
	})
}

func (s *Service) revokeTx(ctx context.Context, tx *sqlitedb.Tx, c Client, tokenID string) error {
	if err := s.tokens.RevokeTx(ctx, tx, tokenID); err != nil {
		return err
	}
	return s.st.Record(ctx, tx, store.Change{Kind: "mcp_client", Action: "revoke_token", ID: c.ID, Name: c.Name, Details: map[string]any{"token": tokenID}})
}

// ErrUnauthenticated is returned for unknown, revoked or expired tokens and
// disabled clients: one answer, so a token cannot be probed.
var ErrUnauthenticated = apperr.New(apperr.CodeUnauthenticated, "the token is not valid")

// Authenticate resolves a bearer token to its client.
func (s *Service) Authenticate(ctx context.Context, raw string, ip netip.Addr) (Client, error) {
	rec, err := s.tokens.Authenticate(ctx, raw, ip)
	if err != nil {
		return Client{}, ErrUnauthenticated
	}
	c, err := s.Get(ctx, rec.OwnerID)
	if err != nil || !c.active() {
		return Client{}, ErrUnauthenticated
	}
	c.tokenID = rec.ID
	return c, nil
}

func (c Client) active() bool {
	return c.Enabled && (c.ExpiresAt.IsZero() || !time.Now().After(c.ExpiresAt))
}

// MayUse reports whether the client may call a tool.
func (c Client) MayUse(tool string) bool { return len(c.Tools) == 0 || slices.Contains(c.Tools, tool) }

// Confirm checks, in the transaction of a write, that an authenticated client
// may ask about any point with a tool: the one question that stores something
// (the point's temporary location, and that its data is wanted now).
func (s *Service) Confirm(ctx context.Context, tx *sqlitedb.Tx, c Client, tool string) error {
	t, err := s.records.GetTx(ctx, tx, c.tokenID)
	now, err := holder(ctx, tx, t, err)
	if err != nil {
		return err
	}
	if !now.ArbitraryLocations || !now.MayUse(tool) {
		return store.ErrNotAllowed
	}
	return nil
}

// StillValid checks that the token and the client of an authenticated request
// still are, for what stays open. It answers store.ErrAccessEnded or the error
// that kept it from telling.
func (s *Service) StillValid(ctx context.Context, c Client) error {
	t, err := s.records.Get(ctx, c.tokenID)
	_, err = holder(ctx, s.st.Read(), t, err)
	return err
}

// holder reads the client of a token that was looked up with err. It answers
// store.ErrAccessEnded unless both are in force.
func holder(ctx context.Context, q interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}, t token.Record[Scope], err error) (Client, error) {
	if errors.Is(err, token.ErrNotFound) || err == nil && !t.Active(time.Now()) {
		return Client{}, store.ErrAccessEnded
	}
	if err != nil {
		return Client{}, err
	}
	now, err := scan(q.QueryRowContext(ctx, `SELECT `+cols+` FROM mcp_clients WHERE id = ?`, t.OwnerID))
	if errors.Is(err, sql.ErrNoRows) || err == nil && !now.active() {
		return Client{}, store.ErrAccessEnded
	}
	return now, err
}

// Granted reports whether the client may use a location.
func (c Client) Granted(l catalog.Location) bool {
	if l.RemovedAt != nil {
		return false
	}
	if c.AllLocations && l.Kind == catalog.KindSaved {
		return true
	}
	return slices.ContainsFunc(c.Locations, func(g LocationGrant) bool { return g.LocationID == l.ID })
}

// Locations returns the locations the client may use.
func (s *Service) Locations(ctx context.Context, c Client) ([]catalog.Location, error) {
	all, err := s.cat.Locations(ctx, catalog.LocationFilter{})
	if err != nil {
		return nil, err
	}
	var out []catalog.Location
	for _, l := range all {
		if c.Granted(l) {
			out = append(out, l)
		}
	}
	return out, nil
}

// ErrNoLocation is the one answer for a location that does not exist and
// one the client may not use, so locations cannot be probed.
var ErrNoLocation = apperr.New(apperr.CodeNotFound, "no such location is available to this client")

// Location resolves a location reference (slug, alias or ID) the client
// may use.
func (s *Service) Location(ctx context.Context, c Client, ref string) (catalog.Location, error) {
	l, err := s.cat.ActiveLocation(ctx, ref)
	if err != nil || !c.Granted(l) {
		return catalog.Location{}, ErrNoLocation
	}
	return l, nil
}

// Disclose returns a location's coordinates as the client may see them: the
// coarser of the client's level and the location's own privacy.
func (c Client) Disclose(l catalog.Location) (lat, lon *float64) {
	// PublicCoordinates takes the coarser of the level and the privacy.
	return l.PublicCoordinates(c.Coordinates)
}

// Touch counts a request of a client.
func (s *Service) Touch(ctx context.Context, clientID string) {
	_, _ = s.st.Exec(store.Unconfirmed(ctx), "mcp_client.touch", `UPDATE mcp_clients SET last_used_at = ?, request_count = request_count + 1 WHERE id = ?`, time.Now().UnixMilli(), clientID)
}

// Log records one tool call (without arguments: they may hold event
// content).
func (s *Service) Log(ctx context.Context, clientID, tool, outcome string, status int, dur time.Duration, requestID string) {
	_, _ = s.st.Exec(store.Unconfirmed(ctx), "mcp_client.log", `INSERT INTO mcp_requests (at, client_id, tool, outcome, status, duration_ms, request_id) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		time.Now().UnixMilli(), clientID, tool, outcome, status, dur.Milliseconds(), requestID)
}

// Request is a logged tool call.
type Request struct {
	At         time.Time `json:"at"`
	ClientID   string    `json:"client_id"`
	Tool       string    `json:"tool"`
	Outcome    string    `json:"outcome"`
	Status     int       `json:"status"`
	DurationMS int64     `json:"duration_ms"`
	RequestID  string    `json:"request_id"`
}

// Requests lists the latest calls of a client ("" for all).
func (s *Service) Requests(ctx context.Context, clientID string, limit int) ([]Request, error) {
	q := `SELECT at, client_id, tool, outcome, status, duration_ms, request_id FROM mcp_requests`
	var args []any
	if clientID != "" {
		q += ` WHERE client_id = ?`
		args = append(args, clientID)
	}
	rows, err := s.st.Read().QueryContext(ctx, q+` ORDER BY at DESC, id DESC LIMIT ?`, append(args, limit)...)
	return store.Collect(rows, err, func(r *sql.Rows) (Request, error) {
		var q Request
		var at int64
		err := r.Scan(&at, &q.ClientID, &q.Tool, &q.Outcome, &q.Status, &q.DurationMS, &q.RequestID)
		q.At = sqlitedb.FromMillis(at)
		return q, err
	})
}

type bucket struct {
	tokens float64
	last   time.Time
}

// Allow takes one request from the client's per-minute budget.
func (s *Service) Allow(c Client) bool {
	if c.RatePerMinute <= 0 {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	b, ok := s.buckets[c.ID]
	if !ok {
		b = &bucket{tokens: float64(c.RatePerMinute), last: now}
		s.buckets[c.ID] = b
	}
	b.tokens = min(float64(c.RatePerMinute), b.tokens+now.Sub(b.last).Minutes()*float64(c.RatePerMinute))
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}
