package ucum

// This file contains regression tests for problems found in the
// implementation. Each test pins the behaviour required by UCUM and by the
// package documentation, so it failed before the corresponding bug was fixed
// and keeps failing if the bug is reintroduced.
//
// TestSpecialUnitDomainErrors covers a known, not yet fixed problem with values
// outside the domain of logarithmic and fractional special units; it is skipped
// until the fix lands.

import (
	"encoding/json"
	"fmt"
	"math/big"
	"sync"
	"testing"
)

// mustNotPanic runs f and reports an unexpected panic as a test failure.
func mustNotPanic(t *testing.T, f func()) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("unexpected panic: %v", r)
		}
	}()
	f()
}

// TestConvBigIntNonIntegerRatio checks ConvBigInt for conversions whose ratio
// has a numerator other than 1.
//
// The result must be val*ratio.Num()/ratio.Denom(). A previous implementation
// dropped the numerator, dividing the original value by the denominator and
// silently returning a wrong result marked as exact.
func TestConvBigIntNonIntegerRatio(t *testing.T) {
	tests := []struct {
		from, to  string
		value     int64
		want      int64
		wantExact bool
	}{
		// 1 [in_us] = 100/3937 m
		{from: "[in_us]", to: "m", value: 3937, want: 100, wantExact: true},
		{from: "[in_us]", to: "m", value: 7874, want: 200, wantExact: true},
		{from: "[in_us]", to: "m", value: -3937, want: -100, wantExact: true},
		// 1 [ft_i] = 381/1250 m
		{from: "[ft_i]", to: "m", value: 10000, want: 3048, wantExact: true},
		{from: "[ft_i]", to: "m", value: 1000, want: 304, wantExact: false},
	}

	for _, tt := range tests {
		tname := fmt.Sprintf("%d %s -> %s", tt.value, tt.from, tt.to)
		t.Run(tname, func(t *testing.T) {
			value := big.NewInt(tt.value)

			got, exact, err := ConvBigInt(value, tt.from, tt.to)
			if err != nil {
				t.Fatalf("ConvBigInt() error = %v", err)
			}
			if got.Cmp(big.NewInt(tt.want)) != 0 {
				t.Errorf("ConvBigInt() = %s, want %d", got, tt.want)
			}
			if exact != tt.wantExact {
				t.Errorf("ConvBigInt() exact = %t, want %t", exact, tt.wantExact)
			}

			conv, err := NewPairConverter(MustParse([]byte(tt.from)), MustParse([]byte(tt.to)))
			if err != nil {
				t.Fatalf("NewPairConverter() error = %v", err)
			}
			got, exact = conv.ConvBigInt(value)
			if got.Cmp(big.NewInt(tt.want)) != 0 {
				t.Errorf("PairConverter.ConvBigInt() = %s, want %d", got, tt.want)
			}
			if exact != tt.wantExact {
				t.Errorf("PairConverter.ConvBigInt() exact = %t, want %t", exact, tt.wantExact)
			}
		})
	}
}

// TestPowZeroExponent checks that raising to the power 0 yields 1, not 0.
//
// Both the parser (for units like "m0") and normalize (for terms whose
// components cancel out, like "L/L") used to set the coefficient to 0.
func TestPowZeroExponent(t *testing.T) {
	t.Run("Parse", func(t *testing.T) {
		for _, input := range []string{"m0", "L0", "kg0", "km0"} {
			t.Run(input, func(t *testing.T) {
				unit := MustParse([]byte(input))
				if got := unit.u.Coeff; got.Cmp(big.NewRat(1, 1)) != 0 {
					t.Errorf("Parse(%q): coefficient = %s, want 1", input, got)
				}
			})
		}
	})

	t.Run("Normalize", func(t *testing.T) {
		for _, input := range []string{"L/L", "m2/m2", "min/min", "mol/mol"} {
			t.Run(input, func(t *testing.T) {
				norm := _Normalize(MustParse([]byte(input)))
				if got := norm.u.Coeff; got.Cmp(big.NewRat(1, 1)) != 0 {
					t.Errorf("_Normalize(%q): coefficient = %s, want 1", input, got)
				}
			})
		}
	})
}

