package deposit

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// Payee is where the guest sends the deposit. It is copied into each booking
// when the request is prepared, so changing it later does not change what an
// earlier guest was told.
type Payee struct {
	Property    string `json:"property"`
	UPIID       string `json:"upiId,omitempty"`
	UPIName     string `json:"upiName,omitempty"`
	GCashNumber string `json:"gcashNumber,omitempty"`
	GCashName   string `json:"gcashName,omitempty"`
}

var (
	upiIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{2,256}@[A-Za-z0-9]{2,64}$`)
	phMobile     = regexp.MustCompile(`^09\d{9}$`)
	phoneJunk    = regexp.MustCompile(`[\s().-]`)
)

// Validate checks the payee details that are filled in. Either market may be
// left empty; a booking in that currency is then refused.
func (p *Payee) Validate() error {
	p.Property = strings.TrimSpace(p.Property)
	p.UPIID = strings.TrimSpace(p.UPIID)
	p.UPIName = strings.TrimSpace(p.UPIName)
	p.GCashName = strings.TrimSpace(p.GCashName)
	p.GCashNumber = phoneJunk.ReplaceAllString(p.GCashNumber, "")
	if p.UPIID != "" && !upiIDPattern.MatchString(p.UPIID) {
		return fmt.Errorf("%q does not look like a UPI ID (name@bank)", p.UPIID)
	}
	if p.UPIID != "" && p.UPIName == "" {
		return fmt.Errorf("give the name the UPI ID is registered to, so the guest can check it before paying")
	}
	if p.GCashNumber != "" && !phMobile.MatchString(p.GCashNumber) {
		return fmt.Errorf("a GCash number is an 11-digit mobile number starting 09")
	}
	if p.GCashNumber != "" && p.GCashName == "" {
		return fmt.Errorf("give the name on the GCash account, so the guest can check it before paying")
	}
	return nil
}

// ReadyFor says why a booking in this currency cannot be prepared, or "".
func (p Payee) ReadyFor(currency string) string {
	if p.Property == "" {
		return "fill in the property name under Payee & property first"
	}
	if currency == INR && p.UPIID == "" {
		return "a rupee booking needs your UPI ID under Payee & property first"
	}
	if currency == PHP && p.GCashNumber == "" {
		return "a peso booking needs your GCash number under Payee & property first"
	}
	return ""
}

// NormalisePhone turns a typed phone number into +<country><number>. A
// country code is required: a WhatsApp link to a number without one goes to
// the wrong person or nobody.
func NormalisePhone(s string) (string, error) {
	typed := s
	s = phoneJunk.ReplaceAllString(strings.TrimSpace(s), "")
	if strings.HasPrefix(s, "00") {
		s = "+" + s[2:]
	}
	if !strings.HasPrefix(s, "+") {
		return "", fmt.Errorf("%q has no country code; write it as +91… or +63…", typed)
	}
	digits := s[1:]
	if len(digits) < 8 || len(digits) > 15 || !plainDigits.MatchString(digits) || digits[0] == '0' {
		return "", fmt.Errorf("%q is not a phone number with a country code", typed)
	}
	return s, nil
}

// Message is the text the owner sends the guest. The tool never sends it.
func Message(b Booking) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Hello %s, this is %s.\n", b.Guest, b.Payee.Property)
	fmt.Fprintf(&sb, "To hold your booking %s (check-in %s, total %s) we ask a deposit of %s.\n\n",
		b.Ref, b.CheckIn, FormatAmount(b.Total, b.Policy.Currency), FormatAmount(b.DepositAsked, b.Policy.Currency))
	fmt.Fprintf(&sb, "Our cancellation policy (code %s):\n", b.PolicyCode)
	for _, l := range b.Policy.Lines() {
		sb.WriteString("- " + l + "\n")
	}
	sb.WriteString("\n")
	if b.Policy.Currency == INR {
		fmt.Fprintf(&sb, "Pay by UPI to %s (%s), amount %s, note %s.\n", b.Payee.UPIID, b.Payee.UPIName, FormatAmount(b.DepositAsked, INR), b.Ref)
	} else {
		fmt.Fprintf(&sb, "Pay by GCash to %s (%s), amount %s, message %s.\n", b.Payee.GCashNumber, b.Payee.GCashName, FormatAmount(b.DepositAsked, PHP), b.Ref)
	}
	fmt.Fprintf(&sb, "\nTo accept this policy, please reply: AGREE %s %s\nThen send us the payment reference number after you pay.", b.PolicyCode, b.Ref)
	return sb.String()
}

// pctEscape is URL query escaping with spaces as %20: a '+' left in a chat
// app's prefilled text shows up literally.
func pctEscape(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }

// WhatsAppLink opens a chat with the message typed in, for the owner to send.
func WhatsAppLink(phone, text string) string {
	return "https://wa.me/" + strings.TrimPrefix(phone, "+") + "?text=" + pctEscape(text)
}

// SMSLink opens the phone's messaging app with the message typed in.
func SMSLink(phone, text string) string { return "sms:" + phone + "?body=" + pctEscape(text) }

// UPILink is a upi://pay intent for the deposit.
//
// shortcut: the parameter names (pa, pn, am, cu, tn) are the widely used
// convention, not checked against NPCI's linking specification, which was not
// available to us; the UI stamps the link UNVERIFIED LAYOUT. This is the only
// place the layout lives.
func UPILink(b Booking) string {
	if b.Policy.Currency != INR || b.Payee.UPIID == "" {
		return ""
	}
	return "upi://pay?pa=" + pctEscape(b.Payee.UPIID) +
		"&pn=" + pctEscape(b.Payee.UPIName) +
		"&am=" + Plain(b.DepositAsked) +
		"&cu=INR" +
		"&tn=" + pctEscape("Deposit "+b.Ref)
}
