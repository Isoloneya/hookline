package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hookline/internal/event"
)

type Postgres struct {
	pool *pgxpool.Pool
}

func Open(ctx context.Context, url string) (*Postgres, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &Postgres{pool: pool}, nil
}

func (p *Postgres) Close() {
	p.pool.Close()
}

func (p *Postgres) Ping(ctx context.Context) error {
	return p.pool.Ping(ctx)
}

func (p *Postgres) APIKeyByHash(ctx context.Context, hash string) (int64, error) {
	var id int64
	err := p.pool.QueryRow(ctx, `SELECT id FROM api_keys WHERE key_hash = $1 AND is_active`, hash).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, event.ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	_, _ = p.pool.Exec(ctx, `UPDATE api_keys SET last_used_at = now() WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < now() - interval '1 minute')`, id)
	return id, nil
}

func (p *Postgres) Create(ctx context.Context, input event.Input) (event.Result, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return event.Result{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var idempotencyKey *string
	if input.IdempotencyKey != "" {
		idempotencyKey = &input.IdempotencyKey
	}

	var eventID int64
	err = tx.QueryRow(ctx, insertEvent, input.APIKeyID, input.Type, []byte(input.Payload), idempotencyKey).Scan(&eventID)
	if errors.Is(err, pgx.ErrNoRows) {
		var deliveries int
		err = tx.QueryRow(ctx, selectDuplicate, input.APIKeyID, input.IdempotencyKey).Scan(&eventID, &deliveries)
		if err != nil {
			return event.Result{}, err
		}
		return event.Result{EventID: eventID, Deliveries: deliveries, Duplicate: true}, nil
	}
	if err != nil {
		return event.Result{}, err
	}

	tag, err := tx.Exec(ctx, insertDeliveries, eventID, input.Type)
	if err != nil {
		return event.Result{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return event.Result{}, err
	}
	return event.Result{EventID: eventID, Deliveries: int(tag.RowsAffected())}, nil
}

const insertEvent = `
INSERT INTO events (api_key_id, type, payload, idempotency_key)
VALUES ($1, $2, $3, $4)
ON CONFLICT (api_key_id, idempotency_key) WHERE idempotency_key IS NOT NULL DO NOTHING
RETURNING id`

const selectDuplicate = `
SELECT e.id, (SELECT count(*) FROM deliveries d WHERE d.event_id = e.id)
FROM events e
WHERE e.api_key_id = $1 AND e.idempotency_key = $2`

const insertDeliveries = `
INSERT INTO deliveries (event_id, endpoint_id)
SELECT $1, id FROM endpoints WHERE is_active AND $2 = ANY (event_types)`
