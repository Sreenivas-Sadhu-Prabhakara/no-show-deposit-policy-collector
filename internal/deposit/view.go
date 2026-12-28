package deposit

import (
	"fmt"
	"sort"
	"time"
)

// Line is one recorded entry as it bears on a booking, with whether a later
// entry voided it.
type Line struct {
	Entry
	VoidedBy  int    `json:"voidedBy,omitempty"`
	VoidWhy   string `json:"voidWhy,omitempty"`
	ReceiptNo int    `json:"receiptNo,omitempty"` // for a payment: its live receipt
}

// View is a booking replayed from the register. Nothing in it is stored.
type View struct {
	Booking     Booking     `json:"booking"`
	PolicyLines []string    `json:"policyLines"` // the snapshot's wording, for the sheet the guest signs
	Seq         int         `json:"seq"`
	RecordedAt  string      `json:"recordedAt"`
	Voided      bool        `json:"voided"`
	Message     string      `json:"message"`
	WhatsApp    string      `json:"whatsapp"`
	SMS         string      `json:"sms"`
	UPI         string      `json:"upi,omitempty"`
	Lines       []Line      `json:"lines"`
	Sent        bool        `json:"sent"`
	Consented   bool        `json:"consented"`
	Paid        int64       `json:"paid"`
	Refunded    int64       `json:"refunded"`
	Unreceipted int         `json:"unreceipted"`
	Outcome     *Line       `json:"outcome,omitempty"`
	Settlement  *Settlement `json:"settlement,omitempty"`
	Outstanding int64       `json:"refundOutstanding"`
	Warnings    []string    `json:"warnings"`
	Stage       string      `json:"stage"`
}

// Views replays every booking, newest first.
func (l *Ledger) Views(now time.Time) []View {
	var out []View
	for _, e := range l.Entries {
		if e.Kind == KindBooking {
			out = append(out, l.replay(e, now))
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Seq > out[j].Seq })
	return out
}

// View replays one booking.
func (l *Ledger) View(ref string, now time.Time) (View, error) {
	for _, e := range l.Entries {
		if e.Kind == KindBooking && e.Ref == ref {
			return l.replay(e, now), nil
		}
	}
	return View{}, fmt.Errorf("there is no booking %s", ref)
}

