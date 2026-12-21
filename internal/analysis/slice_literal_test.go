package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// sliceLiteralFile holds one positive fixture per supported shape, each on one
// line so the shape it pins is readable at a glance. Shadows pins the checker's
// identity against a package-level constant of the same spelling, and Paren
// pins the transparent wrapper.
const sliceLiteralFile = `package demo

const open = "["
const shut string = "]"
type Alias = string
const aliasPart Alias = "("

func Words() []string                    { return []string{"a", "b"} }
func Empty() []string                    { return []string{} }
func Echo(s string) []string             { return []string{s} }
func Grouped(a, b string) []string       { return []string{a, b, "!"} }
func TwoFields(a, b string, c string) []string { return []string{a, b, c} }
func Constants(s string) []string        { return []string{open, s, shut} }
func Aliased(s string) []string          { return []string{aliasPart, s} }
func Shadows(open string) []string       { return []string{open} }
func Repeated(s string) []string         { return []string{s, s} }
func Paren(s string) []string            { return ([]string{s, "!"}) }
`

// TestSliceLiteralConditional pins the supported shapes and what their proof
// claims: a conditional Θ(1) on the declaration and its sole return, resting
// on the one explicit assumption. Every fixture is type-checked before its
// bound is asserted, and no result claims space, cases or any other foreign
// fact. The anchors are unique return texts, so each return resolves to its
// own fixture line.
func TestSliceLiteralConditional(t *testing.T) {
	report, _ := analyzeSource(t, sliceLiteralFile)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	for _, tc := range []struct{ name, closing string }{
		{"Words", `return []string{"a", "b"}`},
		{"Empty", "return []string{}"},
		{"Echo", "return []string{s}"},
		{"Grouped", `return []string{a, b, "!"}`},
		{"TwoFields", "return []string{a, b, c}"},
		{"Constants", "return []string{open, s, shut}"},
		{"Aliased", "return []string{aliasPart, s}"},
		{"Shadows", "return []string{open}"},
		{"Repeated", "return []string{s, s}"},
		{"Paren", `return ([]string{s, "!"})`},
	} {
		declaration := declarationOf(t, report, tc.name)
		closing := wantResult(t, report, sliceLiteralFile, analysis.TargetStatement, tc.closing)
		for _, result := range []analysis.Result{declaration, closing} {
			if got := describeBound(result); got != conditionalBound {
				t.Errorf("%s: bound = %s, want %s\n  reason: %s", tc.name, got, conditionalBound, result.Reason)
				continue
			}
			if result.Time.Certainty != analysis.CertaintyConditional || len(result.Time.Assumptions) != 1 ||
				!strings.Contains(result.Time.Assumptions[0], "construction succeeds") ||
				!strings.Contains(result.Time.Assumptions[0], "constant work") {
				t.Errorf("%s: assumptions do not state the precondition: %v", tc.name, result.Time.Assumptions)
			}
			if len(result.Time.Evidence) == 0 {
				t.Errorf("%s: supported bound carries no evidence", tc.name)
				continue
			}
			proof := result.Reason + " " + strings.Join(result.Time.Evidence, " ")
			for _, phrase := range []string{"one return", "fixed by the source", "without scanning", "setup"} {
				if !strings.Contains(proof, phrase) {
					t.Errorf("%s: the proof lacks %q:\n%s", tc.name, phrase, proof)
				}
			}
			if !strings.Contains(result.Reason, "fixed literal of string descriptors") {
				t.Errorf("%s: reason %q does not name the proof", tc.name, result.Reason)
			}
			if result.Space != nil || carriesAForeignFact(result) {
				t.Errorf("%s: unexpected space or foreign facts", tc.name)
			}
		}
		if len(declaration.Time.Evidence) > 0 && len(closing.Time.Evidence) > 0 &&
			&declaration.Time.Evidence[0] == &closing.Time.Evidence[0] {
			t.Errorf("%s: declaration and return share the evidence slice", tc.name)
		}
		if len(declaration.Time.Assumptions) > 0 && len(closing.Time.Assumptions) > 0 &&
			&declaration.Time.Assumptions[0] == &closing.Time.Assumptions[0] {
			t.Errorf("%s: declaration and return share the assumption slice", tc.name)
		}
	}
}

