package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"hookline/internal/endpoint"
	"hookline/internal/page"
)

var _ endpoint.Store = (*Postgres)(nil)

const endpointColumns = `id, url, description, event_types, is_active, created_at, updated_at`

func scanEndpoint(row pgx.Row) (endpoint.Endpoint, error) {
	var found endpoint.Endpoint
	err := row.Scan(&found.ID, &found.URL, &found.Description, &found.EventTypes, &found.IsActive, &found.CreatedAt, &found.UpdatedAt)
	return found, err
}

func (p *Postgres) ListEndpoints(ctx context.Context, filter endpoint.Filter, params page.Params) ([]endpoint.Endpoint, int, error) {
	var total int
	if err := p.pool.QueryRow(ctx,
		`SELECT count(*) FROM endpoints WHERE ($1::boolean IS NULL OR is_active = $1)`, filter.IsActive).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := p.pool.Query(ctx,
		`SELECT `+endpointColumns+` FROM endpoints WHERE ($1::boolean IS NULL OR is_active = $1)
		 ORDER BY id DESC LIMIT $2 OFFSET $3`, filter.IsActive, params.Size, params.Offset())
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := []endpoint.Endpoint{}
	for rows.Next() {
		found, err := scanEndpoint(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, found)
	}
	return items, total, rows.Err()
}

func (p *Postgres) EndpointByID(ctx context.Context, id int64) (endpoint.Endpoint, error) {
	found, err := scanEndpoint(p.pool.QueryRow(ctx, `SELECT `+endpointColumns+` FROM endpoints WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return endpoint.Endpoint{}, endpoint.ErrNotFound
	}
	return found, err
}

func (p *Postgres) CreateEndpoint(ctx context.Context, actorID int64, input endpoint.Input) (endpoint.Endpoint, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return endpoint.Endpoint{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	created, err := scanEndpoint(tx.QueryRow(ctx,
		`INSERT INTO endpoints (url, description, secret, event_types) VALUES ($1, $2, $3, $4) RETURNING `+endpointColumns,
		input.URL, input.Description, input.Secret, input.EventTypes))
	if err != nil {
		return endpoint.Endpoint{}, err
	}
	// Секрет у журнал не потрапляє.
	if err := writeAudit(ctx, tx, actorID, "endpoint", created.ID, "endpoint.create",
		map[string]any{"url": created.URL, "event_types": created.EventTypes}); err != nil {
		return endpoint.Endpoint{}, err
	}
	return created, tx.Commit(ctx)
}

func (p *Postgres) UpdateEndpoint(ctx context.Context, actorID, id int64, patch endpoint.Patch) (endpoint.Endpoint, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return endpoint.Endpoint{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var eventTypes []string
	if patch.EventTypes != nil {
		eventTypes = *patch.EventTypes
	}
	updated, err := scanEndpoint(tx.QueryRow(ctx,
		`UPDATE endpoints SET
		     url = COALESCE($2::text, url),
		     description = COALESCE($3::text, description),
		     event_types = COALESCE($4::text[], event_types),
		     is_active = COALESCE($5::boolean, is_active),
		     updated_at = now()
		 WHERE id = $1 RETURNING `+endpointColumns,
		id, patch.URL, patch.Description, eventTypes, patch.IsActive))
	if errors.Is(err, pgx.ErrNoRows) {
		return endpoint.Endpoint{}, endpoint.ErrNotFound
	}
	if err != nil {
		return endpoint.Endpoint{}, err
	}
	if err := writeAudit(ctx, tx, actorID, "endpoint", updated.ID, "endpoint.update",
		map[string]any{"url": updated.URL, "event_types": updated.EventTypes, "is_active": updated.IsActive}); err != nil {
		return endpoint.Endpoint{}, err
	}
	return updated, tx.Commit(ctx)
}

func (p *Postgres) RotateSecret(ctx context.Context, actorID, id int64, secret string) (endpoint.Endpoint, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return endpoint.Endpoint{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	updated, err := scanEndpoint(tx.QueryRow(ctx,
		`UPDATE endpoints SET secret = $2, updated_at = now() WHERE id = $1 RETURNING `+endpointColumns, id, secret))
	if errors.Is(err, pgx.ErrNoRows) {
		return endpoint.Endpoint{}, endpoint.ErrNotFound
	}
	if err != nil {
		return endpoint.Endpoint{}, err
	}
	if err := writeAudit(ctx, tx, actorID, "endpoint", updated.ID, "endpoint.rotate_secret", map[string]any{}); err != nil {
		return endpoint.Endpoint{}, err
	}
	return updated, tx.Commit(ctx)
}
