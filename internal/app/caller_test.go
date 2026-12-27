package app_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aurimasniekis/go-x/auth/rbac"
	"github.com/aurimasniekis/go-x/auth/sqlstore"
	"github.com/aurimasniekis/go-x/auth/token"
	"github.com/aurimasniekis/go-x/auth/webapi"
	"github.com/aurimasniekis/go-x/sqlitedb"

	"github.com/aurimasniekis/go-cirrus/internal/app"
	"github.com/aurimasniekis/go-cirrus/internal/clients"
	"github.com/aurimasniekis/go-cirrus/internal/identity"
	"github.com/aurimasniekis/go-cirrus/internal/provider/providertest"
	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/terralink"
)

type answered struct {
	status int
	code   string
}

// endBeforeWrite sends a request and runs end after the server has let it in
// and before it can write: end holds the only write connection, which the
// request then waits for. seen gets the transaction after end.
func endBeforeWrite(t *testing.T, s *site, send func() answer, end func(*sqlitedb.Tx) error, seen func(*sqlitedb.Tx)) answered {
	t.Helper()
	answers := make(chan answer, 1)
	err := s.a.Store.DB.Tx(t.Context(), "test.end_access", func(tx *sqlitedb.Tx) error {
		waits := s.a.Store.Write().Stats().WaitCount
		go func() { answers <- send() }()
		eventually(t, "request waiting to write", func() bool {
			if len(answers) != 0 {
				got := <-answers
				t.Fatalf("answered before it could write: %d %s %v", got.status, got.body, got.err)
			}
			return s.a.Store.Write().Stats().WaitCount > waits
		})
		if err := end(tx); err != nil {
			return err
		}
		seen(tx)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-answers:
		if got.err != nil {
			t.Fatal(got.err)
		}
		var p struct{ Code string }
		_ = json.Unmarshal(got.body, &p)
		return answered{got.status, p.Code}
	case <-time.After(30 * time.Second):
		t.Fatal("no answer")
		return answered{}
	}
}

// storedData is what the changes of these tests would alter.
func storedData(t *testing.T, q interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}) string {
	t.Helper()
	var out string
	err := q.QueryRowContext(t.Context(), `SELECT json_array(
		(SELECT json_group_array(json_array(username, display_name, password_hash, disabled, totp_enabled, updated_at)) FROM users),
		(SELECT json_group_array(json_array(user_id, role)) FROM user_roles),
		(SELECT json_group_array(json_array(section, value)) FROM settings),
		(SELECT json_group_array(json_array(slug, enabled, version)) FROM providers),
		(SELECT json_group_array(json_array(slug, version, removed_at, expires_at)) FROM locations),
		(SELECT json_group_array(json_array(location_id, provider_id, code)) FROM location_bindings),
		(SELECT json_group_array(json_array(slug, version)) FROM weather_rules),
		(SELECT count(*) FROM weather_rule_states),
		(SELECT json_group_array(json_array(slug, version)) FROM mcp_clients),
		(SELECT json_group_array(json_array(id, name, expires_at, revoked_at)) FROM mcp_auth_tokens),
		(SELECT json_group_array(json_array(name, version, hex(secret))) FROM webhooks),
		(SELECT json_group_array(json_array(id, status, attempts, delivered_at)) FROM webhook_deliveries),
		(SELECT json_group_array(json_array(id, status)) FROM backfills),
		(SELECT json_group_array(json_array(id, next_run_at)) FROM collection_jobs),
		(SELECT json_group_array(json_array(id, next_attempt_at)) FROM event_outbox))`).Scan(&out)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// scene is an administrator of their own, signed in or with an API token, and
// something for them to change.
type scene struct {
	t *testing.T
	s *site
	// admin stays an administrator, to look at what happened.
	admin, caller *caller
	id, bob       string
	mcp, mcpToken string
}

func newScene(t *testing.T, withToken bool) *scene {
	t.Helper()
	s := openSite(t)
	// Test deliveries stay in the process.
	s.a.Webhooks.Client = &http.Client{Transport: providertest.Transport(func(*http.Request) (int, string) { return 200, "" })}
	c := &scene{t: t, s: s, admin: s.signIn("admin")}
	c.id, c.bob = c.admin.addUser("carol", "admin"), c.admin.addUser("bob", "viewer")
	for _, l := range []obj{
		{"name": "Vilnius", "slug": "vilnius", "latitude": 54.6892, "longitude": 25.2798, "timezone": "Europe/Vilnius", "country": "LT"},
		{"name": "Kaunas", "slug": "kaunas", "latitude": 54.8985, "longitude": 23.9036, "timezone": "Europe/Vilnius", "country": "LT", "collect": false},
	} {
		c.admin.want(201, "POST", "/api/v1/locations", l, nil)
	}
	c.admin.want(201, "POST", "/api/v1/rules", rule("frost"), nil)
	c.admin.want(201, "POST", "/api/v1/webhooks", webhook("hook"), nil)
	var made struct {
		Client struct {
			ID     string
			Tokens []struct{ ID string }
		}
	}
	c.admin.want(201, "POST", "/api/v1/mcp-clients", obj{"name": "agent"}, &made)
	c.mcp, c.mcpToken = made.Client.ID, made.Client.Tokens[0].ID
	if err := s.a.Collector.Plan(app.System(t.Context(), "collector")); err != nil {
		t.Fatal(err)
	}
	c.caller = s.signIn("carol")
	if withToken {
		c.caller = s.withToken(c.caller.issue().Token)
		// The first use of a token is recorded, which writes too.
		c.caller.want(200, "GET", "/api/v1/users", nil, nil)
	}
	return c
}

func rule(name string) obj {
	return obj{"name": name, "definition": obj{"match": "all", "conditions": []obj{{"source": "current", "metric": "temperature", "operator": "lt", "value": 0}}}}
}

func webhook(name string) obj {
	return obj{"name": name, "url": "https://hooks.example.com/a", "enabled": true}
}

// change is one change that an administrator asks for. prepare reads what it
// needs and returns the request.
type change struct {
	name, action string
	status       int // when it is allowed
	// tokens marks a change only an API token can ask for.
	tokens  bool
	prepare func(*scene) func() answer
}

func request(method, path string, body any) func(*scene) func() answer {
	return func(c *scene) func() answer { return func() answer { return c.caller.do(method, path, body, nil) } }
}

func replace(path string, body any) func(*scene) func() answer {
	return func(c *scene) func() answer {
		etag := c.caller.want(200, "GET", path, nil, nil).header.Get("ETag")
		return func() answer { return c.caller.do("PUT", path, body, http.Header{"If-Match": {etag}}) }
	}
}

// edit is replace for a path under a location, rule or other thing that the
// scene made, whose ID only the scene knows.
func edit(path func(*scene) string, body any) func(*scene) func() answer {
	return func(c *scene) func() answer { return replace(path(c), body)(c) }
}

func (c *scene) exec(query string, args ...any) {
	c.t.Helper()
	if _, err := c.s.a.Store.Write().ExecContext(c.t.Context(), query, args...); err != nil {
		c.t.Fatal(err)
	}
}

// resource is the path and body of a request of the Terraform provider.
func (c *scene) resource(resource, op string, fields obj) (string, obj) {
	c.t.Helper()
	link, err := terralink.New(terralink.Services{})
	if err != nil {
		c.t.Fatal(err)
	}
	body := obj{"protocol": "1", "contract": link.Contract()}
	for k, v := range fields {
		body[k] = v
	}
	return terralink.Prefix + "/v1/links/" + link.ID() + "/resources/" + resource + "/" + op, body
}

// state is what Terraform holds of an existing resource.
func (c *scene) state(resource, ref string) (state obj) {
	c.t.Helper()
	url, body := c.resource(resource, "import", obj{"import_id": ref})
	var out struct{ State obj }
	// Terraform signs in with a token only.
	c.s.withToken(c.admin.issue().Token).want(200, "POST", url, body, &out)
	return out.State
}

// terraform creates a resource the way the Terraform provider does.
func terraform(resource string, planned obj) func(*scene) func() answer {
	return func(c *scene) func() answer {
		url, body := c.resource(resource, "create", obj{"planned": planned, "config": planned})
		return request("POST", url, body)(c)
	}
}

// terraformUpdate changes what is at ref as set says. What set leaves nil the
// server decides.
func terraformUpdate(resource, ref string, set obj) func(*scene) func() answer {
	return func(c *scene) func() answer {
		prior, planned := c.state(resource, ref), c.state(resource, ref)
		unknown := []string{}
		for k, v := range set {
			planned[k] = v
			if v == nil {
				unknown = append(unknown, "/"+k)
			}
		}
		url, body := c.resource(resource, "update", obj{"prior": prior, "planned": planned, "config": planned, "unknown_paths": unknown})
		return request("POST", url, body)(c)
	}
}

func terraformDelete(resource, ref string) func(*scene) func() answer {
	return func(c *scene) func() answer {
		url, body := c.resource(resource, "delete", obj{"prior": c.state(resource, ref)})
		return request("POST", url, body)(c)
	}
}

func changes() []change {
	return []change{
		{name: "create user", action: "user.create", status: 201, prepare: request("POST", "/api/v1/users", obj{"username": "dave", "roles": []string{"admin"}, "password": adminPw})},
		{name: "change roles", action: "user.update", status: 200, prepare: func(c *scene) func() answer {
			return replace("/api/v1/users/"+c.bob, obj{"username": "bob", "roles": []string{"admin"}})(c)
		}},
		{name: "delete user", action: "user.delete", status: 204, prepare: func(c *scene) func() answer {
			return request("DELETE", "/api/v1/users/"+c.bob, nil)(c)
		}},
		{name: "reset two-factor", action: "user.reset_two_factor", status: 204, prepare: func(c *scene) func() answer {
			if _, err := c.s.a.Store.Write().ExecContext(c.t.Context(), "UPDATE users SET totp_enabled = 1 WHERE id = ?", c.bob); err != nil {
				c.t.Fatal(err)
			}
			return request("POST", "/api/v1/users/"+c.bob+"/reset-two-factor", nil)(c)
		}},
		{name: "settings", action: "settings.update", status: 200, prepare: replace("/api/v1/settings/units", obj{"preset": "imperial",
			"temperature": "fahrenheit", "wind_speed": "mph", "precipitation": "in", "snow": "in", "pressure": "inhg", "distance": "mi"})},
		{name: "create location", action: "location.create", status: 201, prepare: request("POST", "/api/v1/locations",
			obj{"name": "Riga", "slug": "riga", "latitude": 56.9496, "longitude": 24.1052, "timezone": "Europe/Riga"})},
		{name: "remove location", action: "location.delete", status: 204, prepare: request("DELETE", "/api/v1/locations/kaunas", nil)},
		{name: "remove provider", action: "provider.delete", status: 204, prepare: request("DELETE", "/api/v1/providers/open-meteo", nil)},
		{name: "refresh sites", action: "provider.sites", status: 200, prepare: request("POST", "/api/v1/providers/meteo-lt/sites/refresh", nil)},
		{name: "create rule", action: "rule.create", status: 201, prepare: request("POST", "/api/v1/rules", rule("ice"))},
		// Two locations, one entry.
		{name: "evaluate rules", action: "rule.evaluate", status: 204, prepare: request("POST", "/api/v1/rules/evaluate", nil)},
		{name: "run jobs", action: "job.run", status: 200, prepare: request("POST", "/api/v1/jobs/run", obj{})},
		{name: "backfill", action: "backfill.create", status: 201, prepare: func(c *scene) func() answer {
			day := time.Now().UTC().AddDate(0, 0, -3).Format(time.DateOnly)
			return request("POST", "/api/v1/backfills", obj{"location": "vilnius", "provider": "open-meteo", "capability": "historical_modeled", "from": day, "to": day})(c)
		}},
		{name: "create webhook", action: "webhook.create", status: 201, prepare: request("POST", "/api/v1/webhooks", webhook("other"))},
		{name: "test Pulse", action: "pulse.test", status: 200, prepare: func(c *scene) func() answer {
			if _, err := c.s.a.Store.Write().ExecContext(c.t.Context(), `INSERT INTO event_outbox (id, subject, type, payload, created_at, next_attempt_at)
				VALUES ('pev_waits', 'evt.cirrus.test', 'cirrus.test.v1', x'7b7d', 1, 9999999999999)`); err != nil {
				c.t.Fatal(err)
			}
			return request("POST", "/api/v1/publishing/pulse/test", nil)(c)
		}},
		{name: "create client", action: "mcp_client.create", status: 201, prepare: request("POST", "/api/v1/mcp-clients", obj{"name": "second"})},
		{name: "delete client", action: "mcp_client.delete", status: 204, prepare: func(c *scene) func() answer {
			return request("DELETE", "/api/v1/mcp-clients/"+c.mcp, nil)(c)
		}},
		{name: "issue client token", action: "mcp_client.issue_token", status: 201, prepare: func(c *scene) func() answer {
			return request("POST", "/api/v1/mcp-clients/"+c.mcp+"/tokens", obj{"name": "more"})(c)
		}},
		{name: "change client token", action: "mcp_client.update_token", status: 200, prepare: func(c *scene) func() answer {
			return request("PATCH", "/api/v1/mcp-clients/"+c.mcp+"/tokens/"+c.mcpToken, obj{"name": "renamed", "ttl_days": 3})(c)
		}},
		{name: "revoke client token", action: "mcp_client.revoke_token", status: 204, prepare: func(c *scene) func() answer {
			return request("DELETE", "/api/v1/mcp-clients/"+c.mcp+"/tokens/"+c.mcpToken, nil)(c)
		}},
		{name: "terraform settings", action: "settings.update", status: 200, tokens: true, prepare: terraform("settings",
			obj{"section": "general", "values": `{"service_name":"Terraform"}`})},
		{name: "terraform location", action: "location.create", status: 200, tokens: true, prepare: terraform("location",
			obj{"name": "Riga", "slug": "riga", "latitude": 56.9496, "longitude": 24.1052, "timezone": "Europe/Riga"})},

		{name: "create provider", action: "provider.create", status: 201, prepare: request("POST", "/api/v1/providers",
			obj{"type": "open_meteo", "slug": "second", "config": obj{}})},
		// The slug of a removed location brings it back.
		{name: "restore location", action: "location.create", status: 201, prepare: func(c *scene) func() answer {
			c.admin.want(204, "DELETE", "/api/v1/locations/kaunas", nil, nil)
			return request("POST", "/api/v1/locations", obj{"name": "Kaunas", "slug": "kaunas", "latitude": 54.8985, "longitude": 23.9036,
				"timezone": "Europe/Vilnius"})(c)
		}},
		{name: "change provider", action: "provider.update", status: 200, prepare: replace("/api/v1/providers/open-meteo",
			obj{"type": "open_meteo", "slug": "open-meteo", "name": "Renamed", "config": obj{}})},
		{name: "change location", action: "location.update", status: 200, prepare: replace("/api/v1/locations/kaunas",
			obj{"name": "Kaunas old town", "slug": "kaunas", "latitude": 54.8985, "longitude": 23.9036, "timezone": "Europe/Vilnius", "country": "LT", "collect": false})},
		{name: "purge location", action: "location.purge", status: 204, prepare: func(c *scene) func() answer {
			c.admin.want(204, "DELETE", "/api/v1/locations/kaunas", nil, nil)
			return request("DELETE", "/api/v1/locations/kaunas?purge=true", nil)(c)
		}},
		{name: "bind location", action: "location.bind", status: 200, prepare: request("POST", "/api/v1/locations/vilnius/bindings",
			obj{"provider": "meteoalarm", "kind": "region", "code": "LT000"})},
		{name: "change rule", action: "rule.update", status: 200, prepare: replace("/api/v1/rules/frost", rule("hard frost"))},
		{name: "delete rule", action: "rule.delete", status: 204, prepare: request("DELETE", "/api/v1/rules/frost", nil)},
		{name: "cancel backfill", action: "backfill.cancel", status: 200, prepare: func(c *scene) func() answer {
			day := time.Now().UTC().AddDate(0, 0, -3).Format(time.DateOnly)
			var made struct{ ID string }
			c.admin.want(201, "POST", "/api/v1/backfills", obj{"location": "vilnius", "provider": "open-meteo", "capability": "historical_modeled", "from": day, "to": day}, &made)
			return request("POST", "/api/v1/backfills/"+made.ID+"/cancel", nil)(c)
		}},
		{name: "change webhook", action: "webhook.update", status: 200, prepare: replace("/api/v1/webhooks/hook", webhook("renamed"))},
		{name: "rotate webhook secret", action: "webhook.rotate_secret", status: 200, prepare: request("POST", "/api/v1/webhooks/hook/rotate-secret", nil)},
		{name: "delete webhook", action: "webhook.delete", status: 204, prepare: request("DELETE", "/api/v1/webhooks/hook", nil)},
		{name: "test webhook", action: "webhook.test", status: 200, prepare: request("POST", "/api/v1/webhooks/hook/test", nil)},
		{name: "redeliver webhook", action: "webhook.redeliver", status: 200, prepare: func(c *scene) func() answer {
			var sent struct{ ID string }
			c.admin.want(200, "POST", "/api/v1/webhooks/hook/test", nil, &sent)
			c.exec("UPDATE webhook_deliveries SET status = 'dead' WHERE id = ?", sent.ID)
			return request("POST", "/api/v1/webhook-deliveries/"+sent.ID+"/redeliver", nil)(c)
		}},
		{name: "change client", action: "mcp_client.update", status: 200, prepare: edit(func(c *scene) string { return "/api/v1/mcp-clients/" + c.mcp },
			obj{"name": "agent", "description": "changed"})},
		{name: "Pulse settings", action: "settings.update", status: 200, prepare: replace("/api/v1/settings/pulse",
			obj{"enabled": false, "url": "tls://pulse.example.com:4222", "prefix": "evt.other", "weather_events": true, "alert_events": true,
				"rule_events": true, "system_events": true})},

		{name: "terraform change settings", action: "settings.update", status: 200, tokens: true, prepare: terraformUpdate("settings", "general",
			obj{"values": `{"service_name":"Terraform"}`, "effective": nil})},
		{name: "terraform change location", action: "location.update", status: 200, tokens: true, prepare: terraformUpdate("location", "kaunas",
			obj{"name": "Kaunas old town"})},
		{name: "terraform remove location", action: "location.delete", status: 200, tokens: true, prepare: terraformDelete("location", "kaunas")},
		{name: "terraform create provider", action: "provider.create", status: 200, tokens: true, prepare: terraform("provider",
			obj{"type": "open_meteo", "slug": "second"})},
		{name: "terraform change provider", action: "provider.update", status: 200, tokens: true, prepare: terraformUpdate("provider", "open-meteo",
			obj{"name": "Renamed"})},
		{name: "terraform remove provider", action: "provider.delete", status: 200, tokens: true, prepare: terraformDelete("provider", "open-meteo")},
		{name: "terraform create rule", action: "rule.create", status: 200, tokens: true, prepare: terraform("rule",
			obj{"name": "ice", "definition": `{"conditions":[{"source":"current","metric":"temperature","operator":"lt","value":0}]}`})},
		{name: "terraform change rule", action: "rule.update", status: 200, tokens: true, prepare: terraformUpdate("rule", "frost",
			obj{"name": "hard frost"})},
		{name: "terraform remove rule", action: "rule.delete", status: 200, tokens: true, prepare: terraformDelete("rule", "frost")},
		{name: "terraform create client", action: "mcp_client.create", status: 200, tokens: true, prepare: terraform("mcp_client",
			obj{"name": "second", "enabled": true, "coordinates": "hidden", "history_days": 7, "rate_per_minute": 60})},
		{name: "terraform change client", action: "mcp_client.update", status: 200, tokens: true, prepare: terraformUpdate("mcp_client", "agent",
			obj{"description": "changed"})},
		{name: "terraform remove client", action: "mcp_client.delete", status: 200, tokens: true, prepare: terraformDelete("mcp_client", "agent")},
		{name: "terraform create webhook", action: "webhook.create", status: 200, tokens: true, prepare: terraform("webhook",
			obj{"name": "other", "url": "https://hooks.example.com/b", "enabled": true})},
		{name: "terraform change webhook", action: "webhook.update", status: 200, tokens: true, prepare: terraformUpdate("webhook", "hook",
			obj{"url": "https://hooks.example.com/b"})},
		{name: "terraform remove webhook", action: "webhook.delete", status: 200, tokens: true, prepare: terraformDelete("webhook", "hook")},
	}
}

type ending struct {
	name string
	// token says which caller it applies to; a session otherwise.
	token  bool
	reason string
	want   answered
	end    func(context.Context, *scene, *sqlitedb.Tx) error
}

func endings() []ending {
	exec := func(query string) func(context.Context, *scene, *sqlitedb.Tx) error {
		return func(ctx context.Context, c *scene, tx *sqlitedb.Tx) error {
			_, err := tx.ExecContext(ctx, query, c.id)
			return err
		}
	}
	signOut := func(ctx context.Context, c *scene, tx *sqlitedb.Tx) error {
		_, err := app.Sessions(c.s.a).RevokeUserTx(ctx, tx, c.id, "", "test")
		return err
	}
	revoke := func(ctx context.Context, c *scene, tx *sqlitedb.Tx) error {
		tokens := sqlstore.Tokens[webapi.TokenScope](c.s.a.Store.DB)
		list, err := tokens.ListTx(ctx, tx, token.Filter{OwnerID: c.id})
		for _, t := range list {
			if err == nil {
				err = tokens.RevokeTx(ctx, tx, t.ID, time.Now())
			}
		}
		return err
	}
	disable, demote := exec("UPDATE users SET disabled = 1 WHERE id = ?"), exec("UPDATE user_roles SET role = 'viewer' WHERE user_id = ?")
	ended, removed := answered{401, "unauthenticated"}, answered{403, "forbidden"}
	return []ending{
		{"sessions ended", false, "access_ended", ended, signOut},
		{"disabled", false, "access_ended", ended, disable},
		{"role removed", false, "permission_removed", removed, demote},
		{"token revoked", true, "access_ended", ended, revoke},
		{"owner disabled", true, "access_ended", ended, disable},
		{"owner's role removed", true, "permission_removed", removed, demote},
	}
}

// A change is stored only while its caller may make it: the caller is
// confirmed in the transaction that writes.
func TestChangeNeedsCallerAtWrite(t *testing.T) {
	for _, ch := range changes() {
		for _, e := range endings() {
			// Every ending for one change; for the others one of each kind.
			brief := e.name == "sessions ended" && !ch.tokens || e.name == "token revoked" && ch.tokens || e.name == "owner's role removed"
			if !brief && ch.name != "create user" {
				continue
			}
			t.Run(ch.name+"/"+e.name, func(t *testing.T) {
				c := newScene(t, e.token)
				send := ch.prepare(c)
				var before string
				got := endBeforeWrite(t, c.s, send,
					func(tx *sqlitedb.Tx) error { return e.end(t.Context(), c, tx) },
					func(tx *sqlitedb.Tx) { before = storedData(t, tx) })
				want := e.want
				if ch.tokens {
					want.code = "" // Terraform is answered in its own protocol
				}
				if got != want {
					t.Errorf("answered %+v, want %+v", got, want)
				}
				if now := storedData(t, c.s.a.Store.Read()); now != before {
					t.Errorf("stored %s, was %s", now, before)
				}
				log := c.admin.events(ch.action, "&actor_id="+c.id)
				if len(log) != 1 {
					t.Fatalf("events: %+v", log)
				}
				via := "session"
				if e.token {
					via = "token"
				}
				if ev := log[0]; ev.Outcome != "denied" || ev.Reason != e.reason || ev.Actor.Via != via || ev.Actor.Name != "carol" {
					t.Errorf("recorded %+v", ev)
				}
			})
		}
	}
}

// A change whose caller is allowed is stored, also while others write.
func TestChangeOfAllowedCaller(t *testing.T) {
	for _, ch := range changes() {
		t.Run(ch.name, func(t *testing.T) {
			c := newScene(t, ch.tokens)
			var before string
			got := endBeforeWrite(t, c.s, ch.prepare(c), func(*sqlitedb.Tx) error { return nil }, func(tx *sqlitedb.Tx) { before = storedData(t, tx) })
			if got.status != ch.status {
				t.Errorf("answered %+v, want %d", got, ch.status)
			}
			if ch.name != "refresh sites" && storedData(t, c.s.a.Store.Read()) == before {
				t.Error("nothing was stored")
			}
		})
	}
}

// Each of the permissions a change needs is asked for at the write: losing one
// of them alone is enough.
func TestChangeNeedsEveryPermissionAtWrite(t *testing.T) {
	// The scope of the caller's API token becomes what is given.
	scope := func(perms ...rbac.Permission) func(*scene, *sqlitedb.Tx) error {
		return func(c *scene, tx *sqlitedb.Tx) error {
			b, err := json.Marshal(webapi.TokenScope{Permissions: perms})
			if err != nil {
				return err
			}
			_, err = tx.ExecContext(c.t.Context(), "UPDATE auth_api_tokens SET scope = ? WHERE owner_id = ?", string(b), c.id)
			return err
		}
	}
	location := terraform("location", obj{"name": "Riga", "slug": "riga", "latitude": 56.9496, "longitude": 24.1052, "timezone": "Europe/Riga"})
	for _, tc := range []struct {
		name, action string
		prepare      func(*scene) func() answer
		end          func(*scene, *sqlitedb.Tx) error
	}{
		// A manager still manages locations, but not through Terraform.
		{"terraform permission", "location.create", location, func(c *scene, tx *sqlitedb.Tx) error {
			_, err := tx.ExecContext(c.t.Context(), "UPDATE user_roles SET role = 'manager' WHERE user_id = ?", c.id)
			return err
		}},
		{"permission of the resource", "location.create", location, scope(identity.Terralink, identity.WeatherRead)},
		{"token scope", "user.create", request("POST", "/api/v1/users", obj{"username": "dave", "roles": []string{"viewer"}, "password": adminPw}),
			scope(identity.WeatherRead)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newScene(t, true)
			send := tc.prepare(c)
			var before string
			got := endBeforeWrite(t, c.s, send, func(tx *sqlitedb.Tx) error { return tc.end(c, tx) },
				func(tx *sqlitedb.Tx) { before = storedData(t, tx) })
			if got.status != 403 {
				t.Errorf("answered %+v, want 403", got)
			}
			if now := storedData(t, c.s.a.Store.Read()); now != before {
				t.Errorf("stored %s, was %s", now, before)
			}
			log := c.admin.events(tc.action, "&actor_id="+c.id)
			if len(log) != 1 || log[0].Outcome != "denied" || log[0].Reason != "permission_removed" {
				t.Errorf("recorded %+v", log)
			}
		})
	}
}

