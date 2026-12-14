package store

import (
	"context"
	"fmt"
	"strings"

	"hookline/internal/audit"
	"hookline/internal/page"
)

var _ audit.Reader = (*Postgres)(nil)

func (p *Postgres) ListAudit(ctx context.Context, filter audit.Filter, params page.Params) ([]audit.Entry, int, error) {
	var conditions []string
	var args []any
	add := func(condition string, value any) {
		args = append(args, value)
		conditions = append(conditions, fmt.Sprintf(condition, len(args)))
	}
	if filter.ActorID > 0 {
		add("a.actor_id = $%d", filter.ActorID)
	}
	if filter.EntityType != "" {
		add("a.entity_type = $%d", filter.EntityType)
	}
	if filter.Action != "" {
		add("a.action = $%d", filter.Action)
	}
	if filter.From != nil {
		add("a.created_at >= $%d", *filter.From)
	}
	if filter.To != nil {
		add("a.created_at <= $%d", *filter.To)
	}
	where := ""
	if len(conditions) > 0 {
		where = " WHERE " + strings.Join(conditions, " AND ")
	}

	var total int
	if err := p.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log a`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	args = append(args, params.Size, params.Offset())
	rows, err := p.pool.Query(ctx,
		`SELECT a.id, a.actor_id, u.email, a.entity_type, a.entity_id, a.action, a.payload, a.created_at
		 FROM audit_log a LEFT JOIN users u ON u.id = a.actor_id`+where+
			fmt.Sprintf(` ORDER BY a.id DESC LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := []audit.Entry{}
	for rows.Next() {
		var entry audit.Entry
		if err := rows.Scan(&entry.ID, &entry.ActorID, &entry.ActorEmail, &entry.EntityType, &entry.EntityID,
			&entry.Action, &entry.Payload, &entry.CreatedAt); err != nil {
			return nil, 0, err
		}
		items = append(items, entry)
	}
	return items, total, rows.Err()
}
