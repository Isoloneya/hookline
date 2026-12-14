package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"hookline/internal/apikey"
)

var _ apikey.Store = (*Postgres)(nil)

const keyColumns = `id, name, prefix, is_active, last_used_at, created_at`

func scanKey(row pgx.Row) (apikey.Key, error) {
	var found apikey.Key
	err := row.Scan(&found.ID, &found.Name, &found.Prefix, &found.IsActive, &found.LastUsedAt, &found.CreatedAt)
	return found, err
}

func (p *Postgres) ListKeys(ctx context.Context) ([]apikey.Key, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+keyColumns+` FROM api_keys ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	keys := []apikey.Key{}
	for rows.Next() {
		found, err := scanKey(rows)
		if err != nil {
			return nil, err
		}
		keys = append(keys, found)
	}
	return keys, rows.Err()
}

func (p *Postgres) CreateKey(ctx context.Context, actorID int64, name, hash, prefix string) (apikey.Key, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return apikey.Key{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	created, err := scanKey(tx.QueryRow(ctx,
		`INSERT INTO api_keys (name, key_hash, prefix) VALUES ($1, $2, $3) RETURNING `+keyColumns, name, hash, prefix))
	if err != nil {
		return apikey.Key{}, err
	}
	if err := writeAudit(ctx, tx, actorID, "api_key", created.ID, "api_key.create",
		map[string]any{"name": created.Name, "prefix": created.Prefix}); err != nil {
		return apikey.Key{}, err
	}
	return created, tx.Commit(ctx)
}

func (p *Postgres) SetKeyActive(ctx context.Context, actorID, id int64, active bool) (apikey.Key, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return apikey.Key{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	updated, err := scanKey(tx.QueryRow(ctx,
		`UPDATE api_keys SET is_active = $2 WHERE id = $1 RETURNING `+keyColumns, id, active))
	if errors.Is(err, pgx.ErrNoRows) {
		return apikey.Key{}, apikey.ErrNotFound
	}
	if err != nil {
		return apikey.Key{}, err
	}
	action := "api_key.deactivate"
	if active {
		action = "api_key.activate"
	}
	if err := writeAudit(ctx, tx, actorID, "api_key", updated.ID, action, map[string]any{"name": updated.Name}); err != nil {
		return apikey.Key{}, err
	}
	return updated, tx.Commit(ctx)
}
