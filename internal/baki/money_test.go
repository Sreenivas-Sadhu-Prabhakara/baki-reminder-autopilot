package baki

import (
	"testing"
	"time"
)

func TestParseMinor(t *testing.T) {
	good := map[string]int64{
		"120": 12000, "120.5": 12050, "120.05": 12005, "1,20,000.50": 12000050,
		"₹ 45": 4500, "₱1,234.00": 123400, ".75": 75, "0.01": 1, "Rs.99": 9900,
	}
	for in, want := range good {
		got, err := ParseMinor(in)
		if err != nil || got != want {
			t.Errorf("ParseMinor(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "12.345", "12.", "abc", "-5", "1e3", "12.3.4", "9999999999999"} {
		if _, err := ParseMinor(bad); err == nil {
			t.Errorf("ParseMinor(%q) accepted", bad)
		}
	}
}

func TestFormat(t *testing.T) {
	cases := []struct {
		minor int64
		m     Market
		want  string
		sms   string
	}{
		{0, India, "₹0", "Rs.0"},
		{45000, India, "₹450", "Rs.450"},
		{12345, India, "₹123.45", "Rs.123.45"},
		{12345678, India, "₹1,23,456.78", "Rs.1,23,456.78"},
		{1234567890, India, "₹1,23,45,678.90", "Rs.1,23,45,678.90"},
		{12345678, Philippines, "₱123,456.78", "PHP 123,456.78"},
		{100000000, Philippines, "₱1,000,000", "PHP 1,000,000"},
		{-505, India, "-₹5.05", "-Rs.5.05"},
	}
	for _, tc := range cases {
		if got := Format(tc.minor, tc.m); got != tc.want {
			t.Errorf("Format(%d, %s) = %q, want %q", tc.minor, tc.m, got, tc.want)
		}
		if got := FormatSMS(tc.minor, tc.m); got != tc.sms {
			t.Errorf("FormatSMS(%d, %s) = %q, want %q", tc.minor, tc.m, got, tc.sms)
		}
	}
	if Decimal(5) != "0.05" || Decimal(123400) != "1234.00" {
		t.Fatal("Decimal")
	}
}

func TestDate(t *testing.T) {
	d, err := ParseDate("2026-03-01")
	if err != nil {
		t.Fatal(err)
	}
	if d.String() != "2026-03-01" || d.Weekday() != time.Sunday {
		t.Fatalf("%s is a %s", d, d.Weekday())
	}
	if (d - 1).String() != "2026-02-28" {
		t.Fatalf("day before is %s", d-1)
	}
	var back Date
	raw, _ := d.MarshalJSON()
	if err := back.UnmarshalJSON(raw); err != nil || back != d {
		t.Fatalf("round trip %s -> %s (%v)", raw, back, err)
	}
	if z, err := ParseDate(""); err != nil || !z.Zero() {
		t.Fatal("empty should be the zero date")
	}
	for _, bad := range []string{"01-03-2026", "2026-02-30", "1900-01-01"} {
		if _, err := ParseDate(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestPhone(t *testing.T) {
	good := []struct {
		m       Market
		in, out string
	}{
		{India, "98765 43210", "919876543210"},
		{India, "+91-98765-43210", "919876543210"},
		{India, "098765 43210", "919876543210"},
		{India, "0091 9876543210", "919876543210"},
		{India, "6000000000", "916000000000"},
		{Philippines, "0917 123 4567", "639171234567"},
		{Philippines, "+63 917-123-4567", "639171234567"},
		{Philippines, "9171234567", "639171234567"},
	}
	for _, tc := range good {
		got, err := NormalisePhone(tc.m, tc.in)
		if err != nil || got != tc.out {
			t.Errorf("NormalisePhone(%s, %q) = %q, %v; want %q", tc.m, tc.in, got, err, tc.out)
		}
	}
	bad := []struct {
		m  Market
		in string
	}{
		{India, ""}, {India, "12345"}, {India, "5876543210"}, {India, "2345 6789"}, {India, "011 2345 678"},
		{India, "98765x43210"}, {Philippines, "02 8123 4567"}, {Philippines, "0817 123 4567"},
		{Philippines, "+91 98765 43210"},
	}
	for _, tc := range bad {
		if got, err := NormalisePhone(tc.m, tc.in); err == nil {
			t.Errorf("NormalisePhone(%s, %q) = %q, want an error", tc.m, tc.in, got)
		}
	}
}
