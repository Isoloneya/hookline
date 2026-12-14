// Package endpoint описує підписки: адреси отримувачів вебхуків та типи подій, на які вони підписані.
package endpoint

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"hookline/internal/delivery"
	"hookline/internal/event"
	"hookline/internal/page"
)

const (
	maxURLLength         = 2048
	maxDescriptionLength = 500
	maxEventTypes        = 50
	minSecretLength      = 16
	maxSecretLength      = 128
	secretPrefix         = "whsec_"
)

var ErrNotFound = errors.New("endpoint not found")

type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string {
	return e.Message
}

type Endpoint struct {
	ID          int64
	URL         string
	Description string
	EventTypes  []string
	IsActive    bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type Input struct {
	URL         string
	Description string
	EventTypes  []string
	Secret      string
}

type Patch struct {
	URL         *string
	Description *string
	EventTypes  *[]string
	IsActive    *bool
}

type Filter struct {
	IsActive *bool
}

type Store interface {
	ListEndpoints(ctx context.Context, filter Filter, params page.Params) ([]Endpoint, int, error)
	EndpointByID(ctx context.Context, id int64) (Endpoint, error)
	CreateEndpoint(ctx context.Context, actorID int64, input Input) (Endpoint, error)
	UpdateEndpoint(ctx context.Context, actorID, id int64, patch Patch) (Endpoint, error)
	RotateSecret(ctx context.Context, actorID, id int64, secret string) (Endpoint, error)
}

type Service struct {
	store        Store
	allowPrivate bool
}

// NewService створює сервіс. Якщо allowPrivate=false, адреси loopback і приватних мереж відхиляються вже під час створення.
func NewService(store Store, allowPrivate bool) *Service {
	return &Service{store: store, allowPrivate: allowPrivate}
}

func (s *Service) List(ctx context.Context, filter Filter, params page.Params) ([]Endpoint, int, error) {
	return s.store.ListEndpoints(ctx, filter, params)
}

func (s *Service) Get(ctx context.Context, id int64) (Endpoint, error) {
	return s.store.EndpointByID(ctx, id)
}

// Create створює підписку. Повертає секрет, який показується лише один раз.
func (s *Service) Create(ctx context.Context, actorID int64, input Input) (Endpoint, string, error) {
	input.URL = strings.TrimSpace(input.URL)
	input.Description = strings.TrimSpace(input.Description)
	if err := s.validateURL(input.URL); err != nil {
		return Endpoint{}, "", err
	}
	if err := validateDescription(input.Description); err != nil {
		return Endpoint{}, "", err
	}
	if err := validateEventTypes(input.EventTypes); err != nil {
		return Endpoint{}, "", err
	}
	input.EventTypes = unique(input.EventTypes)

	secret := strings.TrimSpace(input.Secret)
	if secret == "" {
		generated, err := GenerateSecret()
		if err != nil {
			return Endpoint{}, "", err
		}
		secret = generated
	} else if err := validateSecret(secret); err != nil {
		return Endpoint{}, "", err
	}
	input.Secret = secret

	created, err := s.store.CreateEndpoint(ctx, actorID, input)
	if err != nil {
		return Endpoint{}, "", err
	}
	return created, secret, nil
}

func (s *Service) Update(ctx context.Context, actorID, id int64, patch Patch) (Endpoint, error) {
	if patch.URL == nil && patch.Description == nil && patch.EventTypes == nil && patch.IsActive == nil {
		return Endpoint{}, &ValidationError{Message: "at least one field must be provided"}
	}
	if patch.URL != nil {
		value := strings.TrimSpace(*patch.URL)
		if err := s.validateURL(value); err != nil {
			return Endpoint{}, err
		}
		patch.URL = &value
	}
	if patch.Description != nil {
		value := strings.TrimSpace(*patch.Description)
		if err := validateDescription(value); err != nil {
			return Endpoint{}, err
		}
		patch.Description = &value
	}
	if patch.EventTypes != nil {
		if err := validateEventTypes(*patch.EventTypes); err != nil {
			return Endpoint{}, err
		}
		types := unique(*patch.EventTypes)
		patch.EventTypes = &types
	}
	return s.store.UpdateEndpoint(ctx, actorID, id, patch)
}

// RotateSecret замінює секрет і повертає новий один раз. Нові доставки підписуються новим секретом.
func (s *Service) RotateSecret(ctx context.Context, actorID, id int64) (Endpoint, string, error) {
	secret, err := GenerateSecret()
	if err != nil {
		return Endpoint{}, "", err
	}
	updated, err := s.store.RotateSecret(ctx, actorID, id, secret)
	if err != nil {
		return Endpoint{}, "", err
	}
	return updated, secret, nil
}

func GenerateSecret() (string, error) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return secretPrefix + hex.EncodeToString(raw), nil
}

func (s *Service) validateURL(raw string) error {
	if raw == "" {
		return &ValidationError{Message: "url is required"}
	}
	if len(raw) > maxURLLength {
		return &ValidationError{Message: "url must be at most 2048 characters"}
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return &ValidationError{Message: "url is not valid"}
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return &ValidationError{Message: "url scheme must be http or https"}
	}
	if parsed.User != nil {
		return &ValidationError{Message: "credentials in the url are not allowed"}
	}
	if s.allowPrivate {
		return nil
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return &ValidationError{Message: "url must not point to a local or private network"}
	}
	if ip := net.ParseIP(host); ip != nil && delivery.IsBlockedIP(ip) {
		return &ValidationError{Message: "url must not point to a local or private network"}
	}
	return nil
}

func validateDescription(value string) error {
	if utf8.RuneCountInString(value) > maxDescriptionLength {
		return &ValidationError{Message: "description must be at most 500 characters"}
	}
	return nil
}

func validateEventTypes(types []string) error {
	if len(types) < 1 || len(types) > maxEventTypes {
		return &ValidationError{Message: "event_types must contain from 1 to 50 items"}
	}
	for _, value := range types {
		if !event.ValidType(value) {
			return &ValidationError{Message: "event type must be 1-100 characters: letters, digits, dot, dash or underscore"}
		}
	}
	return nil
}

func validateSecret(secret string) error {
	if len(secret) < minSecretLength || len(secret) > maxSecretLength {
		return &ValidationError{Message: "secret must be from 16 to 128 characters"}
	}
	for _, char := range secret {
		if char < 0x21 || char > 0x7e {
			return &ValidationError{Message: "secret must contain only printable ASCII characters without spaces"}
		}
	}
	return nil
}

func unique(values []string) []string {
	seen := make(map[string]bool, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	return result
}