// One Terraform operation can store more than one change. Each is confirmed
// by itself: a caller who loses access after the first one stores no more.
func TestTerraformLaterWritesNeedCaller(t *testing.T) {
	for _, tc := range []struct {
		name, first, later string
		// after names the write of the first change.
		after   string
		prepare func(*scene) func() answer
	}{
		// The new token and the revocation of the old one are one change.
		{"new client token", "mcp_client.update", "mcp_client.issue_token", "UPDATE ON mcp_clients",
			terraformUpdate("mcp_client", "agent", obj{"token_version": 2})},
		{"new webhook secret", "webhook.update", "webhook.rotate_secret", "UPDATE ON webhooks",
			terraformUpdate("webhook", "hook", obj{"secret_version": 2})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newScene(t, true)
			send := tc.prepare(c)
			// The caller's role goes in the transaction of the first change.
			c.exec(`CREATE TRIGGER lose_access AFTER ` + tc.after + ` BEGIN UPDATE user_roles SET role = 'viewer' WHERE user_id = '` + c.id + `'; END`)
			tokens := mcpTokens(c)
			got := send()
			if got.err != nil || got.status != 403 {
				t.Errorf("answered %d %s %v, want 403", got.status, got.body, got.err)
			}
			if log := c.admin.events(tc.first, "&actor_id="+c.id); len(log) != 1 || log[0].Outcome != "success" {
				t.Errorf("first change: %+v", log)
			}
			log := c.admin.events(tc.later, "&actor_id="+c.id)
			if len(log) != 1 || log[0].Outcome != "denied" || log[0].Reason != "permission_removed" {
				t.Errorf("later change: %+v", log)
			}
			if now := mcpTokens(c); now != tokens {
				t.Errorf("tokens %s, were %s", now, tokens)
			}
			if log := c.admin.events("mcp_client.revoke_token", ""); len(log) != 0 {
				t.Errorf("revoked: %+v", log)
			}
		})
	}
}

