package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"hookline/internal/config"
	"hookline/internal/delivery"
	"hookline/internal/store"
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

	worker := delivery.NewWorker(delivery.Options{
		Queue:       db,
		Sender:      delivery.NewHTTPSender(cfg.DeliveryTimeout, cfg.AllowPrivateTargets),
		Logger:      logger,
		Concurrency: cfg.WorkerConcurrency,
		Poll:        cfg.WorkerPollInterval,
		LockTTL:     cfg.DeliveryLockTTL,
		MaxAttempts: cfg.MaxAttempts,
	})

	logger.Info("worker started", "concurrency", cfg.WorkerConcurrency, "poll_interval", cfg.WorkerPollInterval)
	worker.Run(ctx)
	logger.Info("worker stopped")
}
