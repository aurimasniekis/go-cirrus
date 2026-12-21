package meteoalarm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/provider/providertest"
)

// The Netherlands feed passed 16 MiB; a feed that size must be read whole.
func TestFeedLargerThanTheDefaultLimit(t *testing.T) {
	var feed struct {
		Warnings []map[string]any `json:"warnings"`
	}
	if err := json.Unmarshal([]byte(providertest.Fixture(t, "feeds-lithuania.json")), &feed); err != nil || len(feed.Warnings) == 0 {
		t.Fatal(err)
	}
	var sb strings.Builder
	sb.WriteString(`{"warnings":[`)
	n := 0
	for ; sb.Len() < 17<<20; n++ {
		w := feed.Warnings[n%len(feed.Warnings)]
		w["alert"].(map[string]any)["identifier"] = fmt.Sprintf("urn:test:%d", n)
		b, _ := json.Marshal(w)
		if n > 0 {
			sb.WriteByte(',')
		}
		sb.Write(b)
	}
	sb.WriteString("]}")
	body := sb.String()
	c := providertest.Open(t, Adapter{}, provider.Config{}, "", func(*http.Request) (int, string) { return 200, body })
	alerts, err := c.(provider.AlertReader).Alerts(context.Background(), "nl")
	if err != nil {
		t.Fatal(err)
	}
	if len(alerts) == 0 || len(alerts) > n {
		t.Fatalf("%d alerts of %d warnings", len(alerts), n)
	}
}

func TestLithuanianFeed(t *testing.T) {
	var path string
	c := providertest.Open(t, Adapter{}, provider.Config{}, "", func(r *http.Request) (int, string) {
		path = r.URL.Path
		return 200, providertest.Fixture(t, "feeds-lithuania.json")
	})
	alerts, err := c.(provider.AlertReader).Alerts(context.Background(), "lt")
	if err != nil {
		t.Fatal(err)
	}
	if path != "/api/v1/warnings/feeds-lithuania" || len(alerts) != 18 {
		t.Fatalf("path %s, %d alerts", path, len(alerts))
	}
	var allClear, withRefs int
	for _, a := range alerts {
		if a.Language != "en-GB" || len(a.Translations) != 1 || a.Translations[0].Language != "lt-LT" {
			t.Fatalf("languages of %s: %s %+v", a.ProviderID, a.Language, a.Translations)
		}
		if a.Sent.IsZero() || a.Expires.IsZero() || a.Severity == "" || a.Level == "" || a.Type == "" {
			t.Errorf("incomplete %+v", a)
		}
		if a.Sender != "LHMS" || !strings.Contains(a.Authority, "Lithuanian Hydrometeorological") {
			t.Errorf("issuer %q %q", a.Sender, a.Authority)
		}
		if len(a.Areas) == 0 || a.Areas[0].Geocodes["EMMA_ID"] == "" {
			t.Errorf("areas %+v", a.Areas)
		}
		if a.MsgType == "AllClear" {
			allClear++
		}
		if len(a.References) > 0 {
			withRefs++
		}
	}
	if allClear == 0 || withRefs == 0 {
		t.Errorf("all-clear %d, with references %d", allClear, withRefs)
	}
}

func TestPolygonsAndLanguage(t *testing.T) {
	c := providertest.Open(t, Adapter{}, provider.Config{Language: "no"}, "", func(*http.Request) (int, string) {
		return 200, providertest.Fixture(t, "feeds-norway.json")
	})
	alerts, err := c.(provider.AlertReader).Alerts(context.Background(), "NO")
	if err != nil || len(alerts) == 0 {
		t.Fatal(err)
	}
	poly := 0
	for _, a := range alerts {
		for _, ar := range a.Areas {
			for _, r := range ar.Polygons {
				if r[0][0] < 55 || r[0][0] > 82 {
					t.Fatalf("latitude %v outside Norway: lat/lon swapped?", r[0][0])
				}
				poly++
			}
		}
	}
	if poly == 0 {
		t.Fatal("no polygons parsed")
	}
}

func TestLocateVilnius(t *testing.T) {
	codes := map[string]bool{}
	for _, r := range Locate(54.6872, 25.2797) {
		codes[r.Code] = true
	}
	if !codes["LT010"] || !codes["LT013"] {
		t.Fatalf("Vilnius in %v, want LT010 and LT013", codes)
	}
	if got := Locate(0, 0); len(got) != 0 {
		t.Fatalf("the Gulf of Guinea is in %v", got)
	}
	regs, _ := (&Client{}).Regions(context.Background(), "LT")
	if len(regs) != 71 || GeocodesSource() == "" {
		t.Fatalf("%d Lithuanian areas, source %q", len(regs), GeocodesSource())
	}
}

func TestLive(t *testing.T) {
	c := providertest.Live(t, Adapter{}, provider.Config{})
	start := time.Now()
	if _, err := c.(provider.AlertReader).Alerts(context.Background(), "LT"); err != nil {
		t.Fatal(err)
	}
	t.Log(time.Since(start))
}
