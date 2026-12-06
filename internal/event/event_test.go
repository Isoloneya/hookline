package event

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type fakeStore struct {
	keys    map[string]int64
	created []Input
}

func (f *fakeStore) APIKeyByHash(_ context.Context, hash string) (int64, error) {
	id, ok := f.keys[hash]
	if !ok {
		return 0, ErrNotFound
	}
	return id, nil
}

func (f *fakeStore) Create(_ context.Context, input Input) (Result, error) {
	f.created = append(f.created, input)
	return Result{EventID: int64(len(f.created)), Deliveries: 1}, nil
}

func valid() Input {
	return Input{APIKeyID: 1, Type: "order.paid", Payload: json.RawMessage(`{"id":1}`)}
}

func isValidation(err error) bool {
	var v *ValidationError
	return errors.As(err, &v)
}

func TestValidate(t *testing.T) {
	long := valid()
	long.IdempotencyKey = strings.Repeat("k", 129)
	big := valid()
	big.Payload = json.RawMessage(strings.Repeat("1", MaxPayloadBytes+1))
	noPayload := valid()
	noPayload.Payload = nil
	badType := valid()
	badType.Type = "order paid"

	cases := []struct {
		name  string
		input Input
		check func(error) bool
	}{
		{"valid", valid(), func(err error) bool { return err == nil }},
		{"bad type", badType, isValidation},
		{"missing payload", noPayload, isValidation},
		{"long idempotency key", long, isValidation},
		{"payload too large", big, func(err error) bool { return errors.Is(err, ErrPayloadTooLarge) }},
	}
	for _, c := range cases {
		if err := Validate(c.input); !c.check(err) {
			t.Errorf("%s: got %v", c.name, err)
		}
	}
}

func TestAuthenticateRejectsEmptyAndUnknownKeys(t *testing.T) {
	service := NewService(&fakeStore{keys: map[string]int64{}})
	for _, key := range []string{"", "hl_unknown"} {
		if _, err := service.Authenticate(context.Background(), key); !errors.Is(err, ErrUnauthorized) {
			t.Errorf("key %q: %v", key, err)
		}
	}
}

func TestAcceptRejectsInvalidInputBeforeStore(t *testing.T) {
	store := &fakeStore{}
	input := valid()
	input.Type = ""
	if _, err := NewService(store).Accept(context.Background(), input); err == nil {
		t.Fatal("expected error")
	}
	if len(store.created) != 0 {
		t.Fatal("store must not be called")
	}
}