// TestDimensionlessConversionToUnity checks that a term whose components cancel
// out is compatible with the unity "1" and with other dimensionless terms.
//
// Normalization used to keep zero-exponent components in the component set, so
// the conversion was rejected (and "L/L" even panicked with division by zero
// because its coefficient was 0).
func TestDimensionlessConversionToUnity(t *testing.T) {
	tests := []struct {
		from, to string
		value    *big.Rat
		want     *big.Rat
	}{
		{from: "m/m", to: "1", value: big.NewRat(5, 1), want: big.NewRat(5, 1)},
		{from: "L/L", to: "1", value: big.NewRat(5, 1), want: big.NewRat(5, 1)},
		{from: "m2/m2", to: "1", value: big.NewRat(5, 1), want: big.NewRat(5, 1)},
		{from: "L/L", to: "L2/L2", value: big.NewRat(5, 1), want: big.NewRat(5, 1)},
		{from: "min/min", to: "1", value: big.NewRat(5, 1), want: big.NewRat(5, 1)},
		{from: "1", to: "m/m", value: big.NewRat(5, 1), want: big.NewRat(5, 1)},
	}

	for _, tt := range tests {
		t.Run(tt.from+" -> "+tt.to, func(t *testing.T) {
			mustNotPanic(t, func() {
				got, err := ConvBigRat(new(big.Rat).Set(tt.value), tt.from, tt.to)
				if err != nil {
					t.Fatalf("ConvBigRat(%s, %q, %q) error = %v", tt.value, tt.from, tt.to, err)
				}
				if got.Cmp(tt.want) != 0 {
					t.Errorf("ConvBigRat() = %s, want %s", got, tt.want)
				}
			})
		})
	}
}

// TestAnnotationIsUnity checks through the public API that a term that consists
// only of annotations is the unit 1 (UCUM §6■4: "An annotation without a leading
// symbol implies the default unit 1").
//
// Concretely: it must convert to and from any other spelling of the unity with
// the ratio implied by its coefficient, and it must stay incommensurable with
// every unit that has a dimension. A previous implementation kept the bare
// annotation as a component named "1", so "{}" was rejected as incommensurable
// with "1" while it still normalized to the canonical string "1" (see
// normalize_test.go), which made the bug hard to spot from the outside.
func TestAnnotationIsUnity(t *testing.T) {
	// Conversions that must succeed.
	commensurable := []struct {
		from, to string
		value    *big.Rat
		want     *big.Rat
	}{
		{from: "{}", to: "1", value: big.NewRat(5, 1), want: big.NewRat(5, 1)},
		{from: "{annot}", to: "1", value: big.NewRat(5, 1), want: big.NewRat(5, 1)},
		{from: "{}", to: "{annot}", value: big.NewRat(5, 1), want: big.NewRat(5, 1)},
		{from: "{a}/{b}", to: "1", value: big.NewRat(5, 1), want: big.NewRat(5, 1)},
		{from: "1", to: "{RBC}", value: big.NewRat(5, 1), want: big.NewRat(5, 1)},
		// A factor written outside the braces is not an annotation and stays.
		{from: "3.{}", to: "1", value: big.NewRat(1, 1), want: big.NewRat(3, 1)},
		{from: "10*{abc}", to: "1", value: big.NewRat(1, 1), want: big.NewRat(10, 1)},
		{from: "1", to: "3.{}", value: big.NewRat(5, 1), want: big.NewRat(5, 3)},
		// An annotation on a unit atom does not change the atom.
		{from: "m{a}", to: "m", value: big.NewRat(5, 1), want: big.NewRat(5, 1)},
		// A special unit scaled by an annotation is the same special unit
		// (§22■5 allows multiplication by a dimensionless unit).
		{from: "{x}.Cel", to: "Cel", value: big.NewRat(5, 1), want: big.NewRat(5, 1)},
		{from: "Cel{x}", to: "Cel", value: big.NewRat(5, 1), want: big.NewRat(5, 1)},
		// Arbitrary units keep their own rules: the annotation is not an atom.
		{from: "[iU]{x}", to: "[iU]", value: big.NewRat(5, 1), want: big.NewRat(5, 1)},
	}

	for _, tt := range commensurable {
		t.Run(tt.from+" -> "+tt.to, func(t *testing.T) {
			mustNotPanic(t, func() {
				got, err := ConvBigRat(new(big.Rat).Set(tt.value), tt.from, tt.to)
				if err != nil {
					t.Fatalf("ConvBigRat(%s, %q, %q) error = %v", tt.value, tt.from, tt.to, err)
				}
				if got.Cmp(tt.want) != 0 {
					t.Errorf("ConvBigRat(%s, %q, %q) = %s, want %s",
						tt.value, tt.from, tt.to, got, tt.want)
				}
			})
		})
	}

	// An annotation adds no dimension, so these must fail for that reason. The
	// units are parsed first, so a parse error cannot be mistaken for an
	// incommensurability result.
	incommensurable := [][2]string{
		{"{}", "m"},
		{"{a}/{b}", "1/s"},
		{"m{a}", "s"},
	}

	for _, tt := range incommensurable {
		t.Run(tt[0]+" !-> "+tt[1], func(t *testing.T) {
			from, err := Parse([]byte(tt[0]))
			if err != nil {
				t.Fatalf("Parse(%q) error = %v", tt[0], err)
			}
			to, err := Parse([]byte(tt[1]))
			if err != nil {
				t.Fatalf("Parse(%q) error = %v", tt[1], err)
			}
			mustNotPanic(t, func() {
				if _, err := NewPairConverter(from, to); err == nil {
					t.Errorf("NewPairConverter(%q, %q) succeeded, want an error: an annotation does not add a dimension",
						tt[0], tt[1])
				}
			})
		})
	}
}

