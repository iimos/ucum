package ucum

import (
	"fmt"
	"math/big"
	"testing"
)

// TestParseFunctionalOutcome pins the interpretation of outcome strings: the
// value itself and the decimal place implied by the last significant digit.
// The functional suite never exercises a tie, so this test and
// TestRoundFunctionalRat cover the rounding mode on its own.
func TestParseFunctionalOutcome(t *testing.T) {
	tests := []struct {
		outcome string
		want    string
		place   int
	}{
		{"6.3", "63/10", -1},
		{"6.30", "63/10", -2}, // trailing zero is significant
		{"+1.5", "3/2", -1},
		{"1e-7", "1/10000000", -7},
		{"133322000", "133322000", 0},
		{"1.05700083402461546370946e-18", "1.05700083402461546370946e-18", -41},
		{"0", "0", 0},
		{"-1.25", "-5/4", -2},
	}
	for _, tt := range tests {
		t.Run(tt.outcome, func(t *testing.T) {
			want := mustParseRat(t, tt.want)

			got, place, err := parseFunctionalOutcome(tt.outcome)
			if err != nil {
				t.Fatalf("parseFunctionalOutcome(%q) error = %v", tt.outcome, err)
			}
			if got.Cmp(want) != 0 {
				t.Errorf("value = %s, want %s", got.RatString(), want.RatString())
			}
			if place != tt.place {
				t.Errorf("place = %d, want %d", place, tt.place)
			}
		})
	}

	invalid := []string{
		"",
		"abc",
		"1/3",     // fraction: no defined last significant digit
		"0x1p-3",  // hexadecimal float
		"1_0.5",   // digit separators
		"1e",      // missing exponent
		"1e10000", // place out of range
	}
	for _, s := range invalid {
		t.Run("invalid "+s, func(t *testing.T) {
			if _, _, err := parseFunctionalOutcome(s); err == nil {
				t.Errorf("parseFunctionalOutcome(%q) = nil error, want an error", s)
			}
		})
	}
}

func TestRoundFunctionalRat(t *testing.T) {
	tests := []struct {
		in    string
		place int
		want  string
	}{
		{"5/4", -1, "13/10"},   // 1.25 -> 1.3, half away from zero
		{"-5/4", -1, "-13/10"}, // -1.25 -> -1.3
		{"5/2", 0, "3"},        // 2.5 -> 3
		{"-5/2", 0, "-3"},      // -2.5 -> -3
		{"63/40", -1, "16/10"}, // 1.575 -> 1.6
		{"4/3", -1, "13/10"},   // 1.333... -> 1.3
		{"1234", 2, "1200"},    // 1234 -> 1200
		{"0", -3, "0"},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s_at_10^%d", tt.in, tt.place), func(t *testing.T) {
			in := mustParseRat(t, tt.in)
			orig := new(big.Rat).Set(in)
			want := mustParseRat(t, tt.want)

			if got := roundFunctionalRat(in, tt.place); got.Cmp(want) != 0 {
				t.Errorf("roundFunctionalRat(%s, %d) = %s, want %s",
					in.RatString(), tt.place, got.RatString(), want.RatString())
			}
			if in.Cmp(orig) != 0 {
				t.Errorf("roundFunctionalRat mutated its input: got %s, want %s", in.RatString(), orig.RatString())
			}
		})
	}
}

func TestFunctionalUnitOrUnity(t *testing.T) {
	tests := map[string]string{
		"":        "1",
		"[lb_av]": "[lb_av]",
		"kg":      "kg",
	}
	for in, want := range tests {
		if got := functionalUnitOrUnity(in); got != want {
			t.Errorf("functionalUnitOrUnity(%q) = %q, want %q", in, got, want)
		}
	}
}
