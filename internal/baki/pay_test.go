package baki

import (
	"fmt"
	"strings"
	"testing"
)

func TestVPA(t *testing.T) {
	for _, ok := range []string{"kaapi.corner@okhdfcbank", "9876543210@ybl", "shop-1_a@paytm"} {
		if !ValidVPA(ok) {
			t.Errorf("%q refused", ok)
		}
	}
	for _, bad := range []string{"", "nobank", "@ybl", "a@", "x@ybl", "sp ace@ybl", "a@b@c"} {
		if ValidVPA(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestUPIIntent(t *testing.T) {
	link, err := UPIIntent("kaapi.corner@okhdfcbank", "Kaapi & Co", 24550, "Table 4 #17")
	if err != nil {
		t.Fatal(err)
	}
	want := "upi://pay?pa=kaapi.corner%40okhdfcbank&pn=Kaapi%20%26%20Co&am=245.50&cu=INR&tn=Table%204%20%2317"
	if link != want {
		t.Fatalf("link\n got %s\nwant %s", link, want)
	}
	if strings.Contains(link, "&tr=") || strings.Contains(link, "&mc=") {
		t.Fatal("merchant-only parameters must not be sent")
	}
	if _, err := UPIIntent("bad", "x", 100, ""); err == nil {
		t.Fatal("bad VPA accepted")
	}
	if _, err := UPIIntent("a.b@ybl", "x", 0, ""); err == nil {
		t.Fatal("zero amount accepted")
	}
}

func TestCRC16KnownVector(t *testing.T) {
	// CRC-16/CCITT-FALSE check value.
	if got := CRC16("123456789"); got != 0x29B1 {
		t.Fatalf("CRC16 = %04X, want 29B1", got)
	}
}

// staticQRPh builds a plausible static merchant payload with a valid CRC.
func staticQRPh() string {
	tlv := func(id, v string) string { return fmt.Sprintf("%s%02d%s", id, len(v), v) }
	body := tlv("00", "01") + tlv("01", "11") +
		tlv("27", tlv("00", "com.p2pqrpay")+tlv("01", "TESTBANK")+tlv("03", "09171234567")) +
		tlv("52", "5814") + tlv("53", "608") + tlv("58", "PH") + tlv("59", "KAPE CORNER") + tlv("60", "MAKATI") + "6304"
	return body + fmt.Sprintf("%04X", CRC16(body))
}

func TestCheckQRPh(t *testing.T) {
	p := staticQRPh()
	info, err := CheckQRPh(p)
	if err != nil {
		t.Fatal(err)
	}
	if info.MerchantName != "KAPE CORNER" || info.City != "MAKATI" || info.Dynamic || info.HasAmount {
		t.Fatalf("info = %+v", info)
	}
	// one changed character breaks the CRC
	tampered := strings.Replace(p, "KAPE", "KAPA", 1)
	if _, err := CheckQRPh(tampered); err == nil || !strings.Contains(err.Error(), "CRC") {
		t.Fatalf("tampered payload: %v", err)
	}
	if _, err := CheckQRPh(p[:len(p)-8]); err == nil {
		t.Fatal("truncated payload accepted")
	}
	if _, err := CheckQRPh("hello"); err == nil {
		t.Fatal("non-EMV accepted")
	}
	withAmount, _ := QRPhWithAmount(p, 100)
	if _, err := CheckQRPh(withAmount); err == nil {
		t.Fatal("a payload with an amount must not be accepted as the shop's static code")
	}
}

func TestQRPhWithAmount(t *testing.T) {
	out, err := QRPhWithAmount(staticQRPh(), 35075)
	if err != nil {
		t.Fatal(err)
	}
	fields, err := ParseEMV(out) // CRC recomputed correctly or this fails
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	prev := ""
	for _, f := range fields {
		got[f.ID] = f.Value
		if f.ID < prev {
			t.Fatalf("fields out of order: %s after %s", f.ID, prev)
		}
		prev = f.ID
	}
	if got["01"] != "12" || got["54"] != "350.75" || got["59"] != "KAPE CORNER" {
		t.Fatalf("fields = %v", got)
	}
	// re-issuing a different amount replaces, not duplicates, field 54
	again, _ := QRPhWithAmount(out, 100)
	if strings.Count(again, "5406350.75") != 0 || !strings.Contains(again, "54041.00") {
		t.Fatalf("amount not replaced: %s", again)
	}
}

func TestWalletNumber(t *testing.T) {
	for in, want := range map[string]string{"09171234567": "0917 123 4567", "+63 917 123 4567": "0917 123 4567", "9171234567": "0917 123 4567"} {
		got, err := WalletNumber(in)
		if err != nil || got != want {
			t.Errorf("WalletNumber(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := WalletNumber("02 8123 4567"); err == nil {
		t.Fatal("a landline is not a wallet number")
	}
}
