package delivery

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSignAndVerify(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	body := []byte(`{"id":1}`)
	header := Sign("whsec_x", now, body)

	if err := Verify("whsec_x", header, body, now.Add(time.Minute), 5*time.Minute); err != nil {
		t.Fatalf("valid signature rejected: %v", err)
	}
	if err := Verify("whsec_other", header, body, now, time.Minute); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("wrong secret: %v", err)
	}
	if err := Verify("whsec_x", header, []byte(`{"id":2}`), now, time.Minute); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("tampered body: %v", err)
	}
	if err := Verify("whsec_x", header, body, now.Add(time.Hour), 5*time.Minute); !errors.Is(err, ErrStaleSignature) {
		t.Fatalf("stale: %v", err)
	}
	for _, bad := range []string{"", "garbage", "t=abc,v1=ff", "t=1"} {
		if err := Verify("whsec_x", bad, body, now, time.Minute); !errors.Is(err, ErrBadSignature) {
			t.Errorf("header %q: %v", bad, err)
		}
	}
}

func TestBackoffScheduleAndJitter(t *testing.T) {
	cases := map[int]time.Duration{
		1: 10 * time.Second,
		2: 30 * time.Second,
		3: 2 * time.Minute,
		4: 10 * time.Minute,
		5: 30 * time.Minute,
		6: time.Hour,
		7: 3 * time.Hour,
		9: 3 * time.Hour,
	}
	for attempt, base := range cases {
		if got := Backoff(attempt, 0.5); got != base {
			t.Errorf("attempt %d: got %v want %v", attempt, got, base)
		}
		low, high := Backoff(attempt, 0), Backoff(attempt, 0.999999)
		if low != time.Duration(float64(base)*0.8) || high > time.Duration(float64(base)*1.2) || high <= base {
			t.Errorf("attempt %d: jitter bounds %v %v", attempt, low, high)
		}
	}
}

func TestSenderDeliversSignedRequest(t *testing.T) {
	var header http.Header
	var body []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header = r.Header.Clone()
		body, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	job := Job{DeliveryID: 5, EventID: 9, EventType: "order.paid", Payload: []byte(`{"id":1}`), URL: server.URL, Secret: "whsec_x", Attempts: 2}
	outcome := NewHTTPSender(2*time.Second, true).Send(context.Background(), job)

	if !outcome.Success() || outcome.StatusCode != http.StatusNoContent {
		t.Fatalf("unexpected outcome %+v", outcome)
	}
	if string(body) != `{"id":1}` {
		t.Fatalf("body %q", body)
	}
	checks := map[string]string{
		"X-Hookline-Event-Id":    "9",
		"X-Hookline-Event-Type":  "order.paid",
		"X-Hookline-Delivery-Id": "5",
		"X-Hookline-Attempt":     "3",
		"Content-Type":           "application/json",
	}
	for name, want := range checks {
		if got := header.Get(name); got != want {
			t.Errorf("%s: got %q want %q", name, got, want)
		}
	}
	if err := Verify("whsec_x", header.Get("X-Hookline-Signature"), body, time.Now(), time.Minute); err != nil {
		t.Fatalf("signature: %v", err)
	}
}

func TestSenderFailures(t *testing.T) {
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("boom"))
	}))
	defer failing.Close()
	redirecting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	}))
	defer redirecting.Close()
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(300 * time.Millisecond)
	}))
	defer slow.Close()

	sender := NewHTTPSender(100*time.Millisecond, true)

	out := sender.Send(context.Background(), Job{URL: failing.URL, Payload: []byte(`{}`)})
	if out.Success() || out.StatusCode != 500 || out.Body != "boom" {
		t.Errorf("500: %+v", out)
	}
	out = sender.Send(context.Background(), Job{URL: redirecting.URL, Payload: []byte(`{}`)})
	if out.Success() || out.StatusCode != http.StatusFound {
		t.Errorf("redirect must not be followed: %+v", out)
	}
	out = sender.Send(context.Background(), Job{URL: slow.URL, Payload: []byte(`{}`)})
	if out.Success() || out.Err == "" {
		t.Errorf("timeout: %+v", out)
	}
	out = sender.Send(context.Background(), Job{URL: "http://127.0.0.1:1", Payload: []byte(`{}`)})
	if out.Success() || out.Err == "" {
		t.Errorf("connection refused: %+v", out)
	}
	out = sender.Send(context.Background(), Job{URL: "::bad::", Payload: []byte(`{}`)})
	if out.Success() || out.Err == "" {
		t.Errorf("bad url: %+v", out)
	}
}

