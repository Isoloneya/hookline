package metrics

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hookline/internal/delivery"
)

type fakeSource struct {
	stats QueueStats
	err   error
}

func (f fakeSource) QueueStats(context.Context) (QueueStats, error) {
	return f.stats, f.err
}

func scrape(t *testing.T, m *Metrics) string {
	t.Helper()
	recorder := httptest.NewRecorder()
	m.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("scrape: %d", recorder.Code)
	}
	return recorder.Body.String()
}

func expect(t *testing.T, body string, lines ...string) {
	t.Helper()
	for _, line := range lines {
		if !strings.Contains(body, line+"\n") {
			t.Errorf("missing %q", line)
		}
	}
}

func TestSeriesExistAtZero(t *testing.T) {
	body := scrape(t, New())
	expect(t, body,
		`hookline_events_received_total{result="created"} 0`,
		`hookline_events_received_total{result="duplicate"} 0`,
		`hookline_deliveries_total{status="delivered"} 0`,
		`hookline_deliveries_total{status="dead"} 0`,
		`hookline_delivery_attempts_total{result="success"} 0`,
		`hookline_delivery_duration_seconds_count 0`,
	)
}

func TestEventsAndAttempts(t *testing.T) {
	m := New()
	m.EventReceived(false)
	m.EventReceived(false)
	m.EventReceived(true)
	m.ObserveAttempt(delivery.Outcome{StatusCode: 204, Duration: 50 * time.Millisecond}, delivery.StatusDelivered)
	m.ObserveAttempt(delivery.Outcome{StatusCode: 500, Duration: time.Second}, delivery.StatusFailed)
	m.ObserveAttempt(delivery.Outcome{Err: "refused"}, delivery.StatusDead)

	expect(t, scrape(t, m),
		`hookline_events_received_total{result="created"} 2`,
		`hookline_events_received_total{result="duplicate"} 1`,
		`hookline_delivery_attempts_total{result="success"} 1`,
		`hookline_delivery_attempts_total{result="http_error"} 1`,
		`hookline_delivery_attempts_total{result="network_error"} 1`,
		`hookline_deliveries_total{status="delivered"} 1`,
		`hookline_deliveries_total{status="dead"} 1`,
		`hookline_delivery_duration_seconds_count 3`,
	)
}

func TestQueueGauges(t *testing.T) {
	m := New()
	m.RegisterQueue(fakeSource{stats: QueueStats{Waiting: 5, OldestWaitingSeconds: 12.5, Dead: 2}})
	expect(t, scrape(t, m),
		"hookline_queue_depth 5",
		"hookline_oldest_pending_seconds 12.5",
		"hookline_dead_deliveries 2",
	)
}

func TestQueueGaugesAreOmittedWhenStatsFail(t *testing.T) {
	m := New()
	m.RegisterQueue(fakeSource{err: errors.New("db down")})
	body := scrape(t, m)
	if strings.Contains(body, "hookline_queue_depth") {
		t.Fatal("gauges must be omitted when the source fails")
	}
}
