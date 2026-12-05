package handlers

import (
	"crypto/subtle"
	"time"
)

// durationT aliases time.Duration so templates and tests share one type.
type durationT = time.Duration

// pinValid compares a supplied PIN with the expected one in constant time.
func pinValid(got, expected string) bool {
	return subtle.ConstantTimeCompare([]byte(got), []byte(expected)) == 1
}
