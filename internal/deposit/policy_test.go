package deposit

import (
	"strings"
	"testing"
)

func roomsPolicy() Policy {
	return Policy{Name: "Rooms", Currency: INR, DepositMode: DepositPercent, DepositPct: 25,
		Tiers: []Tier{{MinDays: 2, RefundPct: 50}, {MinDays: 7, RefundPct: 100}}, LateRefundPct: 0, NoShowRefundPct: 0}
}

func TestValidateRefusesSelfContradictingPolicies(t *testing.T) {
	bad := []func(*Policy){
		func(p *Policy) { p.Tiers = []Tier{{7, 50}, {2, 100}} }, // cancelling later refunds more
		func(p *Policy) { p.Tiers = []Tier{{7, 100}, {7, 50}} }, // duplicate step
		func(p *Policy) { p.LateRefundPct = 60 },                // late beats the last step
		func(p *Policy) { p.NoShowRefundPct = 10 },              // no-show beats late cancel
		func(p *Policy) { p.DepositPct = 0 },                    // no deposit
		func(p *Policy) { p.DepositMode = DepositFixed },        // fixed with no amount
		func(p *Policy) { p.Currency = "USD" },                  // unknown currency
		func(p *Policy) { p.Tiers = []Tier{{0, 100}} },          // a 0-day step is the late rule
		func(p *Policy) { p.Name = " " },                        // unnamed
		func(p *Policy) { p.Tiers[0].RefundPct = 101 },          // over 100%
	}
	for i, mutate := range bad {
		p := roomsPolicy()
		mutate(&p)
		if err := p.Validate(); err == nil {
			t.Errorf("case %d: policy %+v was accepted", i, p)
		}
	}
	p := roomsPolicy()
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if p.Tiers[0].MinDays != 7 {
		t.Fatal("tiers must be sorted longest notice first")
	}
}

func TestLinesStateEveryRangeWithoutGaps(t *testing.T) {
	p := roomsPolicy()
	_ = p.Validate()
	got := strings.Join(p.Lines(), "\n")
	for _, want := range []string{
		"Deposit to hold the booking: 25% of the booking total, rounded down to the paisa.",
		"Cancel 7 days or more before check-in: 100% of the deposit refunded.",
		"Cancel 2 to 6 days before check-in: 50% of the deposit refunded.",
		"Cancel less than 2 days before check-in, on the check-in day or later: 0% of the deposit refunded.",
		"No-show (you neither arrive nor cancel): 0% of the deposit refunded.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("policy text lacks %q:\n%s", want, got)
		}
	}
	single := Policy{Name: "x", Currency: PHP, DepositMode: DepositFixed, DepositFixed: 50000, Tiers: []Tier{{3, 100}, {2, 50}}}
	if err := single.Validate(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(single.Lines(), "\n"), "Cancel 2 days before check-in: 50%") {
		t.Errorf("a one-day range must read as one day: %v", single.Lines())
	}
}

func TestCodeChangesWithAnyWordOfThePolicy(t *testing.T) {
	a := roomsPolicy()
	_ = a.Validate()
	a.Version = 1
	b := a
	b.Tiers = []Tier{{7, 100}, {2, 40}}
	c := a
	c.Extra = "Pets not allowed."
	if a.Code() == b.Code() || a.Code() == c.Code() {
		t.Fatal("a policy with different words must carry a different code")
	}
	if !strings.HasPrefix(a.Code(), "P1-") || len(a.Code()) != 9 {
		t.Fatalf("code %q", a.Code())
	}
}

func TestSettleDayBoundaries(t *testing.T) {
	p := roomsPolicy()
	_ = p.Validate()
	checkIn := "2027-01-20"
	cases := []struct {
		notice string
		days   int
		pct    int
	}{
		{"2027-01-13", 7, 100}, // exactly 7 days: the 7-day step applies
		{"2027-01-14", 6, 50},
		{"2027-01-18", 2, 50}, // exactly 2 days
		{"2027-01-19", 1, 0},
		{"2027-01-20", 0, 0}, // on the check-in day
		{"2027-01-22", -2, 0},
		{"2026-12-31", 20, 100}, // across a year end
	}
	for _, c := range cases {
		s, err := p.Settle(100000, 100000, checkIn, Cancelled, c.notice)
		if err != nil {
			t.Fatal(err)
		}
		if *s.DaysBefore != c.days || s.Pct != c.pct {
			t.Errorf("notice %s: %d days, %d%%; want %d days, %d%%", c.notice, *s.DaysBefore, s.Pct, c.days, c.pct)
		}
		if s.RefundDue+s.Kept != s.Paid {
			t.Errorf("notice %s: refund %d + kept %d != paid %d", c.notice, s.RefundDue, s.Kept, s.Paid)
		}
	}
}

func TestSettleRoundsRefundUpAndSaysSo(t *testing.T) {
	p := roomsPolicy()
	_ = p.Validate()
	// 50% of ₹3.33 is 166.5 paise: the guest gets 167.
	s, _ := p.Settle(333, 333, "2027-01-20", Cancelled, "2027-01-15")
	if s.RefundDue != 167 || s.Kept != 166 || s.RoundingNote == "" {
		t.Fatalf("%+v", s)
	}
	s, _ = p.Settle(1000, 1000, "2027-01-20", Cancelled, "2027-01-15")
	if s.RoundingNote != "" {
		t.Fatal("an exact refund must carry no rounding note")
	}
}

func TestSettleNeverForfeitsMoneyPaidAboveTheDeposit(t *testing.T) {
	p := roomsPolicy()
	_ = p.Validate()
	// Asked ₹2,500, guest paid the whole ₹10,000 tariff, then did not arrive.
	s, err := p.Settle(250000, 1000000, "2027-01-20", NoShow, "2027-01-20")
	if err != nil {
		t.Fatal(err)
	}
	if s.Kept != 250000 || s.RefundDue != 750000 || s.Excess != 750000 {
		t.Fatalf("no-show with overpayment: %+v", s)
	}
	// A short payment: the policy governs only what was paid.
	s, _ = p.Settle(250000, 100000, "2027-01-20", Cancelled, "2027-01-15")
	if s.Base != 100000 || s.RefundDue != 50000 {
		t.Fatalf("short payment: %+v", s)
	}
	s, _ = p.Settle(250000, 250000, "2027-01-20", Stayed, "2027-01-20")
	if s.AppliedToBill != 250000 || s.RefundDue != 0 {
		t.Fatalf("stay: %+v", s)
	}
}

func TestDepositForRefusesADepositThatRoundsToNothing(t *testing.T) {
	p := roomsPolicy()
	_ = p.Validate()
	if _, err := p.DepositFor(3); err == nil {
		t.Fatal("25% of 3 paise is 0: must refuse, not ask a zero deposit")
	}
	if d, _ := p.DepositFor(1000001); d != 250000 {
		t.Fatalf("25%% of 10000.01 rounds down to 2500.00, got %d", d)
	}
	f := Policy{Name: "Hall", Currency: PHP, DepositMode: DepositFixed, DepositFixed: 500000}
	_ = f.Validate()
	if _, err := f.DepositFor(400000); err == nil {
		t.Fatal("a fixed deposit above the booking total must be refused")
	}
}
