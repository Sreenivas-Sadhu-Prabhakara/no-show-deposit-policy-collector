package deposit

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

var (
	day0  = time.Date(2027, 1, 5, 10, 0, 0, 0, time.Local)
	payee = Payee{Property: "Hill View Homestay", UPIID: "hillview@okbank", UPIName: "Asha Rao", GCashNumber: "09171234567", GCashName: "Ana Cruz"}
)

func at(days int) time.Time { return day0.AddDate(0, 0, days) }

// newBooked returns a ledger with policy v1 and booking B-0001 (₹10,000,
// deposit ₹2,500, check-in 20 Jan 2027).
func newBooked(t *testing.T) *Ledger {
	t.Helper()
	l := &Ledger{}
	if _, err := l.AddPolicy(roomsPolicy(), at(0)); err != nil {
		t.Fatal(err)
	}
	if _, err := l.AddBooking(BookingInput{PolicyVersion: 1, Guest: "Ravi K", Phone: "+91 98450 12345", CheckIn: "2027-01-20", Total: "10,000"}, payee, at(0)); err != nil {
		t.Fatal(err)
	}
	return l
}

func ok(t *testing.T) func(Entry, error) {
	return func(_ Entry, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
}

func view(t *testing.T, l *Ledger, now time.Time) View {
	t.Helper()
	v, err := l.View("B-0001", now)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func hasWarning(v View, part string) bool {
	for _, w := range v.Warnings {
		if strings.Contains(w, part) {
			return true
		}
	}
	return false
}

// Way 1: a policy changed after the guest agreed must not change their terms.
func TestLaterPolicyVersionDoesNotRewriteAnEarlierBooking(t *testing.T) {
	l := newBooked(t)
	v1 := view(t, l, at(0)).Booking.PolicyCode
	harsher := roomsPolicy()
	harsher.Tiers = []Tier{{14, 100}, {7, 0}}
	ok(t)(l.AddPolicy(harsher, at(1)))
	p2, _ := l.PolicyVersion(2)
	if _, err := l.AddConsent("B-0001", p2.Code(), "whatsapp", "AGREE", "2027-01-06", at(1)); err == nil {
		t.Fatal("a consent quoting version 2 was accepted for a booking sent version 1")
	}
	ok(t)(l.AddConsent("b-0001", strings.ToLower(v1), "whatsapp", "AGREE "+v1+" B-0001", "2027-01-06", at(1)))
	ok(t)(l.AddPayment("B-0001", "2,500", "upi", "412345678901", "2027-01-06", at(1)))
	ok(t)(l.SetOutcome("B-0001", Cancelled, "2027-01-11", at(6))) // 9 days ahead
	v := view(t, l, at(6))
	if v.Booking.PolicyCode != v1 || v.Settlement.Pct != 100 || v.Settlement.RefundDue != 250000 {
		t.Fatalf("settled under the wrong policy: %+v", v.Settlement)
	}
}

// Way 2: nothing reads as done that was not done.
func TestNothingReadsAsDoneThatWasNotDone(t *testing.T) {
	l := newBooked(t)
	v := view(t, l, at(0))
	if v.Sent || v.Stage != "prepared, not yet sent" {
		t.Fatalf("a prepared message reads as sent: %s", v.Stage)
	}
	if _, err := l.AddConsent("B-0001", v.Booking.PolicyCode, "whatsapp", " ", "2027-01-05", at(0)); err == nil {
		t.Fatal("a consent with no words of the guest's was accepted")
	}
	if _, err := l.AddConsent("B-0001", v.Booking.PolicyCode, "whatsapp", "ok", "2027-01-04", at(0)); err == nil {
		t.Fatal("a consent dated before the policy was prepared was accepted")
	}
	if _, err := l.AddConsent("B-0001", v.Booking.PolicyCode, "whatsapp", "ok", "2027-01-06", at(0)); err == nil {
		t.Fatal("a consent dated tomorrow was accepted")
	}
	if _, err := l.AddPayment("B-0001", "2500", "upi", "", "2027-01-05", at(0)); err == nil {
		t.Fatal("a UPI payment with no reference was accepted")
	}
	ok(t)(l.AddPayment("B-0001", "2500", "upi", "4123 4567 8901", "2027-01-05", at(0)))
	if _, err := l.AddPayment("B-0001", "2500", "upi", "412345678901", "2027-01-05", at(0)); err == nil {
		t.Fatal("the same UPI reference was counted twice")
	}
	v = view(t, l, at(0))
	if !hasWarning(v, "no consent") || !hasWarning(v, "no receipt") {
		t.Fatalf("payment without consent or receipt is not flagged: %v", v.Warnings)
	}
	if _, err := l.IssueReceipt(1, at(0)); err == nil {
		t.Fatal("a receipt was issued against a policy entry")
	}
	ok(t)(l.IssueReceipt(3, at(0)))
	if _, err := l.IssueReceipt(3, at(0)); err == nil {
		t.Fatal("a second receipt for one payment was issued")
	}
	r, err := l.Receipt(1, at(0))
	if err != nil || r.No != "R-0001" || r.Amount != "₹2,500.00" || r.Consent != nil {
		t.Fatalf("receipt %+v %v", r, err)
	}
	if _, err := l.AddRefund("B-0001", "100", "upi", "R1", "2027-01-05", at(0)); err == nil {
		t.Fatal("a refund before any outcome was accepted")
	}
	// Check-in passes with nothing recorded: say so.
	if v := view(t, l, at(16)); !hasWarning(v, "check-in date has passed") {
		t.Fatalf("past check-in with no outcome is silent: %v", v.Warnings)
	}
}

// Way 3: a refund owed is never shown as settled.
func TestOutstandingRefundIsLoud(t *testing.T) {
	l := newBooked(t)
	code := view(t, l, at(0)).Booking.PolicyCode
	ok(t)(l.AddConsent("B-0001", code, "sms", "AGREE", "2027-01-05", at(0)))
	ok(t)(l.AddPayment("B-0001", "2500", "gcash", "1009 123 456", "2027-01-05", at(0)))
	if _, err := l.SetOutcome("B-0001", NoShow, "2027-01-10", at(6)); err == nil {
		t.Fatal("a no-show before the check-in day was accepted")
	}
	ok(t)(l.SetOutcome("B-0001", Cancelled, "2027-01-15", at(10))) // 5 days: 50%
	if _, err := l.SetOutcome("B-0001", Stayed, "2027-01-20", at(15)); err == nil {
		t.Fatal("a second outcome was accepted without voiding the first")
	}
	v := view(t, l, at(10))
	if v.Stage != "refund owed" || v.Outstanding != 125000 || !hasWarning(v, "₹1,250.00") {
		t.Fatalf("%s %d %v", v.Stage, v.Outstanding, v.Warnings)
	}
	if _, err := l.AddRefund("B-0001", "2,500.01", "upi", "R9", "2027-01-15", at(10)); err == nil {
		t.Fatal("a refund above what was received was accepted")
	}
	ok(t)(l.AddRefund("B-0001", "1,250", "upi", "R9", "2027-01-15", at(10)))
	if v := view(t, l, at(10)); v.Stage != "settled" || v.Outstanding != 0 {
		t.Fatalf("%s %d", v.Stage, v.Outstanding)
	}
}

// Way 4: a correction recorded late gives the same totals as one recorded in
// order, and both rows stay visible.
func TestLateCorrectionMatchesInOrderEntry(t *testing.T) {
	right := newBooked(t)
	ok(t)(right.AddPayment("B-0001", "2,500", "upi", "U1", "2027-01-05", at(0)))
	ok(t)(right.SetOutcome("B-0001", Cancelled, "2027-01-15", at(10)))

	wrong := newBooked(t)
	ok(t)(wrong.AddPayment("B-0001", "25,000", "upi", "U1", "2027-01-05", at(0))) // typo
	ok(t)(wrong.IssueReceipt(3, at(0)))
	ok(t)(wrong.SetOutcome("B-0001", Cancelled, "2027-01-15", at(10)))
	ok(t)(wrong.VoidEntry(3, "typed 25,000 for 2,500", at(11)))
	ok(t)(wrong.AddPayment("B-0001", "2,500", "upi", "U1", "2027-01-05", at(11)))

	a, b := view(t, right, at(11)), view(t, wrong, at(11))
	if a.Paid != b.Paid || a.Settlement.RefundDue != b.Settlement.RefundDue || a.Settlement.Kept != b.Settlement.Kept {
		t.Fatalf("in order %+v, corrected late %+v", a.Settlement, b.Settlement)
	}
	var voidedPay, voidedReceipt bool
	for _, ln := range b.Lines {
		if ln.Kind == KindPayment && ln.VoidedBy != 0 {
			voidedPay = true
		}
		if ln.Kind == KindReceipt && ln.VoidedBy != 0 {
			voidedReceipt = true
		}
	}
	if !voidedPay || !voidedReceipt || len(b.Lines) != 4 {
		t.Fatalf("the voided payment and its receipt must stay visible, marked: %+v", b.Lines)
	}
	if r, _ := wrong.Receipt(1, at(11)); !r.Voided {
		t.Fatal("a receipt for a voided payment still prints as valid")
	}
	if _, err := wrong.VoidEntry(3, "again", at(11)); err == nil {
		t.Fatal("an entry was voided twice")
	}
	if _, err := wrong.VoidEntry(2, "booking", at(11)); err == nil {
		t.Fatal("a booking with live money against it was voided")
	}
}

// Way 5: an edited data file is detected and named, and blocks new entries.
func TestHashChainNamesTheEntryThatWasChanged(t *testing.T) {
	l := newBooked(t)
	ok(t)(l.AddPayment("B-0001", "2,500", "upi", "U1", "2027-01-05", at(0)))
	ok(t)(l.SetOutcome("B-0001", NoShow, "2027-01-20", at(15)))
	if i, why := l.Verify(); i != -1 {
		t.Fatal(why)
	}
	raw, _ := json.Marshal(l)
	edited := strings.Replace(string(raw), `"amount":250000`, `"amount":25000`, 1)
	var back Ledger
	if err := json.Unmarshal([]byte(edited), &back); err != nil {
		t.Fatal(err)
	}
	i, why := back.Verify()
	if i != 2 || !strings.Contains(why, "entry 3") {
		t.Fatalf("got %d %q; want the third entry named", i, why)
	}
	if _, err := back.AddPayment("B-0001", "1", "cash", "", "2027-01-05", at(15)); err == nil {
		t.Fatal("a broken register accepted a new entry")
	}
	back = Ledger{}
	_ = json.Unmarshal(raw, &back)
	back.Entries = back.Entries[1:]
	if i, _ := back.Verify(); i != 0 {
		t.Fatal("a register with its first entry removed verifies")
	}
	back = Ledger{}
	_ = json.Unmarshal(raw, &back)
	back.Entries[1].V = "nsdpc-entry-v9"
	if i, _ := back.Verify(); i != 1 {
		t.Fatal("an unknown entry version verifies")
	}
}

func TestBookingRefusals(t *testing.T) {
	l := &Ledger{}
	ok(t)(l.AddPolicy(roomsPolicy(), at(0)))
	in := BookingInput{PolicyVersion: 1, Guest: "Ravi", Phone: "+919845012345", CheckIn: "2027-01-20", Total: "10000"}
	for name, mutate := range map[string]func(*BookingInput){
		"no country code":   func(b *BookingInput) { b.Phone = "9845012345" },
		"past check-in":     func(b *BookingInput) { b.CheckIn = "2027-01-04" },
		"comma as decimal":  func(b *BookingInput) { b.Total = "100,50" },
		"unknown policy":    func(b *BookingInput) { b.PolicyVersion = 7 },
		"deposit rounds to": func(b *BookingInput) { b.Total = "0.03" },
	} {
		b := in
		mutate(&b)
		if _, err := l.AddBooking(b, payee, at(0)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := l.AddBooking(in, Payee{Property: "X", GCashNumber: "09171234567", GCashName: "A"}, at(0)); err == nil {
		t.Error("a rupee booking with no UPI ID was accepted")
	}
	ok(t)(l.VoidEntry(1, "withdrawn", at(0)))
	if _, err := l.AddBooking(in, payee, at(0)); err == nil {
		t.Error("a booking under a withdrawn policy was accepted")
	}
}

func TestMessageAndLinks(t *testing.T) {
	l := newBooked(t)
	v := view(t, l, at(0))
	if v.Booking.DepositAsked != 250000 || v.Booking.Phone != "+919845012345" {
		t.Fatalf("%+v", v.Booking)
	}
	for _, want := range []string{"₹2,500.00", "hillview@okbank", "AGREE " + v.Booking.PolicyCode + " B-0001", "Cancel 2 to 6 days"} {
		if !strings.Contains(v.Message, want) {
			t.Errorf("message lacks %q", want)
		}
	}
	if !strings.HasPrefix(v.WhatsApp, "https://wa.me/919845012345?text=Hello%20Ravi") || strings.Contains(v.WhatsApp, "+") {
		t.Errorf("whatsapp link %s", v.WhatsApp)
	}
	if v.UPI != "upi://pay?pa=hillview%40okbank&pn=Asha%20Rao&am=2500.00&cu=INR&tn=Deposit%20B-0001" {
		t.Errorf("upi link %s", v.UPI)
	}
}

func TestPayeeValidation(t *testing.T) {
	for _, p := range []Payee{
		{Property: "x", UPIID: "no-at-sign", UPIName: "A"},
		{Property: "x", UPIID: "a@bank"},
		{Property: "x", GCashNumber: "9171234567", GCashName: "A"},
		{Property: "x", GCashNumber: "0917 123 4567"},
	} {
		if err := p.Validate(); err == nil {
			t.Errorf("%+v accepted", p)
		}
	}
	p := Payee{Property: "x", GCashNumber: "0917-123-4567", GCashName: "A"}
	if err := p.Validate(); err != nil || p.GCashNumber != "09171234567" {
		t.Fatalf("%v %s", err, p.GCashNumber)
	}
}

// Review: refunding more than the policy requires must not read "refund owed",
// or the owner may pay the guest a second time.
func TestOverRefundIsNotShownAsOwed(t *testing.T) {
	l := newBooked(t)
	ok(t)(l.AddPayment("B-0001", "2,500", "upi", "U1", "2027-01-05", at(0)))
	ok(t)(l.SetOutcome("B-0001", Cancelled, "2027-01-15", at(10))) // 5 days: 50% = ₹1,250 due
	ok(t)(l.AddRefund("B-0001", "2,500", "upi", "R1", "2027-01-15", at(10)))
	v := view(t, l, at(10))
	if v.Stage == "refund owed" || v.Stage != "refunded more than owed" || v.Outstanding != -125000 || !hasWarning(v, "₹1,250.00 more than the policy requires") {
		t.Fatalf("%s %d %v", v.Stage, v.Outstanding, v.Warnings)
	}
}

// Review: a stay after a refund (an outcome corrected late) credits only what
// the property still holds, not the whole deposit again.
func TestStayAfterRefundCreditsOnlyWhatIsHeld(t *testing.T) {
	l := newBooked(t)
	ok(t)(l.AddPayment("B-0001", "2,500", "upi", "U1", "2027-01-05", at(0)))
	cancel, err := l.SetOutcome("B-0001", Cancelled, "2027-01-15", at(10))
	ok(t)(cancel, err)
	ok(t)(l.AddRefund("B-0001", "1,250", "upi", "R1", "2027-01-15", at(10)))
	ok(t)(l.VoidEntry(cancel.Seq, "guest came after all", at(15)))
	if v := view(t, l, at(15)); v.Settlement != nil || !hasWarning(v, "Refunds of ₹1,250.00 are recorded but no outcome stands") {
		t.Fatalf("a refund with no outcome is silent: %v", v.Warnings)
	}
	ok(t)(l.SetOutcome("B-0001", Stayed, "2027-01-20", at(15)))
	v := view(t, l, at(15))
	if v.Settlement.AppliedToBill != 125000 || v.Outstanding != 0 || v.Stage != "settled" {
		t.Fatalf("applied %d, outstanding %d, %s", v.Settlement.AppliedToBill, v.Outstanding, v.Stage)
	}
}

// Review: the printed sheet a guest signs in person is drawn from the view; it
// must carry the booking's own policy wording (it was empty before).
func TestViewCarriesTheBookingsPolicyWording(t *testing.T) {
	l := newBooked(t)
	later := roomsPolicy()
	later.LateRefundPct = 10
	ok(t)(l.AddPolicy(later, at(1)))
	v := view(t, l, at(1))
	want := strings.Join(v.Booking.Policy.Lines(), "\n")
	if len(v.PolicyLines) < 5 || strings.Join(v.PolicyLines, "\n") != want || v.Booking.Policy.Version != 1 {
		t.Fatalf("sheet lines %q", v.PolicyLines)
	}
}
