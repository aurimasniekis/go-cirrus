package app_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aurimasniekis/go-x/auth/password"
	gxconfig "github.com/aurimasniekis/go-x/config"

	"github.com/aurimasniekis/go-cirrus/internal/app"
	"github.com/aurimasniekis/go-cirrus/internal/config"
	"github.com/aurimasniekis/go-cirrus/internal/provider/providertest"
)

const (
	origin   = "http://cirrus.test"
	adminPw  = "correct horse battery staple"
	recorded = 1797841800 // the fixtures' "now" (2026-12-21)
)

// shift moves the fixtures' dates and unix times forward by whole days, so
// recorded forecasts and warnings are current whenever the test runs.
type shift struct {
	days int
	// now is the fixtures' clock: the recorded instant moved by days, so the
	// time of day never depends on when the test runs.
	now time.Time
}

var (
	isoDate  = regexp.MustCompile(`\b(20\d\d)-(\d\d)-(\d\d)\b`)
	unixTime = regexp.MustCompile(`\b1[78]\d{8}\b`)
)

// newShift aligns the fixtures to the wall-clock instant wall.
func newShift(wall time.Time) shift {
	d := max(int(wall.Sub(time.Unix(recorded, 0)).Hours()/24), 0)
	return shift{days: d, now: time.Unix(recorded, 0).UTC().AddDate(0, 0, d)}
}

func (s shift) apply(body string) string {
	if s.days == 0 {
		return body
	}
	body = isoDate.ReplaceAllStringFunc(body, func(m string) string {
		t, err := time.Parse(time.DateOnly, m)
		if err != nil {
			return m
		}
		return t.AddDate(0, 0, s.days).Format(time.DateOnly)
	})
	return unixTime.ReplaceAllStringFunc(body, func(m string) string {
		n, _ := strconv.ParseInt(m, 10, 64)
		return strconv.FormatInt(n+int64(s.days)*86400, 10)
	})
}

