package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"hookline/internal/auth"
	"hookline/internal/event"
	"hookline/internal/user"
)

type authHasher struct{}

func (authHasher) Hash(password string) (string, error) { return "hash:" + password, nil }
func (authHasher) Check(hash, password string) bool     { return hash == "hash:"+password }

type memoryUsers struct {
	users  map[int64]user.User
	hashes map[int64]string
	next   int64
}

func (m *memoryUsers) UserByEmail(_ context.Context, email string) (user.User, string, error) {
	for id, u := range m.users {
		if u.Email == email {
			return u, m.hashes[id], nil
		}
	}
	return user.User{}, "", user.ErrNotFound
}

func (m *memoryUsers) UserByID(_ context.Context, id int64) (user.User, error) {
	u, ok := m.users[id]
	if !ok {
		return user.User{}, user.ErrNotFound
	}
	return u, nil
}

func (m *memoryUsers) ListUsers(context.Context) ([]user.User, error) {
	var all []user.User
	for id := int64(1); id < m.next; id++ {
		all = append(all, m.users[id])
	}
	return all, nil
}

func (m *memoryUsers) CreateUser(_ context.Context, _ int64, email, hash string, role user.Role) (user.User, error) {
	for _, u := range m.users {
		if u.Email == email {
			return user.User{}, user.ErrEmailTaken
		}
	}
	u := user.User{ID: m.next, Email: email, Role: role, IsActive: true, CreatedAt: time.Unix(1_700_000_000, 0)}
	m.users[u.ID] = u
	m.hashes[u.ID] = hash
	m.next++
	return u, nil
}

func (m *memoryUsers) UpdateUser(_ context.Context, _ int64, id int64, role *user.Role, active *bool) (user.User, error) {
	u, ok := m.users[id]
	if !ok {
		return user.User{}, user.ErrNotFound
	}
	if role != nil {
		u.Role = *role
	}
	if active != nil {
		u.IsActive = *active
	}
	m.users[id] = u
	return u, nil
}

type authEnv struct {
	handler http.Handler
	users   *memoryUsers
	clock   *time.Time
}

var testSecret = []byte("0123456789abcdef0123456789abcdef")

func newAuthEnv(t *testing.T, secure bool) *authEnv {
	t.Helper()
	store := &memoryUsers{users: map[int64]user.User{}, hashes: map[int64]string{}, next: 1}
	service, err := user.NewService(store, authHasher{})
	if err != nil {
		t.Fatal(err)
	}
	for _, seed := range []struct {
		email string
		role  user.Role
	}{{"admin@example.com", user.RoleAdmin}, {"operator@example.com", user.RoleOperator}, {"viewer@example.com", user.RoleViewer}} {
		if _, err := service.Create(context.Background(), 0, seed.email, "password1", seed.role); err != nil {
			t.Fatal(err)
		}
	}
	clock := time.Unix(1_700_000_000, 0)
	eventStore := &fakeStore{keys: map[string]int64{}, seen: map[string]int64{}}
	handler := NewHandler(Deps{
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		Events:       event.NewService(eventStore),
		Ready:        func(context.Context) error { return nil },
		Users:        service,
		JWTSecret:    testSecret,
		TokenTTL:     time.Hour,
		CookieSecure: secure,
		Now:          func() time.Time { return clock },
	})
	return &authEnv{handler: handler, users: store, clock: &clock}
}

type call struct {
	method string
	path   string
	body   string
	cookie *http.Cookie
	csrf   bool
}

func (e *authEnv) do(c call) *httptest.ResponseRecorder {
	request := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
	request.RemoteAddr = "203.0.113.7:5555"
	if c.cookie != nil {
		request.AddCookie(c.cookie)
	}
	if c.csrf {
		request.Header.Set(csrfHeader, csrfValue)
	}
	recorder := httptest.NewRecorder()
	e.handler.ServeHTTP(recorder, request)
	return recorder
}

func (e *authEnv) login(t *testing.T, email string) *http.Cookie {
	t.Helper()
	recorder := e.do(call{http.MethodPost, "/api/v1/auth/login", `{"email":"` + email + `","password":"password1"}`, nil, true})
	if recorder.Code != http.StatusOK {
		t.Fatalf("login %s: %d %s", email, recorder.Code, recorder.Body)
	}
	for _, c := range recorder.Result().Cookies() {
		if c.Name == sessionCookie {
			return c
		}
	}
	t.Fatal("no session cookie")
	return nil
}

