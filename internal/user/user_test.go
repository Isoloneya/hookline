package user

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeHasher struct {
	checks int
}

func (f *fakeHasher) Hash(password string) (string, error) { return "hash:" + password, nil }

func (f *fakeHasher) Check(hash, password string) bool {
	f.checks++
	return hash == "hash:"+password
}

type fakeStore struct {
	users   map[int64]User
	hashes  map[int64]string
	nextID  int64
	updates []int64
}

func newFakeStore() *fakeStore {
	return &fakeStore{users: map[int64]User{}, hashes: map[int64]string{}, nextID: 1}
}

func (f *fakeStore) UserByEmail(_ context.Context, email string) (User, string, error) {
	for id, u := range f.users {
		if u.Email == email {
			return u, f.hashes[id], nil
		}
	}
	return User{}, "", ErrNotFound
}

func (f *fakeStore) UserByID(_ context.Context, id int64) (User, error) {
	u, ok := f.users[id]
	if !ok {
		return User{}, ErrNotFound
	}
	return u, nil
}

func (f *fakeStore) ListUsers(context.Context) ([]User, error) {
	var all []User
	for _, u := range f.users {
		all = append(all, u)
	}
	return all, nil
}

func (f *fakeStore) CreateUser(_ context.Context, _ int64, email, hash string, role Role) (User, error) {
	for _, u := range f.users {
		if u.Email == email {
			return User{}, ErrEmailTaken
		}
	}
	u := User{ID: f.nextID, Email: email, Role: role, IsActive: true}
	f.nextID++
	f.users[u.ID] = u
	f.hashes[u.ID] = hash
	return u, nil
}

func (f *fakeStore) UpdateUser(_ context.Context, _ int64, id int64, role *Role, active *bool) (User, error) {
	u, ok := f.users[id]
	if !ok {
		return User{}, ErrNotFound
	}
	if role != nil {
		u.Role = *role
	}
	if active != nil {
		u.IsActive = *active
	}
	f.users[id] = u
	f.updates = append(f.updates, id)
	return u, nil
}

func newService(t *testing.T) (*Service, *fakeStore, *fakeHasher) {
	t.Helper()
	store := newFakeStore()
	hasher := &fakeHasher{}
	service, err := NewService(store, hasher)
	if err != nil {
		t.Fatal(err)
	}
	return service, store, hasher
}

func isValidation(err error) bool {
	var v *ValidationError
	return errors.As(err, &v)
}

func TestCreateValidatesInput(t *testing.T) {
	service, store, _ := newService(t)
	ctx := context.Background()
	cases := []struct {
		name     string
		email    string
		password string
		role     Role
	}{
		{"empty email", "", "password1", RoleViewer},
		{"bad email", "not-an-email", "password1", RoleViewer},
		{"display name email", "Bob <bob@example.com>", "password1", RoleViewer},
		{"short password", "a@example.com", "short", RoleViewer},
		{"password over 72 bytes", "a@example.com", strings.Repeat("x", 73), RoleViewer},
		{"unknown role", "a@example.com", "password1", Role("root")},
		{"long email", strings.Repeat("a", 250) + "@example.com", "password1", RoleViewer},
	}
	for _, c := range cases {
		if _, err := service.Create(ctx, 0, c.email, c.password, c.role); !isValidation(err) {
			t.Errorf("%s: got %v", c.name, err)
		}
	}
	if len(store.users) != 0 {
		t.Fatal("invalid input must not reach the store")
	}
}

func TestCreateNormalizesEmailAndRejectsDuplicates(t *testing.T) {
	service, _, _ := newService(t)
	ctx := context.Background()

	created, err := service.Create(ctx, 0, "  Admin@Example.COM ", "password1", RoleAdmin)
	if err != nil || created.Email != "admin@example.com" || created.Role != RoleAdmin || !created.IsActive {
		t.Fatalf("got %+v %v", created, err)
	}
	if _, err := service.Create(ctx, 0, "ADMIN@example.com", "password1", RoleViewer); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("duplicate: %v", err)
	}
}

func TestLogin(t *testing.T) {
	service, store, hasher := newService(t)
	ctx := context.Background()
	if _, err := service.Create(ctx, 0, "op@example.com", "password1", RoleOperator); err != nil {
		t.Fatal(err)
	}

	got, err := service.Login(ctx, " OP@example.com ", "password1")
	if err != nil || got.Email != "op@example.com" {
		t.Fatalf("valid login: %+v %v", got, err)
	}
	if _, err := service.Login(ctx, "op@example.com", "wrong-password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password: %v", err)
	}

	before := hasher.checks
	if _, err := service.Login(ctx, "nobody@example.com", "password1"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("unknown user: %v", err)
	}
	if hasher.checks != before+1 {
		t.Fatal("unknown user must still cost one password check")
	}

	inactive := false
	if _, err := store.UpdateUser(ctx, 0, 1, nil, &inactive); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Login(ctx, "op@example.com", "password1"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("inactive user: %v", err)
	}
}

func TestUpdateRules(t *testing.T) {
	service, _, _ := newService(t)
	ctx := context.Background()
	admin, _ := service.Create(ctx, 0, "admin@example.com", "password1", RoleAdmin)
	viewer, _ := service.Create(ctx, admin.ID, "viewer@example.com", "password1", RoleViewer)

	operator, inactive, unknown := RoleOperator, false, Role("root")

	if _, err := service.Update(ctx, admin, viewer.ID, nil, nil); !isValidation(err) {
		t.Errorf("empty update: %v", err)
	}
	if _, err := service.Update(ctx, admin, viewer.ID, &unknown, nil); !isValidation(err) {
		t.Errorf("unknown role: %v", err)
	}
	if _, err := service.Update(ctx, admin, admin.ID, &operator, nil); !errors.Is(err, ErrSelfChange) {
		t.Errorf("self demotion: %v", err)
	}
	if _, err := service.Update(ctx, admin, admin.ID, nil, &inactive); !errors.Is(err, ErrSelfChange) {
		t.Errorf("self deactivation: %v", err)
	}
	sameRole := RoleAdmin
	if _, err := service.Update(ctx, admin, admin.ID, &sameRole, nil); err != nil {
		t.Errorf("no-op self update: %v", err)
	}
	updated, err := service.Update(ctx, admin, viewer.ID, &operator, nil)
	if err != nil || updated.Role != RoleOperator {
		t.Errorf("promote: %+v %v", updated, err)
	}
	if _, err := service.Update(ctx, admin, 999, &operator, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing user: %v", err)
	}
}

func TestRoleValidity(t *testing.T) {
	for _, role := range []Role{RoleAdmin, RoleOperator, RoleViewer} {
		if !role.Valid() {
			t.Errorf("%s must be valid", role)
		}
	}
	if Role("").Valid() || Role("ADMIN").Valid() {
		t.Fatal("unexpected valid role")
	}
}
