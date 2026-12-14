package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"hookline/internal/apikey"
	"hookline/internal/audit"
	"hookline/internal/delivery"
	"hookline/internal/endpoint"
	"hookline/internal/event"
	"hookline/internal/user"
)

const maxBodyBytes = event.MaxPayloadBytes + 4096

type Deps struct {
	Logger  *slog.Logger
	Events  *event.Service
	Ready   func(context.Context) error
	Metrics http.Handler
	OnEvent func(duplicate bool)

	Users        *user.Service
	Endpoints    *endpoint.Service
	Deliveries   *delivery.History
	APIKeys      *apikey.Service
	Audit        audit.Reader
	JWTSecret    []byte
	TokenTTL     time.Duration
	CookieSecure bool
	Now          func() time.Time
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func NewHandler(deps Deps) http.Handler {
	server := &server{deps: deps}
	server.limiter = newLoginLimiter(maxLoginFailures, loginFailureReset, server.now)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health/live", server.live)
	mux.HandleFunc("GET /health/ready", server.ready)
	mux.HandleFunc("POST /api/v1/events", server.acceptEvent)
	if deps.Users != nil {
		server.registerAuthRoutes(mux)
		server.registerManagementRoutes(mux)
	}
	if deps.Metrics != nil {
		mux.Handle("GET /metrics", deps.Metrics)
	}
	return logRequests(deps.Logger, mux)
}

type server struct {
	deps    Deps
	limiter *loginLimiter
}

func (s *server) live(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *server) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.deps.Ready(ctx); err != nil {
		s.deps.Logger.Error("readiness check failed", "error", err)
		writeError(w, http.StatusServiceUnavailable, "not_ready", "dependency is unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type eventRequest struct {
	Type           string          `json:"type"`
	Payload        json.RawMessage `json:"payload"`
	IdempotencyKey string          `json:"idempotency_key"`
}

type eventResponse struct {
	EventID    int64 `json:"event_id"`
	Deliveries int   `json:"deliveries"`
	Duplicate  bool  `json:"duplicate"`
}

func (s *server) acceptEvent(w http.ResponseWriter, r *http.Request) {
	key, ok := bearerToken(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "API key is required")
		return
	}
	apiKeyID, err := s.deps.Events.Authenticate(r.Context(), key)
	if errors.Is(err, event.ErrUnauthorized) {
		writeError(w, http.StatusUnauthorized, "unauthorized", "API key is invalid")
		return
	}
	if err != nil {
		s.internalError(w, err)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var request eventRequest
	if err := decoder.Decode(&request); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "request body is too large")
			return
		}
		writeError(w, http.StatusBadRequest, "bad_request", "request body must be valid JSON")
		return
	}
	if !onlyOneDocument(decoder) {
		writeError(w, http.StatusBadRequest, "bad_request", "request body must contain a single JSON document")
		return
	}

	result, err := s.deps.Events.Accept(r.Context(), event.Input{
		APIKeyID:       apiKeyID,
		Type:           request.Type,
		Payload:        request.Payload,
		IdempotencyKey: request.IdempotencyKey,
	})
	var validation *event.ValidationError
	switch {
	case errors.As(err, &validation):
		writeError(w, http.StatusUnprocessableEntity, "validation_error", validation.Message)
	case errors.Is(err, event.ErrPayloadTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "payload must not exceed 256 KB")
	case err != nil:
		s.internalError(w, err)
	default:
		if s.deps.OnEvent != nil {
			s.deps.OnEvent(result.Duplicate)
		}
		status := http.StatusCreated
		if result.Duplicate {
			status = http.StatusOK
		}
		writeJSON(w, status, eventResponse{EventID: result.EventID, Deliveries: result.Deliveries, Duplicate: result.Duplicate})
	}
}

func (s *server) internalError(w http.ResponseWriter, err error) {
	s.deps.Logger.Error("request failed", "error", err)
	writeError(w, http.StatusInternalServerError, "internal_error", "internal server error")
}

func bearerToken(r *http.Request) (string, bool) {
	header := r.Header.Get("Authorization")
	token, found := strings.CutPrefix(header, "Bearer ")
	token = strings.TrimSpace(token)
	return token, found && token != ""
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"code": code, "message": message})
}

func logRequests(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(recorder, r)
		logger.Info("request", "method", r.Method, "path", r.URL.Path, "status", recorder.status, "duration", time.Since(start))
	})
}
