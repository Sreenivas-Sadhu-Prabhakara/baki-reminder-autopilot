package baki

import (
	"testing"
	"time"
)

// Fixture week: 2026-03-02 is a Monday; 2026-03-08 and 2026-03-15 are Sundays.
func cust(entries []Entry, nudges ...string) Customer {
	c := Customer{Name: "Ramesh", Entries: entries}
	for i, n := range nudges {
		c.Nudges = append(c.Nudges, Nudge{On: day(n), Stage: min(i, 2)})
	}
	return c
}

func TestPlan(t *testing.T) {
	cad := DefaultCadence() // 7 days, then every 5, max 3, min 50.00, no Sundays
	credit := []Entry{entry("2026-03-02", Credit, 45000)}

	cases := []struct {
		name   string
		c      Customer
		today  string
		status Status
		next   string
		stage  int
		late   int
	}{
		{"not yet", cust(credit), "2026-03-05", StatusScheduled, "2026-03-09", 0, 0},
		{"first one due a week after credit", cust(credit), "2026-03-09", StatusDue, "2026-03-09", 0, 0},
		{"missed days are sent now and counted", cust(credit), "2026-03-12", StatusDue, "2026-03-12", 0, 3},
		{"second waits the interval", cust(credit, "2026-03-09"), "2026-03-12", StatusScheduled, "2026-03-14", 1, 0},
		{"third is firm", cust(credit, "2026-03-09", "2026-03-14"), "2026-03-19", StatusDue, "2026-03-19", 2, 0},
		{"limit after three", cust(credit, "2026-03-09", "2026-03-14", "2026-03-19"), "2026-03-30", StatusLimit, "", 0, 0},
		{"settled", cust(append(credit, entry("2026-03-04", Payment, 45000))), "2026-03-09", StatusSettled, "", 0, 0},
		{"below minimum", cust([]Entry{entry("2026-03-02", Credit, 4999)}), "2026-03-20", StatusSmall, "", 0, 0},
		{"exactly the minimum is chased", cust([]Entry{entry("2026-03-02", Credit, 5000)}), "2026-03-09", StatusDue, "2026-03-09", 0, 0},
		{"a part payment restarts the count and waits an interval",
			cust(append(credit, entry("2026-03-15", Payment, 10000)), "2026-03-09", "2026-03-14"),
			"2026-03-17", StatusScheduled, "2026-03-20", 0, 0},
		{"after the part payment the gentle wording again",
			cust(append(credit, entry("2026-03-15", Payment, 10000)), "2026-03-09", "2026-03-14"),
			"2026-03-20", StatusDue, "2026-03-20", 0, 0},
		{"limit reached, then a payment reopens",
			cust(append(credit, entry("2026-03-25", Payment, 100)), "2026-03-09", "2026-03-14", "2026-03-19"),
			"2026-03-30", StatusDue, "2026-03-30", 0, 0},
	}
	for _, tc := range cases {
		p := cad.Plan(tc.c, day(tc.today))
		if p.Status != tc.status || p.Next.String() != tc.next || p.Stage != tc.stage || p.LateDays != tc.late {
			t.Errorf("%s: got %s next %q stage %d late %d (%s); want %s %q %d %d",
				tc.name, p.Status, p.Next, p.Stage, p.LateDays, p.Reason, tc.status, tc.next, tc.stage, tc.late)
		}
	}
}

func TestPlanRestAndSkipDays(t *testing.T) {
	cad := DefaultCadence()
	// credit on Sunday 1 March: due Sunday 8 March, a rest day -> Monday 9
	c := cust([]Entry{entry("2026-03-01", Credit, 45000)})
	if p := cad.Plan(c, day("2026-03-08")); p.Status != StatusScheduled || p.Next.String() != "2026-03-09" {
		t.Fatalf("Sunday: %+v", p)
	}
	cad.SkipDates = []Date{day("2026-03-09"), day("2026-03-10")}
	if p := cad.Plan(c, day("2026-03-08")); p.Next.String() != "2026-03-11" {
		t.Fatalf("skip dates: next %s", p.Next)
	}
	// late and today is a rest day: wait for the next open day
	cad.SkipDates = nil
	c2 := cust([]Entry{entry("2026-02-20", Credit, 45000)})
	if p := cad.Plan(c2, day("2026-03-08")); p.Status != StatusScheduled || p.Next.String() != "2026-03-09" {
		t.Fatalf("late on a Sunday: %+v", p)
	}
}

