package deposit

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Tier is one step of a cancellation schedule: a guest who cancels at least
// MinDays calendar days before check-in gets RefundPct of the deposit back.
type Tier struct {
	MinDays   int `json:"minDays"`
	RefundPct int `json:"refundPct"`
}

// Deposit modes.
const (
	DepositFixed   = "fixed"
	DepositPercent = "percent"
)

// Policy is a cancellation and deposit policy exactly as it is disclosed. A
// policy is never edited: a change is a new version, and every booking keeps
// a copy of the version it was offered, so changing the policy later cannot
// rewrite what an earlier guest agreed to.
type Policy struct {
	Name            string `json:"name"`
	Currency        string `json:"currency"`
	DepositMode     string `json:"depositMode"`
	DepositFixed    int64  `json:"depositFixed,omitempty"` // minor units
	DepositPct      int    `json:"depositPct,omitempty"`
	Tiers           []Tier `json:"tiers"`
	LateRefundPct   int    `json:"lateRefundPct"`
	NoShowRefundPct int    `json:"noShowRefundPct"`
	Extra           string `json:"extra,omitempty"` // further terms, printed verbatim
	Version         int    `json:"version"`
}

// Validate refuses a policy that cannot be stated without contradicting
// itself. It sorts the tiers longest notice first.
func (p *Policy) Validate() error {
	p.Name = strings.TrimSpace(p.Name)
	p.Extra = strings.TrimSpace(p.Extra)
	if p.Name == "" {
		return fmt.Errorf("give the policy a name")
	}
	if !ValidCurrency(p.Currency) {
		return fmt.Errorf("currency must be INR or PHP")
	}
	switch p.DepositMode {
	case DepositFixed:
		if p.DepositFixed <= 0 {
			return fmt.Errorf("a fixed deposit must be more than zero")
		}
		p.DepositPct = 0
	case DepositPercent:
		if p.DepositPct < 1 || p.DepositPct > 100 {
			return fmt.Errorf("a deposit percentage must be from 1 to 100")
		}
		p.DepositFixed = 0
	default:
		return fmt.Errorf("choose a fixed deposit or a percentage of the booking")
	}
	if len(p.Tiers) > 10 {
		return fmt.Errorf("at most 10 cancellation steps")
	}
	sort.Slice(p.Tiers, func(i, j int) bool { return p.Tiers[i].MinDays > p.Tiers[j].MinDays })
	for i, t := range p.Tiers {
		if t.MinDays < 1 || t.MinDays > 3650 {
			return fmt.Errorf("a cancellation step must be from 1 to 3650 days before check-in, not %d", t.MinDays)
		}
		if t.RefundPct < 0 || t.RefundPct > 100 {
			return fmt.Errorf("a refund must be from 0%% to 100%%, not %d%%", t.RefundPct)
		}
		if i > 0 && t.MinDays == p.Tiers[i-1].MinDays {
			return fmt.Errorf("two steps both start at %d days", t.MinDays)
		}
		if i > 0 && t.RefundPct > p.Tiers[i-1].RefundPct {
			return fmt.Errorf("cancelling %d days ahead would refund more (%d%%) than cancelling %d days ahead (%d%%); check the steps", t.MinDays, t.RefundPct, p.Tiers[i-1].MinDays, p.Tiers[i-1].RefundPct)
		}
	}
	if p.LateRefundPct < 0 || p.LateRefundPct > 100 || p.NoShowRefundPct < 0 || p.NoShowRefundPct > 100 {
		return fmt.Errorf("refund percentages must be from 0 to 100")
	}
	if n := len(p.Tiers); n > 0 && p.LateRefundPct > p.Tiers[n-1].RefundPct {
		return fmt.Errorf("a late cancellation would refund more (%d%%) than cancelling %d days ahead (%d%%); check the steps", p.LateRefundPct, p.Tiers[n-1].MinDays, p.Tiers[n-1].RefundPct)
	}
	if p.NoShowRefundPct > p.LateRefundPct {
		return fmt.Errorf("a no-show would get more back (%d%%) than a late cancellation (%d%%); check the figures", p.NoShowRefundPct, p.LateRefundPct)
	}
	if len(p.Extra) > 2000 {
		return fmt.Errorf("further terms are limited to 2000 characters")
	}
	return nil
}

func dayWord(n int) string {
	if n == 1 {
		return "1 day"
	}
	return fmt.Sprintf("%d days", n)
}

