package terralink_test

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/aurimasniekis/go-x/audit"
	"github.com/aurimasniekis/go-x/auth/rbac"

	"github.com/aurimasniekis/terraform-provider-terralink/sdk/link"
	"github.com/aurimasniekis/terraform-provider-terralink/sdk/linktest"

	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/clients"
	"github.com/aurimasniekis/go-cirrus/internal/fetch"
	"github.com/aurimasniekis/go-cirrus/internal/identity"
	"github.com/aurimasniekis/go-cirrus/internal/provider/builtin"
	"github.com/aurimasniekis/go-cirrus/internal/publish"
	"github.com/aurimasniekis/go-cirrus/internal/rules"
	"github.com/aurimasniekis/go-cirrus/internal/settings"
	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/storetest"
	"github.com/aurimasniekis/go-cirrus/internal/terralink"
)

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

type env struct {
	st       *store.Store
	cat      *catalog.Catalog
	rules    *rules.Service
	clients  *clients.Service
	webhooks *publish.Webhooks
	svc      terralink.Services
	ctx      context.Context
	h        *linktest.Harness
	// hooks counts the hooks that ran.
	hooks map[string]int
}

func setup(t *testing.T) *env {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	st := storetest.Open(t)
	cat := catalog.New(st, builtin.Registry(), fetch.New(fetch.Options{}), log)
	cl, err := clients.New(st, cat)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{st: st, cat: cat, rules: rules.New(st, cat, nil), clients: cl, webhooks: publish.NewWebhooks(st, publish.NewPublisher(st, log)),
		ctx: store.Unconfirmed(store.WithActor(t.Context(), audit.Actor{Kind: audit.KindUser, ID: "u1", Name: "alice"})), hooks: map[string]int{}}
	count := func(name string) func() { return func() { e.hooks[name]++ } }
	e.svc = terralink.Services{Store: st, Catalog: cat, Rules: e.rules, Clients: cl, Webhooks: e.webhooks, Log: log,
		Hooks: terralink.Hooks{Locations: count("locations"), General: count("general"), Collection: count("collection"), Pulse: count("pulse"), Network: count("network")},
		Allow: func(context.Context, rbac.Permission) error { return nil }}
	frozen, err := terralink.New(e.svc)
	if err != nil {
		t.Fatal(err)
	}
	e.h = linktest.New(t, frozen).WithContext(e.ctx)
	if err := cat.Seed(e.ctx, builtin.Seeded()); err != nil {
		t.Fatal(err)
	}
	return e
}

