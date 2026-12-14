package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hookline/internal/apikey"
	"hookline/internal/audit"
	"hookline/internal/delivery"
	"hookline/internal/endpoint"
	"hookline/internal/event"
	"hookline/internal/page"
	"hookline/internal/user"
)

type fakeEndpoints struct {
	items   map[int64]endpoint.Endpoint
	secrets map[int64]string
	next    int64
	filter  endpoint.Filter
}

func (f *fakeEndpoints) ListEndpoints(_ context.Context, filter endpoint.Filter, _ page.Params) ([]endpoint.Endpoint, int, error) {
	f.filter = filter
	var all []endpoint.Endpoint
	for id := int64(1); id < f.next; id++ {
		all = append(all, f.items[id])
	}
	return all, len(all), nil
}
func (f *fakeEndpoints) EndpointByID(_ context.Context, id int64) (endpoint.Endpoint, error) {
	found, ok := f.items[id]
	if !ok {
		return endpoint.Endpoint{}, endpoint.ErrNotFound
	}
	return found, nil
}
func (f *fakeEndpoints) CreateEndpoint(_ context.Context, _ int64, input endpoint.Input) (endpoint.Endpoint, error) {
	created := endpoint.Endpoint{ID: f.next, URL: input.URL, Description: input.Description, EventTypes: input.EventTypes, IsActive: true}
	f.items[created.ID] = created
	f.secrets[created.ID] = input.Secret
	f.next++
	return created, nil
}
func (f *fakeEndpoints) UpdateEndpoint(_ context.Context, _, id int64, patch endpoint.Patch) (endpoint.Endpoint, error) {
	found, ok := f.items[id]
	if !ok {
		return endpoint.Endpoint{}, endpoint.ErrNotFound
	}
	if patch.URL != nil {
		found.URL = *patch.URL
	}
	if patch.Description != nil {
		found.Description = *patch.Description
	}
	if patch.EventTypes != nil {
		found.EventTypes = *patch.EventTypes
	}
	if patch.IsActive != nil {
		found.IsActive = *patch.IsActive
	}
	f.items[id] = found
	return found, nil
}
func (f *fakeEndpoints) RotateSecret(_ context.Context, _, id int64, secret string) (endpoint.Endpoint, error) {
	found, ok := f.items[id]
	if !ok {
		return endpoint.Endpoint{}, endpoint.ErrNotFound
	}
	f.secrets[id] = secret
	return found, nil
}

type fakeHistory struct {
	filter delivery.Filter
	params page.Params
}

func (f *fakeHistory) ListDeliveries(_ context.Context, filter delivery.Filter, params page.Params) ([]delivery.Summary, int, error) {
	f.filter, f.params = filter, params
	return []delivery.Summary{{ID: 5, EventID: 2, EndpointID: 1, EventType: "order.paid", EndpointURL: "https://example.com", Status: "dead", Attempts: 8}}, 1, nil
}
func (f *fakeHistory) DeliveryByID(_ context.Context, id int64) (delivery.Detail, error) {
	if id != 5 {
		return delivery.Detail{}, delivery.ErrNotFound
	}
	code := 500
	return delivery.Detail{
		Summary: delivery.Summary{ID: 5, Status: "dead", Attempts: 1},
		Payload: json.RawMessage(`{"order":42}`),
		Log:     []delivery.Attempt{{ID: 1, Number: 1, StatusCode: &code, DurationMs: 30}},
	}, nil
}
func (f *fakeHistory) RetryDelivery(_ context.Context, _, id int64) (delivery.Summary, error) {
	switch id {
	case 5:
		return delivery.Summary{ID: 5, Status: "pending", Attempts: 8}, nil
	case 6:
		return delivery.Summary{}, delivery.ErrNotRetryable
	}
	return delivery.Summary{}, delivery.ErrNotFound
}
func (f *fakeHistory) DeliveryStats(context.Context) (delivery.Stats, error) {
	rate := 0.75
	return delivery.Stats{ByStatus: map[string]int{"delivered": 3, "dead": 2}, Attempts24h: 4, SuccessRate24: &rate}, nil
}