// mcpTokens is the tokens of MCP clients and when each was revoked.
func mcpTokens(c *scene) (out string) {
	c.t.Helper()
	if err := c.s.a.Store.Read().QueryRowContext(c.t.Context(),
		"SELECT json_group_array(json_array(id, revoked_at)) FROM mcp_auth_tokens").Scan(&out); err != nil {
		c.t.Fatal(err)
	}
	return out
}

// A token Terraform replaces is revoked in the change that issues the new one:
// when that cannot be stored, Terraform is told, the old token stays the only
// one, and the next apply does it.
func TestTerraformReplacesClientTokenAsOne(t *testing.T) {
	c := newScene(t, true)
	var made struct{ State, Private obj }
	url, body := c.resource("mcp_client", "create", obj{"planned": obj{"name": "assistant", "enabled": true}, "config": obj{"name": "assistant"}})
	c.caller.want(200, "POST", url, body, &made)
	old := made.State["token"].(string)
	planned := maps.Clone(made.State)
	planned["token_version"], planned["token"] = 2, nil
	url, body = c.resource("mcp_client", "update", obj{"prior": made.State, "planned": planned, "config": planned, "private": made.Private,
		"unknown_paths": []string{"/token"}})

	before := mcpTokens(c)
	c.exec(`CREATE TRIGGER keep BEFORE UPDATE OF revoked_at ON mcp_auth_tokens BEGIN SELECT RAISE(ABORT, 'no'); END`)
	if got := c.caller.do("POST", url, body, nil); got.err != nil || got.status == 200 {
		t.Fatalf("answered %d %s %v, want a failure", got.status, got.body, got.err)
	}
	if now := mcpTokens(c); now != before {
		t.Errorf("tokens %s, were %s", now, before)
	}
	if got := mcpWorks(t, c.s, old); got != 200 {
		t.Errorf("the old token answers %d", got)
	}

	c.exec(`DROP TRIGGER keep`)
	var done struct{ State obj }
	c.caller.want(200, "POST", url, body, &done)
	fresh, _ := done.State["token"].(string)
	if got := mcpWorks(t, c.s, old); got != 401 {
		t.Errorf("the old token answers %d", got)
	}
	if got := mcpWorks(t, c.s, fresh); got != 200 {
		t.Errorf("the new token answers %d", got)
	}
}

