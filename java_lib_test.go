package ucum

import (
	"bytes"
	_ "embed"
	"encoding/xml"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	// functionalTestsURL is the canonical UCUM functional test suite maintained
	// by the reference Java implementation (FHIR/Ucum-java). It is the same file
	// the Java tests are generated from.
	functionalTestsURL = "https://raw.githubusercontent.com/FHIR/Ucum-java/refs/heads/master/src/test/resources/UcumFunctionalTests.xml"

	// functionalTestsSnapshotSource names the embedded copy of
	// functionalTestsURL used by -short runs and when the download fails.
	functionalTestsSnapshotSource = "testdata/UcumFunctionalTests.xml"

	// functionalTestsSnapshotEnv forces the embedded snapshot when it is set to
	// a non-empty value. It makes CI runs deterministic without changing the
	// code, e.g. UCUM_FUNCTIONAL_TESTS_SNAPSHOT=1 go test ./...
	functionalTestsSnapshotEnv = "UCUM_FUNCTIONAL_TESTS_SNAPSHOT"

	// functionalTestsMaxSize bounds how much of the response is read: the suite
	// is a few tens of kilobytes, and a runaway body must not exhaust memory.
	functionalTestsMaxSize = 4 << 20

	// functionalOutcomeMaxPlace bounds the decimal place implied by an outcome
	// so that a malformed file cannot make rounding allocate huge integers.
	functionalOutcomeMaxPlace = 1000
)

//go:embed testdata/UcumFunctionalTests.xml
var functionalTestsSnapshot []byte

// knownValidationDeviations lists validation cases where this parser differs
// from the reference implementation. A case is skipped only when it actually
// fails, so fixing the parser makes it pass without touching this list.
var knownValidationDeviations = map[string]string{
	// 10+3/ul
	"1-108": "the parser follows UCUM 2.2 §8.1 and §9, where an integer number stands in for a simple unit symbol and therefore takes a signed exponent, so \"10+3\" is 10^3 (the spec's own example: \"Thus, 2+10 means 2^10 = 1024\"); the Java implementation reads an exponent only after a unit symbol and rejects the case",
}

// outcomeNumberRe matches the shape of every outcome in the suite: a plain
// decimal number with an optional sign and an optional exponent. It rejects
// forms that big.Rat.SetString also accepts but that have no defined position
// for the last significant digit, such as fractions ("1/3") and hexadecimal
// floats ("0x1p-3").
var outcomeNumberRe = regexp.MustCompile(`^[+-]?[0-9]+(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?$`)

// ignoredSections are the top-level elements of the suite that carry no
// replayable cases: <history> is documentation and <displayNameGeneration>
// tests display name generation, which this library does not implement.
var ignoredSections = map[string]bool{
	"history":               true,
	"displayNameGeneration": true,
}

// functionalTests mirrors the structure of UcumFunctionalTests.xml.
type functionalTests struct {
	XMLName xml.Name `xml:"ucumTests"`

	Validation     []functionalValidationCase `xml:"validation>case"`
	Conversion     []functionalConversionCase `xml:"conversion>case"`
	Multiplication []functionalArithmeticCase `xml:"multiplication>case"`
	Division       []functionalArithmeticCase `xml:"division>case"`

	// Other collects top-level elements that match no field above, so that a
	// new or misspelled section is rejected instead of silently skipped.
	Other []functionalOtherSection `xml:",any"`
}

type functionalOtherSection struct {
	XMLName xml.Name
}

// functionalValidationCase checks whether a unit is accepted by the parser.
type functionalValidationCase struct {
	ID     string `xml:"id,attr"`
	Unit   string `xml:"unit,attr"`
	Valid  *bool  `xml:"valid,attr"` // nil means the attribute is missing
	Reason string `xml:"reason,attr"`
}

// functionalConversionCase checks that Value SrcUnit converts to Outcome in
// DstUnit.
type functionalConversionCase struct {
	ID      string `xml:"id,attr"`
	Value   string `xml:"value,attr"`
	SrcUnit string `xml:"srcUnit,attr"`
	DstUnit string `xml:"dstUnit,attr"`
	Outcome string `xml:"outcome,attr"`
}

