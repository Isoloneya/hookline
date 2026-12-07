package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"hookline/internal/auth"
	"hookline/internal/event"
)

func metricsHandler(onEvent func(bool), withMetrics bool) http.Handler {
	store := &fakeStore{keys: map[string]int64{auth.HashAPIKey("hl_valid"): 1}, seen: map[string]int64{}}
	deps := Deps{
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		Events:  event.NewService(store),
		Ready:   func(context.Context) error { return nil },
		OnEvent: onEvent,
	}
	if withMetrics {
		deps.Metrics = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("hookline_up 1\n"))
		})
	}
	return NewHandler(deps)
}

func TestMetricsEndpointIsOptional(t *testing.T) {
	if code := do(metricsHandler(nil, false), http.MethodGet, "/metrics", "", "").Code; code != http.StatusNotFound {
		t.Fatalf("without metrics: got %d", code)
	}
	recorder := do(metricsHandler(nil, true), http.MethodGet, "/metrics", "", "")
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "hookline_up 1") {
		t.Fatalf("with metrics: got %d %s", recorder.Code, recorder.Body)
	}
}

func TestOnEventReportsCreatedAndDuplicate(t *testing.T) {
	var seen []bool
	handler := metricsHandler(func(duplicate bool) { seen = append(seen, duplicate) }, false)
	body := `{"type":"order.paid","payload":{},"idempotency_key":"k"}`

	do(handler, http.MethodPost, "/api/v1/events", "hl_valid", body)
	do(handler, http.MethodPost, "/api/v1/events", "hl_valid", body)
	do(handler, http.MethodPost, "/api/v1/events", "hl_valid", `{`)
	do(handler, http.MethodPost, "/api/v1/events", "", body)

	if len(seen) != 2 || seen[0] || !seen[1] {
		t.Fatalf("unexpected callbacks %v", seen)
	}
}
