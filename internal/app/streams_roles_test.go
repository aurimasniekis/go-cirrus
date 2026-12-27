package app_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aurimasniekis/go-x/auth/rbac"
	"github.com/aurimasniekis/go-x/auth/webapi"
	"github.com/aurimasniekis/go-x/changefeed"

	"github.com/aurimasniekis/go-cirrus/internal/app"
	"github.com/aurimasniekis/go-cirrus/internal/identity"
)

// The tests in this file are about when a stream learns of new roles: races, failures and
// the cleanup of the change feed.

// bobAdmin adds an administrator and returns their ID and API token.
func bobAdmin(s *site) (id, token string) {
	s.t.Helper()
	id = s.signIn("admin").addUser("bob", "admin")
	return id, s.signIn("bob").issue().Token
}

// numbers sends the numbers of the changes a stream after a position tells of,
// until it ends.
func numbers(c *caller, after int64) <-chan int64 {
	c.s.t.Helper()
	res := c.open(fmt.Sprint("after=", after))
	out := make(chan int64, 100_000)
	go func() {
		defer close(out)
		defer func() { _ = res.Body.Close() }()
		for sc := bufio.NewScanner(res.Body); sc.Scan(); {
			if id, ok := strings.CutPrefix(sc.Text(), "id: "); ok {
				n, _ := strconv.ParseInt(id, 10, 64)
				out <- n
			}
		}
	}()
	return out
}

// until returns the numbers up to and including last.
func until(t *testing.T, events <-chan int64, last int64) (got []int64) {
	t.Helper()
	deadline := time.After(4 * soon)
	for {
		select {
		case n, open := <-events:
			if !open {
				t.Fatalf("the stream ended before %d", last)
			}
			if got = append(got, n); n >= last {
				return got
			}
		case <-deadline:
			t.Fatalf("change %d did not arrive", last)
		}
	}
}

// While others make changes all the time, a stream hears of none made after
// its caller lost the role, and of all made after they got it back.
func TestChangeStreamRacesRoles(t *testing.T) {
	s := openSite(t)
	id, token := bobAdmin(s)
	from := latest(t, s)
	streams := []<-chan int64{
		numbers(s.signIn("bob"), from),
		numbers(s.withToken(token), from), numbers(s.withToken(token), from),
	}
	heard := make([]int64, len(streams)) // the last number of each
	const rounds = 15
	for round := range 2 * rounds {
		role, start := identity.RoleViewer, latest(t, s)
		if round%2 == 1 {
			role = identity.RoleAdmin
		}
		stop, failed := make(chan struct{}), make(chan error, 4)
		var writers sync.WaitGroup
		for range 4 {
			writers.Go(func() {
				for {
					select {
					case <-stop:
						return
					default:
					}
					if err := announce(s, [2]string{"webhook", "x"}); err != nil {
						failed <- err
						return
					}
				}
			})
		}
		time.Sleep(rand.N(3 * time.Millisecond))
		err := setRoles(s, id, role)
		time.Sleep(rand.N(3 * time.Millisecond))
		close(stop)
		writers.Wait()
		must(t, err)
		select {
		case err := <-failed:
			t.Fatal(err)
		default:
		}
		// A viewer hears of weather: that shows how far a silent stream is.
		must(t, announce(s, [2]string{"weather", "x"}))

		log := since(t, s, start)
		change := slices.IndexFunc(log, func(c changefeed.Change) bool { return c.Type == "user" && c.ID == id })
		if change < 0 {
			t.Fatal("the change of the roles is not in the feed")
		}
		var want []int64 // from the change of the roles on
		for _, c := range log[change:] {
			if role == identity.RoleAdmin || c.Type == "weather" {
				want = append(want, c.Seq)
			}
		}
		for i, events := range streams {
			got := until(t, events, log[len(log)-1].Seq)
			for _, n := range got {
				if n <= heard[i] {
					t.Fatalf("round %d, stream %d: %d after %d", round, i, n, heard[i])
				}
				heard[i] = n
			}
			after := slices.IndexFunc(got, func(n int64) bool { return n >= log[change].Seq })
			if !slices.Equal(got[after:], want) {
				t.Fatalf("round %d, stream %d, now %s since %d: heard %v, want %v", round, i, role, log[change].Seq, got[after:], want)
			}
		}
	}
}

