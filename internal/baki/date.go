package baki

import (
	"fmt"
	"strings"
	"time"
)

// Date is a calendar day counted from 1 January 1970. The tool only ever asks
// "how many days", "which weekday" and "which comes first", and a plain count
// answers all three without time zones or clocks getting involved. Zero means
// "no date" — 1 January 1970 is not a day anyone gave credit on.
type Date int

const layout = "2006-01-02"

// NewDate builds a Date from a year, month and day.
func NewDate(y int, m time.Month, d int) Date {
	return Date(time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / 86400)
}

// Today is the local calendar day on the machine running the tool.
func Today() Date {
	now := time.Now()
	return NewDate(now.Year(), now.Month(), now.Day())
}

// ParseDate reads YYYY-MM-DD. An empty string is the zero Date.
func ParseDate(s string) (Date, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	t, err := time.Parse(layout, s)
	if err != nil {
		return 0, fmt.Errorf("%q is not a date (use YYYY-MM-DD)", s)
	}
	if t.Year() < 2000 || t.Year() > 2200 {
		return 0, fmt.Errorf("%q is outside the years this tool works with", s)
	}
	return NewDate(t.Year(), t.Month(), t.Day()), nil
}

// Time is the day as midnight UTC.
func (d Date) Time() time.Time { return time.Unix(int64(d)*86400, 0).UTC() }

// Weekday is the day of the week.
func (d Date) Weekday() time.Weekday { return d.Time().Weekday() }

// Zero reports whether no date is set.
func (d Date) Zero() bool { return d == 0 }

func (d Date) String() string {
	if d == 0 {
		return ""
	}
	return d.Time().Format(layout)
}

// MarshalJSON writes "YYYY-MM-DD", or "" for no date.
func (d Date) MarshalJSON() ([]byte, error) { return []byte(`"` + d.String() + `"`), nil }

// UnmarshalJSON reads "YYYY-MM-DD" or "".
func (d *Date) UnmarshalJSON(raw []byte) error {
	s := strings.Trim(string(raw), `"`)
	if s == "null" {
		*d = 0
		return nil
	}
	parsed, err := ParseDate(s)
	if err != nil {
		return err
	}
	*d = parsed
	return nil
}
