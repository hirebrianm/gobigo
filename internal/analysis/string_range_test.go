package analysis_test

import (
	"go/ast"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// stringRangeFile holds one fixture per supported and refused shape, each on one line so
// the shape it pins is readable at a glance.
const stringRangeFile = `package demo

type Rank int

type MyString string

var other string
var total int

func Count(s string) int { n := 0; for range s { n++ }; return n }
func VarCount(s string) int { var n int; for range s { n++ }; return n }
func NamedResult(s string) (n int) { for range s { n++ }; return }
func NamedCount(s string) (c int) { for range s { c++ }; return c }

func OwnsN(n string) int { c := 0; for range n { c++ }; return c }
func OwnsBoth(m string) int { n := 0; for range m { n++ }; return n }

func RangedElsewhere(s string) int { n := 0; for range other { n++ }; return n }
func ReturnsElsewhere(s string) int { n := 0; for range s { n++ }; return total }
func ExtraBody(s string) int { n := 0; for range s { n++; n++ }; return n }
func ExtraWork(s string) int { n := 0; for range s { n++ }; total++; return n }
func Breaks(s string) int { n := 0; for range s { if n > 2 { break }; n++ }; return n }
func Guarded(s string) int { if s == "" { return 0 }; n := 0; for range s { n++ }; return n }
func Initialized(s string) int { n := 1; for range s { n++ }; return n }
func InitializedVar(s string) int { var n int = 1; for range s { n++ }; return n }
func WrongType(s MyString) int { n := 0; for range s { n++ }; return n }
func WrongResult(s string) int64 { n := 0; for range s { n++ }; return int64(n) }
func NarrowCounter(s string) int { var n int32; for range s { n++ }; return int(n) }
func ShadowedParam(s string) int { n := 0; s := []int{1}; for range s { n++ }; return n }
func ShadowedType(s string) int { type int = int32; n := 0; for range s { n++ }; return n }
func Second(s string, t string) int { n := 0; for range s { n++ }; return n }
func Grouped(s, t string) int { n := 0; for range s { n++ }; return n }
func Variadic(s ...string) int { n := 0; for range s { n++ }; return n }
func Keyed(s string) int { n := 0; for _, c := range s { n++ }; return n }
func Underscored(s string) int { n := 0; for _ = range s { n++ }; return n }
func BlankParam(_ string) int { n := 0; for range other { n++ }; return n }
func BlankResult(s string) (_ int) { for range s { total++ }; return }
func (r Rank) Method(s string) int { n := 0; for range s { n++ }; return n }
func Generic[T any](s string) int { n := 0; for range s { n++ }; return n }
func Summed(s string) int { n := 0; for range s { n += 1 }; return n }
func Called(s string) int { n := 0; for range s { n++ }; return n + total }
func Broken(s string) int { n := 0; for range s { n++ }; return n + missing }
`

// A package-level declaration of a predeclared name shadows it for the whole file, so
// this shape lives in a fixture of its own and pins the universe identity both the
// parameter and the result are matched against.
const stringRangeShadowFile = `package demo

type string map[int]int

type int int32

func Count(s string) int { n := 0; for range s { n++ }; return n }
`

func TestStringRangeRefusesShadowedPredeclaredTypes(t *testing.T) {
	report, _ := analyzeSource(t, stringRangeShadowFile)
	result := findResult(t, report, stringRangeShadowFile, analysis.TargetFunction, "func Count")
	if result == nil {
		t.Fatal("no function result for the shadowed fixture")
	}
	if got := describeBound(*result); got != boundUnknown {
		t.Errorf("declaration reports %s, want it to stay unknown\n  reason: %s", got, result.Reason)
	}
}

func TestStringRangeIsLinearInBothScopes(t *testing.T) {
	report, _ := analyzeSource(t, stringRangeFile)
	for _, tc := range []struct{ name, parameter, symbol string }{
		{"Count", "s", "m"}, {"VarCount", "s", "m"}, {"NamedResult", "s", "m"},
		{"NamedCount", "s", "n"}, {"OwnsN", "n", "m"}, {"OwnsBoth", "m", "k"},
	} {
		// Several declarations contain identical loop text. Match by enclosing
		// declaration so a missing result cannot borrow another loop's proof.
		decl := declarationOf(t, report, tc.name)
		found := []analysis.Result{decl}
		for _, r := range report.Results {
			if _, ok := r.Target.Node.(*ast.RangeStmt); ok && r.Target.Func == decl.Target {
				found = append(found, r)
			}
		}
		if len(found) != 2 {
			t.Fatalf("%s: expected one loop, found %d", tc.name, len(found)-1)
		}
		for _, v := range found {
			dim := analysis.Dimension{Name: tc.parameter, Symbol: tc.symbol, Definition: tc.symbol + " = len(" + tc.parameter + ") in bytes"}
			if describeBound(v) != "Θ(1 + "+tc.symbol+")/established" || v.Time.Dimension != dim || len(v.Time.Assumptions) != 0 {
				t.Errorf("%s %v: %s (%+v)", tc.name, v.Kind, describeBound(v), v.Time.Dimension)
			}
			if carriesAForeignFact(v) {
				t.Errorf("%s: unexpected extra fact", tc.name)
			}
			text := v.Reason + " " + strings.Join(v.Time.Evidence, " ")
			for _, part := range []string{"one and four bytes", "invalid UTF-8", "counts runes"} {
				if !strings.Contains(text, part) {
					t.Errorf("%s %v: missing %q in %s", tc.name, v.Kind, part, text)
				}
			}
		}
	}
}

func TestStringRangeRefusalsStayUnknown(t *testing.T) {
	report, _ := analyzeSource(t, stringRangeFile)
	for _, anchor := range []string{
		"func RangedElsewhere", "func ReturnsElsewhere", "func ExtraBody", "func ExtraWork",
		"func Breaks", "func Guarded", "func Initialized", "func InitializedVar", "func WrongType",
		"func WrongResult", "func NarrowCounter", "func ShadowedParam", "func ShadowedType",
		"func Second", "func Grouped", "func Variadic", "func Keyed", "func Underscored",
		"func BlankParam", "func BlankResult", "func (r Rank) Method", "func Generic", "func Summed",
		"func Called", "func Broken",
	} {
		result := findResult(t, report, stringRangeFile, analysis.TargetFunction, anchor)
		if result == nil {
			t.Fatalf("no function result for %q", anchor)
		}
		if got := describeBound(*result); got != boundUnknown {
			t.Errorf("%s: declaration reports %s, want it to stay unknown\n  reason: %s",
				anchor, got, result.Reason)
		}
	}
}
