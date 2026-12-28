package deposit

import "testing"

func TestParseAmountGroupingsAndRefusals(t *testing.T) {
	ok := map[string]int64{
		"2000":         200000,
		"2,000":        200000,
		"1,00,000":     10000000,
		"100,000":      10000000,
		"12,34,567.5":  123456750,
		"1,234,567.05": 123456705,
		"₹ 850.50":     85050,
		"₱1,500":       150000,
		"0.01":         1,
	}
	for in, want := range ok {
		got, err := ParseAmount(in)
		if err != nil || got != want {
			t.Errorf("ParseAmount(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	// Trap 25: a comma that is not a thousands separator must never be stripped.
	for _, in := range []string{"1,5", "1,00,00", "80,50", "1,0000", ",500", "1.2.3", "100.005", "-5", "", "abc", "12.", "1 000"} {
		if got, err := ParseAmount(in); err == nil {
			t.Errorf("ParseAmount(%q) = %d; want a refusal", in, got)
		}
	}
}

func TestFormatAmountUsesEachMarketsGrouping(t *testing.T) {
	cases := []struct {
		minor int64
		cur   string
		want  string
	}{
		{10000000, INR, "₹1,00,000.00"},
		{123456705, INR, "₹12,34,567.05"},
		{10000000, PHP, "₱100,000.00"},
		{99, PHP, "₱0.99"},
		{-150, INR, "-₹1.50"},
	}
	for _, c := range cases {
		if got := FormatAmount(c.minor, c.cur); got != c.want {
			t.Errorf("FormatAmount(%d, %s) = %s; want %s", c.minor, c.cur, got, c.want)
		}
	}
	if Plain(200005) != "2000.05" {
		t.Errorf("Plain = %s", Plain(200005))
	}
}

func TestPercentRoundingDirections(t *testing.T) {
	if PercentDown(333, 50) != 166 || PercentUp(333, 50) != 167 {
		t.Fatal("50% of 333 paise: deposit rounds down to 166, refund rounds up to 167")
	}
	if PercentUp(300, 50) != 150 || PercentDown(300, 50) != 150 {
		t.Fatal("exact halves must not move")
	}
}