// Lines is the policy in the exact words a guest is shown. The fingerprint is
// taken over these lines, so a consent quoting the code is a consent to this
// text and to nothing else.
func (p Policy) Lines() []string {
	var out []string
	if p.DepositMode == DepositFixed {
		out = append(out, fmt.Sprintf("Deposit to hold the booking: %s.", FormatAmount(p.DepositFixed, p.Currency)))
	} else {
		out = append(out, fmt.Sprintf("Deposit to hold the booking: %d%% of the booking total, rounded down to the %s.", p.DepositPct, MinorName(p.Currency)))
	}
	for i, t := range p.Tiers {
		if i == 0 {
			out = append(out, fmt.Sprintf("Cancel %s or more before check-in: %d%% of the deposit refunded.", dayWord(t.MinDays), t.RefundPct))
			continue
		}
		upper := p.Tiers[i-1].MinDays - 1
		if upper == t.MinDays {
			out = append(out, fmt.Sprintf("Cancel %s before check-in: %d%% of the deposit refunded.", dayWord(t.MinDays), t.RefundPct))
		} else {
			out = append(out, fmt.Sprintf("Cancel %d to %d days before check-in: %d%% of the deposit refunded.", t.MinDays, upper, t.RefundPct))
		}
	}
	if n := len(p.Tiers); n > 0 {
		out = append(out, fmt.Sprintf("Cancel less than %s before check-in, on the check-in day or later: %d%% of the deposit refunded.", dayWord(p.Tiers[n-1].MinDays), p.LateRefundPct))
	} else {
		out = append(out, fmt.Sprintf("Cancel at any time: %d%% of the deposit refunded.", p.LateRefundPct))
	}
	out = append(out,
		fmt.Sprintf("No-show (you neither arrive nor cancel): %d%% of the deposit refunded.", p.NoShowRefundPct),
		"If you stay, the deposit is taken off your bill.",
		"Anything paid above the deposit is refunded in full if you cancel or do not arrive.",
		"Days are counted in calendar days from the date you tell us you are cancelling to the check-in date.",
		fmt.Sprintf("Refunds are rounded up to the next %s, in your favour.", MinorName(p.Currency)),
	)
	for _, l := range strings.Split(p.Extra, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// Code is the short reference a guest quotes to agree: the version number and
// the first six hex digits of SHA-256 over the disclosed lines.
func (p Policy) Code() string {
	sum := sha256.Sum256([]byte("nsdpc-policy-v1\n" + p.Currency + "\n" + strings.Join(p.Lines(), "\n")))
	return fmt.Sprintf("P%d-%s", p.Version, strings.ToUpper(hex.EncodeToString(sum[:])[:6]))
}

// DepositFor is the deposit this policy asks on a booking of total minor
// units. A percentage rounds down, in the guest's favour.
func (p Policy) DepositFor(total int64) (int64, error) {
	if total <= 0 {
		return 0, fmt.Errorf("the booking total must be more than zero")
	}
	if p.DepositMode == DepositFixed {
		if p.DepositFixed > total {
			return 0, fmt.Errorf("the fixed deposit %s is more than the booking total %s", FormatAmount(p.DepositFixed, p.Currency), FormatAmount(total, p.Currency))
		}
		return p.DepositFixed, nil
	}
	d := PercentDown(total, p.DepositPct)
	if d == 0 {
		return 0, fmt.Errorf("%d%% of %s rounds down to nothing; this booking would ask no deposit at all", p.DepositPct, FormatAmount(total, p.Currency))
	}
	return d, nil
}

// Outcomes of a booking.
const (
	Cancelled = "cancelled"
	NoShow    = "noshow"
	Stayed    = "stayed"
)

// Settlement is what the policy says happens to the money once the booking's
// outcome is known. Every figure is in minor units of the booking's currency.
type Settlement struct {
	Outcome       string `json:"outcome"`
	DaysBefore    *int   `json:"daysBefore,omitempty"`
	Rule          string `json:"rule"` // the disclosed line that was applied
	Pct           int    `json:"pct"`
	Paid          int64  `json:"paid"`
	Base          int64  `json:"base"`   // the part of Paid the policy governs: at most the deposit asked
	Excess        int64  `json:"excess"` // paid above the deposit asked; refundable in full on cancel or no-show
	OnPolicy      int64  `json:"onPolicy"`
	RefundDue     int64  `json:"refundDue"`
	Kept          int64  `json:"kept"`
	AppliedToBill int64  `json:"appliedToBill"`
	RoundingNote  string `json:"roundingNote,omitempty"`
}

// ParseDate reads a calendar date written YYYY-MM-DD.
func ParseDate(s string) (time.Time, error) {
	t, err := time.Parse("2006-01-02", strings.TrimSpace(s))
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not a date (YYYY-MM-DD)", s)
	}
	return t, nil
}

// DaysBetween is to − from in whole calendar days.
func DaysBetween(from, to time.Time) int { return int(to.Sub(from).Hours() / 24) }

// Settle applies the policy to a booking: deposit asked, amount actually paid,
// the outcome, and for a cancellation the date the guest gave notice.
func (p Policy) Settle(asked, paid int64, checkIn, outcome, noticeOn string) (Settlement, error) {
	s := Settlement{Outcome: outcome, Paid: paid}
	s.Base = min(paid, asked)
	s.Excess = paid - s.Base
	lines := p.Lines()
	switch outcome {
	case Stayed:
		s.Rule = "If you stay, the deposit is taken off your bill."
		s.AppliedToBill = paid
		return s, nil
	case NoShow:
		s.Pct = p.NoShowRefundPct
		s.Rule = lines[len(p.Tiers)+2]
	case Cancelled:
		ci, err := ParseDate(checkIn)
		if err != nil {
			return s, err
		}
		on, err := ParseDate(noticeOn)
		if err != nil {
			return s, err
		}
		d := DaysBetween(on, ci)
		s.DaysBefore = &d
		s.Pct, s.Rule = p.LateRefundPct, lines[len(p.Tiers)+1]
		for i, t := range p.Tiers {
			if d >= t.MinDays {
				s.Pct, s.Rule = t.RefundPct, lines[i+1]
				break
			}
		}
	default:
		return s, fmt.Errorf("unknown outcome %q", outcome)
	}
	s.OnPolicy = PercentUp(s.Base, s.Pct)
	if exact := s.Base * int64(s.Pct); exact%100 != 0 {
		s.RoundingNote = fmt.Sprintf("%d%% of %s is not a whole %s; the refund was rounded up in the guest's favour", s.Pct, FormatAmount(s.Base, p.Currency), MinorName(p.Currency))
	}
	s.RefundDue = s.OnPolicy + s.Excess
	s.Kept = paid - s.RefundDue
	return s, nil
}
