package event

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"

	"hookline/internal/auth"
)

const (
	MaxPayloadBytes   = 256 * 1024
	maxIdempotencyLen = 128
)

var (
	ErrNotFound        = errors.New("not found")
	ErrUnauthorized    = errors.New("unauthorized")
	ErrPayloadTooLarge = errors.New("payload too large")
	typePattern        = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
)

type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string {
	return e.Message
}

type Input struct {
	APIKeyID       int64
	Type           string
	Payload        json.RawMessage
	IdempotencyKey string
}

type Result struct {
	EventID    int64
	Deliveries int
	Duplicate  bool
}

type Store interface {
	APIKeyByHash(ctx context.Context, hash string) (int64, error)
	Create(ctx context.Context, input Input) (Result, error)
}

type Service struct {
	store Store
}

func NewService(store Store) *Service {
	return &Service{store: store}
}

func (s *Service) Authenticate(ctx context.Context, key string) (int64, error) {
	if key == "" {
		return 0, ErrUnauthorized
	}
	id, err := s.store.APIKeyByHash(ctx, auth.HashAPIKey(key))
	if errors.Is(err, ErrNotFound) {
		return 0, ErrUnauthorized
	}
	return id, err
}

func (s *Service) Accept(ctx context.Context, input Input) (Result, error) {
	if err := Validate(input); err != nil {
		return Result{}, err
	}
	return s.store.Create(ctx, input)
}

// ValidType повідомляє, чи є рядок допустимим типом події.
func ValidType(value string) bool {
	return typePattern.MatchString(value)
}

func Validate(input Input) error {
	if !typePattern.MatchString(input.Type) {
		return &ValidationError{Message: "type must be 1-100 characters: letters, digits, dot, dash or underscore"}
	}
	if len(input.Payload) == 0 {
		return &ValidationError{Message: "payload is required"}
	}
	if len(input.Payload) > MaxPayloadBytes {
		return ErrPayloadTooLarge
	}
	if len(input.IdempotencyKey) > maxIdempotencyLen {
		return &ValidationError{Message: "idempotency_key must be at most 128 characters"}
	}
	return nil
}
