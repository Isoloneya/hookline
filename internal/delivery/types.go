package delivery

import (
	"context"
	"time"
)

const (
	StatusDelivered = "delivered"
	StatusFailed    = "failed"
	StatusDead      = "dead"
)

type Job struct {
	DeliveryID int64
	EventID    int64
	EventType  string
	Payload    []byte
	URL        string
	Secret     string
	Attempts   int
}

type Outcome struct {
	StatusCode int
	Body       string
	Err        string
	Duration   time.Duration
}

func (o Outcome) Success() bool {
	return o.Err == "" && o.StatusCode >= 200 && o.StatusCode < 300
}

type Result struct {
	Status        string
	NextAttemptAt *time.Time
	StatusCode    *int
	Body          string
	Error         string
	DurationMs    int
}

type Queue interface {
	Claim(ctx context.Context, limit int, lockTTL time.Duration) ([]Job, error)
	Finish(ctx context.Context, job Job, result Result) error
}

type Sender interface {
	Send(ctx context.Context, job Job) Outcome
}

type Observer interface {
	ObserveAttempt(outcome Outcome, status string)
}
