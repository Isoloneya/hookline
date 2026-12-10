package httpapi

import (
	"testing"
	"time"
)

func TestLimiterBlocksAfterMaxFailuresAndRecovers(t *testing.T) {
	clock := time.Unix(1_000, 0)
	limiter := newLoginLimiter(3, time.Minute, func() time.Time { return clock })

	for range 3 {
		if ok, _ := limiter.Allow("a"); !ok {
			t.Fatal("must allow before the limit")
		}
		limiter.Fail("a")
	}
	ok, wait := limiter.Allow("a")
	if ok || wait <= 0 || wait > time.Minute {
		t.Fatalf("must block: %v %v", ok, wait)
	}
	if ok, _ := limiter.Allow("b"); !ok {
		t.Fatal("other keys must not be affected")
	}

	clock = clock.Add(61 * time.Second)
	if ok, _ := limiter.Allow("a"); !ok {
		t.Fatal("must allow after the window")
	}
}

func TestLimiterReset(t *testing.T) {
	limiter := newLoginLimiter(1, time.Minute, time.Now)
	limiter.Fail("a")
	if ok, _ := limiter.Allow("a"); ok {
		t.Fatal("must block")
	}
	limiter.Reset("a")
	if ok, _ := limiter.Allow("a"); !ok {
		t.Fatal("must allow after reset")
	}
}