func TestPlanPromiseOptOutPause(t *testing.T) {
	cad := DefaultCadence()
	c := cust([]Entry{entry("2026-03-02", Credit, 45000)})
	c.PromiseOn = day("2026-03-12")
	p := cad.Plan(c, day("2026-03-09"))
	if p.Status != StatusScheduled || p.Next.String() != "2026-03-13" {
		t.Fatalf("promise: %+v", p)
	}
	if p.Reason == "" || p.DaysOutstanding != 7 {
		t.Fatalf("promise reason/days: %+v", p)
	}
	if p := cad.Plan(c, day("2026-03-13")); p.Status != StatusDue {
		t.Fatalf("day after the promise: %+v", p)
	}
	c.PromiseOn = 0
	c.Paused = true
	if p := cad.Plan(c, day("2026-03-20")); p.Status != StatusPaused {
		t.Fatalf("paused: %+v", p)
	}
	c.OptedOut = true
	if p := cad.Plan(c, day("2026-03-20")); p.Status != StatusOptedOut {
		t.Fatalf("opted out wins over paused: %+v", p)
	}
}

func TestCadenceValidate(t *testing.T) {
	if err := DefaultCadence().Validate(); err != nil {
		t.Fatal(err)
	}
	all := []time.Weekday{0, 1, 2, 3, 4, 5, 6}
	for _, bad := range []Cadence{
		{FirstAfterDays: -1, EveryDays: 5, MaxNudges: 3},
		{FirstAfterDays: 7, EveryDays: 0, MaxNudges: 3},
		{FirstAfterDays: 7, EveryDays: 5, MaxNudges: 0},
		{FirstAfterDays: 7, EveryDays: 5, MaxNudges: 11},
		{FirstAfterDays: 7, EveryDays: 5, MaxNudges: 3, MinBalanceMinor: -1},
		{FirstAfterDays: 7, EveryDays: 5, MaxNudges: 3, RestDays: all},
		{FirstAfterDays: 7, EveryDays: 5, MaxNudges: 3, RestDays: []time.Weekday{9}},
	} {
		if err := bad.Validate(); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

// The worked example on the explainer page, step by step.
func TestWorkedExample(t *testing.T) {
	b := newBook(t)
	c := addCustomer(t, b, "Ramesh", "9845012345")
	for _, e := range []Entry{entry("2026-11-02", Credit, 80000), entry("2026-11-10", Credit, 45050)} {
		if _, err := b.AddEntry(c.ID, e); err != nil {
			t.Fatal(err)
		}
	}
	plan := func(today string) Plan { cu, _ := b.Find(c.ID); return b.Settings.Cadence.Plan(*cu, day(today)) }
	send := func(today string, stage int) {
		t.Helper()
		n, err := b.RecordNudge(c.ID, day(today))
		if err != nil || n.Stage != stage {
			t.Fatalf("%s: %+v %v, want stage %d", today, n, err, stage)
		}
	}
	if p := plan("2026-11-08"); p.Next.String() != "2026-11-09" {
		t.Fatalf("first: %+v", p)
	}
	send("2026-11-09", StageGentle)
	if _, err := b.AddEntry(c.ID, entry("2026-11-14", Payment, 50000)); err != nil {
		t.Fatal(err)
	}
	cu, _ := b.Find(c.ID)
	if a := cu.Aging(); a.BalanceMinor != 75050 || a.OldestUnpaidOn.String() != "2026-11-02" {
		t.Fatalf("after payment: %+v", a)
	}
	if p := plan("2026-11-15"); p.Next.String() != "2026-11-19" || p.Stage != StageGentle {
		t.Fatalf("after payment: %+v", p)
	}
	send("2026-11-19", StageGentle)
	send("2026-11-24", StageReminder)
	if p := plan("2026-11-29"); p.Status != StatusScheduled || p.Next.String() != "2026-11-30" {
		t.Fatalf("Sunday: %+v", p)
	}
	if p := plan("2026-11-30"); p.DaysOutstanding != 28 {
		t.Fatalf("days: %+v", p)
	}
	send("2026-11-30", StageFirm)
	if p := plan("2026-12-05"); p.Status != StatusLimit {
		t.Fatalf("after three: %+v", p)
	}
}
