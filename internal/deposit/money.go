// Package deposit holds the pure logic of the no-show deposit and policy
// collector: cancellation policies, the refund they promise, the message that
// discloses them, and the append-only register of what happened to each
// booking's deposit. Nothing in it touches the network or the disk.
package deposit

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Currencies the tool knows. Both have exactly two decimal places, so every
// amount is an integer count of minor units: paise for INR, centavos for PHP.
const (
	INR = "INR"
	PHP = "PHP"
)

// ValidCurrency reports whether c is one of the two currencies the tool handles.
func ValidCurrency(c string) bool { return c == INR || c == PHP }

// MinorName is the name of the currency's minor unit, used in rounding notes.
func MinorName(c string) string {
	if c == PHP {
		return "centavo"
	}
	return "paisa"
}

var (
	plainDigits  = regexp.MustCompile(`^\d+$`)
	intlGroups   = regexp.MustCompile(`^\d{1,3}(,\d{3})+$`)
	indianGroups = regexp.MustCompile(`^\d{1,2}(,\d{2})*,\d{3}$`)
)

// ParseAmount reads an amount typed by a person into minor units.
//
// A comma is accepted only as a well-formed thousands separator, in either the
// Indian grouping (1,00,000) or the international one (100,000). Anything else
// with a comma in it — 1,5 or 1,00,00 or 80,50 — is refused with the text that
// was typed, because stripping the comma would turn it into a different
// number. More than two decimal places is refused, never rounded.
func ParseAmount(s string) (int64, error) {
	typed := s
	s = strings.TrimSpace(s)
	s = strings.TrimLeft(s, "₹₱")
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("no amount was typed")
	}
	if strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("%q is negative; amounts here are never negative", typed)
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if hasDot && strings.Contains(frac, ".") {
		return 0, fmt.Errorf("%q has more than one decimal point", typed)
	}
	if strings.Contains(whole, ",") {
		if !intlGroups.MatchString(whole) && !indianGroups.MatchString(whole) {
			return 0, fmt.Errorf("%q: a comma is read only as a thousands separator (1,00,000 or 100,000); write a decimal with a point", typed)
		}
		whole = strings.ReplaceAll(whole, ",", "")
	}
	if !plainDigits.MatchString(whole) {
		return 0, fmt.Errorf("%q is not an amount", typed)
	}
	if hasDot {
		if frac == "" || !plainDigits.MatchString(frac) {
			return 0, fmt.Errorf("%q is not an amount", typed)
		}
		if len(frac) > 2 {
			return 0, fmt.Errorf("%q has more than two decimal places; this tool does not round what you typed", typed)
		}
	}
	for len(frac) < 2 {
		frac += "0"
	}
	if len(whole) > 13 {
		return 0, fmt.Errorf("%q is too large", typed)
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount", typed)
	}
	f, _ := strconv.ParseInt(frac, 10, 64)
	return w*100 + f, nil
}

// FormatAmount writes minor units for a person: ₹1,00,000.00 in the Indian
// grouping for INR, ₱100,000.00 in the international grouping for PHP.
func FormatAmount(minor int64, currency string) string {
	sign := ""
	if minor < 0 {
		sign, minor = "-", -minor
	}
	whole := strconv.FormatInt(minor/100, 10)
	frac := fmt.Sprintf("%02d", minor%100)
	symbol := "₹"
	if currency == PHP {
		symbol = "₱"
	}
	return sign + symbol + group(whole, currency == INR) + "." + frac
}

// Plain writes minor units as 1234.50 with no symbol or grouping, the form a
// payment link carries.
func Plain(minor int64) string { return fmt.Sprintf("%d.%02d", minor/100, minor%100) }

func group(digits string, indian bool) string {
	if len(digits) <= 3 {
		return digits
	}
	head, tail := digits[:len(digits)-3], digits[len(digits)-3:]
	size := 3
	if indian {
		size = 2
	}
	var parts []string
	for len(head) > size {
		parts = append([]string{head[len(head)-size:]}, parts...)
		head = head[:len(head)-size]
	}
	parts = append([]string{head}, parts...)
	return strings.Join(parts, ",") + "," + tail
}

// PercentDown is floor(amount × pct / 100), in minor units.
func PercentDown(amount int64, pct int) int64 { return amount * int64(pct) / 100 }

// PercentUp is ceil(amount × pct / 100), in minor units.
func PercentUp(amount int64, pct int) int64 { return (amount*int64(pct) + 99) / 100 }
