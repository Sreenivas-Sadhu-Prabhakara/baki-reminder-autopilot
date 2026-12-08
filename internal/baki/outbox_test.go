package baki

import (
	"bytes"
	"encoding/csv"
	"net/url"
	"strings"
	"testing"
)

func TestComposeIndiaWhatsAppAndSMS(t *testing.T) {
	b := newBook(t)
	c := addCustomer(t, b, "Ramesh Gowda", "9845012345")
	if _, err := b.AddEntry(c.ID, entry("2026-03-02", Credit, 45050)); err != nil {
		t.Fatal(err)
	}
	cu, _ := b.Find(c.ID)
	p := b.Settings.Cadence.Plan(*cu, day("2026-03-09"))
	it := b.Settings.Compose(*cu, p)
	wantLink := "upi://pay?pa=lakshmi.stores%40okaxis&pn=Lakshmi%20Stores&am=450.50&cu=INR&tn=Lakshmi%20Stores%20baki"
	if it.PayPayload != wantLink || it.PayKind != "upi" {
		t.Fatalf("pay = %q %q", it.PayKind, it.PayPayload)
	}
	want := "Hi Ramesh, this is Lakshmi Stores. Just a gentle reminder that ₹450.50 is pending on your account. " +
		"Pay whenever convenient: UPI lakshmi.stores@okaxis " + wantLink + " Thank you!"
	if it.Message != want {
		t.Fatalf("message\n got %s\nwant %s", it.Message, want)
	}
	u, err := url.Parse(it.WhatsAppURL)
	if err != nil || u.Host != "wa.me" || u.Path != "/919845012345" || u.Query().Get("text") != want {
		t.Fatalf("wa link %s (%v)", it.WhatsAppURL, err)
	}
	if strings.Contains(it.WhatsAppURL, "+") {
		t.Fatal("spaces must be %20 in a wa.me link, not +")
	}

	// SMS: no link (DLT URL whitelisting), and Rs. so it stays GSM-7.
	cu.Channel = SMS
	it = b.Settings.Compose(*cu, p)
	if strings.Contains(it.Message, "upi://") || !strings.Contains(it.Message, "Rs.450.50") {
		t.Fatalf("sms message %q", it.Message)
	}
	if it.Segments.Encoding != "GSM-7" {
		t.Fatalf("english SMS went %s", it.Segments.Encoding)
	}
	if !strings.HasPrefix(it.SMSURL, "sms:+919845012345?body=") {
		t.Fatalf("sms link %s", it.SMSURL)
	}

	// Hindi, firm stage, with the days filled in.
	cu.Channel, cu.Lang = WhatsApp, "hi"
	p.Stage, p.DaysOutstanding = StageFirm, 21
	it = b.Settings.Compose(*cu, p)
	if !strings.Contains(it.Message, "Ramesh जी") || !strings.Contains(it.Message, "21 दिन") || it.Segments.Encoding != "UCS-2" {
		t.Fatalf("hindi: %q %+v", it.Message, it.Segments)
	}

	// The owner's own wording wins, and its DLT template ID rides along.
	b.Settings.Templates = map[string][3]string{"en": {"A {amount}", "B {amount}", "C {amount}"}}
	b.Settings.DLTTemplateIDs = map[string][3]string{"en": {"1107000000000000001", "1107000000000000002", "1107000000000000003"}}
	cu.Lang = "en"
	p.Stage = StageReminder
	it = b.Settings.Compose(*cu, p)
	if it.Message != "B ₹450.50" || it.DLTTemplateID != "1107000000000000002" {
		t.Fatalf("own template: %q %q", it.Message, it.DLTTemplateID)
	}
}

func TestComposePhilippines(t *testing.T) {
	b := &Book{Settings: DefaultSettings(Philippines)}
	b.Normalise()
	b.Settings.Shop = "Aling Nena Store"
	b.Settings.WalletNumber = "0917 123 4567"
	b.Settings.WalletName = "Nena R."
	c, err := b.PutCustomer(Customer{Name: "Jun dela Cruz", Phone: "0918 765 4321", Lang: "tl", Channel: WhatsApp})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddEntry(c.ID, entry("2026-03-02", Credit, 25000)); err != nil {
		t.Fatal(err)
	}
	cu, _ := b.Find(c.ID)
	it := b.Settings.Compose(*cu, b.Settings.Cadence.Plan(*cu, day("2026-03-09")))
	if !strings.Contains(it.Message, "Jun!") || !strings.Contains(it.Message, "₱250") ||
		!strings.Contains(it.Message, "GCash/Maya 0917 123 4567 (Nena R.)") {
		t.Fatalf("message %q", it.Message)
	}
	if it.PayKind != "" {
		t.Fatalf("no QR Ph set, but pay kind %q", it.PayKind)
	}
	if !strings.HasPrefix(it.WhatsAppURL, "https://wa.me/639187654321?text=") {
		t.Fatalf("wa link %s", it.WhatsAppURL)
	}

	b.Settings.QRPh = staticQRPh()
	it = b.Settings.Compose(*cu, b.Settings.Cadence.Plan(*cu, day("2026-03-09")))
	if it.PayKind != "qrph" || it.PayPayload != staticQRPh() {
		t.Fatal("static QR Ph should be passed through unchanged")
	}
	b.Settings.QRPhAddAmount = true
	it = b.Settings.Compose(*cu, b.Settings.Cadence.Plan(*cu, day("2026-03-09")))
	if !strings.Contains(it.PayPayload, "5406250.00") || !strings.Contains(it.PayPayload, "010212") {
		t.Fatalf("dynamic payload %s", it.PayPayload)
	}
	if _, err := ParseEMV(it.PayPayload); err != nil {
		t.Fatal(err)
	}
}