func TestLoginSetsHardenedCookie(t *testing.T) {
	env := newAuthEnv(t, true)
	cookie := env.login(t, "admin@example.com")

	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" || cookie.MaxAge != 3600 {
		t.Fatalf("unexpected cookie attributes: %+v", cookie)
	}
	claims, err := auth.ParseToken(testSecret, cookie.Value, *env.clock)
	if err != nil || claims.Subject != 1 {
		t.Fatalf("token: %+v %v", claims, err)
	}

	insecure := newAuthEnv(t, false).login(t, "admin@example.com")
	if insecure.Secure {
		t.Fatal("cookie must not be Secure when not configured")
	}
}

func TestLoginRejectsBadCredentialsWithoutLeaking(t *testing.T) {
	env := newAuthEnv(t, false)
	unknown := env.do(call{http.MethodPost, "/api/v1/auth/login", `{"email":"nobody@example.com","password":"password1"}`, nil, true})
	wrong := env.do(call{http.MethodPost, "/api/v1/auth/login", `{"email":"admin@example.com","password":"nope-nope"}`, nil, true})

	for name, recorder := range map[string]*httptest.ResponseRecorder{"unknown": unknown, "wrong": wrong} {
		if recorder.Code != http.StatusUnauthorized || !strings.Contains(recorder.Body.String(), `"code":"invalid_credentials"`) {
			t.Errorf("%s: %d %s", name, recorder.Code, recorder.Body)
		}
		if len(recorder.Result().Cookies()) != 0 {
			t.Errorf("%s: no cookie may be set", name)
		}
	}
	if unknown.Body.String() != wrong.Body.String() {
		t.Fatal("responses must not reveal whether the email exists")
	}
}

func TestLoginRequiresCSRFHeaderAndValidJSON(t *testing.T) {
	env := newAuthEnv(t, false)
	if code := env.do(call{http.MethodPost, "/api/v1/auth/login", `{"email":"admin@example.com","password":"password1"}`, nil, false}).Code; code != http.StatusForbidden {
		t.Errorf("without header: %d", code)
	}
	if code := env.do(call{http.MethodPost, "/api/v1/auth/login", `{`, nil, true}).Code; code != http.StatusBadRequest {
		t.Errorf("malformed: %d", code)
	}
	if code := env.do(call{http.MethodPost, "/api/v1/auth/login", `{"email":"a","password":"b","x":1}`, nil, true}).Code; code != http.StatusBadRequest {
		t.Errorf("unknown field: %d", code)
	}
}

func TestLoginIsRateLimited(t *testing.T) {
	env := newAuthEnv(t, false)
	body := `{"email":"admin@example.com","password":"wrong-pass"}`
	for i := range maxLoginFailures {
		if code := env.do(call{http.MethodPost, "/api/v1/auth/login", body, nil, true}).Code; code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: %d", i, code)
		}
	}
	blocked := env.do(call{http.MethodPost, "/api/v1/auth/login", `{"email":"admin@example.com","password":"password1"}`, nil, true})
	if blocked.Code != http.StatusTooManyRequests || blocked.Header().Get("Retry-After") == "" {
		t.Fatalf("must be blocked even with the right password: %d %v", blocked.Code, blocked.Header())
	}

	*env.clock = env.clock.Add(loginFailureReset + time.Second)
	if code := env.do(call{http.MethodPost, "/api/v1/auth/login", `{"email":"admin@example.com","password":"password1"}`, nil, true}).Code; code != http.StatusOK {
		t.Fatalf("must recover after the window: %d", code)
	}
}

func TestMeRequiresSession(t *testing.T) {
	env := newAuthEnv(t, false)
	if code := env.do(call{method: http.MethodGet, path: "/api/v1/auth/me"}).Code; code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", code)
	}
	if code := env.do(call{method: http.MethodGet, path: "/api/v1/auth/me", cookie: &http.Cookie{Name: sessionCookie, Value: "garbage"}}).Code; code != http.StatusUnauthorized {
		t.Fatalf("garbage cookie: %d", code)
	}

	cookie := env.login(t, "operator@example.com")
	recorder := env.do(call{method: http.MethodGet, path: "/api/v1/auth/me", cookie: cookie})
	var me userResponse
	_ = json.Unmarshal(recorder.Body.Bytes(), &me)
	if recorder.Code != http.StatusOK || me.Email != "operator@example.com" || me.Role != "operator" {
		t.Fatalf("me: %d %s", recorder.Code, recorder.Body)
	}
	if strings.Contains(recorder.Body.String(), "hash") || strings.Contains(recorder.Body.String(), "password") {
		t.Fatal("response must not contain credentials")
	}
}