func fixture(t *testing.T, adapter, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "provider", adapter, "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const geocoding = `{"results":[{"id":593116,"name":"Vilnius","latitude":54.68916,"longitude":25.2798,"elevation":112.0,
"feature_code":"PPLC","country_code":"LT","timezone":"Europe/Vilnius","population":542366,"country":"Lithuania","admin1":"Vilnius"}]}`

// providers answers every provider from recorded responses; down makes
// Open-Meteo fail.
type providers struct {
	t     *testing.T
	shift shift
	mu    sync.Mutex
	down  bool
	calls map[string]int
}

func (p *providers) handler(r *http.Request) (int, string) {
	p.mu.Lock()
	p.calls[r.URL.Host]++
	down := p.down
	p.mu.Unlock()
	if ua := r.Header.Get("User-Agent"); !strings.HasPrefix(ua, "cirrus/") {
		p.t.Errorf("User-Agent %q", ua)
	}
	path := r.URL.Path
	switch {
	case r.URL.Host == "geocoding-api.open-meteo.com":
		return 200, geocoding
	case r.URL.Host == "api.open-meteo.com":
		if down {
			return 503, `{"error":true,"reason":"down"}`
		}
		return 200, p.shift.apply(fixture(p.t, "openmeteo", "forecast.json"))
	case strings.HasSuffix(path, "/stations"):
		return 200, fixture(p.t, "meteolt", "stations.json")
	case strings.HasSuffix(path, "/places"):
		return 200, fixture(p.t, "meteolt", "places.json")
	case strings.HasSuffix(path, "/forecasts/long-term"):
		return 200, p.shift.apply(fixture(p.t, "meteolt", "forecast-long-term-vilnius.json"))
	case strings.Contains(path, "/observations/"):
		return 200, p.shift.apply(fixture(p.t, "meteolt", "observations-latest-vilniaus-ams.json"))
	case strings.HasPrefix(path, "/api/v1/warnings/feeds-lithuania"):
		return 200, p.shift.apply(fixture(p.t, "meteoalarm", "feeds-lithuania.json"))
	case strings.HasPrefix(path, "/api/v1/warnings/"):
		return 200, `{"warnings":[]}`
	}
	return 404, `{}`
}

type server struct {
	t    *testing.T
	a    *app.App
	srv  *httptest.Server
	c    *http.Client
	csrf string
}

func open(t *testing.T, dir string, p *providers) *server {
	t.Helper()
	cfg := config.Config{
		HTTP:      config.HTTP{Listen: "127.0.0.1:0", ExternalURL: origin},
		Data:      config.Data{Dir: dir},
		Bootstrap: config.Bootstrap{Username: "admin", Password: gxconfig.NewSecret(adminPw)},
	}
	a, err := app.New(context.Background(), cfg, app.Options{
		PasswordParams: &password.Params{Memory: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 16},
		Transport:      providertest.Transport(p.handler),
	})
	if err != nil {
		t.Fatal(err)
	}
	a.View.SetClock(func() time.Time { return p.shift.now })
	a.Alerts.SetClock(func() time.Time { return p.shift.now })
	a.Rules.SetClock(func() time.Time { return p.shift.now })
	srv := httptest.NewServer(a.Handler())
	jar, _ := cookiejar.New(nil)
	s := &server{t: t, a: a, srv: srv, c: &http.Client{Jar: jar}}
	t.Cleanup(s.close)
	return s
}

func (s *server) close() {
	if s.srv != nil {
		s.srv.Close()
		_ = s.a.Close()
		s.srv = nil
	}
}

// call sends JSON and decodes the answer into out, failing unless the
// status is want.
func (s *server) call(method, path string, body any, want int, out any) {
	s.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, s.srv.URL+path, rd)
	req.Header.Set("Origin", origin)
	req.Header.Set("Content-Type", "application/json")
	if s.csrf != "" && method != "GET" {
		req.Header.Set("X-CSRF-Token", s.csrf)
	}
	res, err := s.c.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != want {
		s.t.Fatalf("%s %s: %d, want %d: %s", method, path, res.StatusCode, want, b)
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			s.t.Fatalf("%s %s: %v: %s", method, path, err, b)
		}
	}
}

func (s *server) login() {
	s.t.Helper()
	s.call("POST", "/api/v1/auth/login", map[string]string{"username": "admin", "password": adminPw}, 200, nil)
	var me struct {
		CSRF string `json:"csrf_token"`
	}
	s.call("GET", "/api/v1/auth/me", nil, 200, &me)
	s.csrf = me.CSRF
}

// collect runs every collection job now, twice: the first round loads
// station lists that the second binds to.
func (s *server) collect() {
	s.t.Helper()
	ctx := context.Background()
	for range 2 {
		if err := s.a.Collector.Plan(ctx); err != nil {
			s.t.Fatal(err)
		}
		if _, err := s.a.Store.Write().ExecContext(ctx, `UPDATE collection_jobs SET next_run_at = 0`); err != nil {
			s.t.Fatal(err)
		}
		if err := s.a.Collector.RunDue(ctx); err != nil {
			s.t.Fatal(err)
		}
	}
}

type obj = map[string]any

// mcp is a minimal MCP client over streamable HTTP.
type mcp struct {
	s       *server
	token   string
	session string
	id      int
}

func (m *mcp) rpc(method string, params any) obj {
	m.s.t.Helper()
	m.id++
	msg := obj{"jsonrpc": "2.0", "id": m.id, "method": method, "params": params}
	b, _ := json.Marshal(msg)
	req, _ := http.NewRequest("POST", m.s.srv.URL+"/mcp", bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+m.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if m.session != "" {
		req.Header.Set("Mcp-Session-Id", m.session)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		m.s.t.Fatal(err)
	}
	defer res.Body.Close()
	if id := res.Header.Get("Mcp-Session-Id"); id != "" {
		m.session = id
	}
	if res.StatusCode != 200 {
		body, _ := io.ReadAll(res.Body)
		m.s.t.Fatalf("mcp %s: %d %s", method, res.StatusCode, body)
	}
	var out obj
	if strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		sc := bufio.NewScanner(res.Body)
		sc.Buffer(make([]byte, 1<<20), 8<<20)
		for sc.Scan() {
			if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				if err := json.Unmarshal([]byte(data), &out); err == nil && out["id"] != nil {
					break
				}
			}
		}
	} else if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		m.s.t.Fatal(err)
	}
	if e, ok := out["error"]; ok {
		m.s.t.Fatalf("mcp %s: %v", method, e)
	}
	r, _ := out["result"].(obj)
	return r
}

func (m *mcp) notify(method string) {
	b, _ := json.Marshal(obj{"jsonrpc": "2.0", "method": method})
	req, _ := http.NewRequest("POST", m.s.srv.URL+"/mcp", bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+m.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Mcp-Session-Id", m.session)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		m.s.t.Fatal(err)
	}
	_ = res.Body.Close()
}

// tool calls a tool and returns its structured result, or the text of an
// error result with isError.
func (m *mcp) tool(name string, args obj) (obj, string) {
	m.s.t.Helper()
	r := m.rpc("tools/call", obj{"name": name, "arguments": args})
	if os.Getenv("DUMP") != "" {
		b, _ := json.Marshal(r)
		m.s.t.Logf("%s: %.600s", name, b)
	}
	if r["isError"] == true {
		content, _ := r["content"].([]any)
		var text []string
		for _, c := range content {
			if c, ok := c.(obj); ok {
				text = append(text, fmt.Sprint(c["text"]))
			}
		}
		return nil, strings.Join(text, "\n")
	}
	if sc, ok := r["structuredContent"].(obj); ok {
		return sc, ""
	}
	content, _ := r["content"].([]any)
	if len(content) > 0 {
		var out obj
		if c, ok := content[0].(obj); ok && json.Unmarshal([]byte(fmt.Sprint(c["text"])), &out) == nil {
			return out, ""
		}
	}
	m.s.t.Fatalf("tool %s: no result: %v", name, r)
	return nil, ""
}

// TestScenarios walks the definition of done end to end against recorded
// provider responses: first location (A), several providers (B), MCP
// access (C), history and export (D), a warning (G), an outage (I) and a
// restart that keeps the data.
func TestScenarios(t *testing.T) { scenarios(t, time.Now()) }

// TestScenariosAtTimes runs the scenarios as if the wall clock were at
// different times of day and across date boundaries; the fixtures' clock is
// fixed, so every run must pass. The providers' own clock (the real one)
// stays put, so the simulated dates stay within a day of it.
func TestScenariosAtTimes(t *testing.T) {
	for _, wall := range []string{
		"2026-12-21T00:00:01Z", "2026-12-21T14:30:00Z", "2026-12-21T23:59:59Z", "2026-12-22T00:00:01Z",
	} {
		t.Run(wall, func(t *testing.T) {
			w, err := time.Parse(time.RFC3339, wall)
			if err != nil {
				t.Fatal(err)
			}
			scenarios(t, w)
		})
	}
}

func scenarios(t *testing.T, wall time.Time) {
	dir := t.TempDir()
	p := &providers{t: t, shift: newShift(wall), calls: map[string]int{}}
	s := open(t, dir, p)

	// A.1: sign in.
	s.call("GET", "/api/v1/locations", nil, 401, nil)
	s.login()

	// A new installation has the providers that need no key or terms;
	// MET Norway's terms must be accepted by a person first.
	var provs struct{ Items []obj }
	s.call("GET", "/api/v1/providers", nil, 200, &provs)
	types := map[string]bool{}
	for _, it := range provs.Items {
		types[it["type"].(string)] = true
	}
	if !types["open_meteo"] || !types["meteo_lt"] || !types["meteoalarm"] || types["met_norway"] {
		t.Fatalf("seeded providers: %v", types)
	}

	// A.2: search; A.3: create home.
	var places struct{ Items []obj }
	s.call("GET", "/api/v1/places?q=Vilnius", nil, 200, &places)
	if len(places.Items) == 0 || places.Items[0]["name"] != "Vilnius" {
		t.Fatalf("places: %v", places.Items)
	}
	pl := places.Items[0]
	var home obj
	s.call("POST", "/api/v1/locations", obj{"name": "Home", "slug": "home", "latitude": pl["latitude"], "longitude": pl["longitude"],
		"timezone": pl["timezone"], "country": "LT"}, 201, &home)
	if home["slug"] != "home" {
		t.Fatalf("location: %v", home)
	}

	// A.5: collect. A.4: Meteo.lt's nearest station is chosen.
	s.collect()
	s.call("GET", "/api/v1/locations/home", nil, 200, &home)
	if !strings.Contains(fmt.Sprint(home["bindings"]), "vilniaus-ams") {
		t.Errorf("bindings: %v", home["bindings"])
	}

	// A.6: current conditions, each value with its source (B.7).
	var cur obj
	s.call("GET", "/api/v1/locations/home/current", nil, 200, &cur)
	vals, _ := cur["values"].(obj)
	temp, _ := vals["temperature"].(obj)
	if temp == nil || temp["provider"] == nil {
		t.Fatalf("current: %v", cur)
	}
	// A.7, A.8: hourly and daily forecast.
	var fc obj
	s.call("GET", "/api/v1/locations/home/forecast", nil, 200, &fc)
	hourly, _ := fc["hourly"].([]any)
	daily, _ := fc["daily"].([]any)
	if len(hourly) == 0 || len(daily) == 0 {
		t.Fatalf("forecast: %d hours, %d days", len(hourly), len(daily))
	}
	// B.6: forecasts side by side, one per provider.
	var cmp obj
	s.call("GET", "/api/v1/locations/home/compare", nil, 200, &cmp)
	if b, _ := json.Marshal(cmp); !bytes.Contains(b, []byte("open-meteo")) || !bytes.Contains(b, []byte("meteo-lt")) {
		t.Errorf("compare lacks a provider: %.400s", b)
	}

	// G: warnings of Lithuania are stored, matched to home and published.
	var warns struct{ Items []obj }
	s.call("GET", "/api/v1/alerts", nil, 200, &warns)
	if len(warns.Items) == 0 {
		t.Error("no warnings stored")
	}
	var events struct{ Items []obj }
	s.call("GET", "/api/v1/publishing/events", nil, 200, &events)
	for _, e := range events.Items {
		if typ := fmt.Sprint(e["type"]); !strings.HasPrefix(typ, "cirrus.alert.") && !strings.HasPrefix(typ, "cirrus.weather.") &&
			!strings.HasPrefix(typ, "cirrus.provider.") {
			t.Errorf("unexpected event %v", e["type"])
		}
	}

	// D.7: export history; missing values are empty cells.
	req, _ := http.NewRequest("GET", s.srv.URL+"/api/v1/locations/home/export?format=csv&resolution=hourly", nil)
	res, err := s.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	csv, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != 200 || !bytes.HasPrefix(csv, []byte("time")) || !bytes.Contains(csv, []byte("# ")) {
		t.Errorf("export: %d %.300s", res.StatusCode, csv)
	}

	// C: a scoped MCP client sees home and nothing else.
	var other obj
	s.call("POST", "/api/v1/locations", obj{"name": "Cabin", "slug": "cabin", "latitude": 55.0, "longitude": 24.0, "timezone": "Europe/Vilnius",
		"collect": false}, 201, &other)
	var created struct {
		Client obj    `json:"client"`
		Token  string `json:"token"`
	}
	s.call("POST", "/api/v1/mcp-clients", obj{"name": "Claude", "locations": []string{"home"}, "coordinates": "hidden"}, 201, &created)
	m := &mcp{s: s, token: created.Token}
	m.rpc("initialize", obj{"protocolVersion": "2025-06-18", "capabilities": obj{}, "clientInfo": obj{"name": "test", "version": "1"}})
	m.notify("notifications/initialized")
	tools := m.rpc("tools/list", obj{})
	list, _ := tools["tools"].([]any)
	if len(list) < 15 {
		t.Fatalf("tools: %d", len(list))
	}
	// Arguments are flat: {"location": "home"}, not {"body": {...}}.
	for _, it := range list {
		tl, _ := it.(obj)
		if tl["name"] == "get_current_weather" {
			props, _ := tl["inputSchema"].(obj)["properties"].(obj)
			if props["location"] == nil || props["body"] != nil {
				t.Errorf("get_current_weather arguments: %v", props)
			}
		}
	}
	locs, _ := m.tool("list_locations", obj{})
	if b, _ := json.Marshal(locs); bytes.Contains(b, []byte("cabin")) || !bytes.Contains(b, []byte("home")) || bytes.Contains(b, []byte("latitude\":54")) {
		t.Errorf("list_locations: %s", b)
	}
	now, _ := m.tool("get_current_weather", obj{"location": "home"})
	if b, _ := json.Marshal(now); !bytes.Contains(b, []byte("temperature")) || !bytes.Contains(b, []byte("freshness")) {
		t.Errorf("get_current_weather: %.400s", b)
	}
	if _, msg := m.tool("get_current_weather", obj{"location": "cabin"}); msg == "" {
		t.Error("the client reads a location it was not granted")
	}
	if _, msg := m.tool("get_current_weather", obj{"latitude": 59.9, "longitude": 10.7}); msg == "" {
		t.Error("the client asks about arbitrary coordinates without permission")
	}
	// The client's token reaches no management API.
	mreq, _ := http.NewRequest("GET", s.srv.URL+"/api/v1/locations", nil)
	mreq.Header.Set("Authorization", "Bearer "+created.Token)
	if mres, err := http.DefaultClient.Do(mreq); err != nil || mres.StatusCode != 401 {
		t.Errorf("an MCP token on the management API: %v %v", mres.StatusCode, err)
	} else {
		_ = mres.Body.Close()
	}

	// I: Open-Meteo goes down; the data collected stays, marked by source.
	p.mu.Lock()
	p.down = true
	p.mu.Unlock()
	s.collect()
	var jobs struct{ Items []obj }
	s.call("GET", "/api/v1/jobs?location=home", nil, 200, &jobs)
	failed := false
	for _, j := range jobs.Items {
		if j["provider"] == "open-meteo" && j["last_outcome"] == "error" {
			failed = true
		}
	}
	if !failed {
		t.Error("the outage was not recorded")
	}
	s.call("GET", "/api/v1/locations/home/forecast", nil, 200, &fc)
	if hourly, _ := fc["hourly"].([]any); len(hourly) == 0 {
		t.Error("the forecast collected before the outage is gone")
	}

	// A.10: a restart keeps everything.
	s.close()
	s = open(t, dir, p)
	s.login()
	s.call("GET", "/api/v1/locations/home/current", nil, 200, &cur)
	if vals, _ := cur["values"].(obj); len(vals) == 0 {
		t.Error("current conditions lost on restart")
	}
}
