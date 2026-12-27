package app_test

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aurimasniekis/go-cirrus/internal/provider/providertest"
)

// Cirrus's own work writes without a caller: with nothing but a location, a
// rule and a webhook, a running server collects, backfills, stores warnings,
// evaluates the rule and delivers.
func TestBackgroundWork(t *testing.T) {
	s := openSite(t)
	admin := s.signIn("admin") // the account the configuration made
	admin.want(201, "POST", "/api/v1/locations", obj{"name": "Vilnius", "slug": "vilnius", "latitude": 54.6892, "longitude": 25.2798,
		"timezone": "Europe/Vilnius", "country": "LT"}, nil)
	admin.want(201, "POST", "/api/v1/rules", obj{"name": "any", "definition": obj{"match": "all", "conditions": []obj{
		{"source": "current", "metric": "temperature", "operator": "gt", "value": -80}}}}, nil)
	admin.want(201, "POST", "/api/v1/webhooks", webhook("hook"), nil)
	var delivered atomic.Int64
	s.a.Webhooks.Client = &http.Client{Transport: providertest.Transport(func(*http.Request) (int, string) {
		delivered.Add(1)
		return 200, ""
	})}

	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- s.a.Run(ctx) }()
	defer func() {
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	count := func(query string) (n int) {
		t.Helper()
		if err := s.a.Store.Read().QueryRowContext(t.Context(), query).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, step := range []struct{ what, query string }{
		{"collection", `SELECT count(*) FROM collection_attempts WHERE outcome = 'ok'`},
		{"provider health", `SELECT count(*) FROM providers WHERE health = 'ok'`},
		{"sites", `SELECT count(*) FROM provider_sites`},
		{"station binding", `SELECT count(*) FROM location_bindings WHERE kind = 'station'`},
		{"observation", `SELECT count(*) FROM observations`},
		{"daily summary", `SELECT count(*) FROM daily_summaries`},
		{"forecast", `SELECT count(*) FROM forecast_snapshots`},
		{"warning", `SELECT count(*) FROM weather_alerts`},
		{"backfill progress", `SELECT count(*) FROM backfills WHERE days_done > 0`},
		{"rule state", `SELECT count(*) FROM weather_rule_states WHERE state = 'active'`},
		{"published event", `SELECT count(*) FROM published_events`},
		{"delivery", `SELECT count(*) FROM webhook_deliveries WHERE status = 'succeeded'`},
	} {
		eventually(t, step.what, func() bool { return count(step.query) > 0 })
		if step.what == "station binding" {
			// The station is known now: do not wait for the next round.
			admin.want(200, "POST", "/api/v1/jobs/run", obj{}, nil)
			day := time.Now().AddDate(0, 0, -1).UTC().Format(time.DateOnly)
			admin.want(201, "POST", "/api/v1/backfills", obj{"location": "vilnius", "provider": "meteo-lt",
				"capability": "historical_observations", "from": day, "to": day}, nil)
		}
	}
	if delivered.Load() == 0 {
		t.Error("nothing reached the webhook")
	}
	if e := admin.events("backfill.create", "&actor_id=collector"); len(e) == 0 || e[0].Actor.Kind != "system" || e[0].Actor.ID != "collector" {
		t.Errorf("backfill recorded %+v", e)
	}
}

// Retention deletes what is due, whoever is signed in.
func TestRetentionWrites(t *testing.T) {
	s := openSite(t)
	admin := s.signIn("admin")
	for _, q := range []string{
		`INSERT INTO mcp_clients (id, slug, name, created_at, updated_at) VALUES ('mcp_old', 'old', 'old', 1, 1)`,
		`INSERT INTO mcp_requests (at, client_id, tool, outcome, status, duration_ms, request_id) VALUES (1, 'mcp_old', 'x', 'ok', 200, 1, '')`,
		`INSERT INTO locations (id, slug, name, latitude, longitude, timezone, kind, removed_at, created_at, updated_at)
			VALUES ('loc_old', 'tmp-old', 'old', 56.95, 24.11, 'UTC', 'temporary', 1, 1, 1)`,
	} {
		if _, err := s.a.Store.Write().ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.a.Retain(t.Context()); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.a.Store.Read().QueryRowContext(t.Context(), `SELECT (SELECT count(*) FROM mcp_requests) + (SELECT count(*) FROM locations)`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d rows left, %v", n, err)
	}
	if e := admin.events("location.purge", ""); len(e) != 1 || e[0].Actor.ID != "retention" {
		t.Errorf("recorded %+v", e)
	}
}