type fakeKeys struct{ keys map[int64]apikey.Key }

func (f *fakeKeys) ListKeys(context.Context) ([]apikey.Key, error) {
	var all []apikey.Key
	for _, key := range f.keys {
		all = append(all, key)
	}
	return all, nil
}
func (f *fakeKeys) CreateKey(_ context.Context, _ int64, name, _, prefix string) (apikey.Key, error) {
	created := apikey.Key{ID: int64(len(f.keys) + 1), Name: name, Prefix: prefix, IsActive: true}
	f.keys[created.ID] = created
	return created, nil
}
func (f *fakeKeys) SetKeyActive(_ context.Context, _, id int64, active bool) (apikey.Key, error) {
	found, ok := f.keys[id]
	if !ok {
		return apikey.Key{}, apikey.ErrNotFound
	}
	found.IsActive = active
	f.keys[id] = found
	return found, nil
}

type fakeAudit struct{ filter audit.Filter }

func (f *fakeAudit) ListAudit(_ context.Context, filter audit.Filter, _ page.Params) ([]audit.Entry, int, error) {
	f.filter = filter
	email := "admin@example.com"
	return []audit.Entry{{ID: 1, ActorEmail: &email, EntityType: "endpoint", Action: "endpoint.create", Payload: json.RawMessage(`{"url":"https://example.com"}`)}}, 1, nil
}

type manageEnv struct {
	*authEnv
	endpoints *fakeEndpoints
	history   *fakeHistory
	keys      *fakeKeys
	audit     *fakeAudit
}

func newManageEnv(t *testing.T) *manageEnv {
	t.Helper()
	env := newAuthEnv(t, false)
	service, err := user.NewService(env.users, authHasher{})
	if err != nil {
		t.Fatal(err)
	}
	m := &manageEnv{
		authEnv:   env,
		endpoints: &fakeEndpoints{items: map[int64]endpoint.Endpoint{}, secrets: map[int64]string{}, next: 1},
		history:   &fakeHistory{},
		keys:      &fakeKeys{keys: map[int64]apikey.Key{}},
		audit:     &fakeAudit{},
	}
	clock := *env.clock
	env.handler = NewHandler(Deps{
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		Events:     event.NewService(&fakeStore{keys: map[string]int64{}, seen: map[string]int64{}}),
		Ready:      func(context.Context) error { return nil },
		Users:      service,
		Endpoints:  endpoint.NewService(m.endpoints, false),
		Deliveries: delivery.NewHistory(m.history),
		APIKeys:    apikey.NewService(m.keys),
		Audit:      m.audit,
		JWTSecret:  testSecret,
		TokenTTL:   time.Hour,
		Now:        func() time.Time { return clock },
	})
	return m
}

func (m *manageEnv) as(t *testing.T, email, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return m.do(call{method, path, body, m.login(t, email), true})
}

const createBody = `{"url":"https://example.com/hook","description":"orders","event_types":["order.paid"]}`

func TestManagementRoutesRequireAuthentication(t *testing.T) {
	env := newManageEnv(t)
	for _, route := range []struct{ method, path string }{
		{"GET", "/api/v1/endpoints"}, {"POST", "/api/v1/endpoints"}, {"GET", "/api/v1/endpoints/1"},
		{"PATCH", "/api/v1/endpoints/1"}, {"POST", "/api/v1/endpoints/1/rotate-secret"},
		{"GET", "/api/v1/deliveries"}, {"GET", "/api/v1/deliveries/5"}, {"POST", "/api/v1/deliveries/5/retry"},
		{"GET", "/api/v1/dashboard"}, {"GET", "/api/v1/api-keys"}, {"POST", "/api/v1/api-keys"},
		{"PATCH", "/api/v1/api-keys/1"}, {"GET", "/api/v1/audit-log"},
	} {
		if code := env.do(call{route.method, route.path, `{}`, nil, true}).Code; code != http.StatusUnauthorized {
			t.Errorf("%s %s without a session: %d, want 401", route.method, route.path, code)
		}
	}
}

