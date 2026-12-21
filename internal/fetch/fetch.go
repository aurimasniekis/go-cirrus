// Package fetch is how Cirrus talks to weather providers: one HTTP client
// that identifies itself, refuses unsafe destinations, caches responses as
// long as the provider allows (Cache-Control, Expires), revalidates with
// ETag and Last-Modified, shares one request among concurrent callers of the
// same URL, and keeps to each provider's rate limit and Retry-After.
package fetch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/aurimasniekis/go-x/netpolicy"
	"github.com/aurimasniekis/go-x/ratelimit"
)

// MaxBody bounds a provider response unless the request raises its own
// limit; MaxBodyCeiling is the most a request may raise it to.
const (
	MaxBody        = 16 << 20
	MaxBodyCeiling = 64 << 20
)

// Error kinds, for retry and health decisions.
var (
	// ErrAuth: the credentials were refused (401, 403).
	ErrAuth = errors.New("provider refused the credentials")
	// ErrRateLimited: the provider or Cirrus's own limit says wait.
	ErrRateLimited = errors.New("rate limited")
	// ErrUnavailable: the provider failed or could not be reached; retry later.
	ErrUnavailable = errors.New("provider unavailable")
	// ErrNotFound: the provider has no such resource (404).
	ErrNotFound = errors.New("not found at the provider")
	// ErrBadResponse: the response could not be understood.
	ErrBadResponse = errors.New("unexpected response from the provider")
	// ErrBlocked: the destination is not allowed by the network policy.
	ErrBlocked = errors.New("destination not allowed")
)

// Error is a failed request: which kind, the HTTP status if any, and a
// message without credentials (query strings are never included).
type Error struct {
	Kind       error
	Status     int
	RetryAfter time.Duration
	Msg        string
}

func (e *Error) Error() string {
	if e.Status != 0 {
		return fmt.Sprintf("%s (HTTP %d): %s", e.Kind, e.Status, e.Msg)
	}
	return fmt.Sprintf("%s: %s", e.Kind, e.Msg)
}

func (e *Error) Unwrap() error { return e.Kind }

// StatusOf returns the HTTP status of a fetch error, 0 if none.
func StatusOf(err error) int {
	var fe *Error
	if errors.As(err, &fe) {
		return fe.Status
	}
	return 0
}

// Limits are a provider's request limits.
type Limits struct {
	// PerSecond and Burst make a token bucket; 0 PerSecond means no limit.
	PerSecond float64
	Burst     int
	// MinTTL is the shortest time a response is reused, whatever the
	// provider's headers say (0: as the headers say).
	MinTTL time.Duration
}

// Request is one GET.
type Request struct {
	// Provider keys the rate limit and the statistics (a provider instance ID).
	Provider string
	URL      string
	// Header adds request headers (Accept, an API key header).
	Header http.Header
	// Redact lists query parameters to remove from the cache key's display
	// and from errors (API keys).
	Redact []string
	// Limits apply to Provider.
	Limits Limits
	// Timeout bounds the request (default 20 s).
	Timeout time.Duration
	// MaxBody raises the response size limit for a feed known to be large
	// (0: MaxBody; never more than MaxBodyCeiling).
	MaxBody int64
	// Fresh skips the response cache (conditional revalidation still applies).
	Fresh bool
}

// Response is a successful answer.
type Response struct {
	Status    int
	Header    http.Header
	Body      []byte
	Fetched   time.Time
	FromCache bool
	// Revalidated is set when the provider answered 304 Not Modified.
	Revalidated bool
	Duration    time.Duration
}

// Stats counts what one provider was asked.
type Stats struct {
	Requests      int64     `json:"requests"`
	CacheHits     int64     `json:"cache_hits"`
	NotModified   int64     `json:"not_modified"`
	Errors        int64     `json:"errors"`
	RateLimited   int64     `json:"rate_limited"`
	LastStatus    int       `json:"last_status"`
	LastRequestAt time.Time `json:"last_request_at,omitzero"`
	CooldownUntil time.Time `json:"cooldown_until,omitzero"`
}

type entry struct {
	body     []byte
	header   http.Header
	status   int
	fetched  time.Time
	expires  time.Time
	etag     string
	modified string
}

