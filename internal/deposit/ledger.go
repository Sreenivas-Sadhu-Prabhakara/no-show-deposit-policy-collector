package deposit

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// EntryVersion tags the canonical form an entry is hashed under. A later
// version adds its own tag; entries keep hashing under the tag they carry.
const EntryVersion = "nsdpc-entry-v1"

// Entry kinds.
const (
	KindPolicy  = "policy"
	KindBooking = "booking"
	KindSent    = "sent"
	KindConsent = "consent"
	KindPayment = "payment"
	KindReceipt = "receipt"
	KindOutcome = "outcome"
	KindRefund  = "refund"
	KindVoid    = "void"
)

// Booking is a deposit request as it was prepared, with a copy of the policy
// and the payee details it was prepared under.
type Booking struct {
	Ref          string `json:"ref"`
	Guest        string `json:"guest"`
	Phone        string `json:"phone"`
	CheckIn      string `json:"checkIn"`
	Total        int64  `json:"total"`
	DepositAsked int64  `json:"depositAsked"`
	Policy       Policy `json:"policy"`
	PolicyCode   string `json:"policyCode"`
	Payee        Payee  `json:"payee"`
}

// Event carries what the owner records about a booking. On is the date the
// owner says it happened; it is their assertion, kept apart from the entry's
// RecordedAt, which is this machine's clock.
type Event struct {
	On        string `json:"on"`
	Channel   string `json:"channel,omitempty"`
	Code      string `json:"code,omitempty"`
	Words     string `json:"words,omitempty"`
	Amount    int64  `json:"amount,omitempty"`
	Method    string `json:"method,omitempty"`
	Reference string `json:"reference,omitempty"`
	Outcome   string `json:"outcome,omitempty"`
	Note      string `json:"note,omitempty"`
}

// Receipt is a numbered acknowledgement of one payment.
type Receipt struct {
	No      int `json:"no"`
	Payment int `json:"payment"` // Seq of the payment entry
}

// Void supersedes an earlier entry. Both stay in the register.
type Void struct {
	Target int    `json:"target"`
	Reason string `json:"reason"`
}

// Entry is one line of the append-only register.
type Entry struct {
	V          string   `json:"v"`
	Seq        int      `json:"seq"`
	Kind       string   `json:"kind"`
	RecordedAt string   `json:"recordedAt"`
	Ref        string   `json:"ref,omitempty"`
	Policy     *Policy  `json:"policy,omitempty"`
	Booking    *Booking `json:"booking,omitempty"`
	Event      *Event   `json:"event,omitempty"`
	Receipt    *Receipt `json:"receipt,omitempty"`
	Void       *Void    `json:"void,omitempty"`
	Prev       string   `json:"prev"`
	Hash       string   `json:"hash"`
}

func entryHash(e Entry) (string, error) {
	if e.V != EntryVersion {
		return "", fmt.Errorf("entry %d has unknown version %q", e.Seq, e.V)
	}
	e.Hash = ""
	raw, err := json.Marshal(e)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(append([]byte(EntryVersion+"\n"), raw...))
	return hex.EncodeToString(sum[:]), nil
}

// Ledger is the register. There is no method that edits or removes an entry.
type Ledger struct {
	Entries []Entry `json:"entries"`
}

// Verify re-walks the hash chain. It returns -1 when every entry holds, or
// the index of the first entry that does not, with the reason.
func (l *Ledger) Verify() (int, string) {
	prev := ""
	for i, e := range l.Entries {
		if e.Seq != i+1 {
			return i, fmt.Sprintf("entry %d carries number %d", i+1, e.Seq)
		}
		if e.Prev != prev {
			return i, fmt.Sprintf("entry %d does not follow from entry %d", i+1, i)
		}
		h, err := entryHash(e)
		if err != nil {
			return i, err.Error()
		}
		if h != e.Hash {
			return i, fmt.Sprintf("entry %d was changed after it was recorded", i+1)
		}
		prev = e.Hash
	}
	return -1, ""
}

func (l *Ledger) append(e Entry, now time.Time) (Entry, error) {
	if at, why := l.Verify(); at >= 0 {
		return Entry{}, fmt.Errorf("the register fails its check (%s); nothing more can be recorded until it is restored from a backup", why)
	}
	e.V = EntryVersion
	e.Seq = len(l.Entries) + 1
	e.RecordedAt = now.Format(time.RFC3339)
	if n := len(l.Entries); n > 0 {
		e.Prev = l.Entries[n-1].Hash
	}
	h, err := entryHash(e)
	if err != nil {
		return Entry{}, err
	}
	e.Hash = h
	l.Entries = append(l.Entries, e)
	return e, nil
}

