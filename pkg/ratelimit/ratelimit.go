// Package ratelimit provides a small, dependency-free token-bucket limiter
// for throttling network transfers.
package ratelimit

import (
	"context"
	"fmt"
	"io"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/bethropolis/localgo/pkg/cli"
)

const (
	minBurst = 32 * 1024
	maxBurst = 256 * 1024
)

// Limiter is a token bucket measured in bytes. A nil *Limiter is a no-op.
type Limiter struct {
	mu     sync.Mutex
	rate   float64
	burst  float64
	tokens float64
	last   time.Time
}

// New returns a limiter for bytesPerSec, or nil when the rate is not positive.
func New(bytesPerSec int64) *Limiter {
	if bytesPerSec <= 0 {
		return nil
	}
	burst := float64(bytesPerSec) / 4
	if burst < minBurst {
		burst = minBurst
	}
	if burst > maxBurst {
		burst = maxBurst
	}
	if burst > float64(bytesPerSec) {
		burst = float64(bytesPerSec)
	}
	return &Limiter{
		rate:   float64(bytesPerSec),
		burst:  burst,
		tokens: burst,
		last:   time.Now(),
	}
}

// Wait blocks until n bytes may be sent or ctx is done.
func (l *Limiter) Wait(ctx context.Context, n int) error {
	if l == nil || n <= 0 {
		return nil
	}
	remaining := float64(n)
	for remaining > 0 {
		l.mu.Lock()
		now := time.Now()
		l.tokens += now.Sub(l.last).Seconds() * l.rate
		if l.tokens > l.burst {
			l.tokens = l.burst
		}
		l.last = now

		if l.tokens >= 1 {
			take := math.Min(remaining, l.tokens)
			l.tokens -= take
			remaining -= take
			l.mu.Unlock()
			continue
		}

		wait := time.Duration((1 - l.tokens) / l.rate * float64(time.Second))
		l.mu.Unlock()
		if wait <= 0 {
			wait = time.Millisecond
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
	return nil
}

type limitedReader struct {
	ctx context.Context
	r   io.Reader
	l   *Limiter
}

// NewReader wraps r so reads are throttled to bytesPerSec. A non-positive rate
// returns r unchanged.
func NewReader(ctx context.Context, r io.Reader, bytesPerSec int64) io.Reader {
	l := New(bytesPerSec)
	if l == nil {
		return r
	}
	return &limitedReader{ctx: ctx, r: r, l: l}
}

// NewReaderWithLimiter wraps r with an existing limiter so several readers
// share one bandwidth budget.
func NewReaderWithLimiter(ctx context.Context, r io.Reader, l *Limiter) io.Reader {
	if l == nil {
		return r
	}
	return &limitedReader{ctx: ctx, r: r, l: l}
}

func (lr *limitedReader) Read(p []byte) (int, error) {
	n, err := lr.r.Read(p)
	if n > 0 {
		if werr := lr.l.Wait(lr.ctx, n); werr != nil {
			return 0, werr
		}
	}
	return n, err
}

type limitedWriter struct {
	ctx context.Context
	w   io.Writer
	l   *Limiter
}

// NewWriter wraps w so writes are throttled to bytesPerSec.
func NewWriter(ctx context.Context, w io.Writer, bytesPerSec int64) io.Writer {
	l := New(bytesPerSec)
	if l == nil {
		return w
	}
	return &limitedWriter{ctx: ctx, w: w, l: l}
}

func (lw *limitedWriter) Write(p []byte) (int, error) {
	if err := lw.l.Wait(lw.ctx, len(p)); err != nil {
		return 0, err
	}
	return lw.w.Write(p)
}

// ParseRate parses rates such as "10MB", "500KB", "10M", "10MB/s" or "0".
func ParseRate(s string) (int64, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, "/s")
	s = strings.TrimSuffix(s, "/S")
	if s == "" || s == "0" {
		return 0, nil
	}
	n, err := cli.ParseSize(s)
	if err != nil {
		return 0, fmt.Errorf("invalid rate %q: %w", s, err)
	}
	return n, nil
}
