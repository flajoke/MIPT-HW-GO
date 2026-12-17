package metrics

import (
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type Cache struct {
	registry *prometheus.Registry
	lookups  *prometheus.CounterVec
	errors   *prometheus.CounterVec
	duration *prometheus.HistogramVec
}

func NewCache() *Cache {
	m := &Cache{
		registry: prometheus.NewRegistry(),
		lookups: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "cashcraft_cache_lookups_total", Help: "Cache lookups by cache and result (hit, miss, error, bypass).",
		}, []string{"cache", "result"}),
		errors: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "cashcraft_cache_errors_total", Help: "Failed cache operations by cache and operation.",
		}, []string{"cache", "operation"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "cashcraft_cache_operation_duration_seconds", Help: "Cache operation duration in seconds.",
			Buckets: []float64{.001, .005, .01, .025, .05, .1, .15, .25, .5, 1},
		}, []string{"cache", "operation"}),
	}
	m.registry.MustRegister(m.lookups, m.errors, m.duration)
	for _, kind := range []string{"report", "budgets"} {
		for _, result := range []string{"hit", "miss", "error", "bypass"} {
			m.lookups.WithLabelValues(kind, result)
		}
	}
	return m
}

func (m *Cache) Lookup(cache, result string) {
	m.lookups.WithLabelValues(cache, result).Inc()
}

func (m *Cache) Operation(cache, operation string, elapsed time.Duration, failed bool) {
	m.duration.WithLabelValues(cache, operation).Observe(elapsed.Seconds())
	if failed {
		m.errors.WithLabelValues(cache, operation).Inc()
	}
}

func (m *Cache) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{}))
	return mux
}