func TestRoleMatrix(t *testing.T) {
	env := newManageEnv(t)
	env.as(t, "admin@example.com", "POST", "/api/v1/endpoints", createBody)

	type access struct{ viewer, operator, admin int }
	cases := []struct {
		name, method, path, body string
		want                     access
	}{
		{"list endpoints", "GET", "/api/v1/endpoints", "", access{200, 200, 200}},
		{"get endpoint", "GET", "/api/v1/endpoints/1", "", access{200, 200, 200}},
		{"create endpoint", "POST", "/api/v1/endpoints", createBody, access{403, 201, 201}},
		{"update endpoint", "PATCH", "/api/v1/endpoints/1", `{"is_active":false}`, access{403, 200, 200}},
		{"rotate secret", "POST", "/api/v1/endpoints/1/rotate-secret", "", access{403, 200, 200}},
		{"list deliveries", "GET", "/api/v1/deliveries", "", access{200, 200, 200}},
		{"get delivery", "GET", "/api/v1/deliveries/5", "", access{200, 200, 200}},
		{"retry delivery", "POST", "/api/v1/deliveries/5/retry", "", access{403, 200, 200}},
		{"dashboard", "GET", "/api/v1/dashboard", "", access{200, 200, 200}},
		{"list api keys", "GET", "/api/v1/api-keys", "", access{403, 403, 200}},
		{"create api key", "POST", "/api/v1/api-keys", `{"name":"k"}`, access{403, 403, 201}},
		{"update api key", "PATCH", "/api/v1/api-keys/1", `{"is_active":false}`, access{403, 403, 200}},
		{"audit log", "GET", "/api/v1/audit-log", "", access{403, 403, 200}},
	}
	for _, c := range cases {
		for role, want := range map[string]int{"viewer@example.com": c.want.viewer, "operator@example.com": c.want.operator, "admin@example.com": c.want.admin} {
			if got := env.as(t, role, c.method, c.path, c.body).Code; got != want {
				t.Errorf("%s as %s: %d, want %d", c.name, role, got, want)
			}
		}
	}
}

func TestMutationsRequireTheCSRFHeader(t *testing.T) {
	env := newManageEnv(t)
	cookie := env.login(t, "admin@example.com")
	for _, route := range []struct{ method, path, body string }{
		{"POST", "/api/v1/endpoints", createBody},
		{"POST", "/api/v1/deliveries/5/retry", ""},
		{"POST", "/api/v1/api-keys", `{"name":"k"}`},
	} {
		if code := env.do(call{route.method, route.path, route.body, cookie, false}).Code; code != http.StatusForbidden {
			t.Errorf("%s %s without the CSRF header: %d, want 403", route.method, route.path, code)
		}
	}
	if len(env.endpoints.items) != 0 || len(env.keys.keys) != 0 {
		t.Fatal("nothing may be created without the CSRF header")
	}
}

