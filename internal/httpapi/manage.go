package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"hookline/internal/apikey"
	"hookline/internal/audit"
	"hookline/internal/delivery"
	"hookline/internal/endpoint"
	"hookline/internal/page"
	"hookline/internal/user"
)

type listResponse[T any] struct {
	Items    []T `json:"items"`
	Total    int `json:"total"`
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
}

func newList[T any](items []T, total int, params page.Params) listResponse[T] {
	if items == nil {
		items = []T{}
	}
	return listResponse[T]{Items: items, Total: total, Page: params.Page, PageSize: params.Size}
}

var (
	writers = []user.Role{user.RoleAdmin, user.RoleOperator}
	admins  = []user.Role{user.RoleAdmin}
)

func (s *server) registerManagementRoutes(mux *http.ServeMux) {
	if s.deps.Endpoints != nil {
		mux.HandleFunc("GET /api/v1/endpoints", s.protected(s.listEndpoints))
		mux.HandleFunc("POST /api/v1/endpoints", s.protected(s.createEndpoint, writers...))
		mux.HandleFunc("GET /api/v1/endpoints/{id}", s.protected(s.getEndpoint))
		mux.HandleFunc("PATCH /api/v1/endpoints/{id}", s.protected(s.updateEndpoint, writers...))
		mux.HandleFunc("POST /api/v1/endpoints/{id}/rotate-secret", s.protected(s.rotateEndpointSecret, writers...))
	}
	if s.deps.Deliveries != nil {
		mux.HandleFunc("GET /api/v1/deliveries", s.protected(s.listDeliveries))
		mux.HandleFunc("GET /api/v1/deliveries/{id}", s.protected(s.getDelivery))
		mux.HandleFunc("POST /api/v1/deliveries/{id}/retry", s.protected(s.retryDelivery, writers...))
		mux.HandleFunc("GET /api/v1/dashboard", s.protected(s.dashboard))
	}
	if s.deps.APIKeys != nil {
		mux.HandleFunc("GET /api/v1/api-keys", s.protected(s.listAPIKeys, admins...))
		mux.HandleFunc("POST /api/v1/api-keys", s.protected(s.createAPIKey, admins...))
		mux.HandleFunc("PATCH /api/v1/api-keys/{id}", s.protected(s.updateAPIKey, admins...))
	}
	if s.deps.Audit != nil {
		mux.HandleFunc("GET /api/v1/audit-log", s.protected(s.listAudit, admins...))
	}
}

// pathID читає числовий {id} з адреси. Некоректний ідентифікатор відповідає 404, як і неіснуючий.
func pathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "not_found", name+" not found")
		return 0, false
	}
	return id, true
}

func parseTime(w http.ResponseWriter, r *http.Request, name string) (*time.Time, bool) {
	value := r.URL.Query().Get(name)
	if value == "" {
		return nil, true
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", name+" must be an RFC 3339 timestamp")
		return nil, false
	}
	return &parsed, true
}

func parsePositiveID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	value := r.URL.Query().Get(name)
	if value == "" {
		return 0, true
	}
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", name+" must be a positive integer")
		return 0, false
	}
	return id, true
}

// writeDomainError переводить помилки доменних пакетів у відповіді API.
func (s *server) writeDomainError(w http.ResponseWriter, err error) {
	var endpointInvalid *endpoint.ValidationError
	var keyInvalid *apikey.ValidationError
	var filterInvalid *delivery.FilterError
	switch {
	case errors.As(err, &endpointInvalid):
		writeError(w, http.StatusUnprocessableEntity, "validation_error", endpointInvalid.Message)
	case errors.As(err, &keyInvalid):
		writeError(w, http.StatusUnprocessableEntity, "validation_error", keyInvalid.Message)
	case errors.As(err, &filterInvalid):
		writeError(w, http.StatusUnprocessableEntity, "validation_error", filterInvalid.Message)
	case errors.Is(err, endpoint.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "endpoint not found")
	case errors.Is(err, delivery.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "delivery not found")
	case errors.Is(err, delivery.ErrNotRetryable):
		writeError(w, http.StatusConflict, "not_retryable", "only failed or dead deliveries can be retried")
	case errors.Is(err, apikey.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "api key not found")
	default:
		s.internalError(w, err)
	}
}

