package providertest

import (
	"net/url"
	"regexp"
	"testing"

	"github.com/aurimasniekis/go-cirrus/internal/fetch"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
)

var typeName = regexp.MustCompile(`^[a-z][a-z0-9_]{1,39}$`)

// Contract checks the rules every adapter follows, so that Cirrus can
// schedule, select and credit any adapter without knowing it:
//
//   - a stable type name, a display name, attribution and licence (data is
//     always credited), an https default endpoint;
//   - every capability it declares is implemented by its client (a reader
//     interface of package provider), and everything collected periodically
//     has an interval, a classification and freshness windows that make sense;
//   - ranks only name declared capabilities.
func Contract(t *testing.T, a provider.Adapter) {
	t.Helper()
	info := a.Info()
	if !typeName.MatchString(info.Type) {
		t.Errorf("type %q: want lowercase letters, digits and _", info.Type)
	}
	for field, v := range map[string]string{"Name": info.Name, "Description": info.Description, "Attribution": info.Attribution,
		"License": info.License, "Website": info.Website, "Usage": info.Usage, "Coverage": info.Coverage} {
		if v == "" {
			t.Errorf("%s: %s is empty", info.Type, field)
		}
	}
	if u, err := url.Parse(info.DefaultEndpoint); err != nil || u.Scheme != "https" || u.Host == "" {
		t.Errorf("%s: default endpoint %q is not an https URL", info.Type, info.DefaultEndpoint)
	}
	switch info.Credentials {
	case provider.CredentialsNone, provider.CredentialsOptional, provider.CredentialsRequired:
	default:
		t.Errorf("%s: credentials %q", info.Type, info.Credentials)
	}
	if info.Limits.PerSecond <= 0 {
		t.Errorf("%s: no request rate limit", info.Type)
	}
	if len(info.Capabilities) == 0 {
		t.Fatalf("%s declares no capability", info.Type)
	}
	f := fetch.New(fetch.Options{UserAgent: "cirrus-test"})
	c, err := a.Open(provider.Deps{ID: "contract", Fetch: f, Info: info, APIKey: "contract-key"})
	if err != nil {
		t.Fatalf("%s: open: %v", info.Type, err)
	}
	seen := map[provider.Capability]bool{}
	for _, s := range info.Capabilities {
		if seen[s.Capability] {
			t.Errorf("%s: %s declared twice", info.Type, s.Capability)
		}
		seen[s.Capability] = true
		if s.Mode != provider.DerivedMode && !provider.Supports(c, s.Capability) {
			t.Errorf("%s: declares %s but its client implements no reader for it", info.Type, s.Capability)
		}
		if s.Interval > 0 {
			if s.FreshFor <= 0 || s.StaleFor < s.FreshFor {
				t.Errorf("%s: %s: fresh for %v, stale for %v", info.Type, s.Capability, s.FreshFor, s.StaleFor)
			}
			if s.Classification == "" && s.Capability != provider.WeatherAlerts {
				t.Errorf("%s: %s is collected but has no classification", info.Type, s.Capability)
			}
		}
	}
	for cap := range info.Rank {
		if !seen[cap] {
			t.Errorf("%s: ranks %s, which it does not declare", info.Type, cap)
		}
	}
}