func TestEndpointSecretIsShownOnlyOnceAndNeverCached(t *testing.T) {
	env := newManageEnv(t)
	created := env.as(t, "operator@example.com", "POST", "/api/v1/endpoints", createBody)
	if created.Code != http.StatusCreated || created.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("create: %d %v", created.Code, created.Header())
	}
	var body struct {
		ID         int64    `json:"id"`
		Secret     string   `json:"secret"`
		EventTypes []string `json:"event_types"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &body); err != nil || !strings.HasPrefix(body.Secret, "whsec_") || body.EventTypes[0] != "order.paid" {
		t.Fatalf("unexpected body %s (%v)", created.Body, err)
	}
	if env.endpoints.secrets[body.ID] != body.Secret {
		t.Fatal("the returned secret must be the stored one")
	}

	for _, path := range []string{"/api/v1/endpoints", "/api/v1/endpoints/1"} {
		if strings.Contains(env.as(t, "admin@example.com", "GET", path, "").Body.String(), "secret") {
			t.Errorf("GET %s must never expose the secret", path)
		}
	}

	rotated := env.as(t, "operator@example.com", "POST", "/api/v1/endpoints/1/rotate-secret", "")
	var after struct {
		Secret string `json:"secret"`
	}
	_ = json.Unmarshal(rotated.Body.Bytes(), &after)
	if rotated.Code != http.StatusOK || after.Secret == "" || after.Secret == body.Secret || rotated.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("rotation: %d %s", rotated.Code, rotated.Body)
	}
}

func TestEndpointValidationAndErrors(t *testing.T) {
	env := newManageEnv(t)
	for name, body := range map[string]string{
		"bad scheme":    `{"url":"ftp://example.com","event_types":["a"]}`,
		"private host":  `{"url":"http://127.0.0.1/hook","event_types":["a"]}`,
		"no types":      `{"url":"https://example.com","event_types":[]}`,
		"short secret":  `{"url":"https://example.com","event_types":["a"],"secret":"x"}`,
		"credentials":   `{"url":"https://u:p@example.com","event_types":["a"]}`,
		"empty request": `{}`,
	} {
		recorder := env.as(t, "admin@example.com", "POST", "/api/v1/endpoints", body)
		if recorder.Code != http.StatusUnprocessableEntity || !strings.Contains(recorder.Body.String(), `"code":"validation_error"`) {
			t.Errorf("%s: %d %s", name, recorder.Code, recorder.Body)
		}
	}
	if len(env.endpoints.items) != 0 {
		t.Fatal("invalid endpoints reached the store")
	}
	for name, body := range map[string]string{
		"unknown field": `{"url":"https://example.com","event_types":["a"],"extra":1}`,
		"not json":      `nope`,
		"trailing data": createBody + `{"x":1}`,
	} {
		if code := env.as(t, "admin@example.com", "POST", "/api/v1/endpoints", body).Code; code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
	if code := env.as(t, "admin@example.com", "PATCH", "/api/v1/endpoints/1", `{"is_active":false}`).Code; code != http.StatusNotFound {
		t.Errorf("patching a missing endpoint: %d, want 404", code)
	}
	for _, path := range []string{"/api/v1/endpoints/abc", "/api/v1/endpoints/0", "/api/v1/endpoints/-3", "/api/v1/endpoints/99"} {
		if code := env.as(t, "admin@example.com", "GET", path, "").Code; code != http.StatusNotFound {
			t.Errorf("GET %s: %d, want 404", path, code)
		}
	}
	env.as(t, "admin@example.com", "POST", "/api/v1/endpoints", createBody)
	if code := env.as(t, "admin@example.com", "PATCH", "/api/v1/endpoints/1", `{}`).Code; code != http.StatusUnprocessableEntity {
		t.Errorf("an empty patch must be rejected: %d", code)
	}
	if code := env.as(t, "admin@example.com", "GET", "/api/v1/endpoints?is_active=maybe", "").Code; code != http.StatusUnprocessableEntity {
		t.Errorf("bad is_active filter: %d", code)
	}
}

func TestEndpointPartialUpdate(t *testing.T) {
	env := newManageEnv(t)
	env.as(t, "admin@example.com", "POST", "/api/v1/endpoints", createBody)
	recorder := env.as(t, "admin@example.com", "PATCH", "/api/v1/endpoints/1", `{"is_active":false}`)
	var body struct {
		URL      string `json:"url"`
		IsActive bool   `json:"is_active"`
	}
	_ = json.Unmarshal(recorder.Body.Bytes(), &body)
	if recorder.Code != 200 || body.IsActive || body.URL != "https://example.com/hook" {
		t.Fatalf("partial update: %d %s", recorder.Code, recorder.Body)
	}
	env.as(t, "admin@example.com", "GET", "/api/v1/endpoints?is_active=true", "")
	if env.endpoints.filter.IsActive == nil || !*env.endpoints.filter.IsActive {
		t.Fatal("the is_active filter must reach the store")
	}
}

func TestDeliveryFiltersAndPagination(t *testing.T) {
	env := newManageEnv(t)
	recorder := env.as(t, "viewer@example.com", "GET",
		"/api/v1/deliveries?status=dead&endpoint_id=3&event_type=order.paid&from=2026-01-01T00:00:00Z&to=2026-02-01T00:00:00Z&page=2&page_size=500", "")
	if recorder.Code != 200 {
		t.Fatalf("%d %s", recorder.Code, recorder.Body)
	}
	filter := env.history.filter
	if filter.Status != "dead" || filter.EndpointID != 3 || filter.EventType != "order.paid" || filter.From == nil || filter.To == nil {
		t.Fatalf("filters were not passed through: %+v", filter)
	}
	if env.history.params != (page.Params{Page: 2, Size: 100}) {
		t.Fatalf("page size must be capped: %+v", env.history.params)
	}
	var body struct {
		Items    []map[string]any `json:"items"`
		Total    int              `json:"total"`
		Page     int              `json:"page"`
		PageSize int              `json:"page_size"`
	}
	_ = json.Unmarshal(recorder.Body.Bytes(), &body)
	if len(body.Items) != 1 || body.Total != 1 || body.Page != 2 || body.PageSize != 100 || body.Items[0]["endpoint_url"] != "https://example.com" {
		t.Fatalf("unexpected list body: %s", recorder.Body)
	}

	for _, query := range []string{"status=weird", "endpoint_id=abc", "endpoint_id=-1", "from=yesterday", "to=2026-13-40", "from=2026-02-01T00:00:00Z&to=2026-01-01T00:00:00Z"} {
		if code := env.as(t, "viewer@example.com", "GET", "/api/v1/deliveries?"+query, "").Code; code != http.StatusUnprocessableEntity {
			t.Errorf("?%s: %d, want 422", query, code)
		}
	}
}

func TestDeliveryDetailRetryAndDashboard(t *testing.T) {
	env := newManageEnv(t)
	detail := env.as(t, "viewer@example.com", "GET", "/api/v1/deliveries/5", "")
	var body struct {
		Payload    map[string]int   `json:"payload"`
		AttemptLog []map[string]any `json:"attempt_log"`
		Attempts   int              `json:"attempts"`
	}
	if err := json.Unmarshal(detail.Body.Bytes(), &body); err != nil || body.Payload["order"] != 42 || len(body.AttemptLog) != 1 || body.Attempts != 1 {
		t.Fatalf("detail: %s (%v)", detail.Body, err)
	}
	if code := env.as(t, "viewer@example.com", "GET", "/api/v1/deliveries/99", "").Code; code != 404 {
		t.Errorf("missing delivery: %d", code)
	}

	if retried := env.as(t, "operator@example.com", "POST", "/api/v1/deliveries/5/retry", ""); retried.Code != 200 || !strings.Contains(retried.Body.String(), `"status":"pending"`) {
		t.Errorf("retry: %d %s", retried.Code, retried.Body)
	}
	conflict := env.as(t, "operator@example.com", "POST", "/api/v1/deliveries/6/retry", "")
	if conflict.Code != http.StatusConflict || !strings.Contains(conflict.Body.String(), `"code":"not_retryable"`) {
		t.Errorf("non-retryable: %d %s", conflict.Code, conflict.Body)
	}
	if code := env.as(t, "operator@example.com", "POST", "/api/v1/deliveries/99/retry", "").Code; code != 404 {
		t.Errorf("retry of a missing delivery: %d", code)
	}

	dash := env.as(t, "viewer@example.com", "GET", "/api/v1/dashboard", "")
	var stats struct {
		ByStatus map[string]int `json:"by_status"`
		Dead     int            `json:"dead"`
		Rate     *float64       `json:"success_rate_24h"`
	}
	_ = json.Unmarshal(dash.Body.Bytes(), &stats)
	if stats.Dead != 2 || stats.ByStatus["delivered"] != 3 || stats.ByStatus["pending"] != 0 || stats.Rate == nil || *stats.Rate != 0.75 {
		t.Fatalf("dashboard: %s", dash.Body)
	}
}

func TestAPIKeyIsShownOnlyOnce(t *testing.T) {
	env := newManageEnv(t)
	created := env.as(t, "admin@example.com", "POST", "/api/v1/api-keys", `{"name":"billing"}`)
	var body struct {
		ID     int64  `json:"id"`
		Key    string `json:"key"`
		Prefix string `json:"prefix"`
	}
	_ = json.Unmarshal(created.Body.Bytes(), &body)
	if created.Code != 201 || !strings.HasPrefix(body.Key, "hl_") || body.Prefix != body.Key[:8] || created.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	listed := env.as(t, "admin@example.com", "GET", "/api/v1/api-keys", "").Body.String()
	if strings.Contains(listed, body.Key) || strings.Contains(listed, `"key"`) {
		t.Fatalf("the list must not contain the full key: %s", listed)
	}
	if code := env.as(t, "admin@example.com", "POST", "/api/v1/api-keys", `{"name":"  "}`).Code; code != 422 {
		t.Errorf("blank name: %d", code)
	}
	off := env.as(t, "admin@example.com", "PATCH", "/api/v1/api-keys/1", `{"is_active":false}`)
	if off.Code != 200 || !strings.Contains(off.Body.String(), `"is_active":false`) {
		t.Errorf("deactivate: %d %s", off.Code, off.Body)
	}
	if code := env.as(t, "admin@example.com", "PATCH", "/api/v1/api-keys/1", `{}`).Code; code != 422 {
		t.Errorf("missing is_active: %d", code)
	}
	if code := env.as(t, "admin@example.com", "PATCH", "/api/v1/api-keys/77", `{"is_active":true}`).Code; code != 404 {
		t.Errorf("unknown key: %d", code)
	}
}

func TestAuditLogFilters(t *testing.T) {
	env := newManageEnv(t)
	recorder := env.as(t, "admin@example.com", "GET", "/api/v1/audit-log?actor_id=2&entity_type=endpoint&action=endpoint.create&from=2026-01-01T00:00:00Z", "")
	if recorder.Code != 200 || !strings.Contains(recorder.Body.String(), `"actor_email":"admin@example.com"`) {
		t.Fatalf("%d %s", recorder.Code, recorder.Body)
	}
	if f := env.audit.filter; f.ActorID != 2 || f.EntityType != "endpoint" || f.Action != "endpoint.create" || f.From == nil {
		t.Fatalf("filters were not passed through: %+v", f)
	}
	if code := env.as(t, "admin@example.com", "GET", "/api/v1/audit-log?actor_id=x", "").Code; code != 422 {
		t.Errorf("bad actor_id: %d", code)
	}
}

func TestEventsRejectTrailingData(t *testing.T) {
	handler := newTestHandler(readyOK)
	body := `{"type":"order.paid","payload":{"id":1}}{"type":"x","payload":{}}`
	if recorder := do(handler, "POST", "/api/v1/events", "hl_valid", body); recorder.Code != http.StatusBadRequest {
		t.Fatalf("trailing data: %d %s", recorder.Code, recorder.Body)
	}
	if recorder := do(handler, "POST", "/api/v1/events", "hl_valid", `{"type":"order.paid","payload":{"id":1}}`+"\n"); recorder.Code != http.StatusCreated {
		t.Fatalf("a trailing newline is fine: %d %s", recorder.Code, recorder.Body)
	}
}
