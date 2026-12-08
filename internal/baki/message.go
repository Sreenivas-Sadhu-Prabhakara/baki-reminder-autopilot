package baki

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Channel is how a reminder reaches the customer.
type Channel string

const (
	WhatsApp Channel = "whatsapp"
	SMS      Channel = "sms"
)

// Lang is a language reminders can go out in.
type Lang string

// LangInfo names a language for the owner.
type LangInfo struct {
	Code  Lang   `json:"code"`
	Label string `json:"label"`
}

// Langs are the languages shipped with default wording. Every template is the
// owner's to rewrite.
var Langs = []LangInfo{
	{"en", "English"},
	{"hi", "हिन्दी Hindi"},
	{"kn", "ಕನ್ನಡ Kannada"},
	{"ta", "தமிழ் Tamil"},
	{"tl", "Filipino / Tagalog"},
}

// LangByCode looks a language up.
func LangByCode(code Lang) (LangInfo, bool) {
	for _, l := range Langs {
		if l.Code == code {
			return l, true
		}
	}
	return LangInfo{}, false
}

// Placeholders a template may use. Each is filled per customer per day.
var Placeholders = []string{"name", "shop", "amount", "days", "pay"}

// DefaultTemplates are three stages per language: a gentle note, a reminder,
// and a firm but polite request. Each says "if already paid, ignore" by the
// last stage, because a reminder to someone who has paid is the fastest way to
// lose a customer.
var DefaultTemplates = map[Lang][3]string{
	"en": {
		"Hi {name}, this is {shop}. Just a gentle reminder that {amount} is pending on your account. Pay whenever convenient: {pay} Thank you!",
		"Hello {name}, a reminder from {shop}: {amount} has been pending for {days} days. You can pay here: {pay} Thank you for your support.",
		"Dear {name}, your balance of {amount} at {shop} is pending for {days} days. Kindly settle it this week: {pay} If already paid, please ignore this message. Thank you.",
	},
	"hi": {
		"नमस्ते {name} जी, {shop} से। आपके खाते में {amount} बाकी है। सुविधा अनुसार भुगतान करें: {pay} धन्यवाद!",
		"नमस्ते {name} जी, {shop} की ओर से याद दिला रहे हैं: {amount} पिछले {days} दिन से बाकी है। यहाँ भुगतान करें: {pay} धन्यवाद।",
		"आदरणीय {name} जी, {shop} में आपका {amount} {days} दिन से बाकी है। कृपया इस हफ़्ते चुका दें: {pay} अगर भुगतान हो चुका है तो इस संदेश को अनदेखा करें। धन्यवाद।",
	},
	"kn": {
		"ನಮಸ್ಕಾರ {name}, {shop} ಕಡೆಯಿಂದ. ನಿಮ್ಮ ಖಾತೆಯಲ್ಲಿ {amount} ಬಾಕಿ ಇದೆ. ನಿಮಗೆ ಅನುಕೂಲವಾದಾಗ ಪಾವತಿಸಿ: {pay} ಧನ್ಯವಾದಗಳು!",
		"ನಮಸ್ಕಾರ {name}, {shop} ಕಡೆಯಿಂದ ಒಂದು ನೆನಪು: {amount} {days} ದಿನಗಳಿಂದ ಬಾಕಿ ಇದೆ. ಇಲ್ಲಿ ಪಾವತಿಸಬಹುದು: {pay} ಧನ್ಯವಾದಗಳು.",
		"ಆತ್ಮೀಯ {name}, {shop} ನಲ್ಲಿ ನಿಮ್ಮ {amount} {days} ದಿನಗಳಿಂದ ಬಾಕಿ ಇದೆ. ದಯವಿಟ್ಟು ಈ ವಾರ ಪಾವತಿಸಿ: {pay} ಈಗಾಗಲೇ ಪಾವತಿಸಿದ್ದರೆ ಈ ಸಂದೇಶವನ್ನು ನಿರ್ಲಕ್ಷಿಸಿ. ಧನ್ಯವಾದಗಳು.",
	},
	"ta": {
		"வணக்கம் {name}, {shop} இலிருந்து. உங்கள் கணக்கில் {amount} நிலுவையில் உள்ளது. உங்களுக்கு வசதியான போது செலுத்துங்கள்: {pay} நன்றி!",
		"வணக்கம் {name}, {shop} இலிருந்து ஒரு நினைவூட்டல்: {amount} {days} நாட்களாக நிலுவையில் உள்ளது. இங்கே செலுத்தலாம்: {pay} நன்றி.",
		"அன்புள்ள {name}, {shop} இல் உங்கள் {amount} {days} நாட்களாக நிலுவையில் உள்ளது. தயவுசெய்து இந்த வாரம் செலுத்துங்கள்: {pay} ஏற்கனவே செலுத்தியிருந்தால் இதைப் புறக்கணிக்கவும். நன்றி.",
	},
	"tl": {
		"Magandang araw po, {name}! Ito po ang {shop}. Paalala lang po na may balanse pa kayong {amount}. Pwede po kayong magbayad dito kapag maluwag na: {pay} Salamat po!",
		"Magandang araw po, {name}. Paalala po mula sa {shop}: ang balanse ninyong {amount} ay {days} araw na po. Dito po pwedeng magbayad: {pay} Maraming salamat po.",
		"{name}, pasensya na po sa abala. Ang balanse ninyo sa {shop} na {amount} ay {days} araw na po. Pakibayaran na po sana ngayong linggo: {pay} Kung nakabayad na po kayo, pakibalewala na lang po ito. Salamat po.",
	},
}

