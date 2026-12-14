package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	DatabaseURL         string
	JWTSecret           string
	JWTTTL              time.Duration
	APIAddr             string
	MetricsAddr         string
	CookieSecure        bool
	FrontendOrigin      string
	WorkerConcurrency   int
	WorkerPollInterval  time.Duration
	DeliveryTimeout     time.Duration
	DeliveryLockTTL     time.Duration
	MaxAttempts         int
	AllowPrivateTargets bool
}

func Load(getenv func(string) string) (Config, error) {
	var problems []error
	text := func(name, fallback string, required bool) string {
		value := getenv(name)
		if value == "" {
			if required {
				problems = append(problems, fmt.Errorf("%s is required", name))
			}
			return fallback
		}
		return value
	}
	number := func(name string, fallback int) int {
		value := getenv(name)
		if value == "" {
			return fallback
		}
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 {
			problems = append(problems, fmt.Errorf("%s must be a positive integer", name))
			return fallback
		}
		return parsed
	}
	duration := func(name string, fallback time.Duration) time.Duration {
		value := getenv(name)
		if value == "" {
			return fallback
		}
		parsed, err := time.ParseDuration(value)
		if err != nil || parsed <= 0 {
			problems = append(problems, fmt.Errorf("%s must be a positive duration", name))
			return fallback
		}
		return parsed
	}

	config := Config{
		DatabaseURL:         text("DATABASE_URL", "", true),
		JWTSecret:           text("JWT_SECRET", "", true),
		JWTTTL:              time.Duration(number("JWT_TTL_MINUTES", 60)) * time.Minute,
		APIAddr:             text("API_ADDR", ":8080", false),
		MetricsAddr:         text("METRICS_ADDR", ":9091", false),
		CookieSecure:        getenv("COOKIE_SECURE") == "true",
		FrontendOrigin:      text("FRONTEND_ORIGIN", "http://localhost:5173", false),
		WorkerConcurrency:   number("WORKER_CONCURRENCY", 4),
		WorkerPollInterval:  duration("WORKER_POLL_INTERVAL", time.Second),
		DeliveryTimeout:     duration("DELIVERY_TIMEOUT", 10*time.Second),
		DeliveryLockTTL:     duration("DELIVERY_LOCK_TTL", time.Minute),
		MaxAttempts:         number("MAX_ATTEMPTS", 8),
		AllowPrivateTargets: getenv("ALLOW_PRIVATE_TARGETS") == "true",
	}
	if len(config.JWTSecret) > 0 && len(config.JWTSecret) < 32 {
		problems = append(problems, errors.New("JWT_SECRET must be at least 32 characters"))
	} else if strings.HasPrefix(config.JWTSecret, "change-me") {
		problems = append(problems, errors.New("JWT_SECRET must be replaced: it still holds the placeholder from .env.example"))
	}
	if config.DeliveryLockTTL <= config.DeliveryTimeout {
		// Інакше блокування спливає раніше, ніж завершується запит, і іншій воркер надішле ту саму доставку вдруге.
		problems = append(problems, errors.New("DELIVERY_LOCK_TTL must be greater than DELIVERY_TIMEOUT"))
	}
	return config, errors.Join(problems...)
}

func FromEnv() (Config, error) {
	return Load(os.Getenv)
}
