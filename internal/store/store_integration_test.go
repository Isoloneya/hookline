package store

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"hookline/internal/audit"
	"hookline/internal/delivery"
	"hookline/internal/endpoint"
	"hookline/internal/event"
	"hookline/internal/page"
	"hookline/internal/user"
	"hookline/migrations"
)

// Тести працюють з реальним PostgreSQL. Вони виконуються, коли задано HOOKLINE_TEST_DATABASE_URL,
// а ім'я бази закінчується на _test: перед запуском схема public створюється заново.
func openTestDB(t *testing.T) *Postgres {
	t.Helper()
	raw := os.Getenv("HOOKLINE_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("HOOKLINE_TEST_DATABASE_URL is not set")
	}
	parsed, err := url.Parse(raw)
	if err != nil || !strings.HasSuffix(strings.TrimPrefix(parsed.Path, "/"), "_test") {
		t.Fatalf("refusing to reset a database whose name does not end with _test: %s", parsed.Path)
	}
	ctx := context.Background()
	db, err := Open(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if _, err := db.pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Migrate(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}
	return db
}

func mustAdmin(t *testing.T, db *Postgres) user.User {
	t.Helper()
	created, err := db.CreateUser(context.Background(), 0, "admin@example.com", "hash", user.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	return created
}

func TestEndpointLifecycle(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	admin := mustAdmin(t, db)
	service := endpoint.NewService(db, true)

	created, secret, err := service.Create(ctx, admin.ID, endpoint.Input{
		URL: "https://example.com/a", Description: "orders", EventTypes: []string{"order.paid", "order.refunded"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Часткове оновлення не повинно стирати решту полів.
	disabled := false
	updated, err := service.Update(ctx, admin.ID, created.ID, endpoint.Patch{IsActive: &disabled})
	if err != nil {
		t.Fatal(err)
	}
	if updated.IsActive || updated.URL != created.URL || updated.Description != "orders" || len(updated.EventTypes) != 2 {
		t.Fatalf("partial update changed other fields: %+v", updated)
	}
	if !updated.UpdatedAt.After(created.UpdatedAt) && !updated.UpdatedAt.Equal(created.UpdatedAt) {
		t.Fatal("updated_at must not go backwards")
	}

	types := []string{"invoice.created"}
	updated, err = service.Update(ctx, admin.ID, created.ID, endpoint.Patch{EventTypes: &types})
	if err != nil || len(updated.EventTypes) != 1 || updated.EventTypes[0] != "invoice.created" {
		t.Fatalf("event types update failed: %+v %v", updated, err)
	}

	// Ротація секрету змінює збережене значення, а аудит не містить секретів.
	var stored string
	if err := db.pool.QueryRow(ctx, `SELECT secret FROM endpoints WHERE id = $1`, created.ID).Scan(&stored); err != nil || stored != secret {
		t.Fatalf("stored secret = %q, want %q (err %v)", stored, secret, err)
	}
	_, rotated, err := service.RotateSecret(ctx, admin.ID, created.ID)
	if err != nil || rotated == secret {
		t.Fatalf("rotation must produce a new secret (err %v)", err)
	}
	if err := db.pool.QueryRow(ctx, `SELECT secret FROM endpoints WHERE id = $1`, created.ID).Scan(&stored); err != nil || stored != rotated {
		t.Fatalf("stored secret after rotation = %q, want %q", stored, rotated)
	}

	entries, _, err := db.ListAudit(ctx, audit.Filter{EntityType: "endpoint"}, page.Params{Page: 1, Size: 50})
	if err != nil {
		t.Fatal(err)
	}
	actions := map[string]bool{}
	for _, entry := range entries {
		actions[entry.Action] = true
		if strings.Contains(string(entry.Payload), secret) || strings.Contains(string(entry.Payload), rotated) {
			t.Fatalf("audit entry %s leaks a secret: %s", entry.Action, entry.Payload)
		}
		if entry.ActorEmail == nil || *entry.ActorEmail != "admin@example.com" {
			t.Fatalf("audit entry must carry the actor email: %+v", entry)
		}
	}
	for _, want := range []string{"endpoint.create", "endpoint.update", "endpoint.rotate_secret"} {
		if !actions[want] {
			t.Errorf("audit log is missing %s", want)
		}
	}

	active := true
	items, total, err := service.List(ctx, endpoint.Filter{IsActive: &active}, page.Params{Page: 1, Size: 10})
	if err != nil || total != 0 || len(items) != 0 {
		t.Fatalf("disabled endpoint must not be listed as active: %d %v", total, err)
	}
	items, total, _ = service.List(ctx, endpoint.Filter{}, page.Params{Page: 1, Size: 10})
	if total != 1 || len(items) != 1 {
		t.Fatalf("list returned %d/%d", len(items), total)
	}

	if _, err := service.Update(ctx, admin.ID, 9999, endpoint.Patch{IsActive: &active}); !errors.Is(err, endpoint.ErrNotFound) {
		t.Fatalf("unknown endpoint: %v", err)
	}
	if _, _, err := service.RotateSecret(ctx, admin.ID, 9999); !errors.Is(err, endpoint.ErrNotFound) {
		t.Fatalf("unknown endpoint rotation: %v", err)
	}
}

func TestDeliveryHistoryRetryAndStats(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	admin := mustAdmin(t, db)
	endpoints := endpoint.NewService(db, true)
	history := delivery.NewHistory(db)

	first, _, err := endpoints.Create(ctx, admin.ID, endpoint.Input{URL: "https://example.com/a", EventTypes: []string{"order.paid"}})
	if err != nil {
		t.Fatal(err)
	}
	second, _, _ := endpoints.Create(ctx, admin.ID, endpoint.Input{URL: "https://example.com/b", EventTypes: []string{"order.paid", "other"}})
	off, _, _ := endpoints.Create(ctx, admin.ID, endpoint.Input{URL: "https://example.com/off", EventTypes: []string{"order.paid"}})
	disabled := false
	if _, err := endpoints.Update(ctx, admin.ID, off.ID, endpoint.Patch{IsActive: &disabled}); err != nil {
		t.Fatal(err)
	}

	var keyID int64
	if err := db.pool.QueryRow(ctx, `INSERT INTO api_keys (name, key_hash, prefix) VALUES ('k', 'h', 'hl_aaaaa') RETURNING id`).Scan(&keyID); err != nil {
		t.Fatal(err)
	}
	accepted, err := db.Create(ctx, event.Input{APIKeyID: keyID, Type: "order.paid", Payload: []byte(`{"id":7}`)})
	if err != nil {
		t.Fatal(err)
	}
	if accepted.Deliveries != 2 {
		t.Fatalf("deliveries = %d, want 2 (the disabled endpoint must not receive any)", accepted.Deliveries)
	}

	// Обробка воркером: перша доставка успішна, друга закінчується dead.
	jobs, err := db.Claim(ctx, 10, time.Minute)
	if err != nil || len(jobs) != 2 {
		t.Fatalf("claim returned %d jobs (err %v)", len(jobs), err)
	}
	ok, bad := 200, 500
	for _, job := range jobs {
		if job.URL == "https://example.com/a" {
			err = db.Finish(ctx, job, delivery.Result{Status: delivery.StatusDelivered, StatusCode: &ok, DurationMs: 12})
		} else {
			err = db.Finish(ctx, job, delivery.Result{Status: delivery.StatusDead, StatusCode: &bad, Body: "boom", DurationMs: 30})
		}
		if err != nil {
			t.Fatal(err)
		}
	}

	items, total, err := history.List(ctx, delivery.Filter{Status: delivery.StatusDead}, page.Params{Page: 1, Size: 10})
	if err != nil || total != 1 || items[0].EndpointID != second.ID {
		t.Fatalf("status filter: total=%d err=%v items=%+v", total, err, items)
	}
	items, total, _ = history.List(ctx, delivery.Filter{EndpointID: first.ID}, page.Params{Page: 1, Size: 10})
	if total != 1 || items[0].Status != delivery.StatusDelivered || items[0].EventType != "order.paid" {
		t.Fatalf("endpoint filter: %+v", items)
	}
	_, total, _ = history.List(ctx, delivery.Filter{EventType: "nothing"}, page.Params{Page: 1, Size: 10})
	if total != 0 {
		t.Fatalf("event type filter returned %d", total)
	}
	_, total, _ = history.List(ctx, delivery.Filter{}, page.Params{Page: 2, Size: 1})
	if total != 2 {
		t.Fatalf("pagination must keep the total: %d", total)
	}
	future := time.Now().Add(time.Hour)
	_, total, _ = history.List(ctx, delivery.Filter{From: &future}, page.Params{Page: 1, Size: 10})
	if total != 0 {
		t.Fatalf("period filter returned %d", total)
	}

	deadItems, _, _ := history.List(ctx, delivery.Filter{Status: delivery.StatusDead}, page.Params{Page: 1, Size: 10})
	deadID := deadItems[0].ID

	detail, err := history.Get(ctx, deadID)
	if err != nil || len(detail.Log) != 1 || detail.Log[0].StatusCode == nil || *detail.Log[0].StatusCode != 500 ||
		detail.Log[0].ResponseBody == nil || *detail.Log[0].ResponseBody != "boom" || string(detail.Payload) != `{"id": 7}` {
		t.Fatalf("detail: %+v err=%v", detail, err)
	}
	if _, err := history.Get(ctx, 9999); !errors.Is(err, delivery.ErrNotFound) {
		t.Fatalf("unknown delivery: %v", err)
	}

	stats, err := history.Stats(ctx)
	if err != nil || stats.ByStatus["delivered"] != 1 || stats.ByStatus["dead"] != 1 || stats.ByStatus["pending"] != 0 ||
		stats.Attempts24h != 2 || stats.SuccessRate24 == nil || *stats.SuccessRate24 != 0.5 {
		t.Fatalf("stats: %+v err=%v", stats, err)
	}

	// Ручний повтор: лічильник спроб зберігається, доставка знову доступна воркеру.
	retried, err := history.Retry(ctx, admin.ID, deadID)
	if err != nil || retried.Status != "pending" || retried.Attempts != 1 {
		t.Fatalf("retry: %+v err=%v", retried, err)
	}
	jobs, err = db.Claim(ctx, 10, time.Minute)
	if err != nil || len(jobs) != 1 || jobs[0].DeliveryID != deadID || jobs[0].Attempts != 1 {
		t.Fatalf("a retried delivery must be claimable with its attempts kept: %+v err=%v", jobs, err)
	}
	if err := db.Finish(ctx, jobs[0], delivery.Result{Status: delivery.StatusDelivered, StatusCode: &ok, DurationMs: 5}); err != nil {
		t.Fatal(err)
	}
	detail, _ = history.Get(ctx, deadID)
	if len(detail.Log) != 2 || detail.Log[1].Number != 2 {
		t.Fatalf("the retry must add a second attempt: %+v", detail.Log)
	}

	if _, err := history.Retry(ctx, admin.ID, deadID); !errors.Is(err, delivery.ErrNotRetryable) {
		t.Fatalf("delivered deliveries cannot be retried: %v", err)
	}
	if _, err := history.Retry(ctx, admin.ID, 9999); !errors.Is(err, delivery.ErrNotFound) {
		t.Fatalf("unknown delivery: %v", err)
	}

	entries, _, _ := db.ListAudit(ctx, audit.Filter{Action: "delivery.retry"}, page.Params{Page: 1, Size: 10})
	if len(entries) != 1 || entries[0].EntityID == nil || *entries[0].EntityID != deadID {
		t.Fatalf("manual retry must be audited: %+v", entries)
	}
}

func TestAPIKeyLifecycle(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	admin := mustAdmin(t, db)

	row, err := db.CreateKey(ctx, admin.ID, "billing", "hash-1", "hl_abcde")
	if err != nil {
		t.Fatal(err)
	}
	keys, err := db.ListKeys(ctx)
	if err != nil || len(keys) != 1 || keys[0].Prefix != "hl_abcde" {
		t.Fatalf("list: %+v %v", keys, err)
	}
	if id, err := db.APIKeyByHash(ctx, "hash-1"); err != nil || id != row.ID {
		t.Fatalf("a fresh key must authenticate: %d %v", id, err)
	}
	if _, err := db.SetKeyActive(ctx, admin.ID, row.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := db.APIKeyByHash(ctx, "hash-1"); !errors.Is(err, event.ErrNotFound) {
		t.Fatalf("a deactivated key must be rejected: %v", err)
	}
	if _, err := db.SetKeyActive(ctx, admin.ID, 9999, false); err == nil {
		t.Fatal("unknown key must return an error")
	}
	entries, total, _ := db.ListAudit(ctx, audit.Filter{ActorID: admin.ID, EntityType: "api_key"}, page.Params{Page: 1, Size: 10})
	if total != 2 || len(entries) != 2 {
		t.Fatalf("api key changes must be audited: %d", total)
	}
}