// Client fetches. It is safe for concurrent use.
type Client struct {
	userAgent string
	now       func() time.Time

	mu       sync.Mutex
	policy   netpolicy.Policy
	http     *http.Client
	cache    map[string]*entry
	stats    map[string]*Stats
	buckets  map[string]*ratelimit.Bucket
	limits   map[string]Limits
	cooldown map[string]time.Time
	group    singleflight.Group
	// Transport replaces the network for tests.
	transport http.RoundTripper
}

// Options configure a Client.
type Options struct {
	UserAgent string
	// AllowPrivate lists private networks providers may be in (a self-hosted
	// Open-Meteo); public addresses are always allowed.
	AllowPrivate []netip.Prefix
	// AllowHTTP allows plain http (to a self-hosted provider).
	AllowHTTP bool
	// Transport replaces the network (tests).
	Transport http.RoundTripper
	Now       func() time.Time
}

// New returns a client.
func New(o Options) *Client {
	c := &Client{userAgent: o.UserAgent, now: o.Now, cache: map[string]*entry{}, stats: map[string]*Stats{},
		buckets: map[string]*ratelimit.Bucket{}, limits: map[string]Limits{}, cooldown: map[string]time.Time{}, transport: o.Transport}
	if c.now == nil {
		c.now = time.Now
	}
	c.Configure(o.AllowPrivate, o.AllowHTTP)
	return c
}

// Configure replaces the network rules.
func (c *Client) Configure(allowPrivate []netip.Prefix, allowHTTP bool) {
	p := netpolicy.Policy{AllowPrefixes: allowPrivate}
	if allowHTTP {
		p.AllowHTTP = func(string) bool { return true }
	}
	hc := p.Client(0)
	if c.transport != nil {
		hc = &http.Client{Transport: c.transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	hc.Timeout = 0 // each request has its own deadline
	c.mu.Lock()
	c.policy, c.http = p, hc
	c.mu.Unlock()
}

// SetUserAgent changes how Cirrus identifies itself.
func (c *Client) SetUserAgent(ua string) {
	c.mu.Lock()
	c.userAgent = ua
	c.mu.Unlock()
}

// Check reports whether a provider URL is allowed by the network rules.
func (c *Client) Check(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrBlocked, err)
	}
	c.mu.Lock()
	p := c.policy
	c.mu.Unlock()
	if c.transport != nil {
		return nil
	}
	if err := p.CheckURL(u); err != nil {
		return fmt.Errorf("%w: %v", ErrBlocked, err)
	}
	return nil
}

// Stats returns a copy of a provider's counters.
func (c *Client) Stats(provider string) Stats {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s := c.stats[provider]; s != nil {
		return *s
	}
	return Stats{}
}

func (c *Client) stat(provider string, f func(*Stats)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.stats[provider]
	if s == nil {
		s = &Stats{}
		c.stats[provider] = s
	}
	f(s)
}

// Forget drops a provider's cached responses (after its configuration changed).
func (c *Client) Forget(provider string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	prefix := provider + " "
	for k := range c.cache {
		if strings.HasPrefix(k, prefix) {
			delete(c.cache, k)
		}
	}
	delete(c.buckets, provider)
	delete(c.cooldown, provider)
}

// maxQueue is the longest a request waits for Cirrus's own rate limit
// before it fails as rate limited.
const maxQueue = 5 * time.Second

// allow takes a request slot. cooled reports a provider-imposed cooldown
// (after a 429), which is never waited out.
func (c *Client) allow(provider string, l Limits) (wait time.Duration, ok, cooled bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if until, found := c.cooldown[provider]; found {
		if wait := until.Sub(c.now()); wait > 0 {
			return wait, false, true
		}
		delete(c.cooldown, provider)
	}
	if l.PerSecond <= 0 {
		return 0, true, false
	}
	b := c.buckets[provider]
	if b == nil || c.limits[provider] != l {
		burst := l.Burst
		if burst < 1 {
			burst = 1
		}
		b = ratelimit.NewBucket(l.PerSecond, burst)
		c.buckets[provider], c.limits[provider] = b, l
	}
	ok, retry := b.Allow(provider)
	return retry, ok, false
}