func (l *Ledger) voided() map[int]Entry {
	out := map[int]Entry{}
	for _, e := range l.Entries {
		if e.Kind == KindVoid {
			out[e.Void.Target] = e
		}
	}
	return out
}

// AddPolicy records a new policy version.
func (l *Ledger) AddPolicy(p Policy, now time.Time) (Entry, error) {
	if err := p.Validate(); err != nil {
		return Entry{}, err
	}
	p.Version = 1
	for _, e := range l.Entries {
		if e.Kind == KindPolicy {
			p.Version++
		}
	}
	return l.append(Entry{Kind: KindPolicy, Policy: &p}, now)
}

// PolicyVersion finds a live policy version.
func (l *Ledger) PolicyVersion(v int) (Policy, error) {
	void := l.voided()
	for _, e := range l.Entries {
		if e.Kind == KindPolicy && e.Policy.Version == v {
			if _, gone := void[e.Seq]; gone {
				return Policy{}, fmt.Errorf("policy version %d was withdrawn", v)
			}
			return *e.Policy, nil
		}
	}
	return Policy{}, fmt.Errorf("there is no policy version %d", v)
}

// BookingInput is what the owner types to prepare a request.
type BookingInput struct {
	PolicyVersion int    `json:"policyVersion"`
	Guest         string `json:"guest"`
	Phone         string `json:"phone"`
	CheckIn       string `json:"checkIn"`
	Total         string `json:"total"`
}

func localDate(t time.Time) string { return t.Format("2006-01-02") }

// AddBooking prepares a deposit request under one policy version.
func (l *Ledger) AddBooking(in BookingInput, payee Payee, now time.Time) (Entry, error) {
	p, err := l.PolicyVersion(in.PolicyVersion)
	if err != nil {
		return Entry{}, err
	}
	if why := payee.ReadyFor(p.Currency); why != "" {
		return Entry{}, fmt.Errorf("%s", why)
	}
	b := Booking{Guest: strings.TrimSpace(in.Guest), Policy: p, PolicyCode: p.Code(), Payee: payee}
	if b.Guest == "" {
		return Entry{}, fmt.Errorf("give the guest's name")
	}
	if b.Phone, err = NormalisePhone(in.Phone); err != nil {
		return Entry{}, err
	}
	ci, err := ParseDate(in.CheckIn)
	if err != nil {
		return Entry{}, err
	}
	if b.CheckIn = localDate(ci); b.CheckIn < localDate(now) {
		return Entry{}, fmt.Errorf("check-in %s is already past (today is %s)", b.CheckIn, localDate(now))
	}
	if b.Total, err = ParseAmount(in.Total); err != nil {
		return Entry{}, fmt.Errorf("booking total: %w", err)
	}
	if b.DepositAsked, err = p.DepositFor(b.Total); err != nil {
		return Entry{}, err
	}
	n := 1
	for _, e := range l.Entries {
		if e.Kind == KindBooking {
			n++
		}
	}
	b.Ref = fmt.Sprintf("B-%04d", n)
	return l.append(Entry{Kind: KindBooking, Ref: b.Ref, Booking: &b}, now)
}

func (l *Ledger) booking(ref string) (Entry, error) {
	ref = strings.ToUpper(strings.TrimSpace(ref))
	for _, e := range l.Entries {
		if e.Kind == KindBooking && e.Ref == ref {
			if _, gone := l.voided()[e.Seq]; gone {
				return Entry{}, fmt.Errorf("booking %s was voided", ref)
			}
			return e, nil
		}
	}
	return Entry{}, fmt.Errorf("there is no booking %s", ref)
}

// assertedDate checks a date the owner says something happened on: never in
// the future, never before notBefore when that is given.
func assertedDate(s, what string, now time.Time, notBefore string) (string, error) {
	d, err := ParseDate(s)
	if err != nil {
		return "", fmt.Errorf("%s: %w", what, err)
	}
	ds := localDate(d)
	if ds > localDate(now) {
		return "", fmt.Errorf("%s %s is in the future (today is %s)", what, ds, localDate(now))
	}
	if notBefore != "" && ds < notBefore {
		return "", fmt.Errorf("%s %s is before %s", what, ds, notBefore)
	}
	return ds, nil
}

