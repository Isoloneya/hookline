package config

import (
	"strings"
	"testing"
	"time"
)

func env(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

func TestLoadDefaults(t *testing.T) {
	config, err := Load(env(map[string]string{
		"DATABASE_URL": "postgres://localhost/hookline",
		"JWT_SECRET":   strings.Repeat("s", 32),
	}))
	if err != nil {
		t.Fatal(err)
	}
	if config.MaxAttempts != 8 || config.DeliveryTimeout != 10*time.Second || config.AllowPrivateTargets {
		t.Fatalf("unexpected defaults: %+v", config)
	}
}

func TestLoadRequiresSecrets(t *testing.T) {
	_, err := Load(env(nil))
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL") || !strings.Contains(err.Error(), "JWT_SECRET") {
		t.Fatalf("got %v", err)
	}
}

func TestLoadRejectsInvalidValues(t *testing.T) {
	values := map[string]string{
		"DATABASE_URL":     "postgres://localhost/hookline",
		"JWT_SECRET":       "short",
		"MAX_ATTEMPTS":     "0",
		"DELIVERY_TIMEOUT": "soon",
	}
	_, err := Load(env(values))
	if err == nil {
		t.Fatal("expected error")
	}
	for _, part := range []string{"JWT_SECRET", "MAX_ATTEMPTS", "DELIVERY_TIMEOUT"} {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("missing %s in %v", part, err)
		}
	}
}

func TestLoadRejectsLockTTLNotLongerThanDeliveryTimeout(t *testing.T) {
	base := map[string]string{"DATABASE_URL": "postgres://localhost/hookline", "JWT_SECRET": strings.Repeat("s", 32)}
	for name, extra := range map[string]map[string]string{
		"equal":   {"DELIVERY_TIMEOUT": "30s", "DELIVERY_LOCK_TTL": "30s"},
		"shorter": {"DELIVERY_TIMEOUT": "2m", "DELIVERY_LOCK_TTL": "1m"},
	} {
		values := map[string]string{}
		for key, value := range base {
			values[key] = value
		}
		for key, value := range extra {
			values[key] = value
		}
		if _, err := Load(env(values)); err == nil || !strings.Contains(err.Error(), "DELIVERY_LOCK_TTL must be greater") {
			t.Errorf("%s: got %v", name, err)
		}
	}
	base["DELIVERY_TIMEOUT"], base["DELIVERY_LOCK_TTL"] = "10s", "30s"
	if _, err := Load(env(base)); err != nil {
		t.Fatalf("a longer lock must be accepted: %v", err)
	}
}

func TestLoadRejectsThePlaceholderJWTSecret(t *testing.T) {
	values := map[string]string{
		"DATABASE_URL": "postgres://localhost/hookline",
		"JWT_SECRET":   "change-me-to-a-random-string-of-32-characters-or-more",
	}
	if _, err := Load(env(values)); err == nil || !strings.Contains(err.Error(), "placeholder") {
		t.Fatalf("the example secret must be rejected, got %v", err)
	}
}
