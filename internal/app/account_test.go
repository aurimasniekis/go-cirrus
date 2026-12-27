package app_test

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aurimasniekis/go-x/auth/oidc/oidctest"
	"github.com/aurimasniekis/go-x/auth/otp"
	"github.com/aurimasniekis/go-x/auth/webapi"
	"github.com/aurimasniekis/go-x/sqlitedb"

	"github.com/aurimasniekis/go-cirrus/internal/app"
	"github.com/aurimasniekis/go-cirrus/internal/config"
	"github.com/aurimasniekis/go-cirrus/internal/identity"
)

// What an administrator changes about how someone signs in ends the sessions
// of that account, and no others.
func TestAdminActionsEndSessions(t *testing.T) {
	for name, act := range map[string]func(admin *caller, path string){
		"two-factor reset": func(admin *caller, path string) { admin.want(204, "POST", path+"/reset-two-factor", nil, nil) },
		"password reset": func(admin *caller, path string) {
			admin.put(200, path, obj{"username": "bob", "roles": []string{"viewer"}, "password": "another long passphrase"})
		},
		"disabling": func(admin *caller, path string) {
			admin.put(200, path, obj{"username": "bob", "roles": []string{"viewer"}, "disabled": true})
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := openSite(t)
			admin := s.signIn("admin")
			bob := admin.addUser("bob", "viewer")
			admin.addUser("carol", "viewer")
			ended, kept := []*caller{s.signIn("bob"), s.signIn("bob")}, []*caller{admin, s.signIn("carol")}
			act(admin, "/api/v1/users/"+bob)
			for _, c := range ended {
				c.want(401, "GET", "/api/v1/preferences", nil, nil)
			}
			for _, c := range kept {
				c.want(200, "GET", "/api/v1/preferences", nil, nil)
			}
		})
	}
}