func (l *Ledger) replay(be Entry, now time.Time) View {
	b := *be.Booking
	cur := b.Policy.Currency
	msg := Message(b)
	v := View{Booking: b, PolicyLines: b.Policy.Lines(), Seq: be.Seq, RecordedAt: be.RecordedAt, Message: msg,
		WhatsApp: WhatsAppLink(b.Phone, msg), SMS: SMSLink(b.Phone, msg), UPI: UPILink(b),
		Lines: []Line{}, Warnings: []string{}}
	void := l.voided()
	if ve, gone := void[be.Seq]; gone {
		v.Voided = true
		v.Stage = "voided"
		v.Warnings = append(v.Warnings, fmt.Sprintf("This booking was voided by entry %d: %s", ve.Seq, ve.Void.Reason))
	}
	receiptFor := map[int]int{}
	for _, e := range l.Entries {
		if e.Kind == KindReceipt {
			if _, gone := void[e.Seq]; !gone {
				if _, payGone := void[e.Receipt.Payment]; !payGone {
					receiptFor[e.Receipt.Payment] = e.Receipt.No
				}
			}
		}
	}
	for _, e := range l.Entries {
		if e.Ref != b.Ref || e.Kind == KindBooking || e.Kind == KindVoid {
			continue
		}
		ln := Line{Entry: e}
		if ve, gone := void[e.Seq]; gone {
			ln.VoidedBy, ln.VoidWhy = ve.Seq, ve.Void.Reason
		}
		if e.Kind == KindReceipt && ln.VoidedBy == 0 {
			if pv, payGone := void[e.Receipt.Payment]; payGone {
				ln.VoidedBy, ln.VoidWhy = pv.Seq, fmt.Sprintf("the payment it acknowledges (entry %d) was voided", e.Receipt.Payment)
			}
		}
		if e.Kind == KindPayment {
			ln.ReceiptNo = receiptFor[e.Seq]
		}
		v.Lines = append(v.Lines, ln)
		if ln.VoidedBy != 0 {
			continue
		}
		switch e.Kind {
		case KindSent:
			v.Sent = true
		case KindConsent:
			v.Consented = true
		case KindPayment:
			v.Paid += e.Event.Amount
			if ln.ReceiptNo == 0 {
				v.Unreceipted++
			}
		case KindRefund:
			v.Refunded += e.Event.Amount
		case KindOutcome:
			o := ln
			v.Outcome = &o
		}
	}
	if v.Outcome != nil {
		s, err := b.Policy.Settle(b.DepositAsked, v.Paid, b.CheckIn, v.Outcome.Event.Outcome, v.Outcome.Event.On)
		if err != nil {
			v.Warnings = append(v.Warnings, "The settlement could not be worked out: "+err.Error())
		} else {
			v.Outstanding = s.RefundDue - v.Refunded
			if s.Outcome == Stayed { // money already handed back is not also taken off the bill
				s.AppliedToBill, v.Outstanding = max(0, s.Paid-v.Refunded), 0
			}
			v.Settlement = &s
		}
	}
	if v.Voided {
		return v
	}
	f := func(m int64) string { return FormatAmount(m, cur) }
	switch {
	case v.Paid > 0 && !v.Consented:
		v.Warnings = append(v.Warnings, "Money is recorded but no consent to the policy is logged. Paying is not agreeing: the policy may not bind this guest.")
	}
	if v.Paid > 0 && v.Paid < b.DepositAsked {
		v.Warnings = append(v.Warnings, fmt.Sprintf("Received %s of the %s deposit asked: short by %s.", f(v.Paid), f(b.DepositAsked), f(b.DepositAsked-v.Paid)))
	}
	if v.Paid > b.DepositAsked {
		v.Warnings = append(v.Warnings, fmt.Sprintf("Received %s, which is %s above the deposit asked. The policy does not let you keep the extra if the guest cancels or does not arrive.", f(v.Paid), f(v.Paid-b.DepositAsked)))
	}
	if v.Unreceipted > 0 {
		v.Warnings = append(v.Warnings, fmt.Sprintf("%d payment(s) have no receipt issued yet.", v.Unreceipted))
	}
	if v.Refunded > v.Paid {
		v.Warnings = append(v.Warnings, fmt.Sprintf("Refunds (%s) exceed the money now recorded as received (%s): a payment was voided after a refund. Check both.", f(v.Refunded), f(v.Paid)))
	}
	if v.Settlement != nil {
		switch {
		case v.Outstanding > 0:
			v.Warnings = append(v.Warnings, fmt.Sprintf("Refund still owed to the guest under the policy they agreed to: %s.", f(v.Outstanding)))
		case v.Outstanding < 0:
			v.Warnings = append(v.Warnings, fmt.Sprintf("You have refunded %s more than the policy requires.", f(-v.Outstanding)))
		}
	} else {
		if v.Refunded > 0 {
			v.Warnings = append(v.Warnings, fmt.Sprintf("Refunds of %s are recorded but no outcome stands, so nothing says they were due. Record how the booking ended.", f(v.Refunded)))
		}
		if localDate(now) > b.CheckIn {
			v.Warnings = append(v.Warnings, "The check-in date has passed and no outcome is recorded. Record whether the guest stayed, cancelled or did not arrive.")
		}
	}
	switch {
	case v.Settlement != nil && v.Outstanding == 0:
		v.Stage = "settled"
	case v.Settlement != nil && v.Outstanding < 0:
		v.Stage = "refunded more than owed"
	case v.Settlement != nil:
		v.Stage = "refund owed"
	case v.Paid > 0:
		v.Stage = "deposit recorded"
	case v.Consented:
		v.Stage = "agreed, awaiting deposit"
	case v.Sent:
		v.Stage = "marked sent"
	default:
		v.Stage = "prepared, not yet sent"
	}
	return v
}

// ReceiptView is everything a printed acknowledgement shows.
type ReceiptView struct {
	No         string   `json:"no"`
	Voided     bool     `json:"voided"`
	VoidWhy    string   `json:"voidWhy,omitempty"`
	IssuedAt   string   `json:"issuedAt"`
	Booking    Booking  `json:"booking"`
	Payment    Event    `json:"payment"`
	PaymentRec string   `json:"paymentRecordedAt"`
	Amount     string   `json:"amount"`
	Consent    *Event   `json:"consent,omitempty"`
	Lines      []string `json:"policyLines"`
}

// Receipt assembles a receipt for printing, by its number.
func (l *Ledger) Receipt(no int, now time.Time) (ReceiptView, error) {
	for _, e := range l.Entries {
		if e.Kind != KindReceipt || e.Receipt.No != no {
			continue
		}
		pay := l.Entries[e.Receipt.Payment-1]
		v, err := l.View(e.Ref, now)
		if err != nil {
			return ReceiptView{}, err
		}
		r := ReceiptView{No: fmt.Sprintf("R-%04d", no), IssuedAt: e.RecordedAt, Booking: v.Booking, Payment: *pay.Event,
			PaymentRec: pay.RecordedAt, Amount: FormatAmount(pay.Event.Amount, v.Booking.Policy.Currency), Lines: v.Booking.Policy.Lines()}
		for _, ln := range v.Lines {
			if ln.Seq == e.Seq && ln.VoidedBy != 0 {
				r.Voided, r.VoidWhy = true, ln.VoidWhy
			}
			if ln.Kind == KindConsent && ln.VoidedBy == 0 && r.Consent == nil {
				c := *ln.Event
				r.Consent = &c
			}
		}
		if v.Voided {
			r.Voided, r.VoidWhy = true, "the booking was voided"
		}
		return r, nil
	}
	return ReceiptView{}, fmt.Errorf("there is no receipt R-%04d", no)
}
