package auth

import (
	"strings"
	"testing"
)

func TestNewAPIKey(t *testing.T) {
	key, prefix, hash, err := NewAPIKey()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(key, "hl_") || len(key) != 3+64 {
		t.Fatalf("unexpected key %q", key)
	}
	if prefix != key[:8] || hash != HashAPIKey(key) || len(hash) != 64 {
		t.Fatalf("unexpected prefix or hash")
	}
	other, _, _, _ := NewAPIKey()
	if other == key {
		t.Fatal("keys must be unique")
	}
}

func TestHashAPIKeyIsStable(t *testing.T) {
	if HashAPIKey("hl_abc") != HashAPIKey("hl_abc") || HashAPIKey("hl_abc") == HashAPIKey("hl_abd") {
		t.Fatal("hash must be deterministic and key-specific")
	}
}
