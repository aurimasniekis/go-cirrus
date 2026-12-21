package store_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/storetest"
)

// TestCollectorQueries scrapes every metric against the real schema: a
// query that no longer matches its table logs a warning and drops the
// metric, which this test turns into a failure.
func TestCollectorQueries(t *testing.T) {
	st := storetest.Open(t)
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO providers (id, slug, type, name, enabled, config, health, created_at, updated_at) VALUES ('p1', 'om', 'open_meteo', 'OM', 1, '{}', 'ok', 1, 1)`,
		`INSERT INTO collection_jobs (id, provider_id, capability, scope, interval_s, last_outcome, last_data_at, consecutive_failures, created_at)
			VALUES ('j1', 'p1', 'hourly_forecast', 'loc', 3600, 'error', 1000, 2, 1), ('j2', 'p1', 'current_modeled', 'loc', 900, '', 0, 0, 1)`,
	} {
		if _, err := st.Write().ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	var logs bytes.Buffer
	reg := prometheus.NewRegistry()
	reg.MustRegister(store.NewCollector(st, "cirrus", slog.New(slog.NewTextHandler(&logs, nil))))
	families, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	if logs.Len() > 0 {
		t.Fatalf("queries failed:\n%s", logs.String())
	}
	got := map[string]int{}
	for _, f := range families {
		got[f.GetName()] = len(f.GetMetric())
	}
	for _, name := range []string{"cirrus_providers", "cirrus_collection_jobs", "cirrus_collection_jobs_failing", "cirrus_collection_data_age_seconds",
		"cirrus_pulse_outbox_pending"} {
		if got[name] == 0 {
			t.Errorf("%s missing; have %s", name, strings.Join(keys(got), ", "))
		}
	}
	if got["cirrus_collection_jobs"] != 2 {
		t.Errorf("jobs by capability and outcome: %d series", got["cirrus_collection_jobs"])
	}
}

func keys(m map[string]int) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
