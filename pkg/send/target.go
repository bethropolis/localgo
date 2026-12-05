package send

import (
	"fmt"
	"strings"

	"github.com/bethropolis/localgo/pkg/model"
)

// matchRecipient resolves a user-supplied recipient query against discovered
// devices. It returns (nil, nil) when nothing matches, and an error when the
// query is ambiguous. Matching order: exact alias, case-insensitive alias,
// then a unique case-insensitive alias or fingerprint prefix.
func matchRecipient(devices []*model.Device, query string) (*model.Device, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}

	for _, d := range devices {
		if d.Alias == q {
			return d, nil
		}
	}

	var matches []*model.Device
	for _, d := range devices {
		if strings.EqualFold(d.Alias, q) {
			matches = append(matches, d)
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		return nil, ambiguousRecipient(q, matches)
	}

	lq := strings.ToLower(q)
	matches = matches[:0]
	for _, d := range devices {
		if strings.HasPrefix(strings.ToLower(d.Alias), lq) {
			matches = append(matches, d)
			continue
		}
		if len(q) >= 6 && strings.HasPrefix(strings.ToLower(d.Fingerprint), lq) {
			matches = append(matches, d)
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		return nil, ambiguousRecipient(q, matches)
	}
	return nil, nil
}

// MatchRecipient exposes recipient matching for other commands (pull, trust).
func MatchRecipient(devices []*model.Device, query string) (*model.Device, error) {
	return matchRecipient(devices, query)
}

func ambiguousRecipient(query string, devices []*model.Device) error {
	var b strings.Builder
	fmt.Fprintf(&b, "recipient %q matches multiple devices: ", query)
	for i, d := range devices {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "%s (%s)", d.Alias, d.IP)
	}
	return fmt.Errorf("%s", b.String())
}
