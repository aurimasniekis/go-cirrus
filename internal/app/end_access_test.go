package app_test

import (
	"context"
	"maps"
	"net/http"
	"testing"

	"github.com/aurimasniekis/go-x/auth/sqlstore"
	"github.com/aurimasniekis/go-x/auth/token"
	"github.com/aurimasniekis/go-x/auth/webapi"
	"github.com/aurimasniekis/go-x/sqlitedb"

	"github.com/aurimasniekis/go-cirrus/internal/app"
	"github.com/aurimasniekis/go-cirrus/internal/store"
)

// bobChange is what an administrator sends to change bob, with what changes
// says on top.
func bobChange(changes obj) obj {
	b := obj{"username": "bob", "roles": []string{"admin"}}
	maps.Copy(b, changes)
	return b
}

// lockOuts are what an administrator does that ends the access of an account.
var lockOuts = []struct {
	name, action string
	act          func(admin *caller, status int, path string)
}{
	{"disabling", "user.update", func(admin *caller, status int, path string) {
		admin.put(status, path, bobChange(obj{"disabled": true}))
	}},
	{"password reset", "user.update", func(admin *caller, status int, path string) {
		admin.put(status, path, bobChange(obj{"password": "another long passphrase"}))
	}},
	{"two-factor reset", "user.reset_two_factor", func(admin *caller, status int, path string) {
		if status == 200 {
			status = 204
		}
		admin.want(status, "POST", path+"/reset-two-factor", nil, nil)
	}},
	{"deleting", "user.delete", func(admin *caller, status int, path string) {
		if status == 200 {
			status = 204
		}
		admin.want(status, "DELETE", path, nil, nil)
	}},
}

type endedEntry struct {
	Details struct {
		TokensRevoked *int `json:"tokens_revoked"`
	}
}

func lastEnding(t *testing.T, c *caller, action string) endedEntry {
	t.Helper()
	var log struct{ Items []endedEntry }
	c.want(200, "GET", "/api/v1/audit-events?limit=1&action="+action, nil, &log)
	if len(log.Items) == 0 {
		t.Fatalf("no %s event", action)
	}
	return log.Items[0]
}

// mcpWorks asks the MCP server to greet the client of the token.
func mcpWorks(t *testing.T, s *site, raw string) int {
	t.Helper()
	return s.withToken(raw).do("POST", app.MCPPath, obj{"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": obj{"protocolVersion": "2025-06-18", "capabilities": obj{}, "clientInfo": obj{"name": "test", "version": "1"}}},
		http.Header{"Accept": {"application/json, text/event-stream"}}).status
}

const myPreferences = "/api/v1/preferences"

// What ends the access of an account revokes its API tokens, for good, and
// nobody else's, and says so in the audit log.
func TestAdminActionsRevokeTokens(t *testing.T) {
	for _, ending := range lockOuts {
		t.Run(ending.name, func(t *testing.T) {
			s := openSite(t)
			admin := s.signIn("admin")
			bob := admin.addUser("bob", "admin")
			browser := s.signIn("bob")
			tokens := []*caller{s.withToken(browser.issue().Token), s.withToken(browser.issue().Token)}
			// One that was revoked before is not counted again.
			browser.want(204, "DELETE", "/api/v1/auth/tokens/"+browser.issue().ID, nil, nil)
			others := s.withToken(admin.issue().Token)
			var made struct{ Token string }
			admin.want(201, "POST", "/api/v1/mcp-clients", obj{"name": "agent"}, &made)

			ending.act(admin, 200, "/api/v1/users/"+bob)

			for _, c := range tokens {
				c.want(401, "GET", myPreferences, nil, nil)
			}
			others.want(200, "GET", myPreferences, nil, nil)
			if got := mcpWorks(t, s, made.Token); got != http.StatusOK {
				t.Errorf("the MCP client's token answers %d", got)
			}
			if e := lastEnding(t, admin, ending.action); e.Details.TokensRevoked == nil || *e.Details.TokensRevoked != 2 {
				t.Errorf("recorded %+v", e.Details)
			}
			if ending.name == "disabling" {
				admin.put(200, "/api/v1/users/"+bob, bobChange(nil))
				s.signIn("bob")
				for _, c := range tokens {
					c.want(401, "GET", myPreferences, nil, nil)
				}
			}
		})
	}
}

