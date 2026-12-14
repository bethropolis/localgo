package services

import (
	"bytes"
	"testing"
)

func TestNonceService_ExchangeStoresBothSides(t *testing.T) {
	svc := NewNonceService()
	remote := GenerateNonce()

	generated := svc.Exchange("peer-1", remote)

	if len(generated) != NonceLength {
		t.Fatalf("generated nonce length = %d, want %d", len(generated), NonceLength)
	}
	if bytes.Equal(generated, remote) {
		t.Error("generated nonce must differ from the received nonce")
	}

	received, ok := svc.Received("peer-1")
	if !ok || !bytes.Equal(received, remote) {
		t.Errorf("Received(peer-1) = %v, %v; want the exchanged nonce", received, ok)
	}

	stored, ok := svc.Generated("peer-1")
	if !ok || !bytes.Equal(stored, generated) {
		t.Errorf("Generated(peer-1) = %v, %v; want the returned nonce", stored, ok)
	}

	if _, ok := svc.Received("unknown"); ok {
		t.Error("unknown identifier must not report a received nonce")
	}
}

func TestValidateNonce_Bounds(t *testing.T) {
	cases := []struct {
		length int
		want   bool
	}{
		{0, false},
		{MinNonceLength - 1, false},
		{MinNonceLength, true},
		{NonceLength, true},
		{MaxNonceLength, true},
		{MaxNonceLength + 1, false},
	}
	for _, tc := range cases {
		if got := ValidateNonce(make([]byte, tc.length)); got != tc.want {
			t.Errorf("ValidateNonce(len=%d) = %v, want %v", tc.length, got, tc.want)
		}
	}
}

func TestNonceCodec_RoundTripAndPadding(t *testing.T) {
	nonce := GenerateNonce()
	encoded := EncodeNonce(nonce)

	decoded, err := DecodeNonce(encoded)
	if err != nil || !bytes.Equal(decoded, nonce) {
		t.Fatalf("DecodeNonce(EncodeNonce(nonce)) = %v, %v", decoded, err)
	}

	// Padded base64url (32 bytes -> 44 chars with '=') must also decode.
	padded := encoded
	for len(padded)%4 != 0 {
		padded += "="
	}
	decoded, err = DecodeNonce(padded)
	if err != nil || !bytes.Equal(decoded, nonce) {
		t.Fatalf("DecodeNonce(padded) = %v, %v", decoded, err)
	}

	if _, err := DecodeNonce("!!!not-base64!!!"); err == nil {
		t.Error("invalid base64url must return an error")
	}
}

func TestNonceService_LRUEvictsOldest(t *testing.T) {
	svc := newNonceService(2)

	svc.Exchange("a", GenerateNonce())
	svc.Exchange("b", GenerateNonce())
	// Touch "a" so it becomes most-recently-used, then insert "c": "b" goes.
	if _, ok := svc.Received("a"); !ok {
		t.Fatal("a missing before eviction check")
	}
	svc.Exchange("c", GenerateNonce())

	if _, ok := svc.Received("b"); ok {
		t.Error("b should have been evicted as least recently used")
	}
	if _, ok := svc.Received("a"); !ok {
		t.Error("a should still be present")
	}
	if _, ok := svc.Received("c"); !ok {
		t.Error("c should be present")
	}
}
