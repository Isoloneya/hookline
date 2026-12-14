package endpoint

import (
	"context"
	"errors"
	"strings"
	"testing"

	"hookline/internal/page"
)

type memoryStore struct {
	created []Input
	patches []Patch
	rotated string
}

func (m *memoryStore) ListEndpoints(context.Context, Filter, page.Params) ([]Endpoint, int, error) {
	return nil, 0, nil
}
func (m *memoryStore) EndpointByID(context.Context, int64) (Endpoint, error) {
	return Endpoint{}, ErrNotFound
}
func (m *memoryStore) CreateEndpoint(_ context.Context, _ int64, input Input) (Endpoint, error) {
	m.created = append(m.created, input)
	return Endpoint{ID: 1, URL: input.URL, EventTypes: input.EventTypes, IsActive: true}, nil
}
func (m *memoryStore) UpdateEndpoint(_ context.Context, _, id int64, patch Patch) (Endpoint, error) {
	m.patches = append(m.patches, patch)
	return Endpoint{ID: id}, nil
}
func (m *memoryStore) RotateSecret(_ context.Context, _, id int64, secret string) (Endpoint, error) {
	m.rotated = secret
	return Endpoint{ID: id}, nil
}

func isValidation(err error) bool {
	var validation *ValidationError
	return errors.As(err, &validation)
}

func TestCreateGeneratesSecretAndDeduplicatesTypes(t *testing.T) {
	store := &memoryStore{}
	service := NewService(store, false)
	created, secret, err := service.Create(context.Background(), 1, Input{
		URL:         " https://example.com/hook ",
		Description: " orders ",
		EventTypes:  []string{"order.paid", "order.paid", "order.refunded"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(secret, "whsec_") || len(secret) != len("whsec_")+48 {
		t.Fatalf("unexpected generated secret %q", secret)
	}
	if store.created[0].Secret != secret {
		t.Fatal("the stored secret must be the one returned to the caller")
	}
	if store.created[0].URL != "https://example.com/hook" || store.created[0].Description != "orders" {
		t.Fatalf("input must be trimmed: %+v", store.created[0])
	}
	if len(created.EventTypes) != 2 {
		t.Fatalf("event types must be deduplicated: %v", created.EventTypes)
	}
}

func TestCreateKeepsCustomSecret(t *testing.T) {
	store := &memoryStore{}
	_, secret, err := NewService(store, false).Create(context.Background(), 1, Input{
		URL: "https://example.com", EventTypes: []string{"a"}, Secret: "my-custom-secret-123",
	})
	if err != nil || secret != "my-custom-secret-123" {
		t.Fatalf("secret = %q, err = %v", secret, err)
	}
}

func TestValidation(t *testing.T) {
	long := strings.Repeat("a", 2049)
	types51 := make([]string, 51)
	for i := range types51 {
		types51[i] = "t"
	}
	cases := []struct {
		name  string
		input Input
	}{
		{"empty url", Input{EventTypes: []string{"a"}}},
		{"ftp scheme", Input{URL: "ftp://example.com", EventTypes: []string{"a"}}},
		{"javascript scheme", Input{URL: "javascript:alert(1)", EventTypes: []string{"a"}}},
		{"no host", Input{URL: "https://", EventTypes: []string{"a"}}},
		{"credentials", Input{URL: "https://user:pass@example.com", EventTypes: []string{"a"}}},
		{"url too long", Input{URL: "https://example.com/" + long, EventTypes: []string{"a"}}},
		{"localhost", Input{URL: "http://localhost:9000/hook", EventTypes: []string{"a"}}},
		{"sub localhost", Input{URL: "http://api.localhost/hook", EventTypes: []string{"a"}}},
		{"loopback ip", Input{URL: "http://127.0.0.1/hook", EventTypes: []string{"a"}}},
		{"private ip", Input{URL: "http://192.168.0.10/hook", EventTypes: []string{"a"}}},
		{"metadata ip", Input{URL: "http://169.254.169.254/latest", EventTypes: []string{"a"}}},
		{"cgnat ip", Input{URL: "http://100.64.0.1/", EventTypes: []string{"a"}}},
		{"ipv6 loopback", Input{URL: "http://[::1]/hook", EventTypes: []string{"a"}}},
		{"mapped ipv6", Input{URL: "http://[::ffff:10.0.0.1]/hook", EventTypes: []string{"a"}}},
		{"no types", Input{URL: "https://example.com"}},
		{"too many types", Input{URL: "https://example.com", EventTypes: types51}},
		{"bad type", Input{URL: "https://example.com", EventTypes: []string{"bad type!"}}},
		{"short secret", Input{URL: "https://example.com", EventTypes: []string{"a"}, Secret: "short"}},
		{"secret with space", Input{URL: "https://example.com", EventTypes: []string{"a"}, Secret: "has a space in it 12"}},
		{"long description", Input{URL: "https://example.com", EventTypes: []string{"a"}, Description: strings.Repeat("я", 501)}},
	}
	for _, c := range cases {
		store := &memoryStore{}
		if _, _, err := NewService(store, false).Create(context.Background(), 1, c.input); !isValidation(err) {
			t.Errorf("%s: expected a validation error, got %v", c.name, err)
		}
		if len(store.created) != 0 {
			t.Errorf("%s: invalid input reached the store", c.name)
		}
	}
}

func TestPrivateTargetsAllowedWhenConfigured(t *testing.T) {
	store := &memoryStore{}
	for _, target := range []string{"http://localhost:9000/hook", "http://10.0.0.5/hook", "http://receiver:9000/hook"} {
		if _, _, err := NewService(store, true).Create(context.Background(), 1, Input{URL: target, EventTypes: []string{"a"}}); err != nil {
			t.Errorf("%s must be allowed when private targets are enabled: %v", target, err)
		}
	}
}

func TestUpdateRequiresAChangeAndValidatesFields(t *testing.T) {
	store := &memoryStore{}
	service := NewService(store, false)
	if _, err := service.Update(context.Background(), 1, 1, Patch{}); !isValidation(err) {
		t.Fatalf("empty patch must be rejected, got %v", err)
	}
	bad := "ftp://example.com"
	if _, err := service.Update(context.Background(), 1, 1, Patch{URL: &bad}); !isValidation(err) {
		t.Fatalf("bad url must be rejected, got %v", err)
	}
	noTypes := []string{}
	if _, err := service.Update(context.Background(), 1, 1, Patch{EventTypes: &noTypes}); !isValidation(err) {
		t.Fatalf("empty event types must be rejected, got %v", err)
	}
	if len(store.patches) != 0 {
		t.Fatal("invalid patches reached the store")
	}
	active := false
	if _, err := service.Update(context.Background(), 1, 1, Patch{IsActive: &active}); err != nil {
		t.Fatal(err)
	}
}

func TestRotateSecretReturnsTheStoredSecret(t *testing.T) {
	store := &memoryStore{}
	_, secret, err := NewService(store, false).RotateSecret(context.Background(), 1, 7)
	if err != nil {
		t.Fatal(err)
	}
	if secret == "" || secret != store.rotated {
		t.Fatalf("returned %q but stored %q", secret, store.rotated)
	}
}
