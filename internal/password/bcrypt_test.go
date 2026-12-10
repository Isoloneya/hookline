package password

import (
	"strings"
	"testing"
)

func TestHashAndCheck(t *testing.T) {
	hasher := Bcrypt{}
	hash, err := hasher.Hash("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$2") || strings.Contains(hash, "correct horse") {
		t.Fatalf("unexpected hash %q", hash)
	}
	if !hasher.Check(hash, "correct horse battery") {
		t.Fatal("valid password rejected")
	}
	if hasher.Check(hash, "wrong password") || hasher.Check("not-a-hash", "correct horse battery") {
		t.Fatal("invalid password accepted")
	}
	other, _ := hasher.Hash("correct horse battery")
	if other == hash {
		t.Fatal("hashes must be salted")
	}
}