// TestAnnotationIsUnityBigInt checks the same invariant through ConvBigInt,
// where a non-integer ratio must be reported as inexact instead of being
// silently truncated as exact.
func TestAnnotationIsUnityBigInt(t *testing.T) {
	got, exact, err := ConvBigInt(big.NewInt(5), "1", "3.{}")
	if err != nil {
		t.Fatalf(`ConvBigInt(5, "1", "3.{}") error = %v`, err)
	}
	if got.Cmp(big.NewInt(1)) != 0 {
		t.Errorf(`ConvBigInt(5, "1", "3.{}") = %s, want 1`, got)
	}
	if exact {
		t.Errorf(`ConvBigInt(5, "1", "3.{}") reported exact = true, want false (5/3 is not an integer)`)
	}

	got, exact, err = ConvBigInt(big.NewInt(6), "1", "3.{}")
	if err != nil {
		t.Fatalf(`ConvBigInt(6, "1", "3.{}") error = %v`, err)
	}
	if got.Cmp(big.NewInt(2)) != 0 || !exact {
		t.Errorf(`ConvBigInt(6, "1", "3.{}") = %s, exact = %v, want 2, true`, got, exact)
	}
}

// TestSpecialUnitDomainErrors checks that logarithmic and fractional special
// units reject values outside their domain with an error instead of panicking.
//
// Known open problem: the conversion functions build a big.Rat from
// math.Log/math.Sqrt results without checking them, and big.Rat.SetFloat64
// returns nil for ±Inf/NaN, which leads to a nil pointer dereference. The test
// is skipped until this is fixed.
func TestSpecialUnitDomainErrors(t *testing.T) {
	t.Skip("todo: conversion from values outside the domain of logarithmic and fractional special units panics instead of returning an error")

	tests := []struct {
		from, to string
		value    float64
	}{
		// log10/log of zero is -Inf
		{from: "1", to: "[hp'_X]", value: 0},
		{from: "1", to: "[hp'_C]", value: 0},
		{from: "1", to: "[hp'_M]", value: 0},
		{from: "1", to: "[hp'_Q]", value: 0},
		{from: "1", to: "B", value: 0},
		{from: "1", to: "B[W]", value: 0},
		{from: "1", to: "bit_s", value: 0},
		// log of a negative number is NaN
		{from: "1", to: "B", value: -1},
		{from: "1", to: "Np", value: -1},
		{from: "1", to: "B[V]", value: -1},
		{from: "1", to: "B[SPL]", value: -1},
		{from: "1", to: "B[kW]", value: -1},
		// square root of a negative number is NaN
		{from: "m2/s4/Hz", to: "[m/s2/Hz^(1/2)]", value: -4},
	}

	for _, tt := range tests {
		tname := fmt.Sprintf("%g %s -> %s", tt.value, tt.from, tt.to)
		t.Run("ConvFloat64 "+tname, func(t *testing.T) {
			mustNotPanic(t, func() {
				got, err := ConvFloat64(tt.value, tt.from, tt.to)
				if err == nil {
					t.Errorf("ConvFloat64() = %v, want an error for a value outside the domain", got)
				}
			})
		})
		t.Run("ConvBigRat "+tname, func(t *testing.T) {
			mustNotPanic(t, func() {
				value := big.NewRat(1, 1)
				if tt.value != 1 {
					value.SetInt64(int64(tt.value))
				}
				got, err := ConvBigRat(value, tt.from, tt.to)
				if err == nil {
					t.Errorf("ConvBigRat() = %v, want an error for a value outside the domain", got)
				}
			})
		})
	}
}

// TestMarshalJSONEscaping checks that Unit.MarshalJSON produces valid JSON.
//
// A previous implementation wrapped String() in quotes without escaping, so
// annotations and units containing quotes or backslashes produced invalid JSON.
func TestMarshalJSONEscaping(t *testing.T) {
	tests := []string{
		`m{ann"ot}`,
		`m{a\b}`,
		`m{"}`,
		`m{\}`,
	}

	for _, input := range tests {
		t.Run(input, func(t *testing.T) {
			unit := MustParse([]byte(input))

			data, err := unit.MarshalJSON()
			if err != nil {
				t.Fatalf("MarshalJSON() error = %v", err)
			}
			if !json.Valid(data) {
				t.Fatalf("MarshalJSON() = %s, not valid JSON", data)
			}

			var got string
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatalf("json.Unmarshal(%s) error = %v", data, err)
			}
			if got != input {
				t.Errorf("JSON round-trip = %q, want %q", got, input)
			}

			var decoded Unit
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("json.Unmarshal into Unit error = %v", err)
			}
			if decoded.String() != input {
				t.Errorf("decoded unit = %q, want %q", decoded.String(), input)
			}
		})
	}
}

