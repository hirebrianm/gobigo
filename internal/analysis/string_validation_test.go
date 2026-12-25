package analysis_test

import (
	"go/ast"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// stringValidationFile holds one fixture per supported validation scan and one per
// refused shape, each on one line so the shape it pins is readable at a glance.
const stringValidationFile = `package demo

type Rank int

type MyString string

type Flag bool

var other string
var total int
var limit rune = 127
var flagged bool

func isOdd(r rune) bool { return r > 2 }

func Valid(s string) bool { ok := true; for _, r := range s { if r < ' ' || r == 127 { ok = false } }; return ok }
func Single(s string) bool { ok := true; for _, r := range s { if r == 127 { ok = false } }; return ok }
func Reversed(s string) bool { ok := true; for _, r := range s { if 127 == r || ' ' < r { ok = false } }; return ok }
func Grouped(s string) bool { ok := true; for _, r := range s { if (r < '0' || r > '9') && r != 'x' { ok = false } }; return ok }
func Wide(s string) bool { ok := true; for _, r := range s { if r >= '界' || r <= 'a' { ok = false } }; return ok }
func OwnsN(n string) bool { ok := true; for _, r := range n { if r < ' ' { ok = false } }; return ok }
func OwnsSymbol(s string) bool { n := true; for _, r := range s { if r < ' ' { n = false } }; return n }

func SecondParam(s, t string) bool { ok := true; for _, r := range s { if r < ' ' { ok = false } }; return ok }
func Keyed(s string) bool { ok := true; for i, r := range s { if r < ' ' && i >= 0 { ok = false } }; return ok }
func RangedElsewhere(s string) bool { ok := true; for _, r := range other { if r < ' ' { ok = false } }; return ok }
func WrongType(s MyString) bool { ok := true; for _, r := range s { if r < ' ' { ok = false } }; return ok }
func NamedResult(s string) (ok bool) { for _, r := range s { if r < ' ' { ok = false } }; return }
func WrongResult(s string) Flag { ok := true; for _, r := range s { if r < ' ' { ok = false } }; return Flag(ok) }
func WrongInit(s string) bool { ok := false; for _, r := range s { if r < ' ' { ok = false } }; return ok }
func StoreTrue(s string) bool { ok := true; for _, r := range s { if r < ' ' { ok = true } }; return ok }
func StoreOther(s string) bool { ok := true; for _, r := range s { if r < ' ' { flagged = false } }; return ok }
func StoreTwice(s string) bool { ok := true; for _, r := range s { if r < ' ' { ok = false; ok = false } }; return ok }
func Breaks(s string) bool { ok := true; for _, r := range s { if r < ' ' { break } }; return ok }
func ElseIf(s string) bool { ok := true; for _, r := range s { if r < ' ' { ok = false } else { ok = true } }; return ok }
func IfInit(s string) bool { ok := true; for _, r := range s { if ok := r < ' '; ok { ok = false } }; return ok }
func CallCondition(s string) bool { ok := true; for _, r := range s { if isOdd(r) || r == 127 { ok = false } }; return ok }
func VarOperand(s string) bool { ok := true; for _, r := range s { if r == limit { ok = false } }; return ok }
func NoValue(s string) bool { ok := true; for range s { if 'a' < 'z' { ok = false } }; return ok }
func ExtraWork(s string) bool { ok := true; for _, r := range s { if r < ' ' { ok = false } }; total++; return ok }
func GenericScan[T any](s string) bool { ok := true; for _, r := range s { if r < ' ' { ok = false } }; return ok }
func (rank Rank) Method(s string) bool { ok := true; for _, r := range s { if r < ' ' { ok = false } }; return ok }
`

// A package-level declaration of a predeclared name shadows it for the whole file,
// so these shapes live in fixtures of their own and pin the universe identity the
// flag's initializer and its store are matched against.
const stringValidationTrueShadowFile = `package demo

const true = false

func ShadowedTrue(s string) bool { ok := true; for _, r := range s { if r < ' ' { ok = false } }; return ok }
`

const stringValidationFalseShadowFile = `package demo

var false bool

func ShadowedFalse(s string) bool { ok := true; for _, r := range s { if r < ' ' { ok = false } }; return ok }
`

func TestStringValidationIsLinearInBothScopes(t *testing.T) {
	report, _ := analyzeSource(t, stringValidationFile)
	for _, tc := range []struct{ name, parameter, symbol string }{
		{"Valid", "s", "n"}, {"Single", "s", "n"}, {"Reversed", "s", "n"},
		{"Grouped", "s", "n"}, {"Wide", "s", "n"}, {"OwnsN", "n", "m"},
		{"OwnsSymbol", "s", "m"},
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
		dim := analysis.Dimension{Name: tc.parameter, Symbol: tc.symbol, Definition: tc.symbol + " = len(" + tc.parameter + ") in bytes"}
		for _, v := range found {
			if describeBound(v) != "Θ(1 + "+tc.symbol+")/established" || v.Time.Dimension != dim || len(v.Time.Assumptions) != 0 {
				t.Errorf("%s %v: %s (%+v)", tc.name, v.Kind, describeBound(v), v.Time.Dimension)
			}
			probe := v
			probe.Space = nil
			if carriesAForeignFact(probe) {
				t.Errorf("%s: unexpected extra fact", tc.name)
			}
			text := v.Reason + " " + strings.Join(v.Time.Evidence, " ")
			for _, part := range []string{"one and four bytes", "invalid UTF-8", "checks every rune"} {
				if !strings.Contains(text, part) {
					t.Errorf("%s %v: missing %q in %s", tc.name, v.Kind, part, text)
				}
			}
		}
		if found[1].Space != nil {
			t.Errorf("%s: the loop carries a storage record this rule does not state", tc.name)
		}
		if decl.Space != nil {
			t.Errorf("%s: the declaration states storage this rule does not infer: %+v", tc.name, *decl.Space)
		}
	}
}

func TestStringValidationRefusalsStayUnknown(t *testing.T) {
	report, _ := analyzeSource(t, stringValidationFile)
	for _, anchor := range []string{
		"func SecondParam", "func Keyed", "func RangedElsewhere",
		"func WrongType", "func NamedResult", "func WrongResult", "func WrongInit",
		"func StoreTrue", "func StoreOther", "func StoreTwice", "func Breaks",
		"func ElseIf", "func IfInit", "func CallCondition", "func VarOperand",
		"func NoValue", "func ExtraWork", "func GenericScan", "func (rank Rank) Method",
	} {
		result := findResult(t, report, stringValidationFile, analysis.TargetFunction, anchor)
		if result == nil {
			t.Fatalf("no function result for %q", anchor)
		}
		if got := describeBound(*result); got != boundUnknown {
			t.Errorf("%s: declaration reports %s, want it to stay unknown\n  reason: %s",
				anchor, got, result.Reason)
		}
	}
}

func TestStringValidationRefusesShadowedBooleanConstants(t *testing.T) {
	for _, tc := range []struct{ file, function string }{
		{stringValidationTrueShadowFile, "ShadowedTrue"},
		{stringValidationFalseShadowFile, "ShadowedFalse"},
	} {
		report, _ := analyzeSource(t, tc.file)
		result := declarationOf(t, report, tc.function)
		if got := describeBound(result); got != boundUnknown {
			t.Errorf("%s: declaration reports %s, want it to stay unknown\n  reason: %s",
				tc.function, got, result.Reason)
		}
	}
}
