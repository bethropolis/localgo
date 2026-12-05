package handlers

import (
	"crypto/subtle"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/bethropolis/localgo/pkg/httputil"
)

const (
	pinMaxFailures = 5
	pinBaseLockout = 15 * time.Second
	pinMaxLockout  = 5 * time.Minute
	pinEntryTTL    = 30 * time.Minute
)

type pinEntry struct {
	failures    int
	lockedUntil time.Time
	lastSeen    time.Time
}

// PINLimiter tracks failed PIN attempts per client IP and applies an
// exponential lockout. Entries are evicted lazily so a LAN scan cannot grow
// memory without bound.
type PINLimiter struct {
	mu      sync.Mutex
	entries map[string]*pinEntry
	now     func() time.Time
}

// NewPINLimiter creates an empty limiter.
func NewPINLimiter() *PINLimiter {
	return &PINLimiter{entries: make(map[string]*pinEntry), now: time.Now}
}

// Allow reports whether ip may attempt a PIN now. When blocked, retryAfter is
// the remaining lockout.
func (l *PINLimiter) Allow(ip string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	e, ok := l.entries[ip]
	if !ok {
		return true, 0
	}
	e.lastSeen = now
	if now.Before(e.lockedUntil) {
		return false, e.lockedUntil.Sub(now)
	}
	return true, 0
}

// RecordFailure records a wrong PIN and extends the lockout when the failure
// threshold is reached.
func (l *PINLimiter) RecordFailure(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	e, ok := l.entries[ip]
	if !ok {
		e = &pinEntry{}
		l.entries[ip] = e
	}
	e.failures++
	e.lastSeen = now

	if e.failures >= pinMaxFailures {
		exponent := e.failures - pinMaxFailures
		if exponent > 5 {
			exponent = 5
		}
		d := pinBaseLockout << uint(exponent)
		if d <= 0 || d > pinMaxLockout {
			d = pinMaxLockout
		}
		e.lockedUntil = now.Add(d)
	}
	l.evictLocked(now)
}

// RecordSuccess clears the history for an IP after a valid PIN.
func (l *PINLimiter) RecordSuccess(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, ip)
}

// evictLocked drops idle entries. Caller must hold mu.
func (l *PINLimiter) evictLocked(now time.Time) {
	for ip, e := range l.entries {
		if now.Sub(e.lastSeen) > pinEntryTTL && !now.Before(e.lockedUntil) {
			delete(l.entries, ip)
		}
	}
}

func retryAfterSeconds(d time.Duration) int {
	s := int(d / time.Second)
	if d%time.Second != 0 {
		s++
	}
	if s < 1 {
		s = 1
	}
	return s
}

func setRetryAfter(w http.ResponseWriter, d time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(retryAfterSeconds(d)))
}

// checkPIN enforces the configured PIN with per-IP rate limiting. It writes
// the error response and returns false when the request must stop.
func checkPIN(w http.ResponseWriter, r *http.Request, limiter *PINLimiter, expected string) bool {
	if expected == "" {
		return true
	}
	ip := httputil.RemoteIP(r).String()
	if ok, retry := limiter.Allow(ip); !ok {
		setRetryAfter(w, retry)
		httputil.RespondError(w, http.StatusTooManyRequests, "Too many invalid PIN attempts")
		return false
	}
	pin := r.URL.Query().Get("pin")
	if subtle.ConstantTimeCompare([]byte(pin), []byte(expected)) == 1 {
		limiter.RecordSuccess(ip)
		return true
	}
	limiter.RecordFailure(ip)
	httputil.RespondError(w, http.StatusUnauthorized, "Invalid PIN")
	return false
}