// An MCP client's question about a point it asked about before extends the
// stored point, or asks for its data to be collected: both only while the
// client may ask.
func TestAgentQuestionAboutKnownPointNeedsClientAtWrite(t *testing.T) {
	for _, tc := range []struct {
		name, action string
		// kept makes the point a saved location, which nothing extends.
		kept bool
	}{
		{"extend", "location.extend", false},
		{"collect", "job.run", true},
	} {
		for _, end := range []struct {
			name, query string
			status      int
			reason      string
		}{
			{"disabled", "UPDATE mcp_clients SET enabled = 0 WHERE id = ?", 401, "access_ended"},
			{"tool removed", `UPDATE mcp_clients SET tools = '["list_locations"]' WHERE id = ?`, 403, "permission_removed"},
		} {
			t.Run(tc.name+"/"+end.name, func(t *testing.T) {
				s := openSite(t)
				admin := s.signIn("admin")
				var made struct {
					Client struct{ ID string }
					Token  string
				}
				admin.want(201, "POST", "/api/v1/mcp-clients", obj{"name": "agent", "arbitrary_locations": true}, &made)
				agent := s.withToken(made.Token)
				agent.want(200, "POST", "/agent/v1/locations/list", obj{}, nil)
				ctx := app.System(t.Context(), "test")
				if _, err := s.a.Catalog.Temporary(ctx, 56.95, 24.11, "", "Europe/Riga"); err != nil {
					t.Fatal(err)
				}
				if err := s.a.Collector.Plan(ctx); err != nil {
					t.Fatal(err)
				}
				if tc.kept {
					if _, err := s.a.Store.Write().ExecContext(t.Context(), "UPDATE locations SET kind = 'saved', expires_at = 0"); err != nil {
						t.Fatal(err)
					}
				}
				var before string
				got := endBeforeWrite(t, s, func() answer {
					return agent.do("POST", "/agent/v1/weather/current", obj{"latitude": 56.95, "longitude": 24.11}, nil)
				}, func(tx *sqlitedb.Tx) error {
					_, err := tx.ExecContext(t.Context(), end.query, made.Client.ID)
					return err
				}, func(tx *sqlitedb.Tx) { before = storedData(t, tx) })
				if got.status != end.status {
					t.Errorf("answered %+v, want %d", got, end.status)
				}
				if now := storedData(t, s.a.Store.Read()); now != before {
					t.Errorf("stored %s, was %s", now, before)
				}
				log := admin.events(tc.action, "&actor_id="+made.Client.ID)
				if len(log) != 1 || log[0].Outcome != "denied" || log[0].Reason != end.reason {
					t.Errorf("recorded %+v", log)
				}
			})
		}
	}
}

