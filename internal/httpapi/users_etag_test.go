package httpapi

import (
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
	if err := matches[doc](humakit.IfMatchInput{IfMatch: `W/"stale"`})(cur); err == nil {
		t.Error("a stale weak tag was accepted")
	}
	if err := matches[doc](humakit.IfMatchInput{})(cur); err == nil {
		t.Error("a missing If-Match was accepted")
	}
}
