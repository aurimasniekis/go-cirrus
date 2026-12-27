package catalog_test

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/aurimasniekis/go-x/apperr"
	"github.com/aurimasniekis/go-x/audit"

	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/fetch"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/provider/builtin"
	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/storetest"
)

func open(t *testing.T) (*catalog.Catalog, context.Context, *store.Store) {
	st := storetest.Open(t)
	c := catalog.New(st, builtin.Registry(), fetch.New(fetch.Options{UserAgent: "test"}), slog.New(slog.DiscardHandler))
	ctx := store.Unconfirmed(store.WithActor(t.Context(), audit.Actor{Kind: audit.KindUser, ID: "u1", Name: "alice"}))
	return c, ctx, st
}

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{"Šiauliai": "siauliai", "Vilnius, Old Town": "vilnius-old-town", "Łódź": "lodz", "   ": "location"} {
		if got := catalog.Slugify(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

func TestProvidersSealKeysAndGateTerms(t *testing.T) {
	c, ctx, st := open(t)
	if err := c.Seed(ctx, builtin.Seeded()); err != nil {
		t.Fatal(err)
	}
	list, _ := c.Providers(ctx)
	if len(list) != 4 {
		t.Fatalf("%d seeded", len(list))
	}
	// Seeding happens once: deleting does not bring providers back.
	for _, p := range list {
		if err := c.DeleteProvider(ctx, p.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.Seed(ctx, builtin.Seeded()); err != nil {
		t.Fatal(err)
	}
	if list, _ = c.Providers(ctx); len(list) != 0 {
		t.Fatal("seeded twice")
	}

	om, err := c.CreateProvider(ctx, catalog.ProviderInput{Type: "open_meteo", Slug: "om-pro", APIKey: "secret-key-123456"})
	if err != nil {
		t.Fatal(err)
	}
	if !om.HasAPIKey || om.APIKeyHint != "…3456" || !om.Usable {
		t.Fatalf("%+v", om)
	}
	var raw []byte
	_ = st.Read().QueryRowContext(ctx, `SELECT secret FROM providers WHERE id = ?`, om.ID).Scan(&raw)
	if strings.Contains(string(raw), "secret-key") {
		t.Fatal("the key is stored in clear")
	}
	if _, err := c.Client(ctx, om); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateProvider(ctx, catalog.ProviderInput{Type: "meteo_lt", APIKey: "x"}); apperr.CodeOf(err) != apperr.CodeInvalid {
		t.Fatalf("a key for a keyless provider: %v", err)
	}

	met, err := c.CreateProvider(ctx, catalog.ProviderInput{Type: "met_norway"})
	if err != nil {
		t.Fatal(err)
	}
	if met.Usable || !strings.Contains(met.Problem, "terms") {
		t.Fatalf("usable without accepted terms: %+v", met)
	}
	if _, err := c.Client(ctx, met); err == nil {
		t.Fatal("opened without accepted terms")
	}
	met, err = c.UpdateProvider(ctx, met.ID, catalog.ProviderInput{AcceptTerms: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !met.Usable || met.TermsAcceptedBy != "alice" || met.TermsAcceptedAt == nil {
		t.Fatalf("%+v", met)
	}
	if _, err := c.CreateProvider(ctx, catalog.ProviderInput{Type: "open_meteo", Slug: "local", Config: provider.Config{Endpoint: "http://127.0.0.1:8080"}}); err == nil {
		t.Fatal("a loopback endpoint was accepted without an allowed network")
	}
}

func TestLocationLifecycleKeepsHistory(t *testing.T) {
	c, ctx, st := open(t)
	om, _ := c.CreateProvider(ctx, catalog.ProviderInput{Type: "open_meteo"})
	lt, _ := c.CreateProvider(ctx, catalog.ProviderInput{Type: "meteo_lt"})
	alarm, _ := c.CreateProvider(ctx, catalog.ProviderInput{Type: "meteoalarm"})

	home, err := c.CreateLocation(ctx, catalog.LocationInput{Name: "Vilnius", Latitude: 54.6872, Longitude: 25.2797, Timezone: "Europe/Vilnius"})
	if err != nil {
		t.Fatal(err)
	}
	if home.Slug != "vilnius" || home.Country != "LT" || home.Privacy != catalog.PrivacyApproximate {
		t.Fatalf("%+v", home)
	}
	regions := home.Regions(alarm.ID)
	if len(regions) < 2 {
		t.Fatalf("warning areas %v", regions)
	}
	if _, err := c.CreateLocation(ctx, catalog.LocationInput{Name: "Vilnius", Latitude: 1, Longitude: 1}); apperr.CodeOf(err) != apperr.CodeAlreadyExists {
		t.Fatalf("duplicate slug: %v", err)
	}

	// Sources: chosen order first, then the rest by rank.
	provs, _ := c.Providers(ctx)
	src := home.SourcesFor(provider.HourlyForecast, provs)
	if len(src) != 2 || src[0].ID != lt.ID {
		t.Fatalf("default hourly sources %v", slugs(src))
	}
	home, err = c.UpdateLocation(ctx, "vilnius", catalog.LocationInput{Name: "Home", Slug: "home", Latitude: home.Latitude, Longitude: home.Longitude,
		Timezone: home.Timezone, Sources: map[provider.Capability][]string{provider.HourlyForecast: {"open-meteo"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if src = home.SourcesFor(provider.HourlyForecast, provs); src[0].ID != om.ID {
		t.Fatalf("chosen hourly sources %v", slugs(src))
	}
	if got, err := c.Location(ctx, "vilnius"); err != nil || got.ID != home.ID {
		t.Fatalf("the old slug no longer resolves: %v", err)
	}

	// Removing keeps history; re-creating with the slug brings it back.
	if _, err := st.Write().ExecContext(ctx, `INSERT INTO observations (location_id, provider_id, classification, observed_at, temperature, retrieved_at)
		VALUES (?, ?, 'observed', 1, -3.5, 1)`, home.ID, lt.ID); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveLocation(ctx, "home"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ActiveLocation(ctx, "home"); apperr.CodeOf(err) != apperr.CodeNotFound {
		t.Fatal("a removed location is active")
	}
	back, err := c.CreateLocation(ctx, catalog.LocationInput{Name: "Home", Slug: "home", Latitude: 54.6872, Longitude: 25.2797})
	if err != nil || back.ID != home.ID {
		t.Fatalf("not restored: %v", err)
	}
	var n int
	_ = st.Read().QueryRowContext(ctx, `SELECT COUNT(*) FROM observations WHERE location_id = ?`, back.ID).Scan(&n)
	if n != 1 {
		t.Fatal("history lost")
	}
	if err := c.PurgeLocation(ctx, "home"); apperr.CodeOf(err) != apperr.CodePrecondition {
		t.Fatalf("purged an active location: %v", err)
	}
	pub, _ := back.PublicCoordinates("exact")
	if *pub != 54.69 {
		t.Errorf("approximate latitude %v", *pub)
	}

	// Removed again, it comes back under its former slug too, at the
	// position asked for, and the later slug becomes an alias.
	if err := c.RemoveLocation(ctx, "home"); err != nil {
		t.Fatal(err)
	}
	pos := 7
	old, err := c.CreateLocation(ctx, catalog.LocationInput{Name: "Vilnius", Slug: "vilnius", Latitude: 54.6872, Longitude: 25.2797, Position: &pos})
	if err != nil || old.ID != home.ID || old.Slug != "vilnius" || old.Position != 7 {
		t.Fatalf("not restored under the former slug: %+v %v", old, err)
	}
	if got, err := c.Location(ctx, "home"); err != nil || got.ID != home.ID {
		t.Fatalf("the later slug is no alias: %v", err)
	}
}

func slugs(ps []catalog.Provider) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Slug)
	}
	return out
}
