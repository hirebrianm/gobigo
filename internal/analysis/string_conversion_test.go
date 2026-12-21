package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

func TestStringConversionIsConditional(t *testing.T) {
	for _, head := range []string{"(v Label) Error()", "Text(v Label)", "Raw(v string)", "FromAlias(v Alias)"} {
		t.Run(head, func(t *testing.T) {
			src := decl("type Label string", "type Alias = string", "func "+head+" string {return string(v)}")
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatal(report.TypeErrors)
			}
			reasons := map[string]bool{}
			evidence := map[*string]bool{}
			assumptions := map[*string]bool{}
			for _, anchor := range []string{"func ", "return string", "string(v)"} {
				r := resultAt(t, report, src, anchor)
				b := r.Time
				if describeBound(r) != conditionalBound || b.Growth != analysis.GrowthConstant ||
					carriesAForeignFact(r) || len(b.Assumptions) != 1 ||
					b.Assumptions[0] != "no unchecked source shadows the predeclared type string" {
					t.Fatalf("unexpected bound for %q:\n%s", anchor, dumpResults(report))
				}
				text := strings.Join(b.Evidence, " ")
				if !strings.Contains(text, "fixed-size") || !strings.Contains(text, "predeclared string") {
					t.Fatalf("missing conversion evidence: %q", text)
				}
				if r.Reason == "" || reasons[r.Reason] || evidence[&b.Evidence[0]] || assumptions[&b.Assumptions[0]] {
					t.Errorf("scope or mutable proof data shared at %q", anchor)
				}
				reasons[r.Reason] = true
				evidence[&b.Evidence[0]] = true
				assumptions[&b.Assumptions[0]] = true
			}
		})
	}
}

const stringConversionRefusals = `package demo

type Label string
type Bytes []byte
type Generic[T any] string
type Alias = string
var other Label

func Wrong(v Label) string               { return string(other) }
func (v Label) WithArg(i int) string      { return string(v) }
func (v Generic[T]) Show() string         { return string(v) }
func AsAlias(v Label) Alias               { return string(v) }
func TargetAlias(v Label) string          { return Alias(v) }
func Ellipsis(v ...Label) string          { return string(v[0]) }
func Alternative(v Label) string { return string(v + other) }
func Extra(v Label, other string) string { return string(v) }
func TwoInputs(v Label) (string, string) { return string(v), string(v) }
func NamedResult(v Label) (out string)   { return string(v) }
func Concat(v Label) string              { return string(v) + "!" }
func Indexed(v Bytes) string             { return string(v[0]) }
func Integer(v int) string               { return string(v) }
func Slice(v Bytes) string               { return string(v) }
func Two() string                        { return string("a") }
func Twice(v Label) string               { return string(v); return string(v) }
`

func TestStringConversionRefusals(t *testing.T) {
	report, _ := analyzeSource(t, stringConversionRefusals)
	if report.IllTyped {
		t.Fatal(report.TypeErrors)
	}
	for _, r := range report.Results {
		if r.Kind == analysis.TargetFunction && r.Time.Supported() {
			t.Errorf("%s: expected unknown cost, got %s", r.Name, describeBound(r))
		}
		for _, assumption := range r.Time.Assumptions {
			if strings.Contains(assumption, "predeclared type string") {
				t.Errorf("unexpected conversion proof at line %d", r.Target.Range.Start.Line)
			}
		}
	}
}

func TestStringConversionShadow(t *testing.T) {
	src := decl("type string = []byte", "type Label string", "func Text(v Label) string {return string(v)}")
	report, _ := analyzeSource(t, src)
	if report.IllTyped || resultAt(t, report, src, "func Text").Time.Supported() {
		t.Fatalf("shadowed string:\n%s", dumpResults(report))
	}
}

// bytesToStringFile holds the positive fixtures for the byte variant, one per
// line. The parameter name b pins the first symbol of the closed byte-length
// set, and OwnsN and OwnsM pin the symbol the dimension picks when the
// parameter already owns the first choice or the second.
const bytesToStringFile = `package demo

func Text(b []byte) string  { return string(b) }
func OwnsN(n []byte) string { return string(n) }
func OwnsM(m []byte) string { return string(m) }
`

