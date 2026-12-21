package fetch

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func newClient(clk *clock) *Client {
	return New(Options{UserAgent: "cirrus-test", Transport: http.DefaultTransport, Now: clk.now})
}

func TestCachesUntilExpiresThenRevalidates(t *testing.T) {
	var hits, conditional atomic.Int32
	clk := &clock{t: time.Now()}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("User-Agent") != "cirrus-test" {
			t.Errorf("user agent %q", r.Header.Get("User-Agent"))
		}
		if r.Header.Get("If-Modified-Since") != "" {
			conditional.Add(1)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Last-Modified", "Mon, 21 Dec 2026 07:50:24 GMT")
		w.Header().Set("Date", clk.now().UTC().Format(http.TimeFormat))
		w.Header().Set("Expires", clk.now().Add(time.Minute).UTC().Format(http.TimeFormat))
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	c := newClient(clk)
	ctx := context.Background()
	for range 3 {
		if _, err := c.Get(ctx, Request{Provider: "p", URL: srv.URL}); err != nil {
			t.Fatal(err)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("%d requests before expiry, want 1", hits.Load())
	}
	clk.add(2 * time.Minute)
	resp, err := c.Get(ctx, Request{Provider: "p", URL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	if !resp.Revalidated || string(resp.Body) != `{"ok":true}` || conditional.Load() != 1 {
		t.Fatalf("revalidated %v body %q conditional %d", resp.Revalidated, resp.Body, conditional.Load())
	}
	if s := c.Stats("p"); s.Requests != 2 || s.CacheHits != 2 || s.NotModified != 1 {
		t.Fatalf("stats %+v", s)
	}
}

func TestConcurrentCallersShareOneRequest(t *testing.T) {
	var hits atomic.Int32
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		<-release
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write([]byte("x"))
	}))
	defer srv.Close()
	c := newClient(&clock{t: time.Now()})
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := c.Get(context.Background(), Request{Provider: "p", URL: srv.URL}); err != nil {
				t.Error(err)
			}
		})
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	if hits.Load() != 1 {
		t.Fatalf("%d upstream requests for 8 concurrent callers", hits.Load())
	}
}

func TestRateLimitAndRetryAfter(t *testing.T) {
	clk := &clock{t: time.Now()}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	c := newClient(clk)
	_, err := c.Get(context.Background(), Request{Provider: "p", URL: srv.URL + "?apikey=secret123"})
	var fe *Error
	if !errors.As(err, &fe) || !errors.Is(err, ErrRateLimited) || fe.RetryAfter != 30*time.Second {
		t.Fatalf("got %v", err)
	}
	// Cooling down: no request reaches the provider.
	_, err = c.Get(context.Background(), Request{Provider: "p", URL: srv.URL + "?other"})
	if !errors.Is(err, ErrRateLimited) || c.Stats("p").Requests != 1 {
		t.Fatalf("cooldown ignored: %v, %+v", err, c.Stats("p"))
	}
	clk.add(31 * time.Second)
	_, err = c.Get(context.Background(), Request{Provider: "p", URL: srv.URL + "?other"})
	if c.Stats("p").Requests != 2 || err == nil {
		t.Fatalf("after the cooldown: %v %+v", err, c.Stats("p"))
	}
}

func TestErrorsNeverCarryTheQuery(t *testing.T) {
	c := New(Options{UserAgent: "x", Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return nil, errors.New("dial failed for " + r.URL.String())
	})})
	_, err := c.Get(context.Background(), Request{Provider: "p", URL: "https://example.com/v1?apikey=topsecret"})
	if err == nil || strings.Contains(err.Error(), "topsecret") || !errors.Is(err, ErrUnavailable) {
		t.Fatalf("error %v", err)
	}
}

func TestBodyLimit(t *testing.T) {
	big := strings.Repeat("a", MaxBody+10)
	c := New(Options{UserAgent: "x", Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(big))}, nil
	})})
	if _, err := c.Get(context.Background(), Request{Provider: "p", URL: "https://example.com/a"}); err == nil {
		t.Fatal("over the default limit was accepted")
	}
	res, err := c.Get(context.Background(), Request{Provider: "p", URL: "https://example.com/b", MaxBody: MaxBodyCeiling})
	if err != nil || len(res.Body) != len(big) {
		t.Fatalf("raised limit: %v", err)
	}
	if _, err := c.Get(context.Background(), Request{Provider: "p", URL: "https://example.com/c", MaxBody: 1 << 40}); err != nil {
		t.Fatal(err) // capped at the ceiling, which still fits
	}
}

func TestAuthFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	defer srv.Close()
	_, err := newClient(&clock{t: time.Now()}).Get(context.Background(), Request{Provider: "p", URL: srv.URL})
	if !errors.Is(err, ErrAuth) || StatusOf(err) != 401 {
		t.Fatalf("got %v", err)
	}
}

func TestPolicyBlocksLoopbackByDefault(t *testing.T) {
	c := New(Options{UserAgent: "x"})
	if err := c.Check("https://127.0.0.1/x"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("loopback allowed: %v", err)
	}
	if err := c.Check("http://api.open-meteo.com/v1"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("plain http allowed: %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