// Cool makes a provider wait (after a 429 or repeated failures).
func (c *Client) Cool(provider string, d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	until := c.now().Add(d)
	if until.After(c.cooldown[provider]) {
		c.cooldown[provider] = until
	}
	if s := c.stats[provider]; s != nil {
		s.CooldownUntil = until
	}
}

// Get fetches a URL, from the cache when it is still fresh.
func (c *Client) Get(ctx context.Context, r Request) (*Response, error) {
	key := r.Provider + " " + r.URL
	if !r.Fresh {
		if resp := c.cached(key); resp != nil {
			c.stat(r.Provider, func(s *Stats) { s.CacheHits++ })
			return resp, nil
		}
	}
	v, err, _ := c.group.Do(key, func() (any, error) { return c.fetch(ctx, key, r) })
	if err != nil {
		return nil, err
	}
	resp := *v.(*Response)
	return &resp, nil
}

func (c *Client) cached(key string) *Response {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.cache[key]
	if e == nil || !c.now().Before(e.expires) {
		return nil
	}
	return &Response{Status: e.status, Header: e.header, Body: e.body, Fetched: e.fetched, FromCache: true}
}

func (c *Client) fetch(ctx context.Context, key string, r Request) (*Response, error) {
	if err := c.Check(r.URL); err != nil {
		return nil, &Error{Kind: ErrBlocked, Msg: err.Error()}
	}
	deadline := c.now().Add(maxQueue)
	for {
		wait, ok, cooled := c.allow(r.Provider, r.Limits)
		if ok {
			break
		}
		if cooled || c.now().Add(wait).After(deadline) {
			c.stat(r.Provider, func(s *Stats) { s.RateLimited++ })
			msg := "Cirrus's own limit for this provider; retry in " + wait.Round(time.Second).String()
			if cooled {
				msg = "the provider asked Cirrus to wait; retry in " + wait.Round(time.Second).String()
			}
			return nil, &Error{Kind: ErrRateLimited, RetryAfter: wait, Msg: msg}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	// The request outlives a caller that gives up, so other waiters get it.
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, r.URL, nil)
	if err != nil {
		return nil, &Error{Kind: ErrBadResponse, Msg: "bad request URL"}
	}
	for k, vs := range r.Header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	c.mu.Lock()
	ua, hc := c.userAgent, c.http
	prev := c.cache[key]
	c.mu.Unlock()
	req.Header.Set("User-Agent", ua)
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "application/json")
	}
	if prev != nil {
		if prev.etag != "" {
			req.Header.Set("If-None-Match", prev.etag)
		}
		if prev.modified != "" {
			req.Header.Set("If-Modified-Since", prev.modified)
		}
	}
	start := c.now()
	res, err := hc.Do(req)
	dur := c.now().Sub(start)
	c.stat(r.Provider, func(s *Stats) { s.Requests++; s.LastRequestAt = start })
	if err != nil {
		c.stat(r.Provider, func(s *Stats) { s.Errors++; s.LastStatus = 0 })
		kind := ErrUnavailable
		if errors.Is(err, netpolicy.ErrBlockedAddress) || errors.Is(err, netpolicy.ErrScheme) {
			kind = ErrBlocked
		}
		return nil, &Error{Kind: kind, Msg: scrub(err.Error(), r.URL)}
	}
	defer func() { _ = res.Body.Close() }()
	c.stat(r.Provider, func(s *Stats) { s.LastStatus = res.StatusCode })
	body, err := readBody(res, r.MaxBody)
	if err != nil {
		c.stat(r.Provider, func(s *Stats) { s.Errors++ })
		return nil, &Error{Kind: ErrUnavailable, Status: res.StatusCode, Msg: scrub(err.Error(), r.URL)}
	}
	now := c.now()
	switch {
	case res.StatusCode == http.StatusNotModified && prev != nil:
		c.stat(r.Provider, func(s *Stats) { s.NotModified++ })
		exp := expiry(res.Header, now, r.Limits.MinTTL)
		c.mu.Lock()
		prev.expires, prev.fetched = exp, now
		c.mu.Unlock()
		return &Response{Status: prev.status, Header: prev.header, Body: prev.body, Fetched: now, Revalidated: true, Duration: dur}, nil
	case res.StatusCode >= 200 && res.StatusCode < 300:
		e := &entry{body: body, header: res.Header.Clone(), status: res.StatusCode, fetched: now,
			expires: expiry(res.Header, now, r.Limits.MinTTL), etag: res.Header.Get("ETag"), modified: res.Header.Get("Last-Modified")}
		c.mu.Lock()
		c.cache[key] = e
		c.mu.Unlock()
		return &Response{Status: res.StatusCode, Header: e.header, Body: body, Fetched: now, Duration: dur}, nil
	}
	c.stat(r.Provider, func(s *Stats) { s.Errors++ })
	msg := snippet(body)
	switch res.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, &Error{Kind: ErrAuth, Status: res.StatusCode, Msg: msg}
	case http.StatusNotFound:
		return nil, &Error{Kind: ErrNotFound, Status: res.StatusCode, Msg: msg}
	case http.StatusTooManyRequests:
		wait := retryAfter(res.Header, now)
		if wait <= 0 {
			wait = time.Minute
		}
		c.Cool(r.Provider, wait)
		c.stat(r.Provider, func(s *Stats) { s.RateLimited++ })
		return nil, &Error{Kind: ErrRateLimited, Status: res.StatusCode, RetryAfter: wait, Msg: msg}
	case http.StatusBadRequest:
		return nil, &Error{Kind: ErrBadResponse, Status: res.StatusCode, Msg: msg}
	}
	if wait := retryAfter(res.Header, now); wait > 0 {
		c.Cool(r.Provider, wait)
	}
	return nil, &Error{Kind: ErrUnavailable, Status: res.StatusCode, Msg: msg}
}

