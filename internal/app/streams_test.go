package app_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aurimasniekis/go-x/auth/rbac"
	"github.com/aurimasniekis/go-x/changefeed"
	"github.com/aurimasniekis/go-x/sqlitedb"

	"github.com/aurimasniekis/go-cirrus/internal/app"
	"github.com/aurimasniekis/go-cirrus/internal/config"
	"github.com/aurimasniekis/go-cirrus/internal/identity"
	"github.com/aurimasniekis/go-cirrus/internal/store"
)

const (
	// soon is far below the server's shutdown deadline of 15 s and the usual
	// 30 s between checks: what takes longer did not happen by itself.
	soon = 5 * time.Second
	// recheck is how often the streams of a site with quickChecks are checked.
	recheck = 50 * time.Millisecond
)

func quickChecks(_ *config.Config, o *app.Options) { o.StreamRecheck = recheck }

// open starts a change stream.
func (c *caller) open(query string) *http.Response {
	c.s.t.Helper()
	ctx, cancel := context.WithTimeout(c.s.t.Context(), time.Minute)
	c.s.t.Cleanup(cancel)
	res, err := c.send(ctx, "GET", "/api/v1/changes?"+query, nil, nil)
	if err != nil {
		c.s.t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK {
		_ = res.Body.Close()
		c.s.t.Fatalf("change stream: %s", res.Status)
	}
	return res
}

// listenLive sends the event names of a live stream until it closes, once it
// has said where it is.
func listenLive(c *caller) <-chan string {
	c.s.t.Helper()
	res := c.open("live=1")
	out := make(chan string, 100)
	go func() {
		defer close(out)
		defer func() { _ = res.Body.Close() }()
		for sc := bufio.NewScanner(res.Body); sc.Scan(); {
			if name, ok := strings.CutPrefix(sc.Text(), "event: "); ok {
				out <- name
			}
		}
	}()
	next(c.s.t, out, "position")
	return out
}

func next(t *testing.T, events <-chan string, want string) {
	t.Helper()
	select {
	case e, open := <-events:
		if !open || e != want {
			t.Fatalf("got %q (open: %v), want %s", e, open, want)
		}
	case <-time.After(soon):
		t.Fatalf("no %s event", want)
	}
}

// quiet fails the test if the stream says anything, or ends, for a moment.
func quiet(t *testing.T, events <-chan string) {
	t.Helper()
	select {
	case e, open := <-events:
		t.Fatalf("got %q (open: %v), want nothing", e, open)
	case <-time.After(300 * time.Millisecond):
	}
}

// closed fails the test unless the stream ends soon, without another event.
func closed(t *testing.T, events <-chan string) {
	t.Helper()
	select {
	case e, open := <-events:
		if open {
			t.Errorf("got %q, want the end", e)
		}
	case <-time.After(soon):
		t.Error("the stream stayed open")
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// announce puts one entry in the change feed for each kind and ID, in one
// transaction.
func announce(s *site, entries ...[2]string) error {
	ctx := context.Background()
	return s.a.Store.DB.Tx(ctx, "test", func(tx *sqlitedb.Tx) error {
		for _, e := range entries {
			if err := s.a.Store.Notify(ctx, tx, store.Change{Kind: e[0], ID: e[1], Action: "update"}); err != nil {
				return err
			}
		}
		return nil
	})
}

func setRoles(s *site, id string, roles ...rbac.Role) error {
	_, err := s.a.Users.Update(app.System(context.Background(), "test"), id, identity.UserInput{Username: "bob", Roles: roles},
		func(identity.User) error { return nil })
	return err
}

// An open stream tells what its caller may see now, not what they might when
// they opened it: with a session and with a token.
func TestChangeStreamFollowsPermissions(t *testing.T) {
	for name, without := range map[string][]rbac.Role{"role removed": nil, "role changed": {identity.RoleViewer}} {
		for _, openedWithout := range []bool{false, true} {
			title := name
			if openedWithout {
				title += ", stream opened without it" // so it is added while open
			}
			t.Run(title, func(t *testing.T) {
				s := openSite(t)
				bob := s.signIn("admin").addUser("bob", "admin")
				browser := s.signIn("bob")
				token := s.withToken(browser.issue().Token)
				change := func() { t.Helper(); must(t, announce(s, [2]string{"webhook", "x"})) }

				if openedWithout {
					must(t, setRoles(s, bob, without...))
				}
				streams := []<-chan string{listenLive(browser), listenLive(token)}
				hear := func() {
					t.Helper()
					for _, events := range streams {
						next(t, events, "change")
					}
				}
				silent := func() {
					t.Helper()
					for _, events := range streams {
						quiet(t, events)
					}
				}
				if !openedWithout {
					change()
					hear()
					must(t, setRoles(s, bob, without...))
				}
				change()
				silent()

				must(t, setRoles(s, bob, identity.RoleAdmin))
				hear() // of their own account
				change()
				hear()
				silent()
			})
		}
	}
}

// A token hears only what its scope covers, whatever its owner may.
func TestChangeStreamKeepsTokenScope(t *testing.T) {
	s := openSite(t)
	admin := s.signIn("admin")
	var limited issued
	admin.want(201, "POST", "/api/v1/auth/tokens", obj{"name": "test", "permissions": []obj{{"object": "users", "action": "manage"}}}, &limited)
	session, token := listenLive(admin), listenLive(s.withToken(limited.Token))
	must(t, announce(s, [2]string{"webhook", "x"}))
	next(t, session, "change")
	quiet(t, token)
	admin.addUser("bob", "viewer")
	next(t, session, "change")
	next(t, token, "change")
}

// A token whose limits cannot be read opens no stream.
func TestChangeStreamNeedsTokenScope(t *testing.T) {
	s := openSite(t)
	token := s.withToken(s.signIn("admin").issue().Token)
	app.FailTokenScope(s.a, errors.New("broken"))
	token.want(500, "GET", "/api/v1/changes?live=1", nil, nil)
}

// A session's stream closes at once, not at the next check, when the session
// ends or is replaced; the replaced one opens another.
func TestStreamEndsWithSession(t *testing.T) {
	for name, end := range map[string]func(c *caller){
		"sign-out": func(c *caller) { c.want(204, "POST", "/api/v1/auth/logout", nil, nil) },
		"new password": func(c *caller) {
			c.want(200, "POST", "/api/v1/auth/password", obj{"current_password": adminPw, "new_password": "another long passphrase"}, nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := openSite(t)
			admin := s.signIn("admin")
			events := listenLive(admin)
			end(admin)
			closed(t, events)
			if name == "new password" {
				listenLive(admin)
			} else {
				admin.want(401, "GET", "/api/v1/changes?live=1", nil, nil)
			}
		})
	}
}

func TestRevokedTokenEndsStream(t *testing.T) {
	s := openSite(t, quickChecks)
	admin := s.signIn("admin")
	token := admin.issue()
	events := listenLive(s.withToken(token.Token))
	time.Sleep(4 * recheck) // a good token stays through its checks
	must(t, announce(s, [2]string{"webhook", "x"}))
	next(t, events, "change")
	admin.want(204, "DELETE", "/api/v1/auth/tokens/"+token.ID, nil, nil)
	closed(t, events)
}

// Disabling an account ends its streams, and they name none of it.
func TestDisabledAccountEndsStreams(t *testing.T) {
	s := openSite(t, quickChecks)
	admin := s.signIn("admin")
	bob := admin.addUser("bob", "admin")
	browser := s.signIn("bob")
	streams := []<-chan string{listenLive(browser), listenLive(s.withToken(browser.issue().Token))}
	admin.put(200, "/api/v1/users/"+bob, bobChange(obj{"disabled": true}))
	for _, events := range streams {
		closed(t, events)
	}
}

// Streams learn of new roles from the change feed, so whatever changes the
// roles or the state of an account is in it, or did not happen.
func TestAccountChangesAreInTheFeed(t *testing.T) {
	s := openSite(t)
	ctx := app.System(t.Context(), "test")
	any := func(identity.User) error { return nil }
	input := func(disabled bool, roles ...rbac.Role) identity.UserInput {
		return identity.UserInput{Username: "bob", Roles: roles, Disabled: disabled}
	}
	exec := func(query string) {
		t.Helper()
		_, err := s.a.Store.Write().ExecContext(ctx, query)
		must(t, err)
	}
	bob, err := s.a.Users.Create(ctx, input(false, identity.RoleAdmin))
	must(t, err)
	last := latest(t, s)
	update := func(in identity.UserInput) func() error {
		return func() error { _, err := s.a.Users.Update(ctx, bob.ID, in, any); return err }
	}
	for _, step := range []struct {
		name string
		act  func() error
	}{
		{"roles", update(input(false, identity.RoleViewer))},
		{"disabling", update(input(true, identity.RoleViewer))},
		{"enabling", update(input(false, identity.RoleViewer))},
		{"deleting", func() error { return s.a.Users.Delete(ctx, bob.ID) }},
	} {
		before, err := s.a.Users.RolesNow(ctx, bob.ID)
		must(t, err)
		exec("CREATE TRIGGER fail BEFORE INSERT ON changes BEGIN SELECT RAISE(ABORT, 'no'); END")
		if err := step.act(); err == nil {
			t.Errorf("%s: worked without an entry", step.name)
		}
		if now, err := s.a.Users.RolesNow(ctx, bob.ID); err != nil || !slices.Equal(now, before) {
			t.Errorf("%s: the roles went from %v to %v without an entry: %v", step.name, before, now, err)
		}
		exec("DROP TRIGGER fail")
		if err := step.act(); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		got := since(t, s, last)
		// The number after the last one, though a change was rolled back between.
		if len(got) != 1 || got[0].Seq != last+1 || got[0].Type != "user" || got[0].ID != bob.ID {
			t.Errorf("%s: the feed has %+v after %d", step.name, got, last)
		}
		last = latest(t, s)
	}
}

func latest(t *testing.T, s *site) int64 {
	t.Helper()
	n, err := changefeed.Latest(t.Context(), s.a.Store.Read())
	must(t, err)
	return n
}

func since(t *testing.T, s *site, after int64) []changefeed.Change {
	t.Helper()
	list, err := changefeed.Since(t.Context(), s.a.Store.Read(), after, 1_000_000)
	must(t, err)
	return list
}

// subscribe opens a subscription at the MCP server and returns the rest of the
// answer, once the server has said that it listens.
func subscribe(t *testing.T, c *caller) <-chan string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	t.Cleanup(cancel)
	const version = "2026-07-28" // of the protocol, one that has subscriptions/listen
	res, err := c.send(ctx, "POST", app.MCPPath, strings.NewReader(
		`{"jsonrpc":"2.0","id":1,"method":"subscriptions/listen","params":{"notifications":{"toolsListChanged":true},`+
			`"_meta":{"io.modelcontextprotocol/protocolVersion":"`+version+`","io.modelcontextprotocol/clientCapabilities":{}}}}`),
		http.Header{"Accept": {"application/json, text/event-stream"}, "Mcp-Protocol-Version": {version}, "Mcp-Method": {"subscriptions/listen"}})
	must(t, err)
	t.Cleanup(func() { _ = res.Body.Close() })
	stream := bufio.NewReader(res.Body)
	for {
		line, err := stream.ReadString('\n')
		if err != nil {
			t.Fatalf("%s: not subscribed: %q: %v", res.Status, line, err)
		}
		if strings.Contains(line, "notifications/subscriptions/acknowledged") {
			break
		}
	}
	rest := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(stream)
		rest <- string(b)
	}()
	return rest
}

func completed(t *testing.T, rest <-chan string) {
	t.Helper()
	select {
	case got := <-rest:
		if !strings.Contains(got, `"result"`) {
			t.Errorf("the subscription ended with %q", got)
		}
	case <-time.After(soon):
		t.Error("the subscription stayed open")
	}
}

// An MCP subscription ends with its token or its client, and no other does.
func TestRevokedTokenEndsListen(t *testing.T) {
	type client struct {
		ID     string
		Tokens []struct{ ID string }
	}
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	for name, end := range map[string]func(admin *caller, path string, c client){
		"token revoked": func(admin *caller, path string, c client) {
			admin.want(204, "DELETE", path+"/tokens/"+c.Tokens[0].ID, nil, nil)
		},
		"token expired": func(admin *caller, _ string, c client) {
			_, err := admin.s.a.Store.Write().ExecContext(context.Background(), "UPDATE mcp_auth_tokens SET expires_at = 1 WHERE id = ?", c.Tokens[0].ID)
			must(admin.s.t, err)
		},
		"client disabled": func(admin *caller, path string, _ client) {
			admin.put(200, path, obj{"name": "agent", "enabled": false})
		},
		"client expired": func(admin *caller, path string, _ client) {
			admin.put(200, path, obj{"name": "agent", "expires_at": past})
		},
		"client deleted": func(admin *caller, path string, _ client) { admin.want(204, "DELETE", path, nil, nil) },
	} {
		t.Run(name, func(t *testing.T) {
			s := openSite(t, quickChecks)
			admin := s.signIn("admin")
			var made, other struct {
				Client client
				Token  string
			}
			admin.want(201, "POST", "/api/v1/mcp-clients", obj{"name": "agent"}, &made)
			admin.want(201, "POST", "/api/v1/mcp-clients", obj{"name": "other"}, &other)
			rest, others := subscribe(t, s.withToken(made.Token)), subscribe(t, s.withToken(other.Token))
			select { // a good token stays through its checks
			case got := <-rest:
				t.Fatalf("the subscription ended by itself: %s", got)
			case <-time.After(4 * recheck):
			}
			end(admin, "/api/v1/mcp-clients/"+made.Client.ID, made.Client)
			completed(t, rest)
			select {
			case got := <-others:
				t.Errorf("the other client's subscription ended: %s", got)
			case <-time.After(2 * recheck):
			}
		})
	}
}

// Shutdown ends open streams, which would otherwise hold it up, and the client
// resumes at the next server.
func TestShutdownEndsStreams(t *testing.T) {
	var addr string
	s := openSite(t, func(c *config.Config, _ *app.Options) {
		addr = freeAddress(t)
		c.HTTP.Listen, c.HTTP.ExternalURL = addr, "http://"+addr
	})
	s.url = "http://" + addr
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	done := make(chan error, 1)
	go func() { done <- s.a.Run(ctx) }()
	eventually(t, "server", func() bool { return s.browser().do("GET", "/readyz", nil, nil).status == http.StatusOK })
	admin := s.signIn("admin")
	var made struct{ Token string }
	admin.want(201, "POST", "/api/v1/mcp-clients", obj{"name": "agent"}, &made)
	res, rest := admin.open("live=1"), subscribe(t, s.withToken(made.Token))
	defer func() { _ = res.Body.Close() }()

	stop()
	select {
	case err := <-done:
		must(t, err)
	case <-time.After(soon):
		t.Fatalf("still shutting down after %s", soon)
	}
	if _, err := io.ReadAll(res.Body); err != nil {
		t.Errorf("the change stream was cut off: %v", err)
	}
	completed(t, rest)
}

// freeAddress is one nobody listens on.
func freeAddress(t *testing.T) string {
	t.Helper()
	l, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	must(t, err)
	defer func() { _ = l.Close() }()
	return l.Addr().String()
}