func TestSenderBlocksPrivateTargets(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	defer server.Close()

	out := NewHTTPSender(time.Second, false).Send(context.Background(), Job{URL: server.URL, Payload: []byte(`{}`)})
	if out.Success() || called || !strings.Contains(out.Err, ErrBlockedTarget.Error()) {
		t.Fatalf("private target must be blocked: called=%v %+v", called, out)
	}
}

type fakeQueue struct {
	mu       sync.Mutex
	jobs     []Job
	finished []Result
	done     chan struct{}
}

func (q *fakeQueue) Claim(_ context.Context, limit int, _ time.Duration) ([]Job, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	n := min(limit, len(q.jobs))
	claimed := q.jobs[:n]
	q.jobs = q.jobs[n:]
	return claimed, nil
}

func (q *fakeQueue) Finish(_ context.Context, _ Job, result Result) error {
	q.mu.Lock()
	q.finished = append(q.finished, result)
	q.mu.Unlock()
	q.done <- struct{}{}
	return nil
}

type fakeSender struct{ outcome Outcome }

func (s fakeSender) Send(context.Context, Job) Outcome { return s.outcome }

func newTestWorker(queue Queue, outcome Outcome, maxAttempts int) *Worker {
	return NewWorker(Options{
		Queue:       queue,
		Sender:      fakeSender{outcome},
		Logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		Concurrency: 2,
		Poll:        5 * time.Millisecond,
		MaxAttempts: maxAttempts,
		Now:         func() time.Time { return time.Unix(1000, 0) },
		Random:      func() float64 { return 0.5 },
	})
}

func TestProcessStatuses(t *testing.T) {
	cases := []struct {
		name     string
		outcome  Outcome
		attempts int
		status   string
		retryIn  time.Duration
	}{
		{"success", Outcome{StatusCode: 200}, 0, StatusDelivered, 0},
		{"first failure retries in 10s", Outcome{StatusCode: 500}, 0, StatusFailed, 10 * time.Second},
		{"network error retries", Outcome{Err: "refused"}, 2, StatusFailed, 2 * time.Minute},
		{"last attempt is dead", Outcome{StatusCode: 503}, 7, StatusDead, 0},
		{"success on last attempt", Outcome{StatusCode: 204}, 7, StatusDelivered, 0},
	}
	for _, c := range cases {
		queue := &fakeQueue{done: make(chan struct{}, 1)}
		worker := newTestWorker(queue, c.outcome, 8)
		worker.process(context.Background(), Job{Attempts: c.attempts})

		result := queue.finished[0]
		if result.Status != c.status {
			t.Errorf("%s: status %q want %q", c.name, result.Status, c.status)
		}
		if c.retryIn > 0 {
			if result.NextAttemptAt == nil || result.NextAttemptAt.Sub(time.Unix(1000, 0)) != c.retryIn {
				t.Errorf("%s: next attempt %v want +%v", c.name, result.NextAttemptAt, c.retryIn)
			}
		} else if result.NextAttemptAt != nil {
			t.Errorf("%s: unexpected next attempt", c.name)
		}
	}
}

func TestRunProcessesJobsAndStopsOnCancel(t *testing.T) {
	queue := &fakeQueue{done: make(chan struct{}, 10), jobs: []Job{{DeliveryID: 1}, {DeliveryID: 2}, {DeliveryID: 3}}}
	worker := newTestWorker(queue, Outcome{StatusCode: 200}, 8)

	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		worker.Run(ctx)
		close(stopped)
	}()

	for range 3 {
		select {
		case <-queue.done:
		case <-time.After(2 * time.Second):
			t.Fatal("jobs were not processed")
		}
	}
	cancel()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not stop")
	}
}

type recordingObserver struct {
	mu       sync.Mutex
	statuses []string
}

func (o *recordingObserver) ObserveAttempt(_ Outcome, status string) {
	o.mu.Lock()
	o.statuses = append(o.statuses, status)
	o.mu.Unlock()
}

func TestProcessNotifiesObserver(t *testing.T) {
	observer := &recordingObserver{}
	queue := &fakeQueue{done: make(chan struct{}, 3)}
	worker := newTestWorker(queue, Outcome{StatusCode: 500}, 2)
	worker.opts.Observer = observer

	worker.process(context.Background(), Job{Attempts: 0})
	worker.process(context.Background(), Job{Attempts: 1})

	if len(observer.statuses) != 2 || observer.statuses[0] != StatusFailed || observer.statuses[1] != StatusDead {
		t.Fatalf("unexpected statuses %v", observer.statuses)
	}
}