// TestBytesToStringIsConditionalLinear checks the supported shape in all three
// scopes the rule records: the declaration, its sole return and the conversion
// itself each report an independent conditional Θ(1 + symbol) bound over the
// parameter's byte length, with the dimension the QA byte-length check admits.
// Every fixture is type-checked before its bound is asserted, no result claims
// space or any other foreign fact, and no reason, evidence slice or assumption
// slice is shared between the three targets.
func TestBytesToStringIsConditionalLinear(t *testing.T) {
	report, _ := analyzeSource(t, bytesToStringFile)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	for _, tc := range []struct{ name, parameter, symbol string }{
		{"Text", "b", "n"},
		{"OwnsN", "n", "m"},
		{"OwnsM", "m", "n"},
	} {
		want := "Θ(1 + " + tc.symbol + ")/conditional"
		dim := analysis.Dimension{Name: tc.parameter, Symbol: tc.symbol,
			Definition: tc.symbol + " = len(" + tc.parameter + ") in bytes"}
		anchors := []string{"func " + tc.name, "return string(" + tc.parameter + ")",
			"string(" + tc.parameter + ")"}
		reasons := map[string]bool{}
		evidence := map[*string]bool{}
		assumptions := map[*string]bool{}
		for _, anchor := range anchors {
			result := resultAt(t, report, bytesToStringFile, anchor)
			b := result.Time
			if describeBound(result) != want || b.Growth != analysis.GrowthLinear ||
				b.Dimension != dim || carriesAForeignFact(result) || result.Reason == "" {
				t.Fatalf("unexpected bound for %q:\n%s", anchor, dumpResults(report))
			}
			text := strings.Join(b.Evidence, " ")
			for _, phrase := range []string{"predeclared string type", "invalid UTF-8",
				"no rune decoding", "byte-copy model", "empty input still pays", dim.Definition} {
				if !strings.Contains(text, phrase) {
					t.Fatalf("missing evidence %q for %q:\n%s", phrase, anchor, dumpResults(report))
				}
			}
			joined := strings.Join(b.Assumptions, " | ")
			if len(b.Assumptions) != 4 ||
				!strings.Contains(joined, "completes successfully") ||
				!strings.Contains(joined, "byte-copy cost model") ||
				!strings.Contains(joined, "predeclared type string") ||
				!strings.Contains(joined, "predeclared type byte") {
				t.Fatalf("assumptions do not state the materialization, the cost model and both shadows for %q:\n%s",
					anchor, dumpResults(report))
			}
			if reasons[result.Reason] || evidence[&b.Evidence[0]] || assumptions[&b.Assumptions[0]] {
				t.Errorf("scope or mutable proof data shared at %q", anchor)
			}
			reasons[result.Reason] = true
			evidence[&b.Evidence[0]] = true
			assumptions[&b.Assumptions[0]] = true
		}
	}
}

const bytesToStringRefusals = `package demo

type Bytes []byte
type Alias = []byte
type StringAlias = string

var fallback []byte

func Defined(v Bytes) string               { return string(v) }
func Aliased(v Alias) string               { return string(v) }
func RuneSlice(v []rune) string            { return string(v) }
func Uint8Slice(v []uint8) string          { return string(v) }
func (v Bytes) Text() string               { return string(v) }
func OtherInput(v []byte) string           { return string(fallback) }
func Subslice(v []byte) string             { return string(v[1:]) }
func Called(v []byte) string               { return string(append(v)) }
func NamedResult(v []byte) (out string)    { return string(v) }
func TwoParams(v []byte, w []byte) string  { return string(v) }
func ResultAlias(v []byte) StringAlias     { return string(v) }
`

// TestBytesToStringRefusals covers the well-typed boundaries the byte rule
// refuses: a defined slice and its method, alias spellings of the parameter
// and the result, []rune and []uint8, an operand that is not the parameter,
// a subslice, a call, a named result and a second parameter. Each function
// keeps its unknown cost, and no result anywhere in the fixture carries a
// byte-conversion proof.
func TestBytesToStringRefusals(t *testing.T) {
	report, _ := analyzeSource(t, bytesToStringRefusals)
	if report.IllTyped {
		t.Fatal(report.TypeErrors)
	}
	for _, r := range report.Results {
		if r.Kind == analysis.TargetFunction && r.Time.Supported() {
			t.Errorf("%s: expected unknown cost, got %s", r.Name, describeBound(r))
		}
		for _, assumption := range r.Time.Assumptions {
			if strings.Contains(assumption, "predeclared type string") ||
				strings.Contains(assumption, "predeclared type byte") ||
				strings.Contains(assumption, "materializes its result") {
				t.Errorf("unexpected conversion proof at line %d", r.Target.Range.Start.Line)
			}
		}
	}
}

// TestBytesToStringShadow keeps the shadowed near misses isolated: either
// predeclared type replaced by a package-level alias leaves the fixture
// well typed, but the rule refuses the declaration instead of trusting the
// spelling.
func TestBytesToStringShadow(t *testing.T) {
	for _, shadow := range []string{"type byte = rune", "type string = []byte"} {
		t.Run(shadow, func(t *testing.T) {
			src := decl(shadow, "func Text(b []byte) string { return string(b) }")
			report, _ := analyzeSource(t, src)
			if report.IllTyped || resultAt(t, report, src, "func Text").Time.Supported() {
				t.Fatalf("shadowed conversion type:\n%s", dumpResults(report))
			}
		})
	}
}

