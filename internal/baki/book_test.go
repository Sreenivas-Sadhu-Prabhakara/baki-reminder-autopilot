package baki

import (
	"strings"
	"testing"
	"time"
)

func day(s string) Date {
	d, err := ParseDate(s)
	if err != nil {
		panic(err)
	}
	return d
}

func entry(on string, k EntryKind, minor int64) Entry {
	return Entry{On: day(on), Kind: k, Minor: minor}
}

func TestAgingFIFO(t *testing.T) {
	cases := []struct {
		name    string
		entries []Entry
		balance int64
		oldest  string
		lastPay string
	}{
		{"empty", nil, 0, "", ""},
		{"one credit", []Entry{entry("2026-03-01", Credit, 50000)}, 50000, "2026-03-01", ""},
		{"payment clears the oldest credit first",
			[]Entry{entry("2026-03-01", Credit, 30000), entry("2026-03-10", Credit, 20000), entry("2026-03-15", Payment, 30000)},
			20000, "2026-03-10", "2026-03-15"},
		{"part payment leaves the oldest credit open",
			[]Entry{entry("2026-03-01", Credit, 30000), entry("2026-03-10", Credit, 20000), entry("2026-03-15", Payment, 29999)},
			20001, "2026-03-01", "2026-03-15"},
		{"entries out of order are sorted by date",
			[]Entry{entry("2026-03-15", Payment, 30000), entry("2026-03-10", Credit, 20000), entry("2026-03-01", Credit, 30000)},
			20000, "2026-03-10", "2026-03-15"},
		{"same-day payment clears same-day credit",
			[]Entry{entry("2026-03-05", Payment, 10000), entry("2026-03-05", Credit, 10000), entry("2026-03-06", Credit, 5000)},
			5000, "2026-03-06", "2026-03-05"},
		{"settled exactly", []Entry{entry("2026-03-01", Credit, 100), entry("2026-03-02", Payment, 100)}, 0, "", "2026-03-02"},
		{"overpaid is an advance against later credit",
			[]Entry{entry("2026-03-01", Credit, 100), entry("2026-03-02", Payment, 500), entry("2026-03-03", Credit, 300)},
			-100, "", "2026-03-02"},
		{"advance used up, the rest is owed from the later credit",
			[]Entry{entry("2026-03-01", Payment, 200), entry("2026-03-03", Credit, 300)},
			100, "2026-03-03", "2026-03-01"},
	}
	for _, tc := range cases {
		a := Customer{Entries: tc.entries}.Aging()
		if a.BalanceMinor != tc.balance || a.OldestUnpaidOn.String() != tc.oldest || a.LastPaymentOn.String() != tc.lastPay {
			t.Errorf("%s: got balance %d oldest %q lastPay %q; want %d %q %q", tc.name,
				a.BalanceMinor, a.OldestUnpaidOn, a.LastPaymentOn, tc.balance, tc.oldest, tc.lastPay)
		}
	}
}

func newBook(t *testing.T) *Book {
	t.Helper()
	b := New()
	b.Settings.Shop = "Lakshmi Stores"
	b.Settings.UPIVPA = "lakshmi.stores@okaxis"
	b.Settings.UPIPayee = "Lakshmi Stores"
	return b
}