func TestExpiredSessionIsRejected(t *testing.T) {
	env := newAuthEnv(t, false)
	cookie := env.login(t, "admin@example.com")
	*env.clock = env.clock.Add(2 * time.Hour)
	if code := env.do(call{method: http.MethodGet, path: "/api/v1/auth/me", cookie: cookie}).Code; code != http.StatusUnauthorized {
		t.Fatalf("expired: %d", code)
	}
}

func TestDeactivatedUserLosesAccessImmediately(t *testing.T) {
	env := newAuthEnv(t, false)
	cookie := env.login(t, "viewer@example.com")
	inactive := false
	if _, err := env.users.UpdateUser(context.Background(), 1, 3, nil, &inactive); err != nil {
		t.Fatal(err)
	}
	if code := env.do(call{method: http.MethodGet, path: "/api/v1/auth/me", cookie: cookie}).Code; code != http.StatusUnauthorized {
		t.Fatalf("deactivated: %d", code)
	}
}

func TestRoleChangeTakesEffectImmediately(t *testing.T) {
	env := newAuthEnv(t, false)
	cookie := env.login(t, "admin@example.com")
	if code := env.do(call{method: http.MethodGet, path: "/api/v1/users", cookie: cookie}).Code; code != http.StatusOK {
		t.Fatalf("admin: %d", code)
	}
	viewer := user.RoleViewer
	if _, err := env.users.UpdateUser(context.Background(), 1, 1, &viewer, nil); err != nil {
		t.Fatal(err)
	}
	if code := env.do(call{method: http.MethodGet, path: "/api/v1/users", cookie: cookie}).Code; code != http.StatusForbidden {
		t.Fatalf("demoted admin must lose access: %d", code)
	}
}

func TestLogoutClearsCookie(t *testing.T) {
	env := newAuthEnv(t, false)
	cookie := env.login(t, "admin@example.com")

	if code := env.do(call{method: http.MethodPost, path: "/api/v1/auth/logout", cookie: cookie}).Code; code != http.StatusForbidden {
		t.Fatalf("without header: %d", code)
	}
	recorder := env.do(call{method: http.MethodPost, path: "/api/v1/auth/logout", cookie: cookie, csrf: true})
	cleared := recorder.Result().Cookies()
	if recorder.Code != http.StatusNoContent || len(cleared) != 1 || cleared[0].MaxAge >= 0 || cleared[0].Value != "" {
		t.Fatalf("logout: %d %+v", recorder.Code, cleared)
	}
}

func TestUserManagementPermissions(t *testing.T) {
	env := newAuthEnv(t, false)
	body := `{"email":"new@example.com","password":"password1","role":"viewer"}`

	for _, email := range []string{"operator@example.com", "viewer@example.com"} {
		cookie := env.login(t, email)
		if code := env.do(call{method: http.MethodGet, path: "/api/v1/users", cookie: cookie}).Code; code != http.StatusForbidden {
			t.Errorf("%s list: %d", email, code)
		}
		if code := env.do(call{http.MethodPost, "/api/v1/users", body, cookie, true}).Code; code != http.StatusForbidden {
			t.Errorf("%s create: %d", email, code)
		}
		if code := env.do(call{http.MethodPatch, "/api/v1/users/3", `{"is_active":false}`, cookie, true}).Code; code != http.StatusForbidden {
			t.Errorf("%s update: %d", email, code)
		}
	}
	if code := env.do(call{method: http.MethodGet, path: "/api/v1/users"}).Code; code != http.StatusUnauthorized {
		t.Errorf("anonymous list: %d", code)
	}
}

