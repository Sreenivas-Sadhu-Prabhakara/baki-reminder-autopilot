package baki

import (
	"encoding/csv"
	"io"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// Item is one reminder ready to go, or one coming up.
type Item struct {
	CustomerID string   `json:"customerId"`
	Name       string   `json:"name"`
	Phone      string   `json:"phone"`
	Lang       Lang     `json:"lang"`
	Channel    Channel  `json:"channel"`
	Plan       Plan     `json:"plan"`
	Balance    string   `json:"balance"`
	Message    string   `json:"message"`
	Segments   Segments `json:"segments"`
	// WhatsAppURL opens the owner's own WhatsApp with the message typed in.
	// Nothing is sent until the owner presses send there.
	WhatsAppURL string `json:"whatsAppUrl"`
	// SMSURL opens the phone's own messages app the same way.
	SMSURL string `json:"smsUrl"`
	// PayPayload is the text inside the payment QR code: a upi://pay link or
	// a QR Ph payload. Empty when no payment route is set.
	PayPayload    string `json:"payPayload"`
	PayKind       string `json:"payKind"` // "upi", "qrph" or ""
	DLTTemplateID string `json:"dltTemplateId"`
	Error         string `json:"error,omitempty"`
}

// Outbox is the day's work.
type Outbox struct {
	AsOf     Date   `json:"asOf"`
	Due      []Item `json:"due"`
	Upcoming []Item `json:"upcoming"` // within the horizon
	Talk     []Item `json:"talk"`     // reminders used up: visit or call
	// Warnings are about setup, not customers: no payment route, no shop name.
	Warnings []string `json:"warnings"`
}

// PayPayload builds the payment code content for a balance.
func (s Settings) PayPayload(balance int64) (payload, kind string, err error) {
	if balance <= 0 {
		return "", "", nil
	}
	if s.Market == India {
		if s.UPIVPA == "" {
			return "", "", nil
		}
		note := "Baki"
		if s.Shop != "" {
			note = s.Shop + " baki"
		}
		link, err := UPIIntent(s.UPIVPA, s.UPIPayee, balance, note)
		return link, "upi", err
	}
	if s.QRPh == "" {
		return "", "", nil
	}
	if s.QRPhAddAmount {
		p, err := QRPhWithAmount(s.QRPh, balance)
		return p, "qrph", err
	}
	return s.QRPh, "qrph", nil
}

// Compose renders the reminder this customer would get today at the given
// stage, with its links.
func (s Settings) Compose(c Customer, p Plan) Item {
	it := Item{CustomerID: c.ID, Name: c.Name, Phone: c.Phone, Lang: c.Lang, Channel: c.Channel, Plan: p,
		Balance: Format(p.BalanceMinor, s.Market)}
	payload, kind, err := s.PayPayload(p.BalanceMinor)
	if err != nil {
		it.Error = err.Error()
	}
	it.PayPayload, it.PayKind = payload, kind
	upiLink := ""
	if kind == "upi" {
		upiLink = payload
	}
	amount := Format(p.BalanceMinor, s.Market)
	if c.Channel == SMS {
		amount = FormatSMS(p.BalanceMinor, s.Market)
	}
	shop := s.Shop
	if shop == "" {
		shop = "the shop"
	}
	msg, err := Render(s.Template(c.Lang, p.Stage), map[string]string{
		"name": firstName(c.Name), "shop": shop, "amount": amount,
		"days": strconv.Itoa(p.DaysOutstanding), "pay": s.PayLine(c.Channel, upiLink),
	})
	if err != nil {
		it.Error = err.Error()
		return it
	}
	it.Message = msg
	it.Segments = CountSegments(msg)
	esc := func(v string) string { return strings.ReplaceAll(url.QueryEscape(v), "+", "%20") }
	it.WhatsAppURL = "https://wa.me/" + c.Phone + "?text=" + esc(msg)
	it.SMSURL = "sms:+" + c.Phone + "?body=" + esc(msg)
	if ids, ok := s.DLTTemplateIDs[string(c.Lang)]; ok {
		it.DLTTemplateID = ids[max(0, min(p.Stage, 2))]
	}
	return it
}

// firstName is how a shopkeeper addresses a regular: "Ramesh", not "Ramesh
// Kumar Gowda".
func firstName(full string) string {
	if f := strings.Fields(full); len(f) > 0 {
		return f[0]
	}
	return full
}

// BuildOutbox lists what is due today, what is coming within horizon days, and
// who has had every reminder the cadence allows.
func (b *Book) BuildOutbox(today Date, horizon int) Outbox {
	s := b.Settings
	out := Outbox{AsOf: today, Due: []Item{}, Upcoming: []Item{}, Talk: []Item{}, Warnings: []string{}}
	if !s.CanTakePayment() {
		if s.Market == India {
			out.Warnings = append(out.Warnings, "Add your UPI ID in Settings so each reminder carries a way to pay.")
		} else {
			out.Warnings = append(out.Warnings, "Add a GCash / Maya number or your QR Ph code in Settings so each reminder carries a way to pay.")
		}
	}
	if strings.TrimSpace(s.Shop) == "" {
		out.Warnings = append(out.Warnings, "Add your shop name in Settings — customers should know who is writing.")
	}
	for _, c := range b.Customers {
		p := s.Cadence.Plan(c, today)
		switch {
		case p.Status == StatusDue:
			out.Due = append(out.Due, s.Compose(c, p))
		case p.Status == StatusScheduled && int(p.Next-today) <= horizon:
			out.Upcoming = append(out.Upcoming, s.Compose(c, p))
		case p.Status == StatusLimit:
			it := Item{CustomerID: c.ID, Name: c.Name, Phone: c.Phone, Lang: c.Lang, Channel: c.Channel, Plan: p,
				Balance: Format(p.BalanceMinor, s.Market)}
			out.Talk = append(out.Talk, it)
		}
	}
	// Longest-missed first, then the biggest balance: the order to work in.
	sort.SliceStable(out.Due, func(i, j int) bool {
		a, b := out.Due[i].Plan, out.Due[j].Plan
		if a.LateDays != b.LateDays {
			return a.LateDays > b.LateDays
		}
		return a.BalanceMinor > b.BalanceMinor
	})
	sort.SliceStable(out.Upcoming, func(i, j int) bool { return out.Upcoming[i].Plan.Next < out.Upcoming[j].Plan.Next })
	sort.SliceStable(out.Talk, func(i, j int) bool { return out.Talk[i].Plan.BalanceMinor > out.Talk[j].Plan.BalanceMinor })
	return out
}

// WriteOutboxCSV writes the day's due reminders as a sheet for a bulk SMS
// gateway or a WhatsApp Business provider: one row per message, already
// rendered, with the DLT sender and template ID where set.
func WriteOutboxCSV(w io.Writer, o Outbox, s Settings) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"phone", "name", "channel", "language", "stage", "balance", "days_outstanding",
		"message", "sms_parts", "dlt_sender", "dlt_template_id", "pay_code"}); err != nil {
		return err
	}
	for _, it := range o.Due {
		if err := cw.Write([]string{"+" + it.Phone, safeCell(it.Name), string(it.Channel), string(it.Lang),
			strconv.Itoa(it.Plan.Stage + 1), Decimal(it.Plan.BalanceMinor), strconv.Itoa(it.Plan.DaysOutstanding),
			safeCell(it.Message), strconv.Itoa(it.Segments.Parts), s.DLTSender, it.DLTTemplateID, it.PayPayload}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// safeCell stops a name typed as "=HYPERLINK(...)" running as a formula when
// the sheet is opened in a spreadsheet.
func safeCell(v string) string {
	if v != "" && strings.ContainsRune("=+-@", rune(v[0])) {
		return "'" + v
	}
	return v
}
