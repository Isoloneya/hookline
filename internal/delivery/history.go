package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"hookline/internal/page"
)

var (
	ErrNotFound     = errors.New("delivery not found")
	ErrNotRetryable = errors.New("only failed or dead deliveries can be retried")
)

type FilterError struct {
	Message string
}

func (e *FilterError) Error() string {
	return e.Message
}

// Summary — рядок стрічки доставок.
type Summary struct {
	ID             int64
	EventID        int64
	EndpointID     int64
	EventType      string
	EndpointURL    string
	Status         string
	Attempts       int
	NextAttemptAt  time.Time
	LastStatusCode *int
	LastError      *string
	DeliveredAt    *time.Time
	CreatedAt      time.Time
}

type Attempt struct {
	ID           int64
	Number       int
	StatusCode   *int
	ResponseBody *string
	Error        *string
	DurationMs   int
	CreatedAt    time.Time
}

type Detail struct {
	Summary
	Payload json.RawMessage
	Log     []Attempt
}

type Filter struct {
	Status     string
	EndpointID int64
	EventType  string
	From       *time.Time
	To         *time.Time
}

type Stats struct {
	ByStatus      map[string]int
	Attempts24h   int
	SuccessRate24 *float64
}

// HistoryStore — сховище для стрічки доставок і ручного повтору.
type HistoryStore interface {
	ListDeliveries(ctx context.Context, filter Filter, params page.Params) ([]Summary, int, error)
	DeliveryByID(ctx context.Context, id int64) (Detail, error)
	RetryDelivery(ctx context.Context, actorID, id int64) (Summary, error)
	DeliveryStats(ctx context.Context) (Stats, error)
}

type History struct {
	store HistoryStore
}

func NewHistory(store HistoryStore) *History {
	return &History{store: store}
}

var statuses = map[string]bool{"pending": true, "delivering": true, StatusDelivered: true, StatusFailed: true, StatusDead: true}

func (h *History) List(ctx context.Context, filter Filter, params page.Params) ([]Summary, int, error) {
	if filter.Status != "" && !statuses[filter.Status] {
		return nil, 0, &FilterError{Message: "status must be pending, delivering, delivered, failed or dead"}
	}
	if filter.From != nil && filter.To != nil && filter.To.Before(*filter.From) {
		return nil, 0, &FilterError{Message: "to must not be earlier than from"}
	}
	return h.store.ListDeliveries(ctx, filter, params)
}

func (h *History) Get(ctx context.Context, id int64) (Detail, error) {
	return h.store.DeliveryByID(ctx, id)
}

// Retry повертає доставку failed або dead в чергу. Лічильник спроб не скидається,
// тож доставка отримує одну додаткову спробу.
func (h *History) Retry(ctx context.Context, actorID, id int64) (Summary, error) {
	return h.store.RetryDelivery(ctx, actorID, id)
}

func (h *History) Stats(ctx context.Context) (Stats, error) {
	stats, err := h.store.DeliveryStats(ctx)
	if err != nil {
		return Stats{}, err
	}
	for status := range statuses {
		if _, ok := stats.ByStatus[status]; !ok {
			if stats.ByStatus == nil {
				stats.ByStatus = map[string]int{}
			}
			stats.ByStatus[status] = 0
		}
	}
	return stats, nil
}
