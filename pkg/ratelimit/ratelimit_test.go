package ratelimit

import (
	"bytes"
	"context"
	"io"
	"testing"
	"time"
)

func TestParseRate(t *testing.T) {
	tests := []struct {
		in   string
		want int64
	}{
		{"", 0},
		{"0", 0},
		{"10MB", 10 * 1000 * 1000},
		{"10MB/s", 10 * 1000 * 1000},
		{"500KB", 500 * 1000},
		{"10M", 10 << 20},
	}
	for _, tt := range tests {
		got, err := ParseRate(tt.in)
		if err != nil {
			t.Errorf("ParseRate(%q): %v", tt.in, err)
			continue
		}
		if got != tt.want {
			t.Errorf("ParseRate(%q) = %d, want %d", tt.in, got, tt.want)
		}
	}
	if _, err := ParseRate("fast"); err == nil {
		t.Error("expected an error for an invalid rate")
	}
}

func TestNewReader_PassThroughAtZero(t *testing.T) {
	src := bytes.NewReader([]byte("hello"))
	r := NewReader(context.Background(), src, 0)
	if r != io.Reader(src) {
		t.Error("expected the original reader for a zero rate")
	}
}

func TestLimiter_ContextCancellation(t *testing.T) {
	lim := New(1024) // 1 KiB/s, burst capped to 1 KiB
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	start := time.Now()
	err := lim.Wait(ctx, 8*1024)
	if err == nil {
		t.Fatal("expected a context error")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("cancellation took too long: %v", elapsed)
	}
}

func TestLimiter_Throttles(t *testing.T) {
	lim := New(1 << 20) // 1 MiB/s, burst 256 KiB
	start := time.Now()
	if err := lim.Wait(context.Background(), 512*1024); err != nil {
		t.Fatal(err)
	}
	// 512 KiB at 1 MiB/s after a 256 KiB burst should take roughly 250ms.
	if elapsed := time.Since(start); elapsed < 100*time.Millisecond {
		t.Errorf("transfer was not throttled: %v", elapsed)
	}
}
