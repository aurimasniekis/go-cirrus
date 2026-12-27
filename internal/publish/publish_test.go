package publish_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aurimasniekis/go-x/audit"
	"github.com/aurimasniekis/go-x/outbox"
	"github.com/aurimasniekis/go-x/sqlitedb"

	"github.com/aurimasniekis/go-cirrus/internal/alerts"
	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/fetch"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/provider/builtin"
	"github.com/aurimasniekis/go-cirrus/internal/provider/providertest"
	"github.com/aurimasniekis/go-cirrus/internal/publish"
	"github.com/aurimasniekis/go-cirrus/internal/settings"
	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/storetest"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
	"github.com/aurimasniekis/go-cirrus/internal/wxview"
)

type env struct {
	ctx     context.Context
	st      *store.Store
	cat     *catalog.Catalog
	pub     *publish.Publisher
	hooks   *publish.Webhooks
	vilnius catalog.Location
	kaunas  catalog.Location
	now     time.Time
}

func setup(t *testing.T) *env {
	st := storetest.Open(t)
	feed, err := os.ReadFile("../provider/meteoalarm/testdata/feeds-lithuania.json")
	if err != nil {
		t.Fatal(err)
	}
	fc := fetch.New(fetch.Options{Transport: providertest.Transport(func(*http.Request) (int, string) { return 200, string(feed) })})
	e := &env{ctx: store.Unconfirmed(store.WithActor(context.Background(), audit.Actor{Kind: audit.KindUser, ID: "u", Name: "u"})), st: st,
		now: time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)}
	e.cat = catalog.New(st, builtin.Registry(), fc, slog.New(slog.DiscardHandler))
	e.pub = publish.NewPublisher(st, slog.New(slog.DiscardHandler))
	e.pub.Now = func() time.Time { return e.now }
	e.hooks = publish.NewWebhooks(st, e.pub)
	ps := settings.Default[settings.Pulse]()
	ps.Enabled, ps.Credentials = true, storetest.PulseCreds(t)
	if _, err := settings.Put(e.ctx, st, ps, nil); err != nil {
		t.Fatal(err)
	}
	e.vilnius, _ = e.cat.CreateLocation(e.ctx, catalog.LocationInput{Name: "Vilnius", Latitude: 54.6872, Longitude: 25.2797, Timezone: "Europe/Vilnius"})
	e.kaunas, err = e.cat.CreateLocation(e.ctx, catalog.LocationInput{Name: "Kaunas", Latitude: 54.8985, Longitude: 23.9036, Timezone: "Europe/Vilnius",
		Privacy: catalog.PrivacyPrivate})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

type outboxRow struct{ subject, typ, payload string }

