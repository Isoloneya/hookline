// Package apikey керує ключами, якими застосунки надсилають події.
package apikey

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"hookline/internal/auth"
)

var ErrNotFound = errors.New("api key not found")

type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string {
	return e.Message
}

type Key struct {
	ID         int64
	Name       string
	Prefix     string
	IsActive   bool
	LastUsedAt *time.Time
	CreatedAt  time.Time
}

type Store interface {
	ListKeys(ctx context.Context) ([]Key, error)
	CreateKey(ctx context.Context, actorID int64, name, hash, prefix string) (Key, error)
	SetKeyActive(ctx context.Context, actorID, id int64, active bool) (Key, error)
}

type Service struct {
	store Store
}

func NewService(store Store) *Service {
	return &Service{store: store}
}

func (s *Service) List(ctx context.Context) ([]Key, error) {
	return s.store.ListKeys(ctx)
}

// Create створює ключ. Повний ключ повертається лише тут: у сховищі лишаються хеш і префікс.
func (s *Service) Create(ctx context.Context, actorID int64, name string) (Key, string, error) {
	name = strings.TrimSpace(name)
	if length := utf8.RuneCountInString(name); length < 1 || length > 100 {
		return Key{}, "", &ValidationError{Message: "name must be from 1 to 100 characters"}
	}
	plain, prefix, hash, err := auth.NewAPIKey()
	if err != nil {
		return Key{}, "", err
	}
	created, err := s.store.CreateKey(ctx, actorID, name, hash, prefix)
	if err != nil {
		return Key{}, "", err
	}
	return created, plain, nil
}

func (s *Service) SetActive(ctx context.Context, actorID, id int64, active bool) (Key, error) {
	return s.store.SetKeyActive(ctx, actorID, id, active)
}