var channels = map[string]bool{"whatsapp": true, "sms": true, "email": true, "in-person": true, "phone": true, "other": true}

// MarkSent records that the owner says they sent the message.
func (l *Ledger) MarkSent(ref, channel, on string, now time.Time) (Entry, error) {
	b, err := l.booking(ref)
	if err != nil {
		return Entry{}, err
	}
	if !channels[channel] {
		return Entry{}, fmt.Errorf("unknown channel %q", channel)
	}
	on, err = assertedDate(on, "sent on", now, localDate(mustTime(b.RecordedAt)))
	if err != nil {
		return Entry{}, err
	}
	return l.append(Entry{Kind: KindSent, Ref: b.Ref, Event: &Event{On: on, Channel: channel}}, now)
}

func mustTime(s string) time.Time { t, _ := time.Parse(time.RFC3339, s); return t }

func normCode(s string) string {
	return strings.ToUpper(strings.Join(strings.Fields(s), ""))
}

// AddConsent records the guest's agreement to the exact policy they were sent.
// The code they quoted must be the booking's policy code.
func (l *Ledger) AddConsent(ref, code, channel, words, on string, now time.Time) (Entry, error) {
	b, err := l.booking(ref)
	if err != nil {
		return Entry{}, err
	}
	if !channels[channel] {
		return Entry{}, fmt.Errorf("unknown channel %q", channel)
	}
	if normCode(code) != normCode(b.Booking.PolicyCode) {
		return Entry{}, fmt.Errorf("the guest quoted %q but booking %s was sent policy %s; a consent to a different text is not a consent to this one", strings.TrimSpace(code), b.Ref, b.Booking.PolicyCode)
	}
	words = strings.TrimSpace(words)
	if words == "" {
		return Entry{}, fmt.Errorf("copy in the guest's own words (their reply, or what they signed)")
	}
	on, err = assertedDate(on, "agreed on", now, localDate(mustTime(b.RecordedAt)))
	if err != nil {
		return Entry{}, err
	}
	return l.append(Entry{Kind: KindConsent, Ref: b.Ref, Event: &Event{On: on, Channel: channel, Code: b.Booking.PolicyCode, Words: words}}, now)
}

var methods = map[string]bool{"upi": true, "gcash": true, "bank": true, "cash": true, "card": true}

func normRef(s string) string {
	return strings.ToUpper(strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '-' }), ""))
}

func (l *Ledger) money(kind, ref, amount, method, reference, on string, now time.Time) (Entry, int64, error) {
	b, err := l.booking(ref)
	if err != nil {
		return Entry{}, 0, err
	}
	a, err := ParseAmount(amount)
	if err != nil {
		return Entry{}, 0, err
	}
	if a == 0 {
		return Entry{}, 0, fmt.Errorf("an amount of zero records nothing")
	}
	if !methods[method] {
		return Entry{}, 0, fmt.Errorf("unknown method %q", method)
	}
	reference = strings.TrimSpace(reference)
	if method != "cash" && reference == "" {
		return Entry{}, 0, fmt.Errorf("copy in the %s reference number; without it the payment cannot be traced", strings.ToUpper(method))
	}
	if reference != "" {
		void := l.voided()
		for _, e := range l.Entries {
			if (e.Kind == KindPayment || e.Kind == KindRefund) && normRef(e.Event.Reference) == normRef(reference) {
				if _, gone := void[e.Seq]; !gone {
					return Entry{}, 0, fmt.Errorf("reference %s is already recorded on entry %d (%s %s); the same money cannot be counted twice", reference, e.Seq, e.Kind, e.Ref)
				}
			}
		}
	}
	on, err = assertedDate(on, kind+" on", now, "")
	if err != nil {
		return Entry{}, 0, err
	}
	return Entry{Kind: kind, Ref: b.Ref, Event: &Event{On: on, Amount: a, Method: method, Reference: reference}}, a, nil
}

// AddPayment records a deposit the owner says they received. The tool cannot
// see the owner's bank or wallet; it records their word and the reference.
func (l *Ledger) AddPayment(ref, amount, method, reference, on string, now time.Time) (Entry, error) {
	e, _, err := l.money(KindPayment, ref, amount, method, reference, on, now)
	if err != nil {
		return Entry{}, err
	}
	return l.append(e, now)
}