// The reset of a second factor and the end of the sessions are stored
// together or not at all, and with them that of the API tokens.
func TestTwoFactorResetIsOneChange(t *testing.T) {
	s := openSite(t)
	admin := s.signIn("admin")
	bob := admin.addUser("bob", "viewer")
	browser := s.signIn("bob")
	program := s.withToken(browser.issue().Token)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := s.a.Store.Write().ExecContext(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE users SET totp_enabled = 1 WHERE id = ?`, bob)
	exec(`CREATE TRIGGER keep_sessions BEFORE UPDATE ON auth_sessions BEGIN SELECT RAISE(ABORT, 'no'); END`)
	path := "/api/v1/users/" + bob
	twoFactor := func() bool {
		t.Helper()
		var u struct {
			On bool `json:"two_factor_enabled"`
		}
		admin.want(200, "GET", path, nil, &u)
		return u.On
	}

	admin.want(500, "POST", path+"/reset-two-factor", nil, nil)
	if !twoFactor() || len(admin.events("user.reset_two_factor", "")) != 0 {
		t.Error("a part of the reset was stored")
	}
	browser.want(200, "GET", "/api/v1/preferences", nil, nil)
	program.want(200, "GET", "/api/v1/preferences", nil, nil)

	exec(`DROP TRIGGER keep_sessions`)
	admin.want(204, "POST", path+"/reset-two-factor", nil, nil)
	if twoFactor() {
		t.Error("two-factor is on")
	}
	browser.want(401, "GET", "/api/v1/preferences", nil, nil)
	program.want(401, "GET", "/api/v1/preferences", nil, nil)
	if e := admin.events("user.reset_two_factor", ""); len(e) != 1 || e[0].Actor.Name != "admin" || e[0].Actor.Via != "session" {
		t.Errorf("recorded %+v", e)
	}
	admin.want(404, "POST", "/api/v1/users/usr_nobody/reset-two-factor", nil, nil)
}

// An account change needs a session that is valid when the change is made,
// not only when the request arrived.
func TestAccountChangeNeedsValidSession(t *testing.T) {
	s := openSite(t)
	admin := s.signIn("admin")
	bob := admin.addUser("bob", "viewer")
	browser := s.signIn("bob")
	const changed = "another long passphrase"

	// The server answers 100 Continue when it starts to read the body, which
	// is after it has accepted the session.
	reading := make(chan struct{})
	ctx := httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{Got100Continue: func() { close(reading) }})
	body, send := io.Pipe()
	status := make(chan int, 1)
	go func() {
		res, err := browser.send(ctx, "POST", "/api/v1/auth/password", body, http.Header{"Expect": {"100-continue"}})
		if err != nil {
			t.Error(err)
			status <- 0
			return
		}
		_ = res.Body.Close()
		status <- res.StatusCode
	}()
	select {
	case <-reading:
	case got := <-status:
		t.Fatalf("answered %d before the body was sent", got)
	}
	admin.want(204, "POST", "/api/v1/users/"+bob+"/reset-two-factor", nil, nil)
	if _, err := io.Copy(send, strings.NewReader(`{"current_password":"`+adminPw+`","new_password":"`+changed+`"}`)); err != nil {
		t.Fatal(err)
	}
	_ = send.Close()
	if got := <-status; got != 401 {
		t.Errorf("answered %d, want 401", got)
	}
	s.signIn("bob") // with the password as it was
	if e := admin.events("password.change", ""); len(e) != 1 || e[0].Outcome != "failure" || e[0].Reason != "account_changed" {
		t.Errorf("recorded %+v", e)
	}
}

// lateStore runs around each account write of the store, so that a test can
// act after the sign-in API has checked a request and before it is stored.
type lateStore struct {
	*identity.Store
	around func(userID string, write func() error) error
}

func (s lateStore) ReplacePasswordHash(ctx context.Context, userID, oldHash, newHash string) (won bool, err error) {
	err = s.around(userID, func() error {
		won, err = s.Store.ReplacePasswordHash(ctx, userID, oldHash, newHash)
		return err
	})
	return won, err
}

func (s lateStore) BeginTOTP(ctx context.Context, userID string, secret []byte) error {
	return s.around(userID, func() error { return s.Store.BeginTOTP(ctx, userID, secret) })
}

func (s lateStore) EnableTOTP(ctx context.Context, userID string, secret []byte, step int64, codes [][]byte) (won bool, err error) {
	err = s.around(userID, func() error {
		won, err = s.Store.EnableTOTP(ctx, userID, secret, step, codes)
		return err
	})
	return won, err
}

func (s lateStore) DisableTOTP(ctx context.Context, userID string) error {
	return s.around(userID, func() error { return s.Store.DisableTOTP(ctx, userID) })
}

func (s lateStore) ReplaceRecoveryCodes(ctx context.Context, userID string, codes [][]byte) error {
	return s.around(userID, func() error { return s.Store.ReplaceRecoveryCodes(ctx, userID, codes) })
}

func (s lateStore) LinkIdentity(ctx context.Context, userID, issuer, subject string) error {
	return s.around(userID, func() error { return s.Store.LinkIdentity(ctx, userID, issuer, subject) })
}

func (s lateStore) UnlinkIdentity(ctx context.Context, userID, issuer, subject string) error {
	return s.around(userID, func() error { return s.Store.UnlinkIdentity(ctx, userID, issuer, subject) })
}

// storedAccount is everything the account writes can change.
func storedAccount(t *testing.T, s *site, userID string) string {
	t.Helper()
	var out sql.NullString
	err := s.a.Store.Read().QueryRowContext(t.Context(), `SELECT json_array(password_hash, hex(totp_secret), totp_enabled, totp_last_step,
		(SELECT json_group_array(hex(digest)) FROM user_recovery_codes WHERE user_id = users.id),
		(SELECT json_group_array(subject) FROM user_identities WHERE user_id = users.id))
		FROM users WHERE id = ?`, userID).Scan(&out)
	if err != nil {
		t.Fatal(err)
	}
	return out.String
}

// account is a signed-in browser of a user of its own.
type account struct {
	*caller
	idp *oidctest.IDP
	id  string
	// code is what confirms the enrollment that was started last.
	code string
}

func (a *account) enroll() {
	a.s.t.Helper()
	var e struct{ Secret string }
	a.want(200, "POST", "/api/v1/auth/2fa/enroll", nil, &e)
	secret, err := otp.DecodeSecret(e.Secret)
	if err != nil {
		a.s.t.Fatal(err)
	}
	var totp otp.TOTP
	a.code = totp.Code(secret, totp.Step(time.Now()))
}

func (a *account) enable() {
	a.s.t.Helper()
	a.enroll()
	a.want(200, "POST", "/api/v1/auth/2fa/confirm", obj{"code": a.code}, nil)
	a.renewed()
}

// startLink goes to the identity provider and returns where it sends the
// browser back to.
func (a *account) startLink() *url.URL {
	a.s.t.Helper()
	var start struct{ URL string }
	a.want(200, "POST", "/api/v1/auth/sso/sso/link", obj{}, &start)
	return a.idp.Authorize(a.s.t.Context(), start.URL)
}

// comeBack follows the browser back from the identity provider and returns
// the error it is sent on with.
func (a *account) comeBack(from *url.URL) string {
	a.s.t.Helper()
	got := a.want(http.StatusSeeOther, "GET", from.RequestURI(), nil, nil)
	to, err := url.Parse(got.header.Get("Location"))
	if err != nil {
		a.s.t.Fatal(err)
	}
	return to.Query().Get("sso_error")
}

// A session that did not pass the second factor links no identity to an
// account that has one.
func TestLinkNeedsSecondFactorOfSession(t *testing.T) {
	idp := oidctest.New(t)
	s := openSite(t, withSSO(idp, false))
	admin := s.signIn("admin")
	bob := admin.addUser("bob", "viewer")
	a, other := &account{caller: s.signIn("bob"), idp: idp, id: bob}, &account{caller: s.signIn("bob"), id: bob}
	back := a.startLink()
	other.enable()
	before := storedAccount(t, s, bob)
	if got := a.comeBack(back); got != "failed" {
		t.Errorf("sent on with %q", got)
	}
	if got := storedAccount(t, s, bob); got != before {
		t.Errorf("stored %s, was %s", got, before)
	}
}

// A session that ends while its request is handled changes nothing: the store
// asks again in the transaction of the write.
func TestAccountChangeChecksSessionInWrite(t *testing.T) {
	refused := func(method, path string, body any) func(*account) {
		return func(a *account) {
			a.s.t.Helper()
			a.want(401, method, path, body, nil)
		}
	}
	for _, tc := range []struct {
		name, audit string
		setup       func(*account)
		// request prepares the change and returns the request that makes it.
		request func(*account) func(*account)
	}{
		{name: "password", audit: "password.change", request: func(*account) func(*account) {
			return refused("POST", "/api/v1/auth/password", obj{"current_password": adminPw, "new_password": "another long passphrase"})
		}},
		{name: "start two-factor", audit: "mfa.enroll_begin", request: func(*account) func(*account) {
			return refused("POST", "/api/v1/auth/2fa/enroll", nil)
		}},
		{name: "turn two-factor on", audit: "mfa.enroll_confirm", setup: (*account).enroll, request: func(a *account) func(*account) {
			return refused("POST", "/api/v1/auth/2fa/confirm", obj{"code": a.code})
		}},
		{name: "turn two-factor off", audit: "mfa.disable", setup: (*account).enable, request: func(*account) func(*account) {
			return refused("POST", "/api/v1/auth/2fa/disable", nil)
		}},
		{name: "recovery codes", audit: "mfa.recovery_codes_regenerate", setup: (*account).enable, request: func(*account) func(*account) {
			return refused("POST", "/api/v1/auth/2fa/recovery-codes", nil)
		}},
		{name: "link identity", audit: "identity.link", request: func(a *account) func(*account) {
			back := a.startLink()
			return func(a *account) {
				a.s.t.Helper()
				if got := a.comeBack(back); got != "failed" {
					a.s.t.Errorf("sent on with %q", got)
				}
			}
		}},
		{name: "unlink identity", audit: "identity.unlink", setup: func(a *account) {
			a.s.t.Helper()
			if got := a.comeBack(a.startLink()); got != "" {
				a.s.t.Fatalf("link: %s", got)
			}
		}, request: func(a *account) func(*account) {
			var list struct{ Identities []struct{ ID string } }
			a.want(200, "GET", "/api/v1/auth/identities", nil, &list)
			if len(list.Identities) != 1 {
				a.s.t.Fatalf("identities: %+v", list)
			}
			return refused("DELETE", "/api/v1/auth/identities/"+url.PathEscape(list.Identities[0].ID), nil)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			idp := oidctest.New(t)
			var mu sync.Mutex
			var late func(userID string, write func() error) error
			s := openSite(t, withSSO(idp, false), func(_ *config.Config, o *app.Options) {
				app.WrapUsers(o, func(st *identity.Store) webapi.UserStore {
					return lateStore{Store: st, around: func(userID string, write func() error) error {
						mu.Lock()
						f := late
						mu.Unlock()
						if f == nil {
							return write()
						}
						return f(userID, write)
					}}
				})
			})
			admin := s.signIn("admin")
			bob := admin.addUser("bob", "viewer")
			a := &account{caller: s.signIn("bob"), idp: idp, id: bob}
			if tc.setup != nil {
				tc.setup(a)
			}
			send := tc.request(a)
			before := storedAccount(t, s, bob)

			writes := 0
			mu.Lock()
			late = func(userID string, write func() error) error {
				writes++
				if writes > 1 {
					return write()
				}
				if _, err := app.Sessions(s.a).RevokeUser(context.Background(), userID, "", "signed out everywhere"); err != nil {
					t.Error(err)
				}
				err := write()
				if !errors.Is(err, webapi.ErrAccountChanged) {
					t.Errorf("the write answered %v", err)
				}
				// Looked at here as well: the API takes a refused link back.
				if got := storedAccount(t, s, userID); got != before {
					t.Errorf("stored %s, was %s", got, before)
				}
				return err
			}
			mu.Unlock()
			send(a)

			if writes != 1 {
				t.Errorf("%d writes", writes)
			}
			if got := storedAccount(t, s, bob); got != before {
				t.Errorf("stored %s, was %s", got, before)
			}
			if e := admin.events(tc.audit, ""); len(e) == 0 || e[0].Outcome != "failure" || e[0].Reason != "account_changed" {
				t.Errorf("recorded %+v", e)
			}
		})
	}
}

// lookedUp runs after each look-up of an account, so that a test can act once
// the sign-in API has accepted the session of a request.
type lookedUp struct {
	*identity.Store
	then func()
}

func (s lookedUp) UserByID(ctx context.Context, id string) (webapi.User, error) {
	u, err := s.Store.UserByID(ctx, id)
	s.then()
	return u, err
}

// An API token is issued or revoked only for a session that is still valid
// then.
func TestTokenChangeNeedsValidSession(t *testing.T) {
	for _, tc := range []struct {
		name, audit string
		request     func(c *caller, id string) answer
	}{
		{"issue", "token.issue", func(c *caller, _ string) answer {
			return c.do("POST", "/api/v1/auth/tokens", obj{"name": "late", "permissions": []obj{{"object": "*", "action": "*"}}}, nil)
		}},
		{"revoke", "token.revoke", func(c *caller, id string) answer {
			return c.do("DELETE", "/api/v1/auth/tokens/"+id, nil, nil)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var late func()
			s := openSite(t, func(_ *config.Config, o *app.Options) {
				app.WrapUsers(o, func(st *identity.Store) webapi.UserStore {
					return lookedUp{Store: st, then: func() {
						mu.Lock()
						f := late
						late = nil
						mu.Unlock()
						if f != nil {
							f()
						}
					}}
				})
			})
			admin := s.signIn("admin")
			bob := admin.addUser("bob", "viewer")
			browser := s.signIn("bob")
			id := browser.issue().ID
			// The tokens of bob that work.
			tokens := func() (out string) {
				t.Helper()
				if err := s.a.Store.Read().QueryRowContext(t.Context(),
					"SELECT json_group_array(id) FROM auth_api_tokens WHERE owner_id = ? AND revoked_at = 0", bob).Scan(&out); err != nil {
					t.Fatal(err)
				}
				return out
			}
			before := tokens()
			mu.Lock()
			late = func() {
				if _, err := app.Sessions(s.a).RevokeUser(context.Background(), bob, "", "signed out everywhere"); err != nil {
					t.Error(err)
				}
			}
			mu.Unlock()
			if got := tc.request(browser, id); got.err != nil || got.status != 401 {
				t.Errorf("answered %d %s %v, want 401", got.status, got.body, got.err)
			}
			if now := tokens(); now != before {
				t.Errorf("tokens %s, were %s", now, before)
			}
			// Newest first; the token made above is the older entry.
			if e := admin.events(tc.audit, ""); len(e) == 0 || e[0].Outcome != "failure" || e[0].Reason != "account_changed" {
				t.Errorf("recorded %+v", e)
			}
		})
	}
}

// The session and the account are confirmed in the transaction that stores or
// revokes an own API token: ending either after the request was let in, and
// before it can write, leaves the tokens as they were.
func TestTokenWriteConfirmsCaller(t *testing.T) {
	signOut := func(ctx context.Context, s *site, tx *sqlitedb.Tx, userID string) error {
		_, err := app.Sessions(s.a).RevokeUserTx(ctx, tx, userID, "", "signed out everywhere")
		return err
	}
	disable := func(ctx context.Context, _ *site, tx *sqlitedb.Tx, userID string) error {
		_, err := tx.ExecContext(ctx, "UPDATE users SET disabled = 1 WHERE id = ?", userID)
		return err
	}
	issue := func(c *caller, _ string) answer {
		return c.do("POST", "/api/v1/auth/tokens", obj{"name": "late", "permissions": []obj{{"object": "*", "action": "*"}}}, nil)
	}
	revoke := func(c *caller, id string) answer { return c.do("DELETE", "/api/v1/auth/tokens/"+id, nil, nil) }
	for _, tc := range []struct {
		name, audit string
		request     func(c *caller, id string) answer
		end         func(context.Context, *site, *sqlitedb.Tx, string) error
	}{
		{"issue/session ended", "token.issue", issue, signOut},
		{"issue/disabled", "token.issue", issue, disable},
		{"revoke/session ended", "token.revoke", revoke, signOut},
		{"revoke/disabled", "token.revoke", revoke, disable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := openSite(t)
			admin := s.signIn("admin")
			bob := admin.addUser("bob", "viewer")
			browser := s.signIn("bob")
			id := browser.issue().ID
			// Every token of bob, the revoked ones too.
			tokens := func(q interface {
				QueryRowContext(context.Context, string, ...any) *sql.Row
			}) (out string) {
				t.Helper()
				if err := q.QueryRowContext(t.Context(),
					"SELECT json_group_array(json_array(id, revoked_at)) FROM auth_api_tokens WHERE owner_id = ?", bob).Scan(&out); err != nil {
					t.Fatal(err)
				}
				return out
			}
			before := tokens(s.a.Store.Read())
			got := endBeforeWrite(t, s, func() answer { return tc.request(browser, id) },
				func(tx *sqlitedb.Tx) error { return tc.end(t.Context(), s, tx, bob) },
				func(*sqlitedb.Tx) {})
			if want := (answered{401, "unauthenticated"}); got != want {
				t.Errorf("answered %+v, want %+v", got, want)
			}
			if now := tokens(s.a.Store.Read()); now != before {
				t.Errorf("tokens %s, were %s", now, before)
			}
			// Newest first: making the token above is the older entry.
			e := admin.events(tc.audit, "")
			if len(e) == 0 || e[0].Outcome != "failure" || e[0].Reason != "account_changed" {
				t.Errorf("recorded %+v", e)
			}
		})
	}
}

// A first single sign-on makes the account, though nobody is signed in yet.
func TestFirstSSOSignInCreatesAccount(t *testing.T) {
	idp := oidctest.New(t)
	s := openSite(t, withSSO(idp, true))
	c := &account{caller: s.browser(), idp: idp}
	start := c.want(http.StatusSeeOther, "GET", "/api/v1/auth/sso/sso/start", nil, nil)
	if got := c.comeBack(idp.Authorize(t.Context(), start.header.Get("Location"))); got != "" {
		t.Fatalf("sent on with %q", got)
	}
	c.want(200, "GET", "/api/v1/preferences", nil, nil) // as a viewer
}

// Which credential counts, and how the audit log names it.
func TestCredentials(t *testing.T) {
	s := openSite(t)
	admin := s.signIn("admin")
	full := admin.issue()
	basic, empty := http.Header{"Authorization": {"Basic dXNlcjpwYXNz"}}, http.Header{"Authorization": {"Bearer"}}
	const path = "/api/v1/users"
	if got := admin.do("GET", path, nil, basic); got.status != 200 {
		t.Errorf("a session beside another scheme: %d", got.status)
	}
	if got := admin.do("GET", path, nil, empty); got.status != 401 || got.header.Get("WWW-Authenticate") == "" {
		t.Errorf("a session beside an empty token: %d", got.status)
	}
	if got := s.browser().do("GET", path, nil, basic); got.status != 401 {
		t.Errorf("only another scheme: %d", got.status)
	}

	admin.addUser("bob", "viewer")
	if e := admin.events("user.create", ""); e[0].Actor.Via != "session" || e[0].Actor.Run == "" || e[0].Actor.Name != "admin" {
		t.Errorf("session: %+v", e[0].Actor)
	}
	s.withToken(full.Token).addUser("carol", "viewer")
	if e := admin.events("user.create", ""); e[0].Actor.Via != "token" || e[0].Actor.Run != full.ID || e[0].Actor.Name != "admin" {
		t.Errorf("token: %+v", e[0].Actor)
	}
}