// TestBytesToStringRefusesIllTyped isolates the malformed input: the result is
// not a string, so the checker reports a problem and the declaration keeps its
// unknown cost even though the conversion shape alone looks supported.
func TestBytesToStringRefusesIllTyped(t *testing.T) {
	src := decl("func Text(b []byte) int { return string(b) }")
	report, _ := analyzeSource(t, src)
	if !report.IllTyped || len(report.TypeErrors) == 0 {
		t.Fatalf("expected a type error, got none:\n%s", dumpResults(report))
	}
	if declarationOf(t, report, "Text").Time.Supported() {
		t.Errorf("claimed a bound for an ill-typed declaration:\n%s", dumpResults(report))
	}
}

// The declaration, return and conversion each need independent evidence.
// Naming the parameter n reserves that symbol, so its byte length uses m.
func TestStringToBytesIsConditionalLinear(t *testing.T) {
	for _, tc := range []struct{ parameter, symbol string }{
		{"x", "n"},
		{"n", "m"},
	} {
		t.Run(tc.parameter, func(t *testing.T) {
			src := decl("func F(" + tc.parameter + " string)[]byte{return []byte(" + tc.parameter + ")}")
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			want := "Θ(1 + " + tc.symbol + ")/conditional"
			dim := analysis.Dimension{Name: tc.parameter, Symbol: tc.symbol,
				Definition: tc.symbol + " = len(" + tc.parameter + ") in bytes"}
			anchors := []string{"func F", "return []byte", "[]byte(" + tc.parameter + ")"}
			reasons := map[string]bool{}
			evidence := map[*string]bool{}
			assumptions := map[*string]bool{}
			for _, anchor := range anchors {
				result := resultAt(t, report, src, anchor)
				b := result.Time
				if describeBound(result) != want || b.Growth != analysis.GrowthLinear ||
					b.Dimension != dim || carriesAForeignFact(result) || result.Reason == "" {
					t.Fatalf("unexpected bound for %q:\n%s", anchor, dumpResults(report))
				}
				text := strings.Join(b.Evidence, " ")
				for _, phrase := range []string{"predeclared byte", "invalid UTF-8",
					"no rune decoding", "byte-copy model", "empty input still pays", dim.Definition} {
					if !strings.Contains(text, phrase) {
						t.Fatalf("missing evidence %q for %q:\n%s", phrase, anchor, dumpResults(report))
					}
				}
				joined := strings.Join(b.Assumptions, " | ")
				if len(b.Assumptions) != 4 ||
					!strings.Contains(joined, "completes successfully") ||
					!strings.Contains(joined, "byte-copy cost model") ||
					!strings.Contains(joined, "predeclared type string") ||
					!strings.Contains(joined, "predeclared type byte") {
					t.Fatalf("assumptions do not state the materialization, the cost model and both shadows for %q:\n%s",
						anchor, dumpResults(report))
				}
				if reasons[result.Reason] || evidence[&b.Evidence[0]] || assumptions[&b.Assumptions[0]] {
					t.Errorf("scope or mutable proof data shared at %q", anchor)
				}
				reasons[result.Reason] = true
				evidence[&b.Evidence[0]] = true
				assumptions[&b.Assumptions[0]] = true
			}
		})
	}
}

// TestStringToBytesRefusals covers the well-typed boundaries the reverse rule
// refuses: a result spelled []uint8, a []rune conversion, a parameter aliased
// to string, a method receiver, an operand that is not the parameter, and a
// shadowed byte. Each named function keeps its unknown cost, and the malformed
// conversion stays unknown behind its type error instead.
func TestStringToBytesRefusals(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"uint8 result", decl("func F(x string)[]uint8{return []byte(x)}")},
		{"rune conversion", decl("func F(x string)[]rune{return []rune(x)}")},
		{"aliased string parameter", decl("type Alias = string", "func F(x Alias)[]byte{return []byte(x)}")},
		{"method receiver", decl("type Label string", "func (s Label) F()[]byte{return []byte(s)}")},
		{"another operand", decl("var fallback string", "func F(x string)[]byte{return []byte(fallback)}")},
		{"shadowed byte", decl("type byte = rune", "func F(x string)[]byte{return []byte(x)}")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardRefusal(t, tc.src, "F")
		})
	}
	checkGuardIllTyped(t, decl("func F(x string)[]byte{return []byte(missing)}"), "F")
}
