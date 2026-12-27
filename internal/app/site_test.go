package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aurimasniekis/go-x/auth/oidc/oidctest"
	"github.com/aurimasniekis/go-x/auth/password"
	gxconfig "github.com/aurimasniekis/go-x/config"

	"github.com/aurimasniekis/go-cirrus/internal/app"
	"github.com/aurimasniekis/go-cirrus/internal/config"
	"github.com/aurimasniekis/go-cirrus/internal/provider/providertest"
)

// site is a server that several people and programs use at once.
type site struct {
	t   *testing.T
	a   *app.App
	url string
}

func openSite(t *testing.T, change ...func(*config.Config, *app.Options)) *site {
	t.Helper()
	p := &providers{t: t, shift: newShift(time.Now()), calls: map[string]int{}}
	srv := httptest.NewUnstartedServer(nil)
	url := "http://" + srv.Listener.Addr().String()
	cfg := config.Config{
		HTTP:      config.HTTP{Listen: "127.0.0.1:0", ExternalURL: url},
		Data:      config.Data{Dir: t.TempDir()},
		Bootstrap: config.Bootstrap{Username: "admin", Password: gxconfig.NewSecret(adminPw)},
	}
	o := app.Options{
		PasswordParams: &password.Params{Memory: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 16},
		Transport:      providertest.Transport(p.handler),
	}
	for _, f := range change {
		f(&cfg, &o)
	}
	a, err := app.New(context.Background(), cfg, o)
	if err != nil {
		t.Fatal(err)
	}
	a.View.SetClock(func() time.Time { return p.shift.now })
	a.Alerts.SetClock(func() time.Time { return p.shift.now })
	a.Rules.SetClock(func() time.Time { return p.shift.now })
	srv.Config.Handler = a.Handler()
	srv.Start()
	t.Cleanup(func() { srv.Close(); _ = a.Close() })
	return &site{t: t, a: a, url: url}
}

// withSSO signs people in at idp too.
func withSSO(idp *oidctest.IDP, createUsers bool) func(*config.Config, *app.Options) {
	return func(c *config.Config, o *app.Options) {
		policy := idp.NetPolicy()
		o.OIDCNetPolicy = &policy
		c.OIDC = config.OIDC{Issuer: idp.Issuer(), ClientID: idp.ClientID(), ClientSecret: gxconfig.NewSecret(idp.ClientSecret()),
			Label: "Example SSO", CreateUsers: createUsers}
	}
}

// caller is a browser, or a program with a token.
type caller struct {
	s     *site
	http  *http.Client
	csrf  string
	token string
}

func (s *site) browser() *caller {
	jar, _ := cookiejar.New(nil)
	return &caller{s: s, http: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (s *site) withToken(token string) *caller {
	c := s.browser()
	c.token = token
	return c
}

func (s *site) signIn(username string) *caller {
	s.t.Helper()
	c := s.browser()
	c.want(200, "POST", "/api/v1/auth/login", obj{"username": username, "password": adminPw}, nil)
	c.renewed()
	return c
}

// renewed reads the CSRF token of a session that is new.
func (c *caller) renewed() {
	c.s.t.Helper()
	var me struct {
		CSRF string `json:"csrf_token"`
	}
	c.want(200, "GET", "/api/v1/auth/me", nil, &me)
	c.csrf = me.CSRF
}

func (c *caller) send(ctx context.Context, method, path string, body io.Reader, header http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.s.url+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Origin", c.s.url)
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	for k, v := range header {
		req.Header[k] = v
	}
	return c.http.Do(req)
}

type answer struct {
	status int
	header http.Header
	body   []byte
	err    error
}

func (c *caller) do(method, path string, body any, header http.Header) answer {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	res, err := c.send(context.Background(), method, path, rd, header)
	if err != nil {
		return answer{err: err}
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(res.Body)
	return answer{res.StatusCode, res.Header, b, err}
}

// want fails the test unless the answer has the status, and decodes it into
// out.
func (c *caller) want(status int, method, path string, body, out any) answer {
	c.s.t.Helper()
	got := c.do(method, path, body, nil)
	if got.err != nil || got.status != status {
		c.s.t.Fatalf("%s %s: %d, want %d: %s %v", method, path, got.status, status, got.body, got.err)
	}
	if out != nil {
		if err := json.Unmarshal(got.body, out); err != nil {
			c.s.t.Fatalf("%s %s: %v: %s", method, path, err, got.body)
		}
	}
	return got
}

// put replaces what is at path as it now is.
func (c *caller) put(status int, path string, body any) {
	c.s.t.Helper()
	etag := c.want(200, "GET", path, nil, nil).header.Get("ETag")
	if got := c.do("PUT", path, body, http.Header{"If-Match": {etag}}); got.status != status {
		c.s.t.Fatalf("PUT %s: %d, want %d: %s", path, got.status, status, got.body)
	}
}

// addUser adds an account with the administrator's password and returns its
// ID.
func (c *caller) addUser(name, role string) string {
	c.s.t.Helper()
	var u struct{ ID string }
	c.want(201, "POST", "/api/v1/users", obj{"username": name, "roles": []string{role}, "password": adminPw}, &u)
	return u.ID
}

type issued struct{ ID, Token string }

// issue makes an API token of the caller that may do all they may.
func (c *caller) issue() (out issued) {
	c.s.t.Helper()
	c.want(201, "POST", "/api/v1/auth/tokens", obj{"name": "test", "permissions": []obj{{"object": "*", "action": "*"}}}, &out)
	return out
}

type auditEvent struct {
	Action, Outcome, Reason string
	Actor                   struct{ Kind, ID, Name, Via, Run string }
}

// events lists the audit events of an action, newest first. more narrows them.
func (c *caller) events(action, more string) []auditEvent {
	c.s.t.Helper()
	var list struct{ Items []auditEvent }
	c.want(200, "GET", "/api/v1/audit-events?action="+action+more, nil, &list)
	return list.Items
}

// eventually waits for something the server does by itself.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("no %s", what)
		}
	}
}
