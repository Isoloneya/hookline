package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"hookline/internal/apikey"
	"hookline/internal/config"
	"hookline/internal/delivery"
	"hookline/internal/endpoint"
	"hookline/internal/event"
	"hookline/internal/httpapi"
	"hookline/internal/metrics"
	"hookline/internal/password"
	"hookline/internal/store"
	"hookline/internal/user"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := config.FromEnv()
	if err != nil {
		logger.Error("invalid configuration", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("database connection failed", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	collector := metrics.New()
	collector.RegisterQueue(db)

	users, err := user.NewService(db, password.Bcrypt{})
	if err != nil {
		logger.Error("user service failed", "error", err)
		os.Exit(1)
	}

	server := &http.Server{
		Addr: cfg.APIAddr,
		Handler: httpapi.NewHandler(httpapi.Deps{
			Logger:  logger,
			Events:  event.NewService(db),
			Ready:   db.Ping,
			Metrics: collector.Handler(),
			OnEvent: collector.EventReceived,

			Users:        users,
			Endpoints:    endpoint.NewService(db, cfg.AllowPrivateTargets),
			Deliveries:   delivery.NewHistory(db),
			APIKeys:      apikey.NewService(db),
			Audit:        db,
			JWTSecret:    []byte(cfg.JWTSecret),
			TokenTTL:     cfg.JWTTTL,
			CookieSecure: cfg.CookieSecure,
		}),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			logger.Error("shutdown failed", "error", err)
		}
	}()

	logger.Info("api listening", "addr", cfg.APIAddr)
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		logger.Error("server failed", "error", err)
		os.Exit(1)
	}
}