// sliceLiteralRefusals holds the well-typed shapes the rule turns away. Each
// fixture keeps the rest of the declaration in the admitted shape, so the
// refused part is what pins. Every fixture type-checks, so the rule, not a
// type error, is what refuses each shape.
const sliceLiteralRefusals = `package demo

type Alias = string
type Strings = []string
type Names []string
type Rank string
type rec struct{}

var Held string
var heldBox struct{ Name string }

func Keyed() []string             { return []string{0: "a"} }
func KeyedTwo(s string) []string  { return []string{2: "x"} }
func NoOp(s string) []string      { return []string{s + ""} }
func FixedJoin(s string) []string { return []string{"a" + "b", s + "!"} }
func PairTree(s, t string) []string { return []string{s + t} }
func CalledTree(s string) []string  { return []string{Repeat() + s} }
func ConvertedTree(s string) []string { return []string{string(rune(65)) + s} }
func Partial(s string) []string      { return []string{s + "!", Held} }
func Called() []string            { return []string{Repeat()} }
func Repeat() string              { return "a" }
func Converted() []string         { return []string{string(rune(65))} }
func Global() []string            { return []string{Held} }
func FieldRead() []string         { return []string{heldBox.Name} }
func AliasedParam(s Alias) []string { return []string{"a"} }
func AliasedResult() Strings      { return []string{"a"} }
func AliasedLiteral() []string    { return Strings{"a"} }
func DefinedLiteral() []string    { return Names{"a"} }
func DefinedParam(r Rank) []string { return []string{"a"} }
func (r rec) Method() []string    { return []string{"a"} }
func Generic[T any]() []string    { return []string{"a"} }
func Vargs(xs ...string) []string { return []string{"a"} }
func Unnamed(string) []string     { return []string{"a"} }
func Blank(_ string) []string     { return []string{"a"} }
func Numbered(n int) []string     { return []string{"a"} }
func NamedResult() (out []string) { return []string{"a"} }
func Guarded(b *rec) []string     { if b == nil { return nil }; return []string{} }
`

// TestSliceLiteralRefusalsStayUnknown covers the well-typed refusals: each
// named declaration reports an unknown bound. The report-wide shapes are not
// asserted; only the targeted declarations are read.
func TestSliceLiteralRefusalsStayUnknown(t *testing.T) {
	report, _ := analyzeSource(t, sliceLiteralRefusals)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	for _, name := range []string{
		"Keyed", "KeyedTwo", "NoOp", "FixedJoin", "PairTree", "CalledTree", "ConvertedTree",
		"Partial", "Called", "Converted", "Global", "FieldRead",
		"AliasedParam", "AliasedResult", "AliasedLiteral", "DefinedLiteral", "DefinedParam",
		"Method", "Generic", "Vargs", "Unnamed", "Blank", "Numbered", "NamedResult", "Guarded",
	} {
		result := declarationOf(t, report, name)
		if got := describeBound(result); got != boundUnknown {
			t.Errorf("%s: declaration reports %s, want it to stay unknown\n  reason: %s",
				name, got, result.Reason)
		}
	}
}

// sliceConcatFile holds one positive fixture per dynamic shape, each on one
// line so the shape it pins is readable at a glance. labels is the mixed form
// the rule was extended for: a fixed literal, a bare parameter and + trees in
// one literal, the repeated tree beside the single-occurrence ones. OwnsN pins
// the symbol the byte-length dimension picks when the parameter owns the first
// choice.
const sliceConcatFile = `package demo

const open = "["

func labels(symbol string) []string { return []string{"count", symbol, "each " + symbol + " steps", symbol + symbol} }
func Tail(s string) []string        { return []string{s + "!"} }
func Mixed(s string) []string       { return []string{s, open, "each " + s + " done"} }
func Twice(s string) []string       { return []string{"a" + s + "b", s + s} }
func OwnsN(n string) []string       { return []string{"x" + n} }
`