func (e *env) outbox(t *testing.T) []outboxRow {
	rows, err := e.st.Read().QueryContext(e.ctx, `SELECT subject, type, payload FROM event_outbox ORDER BY rowid`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []outboxRow
	for rows.Next() {
		var r outboxRow
		if err := rows.Scan(&r.subject, &r.typ, &r.payload); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func TestAlertsToPulseAndWebhooks(t *testing.T) {
	e := setup(t)
	// A webhook for Kaunas only, warnings only.
	if _, _, err := e.hooks.Create(e.ctx, publish.WebhookInput{Name: "Kaunas", URL: "https://hooks.example.com/k", Enabled: true,
		Locations: []string{"kaunas"}, EventTypes: []string{"alert.*"}}); err != nil {
		t.Fatal(err)
	}
	// A webhook for everything.
	if _, _, err := e.hooks.Create(e.ctx, publish.WebhookInput{Name: "All", URL: "https://hooks.example.com/a", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	svc := alerts.New(e.st, e.cat)
	svc.SetClock(func() time.Time { return e.now })
	svc.Changed = e.pub.AlertChanged
	alarm, _ := e.cat.CreateProvider(e.ctx, catalog.ProviderInput{Type: "meteoalarm"})
	cl, _ := e.cat.Client(e.ctx, alarm)
	list, err := cl.(provider.AlertReader).Alerts(e.ctx, "LT")
	if err != nil {
		t.Fatal(err)
	}
	// The feed as it was on 17 December at noon (local), when fog warnings
	// were in force for Vilnius (LT010) and Kaunas (LT004) counties.
	// Warnings already over when first read publish nothing.
	e.now = time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	list = slices.DeleteFunc(list, func(a weather.Alert) bool { return a.Sent.After(e.now) })
	if _, err := svc.Ingest(e.ctx, alarm, "LT", list); err != nil {
		t.Fatal(err)
	}
	msgs := e.outbox(t)
	if len(msgs) == 0 {
		log, _ := e.pub.List(e.ctx, "", 0)
		inForce, _ := svc.List(e.ctx, alerts.Filter{InForce: true, LocationIDs: []string{e.vilnius.ID}})
		t.Fatalf("no warning published; log %+v; in force at Vilnius %d", log, len(inForce))
	}
	perLoc := map[string]int{}
	for _, m := range msgs {
		// The feed holds updates and all-clears of earlier warnings too, so
		// some end within the same ingest.
		action := strings.Split(m.subject, ".")[3]
		if m.typ != "cirrus.alert."+action+".v1" || (action != "issued" && action != "ended" && action != "updated") {
			t.Errorf("unexpected %s %s", m.typ, m.subject)
		}
		var d publish.AlertData
		if err := json.Unmarshal([]byte(m.payload), &d); err != nil {
			t.Fatal(err)
		}
		if d.Notice == "" || d.Authority == "" || d.Attribution == "" {
			t.Errorf("published warning lacks attribution: %+v", d)
		}
		if d.Location.Slug == "kaunas" && d.Location.Latitude != nil {
			t.Error("a private location's coordinates were published")
		}
		if d.Location.Slug == "vilnius" && d.Location.Latitude == nil {
			t.Error("an exact location lost its coordinates")
		}
		perLoc[d.Location.Slug]++
	}
	if perLoc["vilnius"] == 0 || perLoc["kaunas"] == 0 {
		t.Fatalf("per location %v", perLoc)
	}
	var kaunasHook, allHook int
	_ = e.st.Read().QueryRowContext(e.ctx, `SELECT
		(SELECT COUNT(*) FROM webhook_deliveries d JOIN webhooks h ON h.id = d.webhook_id WHERE h.slug = 'kaunas'),
		(SELECT COUNT(*) FROM webhook_deliveries d JOIN webhooks h ON h.id = d.webhook_id WHERE h.slug = 'all')`).Scan(&kaunasHook, &allHook)
	if kaunasHook != perLoc["kaunas"] || allHook != len(msgs) {
		t.Fatalf("deliveries kaunas %d (want %d), all %d (want %d)", kaunasHook, perLoc["kaunas"], allHook, len(msgs))
	}
	log, _ := e.pub.List(e.ctx, e.vilnius.ID, 0)
	if len(log) != perLoc["vilnius"] || log[0].Pulse != "queued" || log[0].Webhooks != 1 {
		t.Fatalf("log %+v", log)
	}
	// Turning warning events off keeps them from Pulse, not from webhooks.
	ps, _ := settings.Get[settings.Pulse](e.ctx, e.st.Read())
	ps.AlertEvents = false
	_, _ = settings.Put(e.ctx, e.st, ps, nil)
	any1, _ := svc.List(e.ctx, alerts.Filter{Limit: 1})
	if err := e.st.Tx(e.ctx, "test", func(tx *sqlitedb.Tx) error {
		return e.pub.AlertChanged(e.ctx, tx, alerts.Change{Alert: any1[0], From: alerts.Active, To: alerts.Expired, Locations: []catalog.Location{e.vilnius}})
	}); err != nil {
		t.Fatal(err)
	}
	if n := len(e.outbox(t)); n != len(msgs) {
		t.Fatalf("outbox grew to %d with warning events off", n)
	}
	log, _ = e.pub.List(e.ctx, "", 1)
	if !strings.Contains(log[0].Type, "alert.ended") || log[0].Pulse != "skipped" || log[0].Webhooks == 0 {
		t.Fatalf("after sweep %+v", log[0])
	}
}

func TestCurrentChanges(t *testing.T) {
	e := setup(t)
	cur := func(c weather.Condition, rain *float64) wxview.Current {
		x := wxview.Current{Freshness: weather.Fresh, Condition: c, Values: map[weather.Metric]wxview.MetricValue{}}
		if rain != nil {
			x.Values[weather.Precipitation] = wxview.MetricValue{Value: *rain, Provider: "meteo-lt"}
		}
		return x
	}
	f := func(v float64) *float64 { return &v }
	steps := []struct {
		c     weather.Condition
		rain  *float64
		after time.Duration
		want  []string
	}{
		{weather.ConditionCloudy, nil, 0, nil}, // baseline
		{weather.ConditionRain, f(0.4), 40 * time.Minute, []string{"conditions_changed", "precipitation_started"}},
		{weather.ConditionCloudy, f(0.3), 10 * time.Minute, nil}, // within the hold; still raining by amount
		{weather.ConditionCloudy, f(0), 40 * time.Minute, []string{"conditions_changed", "precipitation_stopped"}},
		{weather.ConditionRain, f(0), 40 * time.Minute, []string{"conditions_changed"}}, // the gauge says dry
	}
	seen := 0
	for i, s := range steps {
		e.now = e.now.Add(s.after)
		if err := e.pub.CurrentChanged(e.ctx, e.vilnius, cur(s.c, s.rain)); err != nil {
			t.Fatal(err)
		}
		msgs := e.outbox(t)
		var got []string
		for _, m := range msgs[seen:] {
			got = append(got, strings.Split(m.subject, ".")[3])
		}
		seen = len(msgs)
		// Events of one transaction share a millisecond: compare as sets.
		slices.Sort(got)
		want := slices.Clone(s.want)
		slices.Sort(want)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("step %d: %v, want %v", i, got, s.want)
		}
	}
}

func TestWebhookDeliverySigned(t *testing.T) {
	e := setup(t)
	var mu sync.Mutex
	var gotSig, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		gotSig, gotBody = r.Header.Get("Cirrus-Signature"), string(b)
		mu.Unlock()
	}))
	defer srv.Close()
	// Loopback is refused unless allowed.
	if _, _, err := e.hooks.Create(e.ctx, publish.WebhookInput{Name: "Local", URL: srv.URL, Enabled: true}); err == nil {
		t.Fatal("a loopback webhook was accepted")
	}
	nw := settings.Default[settings.Network]()
	nw.AllowedNetworks, nw.AllowHTTP = []string{"127.0.0.0/8"}, true
	if _, err := settings.Put(e.ctx, e.st, nw, nil); err != nil {
		t.Fatal(err)
	}
	h, secret, err := e.hooks.Create(e.ctx, publish.WebhookInput{Name: "Local", URL: srv.URL, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	d, err := e.hooks.Test(e.ctx, h.Slug)
	if err != nil || d.Status != "succeeded" {
		t.Fatalf("%+v %v", d, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !publish.Verify(secret, gotSig, []byte(gotBody), time.Now(), time.Minute) {
		t.Fatalf("signature %q does not verify", gotSig)
	}
	if publish.Verify(secret, gotSig, []byte(gotBody+" "), time.Now(), time.Minute) {
		t.Fatal("a changed body verified")
	}
}

// TestAlertsAlreadyOverPublishNothing reads a feed whose warnings ended
// days ago: none was ever seen in force, so nothing ends or updates.
func TestAlertsAlreadyOverPublishNothing(t *testing.T) {
	e := setup(t)
	if _, _, err := e.hooks.Create(e.ctx, publish.WebhookInput{Name: "All", URL: "https://hooks.example.com/a", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	svc := alerts.New(e.st, e.cat)
	e.now = time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	svc.SetClock(func() time.Time { return e.now })
	svc.Changed = e.pub.AlertChanged
	alarm, _ := e.cat.CreateProvider(e.ctx, catalog.ProviderInput{Type: "meteoalarm"})
	cl, _ := e.cat.Client(e.ctx, alarm)
	list, err := cl.(provider.AlertReader).Alerts(e.ctx, "LT")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Ingest(e.ctx, alarm, "LT", list); err != nil {
		t.Fatal(err)
	}
	for _, m := range e.outbox(t) {
		t.Errorf("published %s %s for a warning over before it was read", m.typ, m.subject)
	}
}

// TestPulseReconfiguredRetriesWaitingEvents: events that failed under the
// old settings are tried again at once, not after their backoff; dead ones
// stay dead.
func TestPulseReconfiguredRetriesWaitingEvents(t *testing.T) {
	e := setup(t)
	for _, id := range []string{"pev_waiting", "pev_dead"} {
		if _, err := outbox.Enqueue(e.ctx, e.st.Write(), outbox.Message{ID: id, Subject: "evt.cirrus.test", Type: "cirrus.test.v1", Payload: []byte(`{}`)}); err != nil {
			t.Fatal(err)
		}
	}
	later := time.Now().Add(time.Hour).UnixMilli()
	if _, err := e.st.Write().ExecContext(e.ctx, `UPDATE event_outbox SET attempts = 8, next_attempt_at = ?, dead_at = CASE id WHEN 'pev_dead' THEN 1 END`, later); err != nil {
		t.Fatal(err)
	}
	publish.NewPulse(e.st, slog.New(slog.DiscardHandler)).Reconfigured()
	due := map[string]bool{}
	rows, err := e.st.Read().QueryContext(e.ctx, `SELECT id, next_attempt_at <= ? FROM event_outbox`, time.Now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var ok bool
		if err := rows.Scan(&id, &ok); err != nil {
			t.Fatal(err)
		}
		due[id] = ok
	}
	if !due["pev_waiting"] || due["pev_dead"] {
		t.Fatalf("due after reconfigure: %v", due)
	}
}