// IssueReceipt numbers an acknowledgement for one live payment.
func (l *Ledger) IssueReceipt(paymentSeq int, now time.Time) (Entry, error) {
	if paymentSeq < 1 || paymentSeq > len(l.Entries) || l.Entries[paymentSeq-1].Kind != KindPayment {
		return Entry{}, fmt.Errorf("entry %d is not a payment", paymentSeq)
	}
	pay := l.Entries[paymentSeq-1]
	void := l.voided()
	if _, gone := void[paymentSeq]; gone {
		return Entry{}, fmt.Errorf("payment %d was voided; it cannot be acknowledged", paymentSeq)
	}
	if _, err := l.booking(pay.Ref); err != nil {
		return Entry{}, err
	}
	n := 1
	for _, e := range l.Entries {
		if e.Kind == KindReceipt {
			if _, gone := void[e.Seq]; !gone && e.Receipt.Payment == paymentSeq {
				return Entry{}, fmt.Errorf("payment %d already has receipt R-%04d; print that one again", paymentSeq, e.Receipt.No)
			}
			n++
		}
	}
	return l.append(Entry{Kind: KindReceipt, Ref: pay.Ref, Receipt: &Receipt{No: n, Payment: paymentSeq}}, now)
}

// SetOutcome records how the booking ended. on is the date the guest gave
// notice for a cancellation, or the check-in day for a stay or no-show.
func (l *Ledger) SetOutcome(ref, outcome, on string, now time.Time) (Entry, error) {
	b, err := l.booking(ref)
	if err != nil {
		return Entry{}, err
	}
	if outcome != Cancelled && outcome != NoShow && outcome != Stayed {
		return Entry{}, fmt.Errorf("unknown outcome %q", outcome)
	}
	void := l.voided()
	for _, e := range l.Entries {
		if e.Kind == KindOutcome && e.Ref == b.Ref {
			if _, gone := void[e.Seq]; !gone {
				return Entry{}, fmt.Errorf("booking %s already has an outcome (entry %d); void it first to change it", b.Ref, e.Seq)
			}
		}
	}
	notBefore := ""
	what := "notice of cancellation given on"
	if outcome != Cancelled {
		notBefore, what = b.Booking.CheckIn, "the day of the "+map[string]string{NoShow: "no-show", Stayed: "stay"}[outcome]
	}
	on, err = assertedDate(on, what, now, notBefore)
	if err != nil {
		return Entry{}, err
	}
	return l.append(Entry{Kind: KindOutcome, Ref: b.Ref, Event: &Event{On: on, Outcome: outcome}}, now)
}

// AddRefund records money the owner says they paid back. It needs an outcome,
// and can never exceed what was received.
func (l *Ledger) AddRefund(ref, amount, method, reference, on string, now time.Time) (Entry, error) {
	e, a, err := l.money(KindRefund, ref, amount, method, reference, on, now)
	if err != nil {
		return Entry{}, err
	}
	v, err := l.View(e.Ref, now)
	if err != nil {
		return Entry{}, err
	}
	if v.Settlement == nil {
		return Entry{}, fmt.Errorf("record how booking %s ended before recording a refund", e.Ref)
	}
	if v.Refunded+a > v.Paid {
		return Entry{}, fmt.Errorf("refunds would total %s, more than the %s received", FormatAmount(v.Refunded+a, v.Booking.Policy.Currency), FormatAmount(v.Paid, v.Booking.Policy.Currency))
	}
	return l.append(e, now)
}

// VoidEntry supersedes an earlier entry with a reason. The original stays.
func (l *Ledger) VoidEntry(target int, reason string, now time.Time) (Entry, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return Entry{}, fmt.Errorf("say why the entry is being voided")
	}
	if target < 1 || target > len(l.Entries) {
		return Entry{}, fmt.Errorf("there is no entry %d", target)
	}
	t := l.Entries[target-1]
	void := l.voided()
	if t.Kind == KindVoid {
		return Entry{}, fmt.Errorf("entry %d is itself a void; record the right entry again instead", target)
	}
	if v, gone := void[target]; gone {
		return Entry{}, fmt.Errorf("entry %d was already voided by entry %d", target, v.Seq)
	}
	if t.Kind == KindBooking {
		for _, e := range l.Entries {
			if (e.Kind == KindPayment || e.Kind == KindRefund) && e.Ref == t.Ref {
				if _, gone := void[e.Seq]; !gone {
					return Entry{}, fmt.Errorf("booking %s has money recorded against it (entry %d); void that first, or record an outcome", t.Ref, e.Seq)
				}
			}
		}
	}
	return l.append(Entry{Kind: KindVoid, Ref: t.Ref, Void: &Void{Target: target, Reason: reason}}, now)
}
