# Baki Reminder Autopilot

Owners let small dues (*baki* in India, *utang* in the Philippines) pile up because asking a neighbour for money is awkward. This tool keeps the credit book and works out each morning who is due a polite reminder. It writes the reminder in the customer's own language and adds a way to pay in two taps: a **UPI** link, a **GCash / Maya** number, or a **QR Ph** code with the amount filled in. The owner presses send in their own WhatsApp or SMS app, or exports the day's list for an SMS gateway or WhatsApp Business provider.

It is one Go binary with no dependencies outside the standard library. It keeps everything in one local JSON file and makes **no outbound network call**.

Part of **[Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/)**, a set of free, open-source tools for micro and small businesses in India and the Philippines.
Explainer: https://sreenivas-sadhu-prabhakara.github.io/baki-reminder-autopilot/

## What it does

- **Credit book.** Customers with a mobile number, language and channel (WhatsApp or SMS). Each has credit and payment entries in integer paise or centavos. Payments clear the oldest credit first, so the age of the debt is the age of the oldest unpaid rupee or peso.
- **Reminder schedule.** First reminder N days after the oldest unpaid credit, then every M days, at most K reminders before the tool says *talk to them in person*. Balances under a minimum are not chased. Rest weekdays and festival dates are skipped. Any payment restarts the count at the gentle wording. A promised-to-pay date holds reminders until the day after. A customer who asks for no messages gets none. A missed day goes out the next time you open the tool. It is never skipped.
- **Wording.** Three stages (gentle, reminder, firm but polite) in English, Hindi, Kannada, Tamil and Filipino. Every template can be edited, with placeholders `{name}`, `{shop}`, `{amount}`, `{days}` and `{pay}`.
- **Way to pay.** India: UPI ID plus a `upi://pay` link carrying the exact balance (WhatsApp only, see the rules below). Philippines: GCash or Maya number. Both countries: a payment QR for each customer's balance, drawn by a built-in ISO/IEC 18004 encoder (UPI QR, or the shop's QR Ph code re-issued with the amount), downloadable as PNG to attach.
- **Sending.** *Open in WhatsApp* (`wa.me` click-to-chat) and *Open SMS* (`sms:`) open the owner's own app with the text typed in. *Mark sent* records the reminder, refuses a double tap, and can be undone. A CSV export lists the day's messages with DLT sender and template IDs for bulk providers.
- **Template forms.** Each stage is shown in DLT form (`{#var#}`), in WhatsApp template form (`{{1}}`, `{{2}}`, with a key), and as rendered samples with an SMS part count (GSM-7 160/153 or UCS-2 70/67).

## Who it's for

Shopkeepers with 20 to 150 credit customers: kirana and sari-sari stores, small pharmacies, milk, newspaper and gas rounds. It is for owners who know who owes what and dread asking face to face.

## The named rules it implements

| Rule / standard | What the tool does with it |
|---|---|
| TRAI **Telecom Commercial Communications Customer Preference Regulations, 2018** (DLT registration of sender IDs and content templates, India) | Shows each template in `{#var#}` form for registration. Stores the DLT sender ID and template IDs and puts them in the export. Warns that the fixed wording must match what is sent. |
| TRAI direction on **URL whitelisting** in commercial SMS | SMS reminders carry the UPI ID only, never a `upi://` link. *Check current rules* with your operator. |
| **WhatsApp Business Platform** message templates (Meta approval, `{{n}}` variables) | Shows each template in numbered-variable form with the variable key. Hand-sent click-to-chat messages need no template. |
| **NPCI UPI deep-linking** format (`upi://pay?pa=&pn=&am=&cu=INR&tn=`) | Builds the link with the exact balance. No merchant-only `mc`/`tr` parameters. |
| **QR Ph** on the **EMVCo Merchant-Presented Mode** QR specification (TLV fields, CRC-16/CCITT-FALSE in field 63, currency 608, country PH) | Validates the shop's pasted static payload. Optionally re-issues it with field 54 (amount), field 01 = 12, and a recomputed CRC. |
| **3GPP TS 23.038** GSM 7-bit default alphabet | Counts SMS parts. Writes `Rs.` / `PHP` instead of ₹ / ₱ in SMS so English reminders stay GSM-7. |
| **ISO/IEC 18004** QR Code | Built-in encoder (byte mode, level M, versions 1 to 40) for the payment codes. |

## Install and run

```sh
git clone https://github.com/Sreenivas-Sadhu-Prabhakara/baki-reminder-autopilot
cd baki-reminder-autopilot
go build -o baki-reminder-autopilot .
./baki-reminder-autopilot                      # http://127.0.0.1:8080
./baki-reminder-autopilot -addr 127.0.0.1:8137 -data ~/baki.json

go test ./...                                  # gofmt -l . and go vet ./... are clean
```

Go 1.25 or later. The data file defaults to `./baki-reminder-autopilot-data.json`. It is written with owner-only permissions and saved atomically. Back it up by copying it.

## Scope and accuracy

What it does **not** do:

- **It does not send messages.** There is no WhatsApp API, SMS gateway or scheduler daemon. "Autopilot" means the tool decides who, when and what. The owner presses send, or uploads the CSV to a provider they already use. This keeps the tool offline and needs no DLT or Meta registration until the owner chooses bulk sending.
- **It does not collect or verify payments.** Money goes straight from the customer's app to the shop's account. The owner records it.
- **It charges no interest or late fees** and makes no credit decisions.
- **The default wording was written for this tool** and has not been reviewed by native speakers of every language. Check it, or rewrite it, before relying on it.
- **The schedule defaults** (7 days, then every 5, at most 3, minimum 50, no Sundays) are this tool's own starting points, not anyone's rule.
- **Some phones do not make `upi://` links tappable in WhatsApp.** The UPI ID is always in the text, and the payment QR is there to attach.
- **Re-issuing a QR Ph code with an amount** depends on the bank or wallet accepting it. It is off by default; test it with ₱1 first.
- **DLT, WhatsApp and QR Ph rules** belong to operators, Meta and the banks, and they change. Check the current rules before registering templates or bulk sending.
- One market per book (India or the Philippines). Phone numbers must be mobiles in that market. An Indian landline written with its STD code can look like a mobile number, so it will not be caught.
- The SMS part counter does not stop an escaped GSM character (`^{}[]~|€`) from being split across two parts, so the count can be one part low in that edge case.

## Licence

MIT. See [LICENSE](LICENSE).
