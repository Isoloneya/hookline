package config

import (
	"strings"
	"testing"
)

func TestMetricsAddr(t *testing.T) {
	env := map[string]string{"DATABASE_URL": "postgres://x", "JWT_SECRET": strings.Repeat("s", 32)}
	get := func(name string) string { return env[name] }

	cfg, err := Load(get)
	if err != nil || cfg.MetricsAddr != ":9091" {
		t.Fatalf("default: %q %v", cfg.MetricsAddr, err)
	}
	env["METRICS_ADDR"] = ":9999"
	cfg, err = Load(get)
	if err != nil || cfg.MetricsAddr != ":9999" {
		t.Fatalf("override: %q %v", cfg.MetricsAddr, err)
	}
}
