package baki

import (
	"fmt"
	"strings"
)

// NormalisePhone turns a mobile number as a shopkeeper types it — with spaces,
// dashes, a leading 0, a +91 or +63, or none of those — into international
// digits without the plus: 919876543210, 639171234567. That is the form a
// wa.me link and an SMS gateway both take.
//
// Only mobile numbers are accepted, because WhatsApp and SMS both need one:
//   - India: ten digits starting 6, 7, 8 or 9.
//   - Philippines: ten digits starting 9 (written 09xx xxx xxxx at home).
//
// An Indian landline written with its STD code can have the same shape as a
// mobile (080 2345 6789); no rule on digits alone tells them apart, so that
// one gets through and simply fails to reach anyone on WhatsApp.
func NormalisePhone(m Market, raw string) (string, error) {
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '(' || r == ')' || r == '.' || r == '+':
		default:
			return "", fmt.Errorf("%q is not a phone number", raw)
		}
	}
	d := b.String()
	if d == "" {
		return "", fmt.Errorf("a mobile number is required")
	}
	switch m {
	case India:
		d = strings.TrimPrefix(d, "00")
		if len(d) == 12 && strings.HasPrefix(d, "91") {
			d = d[2:]
		} else if len(d) == 11 && d[0] == '0' {
			d = d[1:]
		}
		if len(d) != 10 || d[0] < '6' {
			return "", fmt.Errorf("%q is not an Indian mobile number (10 digits starting 6–9)", raw)
		}
		return "91" + d, nil
	case Philippines:
		d = strings.TrimPrefix(d, "00")
		if len(d) == 12 && strings.HasPrefix(d, "63") {
			d = d[2:]
		} else if len(d) == 11 && d[0] == '0' {
			d = d[1:]
		}
		if len(d) != 10 || d[0] != '9' {
			return "", fmt.Errorf("%q is not a Philippine mobile number (09xx xxx xxxx)", raw)
		}
		return "63" + d, nil
	}
	return "", fmt.Errorf("unknown market %q", m)
}