// functionalArithmeticCase checks that V1 U1 times (or divided by) V2 U2 is
// canonically equal to VRes URes. An empty unit denotes unity.
type functionalArithmeticCase struct {
	ID   string `xml:"id,attr"`
	V1   string `xml:"v1,attr"`
	U1   string `xml:"u1,attr"`
	V2   string `xml:"v2,attr"`
	U2   string `xml:"u2,attr"`
	VRes string `xml:"vRes,attr"`
	URes string `xml:"uRes,attr"`
}

// TestJavaLibTests downloads the UCUM functional test suite used by the
// reference Java implementation and replays every section against this
// library. The <displayNameGeneration> section is skipped because display-name
// generation is out of scope for this package.
//
// With -short, or when UCUM_FUNCTIONAL_TESTS_SNAPSHOT is set, the bundled
// snapshot is used instead of downloading the suite.
func TestJavaLibTests(t *testing.T) {
	tests, source := loadFunctionalTests(t)
	t.Logf("functional tests source: %s", source)

	sections := []struct {
		name  string
		count int
		run   func(t *testing.T)
	}{
		{"validation", len(tests.Validation), func(t *testing.T) { runFunctionalValidation(t, tests.Validation) }},
		{"conversion", len(tests.Conversion), func(t *testing.T) { runFunctionalConversion(t, tests.Conversion) }},
		{"multiplication", len(tests.Multiplication), func(t *testing.T) { runFunctionalArithmetic(t, tests.Multiplication, ".") }},
		{"division", len(tests.Division), func(t *testing.T) { runFunctionalArithmetic(t, tests.Division, "/") }},
	}
	for _, s := range sections {
		if s.count == 0 {
			t.Errorf("no %s cases in %s", s.name, source)
			continue
		}
		t.Run(s.name, s.run)
	}
}

func runFunctionalValidation(t *testing.T, cases []functionalValidationCase) {
	t.Helper()

	for _, tc := range cases {
		t.Run(tc.ID, func(t *testing.T) {
			want := *tc.Valid

			_, err := Parse([]byte(tc.Unit))
			got := err == nil
			if got == want {
				if _, ok := knownValidationDeviations[tc.ID]; ok {
					t.Logf("known deviation %s no longer applies: drop it from knownValidationDeviations", tc.ID)
				}
				return
			}

			if reason, ok := knownValidationDeviations[tc.ID]; ok {
				t.Skipf("known deviation from the reference suite: %s", reason)
			}
			if want {
				t.Errorf("Parse(%q) error = %v, want a valid unit", tc.Unit, err)
			} else {
				t.Errorf("Parse(%q) succeeded, want an invalid unit (%s)", tc.Unit, tc.Reason)
			}
		})
	}
}

func runFunctionalConversion(t *testing.T, cases []functionalConversionCase) {
	t.Helper()

	for _, tc := range cases {
		t.Run(tc.ID, func(t *testing.T) {
			value := mustParseRat(t, tc.Value)

			got, err := ConvBigRat(value, tc.SrcUnit, tc.DstUnit)
			if err != nil {
				t.Fatalf("ConvBigRat(%s, %q, %q) error = %v", tc.Value, tc.SrcUnit, tc.DstUnit, err)
			}
			checkFunctionalOutcome(t, got, tc.Outcome)
			checkFunctionalRepeatable(t, value, tc.SrcUnit, tc.DstUnit, got)
		})
	}
}

