package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hookline/internal/auth"
	"hookline/internal/event"
)

type fakeStore struct {
	keys  map[string]int64
	seen  map[string]int64
	count int64
}

func (f *fakeStore) APIKeyByHash(_ context.Context, hash string) (int64, error) {
	id, ok := f.keys[hash]
	if !ok {
		return 0, event.ErrNotFound
	}
	return id, nil
}

func (f *fakeStore) Create(_ context.Context, input event.Input) (event.Result, error) {
	if input.IdempotencyKey != "" {
		if id, ok := f.seen[input.IdempotencyKey]; ok {
			return event.Result{EventID: id, Deliveries: 2, Duplicate: true}, nil
		}
	}
	f.count++
	if input.IdempotencyKey != "" {
		f.seen[input.IdempotencyKey] = f.count
	}
	return event.Result{EventID: f.count, Deliveries: 2}, nil
}

func newTestHandler(ready func(context.Context) error) http.Handler {
	store := &fakeStore{keys: map[string]int64{auth.HashAPIKey("hl_valid"): 1}, seen: map[string]int64{}}
	return NewHandler(Deps{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Events: event.NewService(store),
		Ready:  ready,
	})
}

func readyOK(context.Context) error { return nil }

func do(handler http.Handler, method, path, key, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if key != "" {
		request.Header.Set("Authorization", "Bearer "+key)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestLiveness(t *testing.T) {
	recorder := do(newTestHandler(readyOK), http.MethodGet, "/health/live", "", "")
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"status":"ok"`) {
		t.Fatalf("got %d %s", recorder.Code, recorder.Body)
	}
}

func TestReadiness(t *testing.T) {
	if code := do(newTestHandler(readyOK), http.MethodGet, "/health/ready", "", "").Code; code != http.StatusOK {
		t.Fatalf("ready: got %d", code)
	}
	failing := newTestHandler(func(context.Context) error { return errors.New("down") })
	recorder := do(failing, http.MethodGet, "/health/ready", "", "")
	if recorder.Code != http.StatusServiceUnavailable || strings.Contains(recorder.Body.String(), "down") {
		t.Fatalf("not ready: got %d %s", recorder.Code, recorder.Body)
	}
}

func TestUnknownRouteIsNotFound(t *testing.T) {
	if code := do(newTestHandler(readyOK), http.MethodGet, "/nope", "", "").Code; code != http.StatusNotFound {
		t.Fatalf("got %d", code)
	}
}

func TestEventRequiresValidKey(t *testing.T) {
	handler := newTestHandler(readyOK)
	body := `{"type":"order.paid","payload":{}}`
	for _, key := range []string{"", "hl_unknown"} {
		recorder := do(handler, http.MethodPost, "/api/v1/events", key, body)
		if recorder.Code != http.StatusUnauthorized || !strings.Contains(recorder.Body.String(), `"code":"unauthorized"`) {
			t.Errorf("key %q: got %d %s", key, recorder.Code, recorder.Body)
		}
	}
}

func TestEventCreatedThenDuplicate(t *testing.T) {
	handler := newTestHandler(readyOK)
	body := `{"type":"order.paid","payload":{"id":1},"idempotency_key":"abc"}`

	first := do(handler, http.MethodPost, "/api/v1/events", "hl_valid", body)
	if first.Code != http.StatusCreated {
		t.Fatalf("first: got %d %s", first.Code, first.Body)
	}
	second := do(handler, http.MethodPost, "/api/v1/events", "hl_valid", body)
	if second.Code != http.StatusOK {
		t.Fatalf("second: got %d %s", second.Code, second.Body)
	}

	var one, two eventResponse
	_ = json.Unmarshal(first.Body.Bytes(), &one)
	_ = json.Unmarshal(second.Body.Bytes(), &two)
	if one.EventID != two.EventID || one.Duplicate || !two.Duplicate || two.Deliveries != 2 {
		t.Fatalf("unexpected responses: %+v %+v", one, two)
	}
}

func TestEventRejectsBadRequests(t *testing.T) {
	handler := newTestHandler(readyOK)
	cases := []struct {
		name string
		body string
		want int
		code string
	}{
		{"malformed json", `{`, http.StatusBadRequest, "bad_request"},
		{"unknown field", `{"type":"a.b","payload":{},"extra":1}`, http.StatusBadRequest, "bad_request"},
		{"invalid type", `{"type":"a b","payload":{}}`, http.StatusUnprocessableEntity, "validation_error"},
		{"missing payload", `{"type":"a.b"}`, http.StatusUnprocessableEntity, "validation_error"},
		{"body too large", `{"type":"a.b","payload":"` + strings.Repeat("x", maxBodyBytes) + `"}`, http.StatusRequestEntityTooLarge, "payload_too_large"},
		{"payload too large", `{"type":"a.b","payload":"` + strings.Repeat("x", event.MaxPayloadBytes) + `"}`, http.StatusRequestEntityTooLarge, "payload_too_large"},
	}
	for _, c := range cases {
		recorder := do(handler, http.MethodPost, "/api/v1/events", "hl_valid", c.body)
		if recorder.Code != c.want || !strings.Contains(recorder.Body.String(), `"code":"`+c.code+`"`) {
			t.Errorf("%s: got %d %s", c.name, recorder.Code, recorder.Body)
		}
	}
}