// People who save accounts all the time do not hold up what others hear.
func TestAccountChangesDoNotDelayStreams(t *testing.T) {
	s := openSite(t)
	id, _ := bobAdmin(s)
	events := numbers(s.signIn("admin"), latest(t, s))
	stop := make(chan struct{})
	var savers sync.WaitGroup
	defer savers.Wait()
	defer close(stop)
	refuse := errors.New("someone else was faster")
	for i := range 4 {
		savers.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				_, err := s.a.Users.Update(app.System(context.Background(), "test"), id,
					identity.UserInput{Username: "bob", Roles: []rbac.Role{identity.RoleAdmin}},
					func(identity.User) error {
						if i%2 == 1 {
							return refuse
						}
						return nil
					})
				if err != nil && !errors.Is(err, refuse) {
					t.Error(err)
					return
				}
			}
		})
	}
	for range 20 {
		must(t, announce(s, [2]string{"webhook", "x"}))
		made := time.Now()
		until(t, events, latest(t, s))
		if d := time.Since(made); d > soon { // usually a few milliseconds
			t.Fatalf("a change was heard after %s", d)
		}
	}
}

// breakRoles makes reading the roles fail until mend is called.
func breakRoles(t *testing.T, s *site) (mend func()) {
	t.Helper()
	rename := func(from, to string) error {
		_, err := s.a.Store.Write().ExecContext(context.Background(), "ALTER TABLE "+from+" RENAME TO "+to)
		return err
	}
	must(t, rename("user_roles", "user_roles_gone"))
	return func() { t.Helper(); must(t, rename("user_roles_gone", "user_roles")) }
}

// ends requires that the stream ends without telling of another change.
func ends(t *testing.T, events <-chan int64) {
	t.Helper()
	select {
	case n, open := <-events:
		if open {
			t.Fatalf("heard %d, want the end", n)
		}
	case <-time.After(soon):
		t.Fatal("the stream did not end")
	}
}

// A stream that cannot read the roles ends before the change it could not
// decide about, and the client hears of it when it resumes.
func TestChangeStreamEndsWhenRolesAreUnknown(t *testing.T) {
	s := openSite(t)
	id, token := bobAdmin(s)
	bob := s.withToken(token)
	from := latest(t, s)

	events := numbers(bob, from)
	mend := breakRoles(t, s)
	must(t, announce(s, [2]string{"webhook", "x"})) // the first: the roles were never read
	ends(t, events)
	mend()

	events = numbers(bob, from)
	until(t, events, from+1)
	mend = breakRoles(t, s)
	must(t, announce(s, [2]string{"webhook", "x"})) // by the roles read before
	until(t, events, from+2)
	must(t, announce(s, [2]string{"user", id}, [2]string{"webhook", "x"}))
	ends(t, events)
	mend()

	events = numbers(bob, from+2)
	if got := until(t, events, from+4); !slices.Equal(got, []int64{from + 3, from + 4}) {
		t.Errorf("resumed with %v after %d", got, from+2)
	}
}

// pipe is a client's end of a stream inside the test: it runs onNumber
// before the server goes on.
type pipe struct {
	*httptest.ResponseRecorder
	onNumber func(n int64)
}

func (p *pipe) Write(b []byte) (int, error) {
	for line := range strings.Lines(string(b)) {
		if id, ok := strings.CutPrefix(line, "id: "); ok {
			n, err := strconv.ParseInt(strings.TrimSpace(id), 10, 64)
			if err != nil {
				return 0, err
			}
			p.onNumber(n)
		}
	}
	return len(b), nil
}

func (p *pipe) WriteString(s string) (int, error) { return p.Write([]byte(s)) }

// serve answers one stream in this goroutine until ctx or the stream ends.
func serve(ctx context.Context, t *testing.T, s *site, token string, after int64, onNumber func(int64)) {
	t.Helper()
	req := httptest.NewRequestWithContext(ctx, "GET", fmt.Sprint(s.url, "/api/v1/changes?after=", after), nil)
	req.Header.Set("Authorization", "Bearer "+token)
	a := &pipe{ResponseRecorder: httptest.NewRecorder(), onNumber: onNumber}
	s.a.Handler().ServeHTTP(a, req)
	// A request whose context ended before it was authenticated is refused.
	if a.Code != http.StatusOK && ctx.Err() == nil {
		b, _ := io.ReadAll(a.Body)
		t.Fatalf("got %d: %s", a.Code, b)
	}
}

