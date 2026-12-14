// Package audit читає журнал дій. Записи створюються сховищем в тій самій транзакції, що й сама зміна.
package audit

import (
	"context"
	"encoding/json"
	"time"

	"hookline/internal/page"
)

type Entry struct {
	ID         int64
	ActorID    *int64
	ActorEmail *string
	EntityType string
	EntityID   *int64
	Action     string
	Payload    json.RawMessage
	CreatedAt  time.Time
}

type Filter struct {
	ActorID    int64
	EntityType string
	Action     string
	From       *time.Time
	To         *time.Time
}

type Reader interface {
	ListAudit(ctx context.Context, filter Filter, params page.Params) ([]Entry, int, error)
}
