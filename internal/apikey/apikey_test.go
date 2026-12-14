package apikey

import (
	"context"
	"strings"
	"testing"

	"hookline/internal/auth"
)

type memoryStore struct {
	name, hash, prefix string
}

func (m *memoryStore) ListKeys(context.Context) ([]Key, error) { return nil, nil }
func (m *memoryStore) CreateKey(_ context.Context, _ int64, name, hash, prefix string) (Key, error) {
	m.name, m.hash, m.prefix = name, hash, prefix
	return Key{ID: 1, Name: name, Prefix: prefix, IsActive: true}, nil
}
func (m *memoryStore) SetKeyActive(_ context.Context, _, id int64, active bool) (Key, error) {
	return Key{ID: id, IsActive: active}, nil
}

func TestCreateStoresOnlyTheHashAndReturnsThePlainKeyOnce(t *testing.T) {
	store := &memoryStore{}
	created, plain, err := NewService(store).Create(context.Background(), 1, "  billing  ")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(plain, "hl_") || store.name != "billing" {
		t.Fatalf("plain=%q name=%q", plain, store.name)
	}
	if store.hash != auth.HashAPIKey(plain) || strings.Contains(store.hash, plain) {
		t.Fatal("the store must receive only the hash of the key")
	}
	if created.Prefix != plain[:8] {
		t.Fatalf("prefix %q does not match the key", created.Prefix)
	}
}

func TestCreateRejectsBadNames(t *testing.T) {
	for _, name := range []string{"", "   ", strings.Repeat("я", 101)} {
		store := &memoryStore{}
		if _, _, err := NewService(store).Create(context.Background(), 1, name); err == nil {
			t.Errorf("name %q must be rejected", name)
		}
		if store.hash != "" {
			t.Errorf("name %q reached the store", name)
		}
	}
}