// location adds a saved location directly.
func (e *env) location(t *testing.T, slug string, lat, lon float64) catalog.Location {
	t.Helper()
	l, err := e.cat.CreateLocation(e.ctx, catalog.LocationInput{Slug: slug, Name: slug, Latitude: lat, Longitude: lon, Timezone: "Europe/Vilnius"})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func num(v any) float64 {
	var f float64
	_, _ = fmt.Sscan(fmt.Sprint(v), &f)
	return f
}

func strs(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, x := range list {
		out = append(out, fmt.Sprint(x))
	}
	slices.Sort(out)
	return out
}

func TestNew(t *testing.T) {
	e := setup(t)
	frozen := must(terralink.New(e.svc))
	if got := frozen.ResourceTypes(); !slices.Equal(got, []string{"location", "mcp_client", "provider", "rule", "settings", "webhook"}) {
		t.Fatalf("resources: %v", got)
	}
	if got := frozen.DataSourceTypes(); !slices.Equal(got, []string{"locations", "provider_types", "providers"}) {
		t.Fatalf("data sources: %v", got)
	}
	if _, err := terralink.Handler(frozen, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
}

func TestLocation(t *testing.T) {
	e := setup(t)
	h := e.h
	cfg := map[string]any{
		"name": "Home", "slug": "home", "latitude": 54.6872, "longitude": 25.2797, "timezone": "Europe/Vilnius", "privacy": "private",
		"description": "Old town", "tags": []any{"family", "city"},
		"sources":    map[string]any{"hourly_forecast": []any{"meteo-lt", "open-meteo"}},
		"collection": map[string]any{"open-meteo": []any{"hourly_forecast", "daily_forecast"}},
	}
	st := h.Create("location", cfg)
	l := must(e.cat.Location(e.ctx, "home"))
	if st.Values["id"] != l.ID || st.Values["country"] != "LT" || num(st.Values["position"]) != float64(l.Position) || l.Kind != catalog.KindSaved ||
		l.Privacy != catalog.PrivacyPrivate || !slices.Equal(l.Sources["hourly_forecast"], []string{"meteo-lt", "open-meteo"}) || len(l.Collection["open-meteo"]) != 2 {
		t.Fatalf("created: %v\n%+v", st.Values, l)
	}
	if e.hooks["locations"] != 1 {
		t.Fatalf("hook ran %d times", e.hooks["locations"])
	}
	// Refreshing finds the same: no drift.
	st = h.Read("location", st)
	if st.Values["description"] != "Old town" || st.Values["admin"] != nil || st.Values["elevation"] != nil ||
		strs(st.Values["tags"])[0] != "city" || strs(st.Values["aliases"]) == nil || len(strs(st.Values["aliases"])) != 0 {
		t.Fatalf("read: %v", st.Values)
	}

	// Values Cirrus would change are refused, not rewritten.
	bad := map[string]any{"name": " Home ", "latitude": 54.6872, "longitude": 25.2797}
	if _, err := h.TryUpdate("location", st, bad); err == nil || !strings.Contains(err.Error(), "/name") {
		t.Fatalf("name with spaces: %v", err)
	}
	bad = map[string]any{"name": "Home", "latitude": 54.6872, "longitude": 25.2797, "sources": map[string]any{"hourly_forecast": []any{"nope"}}}
	if _, err := h.TryUpdate("location", st, bad); err == nil || !strings.Contains(err.Error(), "/sources") {
		t.Fatalf("unknown provider: %v", err)
	}

	// A new slug keeps the old one as an alias; what is left out keeps its
	// value (timezone, position) or is cleared (description, sources).
	st = h.Update("location", st, map[string]any{"name": "House", "slug": "house", "latitude": 54.6872, "longitude": 25.2797, "privacy": "exact"})
	l = must(e.cat.Location(e.ctx, "home"))
	if l.Slug != "house" || !slices.Contains(l.Aliases, "home") || l.Description != "" || len(l.Sources) != 0 || l.Timezone != "Europe/Vilnius" {
		t.Fatalf("after the slug change: %+v", l)
	}
	if got := strs(st.Values["aliases"]); !slices.Equal(got, []string{"home"}) || st.Values["slug"] != "house" || st.Values["tags"] != nil {
		t.Fatalf("state after the slug change: %v", st.Values)
	}

	// Destroying removes the location but keeps it, and its history.
	id := l.ID
	if _, err := e.st.Write().ExecContext(e.ctx, `INSERT INTO daily_summaries (location_id, provider_id, date, classification, temperature_max, computed_at)
		VALUES (?, 'prv_test', '2026-12-20', 'observed', -3.5, 1)`, id); err != nil {
		t.Fatal(err)
	}
	history := func() int {
		var n int
		if err := e.st.Read().QueryRowContext(e.ctx, `SELECT COUNT(*) FROM daily_summaries WHERE location_id = ?`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	h.Delete("location", st)
	if n := history(); n != 1 {
		t.Fatalf("history after delete: %d rows", n)
	}
	all := must(e.cat.Locations(e.ctx, catalog.LocationFilter{IncludeRemoved: true}))
	i := slices.IndexFunc(all, func(x catalog.Location) bool { return x.ID == id })
	if i < 0 || all[i].RemovedAt == nil {
		t.Fatalf("after delete: %+v", all)
	}
	if active := must(e.cat.Locations(e.ctx, catalog.LocationFilter{})); slices.ContainsFunc(active, func(x catalog.Location) bool { return x.ID == id }) {
		t.Fatal("a removed location is still active")
	}
	if _, err := h.TryRead("location", st); !link.IsNotFound(err) {
		t.Fatalf("read of a removed location: %v", err)
	}
	// Deleting again is fine.
	h.Delete("location", st)
	// Creating it again brings it back with its ID, at the configured position.
	again := h.Create("location", map[string]any{"name": "House", "slug": "house", "latitude": 54.6872, "longitude": 25.2797, "position": 7, "elevation": 112.5})
	if again.Values["id"] != id || num(again.Values["position"]) != 7 || num(again.Values["elevation"]) != 112.5 {
		t.Fatalf("re-created: %v", again.Values)
	}
	if l = must(e.cat.Location(e.ctx, id)); l.RemovedAt != nil || l.Position != 7 {
		t.Fatalf("revived: %+v", l)
	}
	if n := history(); n != 1 {
		t.Fatalf("history after reviving: %d rows", n)
	}

	// Import by the former slug.
	imp := h.Import("location", "home")
	if imp.Values["id"] != id || imp.Values["slug"] != "house" || imp.Values["description"] != nil || imp.Values["sources"] != nil {
		t.Fatalf("import: %v", imp.Values)
	}
	h.Read("location", imp)
}

// TestLocationPrivate: the exact coordinates of a private location need
// locations:manage.
func TestLocationPrivate(t *testing.T) {
	e := setup(t)
	st := e.h.Create("location", map[string]any{"name": "Secret", "latitude": 54.9, "longitude": 23.9, "privacy": "private"})
	svc := e.svc
	svc.Allow = func(_ context.Context, p rbac.Permission) error {
		if p == identity.LocationsManage {
			return link.PermissionDenied("the API token lacks the permission %s", p)
		}
		return nil
	}
	reader := linktest.New(t, must(terralink.New(svc))).WithContext(e.ctx)
	if _, err := reader.TryRead("location", st); err == nil || !strings.Contains(err.Error(), "locations:manage") {
		t.Fatalf("read without locations:manage: %v", err)
	}
	e.h.Update("location", st, map[string]any{"name": "Secret", "latitude": 54.9, "longitude": 23.9, "privacy": "approximate"})
	if _, err := reader.TryRead("location", st); err != nil {
		t.Fatal(err)
	}
}

func TestProvider(t *testing.T) {
	e := setup(t)
	h := e.h
	cfg := map[string]any{"type": "open_meteo", "slug": "om-pro", "name": "Open-Meteo Pro", "api_key": "secret-key-123456", "api_key_version": 1,
		"config": map[string]any{"model": "ecmwf_ifs025", "capabilities": []any{"hourly_forecast"}, "intervals": map[string]any{"hourly_forecast": 30}}}
	st := h.Create("provider", cfg)
	raw, _ := json.Marshal(st)
	if strings.Contains(string(raw), "secret-key") {
		t.Fatalf("state holds the key: %s", raw)
	}
	if st.Values["api_key"] != nil || st.Values["has_api_key"] != true || st.Values["api_key_hint"] != "…3456" || st.Values["usable"] != true {
		t.Fatalf("created: %v", st.Values)
	}
	p := must(e.cat.Provider(e.ctx, "om-pro"))
	if p.Config.Model != "ecmwf_ifs025" || p.Config.Intervals["hourly_forecast"] != 30 || !p.HasAPIKey {
		t.Fatalf("stored: %+v", p)
	}
	if e.hooks["locations"] != 1 {
		t.Fatalf("hook ran %d times", e.hooks["locations"])
	}
	if st = h.Read("provider", st); st.Values["config"].(map[string]any)["model"] != "ecmwf_ifs025" || st.Values["config"].(map[string]any)["endpoint"] != nil {
		t.Fatalf("read: %v", st.Values)
	}

	// A changed key is not sent without a new version...
	cfg["api_key"] = "other-key-999999"
	st = h.Update("provider", st, cfg)
	if p = must(e.cat.Provider(e.ctx, "om-pro")); p.APIKeyHint != "…3456" {
		t.Fatalf("replaced without a new version: %s", p.APIKeyHint)
	}
	// ...and is with one.
	cfg["api_key_version"] = 2
	st = h.Update("provider", st, cfg)
	if p = must(e.cat.Provider(e.ctx, "om-pro")); p.APIKeyHint != "…9999" || st.Values["api_key_hint"] != "…9999" {
		t.Fatalf("not replaced: %s %v", p.APIKeyHint, st.Values["api_key_hint"])
	}
	// A new version without a key removes the stored one.
	delete(cfg, "api_key")
	cfg["api_key_version"] = 3
	st = h.Update("provider", st, cfg)
	if p = must(e.cat.Provider(e.ctx, "om-pro")); p.HasAPIKey || st.Values["has_api_key"] != false {
		t.Fatalf("not removed: %+v", p)
	}
	if _, err := h.TryUpdate("provider", st, map[string]any{"type": "open_meteo", "config": map[string]any{"countries": []any{"lt"}}}); err == nil ||
		!strings.Contains(err.Error(), "/config") {
		t.Fatalf("lower-case country: %v", err)
	}
	if _, err := h.TryUpdate("provider", st, map[string]any{"type": "open_meteo", "config": map[string]any{"model": "nope"}}); err == nil ||
		!strings.Contains(err.Error(), "/config") {
		t.Fatalf("unknown model: %v", err)
	}

	// MET Norway is unusable until its terms are accepted, by the token's owner.
	met := h.Create("provider", map[string]any{"type": "met_norway"})
	if met.Values["usable"] != false || met.Values["slug"] != "met-norway" || met.Values["name"] == nil || met.Values["terms_accepted_at"] != nil {
		t.Fatalf("met_norway: %v", met.Values)
	}
	met = h.Update("provider", met, map[string]any{"type": "met_norway", "accept_terms": true})
	if met.Values["usable"] != true || met.Values["terms_accepted_by"] != "alice" || met.Values["terms_accepted_at"] == nil {
		t.Fatalf("after accepting: %v", met.Values)
	}
	// Unsetting it does not withdraw the acceptance, and shows no drift.
	met = h.Update("provider", met, map[string]any{"type": "met_norway"})
	if met = h.Read("provider", met); met.Values["usable"] != true || met.Values["accept_terms"] != nil {
		t.Fatalf("after unsetting: %v", met.Values)
	}

	imp := h.Import("provider", "om-pro")
	if imp.Values["id"] != p.ID || imp.Values["config"] == nil || imp.Values["accept_terms"] != nil {
		t.Fatalf("import: %v", imp.Values)
	}
	h.Delete("provider", st)
	if _, err := e.cat.Provider(e.ctx, "om-pro"); err == nil {
		t.Fatal("the provider is still there")
	}
}

func TestRule(t *testing.T) {
	e := setup(t)
	h := e.h
	home := e.location(t, "home", 54.6872, 25.2797)
	if _, err := e.cat.UpdateLocation(e.ctx, home.ID, catalog.LocationInput{Slug: "house", Name: "home", Latitude: home.Latitude, Longitude: home.Longitude,
		Timezone: home.Timezone}, nil); err != nil {
		t.Fatal(err)
	}
	// Spacing, key order and defaults Cirrus fills (match, aggregation,
	// window_hours) make no difference.
	def := `{
  "conditions": [ { "source": "forecast", "metric": "temperature", "operator": "lt", "value": 0 } ],
  "cooldown_minutes": 720
}`
	cfg := map[string]any{"name": "Frost", "severity": "moderate", "locations": []any{"home"}, "definition": def}
	st := h.Create("rule", cfg)
	r := must(e.rules.Get(e.ctx, "frost"))
	c := r.Definition.Conditions[0]
	if st.Values["definition"] != def || r.Definition.Match != "all" || c.Aggregation != "max" || c.WindowHours != 24 || r.Definition.CooldownMinutes != 720 ||
		!slices.Equal(r.Locations, []string{"house"}) || r.Severity != "moderate" {
		t.Fatalf("created: %v %+v", st.Values, r)
	}
	// The location keeps the name the configuration gave it (a former slug).
	if st = h.Read("rule", st); st.Values["definition"] != def || !slices.Equal(strs(st.Values["locations"]), []string{"home"}) || len(strs(st.Values["summary"])) != 1 {
		t.Fatalf("read: %v", st.Values)
	}
	// The same definition written another way is no change.
	same := `{"cooldown_minutes":720,"match":"all","conditions":[{"value":0,"operator":"lt","metric":"temperature","source":"forecast","aggregation":"max","window_hours":24}]}`
	cfg["definition"] = same
	st = h.Update("rule", st, cfg)
	if st.Values["definition"] != same {
		t.Fatalf("update: %v", st.Values["definition"])
	}
	// A change elsewhere shows as drift, as the rule's definition.
	r = must(e.rules.Get(e.ctx, r.ID))
	changed := r.Definition
	changed.CooldownMinutes = 60
	if _, err := e.rules.Update(e.ctx, r.ID, rules.Input{Name: r.Name, Slug: r.Slug, Locations: r.Locations, Definition: changed, Severity: r.Severity}, nil); err != nil {
		t.Fatal(err)
	}
	st = h.Read("rule", st)
	if d, _ := st.Values["definition"].(string); d == same || !strings.Contains(d, `"cooldown_minutes":60`) {
		t.Fatalf("drift not seen: %v", st.Values["definition"])
	}
	st = h.Update("rule", st, cfg)
	if r = must(e.rules.Get(e.ctx, r.ID)); r.Definition.CooldownMinutes != 720 {
		t.Fatalf("not put back: %+v", r.Definition)
	}

	// Unknown fields, invalid conditions and unknown locations point at the attribute.
	cfg["definition"] = `{"conditions":[{"source":"current","metric":"temperature","operator":"gt","value":30}],"severity":"high"}`
	if _, err := h.TryUpdate("rule", st, cfg); err == nil || !strings.Contains(err.Error(), "/definition") || !strings.Contains(err.Error(), "severity") {
		t.Fatalf("unknown field: %v", err)
	}
	cfg["definition"] = `{"conditions":[{"source":"current","metric":"nonsense","operator":"gt","value":30}]}`
	if _, err := h.TryUpdate("rule", st, cfg); err == nil || !strings.Contains(err.Error(), "/definition") {
		t.Fatalf("unknown metric: %v", err)
	}
	cfg["definition"] = same
	cfg["locations"] = []any{"nowhere"}
	if _, err := h.TryUpdate("rule", st, cfg); err == nil || !strings.Contains(err.Error(), "/locations") {
		t.Fatalf("unknown location: %v", err)
	}
	cfg["locations"] = []any{"home", "house"}
	if _, err := h.TryUpdate("rule", st, cfg); err == nil || !strings.Contains(err.Error(), "same location") {
		t.Fatalf("one location twice: %v", err)
	}

	imp := h.Import("rule", "frost")
	if imp.Values["id"] != r.ID || !strings.Contains(imp.Values["definition"].(string), `"cooldown_minutes":720`) ||
		!slices.Equal(strs(imp.Values["locations"]), []string{"house"}) {
		t.Fatalf("import: %v", imp.Values)
	}
	h.Delete("rule", st)
	if _, err := e.rules.Get(e.ctx, r.ID); err == nil {
		t.Fatal("the rule is still there")
	}
}

func TestMCPClient(t *testing.T) {
	e := setup(t)
	h := e.h
	ctx := e.ctx
	home := e.location(t, "home", 54.6872, 25.2797)
	e.location(t, "cabin", 55.1, 26.1)
	ip := netip.MustParseAddr("127.0.0.1")

	cfg := map[string]any{"name": "Assistant", "description": "Weather at home", "locations": []any{"home", "cabin"}, "coordinates": "hidden",
		"history_days": 7, "rate_per_minute": 60, "expires_at": "2099-01-01T00:00:00Z"}
	st := h.Create("mcp_client", cfg)
	tok, _ := st.Values["token"].(string)
	if tok == "" || st.Values["slug"] != "assistant" || st.Values["tools"] != nil || st.Values["expires_at"] != "2099-01-01T00:00:00Z" {
		t.Fatalf("created: %v", st.Values)
	}
	c, err := e.clients.Authenticate(ctx, tok, ip)
	if err != nil || c.Coordinates != "hidden" || c.HistoryDays != 7 || c.RatePerMinute != 60 || len(c.Locations) != 2 || !c.Granted(home) {
		t.Fatalf("the token does not work: %v %+v", err, c)
	}
	// Refresh keeps the token; Cirrus never shows it again.
	if st = h.Read("mcp_client", st); st.Values["token"] != tok || !slices.Equal(strs(st.Values["locations"]), []string{"cabin", "home"}) {
		t.Fatalf("read: %v", st.Values)
	}
	// A grant changed elsewhere shows as drift.
	in := clients.Input{Name: c.Name, Slug: c.Slug, Enabled: &[]bool{true}[0], Coordinates: c.Coordinates, HistoryDays: &c.HistoryDays, RatePerMinute: &c.RatePerMinute,
		ExpiresAt: c.ExpiresAt, Locations: &[]string{"home"}}
	if _, err := e.clients.Update(ctx, c.ID, in, nil); err != nil {
		t.Fatal(err)
	}
	if st = h.Read("mcp_client", st); !slices.Equal(strs(st.Values["locations"]), []string{"home"}) || st.Values["description"] != nil {
		t.Fatalf("drift not seen: %v", st.Values)
	}

	// Changing what the client may do keeps its token.
	cfg["locations"] = []any{"cabin"}
	cfg["all_locations"] = true
	st = h.Update("mcp_client", st, cfg)
	c = must(e.clients.Get(ctx, "assistant"))
	if st.Values["token"] != tok || len(c.Locations) != 1 || c.Locations[0].Location != "cabin" || !c.AllLocations || c.Description != "Weather at home" {
		t.Fatalf("after update: %v %+v", st.Values, c)
	}
	if _, err := e.clients.Authenticate(ctx, tok, ip); err != nil {
		t.Fatalf("the token after an update: %v", err)
	}

	// Raising token_version issues a new token and revokes the old one.
	cfg["token_version"] = 2
	st = h.Update("mcp_client", st, cfg)
	fresh, _ := st.Values["token"].(string)
	if fresh == "" || fresh == tok {
		t.Fatalf("not rotated: %v", st.Values["token"])
	}
	if _, err := e.clients.Authenticate(ctx, tok, ip); err == nil {
		t.Fatal("the replaced token still works")
	}
	if _, err := e.clients.Authenticate(ctx, fresh, ip); err != nil {
		t.Fatalf("the new token: %v", err)
	}
	if st = h.Read("mcp_client", st); st.Values["token"] != fresh {
		t.Fatalf("read after rotation: %v", st.Values["token"])
	}
	// Rotating again revokes the token Terraform issued last.
	cfg["token_version"] = 3
	st = h.Update("mcp_client", st, cfg)
	if _, err := e.clients.Authenticate(ctx, fresh, ip); err == nil {
		t.Fatal("the second token still works")
	}
	if c = must(e.clients.Get(ctx, c.ID)); len(c.Tokens) != 1 {
		t.Fatalf("tokens: %+v", c.Tokens)
	}

	if _, err := h.TryUpdate("mcp_client", st, map[string]any{"name": "Assistant", "expires_at": "tomorrow"}); err == nil || !strings.Contains(err.Error(), "/expires_at") {
		t.Fatalf("bad time: %v", err)
	}
	// Import by slug: the token is not known.
	if imp := h.Import("mcp_client", "assistant"); imp.Values["id"] != c.ID || imp.Values["token"] != nil || !slices.Equal(strs(imp.Values["locations"]), []string{"cabin"}) {
		t.Fatalf("import: %v", imp.Values)
	}
	h.Delete("mcp_client", st)
	if _, err := h.TryRead("mcp_client", st); !link.IsNotFound(err) {
		t.Fatalf("read of a removed client: %v", err)
	}
}

func TestWebhook(t *testing.T) {
	e := setup(t)
	h := e.h
	e.location(t, "home", 54.6872, 25.2797)
	cfg := map[string]any{"name": "Automation", "url": "https://hooks.example.com/cirrus", "locations": []any{"home"},
		"event_types": []any{"alert.*", "rule.triggered", "weather.precipitation_started"}}
	st := h.Create("webhook", cfg)
	secret, _ := st.Values["secret"].(string)
	w := must(e.webhooks.Get(e.ctx, "automation"))
	if secret == "" || !strings.HasSuffix(secret, w.SecretHint) || !slices.Equal(w.Locations, []string{"home"}) || len(w.EventTypes) != 3 ||
		w.TimeoutS != 10 || w.MaxAttempts != 8 {
		t.Fatalf("created: %v %+v", st.Values, w)
	}
	if st = h.Read("webhook", st); st.Values["secret"] != secret || !slices.Equal(strs(st.Values["locations"]), []string{"home"}) {
		t.Fatalf("read: %v", st.Values)
	}
	for attr, bad := range map[string]map[string]any{
		"/event_types": {"name": "Automation", "url": "https://hooks.example.com/cirrus", "event_types": []any{"event.*"}},
		"/locations":   {"name": "Automation", "url": "https://hooks.example.com/cirrus", "locations": []any{"nowhere"}},
		"/url":         {"name": "Automation", "url": "ftp://hooks.example.com/cirrus"},
	} {
		if _, err := h.TryUpdate("webhook", st, bad); err == nil || !strings.Contains(err.Error(), attr) {
			t.Fatalf("%s: %v", attr, err)
		}
	}
	// Every location: no locations.
	st = h.Update("webhook", st, map[string]any{"name": "Automation", "url": "https://hooks.example.com/cirrus", "event_types": []any{"alert.*"}})
	if w = must(e.webhooks.Get(e.ctx, w.ID)); len(w.Locations) != 0 || st.Values["locations"] != nil || st.Values["secret"] != secret {
		t.Fatalf("all locations: %v %+v", st.Values, w)
	}
	cfg["secret_version"] = 1
	st = h.Update("webhook", st, cfg)
	if fresh, _ := st.Values["secret"].(string); fresh == "" || fresh == secret {
		t.Fatalf("not rotated: %v", st.Values["secret"])
	}
	if imp := h.Import("webhook", "automation"); imp.Values["id"] != w.ID || imp.Values["secret"] != nil || !slices.Equal(strs(imp.Values["locations"]), []string{"home"}) {
		t.Fatalf("import: %v", imp.Values)
	}
	h.Delete("webhook", st)
	if _, err := e.webhooks.Get(e.ctx, w.ID); err == nil {
		t.Fatal("the webhook is still there")
	}
}

func TestSettings(t *testing.T) {
	e := setup(t)
	h := e.h
	ctx := e.ctx
	values := `{"timezone": "Europe/Vilnius", "contact": "weather@example.com"}`
	st := h.Create("settings", map[string]any{"section": "general", "values": values})
	eff, _ := st.Values["effective"].(string)
	if !strings.Contains(eff, `"service_name":"Cirrus"`) || !strings.Contains(eff, `"timezone":"Europe/Vilnius"`) || st.Values["has_secret"] != false {
		t.Fatalf("effective: %s", eff)
	}
	if st = h.Read("settings", st); st.Values["values"] != values {
		t.Fatalf("read changed values: %v", st.Values["values"])
	}
	// A change elsewhere shows as drift.
	g := must(settings.Get[settings.General](ctx, e.st.Read()))
	g.ServiceName = "Weather"
	if _, err := settings.Put(ctx, e.st, g, nil); err != nil {
		t.Fatal(err)
	}
	st = h.Read("settings", st)
	if !strings.Contains(st.Values["values"].(string), `"service_name":"Weather"`) {
		t.Fatalf("drift not seen: %v", st.Values["values"])
	}
	st = h.Update("settings", st, map[string]any{"section": "general", "values": values})
	if g = must(settings.Get[settings.General](ctx, e.st.Read())); g.ServiceName != "Cirrus" || g.Contact != "weather@example.com" {
		t.Fatalf("not put back: %+v", g)
	}
	// A field of another section, and a value the section refuses, point at values.
	if _, err := h.TryUpdate("settings", st, map[string]any{"section": "general", "values": `{"concurrency": 3}`}); err == nil || !strings.Contains(err.Error(), "concurrency") {
		t.Fatalf("unknown field: %v", err)
	}
	if _, err := h.TryUpdate("settings", st, map[string]any{"section": "general", "values": `{"timezone": "Mars/Base"}`}); err == nil || !strings.Contains(err.Error(), "/values") {
		t.Fatalf("invalid zone: %v", err)
	}
	if _, err := h.TryUpdate("settings", st, map[string]any{"section": "general", "values": values, "secret_wo": "x", "secret_version": 1}); err == nil ||
		!strings.Contains(err.Error(), "secret_wo") {
		t.Fatalf("a secret for general: %v", err)
	}
	// The contact goes into the User-Agent: the collector is woken.
	if e.hooks["general"] == 0 {
		t.Fatal("changing the general settings ran no hook")
	}
	// Destroying leaves the section as it is.
	h.Delete("settings", st)
	if g = must(settings.Get[settings.General](ctx, e.st.Read())); g.Timezone != "Europe/Vilnius" || g.Contact != "weather@example.com" {
		t.Fatalf("after delete: %+v", g)
	}

	// Hooks run for the sections that have one.
	c := h.Create("settings", map[string]any{"section": "collection", "values": `{"concurrency": 8}`})
	if e.hooks["collection"] != 1 || !strings.Contains(c.Values["effective"].(string), `"concurrency":8`) {
		t.Fatalf("collection: %v %v", e.hooks, c.Values)
	}
	h.Create("settings", map[string]any{"section": "network", "values": `{"allowed_networks": ["10.0.0.0/8"]}`})
	if nw := must(settings.Get[settings.Network](ctx, e.st.Read())); e.hooks["network"] != 1 || !slices.Equal(nw.AllowedNetworks, []string{"10.0.0.0/8"}) {
		t.Fatalf("network: %v %+v", e.hooks, nw)
	}
	// A unit preset fills the units; values stay as written.
	u := h.Create("settings", map[string]any{"section": "units", "values": `{"preset":"imperial"}`})
	if u = h.Read("settings", u); u.Values["values"] != `{"preset":"imperial"}` {
		t.Fatalf("units: %v", u.Values)
	}

	// Pulse credentials go in secret_wo, never in values or state.
	if _, err := h.TryCreate("settings", map[string]any{"section": "pulse", "values": `{"credentials": "x"}`}); err == nil || !strings.Contains(err.Error(), "secret_wo") {
		t.Fatalf("credentials in values: %v", err)
	}
	if _, err := h.TryCreate("settings", map[string]any{"section": "pulse", "values": `{"prefix": "evt.wx"}`, "secret_wo": "not-a-creds-file", "secret_version": 1}); err == nil ||
		!strings.Contains(err.Error(), "/secret_wo") {
		t.Fatalf("bad credentials: %v", err)
	}
	p := h.Create("settings", map[string]any{"section": "pulse", "values": `{"prefix": "evt.wx"}`})
	if e.hooks["pulse"] != 1 || p.Values["has_secret"] != false || strings.Contains(p.Values["effective"].(string), "has_credentials\":true") {
		t.Fatalf("pulse: %v", p.Values)
	}

	// Import of a section never set: its defaults.
	imp := h.Import("settings", "retention")
	if !strings.Contains(imp.Values["effective"].(string), `"audit_days":365`) || imp.Values["values"] != imp.Values["effective"] {
		t.Fatalf("import: %v", imp.Values)
	}
	if imp = h.Read("settings", imp); imp.Values["values"] != imp.Values["effective"] {
		t.Fatalf("read after import: %v", imp.Values)
	}
	if _, err := h.TryRead("settings", &linktest.State{Values: map[string]any{"section": "sync"}}); !link.IsNotFound(err) {
		t.Fatalf("an unknown section: %v", err)
	}
}

func TestDataSources(t *testing.T) {
	e := setup(t)
	h := e.h
	home := e.location(t, "home", 54.6872, 25.2797)
	if _, err := e.cat.UpdateLocation(e.ctx, home.ID, catalog.LocationInput{Name: "home", Latitude: home.Latitude, Longitude: home.Longitude,
		Timezone: home.Timezone, Tags: []string{"family"}}, nil); err != nil {
		t.Fatal(err)
	}
	gone := e.location(t, "gone", 55, 24)
	if err := e.cat.RemoveLocation(e.ctx, gone.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.cat.Temporary(e.ctx, 55.5, 24.5, "", "Europe/Vilnius"); err != nil {
		t.Fatal(err)
	}
	out := must(h.ReadDataSource("locations", map[string]any{}))
	list, _ := out["locations"].([]any)
	if len(list) != 1 {
		t.Fatalf("locations: %v", out)
	}
	first := list[0].(map[string]any)
	if first["slug"] != "home" || first["country"] != "LT" || first["timezone"] != "Europe/Vilnius" || !slices.Equal(strs(first["tags"]), []string{"family"}) {
		t.Fatalf("location: %v", first)
	}
	if out = must(h.ReadDataSource("locations", map[string]any{"tag": "work"})); len(out["locations"].([]any)) != 0 {
		t.Fatalf("by tag: %v", out)
	}

	out = must(h.ReadDataSource("providers", map[string]any{}))
	provs, _ := out["providers"].([]any)
	if len(provs) != len(builtin.Seeded()) {
		t.Fatalf("providers: %v", out)
	}
	for _, p := range provs {
		if m := p.(map[string]any); m["usable"] != true || m["health"] != catalog.HealthUnknown {
			t.Fatalf("provider: %v", m)
		}
	}

	out = must(h.ReadDataSource("provider_types", map[string]any{}))
	types, _ := out["types"].([]any)
	found := false
	for _, x := range types {
		if m := x.(map[string]any); m["type"] == "met_norway" {
			found = m["terms_acceptance"] == true && slices.Contains(strs(m["capabilities"]), "hourly_forecast")
		}
	}
	if len(types) != len(builtin.Adapters()) || !found {
		t.Fatalf("provider types: %v", out)
	}
}
