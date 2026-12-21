package store

import (
	"context"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// Collector reports Cirrus's state from the database at scrape time:
// providers by health, collection jobs by last outcome, the age of the
// newest data, warnings in force, rules by state, webhook deliveries by
// status, MCP calls in the last hour and the Pulse outbox backlog. Every
// value is a gauge read on demand, so no service has to count anything.
type Collector struct {
	st  *Store
	log *slog.Logger

	providers  *prometheus.Desc
	jobs       *prometheus.Desc
	failing    *prometheus.Desc
	dataAge    *prometheus.Desc
	alerts     *prometheus.Desc
	rules      *prometheus.Desc
	deliveries *prometheus.Desc
	mcpCalls   *prometheus.Desc
	outbox     *prometheus.Desc
	locations  *prometheus.Desc
}

// NewCollector reads from st; namespace prefixes every name.
func NewCollector(st *Store, namespace string, log *slog.Logger) *Collector {
	d := func(name, help string, labels ...string) *prometheus.Desc {
		return prometheus.NewDesc(prometheus.BuildFQName(namespace, "", name), help, labels, nil)
	}
	return &Collector{
		st:         st,
		log:        log,
		providers:  d("providers", "Provider instances by health.", "health"),
		jobs:       d("collection_jobs", "Collection jobs by capability and last outcome.", "capability", "outcome"),
		failing:    d("collection_jobs_failing", "Collection jobs whose last attempts failed, by provider.", "provider"),
		dataAge:    d("collection_data_age_seconds", "Age of the newest data collected, by provider and capability.", "provider", "capability"),
		alerts:     d("weather_alerts_in_force", "Official warnings upcoming or active, by severity.", "severity"),
		rules:      d("weather_rule_states", "Rule states across locations.", "state"),
		deliveries: d("webhook_deliveries", "Webhook deliveries by status.", "status"),
		mcpCalls:   d("mcp_requests_last_hour", "MCP and agent API calls in the last hour by outcome.", "outcome"),
		outbox:     d("pulse_outbox_pending", "Events waiting in the outbox for Pulse."),
		locations:  d("locations", "Locations by kind.", "kind"),
	}
}

// Describe implements prometheus.Collector.
func (c *Collector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{c.providers, c.jobs, c.failing, c.dataAge, c.alerts, c.rules, c.deliveries, c.mcpCalls, c.outbox, c.locations} {
		ch <- d
	}
}

// Collect implements prometheus.Collector. A query that fails is logged and
// its metric left out, so one broken table does not hide the others.
func (c *Collector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	now := time.Now()
	c.grouped(ctx, ch, c.providers, `SELECT health, COUNT(*) FROM providers GROUP BY health`)
	c.grouped(ctx, ch, c.jobs, `SELECT capability, CASE WHEN last_outcome = '' THEN 'pending' ELSE last_outcome END, COUNT(*) FROM collection_jobs GROUP BY 1, 2`)
	c.grouped(ctx, ch, c.failing, `SELECT p.slug, COUNT(*) FROM collection_jobs j JOIN providers p ON p.id = j.provider_id
		WHERE j.consecutive_failures > 0 GROUP BY p.slug`)
	c.grouped(ctx, ch, c.alerts, `SELECT severity, COUNT(*) FROM weather_alerts WHERE status IN ('upcoming', 'active') GROUP BY severity`)
	c.grouped(ctx, ch, c.rules, `SELECT state, COUNT(*) FROM weather_rule_states GROUP BY state`)
	c.grouped(ctx, ch, c.deliveries, `SELECT status, COUNT(*) FROM webhook_deliveries GROUP BY status`)
	c.grouped(ctx, ch, c.mcpCalls, `SELECT outcome, COUNT(*) FROM mcp_requests WHERE at >= ? GROUP BY outcome`, now.Add(-time.Hour).UnixMilli())
	c.grouped(ctx, ch, c.locations, `SELECT kind, COUNT(*) FROM locations WHERE removed_at = 0 GROUP BY kind`)
	rows, err := c.st.Read().QueryContext(ctx, `SELECT p.slug, j.capability, MAX(j.last_data_at) FROM collection_jobs j
		JOIN providers p ON p.id = j.provider_id WHERE j.last_data_at > 0 GROUP BY 1, 2`)
	if err == nil {
		defer rows.Close() //nolint:errcheck // read-only query
		for rows.Next() {
			var prov, cap string
			var at int64
			if rows.Scan(&prov, &cap, &at) == nil {
				ch <- prometheus.MustNewConstMetric(c.dataAge, prometheus.GaugeValue, now.Sub(time.UnixMilli(at)).Seconds(), prov, cap)
			}
		}
		if err := rows.Err(); err != nil {
			c.log.Warn("metrics query failed", "metric", "data age", "err", err)
		}
	} else {
		c.log.Warn("metrics query failed", "metric", "data age", "err", err)
	}
	var n int64
	if c.scalar(ctx, &n, `SELECT COUNT(*) FROM event_outbox WHERE published_at IS NULL AND dead_at IS NULL`) {
		ch <- prometheus.MustNewConstMetric(c.outbox, prometheus.GaugeValue, float64(n))
	}
}

// grouped reports one gauge per row of q, whose columns are the metric's
// labels, in order, then the value.
func (c *Collector) grouped(ctx context.Context, ch chan<- prometheus.Metric, d *prometheus.Desc, q string, args ...any) {
	rows, err := c.st.Read().QueryContext(ctx, q, args...)
	if err != nil {
		c.log.Warn("metrics query failed", "metric", d.String(), "err", err)
		return
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil || len(cols) < 1 {
		c.log.Warn("metrics query failed", "metric", d.String(), "err", err)
		return
	}
	labels := make([]string, len(cols)-1)
	var n float64
	dst := make([]any, 0, len(cols))
	for i := range labels {
		dst = append(dst, &labels[i])
	}
	dst = append(dst, &n)
	for rows.Next() {
		if err := rows.Scan(dst...); err != nil {
			c.log.Warn("metrics query failed", "metric", d.String(), "err", err)
			return
		}
		ch <- prometheus.MustNewConstMetric(d, prometheus.GaugeValue, n, labels...)
	}
	if err := rows.Err(); err != nil {
		c.log.Warn("metrics query failed", "metric", d.String(), "err", err)
	}
}

func (c *Collector) scalar(ctx context.Context, dst *int64, q string) bool {
	if err := c.st.Read().QueryRowContext(ctx, q).Scan(dst); err != nil {
		c.log.Warn("metrics query failed", "query", q, "err", err)
		return false
	}
	return true
}