// writeSecret відповідає на запит, що повертає секрет: такі відповіді не кешуються.
func writeSecret(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, body)
}

// ---- Підписки ----

type endpointResponse struct {
	ID          int64     `json:"id"`
	URL         string    `json:"url"`
	Description string    `json:"description"`
	EventTypes  []string  `json:"event_types"`
	IsActive    bool      `json:"is_active"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type endpointWithSecret struct {
	endpointResponse
	Secret string `json:"secret"`
}

func toEndpointResponse(e endpoint.Endpoint) endpointResponse {
	types := e.EventTypes
	if types == nil {
		types = []string{}
	}
	return endpointResponse{ID: e.ID, URL: e.URL, Description: e.Description, EventTypes: types, IsActive: e.IsActive, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt}
}

func (s *server) listEndpoints(w http.ResponseWriter, r *http.Request, _ user.User) {
	var filter endpoint.Filter
	switch r.URL.Query().Get("is_active") {
	case "":
	case "true":
		active := true
		filter.IsActive = &active
	case "false":
		active := false
		filter.IsActive = &active
	default:
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "is_active must be true or false")
		return
	}
	params := page.Parse(r.URL.Query())
	items, total, err := s.deps.Endpoints.List(r.Context(), filter, params)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	responses := make([]endpointResponse, 0, len(items))
	for _, item := range items {
		responses = append(responses, toEndpointResponse(item))
	}
	writeJSON(w, http.StatusOK, newList(responses, total, params))
}

func (s *server) getEndpoint(w http.ResponseWriter, r *http.Request, _ user.User) {
	id, ok := pathID(w, r, "endpoint")
	if !ok {
		return
	}
	found, err := s.deps.Endpoints.Get(r.Context(), id)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toEndpointResponse(found))
}

type createEndpointRequest struct {
	URL         string   `json:"url"`
	Description string   `json:"description"`
	EventTypes  []string `json:"event_types"`
	Secret      string   `json:"secret"`
}

func (s *server) createEndpoint(w http.ResponseWriter, r *http.Request, actor user.User) {
	var request createEndpointRequest
	if !decodeBody(w, r, &request) {
		return
	}
	created, secret, err := s.deps.Endpoints.Create(r.Context(), actor.ID, endpoint.Input{
		URL: request.URL, Description: request.Description, EventTypes: request.EventTypes, Secret: request.Secret,
	})
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeSecret(w, http.StatusCreated, endpointWithSecret{toEndpointResponse(created), secret})
}

type updateEndpointRequest struct {
	URL         *string   `json:"url"`
	Description *string   `json:"description"`
	EventTypes  *[]string `json:"event_types"`
	IsActive    *bool     `json:"is_active"`
}

func (s *server) updateEndpoint(w http.ResponseWriter, r *http.Request, actor user.User) {
	id, ok := pathID(w, r, "endpoint")
	if !ok {
		return
	}
	var request updateEndpointRequest
	if !decodeBody(w, r, &request) {
		return
	}
	updated, err := s.deps.Endpoints.Update(r.Context(), actor.ID, id, endpoint.Patch{
		URL: request.URL, Description: request.Description, EventTypes: request.EventTypes, IsActive: request.IsActive,
	})
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toEndpointResponse(updated))
}

func (s *server) rotateEndpointSecret(w http.ResponseWriter, r *http.Request, actor user.User) {
	id, ok := pathID(w, r, "endpoint")
	if !ok {
		return
	}
	updated, secret, err := s.deps.Endpoints.RotateSecret(r.Context(), actor.ID, id)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeSecret(w, http.StatusOK, endpointWithSecret{toEndpointResponse(updated), secret})
}

// ---- Доставки ----

type deliveryResponse struct {
	ID             int64      `json:"id"`
	EventID        int64      `json:"event_id"`
	EndpointID     int64      `json:"endpoint_id"`
	EventType      string     `json:"event_type"`
	EndpointURL    string     `json:"endpoint_url"`
	Status         string     `json:"status"`
	Attempts       int        `json:"attempts"`
	NextAttemptAt  time.Time  `json:"next_attempt_at"`
	LastStatusCode *int       `json:"last_status_code"`
	LastError      *string    `json:"last_error"`
	DeliveredAt    *time.Time `json:"delivered_at"`
	CreatedAt      time.Time  `json:"created_at"`
}

type attemptResponse struct {
	ID           int64     `json:"id"`
	Number       int       `json:"attempt_number"`
	StatusCode   *int      `json:"status_code"`
	ResponseBody *string   `json:"response_body"`
	Error        *string   `json:"error"`
	DurationMs   int       `json:"duration_ms"`
	CreatedAt    time.Time `json:"created_at"`
}

type deliveryDetailResponse struct {
	deliveryResponse
	Payload    rawJSON           `json:"payload"`
	AttemptLog []attemptResponse `json:"attempt_log"`
}

type rawJSON []byte

func (r rawJSON) MarshalJSON() ([]byte, error) {
	if len(r) == 0 {
		return []byte("null"), nil
	}
	return r, nil
}

func toDeliveryResponse(d delivery.Summary) deliveryResponse {
	return deliveryResponse{
		ID: d.ID, EventID: d.EventID, EndpointID: d.EndpointID, EventType: d.EventType, EndpointURL: d.EndpointURL,
		Status: d.Status, Attempts: d.Attempts, NextAttemptAt: d.NextAttemptAt, LastStatusCode: d.LastStatusCode,
		LastError: d.LastError, DeliveredAt: d.DeliveredAt, CreatedAt: d.CreatedAt,
	}
}

func (s *server) listDeliveries(w http.ResponseWriter, r *http.Request, _ user.User) {
	query := r.URL.Query()
	endpointID, ok := parsePositiveID(w, r, "endpoint_id")
	if !ok {
		return
	}
	from, ok := parseTime(w, r, "from")
	if !ok {
		return
	}
	to, ok := parseTime(w, r, "to")
	if !ok {
		return
	}
	params := page.Parse(query)
	items, total, err := s.deps.Deliveries.List(r.Context(), delivery.Filter{
		Status: query.Get("status"), EndpointID: endpointID, EventType: query.Get("event_type"), From: from, To: to,
	}, params)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	responses := make([]deliveryResponse, 0, len(items))
	for _, item := range items {
		responses = append(responses, toDeliveryResponse(item))
	}
	writeJSON(w, http.StatusOK, newList(responses, total, params))
}

func (s *server) getDelivery(w http.ResponseWriter, r *http.Request, _ user.User) {
	id, ok := pathID(w, r, "delivery")
	if !ok {
		return
	}
	found, err := s.deps.Deliveries.Get(r.Context(), id)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	attempts := make([]attemptResponse, 0, len(found.Log))
	for _, attempt := range found.Log {
		attempts = append(attempts, attemptResponse{
			ID: attempt.ID, Number: attempt.Number, StatusCode: attempt.StatusCode, ResponseBody: attempt.ResponseBody,
			Error: attempt.Error, DurationMs: attempt.DurationMs, CreatedAt: attempt.CreatedAt,
		})
	}
	writeJSON(w, http.StatusOK, deliveryDetailResponse{toDeliveryResponse(found.Summary), rawJSON(found.Payload), attempts})
}

func (s *server) retryDelivery(w http.ResponseWriter, r *http.Request, actor user.User) {
	id, ok := pathID(w, r, "delivery")
	if !ok {
		return
	}
	updated, err := s.deps.Deliveries.Retry(r.Context(), actor.ID, id)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toDeliveryResponse(updated))
}

type dashboardResponse struct {
	ByStatus      map[string]int `json:"by_status"`
	Dead          int            `json:"dead"`
	Attempts24h   int            `json:"attempts_24h"`
	SuccessRate24 *float64       `json:"success_rate_24h"`
}

func (s *server) dashboard(w http.ResponseWriter, r *http.Request, _ user.User) {
	stats, err := s.deps.Deliveries.Stats(r.Context())
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, dashboardResponse{
		ByStatus: stats.ByStatus, Dead: stats.ByStatus[delivery.StatusDead], Attempts24h: stats.Attempts24h, SuccessRate24: stats.SuccessRate24,
	})
}

// ---- API-ключі ----

type apiKeyResponse struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	IsActive   bool       `json:"is_active"`
	LastUsedAt *time.Time `json:"last_used_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

type apiKeyWithSecret struct {
	apiKeyResponse
	Key string `json:"key"`
}

func toAPIKeyResponse(k apikey.Key) apiKeyResponse {
	return apiKeyResponse{ID: k.ID, Name: k.Name, Prefix: k.Prefix, IsActive: k.IsActive, LastUsedAt: k.LastUsedAt, CreatedAt: k.CreatedAt}
}

func (s *server) listAPIKeys(w http.ResponseWriter, r *http.Request, _ user.User) {
	keys, err := s.deps.APIKeys.List(r.Context())
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	items := make([]apiKeyResponse, 0, len(keys))
	for _, key := range keys {
		items = append(items, toAPIKeyResponse(key))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *server) createAPIKey(w http.ResponseWriter, r *http.Request, actor user.User) {
	var request struct {
		Name string `json:"name"`
	}
	if !decodeBody(w, r, &request) {
		return
	}
	created, plain, err := s.deps.APIKeys.Create(r.Context(), actor.ID, request.Name)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeSecret(w, http.StatusCreated, apiKeyWithSecret{toAPIKeyResponse(created), plain})
}

func (s *server) updateAPIKey(w http.ResponseWriter, r *http.Request, actor user.User) {
	id, ok := pathID(w, r, "api key")
	if !ok {
		return
	}
	var request struct {
		IsActive *bool `json:"is_active"`
	}
	if !decodeBody(w, r, &request) {
		return
	}
	if request.IsActive == nil {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "is_active is required")
		return
	}
	updated, err := s.deps.APIKeys.SetActive(r.Context(), actor.ID, id, *request.IsActive)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toAPIKeyResponse(updated))
}

