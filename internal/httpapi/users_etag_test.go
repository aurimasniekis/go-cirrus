package httpapi

import (
	"strings"
	"testing"

	"github.com/aurimasniekis/go-x/humakit"
)

// TestMatchesAcceptsATagAProxyMadeWeak: a compressing proxy rewrites "x" to
// W/"x"; the page sends it back, and the save must still go through.
func TestMatchesAcceptsATagAProxyMadeWeak(t *testing.T) {
	type doc struct{ Contact string }
	cur := doc{Contact: "alice@example.com"}
	tag := etagOf(cur)
	for name, header := range map[string]string{"strong": tag, "weak": "W/" + tag, "list": `"other", W/` + tag, "any": "*"} {
		if err := matches[doc](humakit.IfMatchInput{IfMatch: header})(cur); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	hex := strings.Trim(tag, `"`)
	for name, header := range map[string]string{
		"caddy gzip": `"` + hex + `-gzip"`, "caddy zstd": `"` + hex + `-zstd"`, "caddy br": `"` + hex + `-br"`,
		"weak caddy": `W/"` + hex + `-gzip"`,
	} {
		if err := matches[doc](humakit.IfMatchInput{IfMatch: header})(cur); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	stale := strings.Repeat("a", 32)
	for name, header := range map[string]string{
		"other suffix": `"` + hex + `-foo"`, "stale coded": `"` + stale + `-gzip"`, "double": `"` + hex + `-gzip-gzip"`,
		"upper": `"` + strings.ToUpper(hex) + `-gzip"`, "short": `"abc-gzip"`,
	} {
		if err := matches[doc](humakit.IfMatchInput{IfMatch: header})(cur); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := matches[doc](humakit.IfMatchInput{IfMatch: `W/"stale"`})(cur); err == nil {
		t.Error("a stale weak tag was accepted")
	}
	if err := matches[doc](humakit.IfMatchInput{})(cur); err == nil {
		t.Error("a missing If-Match was accepted")
	}
}
