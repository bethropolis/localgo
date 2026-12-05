package send

import (
	"strings"
	"testing"

	"github.com/bethropolis/localgo/pkg/model"
)

func TestMatchRecipient(t *testing.T) {
	devices := []*model.Device{
		{Alias: "Pixel", IP: "10.0.0.1", Fingerprint: "abcdef1234567890"},
		{Alias: "Pixel Pad", IP: "10.0.0.2", Fingerprint: "123456abcdef7890"},
		{Alias: "Laptop", IP: "10.0.0.3", Fingerprint: "deadbeefdeadbeef"},
	}

	tests := []struct {
		query   string
		wantIP  string
		wantErr bool
		wantNil bool
	}{
		{"Laptop", "10.0.0.3", false, false},
		{"laptop", "10.0.0.3", false, false},
		{"lap", "10.0.0.3", false, false},
		{"abcdef", "10.0.0.1", false, false},
		{"Pixel", "10.0.0.1", false, false},
		{"pixel", "10.0.0.1", false, false}, // exact case-insensitive wins
		{"pix", "", true, false},            // "Pixel" and "Pixel Pad" both prefix-match
		{"nope", "", false, true},
		{"", "", false, true},
	}
	for _, tt := range tests {
		got, err := matchRecipient(devices, tt.query)
		if tt.wantErr {
			if err == nil {
				t.Errorf("matchRecipient(%q) expected ambiguity error", tt.query)
			}
			continue
		}
		if err != nil {
			t.Errorf("matchRecipient(%q): %v", tt.query, err)
			continue
		}
		if tt.wantNil {
			if got != nil {
				t.Errorf("matchRecipient(%q) = %v, want nil", tt.query, got)
			}
			continue
		}
		if got == nil || got.IP != tt.wantIP {
			t.Errorf("matchRecipient(%q) = %v, want IP %s", tt.query, got, tt.wantIP)
		}
	}

	_, err := matchRecipient(devices, "pix")
	if err == nil || !strings.Contains(err.Error(), "multiple") {
		t.Errorf("expected an ambiguity error, got %v", err)
	}
}