// runFunctionalArithmetic replays the multiplication and division sections. The
// Java suite multiplies (or divides) the two values and compares the resulting
// value and unit code with vRes/uRes. This library has no unit algebra API, so
// the same invariant is checked through a conversion: (v1*v2) in a combined
// unit u1.u2 (respectively u1/u2) must convert to vRes in uRes.
func runFunctionalArithmetic(t *testing.T, cases []functionalArithmeticCase, op string) {
	t.Helper()

	for _, tc := range cases {
		t.Run(tc.ID, func(t *testing.T) {
			v1 := mustParseRat(t, tc.V1)
			v2 := mustParseRat(t, tc.V2)

			value := new(big.Rat)
			if op == "." {
				value.Mul(v1, v2)
			} else {
				if v2.Sign() == 0 {
					t.Fatalf("cannot divide by zero (%s)", tc.V2)
				}
				value.Quo(v1, v2)
			}

			// Parentheses keep the operands from being re-associated by the
			// parser: without them "(a/b)/c" and "a/b/c" would differ.
			unit := "(" + functionalUnitOrUnity(tc.U1) + ")" + op + "(" + functionalUnitOrUnity(tc.U2) + ")"
			resUnit := functionalUnitOrUnity(tc.URes)

			got, err := ConvBigRat(value, unit, resUnit)
			if err != nil {
				t.Fatalf("ConvBigRat(%s, %q, %q) error = %v", value.RatString(), unit, resUnit, err)
			}
			checkFunctionalOutcome(t, got, tc.VRes)
			checkFunctionalRepeatable(t, value, unit, resUnit, got)
		})
	}
}

// functionalUnitOrUnity maps an empty unit, which the suite uses for unity, to
// the UCUM spelling "1".
func functionalUnitOrUnity(u string) string {
	if u == "" {
		return "1"
	}
	return u
}

// checkFunctionalOutcome verifies an exact conversion result against an outcome
// from the XML suite.
//
// The Java reference implementation uses a precision-aware decimal type: every
// operation rounds its result to the number of significant digits that the
// operands justify (half away from zero), and the outcomes in the file are
// those rounded values. A Go conversion is exact, so the result is rounded to
// the same decimal place before comparing, which allows an error of at most
// half a unit in the last significant digit of the outcome.
//
// A relative tolerance such as nearlyEqual must not be used here: the suite
// itself contains outcomes that are off by up to a few percent (see 3-113 and
// 4-102), because they were rounded to the precision the Java Decimal type
// derives from the operands.
func checkFunctionalOutcome(t *testing.T, got *big.Rat, outcome string) {
	t.Helper()

	want, place, err := parseFunctionalOutcome(outcome)
	if err != nil {
		t.Fatalf("%v", err)
	}

	rounded := roundFunctionalRat(got, place)
	if rounded.Cmp(want) != 0 {
		t.Errorf("got %s, want %s: rounded to %d decimal places the result is %s",
			formatFunctionalRat(got), outcome, -place, formatFunctionalRat(rounded))
	}
}

// checkFunctionalRepeatable verifies that a second conversion with the same
// arguments returns the same value, which protects against occasional state
// mutations in the converter cache. Other conversion tests in this package make
// the same check.
func checkFunctionalRepeatable(t *testing.T, value *big.Rat, from, to string, got *big.Rat) {
	t.Helper()

	again, err := ConvBigRat(value, from, to)
	if err != nil {
		t.Fatalf("ConvBigRat(%s, %q, %q) second call error = %v", value.RatString(), from, to, err)
	}
	if again.Cmp(got) != 0 {
		t.Errorf("failed to reproduce results: first time got %s, second time got %s",
			formatFunctionalRat(got), formatFunctionalRat(again))
	}
}

// parseFunctionalOutcome parses an outcome string and returns its exact value
// together with the decimal exponent of its last significant digit. The latter
// is the rounding place implied by the precision of the number as written:
// trailing zeros are significant, which is also how the Java Decimal type
// treats them.
func parseFunctionalOutcome(s string) (*big.Rat, int, error) {
	if !outcomeNumberRe.MatchString(s) {
		return nil, 0, fmt.Errorf("outcome %q is not a decimal number", s)
	}

	value, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil, 0, fmt.Errorf("cannot parse outcome %q as a number", s)
	}

	mantissa, expPart, hasExp := strings.Cut(strings.ToLower(s), "e")
	exp := 0
	if hasExp {
		e, err := strconv.Atoi(expPart)
		if err != nil {
			return nil, 0, fmt.Errorf("outcome %q: parse exponent: %w", s, err)
		}
		exp = e
	}

	fracLen := 0
	if i := strings.IndexByte(mantissa, '.'); i >= 0 {
		fracLen = len(mantissa) - i - 1
	}

	place := exp - fracLen
	if place < -functionalOutcomeMaxPlace || place > functionalOutcomeMaxPlace {
		return nil, 0, fmt.Errorf("outcome %q: decimal place %d is out of range", s, place)
	}
	return value, place, nil
}

