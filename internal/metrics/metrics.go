package metrics

import (
	"context"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"hookline/internal/delivery"
)

type QueueStats struct {
	Waiting              int64
	OldestWaitingSeconds float64
	Dead                 int64
}

type StatsSource interface {
	QueueStats(ctx context.Context) (QueueStats, error)
}

type Metrics struct {
	registry   *prometheus.Registry
	events     *prometheus.CounterVec
	deliveries *prometheus.CounterVec
	attempts   *prometheus.CounterVec
	duration   prometheus.Histogram
}

func New() *Metrics {
	m := &Metrics{
		registry: prometheus.NewRegistry(),
		events: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "hookline_events_received_total",
			Help: "Events accepted through the API, by result.",
		}, []string{"result"}),
		deliveries: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "hookline_deliveries_total",
			Help: "Deliveries that reached a final status.",
		}, []string{"status"}),
		attempts: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "hookline_delivery_attempts_total",
			Help: "Delivery attempts, by result.",
		}, []string{"result"}),
		duration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "hookline_delivery_duration_seconds",
			Help:    "Duration of delivery attempts.",
			Buckets: []float64{0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10},
		}),
	}
	m.registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		m.events, m.deliveries, m.attempts, m.duration,
	)
	for _, result := range []string{"created", "duplicate"} {
		m.events.WithLabelValues(result)
	}
	for _, status := range []string{delivery.StatusDelivered, delivery.StatusDead} {
		m.deliveries.WithLabelValues(status)
	}
	for _, result := range []string{"success", "http_error", "network_error"} {
		m.attempts.WithLabelValues(result)
	}
	return m
}

func (m *Metrics) EventReceived(duplicate bool) {
	result := "created"
	if duplicate {
		result = "duplicate"
	}
	m.events.WithLabelValues(result).Inc()
}

func (m *Metrics) ObserveAttempt(outcome delivery.Outcome, status string) {
	result := "network_error"
	switch {
	case outcome.Success():
		result = "success"
	case outcome.StatusCode != 0:
		result = "http_error"
	}
	m.attempts.WithLabelValues(result).Inc()
	m.duration.Observe(outcome.Duration.Seconds())
	if status == delivery.StatusDelivered || status == delivery.StatusDead {
		m.deliveries.WithLabelValues(status).Inc()
	}
}

func (m *Metrics) RegisterQueue(source StatsSource) {
	m.registry.MustRegister(&queueCollector{
		source:  source,
		waiting: prometheus.NewDesc("hookline_queue_depth", "Deliveries waiting to be sent.", nil, nil),
		oldest:  prometheus.NewDesc("hookline_oldest_pending_seconds", "Age of the oldest delivery that is due.", nil, nil),
		dead:    prometheus.NewDesc("hookline_dead_deliveries", "Deliveries that exhausted all attempts.", nil, nil),
	})
}

func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}

type queueCollector struct {
	source  StatsSource
	waiting *prometheus.Desc
	oldest  *prometheus.Desc
	dead    *prometheus.Desc
}

func (c *queueCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.waiting
	ch <- c.oldest
	ch <- c.dead
}

func (c *queueCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	stats, err := c.source.QueueStats(ctx)
	if err != nil {
		return
	}
	ch <- prometheus.MustNewConstMetric(c.waiting, prometheus.GaugeValue, float64(stats.Waiting))
	ch <- prometheus.MustNewConstMetric(c.oldest, prometheus.GaugeValue, stats.OldestWaitingSeconds)
	ch <- prometheus.MustNewConstMetric(c.dead, prometheus.GaugeValue, float64(stats.Dead))
}