// ---- Журнал дій ----

type auditResponse struct {
	ID         int64     `json:"id"`
	ActorID    *int64    `json:"actor_id"`
	ActorEmail *string   `json:"actor_email"`
	EntityType string    `json:"entity_type"`
	EntityID   *int64    `json:"entity_id"`
	Action     string    `json:"action"`
	Payload    rawJSON   `json:"payload"`
	CreatedAt  time.Time `json:"created_at"`
}

func (s *server) listAudit(w http.ResponseWriter, r *http.Request, _ user.User) {
	query := r.URL.Query()
	actorID, ok := parsePositiveID(w, r, "actor_id")
	if !ok {
		return
	}
	from, ok := parseTime(w, r, "from")
	if !ok {
		return
	}
	to, ok := parseTime(w, r, "to")
	if !ok {
		return
	}
	params := page.Parse(query)
	entries, total, err := s.deps.Audit.ListAudit(r.Context(), audit.Filter{
		ActorID: actorID, EntityType: query.Get("entity_type"), Action: query.Get("action"), From: from, To: to,
	}, params)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	items := make([]auditResponse, 0, len(entries))
	for _, entry := range entries {
		items = append(items, auditResponse{
			ID: entry.ID, ActorID: entry.ActorID, ActorEmail: entry.ActorEmail, EntityType: entry.EntityType,
			EntityID: entry.EntityID, Action: entry.Action, Payload: rawJSON(entry.Payload), CreatedAt: entry.CreatedAt,
		})
	}
	writeJSON(w, http.StatusOK, newList(items, total, params))
}