func TestBuildOutboxAndCSV(t *testing.T) {
	b := newBook(t)
	mk := func(name, phone, on string, minor int64) string {
		c := addCustomer(t, b, name, phone)
		if _, err := b.AddEntry(c.ID, entry(on, Credit, minor)); err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	mk("Small Balance", "9845000001", "2026-02-01", 1000)
	mk("Due Big", "9845000002", "2026-03-02", 90000)
	mk("Due Late", "9845000003", "2026-02-20", 20000)
	mk("Upcoming", "9845000004", "2026-03-06", 30000)
	mk("=cmd|' /C calc'!A0", "9845000005", "2026-03-02", 10000)
	talk := mk("Talk", "9845000006", "2026-01-01", 70000)
	tc, _ := b.Find(talk)
	tc.Nudges = []Nudge{{On: day("2026-01-08")}, {On: day("2026-01-13")}, {On: day("2026-01-19")}}

	o := b.BuildOutbox(day("2026-03-09"), 7)
	var names []string
	for _, it := range o.Due {
		names = append(names, it.Name)
	}
	if got := strings.Join(names, "|"); got != "Due Late|Due Big|=cmd|' /C calc'!A0" {
		t.Fatalf("due order %s", got)
	}
	if len(o.Upcoming) != 1 || o.Upcoming[0].Name != "Upcoming" || o.Upcoming[0].Plan.Next.String() != "2026-03-13" {
		t.Fatalf("upcoming %+v", o.Upcoming)
	}
	if len(o.Talk) != 1 || o.Talk[0].Name != "Talk" {
		t.Fatalf("talk %+v", o.Talk)
	}
	if len(o.Warnings) != 0 {
		t.Fatalf("warnings %v", o.Warnings)
	}

	var buf bytes.Buffer
	if err := WriteOutboxCSV(&buf, o, b.Settings); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&buf).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 || rows[0][0] != "phone" || rows[1][0] != "+919845000003" || rows[2][5] != "900.00" {
		t.Fatalf("rows %v", rows)
	}
	if !strings.HasPrefix(rows[3][1], "'=") {
		t.Fatalf("formula not neutralised: %q", rows[3][1])
	}

	b.Settings.UPIVPA, b.Settings.Shop = "", ""
	if o := b.BuildOutbox(day("2026-03-09"), 7); len(o.Warnings) != 2 {
		t.Fatalf("warnings %v", o.Warnings)
	}
}

func TestSettingsValidate(t *testing.T) {
	s := DefaultSettings(India)
	s.Shop = " Lakshmi "
	s.UPIVPA = "lakshmi@okaxis"
	s.DLTSender = "lkshmi"
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	if s.Shop != "Lakshmi" || s.DLTSender != "LKSHMI" {
		t.Fatalf("not cleaned: %+v", s)
	}
	bad := []func(*Settings){
		func(s *Settings) { s.UPIVPA = "nope" },
		func(s *Settings) { s.Market = "US" },
		func(s *Settings) { s.DefaultLang = "fr" },
		func(s *Settings) { s.WalletNumber = "12" },
		func(s *Settings) { s.QRPh = "000201xyz" },
		func(s *Settings) { s.Cadence.EveryDays = 0 },
		func(s *Settings) { s.Templates = map[string][3]string{"en": {"no amount", "{amount}", "{amount}"}} },
		func(s *Settings) { s.Templates = map[string][3]string{"xx": {"{amount}", "{amount}", "{amount}"}} },
		func(s *Settings) { s.DLTSender = "AB12CD" },
		func(s *Settings) { s.DLTTemplateIDs = map[string][3]string{"en": {"12a"}} },
	}
	for i, mutate := range bad {
		s := DefaultSettings(India)
		mutate(&s)
		if err := s.Validate(); err == nil {
			t.Errorf("case %d accepted", i)
		}
	}
	// a template the owner left blank falls back to the default
	s.Templates = map[string][3]string{"en": {"", "Mine {amount}", ""}}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	if s.Template("en", 0) != DefaultTemplates["en"][0] || s.Template("en", 1) != "Mine {amount}" {
		t.Fatal("template fallback")
	}
}
