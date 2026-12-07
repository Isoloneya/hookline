package store

import (
	"context"
	"errors"
	"time"

	"hookline/internal/delivery"
	"hookline/internal/metrics"
)

var ErrLockLost = errors.New("delivery lock was lost")

func (p *Postgres) Claim(ctx context.Context, limit int, lockTTL time.Duration) ([]delivery.Job, error) {
	rows, err := p.pool.Query(ctx, claimDeliveries, int64(limit), lockTTL.Seconds())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var jobs []delivery.Job
	for rows.Next() {
		var job delivery.Job
		if err := rows.Scan(&job.DeliveryID, &job.EventID, &job.EventType, &job.Payload, &job.URL, &job.Secret, &job.Attempts); err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

func (p *Postgres) Finish(ctx context.Context, job delivery.Job, result delivery.Result) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, finishDelivery, job.DeliveryID, result.Status, result.NextAttemptAt, result.StatusCode, nullable(result.Error))
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrLockLost
	}
	if _, err := tx.Exec(ctx, insertAttempt, job.DeliveryID, job.Attempts+1, result.StatusCode, nullable(result.Body), nullable(result.Error), result.DurationMs); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *Postgres) QueueStats(ctx context.Context) (metrics.QueueStats, error) {
	var stats metrics.QueueStats
	err := p.pool.QueryRow(ctx, queueStats).Scan(&stats.Waiting, &stats.OldestWaitingSeconds, &stats.Dead)
	return stats, err
}

func nullable(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

const claimDeliveries = `
WITH due AS (
    SELECT id FROM deliveries
    WHERE (status IN ('pending', 'failed') AND next_attempt_at <= now())
       OR (status = 'delivering' AND locked_until < now())
    ORDER BY next_attempt_at
    LIMIT $1
    FOR UPDATE SKIP LOCKED
)
UPDATE deliveries d
SET status = 'delivering', locked_until = now() + make_interval(secs => $2)
FROM due, events e, endpoints ep
WHERE d.id = due.id AND e.id = d.event_id AND ep.id = d.endpoint_id
RETURNING d.id, e.id, e.type, e.payload, ep.url, ep.secret, d.attempts`

const finishDelivery = `
UPDATE deliveries
SET status = $2::text,
    attempts = attempts + 1,
    next_attempt_at = COALESCE($3::timestamptz, next_attempt_at),
    locked_until = NULL,
    last_status_code = $4::integer,
    last_error = $5::text,
    delivered_at = CASE WHEN $2::text = 'delivered' THEN now() ELSE delivered_at END
WHERE id = $1 AND status = 'delivering'`

const insertAttempt = `
INSERT INTO delivery_attempts (delivery_id, attempt_number, status_code, response_body, error, duration_ms)
VALUES ($1, $2, $3, $4, $5, $6)`

const queueStats = `
SELECT count(*) FILTER (WHERE status IN ('pending', 'failed')),
       COALESCE(EXTRACT(EPOCH FROM now() - min(next_attempt_at)
           FILTER (WHERE status IN ('pending', 'failed') AND next_attempt_at <= now()))::float8, 0),
       count(*) FILTER (WHERE status = 'dead')
FROM deliveries`
