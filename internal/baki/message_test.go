package baki

import (
	"strings"
	"testing"
)

func TestDefaultTemplatesAreValid(t *testing.T) {
	for _, l := range Langs {
		tpls, ok := DefaultTemplates[l.Code]
		if !ok {
			t.Fatalf("no default wording for %s", l.Code)
		}
		for stage, tpl := range tpls {
			if err := ValidateTemplate(tpl); err != nil {
				t.Errorf("%s stage %d: %v", l.Code, stage, err)
			}
			if !strings.Contains(tpl, "{pay}") || !strings.Contains(tpl, "{shop}") || !strings.Contains(tpl, "{name}") {
				t.Errorf("%s stage %d should name the customer, the shop and a way to pay", l.Code, stage)
			}
			if stage > 0 && !strings.Contains(tpl, "{days}") {
				t.Errorf("%s stage %d should say how long it has been", l.Code, stage)
			}
		}
	}
	if len(DefaultTemplates) != len(Langs) {
		t.Fatal("a default template has no language entry")
	}
}

func TestValidateTemplate(t *testing.T) {
	for tpl, want := range map[string]string{
		"":                           "empty",
		"Hi {name}":                  "{amount}",
		"Pay {amount} {nme}":         "not a placeholder",
		"Pay {amount":                "never closed",
		"Pay amount} {amount}":       "no matching",
		strings.Repeat("x", 1001):    "1000",
		"Pay {amount} to {shop} now": "",
	} {
		err := ValidateTemplate(tpl)
		if want == "" {
			if err != nil {
				t.Errorf("%q: %v", tpl, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.30q: err %v, want mention of %q", tpl, err, want)
		}
	}
}

func TestRender(t *testing.T) {
	got, err := Render("Hi {name}, {amount} due. {pay} Thanks", map[string]string{"name": "Ana", "amount": "₱250"})
	if err != nil {
		t.Fatal(err)
	}
	if got != "Hi Ana, ₱250 due. Thanks" {
		t.Fatalf("got %q", got)
	}
	// a value that looks like a placeholder is not expanded a second time
	got, _ = Render("{name} owes {amount}", map[string]string{"name": "{amount}", "amount": "₹5"})
	if got != "{amount} owes ₹5" {
		t.Fatalf("got %q", got)
	}
}

func TestToDLTAndWhatsApp(t *testing.T) {
	tpl := "Dear {name}, {amount} at {shop} for {days} days. {pay} Thank you {name}."
	dlt, err := ToDLT(tpl)
	if err != nil {
		t.Fatal(err)
	}
	if dlt != "Dear {#var#}, {#var#} at {#var#} for {#var#} days. {#var#} Thank you {#var#}." {
		t.Fatalf("dlt = %q", dlt)
	}
	wa, order, err := ToWhatsApp(tpl)
	if err != nil {
		t.Fatal(err)
	}
	if wa != "Dear {{1}}, {{2}} at {{3}} for {{4}} days. {{5}} Thank you {{1}}." {
		t.Fatalf("wa = %q", wa)
	}
	if strings.Join(order, ",") != "name,amount,shop,days,pay" {
		t.Fatalf("order = %v", order)
	}
}

func TestCountSegments(t *testing.T) {
	cases := []struct {
		text     string
		encoding string
		units    int
		parts    int
	}{
		{"", "GSM-7", 0, 1},
		{strings.Repeat("a", 160), "GSM-7", 160, 1},
		{strings.Repeat("a", 161), "GSM-7", 161, 2},
		{strings.Repeat("a", 306), "GSM-7", 306, 2},
		{strings.Repeat("a", 307), "GSM-7", 307, 3},
		{strings.Repeat("a", 159) + "€", "GSM-7", 161, 2}, // € is escaped: two septets
		{"Pay Rs.450 to UPI shop@okaxis", "GSM-7", 29, 1},
		{"Pay ₹450", "UCS-2", 8, 1}, // the rupee sign alone forces UCS-2
		{strings.Repeat("a", 70) + "₱", "UCS-2", 71, 2},
		{strings.Repeat("क", 70), "UCS-2", 70, 1},
		{strings.Repeat("क", 135), "UCS-2", 135, 3},
		{"😀", "UCS-2", 2, 1}, // a surrogate pair is two units
	}
	for _, tc := range cases {
		s := CountSegments(tc.text)
		if s.Encoding != tc.encoding || s.Units != tc.units || s.Parts != tc.parts {
			t.Errorf("%.20q…: got %+v, want %s %d units %d parts", tc.text, s, tc.encoding, tc.units, tc.parts)
		}
	}
}
