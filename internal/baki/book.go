package baki

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// Book is everything the tool keeps: the shop's settings and its credit
// customers, each with their own running account and the reminders already
// sent to them.
type Book struct {
	Settings  Settings   `json:"settings"`
	Customers []Customer `json:"customers"`
}

// Customer is one person the shop gives credit to.
type Customer struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Phone   string  `json:"phone"`   // international digits, no plus
	Lang    Lang    `json:"lang"`    // the language their reminders go out in
	Channel Channel `json:"channel"` // whatsapp or sms
	Note    string  `json:"note"`
	// PromiseOn is the day the customer said they would pay. No reminder goes
	// out on or before it.
	PromiseOn Date `json:"promiseOn"`
	// Paused stops reminders without losing anything — a death in the family,
	// a regular who is away.
	Paused bool `json:"paused"`
	// OptedOut is the customer asking not to be messaged. It is honoured until
	// the owner clears it by hand.
	OptedOut bool    `json:"optedOut"`
	Entries  []Entry `json:"entries"`
	Nudges   []Nudge `json:"nudges"`
}

// EntryKind is credit given or payment received.
type EntryKind string

const (
	Credit  EntryKind = "credit"
	Payment EntryKind = "payment"
)

// Entry is one line in a customer's account.
type Entry struct {
	ID    string    `json:"id"`
	On    Date      `json:"on"`
	Kind  EntryKind `json:"kind"`
	Minor int64     `json:"minor"`
	Note  string    `json:"note"`
}

// Nudge is a reminder the owner sent.
type Nudge struct {
	On           Date    `json:"on"`
	Stage        int     `json:"stage"`
	Channel      Channel `json:"channel"`
	BalanceMinor int64   `json:"balanceMinor"`
}

// New is an empty book with default settings for India.
func New() *Book {
	b := &Book{Settings: DefaultSettings(India)}
	b.Normalise()
	return b
}

// Normalise fills anything a hand-edited or older data file left empty.
func (b *Book) Normalise() {
	if b.Customers == nil {
		b.Customers = []Customer{}
	}
	b.Settings.normalise()
	for i := range b.Customers {
		c := &b.Customers[i]
		if c.Entries == nil {
			c.Entries = []Entry{}
		}
		if c.Nudges == nil {
			c.Nudges = []Nudge{}
		}
		if _, ok := LangByCode(c.Lang); !ok {
			c.Lang = b.Settings.DefaultLang
		}
		if c.Channel != SMS {
			c.Channel = WhatsApp
		}
	}
}

func newID() string {
	var raw [6]byte
	if _, err := rand.Read(raw[:]); err != nil {
		panic(err) // crypto/rand does not fail on supported platforms
	}
	return hex.EncodeToString(raw[:])
}

func cleanText(s string, max int, what string) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > max {
		return "", fmt.Errorf("%s is longer than %d characters", what, max)
	}
	return s, nil
}

// Find returns the customer with id.
func (b *Book) Find(id string) (*Customer, bool) {
	for i := range b.Customers {
		if b.Customers[i].ID == id {
			return &b.Customers[i], true
		}
	}
	return nil, false
}

// PutCustomer adds a customer (empty ID) or updates their details. The
// account and the reminder history are never touched by an edit.
func (b *Book) PutCustomer(in Customer) (Customer, error) {
	name, err := cleanText(in.Name, 80, "a name")
	if err != nil {
		return Customer{}, err
	}
	if name == "" {
		return Customer{}, errors.New("a name is required")
	}
	phone, err := NormalisePhone(b.Settings.Market, in.Phone)
	if err != nil {
		return Customer{}, err
	}
	note, err := cleanText(in.Note, 300, "the note")
	if err != nil {
		return Customer{}, err
	}
	if _, ok := LangByCode(in.Lang); !ok {
		return Customer{}, fmt.Errorf("%q is not a language this tool has messages for", in.Lang)
	}
	if in.Channel != WhatsApp && in.Channel != SMS {
		return Customer{}, fmt.Errorf("%q is not a channel: use whatsapp or sms", in.Channel)
	}
	for _, other := range b.Customers {
		if other.ID != in.ID && other.Phone == phone {
			return Customer{}, fmt.Errorf("%s already has that number", other.Name)
		}
	}
	if in.ID == "" {
		c := Customer{ID: newID(), Entries: []Entry{}, Nudges: []Nudge{}}
		c.Name, c.Phone, c.Lang, c.Channel, c.Note = name, phone, in.Lang, in.Channel, note
		c.PromiseOn, c.Paused, c.OptedOut = in.PromiseOn, in.Paused, in.OptedOut
		b.Customers = append(b.Customers, c)
		return c, nil
	}
	c, ok := b.Find(in.ID)
	if !ok {
		return Customer{}, errors.New("no such customer")
	}
	c.Name, c.Phone, c.Lang, c.Channel, c.Note = name, phone, in.Lang, in.Channel, note
	c.PromiseOn, c.Paused, c.OptedOut = in.PromiseOn, in.Paused, in.OptedOut
	return *c, nil
}