// A tool called over the MCP server itself is confirmed as the same operation
// of the agent API is. MCP answers the refusal as a failed tool call.
func TestMCPToolNeedsClientAtWrite(t *testing.T) {
	s := openSite(t)
	admin := s.signIn("admin")
	var made struct {
		Client struct{ ID string }
		Token  string
	}
	admin.want(201, "POST", "/api/v1/mcp-clients", obj{"name": "agent", "arbitrary_locations": true}, &made)
	agent := s.withToken(made.Token)
	accept := http.Header{"Accept": {"application/json, text/event-stream"}}
	start := agent.do("POST", app.MCPPath, obj{"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": obj{"protocolVersion": "2025-06-18", "capabilities": obj{}, "clientInfo": obj{"name": "test", "version": "1"}}}, accept)
	if start.status != 200 {
		t.Fatalf("initialize: %d %s %v", start.status, start.body, start.err)
	}
	if id := start.header.Get("Mcp-Session-Id"); id != "" {
		accept.Set("Mcp-Session-Id", id)
	}
	agent.do("POST", app.MCPPath, obj{"jsonrpc": "2.0", "method": "notifications/initialized"}, accept)

	var before string
	answers := make(chan answer, 1)
	endBeforeWrite(t, s, func() answer {
		got := agent.do("POST", app.MCPPath, obj{"jsonrpc": "2.0", "id": 2, "method": "tools/call",
			"params": obj{"name": "get_current_weather", "arguments": obj{"latitude": 56.95, "longitude": 24.11}}}, accept)
		answers <- got
		return got
	}, func(tx *sqlitedb.Tx) error {
		_, err := tx.ExecContext(t.Context(), "UPDATE mcp_clients SET enabled = 0 WHERE id = ?", made.Client.ID)
		return err
	}, func(tx *sqlitedb.Tx) { before = storedData(t, tx) })
	if got := <-answers; !bytes.Contains(got.body, []byte(`"isError":true`)) || !bytes.Contains(got.body, []byte("no longer valid")) {
		t.Errorf("answered %d %s", got.status, got.body)
	}
	if now := storedData(t, s.a.Store.Read()); now != before {
		t.Errorf("stored %s, was %s", now, before)
	}
	log := admin.events("location.create", "&actor_id="+made.Client.ID)
	if len(log) != 1 || log[0].Outcome != "denied" || log[0].Reason != "access_ended" {
		t.Errorf("recorded %+v", log)
	}
}