// TestSliceLiteralConcatDynamic pins the dynamic one-parameter form: a literal
// holding at least one + tree over its single string parameter reports the
// conditional Θ(1 + symbol) bound on the declaration and its sole return, over
// the parameter's byte length. The assumptions state the concatenation pair the
// byte-copy model rests on plus the literal's own fixed setup and slot cost,
// distinct from computing the elements. Every fixture is type-checked before
// its bound is asserted, and no result claims space, cases or any other foreign
// fact. The anchors are unique return texts, so each return resolves to its
// own fixture line.
func TestSliceLiteralConcatDynamic(t *testing.T) {
	report, _ := analyzeSource(t, sliceConcatFile)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	for _, tc := range []struct{ name, parameter, symbol, closing string }{
		{"labels", "symbol", "n", `return []string{"count", symbol, "each " + symbol + " steps", symbol + symbol}`},
		{"Tail", "s", "n", `return []string{s + "!"}`},
		{"Mixed", "s", "n", `return []string{s, open, "each " + s + " done"}`},
		{"Twice", "s", "n", `return []string{"a" + s + "b", s + s}`},
		{"OwnsN", "n", "m", `return []string{"x" + n}`},
	} {
		want := "Θ(1 + " + tc.symbol + ")/conditional"
		dim := analysis.Dimension{Name: tc.parameter, Symbol: tc.symbol,
			Definition: tc.symbol + " = len(" + tc.parameter + ") in bytes"}
		declaration := declarationOf(t, report, tc.name)
		closing := wantResult(t, report, sliceConcatFile, analysis.TargetStatement, tc.closing)
		for _, result := range []analysis.Result{declaration, closing} {
			if got := describeBound(result); got != want {
				t.Errorf("%s: bound = %s, want %s\n  reason: %s", tc.name, got, want, result.Reason)
				continue
			}
			if result.Time.Growth != analysis.GrowthLinear || result.Time.Dimension != dim {
				t.Errorf("%s: growth or dimension = %v %+v, want linear %+v",
					tc.name, result.Time.Growth, result.Time.Dimension, dim)
			}
			assumptions := strings.Join(result.Time.Assumptions, " | ")
			if len(result.Time.Assumptions) != 3 ||
				!strings.Contains(assumptions, "completes successfully") ||
				!strings.Contains(assumptions, "byte-copy cost model") ||
				!strings.Contains(assumptions, "constant work for every element slot plus the fixed setup") {
				t.Errorf("%s: assumptions do not pair the build, the cost model and the slot cost: %v",
					tc.name, result.Time.Assumptions)
			}
			if len(result.Time.Evidence) == 0 {
				t.Errorf("%s: supported bound carries no evidence", tc.name)
				continue
			}
			proof := result.Reason + " " + strings.Join(result.Time.Evidence, " ")
			for _, phrase := range []string{"source-fixed", "byte-copy", "matched from below", "constant setup"} {
				if !strings.Contains(proof, phrase) {
					t.Errorf("%s: the proof lacks %q:\n%s", tc.name, phrase, proof)
				}
			}
			if result.Space != nil || carriesAForeignFact(result) {
				t.Errorf("%s: unexpected space or foreign facts", tc.name)
			}
		}
		if len(declaration.Time.Evidence) > 0 && len(closing.Time.Evidence) > 0 &&
			&declaration.Time.Evidence[0] == &closing.Time.Evidence[0] {
			t.Errorf("%s: declaration and return share the evidence slice", tc.name)
		}
		if len(declaration.Time.Assumptions) > 0 && len(closing.Time.Assumptions) > 0 &&
			&declaration.Time.Assumptions[0] == &closing.Time.Assumptions[0] {
			t.Errorf("%s: declaration and return share the assumption slice", tc.name)
		}
	}
}
