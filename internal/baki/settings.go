package baki

import (
	"errors"
	"fmt"
	"strings"
)

// Settings are the shop's own: who it is, how it gets paid, and how often it
// reminds.
type Settings struct {
	Shop        string `json:"shop"`
	Market      Market `json:"market"`
	DefaultLang Lang   `json:"defaultLang"`

	// India: the shop's UPI address and the name its bank shows.
	UPIVPA   string `json:"upiVpa"`
	UPIPayee string `json:"upiPayee"`
	// UPILinkInWhatsApp adds a tappable upi://pay link with the amount filled
	// in to WhatsApp reminders. SMS reminders always carry the UPI ID only (see
	// PayLine).
	UPILinkInWhatsApp bool `json:"upiLinkInWhatsApp"`

	// Philippines: the GCash or Maya number customers send to, and the name
	// on it, and the shop's static QR Ph payload.
	WalletNumber string `json:"walletNumber"`
	WalletName   string `json:"walletName"`
	QRPh         string `json:"qrPh"`
	// QRPhAddAmount re-issues the QR Ph code with the customer's balance in
	// it. Off until the owner has tested it with their own bank or wallet.
	QRPhAddAmount bool `json:"qrPhAddAmount"`

	Cadence   Cadence              `json:"cadence"`
	Templates map[string][3]string `json:"templates"` // per language code; missing means the default

	// India DLT: the registered sender ID (header) and, per language and
	// stage, the template ID the operator approved, carried into the SMS
	// export so a gateway can match each message to its registration.
	DLTSender      string               `json:"dltSender"`
	DLTTemplateIDs map[string][3]string `json:"dltTemplateIds"`
}

// DefaultSettings is a starting point for a market.
func DefaultSettings(m Market) Settings {
	s := Settings{Market: m, Cadence: DefaultCadence(), UPILinkInWhatsApp: true}
	s.DefaultLang = "en"
	if m == Philippines {
		s.DefaultLang = "tl"
	}
	s.normalise()
	return s
}

func (s *Settings) normalise() {
	if s.Market != Philippines {
		s.Market = India
	}
	if _, ok := LangByCode(s.DefaultLang); !ok {
		s.DefaultLang = "en"
	}
	if s.Templates == nil {
		s.Templates = map[string][3]string{}
	}
	if s.DLTTemplateIDs == nil {
		s.DLTTemplateIDs = map[string][3]string{}
	}
	if s.Cadence.EveryDays == 0 && s.Cadence.MaxNudges == 0 {
		s.Cadence = DefaultCadence()
	}
	s.Cadence.normalise()
}

// Validate checks everything the owner can type in settings.
func (s *Settings) Validate() error {
	var err error
	if s.Shop, err = cleanText(s.Shop, 60, "the shop name"); err != nil {
		return err
	}
	if _, err := ParseMarket(string(s.Market)); err != nil {
		return err
	}
	if _, ok := LangByCode(s.DefaultLang); !ok {
		return fmt.Errorf("%q is not a language this tool has messages for", s.DefaultLang)
	}
	s.UPIVPA = strings.TrimSpace(s.UPIVPA)
	if s.UPIVPA != "" && !ValidVPA(s.UPIVPA) {
		return fmt.Errorf("%q is not a UPI ID (it should look like name@bank)", s.UPIVPA)
	}
	if s.UPIPayee, err = cleanText(s.UPIPayee, 50, "the UPI payee name"); err != nil {
		return err
	}
	if strings.TrimSpace(s.WalletNumber) != "" {
		if _, err := WalletNumber(s.WalletNumber); err != nil {
			return fmt.Errorf("GCash / Maya number: %w", err)
		}
	}
	if s.WalletName, err = cleanText(s.WalletName, 40, "the wallet name"); err != nil {
		return err
	}
	s.QRPh = strings.TrimSpace(s.QRPh)
	if s.QRPh != "" {
		if _, err := CheckQRPh(s.QRPh); err != nil {
			return fmt.Errorf("QR Ph code: %w", err)
		}
	} else {
		s.QRPhAddAmount = false
	}
	if err := s.Cadence.Validate(); err != nil {
		return err
	}
	for code, tpls := range s.Templates {
		if _, ok := LangByCode(Lang(code)); !ok {
			return fmt.Errorf("%q is not a language this tool has messages for", code)
		}
		for stage, t := range tpls {
			if t == "" {
				continue // blank means the default wording
			}
			if err := ValidateTemplate(t); err != nil {
				return fmt.Errorf("%s template %d: %w", code, stage+1, err)
			}
		}
	}
	if s.DLTSender = strings.ToUpper(strings.TrimSpace(s.DLTSender)); s.DLTSender != "" {
		if len(s.DLTSender) != 6 || strings.Trim(s.DLTSender, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
			return errors.New("an SMS sender ID (header) is six letters — check the one your DLT registration shows")
		}
	}
	for code, ids := range s.DLTTemplateIDs {
		for _, id := range ids {
			if id != "" && strings.Trim(id, "0123456789") != "" {
				return fmt.Errorf("DLT template IDs are digits; %q for %s is not", id, code)
			}
		}
	}
	s.normalise()
	return nil
}

// Template is the wording for a language and stage: the owner's if they have
// written one, otherwise the default.
func (s Settings) Template(l Lang, stage int) string {
	stage = max(StageGentle, min(stage, StageFirm))
	if own, ok := s.Templates[string(l)]; ok && own[stage] != "" {
		return own[stage]
	}
	if def, ok := DefaultTemplates[l]; ok {
		return def[stage]
	}
	return DefaultTemplates["en"][stage]
}

// PayLine is what {pay} becomes in a message.
//
// India: the UPI ID, plus a upi://pay link with the amount for WhatsApp if the
// owner allows it. SMS gets the UPI ID alone: TRAI requires URLs in
// commercial SMS to be whitelisted against the DLT template, and a link the
// operator has not approved gets the message blocked.
//
// Philippines: the GCash / Maya number and name if set; otherwise a pointer
// to the QR Ph code the owner attaches.
func (s Settings) PayLine(ch Channel, upiLink string) string {
	if s.Market == India {
		if s.UPIVPA == "" {
			return ""
		}
		line := "UPI " + s.UPIVPA
		if ch == WhatsApp && s.UPILinkInWhatsApp && upiLink != "" {
			line += " " + upiLink
		}
		return line
	}
	if s.WalletNumber != "" {
		num, _ := WalletNumber(s.WalletNumber)
		line := "GCash/Maya " + num
		if s.WalletName != "" {
			line += " (" + s.WalletName + ")"
		}
		return line
	}
	if s.QRPh != "" {
		return "QR Ph"
	}
	return ""
}

// CanTakePayment reports whether any payment route is set up.
func (s Settings) CanTakePayment() bool {
	if s.Market == India {
		return s.UPIVPA != ""
	}
	return s.WalletNumber != "" || s.QRPh != ""
}
