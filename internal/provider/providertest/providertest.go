// Package providertest helps test provider adapters without the network.
package providertest

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aurimasniekis/go-cirrus/internal/fetch"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
)

// Handler answers a request with a status and a body.
type Handler func(*http.Request) (int, string)

// Transport serves requests with h.
type Transport Handler

// RoundTrip implements http.RoundTripper.
func (f Transport) RoundTrip(r *http.Request) (*http.Response, error) {
	code, body := f(r)
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r,
		ContentLength: int64(len(body))}, nil
}

// Open opens an adapter's client whose requests h answers.
func Open(t testing.TB, a provider.Adapter, cfg provider.Config, apiKey string, h Handler) provider.Client {
	t.Helper()
	fc := fetch.New(fetch.Options{UserAgent: "cirrus-test", Transport: Transport(h)})
	c, err := a.Open(provider.Deps{ID: "test", Fetch: fc, Info: a.Info(), Config: cfg, APIKey: apiKey})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// Fixture reads testdata/name.
func Fixture(t testing.TB, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Live opens a client on the real network, or skips unless CIRRUS_LIVE is set.
func Live(t testing.TB, a provider.Adapter, cfg provider.Config) provider.Client {
	t.Helper()
	if os.Getenv("CIRRUS_LIVE") == "" {
		t.Skip("set CIRRUS_LIVE=1 to call the real provider")
	}
	fc := fetch.New(fetch.Options{UserAgent: "cirrus-test/0.1 (+https://github.com/aurimasniekis/go-cirrus)"})
	c, err := a.Open(provider.Deps{ID: "live", Fetch: fc, Info: a.Info(), Config: cfg})
	if err != nil {
		t.Fatal(err)
	}
	return c
}
