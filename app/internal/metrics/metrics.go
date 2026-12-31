// Package metrics shows Prometheus how Vowtro is doing. It has a port of its own, because the numbers say how many people
// asked to be deleted, which is nobody else's business.
package metrics

import (
	"context"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/rivetron/vowtro/internal/core"
)

type family struct{ label, help string }

// families are the names from core.Numbers. In Prometheus each of them starts with vowtro_.
var families = map[string]family{
	"requests":         {"status", "Requests by status."},
	"requests_overdue": {"", "Open requests whose deadline has passed."},
	"steps_failed":     {"", "Steps of open requests that failed after several tries."},
	"steps_by_hand":    {"", "Steps of open requests that wait for a person."},
	"data_returned":    {"", "Times that deleted data came back after a restore."},
	"systems":          {"health", "Connected systems by health."},
	"jobs_waiting":     {"", "Jobs that are due now."},
	"jobs_failed":      {"kind", "Jobs of the last 14 days that failed after several tries."},
	"work_waits":       {"", "Seconds that due work has been waiting, or 0 while that is normal."},
	"deletions_paused": {"", "1 while someone holds back every deletion."},
	"evidence_entries": {"", "Entries in the evidence."},
	"evidence_stamped": {"", "Time of the newest outside timestamp, in Unix seconds."},
	"backup_ok":        {"", "1 if the last backup worked and could be restored."},
	"backup_success":   {"", "Time of the last good backup, in Unix seconds."},
}

type collector struct {
	core  *core.Core
	descs map[string]*prometheus.Desc
	up    *prometheus.Desc
}

func (c collector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range c.descs {
		ch <- d
	}
	ch <- c.up
}

func (c collector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	numbers, err := c.core.Numbers(ctx)
	up := 1.0
	if err != nil {
		up = 0
	}
	ch <- prometheus.MustNewConstMetric(c.up, prometheus.GaugeValue, up)
	for _, n := range numbers {
		d, labels := c.descs[n.Name], []string{}
		if families[n.Name].label != "" {
			labels = []string{n.Label}
		}
		ch <- prometheus.MustNewConstMetric(d, prometheus.GaugeValue, n.Value, labels...)
	}
}

// Metrics counts the answers of the web app and reads everything else from the database when it is asked.
type Metrics struct {
	registry *prometheus.Registry
	answers  *prometheus.HistogramVec
}

func New(c *core.Core, version string) *Metrics {
	col := collector{core: c, descs: map[string]*prometheus.Desc{}, up: prometheus.NewDesc("vowtro_database_up", "1 if the database answered.", nil, nil)}
	for name, f := range families {
		var labels []string
		if f.label != "" {
			labels = []string{f.label}
		}
		col.descs[name] = prometheus.NewDesc("vowtro_"+name, f.help, labels, nil)
	}
	m := &Metrics{registry: prometheus.NewRegistry(), answers: prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: "vowtro_http_request_seconds", Help: "How long answers of the web app took.", Buckets: []float64{.01, .05, .1, .25, .5, 1, 2.5, 10},
	}, []string{"code", "method"})}
	build := prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "vowtro_build_info", Help: "Always 1. The label is the version.",
		ConstLabels: prometheus.Labels{"version": version}}, func() float64 { return 1 })
	m.registry.MustRegister(col, m.answers, build, collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	return m
}

// Count wraps the web app.
func (m *Metrics) Count(next http.Handler) http.Handler {
	return promhttp.InstrumentHandlerDuration(m.answers, next)
}

func (m *Metrics) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{MaxRequestsInFlight: 3, Timeout: 10 * time.Second}))
	return mux
}
