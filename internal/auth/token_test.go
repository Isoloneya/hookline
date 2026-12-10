package auth

import (
	"errors"
	"strings"
	"testing"
	"time"
)

var secret = []byte("0123456789abcdef0123456789abcdef")

func signed(t *testing.T, claims Claims) string {
	t.Helper()
	token, err := SignToken(secret, claims)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestTokenRoundTrip(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	token := signed(t, Claims{Subject: 42, IssuedAt: now.Unix(), ExpiresAt: now.Add(time.Hour).Unix()})

	claims, err := ParseToken(secret, token, now.Add(time.Minute))
	if err != nil || claims.Subject != 42 {
		t.Fatalf("got %+v %v", claims, err)
	}
}

func TestTokenExpires(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	token := signed(t, Claims{Subject: 1, IssuedAt: now.Unix(), ExpiresAt: now.Add(time.Hour).Unix()})

	if _, err := ParseToken(secret, token, now.Add(time.Hour)); !errors.Is(err, ErrExpiredToken) {
		t.Fatalf("at expiry: %v", err)
	}
	if _, err := ParseToken(secret, token, now.Add(2*time.Hour)); !errors.Is(err, ErrExpiredToken) {
		t.Fatalf("after expiry: %v", err)
	}
}

func TestTokenRejectsTampering(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	token := signed(t, Claims{Subject: 1, IssuedAt: now.Unix(), ExpiresAt: now.Add(time.Hour).Unix()})
	parts := strings.Split(token, ".")

	other := signed(t, Claims{Subject: 2, IssuedAt: now.Unix(), ExpiresAt: now.Add(time.Hour).Unix()})
	otherParts := strings.Split(other, ".")

	cases := map[string]string{
		"wrong payload":   parts[0] + "." + otherParts[1] + "." + parts[2],
		"wrong signature": parts[0] + "." + parts[1] + "." + otherParts[2],
		"no signature":    parts[0] + "." + parts[1] + ".",
		"two parts":       parts[0] + "." + parts[1],
		"empty":           "",
		"garbage":         "a.b.c",
	}
	for name, candidate := range cases {
		if _, err := ParseToken(secret, candidate, now); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := ParseToken([]byte("another-secret-another-secret-123"), token, now); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("wrong secret: %v", err)
	}
}

func TestTokenRejectsOtherAlgorithms(t *testing.T) {
	header := encoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	payload := encoding.EncodeToString([]byte(`{"sub":1,"iat":0,"exp":9999999999}`))
	for _, token := range []string{header + "." + payload + ".", header + "." + payload + "." + encoding.EncodeToString(tokenMAC(secret, header+"."+payload))} {
		if _, err := ParseToken(secret, token, time.Unix(1, 0)); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("alg none accepted: %v", err)
		}
	}
}

func TestTokenRejectsInvalidSubject(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	token := signed(t, Claims{Subject: 0, IssuedAt: now.Unix(), ExpiresAt: now.Add(time.Hour).Unix()})
	if _, err := ParseToken(secret, token, now); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("zero subject: %v", err)
	}
}
