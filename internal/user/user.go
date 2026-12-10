package user

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"
)

type Role string

const (
	RoleAdmin    Role = "admin"
	RoleOperator Role = "operator"
	RoleViewer   Role = "viewer"
)

func (r Role) Valid() bool {
	switch r {
	case RoleAdmin, RoleOperator, RoleViewer:
		return true
	}
	return false
}

var (
	ErrNotFound           = errors.New("user not found")
	ErrEmailTaken         = errors.New("email is already registered")
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrSelfChange         = errors.New("administrators cannot demote or deactivate themselves")
)

type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string {
	return e.Message
}

const (
	minPasswordLength = 8
	maxPasswordBytes  = 72
	maxEmailLength    = 254
	dummyPassword     = "hookline-timing-equalizer"
)

type User struct {
	ID        int64
	Email     string
	Role      Role
	IsActive  bool
	CreatedAt time.Time
}

type Hasher interface {
	Hash(password string) (string, error)
	Check(hash, password string) bool
}

type Store interface {
	UserByEmail(ctx context.Context, email string) (User, string, error)
	UserByID(ctx context.Context, id int64) (User, error)
	ListUsers(ctx context.Context) ([]User, error)
	CreateUser(ctx context.Context, actorID int64, email, passwordHash string, role Role) (User, error)
	UpdateUser(ctx context.Context, actorID, id int64, role *Role, active *bool) (User, error)
}

type Service struct {
	store     Store
	hasher    Hasher
	dummyHash string
}

func NewService(store Store, hasher Hasher) (*Service, error) {
	dummy, err := hasher.Hash(dummyPassword)
	if err != nil {
		return nil, err
	}
	return &Service{store: store, hasher: hasher, dummyHash: dummy}, nil
}

func NormalizeEmail(email string) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(email))
	if normalized == "" || len(normalized) > maxEmailLength {
		return "", &ValidationError{Message: "email is required and must be at most 254 characters"}
	}
	address, err := mail.ParseAddress(normalized)
	if err != nil || address.Address != normalized {
		return "", &ValidationError{Message: "email is not valid"}
	}
	return normalized, nil
}

func ValidatePassword(password string) error {
	if utf8.RuneCountInString(password) < minPasswordLength {
		return &ValidationError{Message: "password must be at least 8 characters"}
	}
	if len(password) > maxPasswordBytes {
		return &ValidationError{Message: "password must be at most 72 bytes"}
	}
	return nil
}

func (s *Service) Login(ctx context.Context, email, password string) (User, error) {
	normalized := strings.ToLower(strings.TrimSpace(email))
	found, hash, err := s.store.UserByEmail(ctx, normalized)
	if errors.Is(err, ErrNotFound) {
		s.hasher.Check(s.dummyHash, password)
		return User{}, ErrInvalidCredentials
	}
	if err != nil {
		return User{}, err
	}
	if !s.hasher.Check(hash, password) || !found.IsActive {
		return User{}, ErrInvalidCredentials
	}
	return found, nil
}

func (s *Service) Get(ctx context.Context, id int64) (User, error) {
	return s.store.UserByID(ctx, id)
}

func (s *Service) List(ctx context.Context) ([]User, error) {
	return s.store.ListUsers(ctx)
}

func (s *Service) Create(ctx context.Context, actorID int64, email, password string, role Role) (User, error) {
	normalized, err := NormalizeEmail(email)
	if err != nil {
		return User{}, err
	}
	if err := ValidatePassword(password); err != nil {
		return User{}, err
	}
	if !role.Valid() {
		return User{}, &ValidationError{Message: "role must be admin, operator or viewer"}
	}
	hash, err := s.hasher.Hash(password)
	if err != nil {
		return User{}, err
	}
	return s.store.CreateUser(ctx, actorID, normalized, hash, role)
}

func (s *Service) Update(ctx context.Context, actor User, id int64, role *Role, active *bool) (User, error) {
	if role == nil && active == nil {
		return User{}, &ValidationError{Message: "role or is_active is required"}
	}
	if role != nil && !role.Valid() {
		return User{}, &ValidationError{Message: "role must be admin, operator or viewer"}
	}
	if id == actor.ID {
		if (role != nil && *role != actor.Role) || (active != nil && !*active) {
			return User{}, ErrSelfChange
		}
	}
	return s.store.UpdateUser(ctx, actor.ID, id, role, active)
}
