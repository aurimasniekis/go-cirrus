package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/aurimasniekis/go-x/auth/oidc/oidctest"
	"github.com/aurimasniekis/go-x/auth/password"
	gxconfig "github.com/aurimasniekis/go-x/config"

	"github.com/aurimasniekis/go-cirrus/internal/app"
	"github.com/aurimasniekis/go-cirrus/internal/config"
	"github.com/aurimasniekis/go-cirrus/internal/provider/providertest"
)

// A user who signed in with a password links an identity, signs in with it
// into the same account, and unlinks it again. Nothing is created: the
// account list stays as it was.
func TestLinkSSOIdentity(t *testing.T) {
	idp := oidctest.New(t)
	policy := idp.NetPolicy()
	p := &providers{t: t, shift: newShift(time.Now()), calls: map[string]int{}}
	srv := httptest.NewUnstartedServer(nil) // the external URL must be a loopback one: the identity provider is
	ext := "http://" + srv.Listener.Addr().String()
	cfg := config.Config{
		HTTP:      config.HTTP{Listen: "127.0.0.1:0", ExternalURL: ext},
		Data:      config.Data{Dir: t.TempDir()},
		Bootstrap: config.Bootstrap{Username: "admin", Password: gxconfig.NewSecret(adminPw)},
		OIDC:      config.OIDC{Issuer: idp.Issuer(), ClientID: idp.ClientID(), ClientSecret: gxconfig.NewSecret(idp.ClientSecret()), Label: "Example SSO"},
	}
	a, err := app.New(context.Background(), cfg, app.Options{
		PasswordParams: &password.Params{Memory: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 16},
		Transport:      providertest.Transport(p.handler),
		OIDCNetPolicy:  &policy,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv.Config.Handler = a.Handler()
	srv.Start()
	t.Cleanup(func() { srv.Close(); _ = a.Close() })
	csrf := ""
	call := func(c *http.Client, method, path string, want int, out any) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, nil)
		req.Header.Set("Origin", ext)
		if csrf != "" && method != "GET" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != want {
			t.Fatalf("%s %s: %d, want %d: %s", method, path, res.StatusCode, want, b)
		}
		if out != nil {
			if err := json.Unmarshal(b, out); err != nil {
				t.Fatalf("%s %s: %v: %s", method, path, err, b)
			}
		}
	}
	newClient := func() *http.Client {
		jar, _ := cookiejar.New(nil)
		return &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	c := newClient()
	body, _ := json.Marshal(map[string]string{"username": "admin", "password": adminPw})
	req, _ := http.NewRequest("POST", srv.URL+"/api/v1/auth/login", bytes.NewReader(body))
	req.Header.Set("Origin", ext)
	req.Header.Set("Content-Type", "application/json")
	if res, err := c.Do(req); err != nil || res.StatusCode != 200 {
		t.Fatalf("login: %v %v", err, res)
	}
	var meDoc struct {
		CSRF string `json:"csrf_token"`
	}
	call(c, "GET", "/api/v1/auth/me", 200, &meDoc)
	csrf = meDoc.CSRF

	// Link: the SPA posts, then the browser goes to the provider and back.
	var start struct {
		URL string `json:"url"`
	}
	call(c, "POST", "/api/v1/auth/sso/sso/link?next=/settings/authentication", 200, &start)
	cb := idp.Authorize(t.Context(), start.URL)
	res, err := c.Get(srv.URL + cb.RequestURI())
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/settings/authentication" {
		t.Fatalf("link callback: %d %q", res.StatusCode, res.Header.Get("Location"))
	}
	var list struct {
		Identities []struct {
			ID, Issuer, Provider, Label string
		} `json:"identities"`
	}
	call(c, "GET", "/api/v1/auth/identities", 200, &list)
	if len(list.Identities) != 1 || list.Identities[0].Issuer != idp.Issuer() || list.Identities[0].Label != "Example SSO" {
		t.Fatalf("identities: %+v", list)
	}

	// A new browser signs in with SSO and is the same administrator.
	other := newClient()
	res, err = other.Get(srv.URL + "/api/v1/auth/sso/sso/start")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	cb = idp.Authorize(t.Context(), res.Header.Get("Location"))
	res, err = other.Get(srv.URL + cb.RequestURI())
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/" {
		t.Fatalf("sso sign-in: %d %q", res.StatusCode, res.Header.Get("Location"))
	}
	var me struct {
		User struct{ Username string } `json:"user"`
	}
	call(other, "GET", "/api/v1/auth/me", 200, &me)
	if me.User.Username != "admin" {
		t.Fatalf("signed in as %q, want admin", me.User.Username)
	}

	// Unlinking ends the SSO sign-in.
	call(c, "DELETE", "/api/v1/auth/identities/"+url.PathEscape(list.Identities[0].ID), 204, nil)
	call(c, "GET", "/api/v1/auth/identities", 200, &list)
	if len(list.Identities) != 0 {
		t.Fatalf("identities after unlink: %+v", list)
	}
	third := newClient()
	res, err = third.Get(srv.URL + "/api/v1/auth/sso/sso/start")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	cb = idp.Authorize(t.Context(), res.Header.Get("Location"))
	res, err = third.Get(srv.URL + cb.RequestURI())
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if loc := res.Header.Get("Location"); loc != "/sign-in?sso_error=not_allowed" {
		t.Fatalf("sign-in after unlink: %d %q", res.StatusCode, loc)
	}
}