// RemoveCustomer deletes a customer and their whole account. It refuses while
// money is still owed either way, so an account is not lost by a mis-tap.
func (b *Book) RemoveCustomer(id string) error {
	for i, c := range b.Customers {
		if c.ID != id {
			continue
		}
		if bal := c.Aging().BalanceMinor; bal != 0 {
			return fmt.Errorf("%s's account is not settled (%s) — record the payment or a write-off first",
				c.Name, Format(bal, b.Settings.Market))
		}
		b.Customers = append(b.Customers[:i], b.Customers[i+1:]...)
		return nil
	}
	return errors.New("no such customer")
}

// AddEntry records credit given or a payment received.
func (b *Book) AddEntry(customerID string, in Entry) (Entry, error) {
	c, ok := b.Find(customerID)
	if !ok {
		return Entry{}, errors.New("no such customer")
	}
	if in.Kind != Credit && in.Kind != Payment {
		return Entry{}, fmt.Errorf("%q is not credit or payment", in.Kind)
	}
	if in.Minor <= 0 || in.Minor > MaxBalanceMinor {
		return Entry{}, errors.New("the amount must be above zero and below 1,00,00,000")
	}
	if in.On.Zero() {
		return Entry{}, errors.New("a date is required")
	}
	note, err := cleanText(in.Note, 200, "the note")
	if err != nil {
		return Entry{}, err
	}
	e := Entry{ID: newID(), On: in.On, Kind: in.Kind, Minor: in.Minor, Note: note}
	c.Entries = append(c.Entries, e)
	return e, nil
}

// RemoveEntry deletes one line from an account, to correct a mistake.
func (b *Book) RemoveEntry(customerID, entryID string) error {
	c, ok := b.Find(customerID)
	if !ok {
		return errors.New("no such customer")
	}
	for i, e := range c.Entries {
		if e.ID == entryID {
			c.Entries = append(c.Entries[:i], c.Entries[i+1:]...)
			return nil
		}
	}
	return errors.New("no such entry")
}

// RecordNudge notes that the owner sent today's planned reminder. It refuses
// when no reminder is due, so a double tap cannot log two.
func (b *Book) RecordNudge(customerID string, today Date) (Nudge, error) {
	c, ok := b.Find(customerID)
	if !ok {
		return Nudge{}, errors.New("no such customer")
	}
	p := b.Settings.Cadence.Plan(*c, today)
	if p.Status != StatusDue {
		return Nudge{}, fmt.Errorf("no reminder is due for %s today: %s", c.Name, p.Reason)
	}
	n := Nudge{On: today, Stage: p.Stage, Channel: c.Channel, BalanceMinor: p.BalanceMinor}
	c.Nudges = append(c.Nudges, n)
	return n, nil
}

// UndoNudge removes the latest reminder record, for a send that did not
// actually go.
func (b *Book) UndoNudge(customerID string) error {
	c, ok := b.Find(customerID)
	if !ok {
		return errors.New("no such customer")
	}
	if len(c.Nudges) == 0 {
		return errors.New("no reminder has been recorded for this customer")
	}
	c.Nudges = c.Nudges[:len(c.Nudges)-1]
	return nil
}

// Aging is where a customer's account stands.
type Aging struct {
	BalanceMinor int64 `json:"balanceMinor"` // above zero: they owe the shop
	// OldestUnpaidOn is the date of the oldest credit not yet fully paid,
	// with payments set against the oldest credit first.
	OldestUnpaidOn Date  `json:"oldestUnpaidOn"`
	LastPaymentOn  Date  `json:"lastPaymentOn"`
	CreditMinor    int64 `json:"creditMinor"`
	PaidMinor      int64 `json:"paidMinor"`
}

// Aging works out the balance and how old the debt is. Payments clear the
// oldest credit first — the way a shopkeeper reads a khata — so "pending for 40
// days" means the oldest rupee still owed was lent 40 days ago, not that the
// account was opened then.
func (c Customer) Aging() Aging {
	entries := append([]Entry(nil), c.Entries...)
	// Same-day order: credit before payment, so a payment made on the day the
	// goods were taken clears those goods.
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].On != entries[j].On {
			return entries[i].On < entries[j].On
		}
		return entries[i].Kind == Credit && entries[j].Kind == Payment
	})
	type open struct {
		on   Date
		left int64
	}
	var queue []open
	var a Aging
	var advance int64 // paid ahead of any credit
	for _, e := range entries {
		switch e.Kind {
		case Credit:
			a.CreditMinor += e.Minor
			left := e.Minor
			if advance > 0 {
				used := min(advance, left)
				advance -= used
				left -= used
			}
			if left > 0 {
				queue = append(queue, open{e.On, left})
			}
		case Payment:
			a.PaidMinor += e.Minor
			if e.On > a.LastPaymentOn {
				a.LastPaymentOn = e.On
			}
			pay := e.Minor
			for pay > 0 && len(queue) > 0 {
				used := min(pay, queue[0].left)
				queue[0].left -= used
				pay -= used
				if queue[0].left == 0 {
					queue = queue[1:]
				}
			}
			advance += pay
		}
	}
	a.BalanceMinor = a.CreditMinor - a.PaidMinor
	if len(queue) > 0 {
		a.OldestUnpaidOn = queue[0].on
	}
	return a
}