func TestAdminCreatesAndUpdatesUsers(t *testing.T) {
	env := newAuthEnv(t, false)
	cookie := env.login(t, "admin@example.com")

	missingHeader := env.do(call{http.MethodPost, "/api/v1/users", `{"email":"new@example.com","password":"password1","role":"viewer"}`, cookie, false})
	if missingHeader.Code != http.StatusForbidden || !strings.Contains(missingHeader.Body.String(), "csrf_header_required") {
		t.Fatalf("csrf: %d %s", missingHeader.Code, missingHeader.Body)
	}

	created := env.do(call{http.MethodPost, "/api/v1/users", `{"email":"New@Example.com","password":"password1","role":"viewer"}`, cookie, true})
	var newUser userResponse
	_ = json.Unmarshal(created.Body.Bytes(), &newUser)
	if created.Code != http.StatusCreated || newUser.Email != "new@example.com" || newUser.Role != "viewer" || !newUser.IsActive {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	if strings.Contains(created.Body.String(), "password") {
		t.Fatal("response must not echo the password")
	}

	cases := []struct {
		name string
		body string
		want int
		code string
	}{
		{"duplicate email", `{"email":"new@example.com","password":"password1","role":"viewer"}`, http.StatusConflict, "email_taken"},
		{"short password", `{"email":"x@example.com","password":"short","role":"viewer"}`, http.StatusUnprocessableEntity, "validation_error"},
		{"bad role", `{"email":"x@example.com","password":"password1","role":"root"}`, http.StatusUnprocessableEntity, "validation_error"},
		{"bad email", `{"email":"nope","password":"password1","role":"viewer"}`, http.StatusUnprocessableEntity, "validation_error"},
		{"unknown field", `{"email":"x@example.com","password":"password1","role":"viewer","admin":true}`, http.StatusBadRequest, "bad_request"},
	}
	for _, c := range cases {
		recorder := env.do(call{http.MethodPost, "/api/v1/users", c.body, cookie, true})
		if recorder.Code != c.want || !strings.Contains(recorder.Body.String(), `"code":"`+c.code+`"`) {
			t.Errorf("%s: %d %s", c.name, recorder.Code, recorder.Body)
		}
	}

	path := "/api/v1/users/" + strconv.FormatInt(newUser.ID, 10)
	promoted := env.do(call{http.MethodPatch, path, `{"role":"operator"}`, cookie, true})
	if promoted.Code != http.StatusOK || !strings.Contains(promoted.Body.String(), `"role":"operator"`) {
		t.Fatalf("promote: %d %s", promoted.Code, promoted.Body)
	}
	disabled := env.do(call{http.MethodPatch, path, `{"is_active":false}`, cookie, true})
	if disabled.Code != http.StatusOK || !strings.Contains(disabled.Body.String(), `"is_active":false`) {
		t.Fatalf("deactivate: %d %s", disabled.Code, disabled.Body)
	}

	listed := env.do(call{method: http.MethodGet, path: "/api/v1/users", cookie: cookie})
	var list struct {
		Items []userResponse `json:"items"`
	}
	_ = json.Unmarshal(listed.Body.Bytes(), &list)
	if listed.Code != http.StatusOK || len(list.Items) != 4 {
		t.Fatalf("list: %d %s", listed.Code, listed.Body)
	}
}

func TestUpdateUserEdgeCases(t *testing.T) {
	env := newAuthEnv(t, false)
	cookie := env.login(t, "admin@example.com")

	cases := []struct {
		name string
		path string
		body string
		want int
		code string
	}{
		{"self demotion", "/api/v1/users/1", `{"role":"viewer"}`, http.StatusConflict, "self_change"},
		{"self deactivation", "/api/v1/users/1", `{"is_active":false}`, http.StatusConflict, "self_change"},
		{"missing user", "/api/v1/users/99", `{"role":"viewer"}`, http.StatusNotFound, "not_found"},
		{"non numeric id", "/api/v1/users/abc", `{"role":"viewer"}`, http.StatusNotFound, "not_found"},
		{"empty update", "/api/v1/users/2", `{}`, http.StatusUnprocessableEntity, "validation_error"},
		{"bad role", "/api/v1/users/2", `{"role":"root"}`, http.StatusUnprocessableEntity, "validation_error"},
	}
	for _, c := range cases {
		recorder := env.do(call{http.MethodPatch, c.path, c.body, cookie, true})
		if recorder.Code != c.want || !strings.Contains(recorder.Body.String(), `"code":"`+c.code+`"`) {
			t.Errorf("%s: %d %s", c.name, recorder.Code, recorder.Body)
		}
	}
}

func TestAuthRoutesAreAbsentWithoutUserService(t *testing.T) {
	if code := do(newTestHandler(readyOK), http.MethodGet, "/api/v1/auth/me", "", "").Code; code != http.StatusNotFound && code != http.StatusMethodNotAllowed {
		t.Fatalf("got %d", code)
	}
}