// An administrator who changes their own account is answered for what they
// did, and the next request finds the new state.
func TestAdministratorChangesOwnAccount(t *testing.T) {
	for _, tc := range []struct {
		name  string
		body  obj
		after int
	}{
		{"password", obj{"username": "carol", "roles": []string{"admin"}, "password": "another long passphrase"}, 401},
		{"roles", obj{"username": "carol", "roles": []string{"viewer"}}, 403},
		{"disabled", obj{"username": "carol", "roles": []string{"admin"}, "disabled": true}, 401},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newScene(t, false)
			c.caller.put(200, "/api/v1/users/"+c.id, tc.body)
			c.caller.want(tc.after, "GET", "/api/v1/users", nil, nil)
		})
	}
}

// A request writes nothing when nothing can confirm its caller, or when
// nothing said what the change needs, whoever is named as the actor.
func TestChangeNeedsDeclaredOperation(t *testing.T) {
	s := openSite(t)
	raw := s.signIn("admin").issue().Token
	for _, tc := range []struct {
		name string
		wrap func(http.Handler) http.Handler
		mark func(context.Context) context.Context
	}{
		{"no way to confirm", app.OnlyAuthenticate(s.a), func(ctx context.Context) context.Context { return store.Require(ctx) }},
		{"nothing required", app.Authenticate(s.a), func(ctx context.Context) context.Context { return ctx }},
		{"system", app.OnlyAuthenticate(s.a), func(ctx context.Context) context.Context { return store.System(ctx, "test") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ran, served := false, false
			var err error
			h := tc.wrap(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				served = true
				err = s.a.Store.Tx(tc.mark(r.Context()), "test.write", func(*sqlitedb.Tx) error {
					ran = true
					return nil
				})
			}))
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil)
			r.Header.Set("Authorization", "Bearer "+raw)
			h.ServeHTTP(httptest.NewRecorder(), r)
			if !served || err == nil || ran {
				t.Errorf("served %v, wrote %v, error %v", served, ran, err)
			}
		})
	}
}

