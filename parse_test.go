package ucum

import (
	"reflect"
	"testing"

	"github.com/iimos/ucum/internal/data"
)

func TestParse(t *testing.T) {
	tests := map[string]string{
		"1":                     "1",
		"100":                   "100",
		"{annot}":               "{annot}",
		"{}":                    "{}",
		"kg10/2":                "500000000000000000000000000000⋅g¹⁰",
		"kg-10.2":               "1/500000000000000000000000000000⋅g⁻¹⁰",
		"kg.m/s2":               "1000⋅g⋅m⋅s⁻²",
		"10*":                   "10*",
		"10*6":                  "10*⁶",
		"10^78":                 "10^⁷⁸",
		"2+10":                  "1024",
		"2+10{#}":               "1024{#}",
		"2-10":                  "1/1024",
		"km100":                 "1000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000⋅m¹⁰⁰",
		"km-100":                "1/1000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000⋅m⁻¹⁰⁰",
		"km-2":                  "1/1000000⋅m⁻²",
		"((((((((100))))))))":   "100",
		"((((((((100)))))))).2": "200",
		"(100).m":               "100⋅m",
		"ng/(24.h)":             "1/24000000000⋅g⋅h⁻¹",
		"g/h/m2":                "g⋅h⁻¹⋅m⁻²",
		"kcal/kg":               "cal⋅g⁻¹",
		"kcal/kg/(24.h)":        "1/24⋅cal⋅g⁻¹⋅h⁻¹",
		"((kg)/(m.(s)))":        "1000⋅g⋅m⁻¹⋅s⁻¹",
		"m4/m2":                 "m²",
		"m4.m2.m":               "m⁷",
		"/m":                    "m⁻¹",
		"/(/m)":                 "m",
		"m3{annot1}/m2{annot2}": "m³{annot1}⋅m⁻²{annot2}", // different annotations are not mixed together
		"m3{annot1}/m2{annot1}": "m{annot1}",
		"m2{a}":                 "m²{a}", // annotation after an exponent
		"(m{a})":                "m{a}",  // annotation inside parentheses
		"m{!}":                  "m{!}",  // first printable non-space character
		"m{~}":                  "m{~}",  // last printable ASCII character
		"m{ }":                  "m{ }",  // space is accepted for reference-implementation parity
		"u[IU]":                 "1/1000000⋅[IU]",
		"mg":                    "1/1000⋅g",
		"TiBy":                  "1099511627776⋅By",
		"YBy":                   "1000000000000000000000000⋅By",
		"yBy":                   "1/1000000000000000000000000⋅By",
		"L/L":                   "L⁰",
		"m[H2O]":                "m[H2O]",
		"m[H2O].[in_i]/m":       "[in_i]⋅m[H2O]⋅m⁻¹",
		"cm[Hg]":                "1/100⋅m[Hg]",
		"%[slope]":              "%[slope]",
		"10.[m/s2/Hz^(1/2)]":    "10⋅[m/s2/Hz^(1/2)]",
		"kCel":                  "1000⋅Cel", // special units are allowed to have prefix
	}
	for input, want := range tests {
		t.Run(input, func(t *testing.T) {
			unit, err := Parse([]byte(input))
			if err != nil {
				t.Errorf("Parse(%q) error = %s", input, err)
				return
			}
			gotCanonical := unit.u.CanonicalString()
			if gotCanonical != want {
				t.Errorf("Parse(%q) = %s, want %s", input, gotCanonical, want)
			}
			if unit.u.Orig != input {
				t.Errorf("unit.Orig = %q, want %q", unit.u.Orig, input)
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	// some test cases are taken from https://github.com/dalito/ucumvert/blob/0beec522041d086f4ed5e1eb0259b0e183ad7a73/tests/test_parser.py#L48-L62
	//
	// An exponent is only read after a base, and §9■1 requires
	// <sign><digits> | <digits>: neither "an exponent with no base"
	// ("-5{abc}") nor "a sign with no digits" ("5-") is a unit.
	tests := map[string]string{
		// input -> error
		"":                                 `ucum: empty unit`,
		" ":                                `ucum: spaces are not allowed`,
		"unknown":                          `ucum: unknown unit "unknown" at position 0`,
		"2.unknown":                        `ucum: unknown unit "unknown" at position 2`,
		"{unclosed annotation":             `ucum: unterminated annotation, "}" expected at position 20`,
		")":                                `ucum: unexpected symbol ")" at position 0`,
		"}":                                `ucum: unexpected symbol "}" at position 0`,
		"m//s":                             `ucum: unexpected symbol "/" at position 2`,
		"m/.s":                             `ucum: unexpected symbol "." at position 2`,
		"da":                               `ucum: unknown unit "da" at position 0`, // a is not metric
		"1{annot1}{annot2}":                `ucum: unexpected symbol "{" at position 9`,
		"(m/s)2":                           `ucum: unexpected symbol "2" at position 5`, // invalid since UCUM v 1.9
		"m(s)":                             `ucum: unexpected symbol "(" at position 1`,
		"{annotation at wrong position}kg": `ucum: unexpected symbol "k" at position 30`, // missing operator
		"{annotation}2":                    `ucum: unexpected symbol "2" at position 12`, // exponent after annotation
		"-5{abc}":                          `ucum: unexpected symbol "-" at position 0`,
		"5-":                               `ucum: unexpected symbol "-" at position 1`,
		"5+":                               `ucum: unexpected symbol "+" at position 1`,
		"m-":                               `ucum: unexpected symbol "-" at position 1`,
		"m-{a}":                            `ucum: unexpected symbol "-" at position 1`,
		"m/":                               `ucum: unexpected end`,
		"m.":                               `ucum: unexpected end`,
		"(m":                               `ucum: unexpected end, missing ")"`,
		".m":                               `ucum: unexpected symbol "." at position 0`,
		"2mg":                              `ucum: unknown unit "2mg" at position 0`, // missing operator
		"9999999999999999999999999":        `ucum: number too large at position 0`,   // overflow
		"m999999999999999999999999":        `ucum: number too large at position 1`,   // overflow
		"m-99999999999999999999999":        `ucum: number too large at position 2`,   // overflow
		"1/99999999999999999999999":        `ucum: number too large at position 2`,   // overflow
		"km101":                            `ucum: exponent too large`,
		"km+101":                           `ucum: exponent too large`,
		"km-101":                           `ucum: exponent too large`,
		"1/0":                              `ucum: division by zero at position 2`,
		"0/0":                              `ucum: division by zero at position 2`,
		"m[H2O":                            `ucum: unclosed square bracket at position 1`,
		"[":                                `ucum: unclosed square bracket at position 0`,
		"]":                                `ucum: unknown unit "]" at position 0`,
		"%[slope].m":                       `ucum: invalid unit: non-ratio unit '%[slope]' cannot be combined with other units`,
		"Cel/s":                            `ucum: invalid unit: non-ratio unit 'Cel' cannot be combined with other units`,
		"Cel2":                             `ucum: invalid unit: non-ratio unit 'Cel' cannot be raised to a power`,
		"Cel-1":                            `ucum: invalid unit: non-ratio unit 'Cel' cannot be raised to a power`,
		// Units are stored verbatim and returned by String and MarshalJSON, so
		// invalid UTF-8 is rejected instead of being silently replaced with U+FFFD.
		"{\xff}":  `ucum: invalid UTF-8 in unit`, // invalid byte
		"m{\xf4}": `ucum: invalid UTF-8 in unit`, // truncated multi-byte sequence
		"m\xc3":   `ucum: invalid UTF-8 in unit`, // truncated multi-byte sequence
		// UCUM 2.2 §3 (https://ucum.org/ucum#para-3) allows only 7-bit US-ASCII
		// in expressions, so annotations cannot carry non-ASCII text either.
		"rad2{錠}": `ucum: invalid character '錠' in annotation, only printable ASCII is allowed at position 5`,
		"m{°C}":   `ucum: invalid character '°' in annotation, only printable ASCII is allowed at position 2`,
		"m{a\tb}": `ucum: invalid character '\t' in annotation, only printable ASCII is allowed at position 3`,
		"m{a\rb}": `ucum: invalid character '\r' in annotation, only printable ASCII is allowed at position 3`,
		"m{a\nb}": `ucum: invalid character '\n' in annotation, only printable ASCII is allowed at position 3`,
		"{\x7f}":  `ucum: invalid character '\x7f' in annotation, only printable ASCII is allowed at position 1`,
		"m{a錠°C}": `ucum: invalid character '錠' in annotation, only printable ASCII is allowed at position 3`, // only the first one is reported
		// A NUL byte ends the input early, so it must be rejected instead of
		// silently truncating the expression.
		"m{\x00}":       `ucum: NUL byte at position 2`,
		"m{a\x00b}":     `ucum: NUL byte at position 3`,
		"m2\x00\x00kg":  `ucum: NUL byte at position 2`,
		"m2\x00\x00{錠}": `ucum: NUL byte at position 2`,
		// Non-ASCII text is not a valid unit atom or square-bracket suffix.
		"m°C":   `ucum: unknown unit "m°C" at position 0`,
		"m[°C]": `ucum: unknown unit "m[°C]" at position 0`,
		// UCUM 2.2 §6.5 (https://ucum.org/ucum#para-6) forbids nested curly braces.
		"{a{b}":       `ucum: nested curly braces are not allowed at position 2`,
		"{a{b}c}":     `ucum: nested curly braces are not allowed at position 2`,
		"m{a{b}c}":    `ucum: nested curly braces are not allowed at position 3`,
		"m{{}}":       `ucum: nested curly braces are not allowed at position 2`,
		"{a}.m{b{x}}": `ucum: nested curly braces are not allowed at position 7`,
	}

	for input, wantErr := range tests {
		t.Run(input, func(t *testing.T) {
			unit, err := Parse([]byte(input))
			if err == nil {
				t.Errorf("no error, want %q", wantErr)
				return
			}
			if err.Error() != wantErr {
				t.Errorf("Parse() error = %q, want %q", err, wantErr)
				return
			}
			if !reflect.DeepEqual(unit, Unit{}) {
				t.Errorf("Parse() returned error with nonempty Unit: %#v", unit)
			}
			expectPanic(t, func() {
				_ = MustParse([]byte(input))
			})
		})
	}
}

func expectPanic(t *testing.T, f func()) {
	defer func() {
		if r := recover(); r == nil {
			t.Errorf("expect panic, but no panic")
		}
	}()
	f()
}

func TestParseAtoms(t *testing.T) {
	for atom, want := range data.Atoms {
		t.Run(atom, func(t *testing.T) {
			unit, err := Parse([]byte(atom))
			if err != nil {
				t.Errorf("Parse(%q) error = %s", atom, err)
				return
			}
			if unit.u.Coeff.Cmp(want.Magnitude) != 0 {
				t.Errorf("Parse(%q): wrong coefficient, want %s got %s", atom, want.Magnitude.String(), unit.u.Coeff.String())
			}
			if len(unit.u.Components) != 1 {
				t.Errorf("Parse(%q): len(Components) != 1", atom)
			}
			for key, exp := range unit.u.Components {
				if key.AtomCode != want.Code {
					t.Errorf("Parse(%q): wrong atom code, want %q got %q", atom, want.Code, key.AtomCode)
				}
				if exp != 1 {
					t.Errorf("Parse(%q): component exponent != 1", atom)
				}
				if key.Annotation != "" {
					t.Errorf("Parse(%q): annotation not empty", atom)
				}
			}
		})
	}
}