// roundFunctionalRat rounds r to the given decimal place (10^place) using half
// away from zero, matching the rounding mode of the Java Decimal type.
func roundFunctionalRat(r *big.Rat, place int) *big.Rat {
	scaled := new(big.Rat).Mul(r, functionalPow10(-place))
	n := roundFunctionalInt(scaled)
	return new(big.Rat).Mul(new(big.Rat).SetInt(n), functionalPow10(place))
}

// roundFunctionalInt rounds a rational to the nearest integer, rounding halves
// away from zero.
func roundFunctionalInt(r *big.Rat) *big.Int {
	num := new(big.Int).Abs(r.Num())
	den := r.Denom()

	quotient, remainder := new(big.Int).QuoRem(num, den, new(big.Int))
	remainder.Lsh(remainder, 1) // remainder *= 2
	if remainder.Cmp(den) >= 0 {
		quotient.Add(quotient, big.NewInt(1))
	}
	if r.Sign() < 0 {
		quotient.Neg(quotient)
	}
	return quotient
}

// functionalPow10 returns 10^n as a rational for any integer n.
func functionalPow10(n int) *big.Rat {
	if n >= 0 {
		return new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil))
	}
	den := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(-n)), nil)
	return new(big.Rat).SetFrac(big.NewInt(1), den)
}

// formatFunctionalRat formats r for error messages: whole numbers are printed
// exactly, and long fractions are cut to 20 decimal digits to stay readable.
func formatFunctionalRat(r *big.Rat) string {
	if r.IsInt() {
		return r.Num().String()
	}
	return r.FloatString(20)
}

var (
	functionalTestsOnce   sync.Once
	functionalTestsData   *functionalTests
	functionalTestsOrigin string
	functionalTestsErr    error
)

// loadFunctionalTests returns the suite to run and a description of its source.
// The bundled snapshot is used for -short runs and when
// UCUM_FUNCTIONAL_TESTS_SNAPSHOT is set; otherwise the suite is downloaded once
// per test binary, falling back to the snapshot if the download fails.
func loadFunctionalTests(t *testing.T) (*functionalTests, string) {
	t.Helper()

	if testing.Short() || os.Getenv(functionalTestsSnapshotEnv) != "" {
		tests, err := parseFunctionalTests(functionalTestsSnapshot)
		if err != nil {
			t.Fatalf("parse %s: %v", functionalTestsSnapshotSource, err)
		}
		return tests, functionalTestsSnapshotSource + " (bundled snapshot)"
	}

	functionalTestsOnce.Do(func() {
		functionalTestsData, functionalTestsOrigin, functionalTestsErr = fetchFunctionalTests()
		if functionalTestsErr != nil {
			functionalTestsData, functionalTestsErr = parseFunctionalTests(functionalTestsSnapshot)
			functionalTestsOrigin = functionalTestsSnapshotSource + " (bundled snapshot, download failed)"
		}
	})
	if functionalTestsErr != nil {
		t.Fatalf("load %s: %v", functionalTestsURL, functionalTestsErr)
	}
	return functionalTestsData, functionalTestsOrigin
}