// An MCP client's question about a point is stored (as a temporary location)
// only while the client may ask it.
func TestAgentQuestionNeedsClientAtWrite(t *testing.T) {
	exec := func(query string) func(context.Context, *site, *sqlitedb.Tx, string) error {
		return func(ctx context.Context, _ *site, tx *sqlitedb.Tx, id string) error {
			_, err := tx.ExecContext(ctx, query, id)
			return err
		}
	}
	for _, tc := range []struct {
		name, reason string
		want         answered
		end          func(context.Context, *site, *sqlitedb.Tx, string) error
	}{
		{"token revoked", "access_ended", answered{401, "unauthenticated"}, func(ctx context.Context, s *site, tx *sqlitedb.Tx, id string) error {
			tokens := sqlstore.Tokens[clients.Scope](s.a.Store.DB, sqlstore.WithTables(store.MCPTables))
			list, err := tokens.ListTx(ctx, tx, token.Filter{OwnerID: id})
			if err != nil {
				return err
			}
			return tokens.RevokeTx(ctx, tx, list[0].ID, time.Now())
		}},
		{"disabled", "access_ended", answered{401, "unauthenticated"}, exec("UPDATE mcp_clients SET enabled = 0 WHERE id = ?")},
		{"expired", "access_ended", answered{401, "unauthenticated"}, exec("UPDATE mcp_clients SET expires_at = 1 WHERE id = ?")},
		{"deleted", "access_ended", answered{401, "unauthenticated"}, exec("DELETE FROM mcp_clients WHERE id = ?")},
		{"saved locations only", "permission_removed", answered{403, "forbidden"}, exec("UPDATE mcp_clients SET arbitrary_locations = 0 WHERE id = ?")},
		{"tool removed", "permission_removed", answered{403, "forbidden"}, exec(`UPDATE mcp_clients SET tools = '["list_locations"]' WHERE id = ?`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := openSite(t)
			admin := s.signIn("admin")
			var made struct {
				Client struct{ ID string }
				Token  string
			}
			admin.want(201, "POST", "/api/v1/mcp-clients", obj{"name": "agent", "arbitrary_locations": true}, &made)
			agent := s.withToken(made.Token)
			agent.want(200, "POST", "/agent/v1/locations/list", obj{}, nil)
			var before string
			got := endBeforeWrite(t, s, func() answer {
				return agent.do("POST", "/agent/v1/weather/current", obj{"latitude": 56.95, "longitude": 24.11}, nil)
			}, func(tx *sqlitedb.Tx) error { return tc.end(t.Context(), s, tx, made.Client.ID) },
				func(tx *sqlitedb.Tx) { before = storedData(t, tx) })
			if got != tc.want {
				t.Errorf("answered %+v, want %+v", got, tc.want)
			}
			if now := storedData(t, s.a.Store.Read()); now != before {
				t.Errorf("stored %s, was %s", now, before)
			}
			log := admin.events("location.create", "&actor_id="+made.Client.ID)
			if len(log) != 1 || log[0].Outcome != "denied" || log[0].Reason != tc.reason || log[0].Actor.Kind != "mcp_client" {
				t.Errorf("recorded %+v", log)
			}
		})
	}
}