func readBody(res *http.Response, limit int64) ([]byte, error) {
	if limit <= 0 {
		limit = MaxBody
	}
	limit = min(limit, MaxBodyCeiling)
	var rd io.Reader = res.Body
	if strings.EqualFold(res.Header.Get("Content-Encoding"), "gzip") && !res.Uncompressed {
		gz, err := gzipReader(res.Body)
		if err != nil {
			return nil, err
		}
		rd = gz
	}
	body, err := io.ReadAll(io.LimitReader(rd, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("response larger than %d MiB", limit>>20)
	}
	return body, nil
}

// expiry is when a response stops being fresh: max-age, then Expires,
// never less than minTTL; no-store and no-cache keep it only minTTL.
func expiry(h http.Header, now time.Time, minTTL time.Duration) time.Time {
	exp := now
	cc := strings.ToLower(h.Get("Cache-Control"))
	switch {
	case strings.Contains(cc, "no-store"), strings.Contains(cc, "no-cache"):
	case strings.Contains(cc, "max-age="):
		for part := range strings.SplitSeq(cc, ",") {
			part = strings.TrimSpace(part)
			if v, ok := strings.CutPrefix(part, "max-age="); ok {
				if n, err := strconv.Atoi(v); err == nil && n > 0 {
					age, _ := strconv.Atoi(h.Get("Age"))
					exp = now.Add(time.Duration(n-age) * time.Second)
				}
			}
		}
	default:
		if t, err := http.ParseTime(h.Get("Expires")); err == nil {
			// Correct for a skewed provider clock with its Date header.
			if d, err := http.ParseTime(h.Get("Date")); err == nil {
				t = now.Add(t.Sub(d))
			}
			exp = t
		}
	}
	if min := now.Add(minTTL); exp.Before(min) {
		exp = min
	}
	return exp
}

func retryAfter(h http.Header, now time.Time) time.Duration {
	v := h.Get("Retry-After")
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(v); err == nil {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return t.Sub(now)
	}
	return 0
}

// scrub removes the URL's query (which may carry an API key) from a message.
func scrub(msg, raw string) string {
	if u, err := url.Parse(raw); err == nil && u.RawQuery != "" {
		msg = strings.ReplaceAll(msg, u.RawQuery, "…")
		msg = strings.ReplaceAll(msg, url.QueryEscape(u.RawQuery), "…")
	}
	return msg
}

func snippet(body []byte) string {
	s := string(bytes.TrimSpace(body))
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return strings.ToValidUTF8(s, "")
}