// placeholders lists the {names} in a template in order of appearance, and
// fails on an unknown name or an unclosed brace.
func placeholders(tpl string) ([]string, error) {
	var names []string
	rest := tpl
	for {
		open := strings.IndexByte(rest, '{')
		if open < 0 {
			if strings.IndexByte(rest, '}') >= 0 {
				return nil, errors.New("a } has no matching {")
			}
			return names, nil
		}
		if strings.IndexByte(rest[:open], '}') >= 0 {
			return nil, errors.New("a } has no matching {")
		}
		end := strings.IndexByte(rest[open:], '}')
		if end < 0 {
			return nil, errors.New("a { is never closed")
		}
		name := rest[open+1 : open+end]
		known := false
		for _, p := range Placeholders {
			known = known || p == name
		}
		if !known {
			return nil, fmt.Errorf("{%s} is not a placeholder: use %s", name, "{"+strings.Join(Placeholders, "}, {")+"}")
		}
		names = append(names, name)
		rest = rest[open+end+1:]
	}
}

// ValidateTemplate checks a template the owner typed.
func ValidateTemplate(tpl string) error {
	if strings.TrimSpace(tpl) == "" {
		return errors.New("a template cannot be empty")
	}
	if utf8.RuneCountInString(tpl) > 1000 {
		return errors.New("a template is limited to 1000 characters")
	}
	names, err := placeholders(tpl)
	if err != nil {
		return err
	}
	for _, n := range names {
		if n == "amount" {
			return nil
		}
	}
	return errors.New("a reminder must say how much is owed: include {amount}")
}

// Render fills a template.
func Render(tpl string, vars map[string]string) (string, error) {
	if _, err := placeholders(tpl); err != nil {
		return "", err
	}
	pairs := make([]string, 0, 2*len(Placeholders))
	for _, p := range Placeholders {
		pairs = append(pairs, "{"+p+"}", vars[p])
	}
	out := strings.NewReplacer(pairs...).Replace(tpl)
	// A blank value (no payment line set) must not leave a double space.
	for strings.Contains(out, "  ") {
		out = strings.ReplaceAll(out, "  ", " ")
	}
	return strings.TrimSpace(out), nil
}

// ToDLT rewrites a template in the form Indian DLT platforms take for
// registration, each variable part as {#var#}. The fixed wording around them
// is what the operator approves, so it must match what is sent word for word.
func ToDLT(tpl string) (string, error) {
	if _, err := placeholders(tpl); err != nil {
		return "", err
	}
	pairs := make([]string, 0, 2*len(Placeholders))
	for _, p := range Placeholders {
		pairs = append(pairs, "{"+p+"}", "{#var#}")
	}
	return strings.NewReplacer(pairs...).Replace(tpl), nil
}

// ToWhatsApp rewrites a template in the numbered-variable form the WhatsApp
// Business Platform uses for message templates, {{1}}, {{2}} …, and returns
// which placeholder each number stands for.
func ToWhatsApp(tpl string) (string, []string, error) {
	names, err := placeholders(tpl)
	if err != nil {
		return "", nil, err
	}
	var order []string
	pairs := []string{}
	for _, n := range names {
		seen := false
		for _, o := range order {
			seen = seen || o == n
		}
		if !seen {
			order = append(order, n)
			pairs = append(pairs, "{"+n+"}", fmt.Sprintf("{{%d}}", len(order)))
		}
	}
	return strings.NewReplacer(pairs...).Replace(tpl), order, nil
}

// Segments is how an SMS will be split and billed.
type Segments struct {
	Encoding string `json:"encoding"` // GSM-7 or UCS-2
	Units    int    `json:"units"`    // septets or UTF-16 code units
	Parts    int    `json:"parts"`
	PerPart  int    `json:"perPart"`
}

// The GSM 03.38 default alphabet (3GPP TS 23.038), and the characters that
// need an escape and so count twice.
const (
	gsmBasic = "@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞÆæßÉ !\"#¤%&'()*+,-./0123456789:;<=>?" +
		"¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà"
	gsmExtended = "^{}\\[~]|€\f"
)

// CountSegments works out how many SMS parts a message takes. A message that
// fits the GSM 7-bit alphabet carries 160 characters in one part or 153 per
// part when split; one character outside it — ₹, ₱, any Indian script — and the
// whole message goes as UCS-2 at 70, or 67 per part.
//
// shortcut: an escaped GSM character is not kept from straddling a part
// boundary, which a real encoder does; the count can be one part low on a
// message packed with ^{}[]~|€ right at a boundary.
func CountSegments(text string) Segments {
	gsm := true
	septets := 0
	for _, r := range text {
		switch {
		case strings.ContainsRune(gsmBasic, r):
			septets++
		case strings.ContainsRune(gsmExtended, r):
			septets += 2
		default:
			gsm = false
		}
	}
	if gsm {
		s := Segments{Encoding: "GSM-7", Units: septets, PerPart: 160}
		if septets > 160 {
			s.PerPart = 153
		}
		s.Parts = max(1, (septets+s.PerPart-1)/s.PerPart)
		return s
	}
	units := len(utf16.Encode([]rune(text)))
	s := Segments{Encoding: "UCS-2", Units: units, PerPart: 70}
	if units > 70 {
		s.PerPart = 67
	}
	s.Parts = max(1, (units+s.PerPart-1)/s.PerPart)
	return s
}
