package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"hookline/internal/user"
)

var _ user.Store = (*Postgres)(nil)

const uniqueViolation = "23505"

const userColumns = `id, email, role, is_active, created_at`

func scanUser(row pgx.Row) (user.User, error) {
	var found user.User
	var role string
	if err := row.Scan(&found.ID, &found.Email, &role, &found.IsActive, &found.CreatedAt); err != nil {
		return user.User{}, err
	}
	found.Role = user.Role(role)
	return found, nil
}

func (p *Postgres) UserByEmail(ctx context.Context, email string) (user.User, string, error) {
	var found user.User
	var role, hash string
	err := p.pool.QueryRow(ctx, `SELECT `+userColumns+`, password_hash FROM users WHERE email = $1`, email).
		Scan(&found.ID, &found.Email, &role, &found.IsActive, &found.CreatedAt, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return user.User{}, "", user.ErrNotFound
	}
	if err != nil {
		return user.User{}, "", err
	}
	found.Role = user.Role(role)
	return found, hash, nil
}

func (p *Postgres) UserByID(ctx context.Context, id int64) (user.User, error) {
	found, err := scanUser(p.pool.QueryRow(ctx, `SELECT `+userColumns+` FROM users WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return user.User{}, user.ErrNotFound
	}
	return found, err
}

func (p *Postgres) ListUsers(ctx context.Context) ([]user.User, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+userColumns+` FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []user.User
	for rows.Next() {
		found, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, found)
	}
	return users, rows.Err()
}

func (p *Postgres) CreateUser(ctx context.Context, actorID int64, email, passwordHash string, role user.Role) (user.User, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return user.User{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	created, err := scanUser(tx.QueryRow(ctx,
		`INSERT INTO users (email, password_hash, role) VALUES ($1, $2, $3) RETURNING `+userColumns,
		email, passwordHash, string(role)))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		return user.User{}, user.ErrEmailTaken
	}
	if err != nil {
		return user.User{}, err
	}
	if err := writeAudit(ctx, tx, actorID, "user", created.ID, "user.create", map[string]any{"email": created.Email, "role": created.Role}); err != nil {
		return user.User{}, err
	}
	return created, tx.Commit(ctx)
}

func (p *Postgres) UpdateUser(ctx context.Context, actorID, id int64, role *user.Role, active *bool) (user.User, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return user.User{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var roleValue *string
	if role != nil {
		value := string(*role)
		roleValue = &value
	}
	updated, err := scanUser(tx.QueryRow(ctx,
		`UPDATE users SET role = COALESCE($2::text, role), is_active = COALESCE($3::boolean, is_active)
		 WHERE id = $1 RETURNING `+userColumns,
		id, roleValue, active))
	if errors.Is(err, pgx.ErrNoRows) {
		return user.User{}, user.ErrNotFound
	}
	if err != nil {
		return user.User{}, err
	}
	if err := writeAudit(ctx, tx, actorID, "user", updated.ID, "user.update", map[string]any{"role": updated.Role, "is_active": updated.IsActive}); err != nil {
		return user.User{}, err
	}
	return updated, tx.Commit(ctx)
}

func writeAudit(ctx context.Context, tx pgx.Tx, actorID int64, entityType string, entityID int64, action string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	var actor *int64
	if actorID > 0 {
		actor = &actorID
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO audit_log (actor_id, entity_type, entity_id, action, payload) VALUES ($1, $2, $3, $4, $5)`,
		actor, entityType, entityID, action, data)
	return err
}