func fetchFunctionalTests() (*functionalTests, string, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get(functionalTestsURL)
	if err != nil {
		return nil, "", fmt.Errorf("fetch: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("fetch: unexpected HTTP status %s", resp.Status)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, functionalTestsMaxSize))
	if err != nil {
		return nil, "", fmt.Errorf("read body: %w", err)
	}
	tests, err := parseFunctionalTests(body)
	if err != nil {
		return nil, "", err
	}
	return tests, functionalTestsURL, nil
}

func parseFunctionalTests(body []byte) (*functionalTests, error) {
	var tests functionalTests
	// XMLName in functionalTests already rejects a foreign root element.
	if err := xml.Unmarshal(body, &tests); err != nil {
		return nil, fmt.Errorf("parse XML: %w", err)
	}
	if err := tests.check(body); err != nil {
		return nil, err
	}
	return &tests, nil
}

// check rejects suites that this test cannot replay faithfully: unsupported
// sections, cases hidden in markup that the "section>case" paths do not reach,
// and cases with missing attributes.
func (f *functionalTests) check(body []byte) error {
	for _, other := range f.Other {
		if name := other.XMLName.Local; !ignoredSections[name] {
			return fmt.Errorf("unsupported section <%s>, add support for it or to ignoredSections", name)
		}
	}

	counts, err := countXMLCases(body)
	if err != nil {
		return fmt.Errorf("count cases: %w", err)
	}
	for _, s := range []struct {
		name string
		got  int
	}{
		{"validation", len(f.Validation)},
		{"conversion", len(f.Conversion)},
		{"multiplication", len(f.Multiplication)},
		{"division", len(f.Division)},
	} {
		if counts[s.name] != s.got {
			return fmt.Errorf("section <%s>: parsed %d cases, but the document contains %d <case> elements",
				s.name, s.got, counts[s.name])
		}
	}

	for i, c := range f.Validation {
		switch {
		case c.ID == "":
			return fmt.Errorf("validation case #%d: empty id", i)
		case c.Unit == "":
			return fmt.Errorf("validation case %s: empty unit", c.ID)
		case c.Valid == nil:
			return fmt.Errorf("validation case %s: missing valid attribute", c.ID)
		}
	}
	for i, c := range f.Conversion {
		switch {
		case c.ID == "":
			return fmt.Errorf("conversion case #%d: empty id", i)
		case c.Value == "":
			return fmt.Errorf("conversion case %s: empty value", c.ID)
		case c.SrcUnit == "":
			return fmt.Errorf("conversion case %s: empty srcUnit", c.ID)
		case c.DstUnit == "":
			return fmt.Errorf("conversion case %s: empty dstUnit", c.ID)
		case c.Outcome == "":
			return fmt.Errorf("conversion case %s: empty outcome", c.ID)
		}
	}
	if err := checkArithmeticCases("multiplication", f.Multiplication); err != nil {
		return err
	}
	return checkArithmeticCases("division", f.Division)
}

func checkArithmeticCases(section string, cases []functionalArithmeticCase) error {
	for i, c := range cases {
		// An empty u1, u2 or uRes means unity; only the values are required.
		switch {
		case c.ID == "":
			return fmt.Errorf("%s case #%d: empty id", section, i)
		case c.V1 == "":
			return fmt.Errorf("%s case %s: empty v1", section, c.ID)
		case c.V2 == "":
			return fmt.Errorf("%s case %s: empty v2", section, c.ID)
		case c.VRes == "":
			return fmt.Errorf("%s case %s: empty vRes", section, c.ID)
		}
	}
	return nil
}

// countXMLCases returns the number of <case> elements per top-level section at
// any nesting depth. It lets check detect cases that the strict "section>case"
// unmarshalling paths would silently drop.
func countXMLCases(body []byte) (map[string]int, error) {
	dec := xml.NewDecoder(bytes.NewReader(body))
	counts := make(map[string]int)

	var section string
	depth := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return counts, nil
		}
		if err != nil {
			return nil, err
		}
		switch tok := tok.(type) {
		case xml.StartElement:
			depth++
			switch {
			case depth == 2:
				section = tok.Name.Local
			case depth > 2 && tok.Name.Local == "case":
				counts[section]++
			}
		case xml.EndElement:
			depth--
		}
	}
}
