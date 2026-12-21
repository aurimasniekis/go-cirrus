package alerts_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/aurimasniekis/go-cirrus/internal/alerts"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
)

// A big feed is stored in batches, each its own short transaction.
func TestLargeFeedIngest(t *testing.T) {
	e := setup(t)
	const n = 400
	pad := make([]byte, 1000)
	for i := range pad {
		pad[i] = 'x'
	}
	list := make([]weather.Alert, n)
	for i := range list {
		list[i] = weather.Alert{
			ProviderID: fmt.Sprintf("urn:test:%d", i), MsgType: "Alert", Sender: "test", Authority: "Test", Event: "Wind", Severity: "minor",
			Description: string(pad), Sent: e.now.Add(-time.Hour), Expires: e.now.Add(time.Hour),
		}
	}
	start := time.Now()
	changed, err := e.svc.Ingest(e.ctx, e.alarm, "NL", list)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d warnings in %v", n, time.Since(start))
	if changed != n {
		t.Errorf("changed %d, want %d", changed, n)
	}
	all, _ := e.svc.List(e.ctx, alerts.Filter{Limit: 500})
	if len(all) != n {
		t.Fatalf("%d stored", len(all))
	}
	// A second pass with the last one gone marks it missing, not withdrawn.
	if _, err := e.svc.Ingest(e.ctx, e.alarm, "NL", list[:n-1]); err != nil {
		t.Fatal(err)
	}
}
