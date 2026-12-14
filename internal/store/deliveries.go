package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"hookline/internal/delivery"
	"hookline/internal/page"
)

var _ delivery.HistoryStore = (*Postgres)(nil)

const summarySelect = `
SELECT d.id, d.event_id, d.endpoint_id, e.type, ep.url, d.status, d.attempts, d.next_attempt_at,
       d.last_status_code, d.last_error, d.delivered_at, d.created_at
FROM deliveries d
JOIN events e ON e.id = d.event_id
JOIN endpoints ep ON ep.id = d.endpoint_id`

func scanSummary(row pgx.Row) (delivery.Summary, error) {
	var found delivery.Summary
	err := row.Scan(&found.ID, &found.EventID, &found.EndpointID, &found.EventType, &found.EndpointURL, &found.Status,
		&found.Attempts, &found.NextAttemptAt, &found.LastStatusCode, &found.LastError, &found.DeliveredAt, &found.CreatedAt)
	return found, err
}

func deliveryWhere(filter delivery.Filter) (string, []any) {
	var conditions []string
	var args []any
	add := func(condition string, value any) {
		args = append(args, value)
		conditions = append(conditions, fmt.Sprintf(condition, len(args)))
	}
	if filter.Status != "" {
		add("d.status = $%d", filter.Status)
	}
	if filter.EndpointID > 0 {
		add("d.endpoint_id = $%d", filter.EndpointID)
	}
	if filter.EventType != "" {
		add("e.type = $%d", filter.EventType)
	}
	if filter.From != nil {
		add("d.created_at >= $%d", *filter.From)
	}
	if filter.To != nil {
		add("d.created_at <= $%d", *filter.To)
	}
	if len(conditions) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(conditions, " AND "), args
}

func (p *Postgres) ListDeliveries(ctx context.Context, filter delivery.Filter, params page.Params) ([]delivery.Summary, int, error) {
	where, args := deliveryWhere(filter)

	var total int
	if err := p.pool.QueryRow(ctx,
		`SELECT count(*) FROM deliveries d JOIN events e ON e.id = d.event_id`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	args = append(args, params.Size, params.Offset())
	rows, err := p.pool.Query(ctx,
		summarySelect+where+fmt.Sprintf(` ORDER BY d.id DESC LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := []delivery.Summary{}
	for rows.Next() {
		found, err := scanSummary(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, found)
	}
	return items, total, rows.Err()
}

func (p *Postgres) DeliveryByID(ctx context.Context, id int64) (delivery.Detail, error) {
	var detail delivery.Detail
	err := p.pool.QueryRow(ctx,
		`SELECT d.id, d.event_id, d.endpoint_id, e.type, ep.url, d.status, d.attempts, d.next_attempt_at,
		        d.last_status_code, d.last_error, d.delivered_at, d.created_at, e.payload
		 FROM deliveries d
		 JOIN events e ON e.id = d.event_id
		 JOIN endpoints ep ON ep.id = d.endpoint_id
		 WHERE d.id = $1`, id).
		Scan(&detail.ID, &detail.EventID, &detail.EndpointID, &detail.EventType, &detail.EndpointURL, &detail.Status,
			&detail.Summary.Attempts, &detail.NextAttemptAt, &detail.LastStatusCode, &detail.LastError, &detail.DeliveredAt,
			&detail.CreatedAt, &detail.Payload)
	if errors.Is(err, pgx.ErrNoRows) {
		return delivery.Detail{}, delivery.ErrNotFound
	}
	if err != nil {
		return delivery.Detail{}, err
	}

	rows, err := p.pool.Query(ctx,
		`SELECT id, attempt_number, status_code, response_body, error, duration_ms, created_at
		 FROM delivery_attempts WHERE delivery_id = $1 ORDER BY attempt_number`, id)
	if err != nil {
		return delivery.Detail{}, err
	}
	defer rows.Close()
	detail.Log = []delivery.Attempt{}
	for rows.Next() {
		var attempt delivery.Attempt
		if err := rows.Scan(&attempt.ID, &attempt.Number, &attempt.StatusCode, &attempt.ResponseBody, &attempt.Error,
			&attempt.DurationMs, &attempt.CreatedAt); err != nil {
			return delivery.Detail{}, err
		}
		detail.Log = append(detail.Log, attempt)
	}
	return detail, rows.Err()
}

func (p *Postgres) RetryDelivery(ctx context.Context, actorID, id int64) (delivery.Summary, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return delivery.Summary{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Лічильник спроб не чіпаємо: доставка зі статусом dead отримує рівно одну додаткову спробу.
	tag, err := tx.Exec(ctx,
		`UPDATE deliveries SET status = 'pending', next_attempt_at = now(), locked_until = NULL
		 WHERE id = $1 AND status IN ('failed', 'dead')`, id)
	if err != nil {
		return delivery.Summary{}, err
	}
	if tag.RowsAffected() == 0 {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM deliveries WHERE id = $1)`, id).Scan(&exists); err != nil {
			return delivery.Summary{}, err
		}
		if !exists {
			return delivery.Summary{}, delivery.ErrNotFound
		}
		return delivery.Summary{}, delivery.ErrNotRetryable
	}
	if err := writeAudit(ctx, tx, actorID, "delivery", id, "delivery.retry", map[string]any{}); err != nil {
		return delivery.Summary{}, err
	}
	updated, err := scanSummary(tx.QueryRow(ctx, summarySelect+` WHERE d.id = $1`, id))
	if err != nil {
		return delivery.Summary{}, err
	}
	return updated, tx.Commit(ctx)
}

func (p *Postgres) DeliveryStats(ctx context.Context) (delivery.Stats, error) {
	stats := delivery.Stats{ByStatus: map[string]int{}}

	rows, err := p.pool.Query(ctx, `SELECT status, count(*) FROM deliveries GROUP BY status`)
	if err != nil {
		return stats, err
	}
	defer rows.Close()
	for rows.Next() {
		var status string
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			return stats, err
		}
		stats.ByStatus[status] = count
	}
	if err := rows.Err(); err != nil {
		return stats, err
	}

	var successful int
	if err := p.pool.QueryRow(ctx,
		`SELECT count(*), count(*) FILTER (WHERE status_code BETWEEN 200 AND 299 AND error IS NULL)
		 FROM delivery_attempts WHERE created_at >= now() - interval '24 hours'`).Scan(&stats.Attempts24h, &successful); err != nil {
		return stats, err
	}
	if stats.Attempts24h > 0 {
		rate := float64(successful) / float64(stats.Attempts24h)
		stats.SuccessRate24 = &rate
	}
	return stats, nil
}