// The cleanup may remove the entry that tells a slow stream of its caller's new
// roles. It hears of nothing made after it all the same.
func TestChangeStreamSurvivesCleanup(t *testing.T) {
	s := openSite(t)
	id, token := bobAdmin(s)
	from := latest(t, s)
	for range 300 { // more than the stream reads at once
		must(t, announce(s, [2]string{"webhook", "x"}))
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*soon)
	defer cancel()
	var late, back int64
	var got []int64
	serve(ctx, t, s, token, from, func(n int64) {
		got = append(got, n)
		switch {
		case n == from+1: // the stream is about to send what it read before
			must(t, setRoles(s, id, identity.RoleViewer))
			must(t, announce(s, [2]string{"webhook", "x"}))
			late = latest(t, s)
			_, err := changefeed.Prune(ctx, s.a.Store.Write(), late)
			must(t, err)
			go func() { // once the stream waits
				time.Sleep(100 * time.Millisecond)
				if err := errors.Join(setRoles(s, id, identity.RoleAdmin), announce(s, [2]string{"webhook", "x"})); err != nil {
					t.Error(err)
				}
			}()
		case late > 0 && n > late:
			back++
			if back == 2 { // the entry of the role, and the change
				cancel()
			}
		}
	})
	if slices.Contains(got, late) {
		t.Errorf("heard %d, made after the role was removed", late)
	}
	if back != 2 {
		t.Errorf("heard %d changes after the role was given back, want 2", back)
	}
}

// A stream that ends while it sends sends nothing more, though it had read more.
func TestChangeStreamStopsWhenAccessEnds(t *testing.T) {
	s := openSite(t, quickChecks)
	admin := s.signIn("admin")
	token := admin.issue()
	from := latest(t, s)
	entries := make([][2]string, 600) // three times what the stream reads at once
	for i := range entries {
		entries[i] = [2]string{"webhook", "x"}
	}
	must(t, announce(s, entries...))

	var stream context.Context
	var got []int64
	out := &pipe{ResponseRecorder: httptest.NewRecorder(), onNumber: func(n int64) {
		if got = append(got, n); len(got) > 1 {
			return
		}
		admin.want(204, "DELETE", "/api/v1/auth/tokens/"+token.ID, nil, nil)
		select {
		case <-stream.Done():
			// Waits until the contexts made from it are canceled as well.
			if err := context.Cause(stream); !errors.Is(err, webapi.ErrSessionEnded) {
				t.Errorf("the stream ended with %v", err)
			}
		case <-time.After(4 * soon):
			t.Error("the revoked token did not end the stream")
		}
	}}
	req := httptest.NewRequestWithContext(t.Context(), "GET", fmt.Sprint(s.url, "/api/v1/changes?after=", from), nil)
	req.Header.Set("Authorization", "Bearer "+token.Token)
	app.ChangeStream(s.a, func(ctx context.Context) { stream = ctx }).ServeHTTP(out, req)
	if out.Code != http.StatusOK || !slices.Equal(got, []int64{from + 1}) {
		t.Errorf("got %d and %d changes, want only the first", out.Code, len(got))
	}
}

// Whenever a stream ends, also while it reads the roles or because it cannot,
// it has told of every change before the last one it told of.
func TestChangeStreamEndsWithoutSkipping(t *testing.T) {
	s := openSite(t)
	id, token := bobAdmin(s)
	from := latest(t, s)
	var entries [][2]string
	for i := range 450 {
		entries = append(entries, [2]string{"webhook", "x"})
		if i%10 == 0 { // the roles are read again
			entries[i] = [2]string{"user", id}
		}
	}
	must(t, announce(s, entries...))

	stop := make(chan struct{})
	var breaker sync.WaitGroup
	breaker.Go(func() {
		for { // mostly the roles can be read
			for _, step := range []struct {
				query string
				then  time.Duration
			}{
				{"ALTER TABLE user_roles RENAME TO user_roles_gone", time.Millisecond / 2},
				{"ALTER TABLE user_roles_gone RENAME TO user_roles", 5 * time.Millisecond},
			} {
				if _, err := s.a.Store.Write().ExecContext(context.Background(), step.query); err != nil {
					t.Error(err)
					return
				}
				time.Sleep(rand.N(step.then))
			}
			select {
			case <-stop:
				return
			default:
			}
		}
	})
	defer breaker.Wait()
	defer close(stop)

	for range 200 {
		after := from + rand.Int64N(int64(len(entries)))
		ctx, cancel := context.WithTimeout(t.Context(), rand.N(12*time.Millisecond))
		serve(ctx, t, s, token, after, func(n int64) {
			if n != after+1 {
				t.Errorf("heard %d after %d", n, after)
			}
			after = n
			if rand.N(300) == 0 {
				cancel()
			}
		})
		cancel()
		if t.Failed() {
			return
		}
	}
}
