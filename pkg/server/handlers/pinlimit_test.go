package handlers

import (
	"testing"
	"time"
)

func TestPINLimiter_LockoutAndReset(t *testing.T) {
	lim := NewPINLimiter()
	now := time.Unix(1000, 0)
	lim.now = func() time.Time { return now }
	const ip = "192.168.1.20"

	for i := 0; i < pinMaxFailures-1; i++ {
		lim.RecordFailure(ip)
	}
	if ok, _ := lim.Allow(ip); !ok {
		t.Fatal("should still allow before reaching the threshold")
	}

	lim.RecordFailure(ip) // 5th failure
	ok, retry := lim.Allow(ip)
	if ok {
		t.Fatal("should be locked after the threshold")
	}
	if retry != pinBaseLockout {
		t.Fatalf("retry = %v, want %v", retry, pinBaseLockout)
	}

	now = now.Add(pinBaseLockout)
	if ok, _ := lim.Allow(ip); !ok {
		t.Fatal("should be allowed after the lockout expires")
	}

	lim.RecordFailure(ip) // 6th failure escalates
	_, retry = lim.Allow(ip)
	if retry != 2*pinBaseLockout {
		t.Fatalf("retry = %v, want %v", retry, 2*pinBaseLockout)
	}

	lim.RecordSuccess(ip)
	if ok, _ := lim.Allow(ip); !ok {
		t.Fatal("success should reset the entry")
	}
}

func TestPINLimiter_EvictsIdleEntries(t *testing.T) {
	lim := NewPINLimiter()
	now := time.Unix(2000, 0)
	lim.now = func() time.Time { return now }
	const ip = "10.0.0.7"

	lim.RecordFailure(ip)
	now = now.Add(pinEntryTTL + time.Second)
	lim.RecordFailure("10.0.0.8") // triggers eviction

	if _, ok := lim.entries[ip]; ok {
		t.Fatal("idle entry was not evicted")
	}
}

func TestRetryAfterSeconds(t *testing.T) {
	tests := []struct {
		d    time.Duration
		want int
	}{
		{0, 1},
		{time.Second, 1},
		{1500 * time.Millisecond, 2},
		{15 * time.Second, 15},
	}
	for _, tt := range tests {
		if got := retryAfterSeconds(tt.d); got != tt.want {
			t.Errorf("retryAfterSeconds(%v) = %d, want %d", tt.d, got, tt.want)
		}
	}
}
