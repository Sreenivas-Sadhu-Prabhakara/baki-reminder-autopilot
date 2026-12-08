package baki

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Money is always an integer count of minor units — paise in India, centavos in
// the Philippines. Nothing in this tool does currency arithmetic in floating
// point.

// Market decides the currency, the phone numbering and the payment rail.
type Market string

const (
	India       Market = "IN"
	Philippines Market = "PH"
)

// ParseMarket accepts IN or PH.
func ParseMarket(s string) (Market, error) {
	switch Market(strings.ToUpper(strings.TrimSpace(s))) {
	case India:
		return India, nil
	case Philippines:
		return Philippines, nil
	}
	return "", fmt.Errorf("%q is not a market: use IN or PH", s)
}

// Symbol is the currency sign for people reading a screen or a WhatsApp message.
func (m Market) Symbol() string {
	if m == Philippines {
		return "₱"
	}
	return "₹"
}

// SMSSymbol is the currency written in plain letters. ₹ and ₱ are both outside
// the GSM 7-bit alphabet, and one of them in an SMS switches the whole message
// to UCS-2, which cuts a segment from 160 characters to 70.
func (m Market) SMSSymbol() string {
	if m == Philippines {
		return "PHP "
	}
	return "Rs."
}

// MaxBalanceMinor caps one entry at 1,00,00,000.00 / 10,000,000.00 so every sum
// stays far inside int64. Nobody runs a neighbourhood tab that size.
const MaxBalanceMinor int64 = 1_000_000_000

// ParseMinor reads an amount typed as "120", "120.5" or "1,20,000.50" into
// minor units, exactly. More than two decimal places is refused rather than
// rounded: an amount is something the owner typed and should mean what it says.
func ParseMinor(s string) (int64, error) {
	raw := strings.TrimSpace(strings.ReplaceAll(s, ",", ""))
	for _, sym := range []string{"₹", "₱", "Rs.", "Rs", "PHP", "INR"} {
		raw = strings.TrimSpace(strings.TrimPrefix(raw, sym))
	}
	if raw == "" {
		return 0, errors.New("an amount is required")
	}
	whole, frac, hasDot := strings.Cut(raw, ".")
	if whole == "" {
		whole = "0"
	}
	if hasDot && (len(frac) == 0 || len(frac) > 2) {
		return 0, fmt.Errorf("%q: use at most two decimal places", s)
	}
	for _, part := range []string{whole, frac} {
		for _, r := range part {
			if r < '0' || r > '9' {
				return 0, fmt.Errorf("%q is not an amount", s)
			}
		}
	}
	if len(whole) > 12 {
		return 0, fmt.Errorf("%q is too large", s)
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount", s)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	f, _ := strconv.ParseInt(frac, 10, 64)
	return w*100 + f, nil
}

// Decimal renders minor units as a plain two-place decimal, "245.00": the
// form a UPI link's am parameter and a QR Ph amount field carry.
func Decimal(minor int64) string {
	sign := ""
	if minor < 0 {
		sign, minor = "-", -minor
	}
	return fmt.Sprintf("%s%d.%02d", sign, minor/100, minor%100)
}

// Format renders minor units for people: Indian digit grouping (₹1,23,456.00)
// for India, Western grouping (₱123,456.00) for the Philippines. Whole amounts
// drop the ".00", because "₹450" is how a shopkeeper says it.
func Format(minor int64, m Market) string { return format(minor, m, m.Symbol()) }

// FormatSMS is Format with the currency in plain letters, for SMS.
func FormatSMS(minor int64, m Market) string { return format(minor, m, m.SMSSymbol()) }

func format(minor int64, m Market, symbol string) string {
	sign := ""
	if minor < 0 {
		sign, minor = "-", -minor
	}
	whole := strconv.FormatInt(minor/100, 10)
	if m == India {
		whole = groupIndian(whole)
	} else {
		whole = groupThousands(whole)
	}
	if minor%100 == 0 {
		return sign + symbol + whole
	}
	return fmt.Sprintf("%s%s%s.%02d", sign, symbol, whole, minor%100)
}

func groupThousands(s string) string {
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func groupIndian(s string) string {
	if len(s) <= 3 {
		return s
	}
	head, tail := s[:len(s)-3], s[len(s)-3:]
	for i := len(head) - 2; i > 0; i -= 2 {
		head = head[:i] + "," + head[i:]
	}
	return head + "," + tail
}
