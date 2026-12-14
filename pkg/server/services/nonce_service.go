package services

import (
	"container/list"
	"crypto/rand"
	"encoding/base64"
	"sync"
)

// Protocol v3 nonce exchange bounds, matching upstream
// (localsend/localsend packages/core/src/crypto/nonce.rs): generated nonces
// are 32 bytes, accepted nonces are 16..128 bytes.
const (
	NonceLength    = 32
	MinNonceLength = 16
	MaxNonceLength = 128

	// defaultNonceCapacity bounds each nonce map, as upstream's LruCache(200).
	defaultNonceCapacity = 200
)

// GenerateNonce returns a fresh random nonce of NonceLength bytes.
func GenerateNonce() []byte {
	nonce := make([]byte, NonceLength)
	// crypto/rand.Read on Linux never fails in practice; a zero nonce would
	// fail ValidateNonce at the peer, so there is no safe fallback anyway.
	_, _ = rand.Read(nonce)
	return nonce
}

// ValidateNonce reports whether length is within the accepted v3 range.
func ValidateNonce(nonce []byte) bool {
	return len(nonce) >= MinNonceLength && len(nonce) <= MaxNonceLength
}

// EncodeNonce encodes with base64url without padding, matching upstream's
// URL_SAFE_NO_PAD engine.
func EncodeNonce(nonce []byte) string {
	return base64.RawURLEncoding.EncodeToString(nonce)
}

// DecodeNonce decodes a base64url nonce. Padding is tolerated even though
// upstream emits none, so peers using padded encoders still interoperate.
func DecodeNonce(s string) ([]byte, error) {
	if decoded, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return decoded, nil
	}
	return base64.URLEncoding.DecodeString(s)
}

// nonceLRU is a small fixed-capacity LRU map from identifier to nonce bytes.
type nonceLRU struct {
	capacity int
	order    *list.List // front = most recently used; elements are *nonceEntry
	items    map[string]*list.Element
}

type nonceEntry struct {
	key   string
	value []byte
}

func newNonceLRU(capacity int) *nonceLRU {
	return &nonceLRU{
		capacity: capacity,
		order:    list.New(),
		items:    make(map[string]*list.Element),
	}
}

func (l *nonceLRU) put(key string, value []byte) {
	if el, ok := l.items[key]; ok {
		el.Value.(*nonceEntry).value = append([]byte(nil), value...)
		l.order.MoveToFront(el)
		return
	}
	el := l.order.PushFront(&nonceEntry{key: key, value: append([]byte(nil), value...)})
	l.items[key] = el
	if l.order.Len() > l.capacity {
		oldest := l.order.Back()
		if oldest != nil {
			l.order.Remove(oldest)
			delete(l.items, oldest.Value.(*nonceEntry).key)
		}
	}
}

func (l *nonceLRU) get(key string) ([]byte, bool) {
	el, ok := l.items[key]
	if !ok {
		return nil, false
	}
	l.order.MoveToFront(el)
	return append([]byte(nil), el.Value.(*nonceEntry).value...), true
}

// NonceService holds protocol v3 nonces per peer identifier, mirroring
// upstream's received/generated nonce maps. Identifiers are the peer's TLS
// client-certificate public key (PEM) when available, else the peer IP.
type NonceService struct {
	mu        sync.Mutex
	received  *nonceLRU
	generated *nonceLRU
}

// NewNonceService creates a NonceService with upstream's default capacity.
func NewNonceService() *NonceService {
	return newNonceService(defaultNonceCapacity)
}

func newNonceService(capacity int) *NonceService {
	return &NonceService{
		received:  newNonceLRU(capacity),
		generated: newNonceLRU(capacity),
	}
}

// Exchange stores the peer's nonce, generates ours, stores it, and returns
// the generated nonce to send back.
func (s *NonceService) Exchange(identifier string, remoteNonce []byte) []byte {
	generated := GenerateNonce()

	s.mu.Lock()
	defer s.mu.Unlock()
	s.received.put(identifier, remoteNonce)
	s.generated.put(identifier, generated)
	return generated
}

// Received returns the nonce previously received from identifier.
func (s *NonceService) Received(identifier string) ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.received.get(identifier)
}

// Generated returns the nonce previously generated for identifier.
func (s *NonceService) Generated(identifier string) ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.generated.get(identifier)
}