func addCustomer(t *testing.T, b *Book, name, phone string) Customer {
	t.Helper()
	c, err := b.PutCustomer(Customer{Name: name, Phone: phone, Lang: "en", Channel: WhatsApp})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestPutCustomer(t *testing.T) {
	b := newBook(t)
	c := addCustomer(t, b, "  Ramesh Gowda ", "98450 12345")
	if c.ID == "" || c.Name != "Ramesh Gowda" || c.Phone != "919845012345" {
		t.Fatalf("customer = %+v", c)
	}
	if _, err := b.PutCustomer(Customer{Name: "Other", Phone: "+91 98450-12345", Lang: "en", Channel: SMS}); err == nil ||
		!strings.Contains(err.Error(), "Ramesh") {
		t.Fatalf("duplicate number: %v", err)
	}
	for _, bad := range []Customer{
		{Name: "", Phone: "9845012346", Lang: "en", Channel: SMS},
		{Name: "X", Phone: "12", Lang: "en", Channel: SMS},
		{Name: "X", Phone: "9845012346", Lang: "fr", Channel: SMS},
		{Name: "X", Phone: "9845012346", Lang: "en", Channel: "telegram"},
		{Name: strings.Repeat("x", 81), Phone: "9845012346", Lang: "en", Channel: SMS},
		{ID: "nope", Name: "X", Phone: "9845012346", Lang: "en", Channel: SMS},
	} {
		if _, err := b.PutCustomer(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	// an edit keeps the account
	if _, err := b.AddEntry(c.ID, entry("2026-03-01", Credit, 100)); err != nil {
		t.Fatal(err)
	}
	c.Name, c.Lang = "Ramesh", "kn"
	edited, err := b.PutCustomer(c)
	if err != nil || edited.Name != "Ramesh" || edited.Lang != "kn" || len(edited.Entries) != 1 {
		t.Fatalf("edit = %+v, %v", edited, err)
	}
}

func TestEntriesAndRemove(t *testing.T) {
	b := newBook(t)
	c := addCustomer(t, b, "Ramesh", "9845012345")
	for _, bad := range []Entry{
		{On: day("2026-03-01"), Kind: Credit, Minor: 0},
		{On: day("2026-03-01"), Kind: Credit, Minor: -5},
		{On: day("2026-03-01"), Kind: "loan", Minor: 5},
		{Kind: Credit, Minor: 5},
		{On: day("2026-03-01"), Kind: Credit, Minor: MaxBalanceMinor + 1},
	} {
		if _, err := b.AddEntry(c.ID, bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	e, err := b.AddEntry(c.ID, entry("2026-03-01", Credit, 45000))
	if err != nil {
		t.Fatal(err)
	}
	if err := b.RemoveCustomer(c.ID); err == nil || !strings.Contains(err.Error(), "₹450") {
		t.Fatalf("removing an open account: %v", err)
	}
	if err := b.RemoveEntry(c.ID, e.ID); err != nil {
		t.Fatal(err)
	}
	if err := b.RemoveEntry(c.ID, e.ID); err == nil {
		t.Fatal("removed twice")
	}
	if err := b.RemoveCustomer(c.ID); err != nil {
		t.Fatal(err)
	}
	if len(b.Customers) != 0 {
		t.Fatal("customer not removed")
	}
}

func TestRecordNudgeOnlyWhenDue(t *testing.T) {
	b := newBook(t)
	c := addCustomer(t, b, "Ramesh", "9845012345")
	if _, err := b.AddEntry(c.ID, entry("2026-03-02", Credit, 45000)); err != nil { // a Monday
		t.Fatal(err)
	}
	if _, err := b.RecordNudge(c.ID, day("2026-03-05")); err == nil {
		t.Fatal("recorded a reminder before one was due")
	}
	n, err := b.RecordNudge(c.ID, day("2026-03-09"))
	if err != nil {
		t.Fatal(err)
	}
	if n.Stage != StageGentle || n.BalanceMinor != 45000 || n.Channel != WhatsApp {
		t.Fatalf("nudge = %+v", n)
	}
	if _, err := b.RecordNudge(c.ID, day("2026-03-09")); err == nil {
		t.Fatal("a double tap recorded two reminders")
	}
	if err := b.UndoNudge(c.ID); err != nil {
		t.Fatal(err)
	}
	if err := b.UndoNudge(c.ID); err == nil {
		t.Fatal("undo with nothing to undo")
	}
	if day("2026-03-09").Weekday() != time.Monday {
		t.Fatal("fixture dates assume 2026-03-09 is a Monday")
	}
}
