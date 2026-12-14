package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"hookline/internal/auth"
	"hookline/internal/user"
)

const (
	sessionCookie     = "hookline_session"
	csrfHeader        = "X-Requested-With"
	csrfValue         = "hookline"
	maxAuthBodyBytes  = 1 << 16
	maxLoginFailures  = 5
	loginFailureReset = 15 * time.Minute
)

type userResponse struct {
	ID        int64     `json:"id"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	IsActive  bool      `json:"is_active"`
	CreatedAt time.Time `json:"created_at"`
}

func toUserResponse(u user.User) userResponse {
	return userResponse{ID: u.ID, Email: u.Email, Role: string(u.Role), IsActive: u.IsActive, CreatedAt: u.CreatedAt}
}

func (s *server) registerAuthRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/auth/login", s.login)
	mux.HandleFunc("POST /api/v1/auth/logout", s.logout)
	mux.HandleFunc("GET /api/v1/auth/me", s.protected(s.me))
	mux.HandleFunc("GET /api/v1/users", s.protected(s.listUsers, user.RoleAdmin))
	mux.HandleFunc("POST /api/v1/users", s.protected(s.createUser, user.RoleAdmin))
	mux.HandleFunc("PATCH /api/v1/users/{id}", s.protected(s.updateUser, user.RoleAdmin))
}

type handlerWithUser func(http.ResponseWriter, *http.Request, user.User)

func (s *server) protected(handle handlerWithUser, roles ...user.Role) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		current, err := s.currentUser(r)
		switch {
		case errors.Is(err, errNoSession):
			writeError(w, http.StatusUnauthorized, "unauthorized", "authentication is required")
			return
		case err != nil:
			s.internalError(w, err)
			return
		}
		if !s.csrfAllowed(r) {
			writeError(w, http.StatusForbidden, "csrf_header_required", "X-Requested-With header is required")
			return
		}
		if len(roles) > 0 && !slices.Contains(roles, current.Role) {
			writeError(w, http.StatusForbidden, "forbidden", "insufficient permissions")
			return
		}
		handle(w, r, current)
	}
}

var errNoSession = errors.New("no valid session")

func (s *server) currentUser(r *http.Request) (user.User, error) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return user.User{}, errNoSession
	}
	claims, err := auth.ParseToken(s.deps.JWTSecret, cookie.Value, s.now())
	if err != nil {
		return user.User{}, errNoSession
	}
	found, err := s.deps.Users.Get(r.Context(), claims.Subject)
	if errors.Is(err, user.ErrNotFound) {
		return user.User{}, errNoSession
	}
	if err != nil {
		return user.User{}, err
	}
	if !found.IsActive {
		return user.User{}, errNoSession
	}
	return found, nil
}

func (s *server) csrfAllowed(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	return r.Header.Get(csrfHeader) == csrfValue
}

func (s *server) now() time.Time {
	if s.deps.Now != nil {
		return s.deps.Now()
	}
	return time.Now()
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	if !s.csrfAllowed(r) {
		writeError(w, http.StatusForbidden, "csrf_header_required", "X-Requested-With header is required")
		return
	}
	var request loginRequest
	if !decodeBody(w, r, &request) {
		return
	}

	key := strings.ToLower(strings.TrimSpace(request.Email)) + "|" + clientIP(r)
	if allowed, wait := s.limiter.Allow(key); !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		writeError(w, http.StatusTooManyRequests, "too_many_attempts", "too many failed login attempts, try again later")
		return
	}

	found, err := s.deps.Users.Login(r.Context(), request.Email, request.Password)
	if errors.Is(err, user.ErrInvalidCredentials) {
		s.limiter.Fail(key)
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "email or password is incorrect")
		return
	}
	if err != nil {
		s.internalError(w, err)
		return
	}
	s.limiter.Reset(key)

	issued := s.now()
	token, err := auth.SignToken(s.deps.JWTSecret, auth.Claims{
		Subject:   found.ID,
		IssuedAt:  issued.Unix(),
		ExpiresAt: issued.Add(s.deps.TokenTTL).Unix(),
	})
	if err != nil {
		s.internalError(w, err)
		return
	}
	http.SetCookie(w, s.sessionCookie(token, int(s.deps.TokenTTL.Seconds())))
	writeJSON(w, http.StatusOK, toUserResponse(found))
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if !s.csrfAllowed(r) {
		writeError(w, http.StatusForbidden, "csrf_header_required", "X-Requested-With header is required")
		return
	}
	http.SetCookie(w, s.sessionCookie("", -1))
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) sessionCookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     sessionCookie,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   s.deps.CookieSecure,
		SameSite: http.SameSiteStrictMode,
	}
}

func (s *server) me(w http.ResponseWriter, _ *http.Request, current user.User) {
	writeJSON(w, http.StatusOK, toUserResponse(current))
}

func (s *server) listUsers(w http.ResponseWriter, r *http.Request, _ user.User) {
	users, err := s.deps.Users.List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	items := make([]userResponse, 0, len(users))
	for _, u := range users {
		items = append(items, toUserResponse(u))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

type createUserRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Role     string `json:"role"`
}

func (s *server) createUser(w http.ResponseWriter, r *http.Request, actor user.User) {
	var request createUserRequest
	if !decodeBody(w, r, &request) {
		return
	}
	created, err := s.deps.Users.Create(r.Context(), actor.ID, request.Email, request.Password, user.Role(request.Role))
	if err != nil {
		s.writeUserError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toUserResponse(created))
}

type updateUserRequest struct {
	Role     *string `json:"role"`
	IsActive *bool   `json:"is_active"`
}

func (s *server) updateUser(w http.ResponseWriter, r *http.Request, actor user.User) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "not_found", "user not found")
		return
	}
	var request updateUserRequest
	if !decodeBody(w, r, &request) {
		return
	}
	var role *user.Role
	if request.Role != nil {
		value := user.Role(*request.Role)
		role = &value
	}
	updated, err := s.deps.Users.Update(r.Context(), actor, id, role, request.IsActive)
	if err != nil {
		s.writeUserError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toUserResponse(updated))
}

func (s *server) writeUserError(w http.ResponseWriter, err error) {
	var validation *user.ValidationError
	switch {
	case errors.As(err, &validation):
		writeError(w, http.StatusUnprocessableEntity, "validation_error", validation.Message)
	case errors.Is(err, user.ErrEmailTaken):
		writeError(w, http.StatusConflict, "email_taken", "email is already registered")
	case errors.Is(err, user.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "user not found")
	case errors.Is(err, user.ErrSelfChange):
		writeError(w, http.StatusConflict, "self_change", "administrators cannot demote or deactivate themselves")
	default:
		s.internalError(w, err)
	}
}

func decodeBody(w http.ResponseWriter, r *http.Request, destination any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "request body is too large")
			return false
		}
		writeError(w, http.StatusBadRequest, "bad_request", "request body must be valid JSON")
		return false
	}
	if !onlyOneDocument(decoder) {
		writeError(w, http.StatusBadRequest, "bad_request", "request body must contain a single JSON document")
		return false
	}
	return true
}

// onlyOneDocument повертає false, якщо після першого JSON-документа в тілі є ще дані.
func onlyOneDocument(decoder *json.Decoder) bool {
	var extra json.RawMessage
	return decoder.Decode(&extra) == io.EOF
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