// A change that fails revokes nothing: whether the tokens cannot be revoked or
// something after that cannot be stored.
func TestFailedAdminActionKeepsTokens(t *testing.T) {
	for name, trigger := range map[string]string{
		"tokens cannot be revoked": "BEFORE UPDATE OF revoked_at ON auth_api_tokens",
		"entry cannot be recorded": "BEFORE INSERT ON audit_events",
	} {
		for _, ending := range lockOuts {
			t.Run(ending.name+", "+name, func(t *testing.T) {
				s := openSite(t)
				admin := s.signIn("admin")
				bob := admin.addUser("bob", "admin")
				browser := s.signIn("bob")
				program := s.withToken(browser.issue().Token)
				// A use writes to the token's row, so it comes before the trigger.
				program.want(200, "GET", myPreferences, nil, nil)
				exec := func(query string) {
					t.Helper()
					if _, err := s.a.Store.Write().ExecContext(t.Context(), query); err != nil {
						t.Fatal(err)
					}
				}
				exec("UPDATE users SET totp_enabled = 1 WHERE username = 'bob'")
				before := storedData(t, s.a.Store.Read())
				exec("CREATE TRIGGER fail " + trigger + " BEGIN SELECT RAISE(ABORT, 'no'); END")

				ending.act(admin, 500, "/api/v1/users/"+bob)

				exec("DROP TRIGGER fail")
				if now := storedData(t, s.a.Store.Read()); now != before {
					t.Errorf("stored %s, was %s", now, before)
				}
				program.want(200, "GET", myPreferences, nil, nil)
				browser.want(200, "GET", myPreferences, nil, nil)
				if log := admin.events(ending.action, ""); len(log) != 0 {
					t.Errorf("recorded %+v", log)
				}
			})
		}
	}
}

// A change of roles or names, and a password people change themselves, leave
// the tokens alone.
func TestOtherChangesKeepTokens(t *testing.T) {
	s := openSite(t)
	admin := s.signIn("admin")
	bob := admin.addUser("bob", "admin")
	browser := s.signIn("bob")
	program := s.withToken(browser.issue().Token)
	path := "/api/v1/users/" + bob
	kept := func() {
		t.Helper()
		program.want(200, "GET", myPreferences, nil, nil)
	}
	unsaid := func() {
		t.Helper()
		if e := lastEnding(t, admin, "user.update"); e.Details.TokensRevoked != nil {
			t.Errorf("recorded %+v", e.Details)
		}
	}

	admin.put(200, path, bobChange(obj{"roles": []string{"admin", "viewer"}, "display_name": "Bob"}))
	kept()
	unsaid()
	browser.want(200, "POST", "/api/v1/auth/password",
		obj{"current_password": adminPw, "new_password": "another long passphrase"}, nil)
	kept()
}

// A token that a disabled account still has is revoked by the next change of
// the account, so enabling it brings none back.
func TestDisabledAccountKeepsNoTokens(t *testing.T) {
	for name, changes := range map[string]obj{
		"enabled": nil,
		"saved":   {"disabled": true, "display_name": "Robert"},
	} {
		t.Run(name, func(t *testing.T) {
			s := openSite(t)
			admin := s.signIn("admin")
			bob := admin.addUser("bob", "admin")
			program := s.withToken(s.signIn("bob").issue().Token)
			path := "/api/v1/users/" + bob
			// Disabled behind the API's back, so the token is not revoked yet.
			if _, err := s.a.Store.Write().ExecContext(t.Context(), "UPDATE users SET disabled = 1 WHERE id = ?", bob); err != nil {
				t.Fatal(err)
			}

			admin.put(200, path, bobChange(changes))
			if e := lastEnding(t, admin, "user.update"); e.Details.TokensRevoked == nil || *e.Details.TokensRevoked != 1 {
				t.Errorf("recorded %+v", e.Details)
			}
			// With nothing left to revoke, a change says nothing about tokens.
			admin.put(200, path, bobChange(obj{"disabled": true}))
			admin.put(200, path, bobChange(obj{"disabled": true, "display_name": "Bobby"}))
			if e := lastEnding(t, admin, "user.update"); e.Details.TokensRevoked != nil {
				t.Errorf("recorded %+v", e.Details)
			}
			admin.put(200, path, bobChange(nil))
			program.want(401, "GET", myPreferences, nil, nil)
		})
	}
}

// A token issued after the deletion was asked for, and before it is stored, is
// revoked with the others.
func TestDeleteRevokesTokenIssuedMeanwhile(t *testing.T) {
	s := openSite(t)
	admin := s.signIn("admin")
	bob := admin.addUser("bob", "viewer")
	tokens, err := token.NewManager[webapi.TokenScope](token.MustFormat("cirrus", "at"), sqlstore.Tokens[webapi.TokenScope](s.a.Store.DB),
		token.WithHasher(s.a.Store.Keys.Hasher(store.KeyAPIToken)))
	if err != nil {
		t.Fatal(err)
	}
	var late token.Record[webapi.TokenScope]
	got := endBeforeWrite(t, s, func() answer { return admin.do("DELETE", "/api/v1/users/"+bob, nil, nil) },
		func(tx *sqlitedb.Tx) (err error) {
			_, late, err = tokens.IssueTx(context.Background(), tx, token.IssueInput[webapi.TokenScope]{OwnerID: bob, Name: "late"})
			return err
		}, func(*sqlitedb.Tx) {})
	if got.status != 204 {
		t.Fatalf("answered %+v", got)
	}
	if rec, err := tokens.Get(t.Context(), late.ID); err != nil || !rec.Revoked() {
		t.Errorf("the token %+v, %v", rec, err)
	}
}
