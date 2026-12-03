package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

type Collector interface {
	IncAccepted()
	IncAnomaly()
	ObservePostDuration(duration time.Duration)
}

type PrometheusCollector struct {
	accepted     prometheus.Counter
	anomalies    prometheus.Counter
	postDuration prometheus.Histogram
}

func NewPrometheusCollector() *PrometheusCollector {
	return &PrometheusCollector{
		accepted: promauto.NewCounter(prometheus.CounterOpts{
			Namespace: "go_service",
			Name:      "metrics_accepted_total",
			Help:      "Total number of accepted POST /metrics requests",
		}),
		anomalies: promauto.NewCounter(prometheus.CounterOpts{
			Namespace: "go_service",
			Name:      "anomalies_total",
			Help:      "Total number of detected anomalies",
		}),
		postDuration: promauto.NewHistogram(prometheus.HistogramOpts{
			Namespace: "go_service",
			Name:      "post_duration_seconds",
			Help:      "Histogram of POST /metrics processing duration",
			Buckets:   prometheus.DefBuckets,
		}),
	}
}

func NewPrometheusCollectorWithRegistry(registry prometheus.Registerer) *PrometheusCollector {
	if registry == nil {
		registry = prometheus.NewRegistry()
	}

	accepted := prometheus.NewCounter(prometheus.CounterOpts{
		Namespace: "go_service",
		Name:      "metrics_accepted_total",
		Help:      "Total number of accepted POST /metrics requests",
	})
	_ = registry.Register(accepted)

	anomalies := prometheus.NewCounter(prometheus.CounterOpts{
		Namespace: "go_service",
		Name:      "anomalies_total",
		Help:      "Total number of detected anomalies",
	})
	_ = registry.Register(anomalies)

	postDuration := prometheus.NewHistogram(prometheus.HistogramOpts{
		Namespace: "go_service",
		Name:      "post_duration_seconds",
		Help:      "Histogram of POST /metrics processing duration",
		Buckets:   prometheus.DefBuckets,
	})
	_ = registry.Register(postDuration)

	return &PrometheusCollector{
		accepted:     accepted,
		anomalies:    anomalies,
		postDuration: postDuration,
	}
}

func (c *PrometheusCollector) IncAccepted() {
	c.accepted.Inc()
}

func (c *PrometheusCollector) IncAnomaly() {
	c.anomalies.Inc()
}

func (c *PrometheusCollector) ObservePostDuration(d time.Duration) {
	c.postDuration.Observe(d.Seconds())
}
