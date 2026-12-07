package delivery

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"
)

type Options struct {
	Queue       Queue
	Sender      Sender
	Observer    Observer
	Logger      *slog.Logger
	Concurrency int
	Poll        time.Duration
	LockTTL     time.Duration
	MaxAttempts int
	Now         func() time.Time
	Random      func() float64
}

type Worker struct {
	opts Options
}

func NewWorker(opts Options) *Worker {
	if opts.Concurrency < 1 {
		opts.Concurrency = 1
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Random == nil {
		opts.Random = rand.Float64
	}
	return &Worker{opts: opts}
}

func (w *Worker) Run(ctx context.Context) {
	slots := make(chan struct{}, w.opts.Concurrency)
	var group sync.WaitGroup
	defer group.Wait()

	for ctx.Err() == nil {
		free := cap(slots) - len(slots)
		if free > 0 {
			jobs, err := w.opts.Queue.Claim(ctx, free, w.opts.LockTTL)
			if err != nil {
				if ctx.Err() == nil {
					w.opts.Logger.Error("claim failed", "error", err)
				}
			}
			for _, job := range jobs {
				slots <- struct{}{}
				group.Add(1)
				go func() {
					defer group.Done()
					defer func() { <-slots }()
					w.process(context.WithoutCancel(ctx), job)
				}()
			}
			if err == nil && len(jobs) == free {
				continue
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(w.opts.Poll):
		}
	}
}

func (w *Worker) process(ctx context.Context, job Job) {
	outcome := w.opts.Sender.Send(ctx, job)
	done := job.Attempts + 1

	result := Result{
		Body:       outcome.Body,
		Error:      outcome.Err,
		DurationMs: int(outcome.Duration.Milliseconds()),
	}
	if outcome.StatusCode != 0 {
		code := outcome.StatusCode
		result.StatusCode = &code
	}

	switch {
	case outcome.Success():
		result.Status = StatusDelivered
	case done >= w.opts.MaxAttempts:
		result.Status = StatusDead
	default:
		result.Status = StatusFailed
		next := w.opts.Now().Add(Backoff(done, w.opts.Random()))
		result.NextAttemptAt = &next
	}

	finishCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := w.opts.Queue.Finish(finishCtx, job, result); err != nil {
		w.opts.Logger.Error("finish failed", "delivery_id", job.DeliveryID, "error", err)
		return
	}
	if w.opts.Observer != nil {
		w.opts.Observer.ObserveAttempt(outcome, result.Status)
	}
	w.opts.Logger.Info("delivery attempt",
		"delivery_id", job.DeliveryID,
		"attempt", done,
		"status", result.Status,
		"status_code", outcome.StatusCode,
		"error", outcome.Err,
		"duration_ms", result.DurationMs,
	)
}