// TestParseRejectsNonASCII checks that non-ASCII text is rejected instead of
// being silently accepted.
//
// Unit.Orig keeps the parsed bytes verbatim, so accepting invalid UTF-8 would
// break the String/JSON round-trip: encoding/json replaces invalid sequences
// with U+FFFD, so the decoded unit would differ from the original one. UCUM 2.2
// goes further: §3 (https://ucum.org/ucum#para-3) allows only 7-bit US-ASCII in
// expressions, and §6 (https://ucum.org/ucum#para-6) allows only characters
// 33-126 inside an annotation. A plain space is accepted too, matching the
// reference implementation, which is why "m{°C}" is rejected.
func TestParseRejectsNonASCII(t *testing.T) {
	inputs := []string{
		"{\xf4}",      // lone continuation byte in an annotation
		"m{\xff}",     // invalid byte in an annotation
		"{\xc3}",      // truncated multi-byte sequence
		"m{\xf0\x9f}", // truncated 4-byte sequence (emoji prefix)
	}

	for _, input := range inputs {
		t.Run(fmt.Sprintf("%q", input), func(t *testing.T) {
			if _, err := Parse([]byte(input)); err == nil {
				t.Errorf("Parse(%q) = nil error, want error", input)
			}
		})
	}

	// Valid UTF-8 outside ASCII is not allowed in annotations, and neither are
	// ASCII control characters such as a tab.
	for _, input := range []string{"m{°C}", "m{微}", "m{🌡}", "m{a\tb}", "{\x7f}"} {
		t.Run(input, func(t *testing.T) {
			if _, err := Parse([]byte(input)); err == nil {
				t.Errorf("Parse(%q) = nil error, want error", input)
			}
		})
	}

	// Printable ASCII annotations must still work and round-trip through JSON.
	for _, input := range []string{"m{degC}", "m{rbc}", "m{/*-+%}", "m{a_b}"} {
		t.Run(input, func(t *testing.T) {
			unit := MustParse([]byte(input))
			data, err := json.Marshal(&unit)
			if err != nil {
				t.Fatalf("json.Marshal() error = %v", err)
			}
			var decoded Unit
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("json.Unmarshal(%s) error = %v", data, err)
			}
			if decoded.String() != input {
				t.Errorf("JSON round-trip = %q, want %q", decoded.String(), input)
			}
		})
	}
}

// TestConvBigIntSpecialUnits covers integer conversion through special units.
func TestConvBigIntSpecialUnits(t *testing.T) {
	tests := []struct {
		from, to  string
		value     int64
		want      int64
		wantExact bool
	}{
		{from: "Cel", to: "K", value: 300, want: 573, wantExact: false},     // 573.15 K
		{from: "K", to: "Cel", value: 300, want: 26, wantExact: false},      // 26.85 °C
		{from: "kCel", to: "K", value: 300, want: 300273, wantExact: false}, // 300273.15 K
		{from: "[degF]", to: "K", value: 300, want: 422, wantExact: false},  // 422.038… K
	}

	for _, tt := range tests {
		tname := fmt.Sprintf("%d %s -> %s", tt.value, tt.from, tt.to)
		t.Run(tname, func(t *testing.T) {
			got, exact, err := ConvBigInt(big.NewInt(tt.value), tt.from, tt.to)
			if err != nil {
				t.Fatalf("ConvBigInt() error = %v", err)
			}
			if got.Cmp(big.NewInt(tt.want)) != 0 {
				t.Errorf("ConvBigInt() = %s, want %d", got, tt.want)
			}
			if exact != tt.wantExact {
				t.Errorf("ConvBigInt() exact = %t, want %t", exact, tt.wantExact)
			}
		})
	}
}

// TestConvCacheConcurrent checks that the converter cache is safe for concurrent
// use (run with -race to actually verify it).
func TestConvCacheConcurrent(t *testing.T) {
	conv := NewConverter()

	const workers = 8
	const iterations = 100

	var wg sync.WaitGroup
	errs := make(chan error, workers*iterations)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < iterations; j++ {
				got, err := conv.ConvBigRat(big.NewRat(1, 1), "km", "m")
				if err != nil {
					errs <- err
					return
				}
				if got.Cmp(big.NewRat(1000, 1)) != 0 {
					errs <- fmt.Errorf("ConvBigRat(1, km, m) = %s, want 1000", got)
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Error(err)
	}
}
