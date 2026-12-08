package baki

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

// Cadence is the owner's rule for when reminders go out.
type Cadence struct {
	// FirstAfterDays: the first reminder goes this many days after the oldest
	// unpaid credit was given.
	FirstAfterDays int `json:"firstAfterDays"`
	// EveryDays: each later reminder waits this long after the previous one,
	// and after any payment, however small.
	EveryDays int `json:"everyDays"`
	// MaxNudges: after this many reminders without a payment the tool stops
	// and says "talk to them in person". A payment starts the count again.
	MaxNudges int `json:"maxNudges"`
	// MinBalanceMinor: balances below this are not chased at all.
	MinBalanceMinor int64 `json:"minBalanceMinor"`
	// RestDays are weekdays no reminder goes out (Sunday by default).
	RestDays []time.Weekday `json:"restDays"`
	// SkipDates are single days with no reminders: Diwali, Eid, Christmas, a
	// town festival, a funeral in the street.
	SkipDates []Date `json:"skipDates"`
}

// DefaultCadence: first reminder a week after the credit, then every five
// days, three reminders at most, nothing under 50 rupees or pesos, never on a
// Sunday. These are this tool's own starting points, not anyone's rule.
func DefaultCadence() Cadence {
	return Cadence{FirstAfterDays: 7, EveryDays: 5, MaxNudges: 3, MinBalanceMinor: 5000,
		RestDays: []time.Weekday{time.Sunday}, SkipDates: []Date{}}
}

// Validate refuses a cadence that would nag, never send, or loop.
func (c Cadence) Validate() error {
	if c.FirstAfterDays < 0 || c.FirstAfterDays > 365 {
		return errors.New("the first reminder must come 0 to 365 days after the credit")
	}
	if c.EveryDays < 1 || c.EveryDays > 365 {
		return errors.New("reminders must be 1 to 365 days apart")
	}
	if c.MaxNudges < 1 || c.MaxNudges > 10 {
		return errors.New("allow between 1 and 10 reminders before talking in person")
	}
	if c.MinBalanceMinor < 0 || c.MinBalanceMinor > MaxBalanceMinor {
		return errors.New("the minimum balance is out of range")
	}
	seen := map[time.Weekday]bool{}
	for _, d := range c.RestDays {
		if d < time.Sunday || d > time.Saturday {
			return fmt.Errorf("%d is not a weekday", d)
		}
		seen[d] = true
	}
	if len(seen) >= 7 {
		return errors.New("at least one day of the week must be open for reminders")
	}
	if len(c.SkipDates) > 366 {
		return errors.New("too many skip dates")
	}
	return nil
}

func (c *Cadence) normalise() {
	seen := map[time.Weekday]bool{}
	rest := []time.Weekday{}
	for _, d := range c.RestDays {
		if !seen[d] {
			seen[d] = true
			rest = append(rest, d)
		}
	}
	sort.Slice(rest, func(i, j int) bool { return rest[i] < rest[j] })
	c.RestDays = rest
	skip := []Date{}
	have := map[Date]bool{}
	for _, d := range c.SkipDates {
		if !d.Zero() && !have[d] {
			have[d] = true
			skip = append(skip, d)
		}
	}
	sort.Slice(skip, func(i, j int) bool { return skip[i] < skip[j] })
	c.SkipDates = skip
}

// open reports whether reminders may go out on d.
func (c Cadence) open(d Date) bool {
	for _, r := range c.RestDays {
		if d.Weekday() == r {
			return false
		}
	}
	for _, s := range c.SkipDates {
		if s == d {
			return false
		}
	}
	return true
}

// rollForward moves d to the next day reminders may go out. Validate keeps
// at least one weekday open; the bound covers a year of skip dates on top.
func (c Cadence) rollForward(d Date) Date {
	for i := 0; i < 400 && !c.open(d); i++ {
		d++
	}
	return d
}

// Status is where a customer stands with reminders today.
type Status string

const (
	StatusDue       Status = "due"       // send one today
	StatusScheduled Status = "scheduled" // next one is on a later day
	StatusSettled   Status = "settled"   // nothing owed
	StatusSmall     Status = "small"     // under the minimum
	StatusPaused    Status = "paused"
	StatusOptedOut  Status = "opted-out"
	StatusLimit     Status = "limit" // reminders used up: talk in person
)

// Stages: the wording gets firmer, never rude.
const (
	StageGentle   = 0
	StageReminder = 1
	StageFirm     = 2
)

// Plan is the answer for one customer on one day.
type Plan struct {
	Status          Status `json:"status"`
	Next            Date   `json:"next"`
	Stage           int    `json:"stage"`
	SentInCycle     int    `json:"sentInCycle"`
	BalanceMinor    int64  `json:"balanceMinor"`
	DaysOutstanding int    `json:"daysOutstanding"`
	LateDays        int    `json:"lateDays"` // due, and missed for this many days
	Reason          string `json:"reason"`
}

// Plan works out whether and when this customer gets their next reminder.
//
// A "cycle" is the run of reminders since the customer's last payment. Any
// payment, even a small one, is good faith: the count starts again at the
// gentle wording, and the next reminder waits a full interval from it.
func (c Cadence) Plan(cu Customer, today Date) Plan {
	a := cu.Aging()
	p := Plan{BalanceMinor: a.BalanceMinor}
	if a.BalanceMinor <= 0 {
		p.Status, p.Reason = StatusSettled, "nothing is owed"
		return p
	}
	p.DaysOutstanding = int(today - a.OldestUnpaidOn)
	if p.DaysOutstanding < 0 {
		p.DaysOutstanding = 0
	}
	if cu.OptedOut {
		p.Status, p.Reason = StatusOptedOut, "asked not to be messaged"
		return p
	}
	if cu.Paused {
		p.Status, p.Reason = StatusPaused, "reminders are paused"
		return p
	}
	if a.BalanceMinor < c.MinBalanceMinor {
		p.Status, p.Reason = StatusSmall, "below the minimum balance you chase"
		return p
	}

	var last Date
	for _, n := range cu.Nudges {
		if n.On > a.LastPaymentOn {
			p.SentInCycle++
			if n.On > last {
				last = n.On
			}
		}
	}
	if p.SentInCycle >= c.MaxNudges {
		p.Status = StatusLimit
		p.Reason = fmt.Sprintf("%d reminders sent since the last payment — talk to them in person", p.SentInCycle)
		return p
	}
	p.Stage = min(p.SentInCycle, StageFirm)

	next := a.OldestUnpaidOn + Date(c.FirstAfterDays)
	if !last.Zero() {
		next = max(next, last+Date(c.EveryDays))
	}
	if !a.LastPaymentOn.Zero() {
		next = max(next, a.LastPaymentOn+Date(c.EveryDays))
	}
	if !cu.PromiseOn.Zero() {
		next = max(next, cu.PromiseOn+1)
	}
	// A missed day is sent today rather than skipped, unless today is itself
	// closed for reminders.
	if next < today {
		p.LateDays = int(today - next)
		next = today
	}
	next = c.rollForward(next)
	p.Next = next
	if next == today {
		p.Status, p.Reason = StatusDue, "due today"
		return p
	}
	p.LateDays = 0
	p.Status = StatusScheduled
	p.Reason = "next reminder on " + next.String()
	if !cu.PromiseOn.Zero() && next == c.rollForward(cu.PromiseOn+1) {
		p.Reason = "promised to pay by " + cu.PromiseOn.String() + "; next reminder " + next.String()
	}
	return p
}
