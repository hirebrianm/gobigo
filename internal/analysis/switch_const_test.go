package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// Errors in one declaration must leave its valid siblings analyzable.
const switchFile = `package demo

type Kind int
type Code[T any] int
type Name string
type Alias = string

const Alpha, Beta Kind = 1, 1
var label Kind = 2
var text = "alpha"

func (k Kind) Label() string {
	switch k { case Alpha: return "alpha"; default: return "kind" }
}

func Max(u uint64) string {
	switch u { case 0xffffffffffffffff: return "max"; default: return "less" }
}

func Sibling(k Kind) string {
	for i := Kind(0); i < k; i++ { println(i) }
	switch k { case Alpha: return "alpha"; default: return "kind" }
}

func (c Code[T]) Label() string {
	switch c { case 0: return "zero"; default: return "many" }
}

func Defined(k Kind) Name {
	switch k { case Alpha: return "alpha"; default: return "kind" }
}

func Aliased(k Kind) Alias {
	switch k { case Alpha: return "alpha"; default: return "kind" }
}

func Arith(k Kind) string {
	switch k { case 1 - 1: return "zero"; default: return "other" }
}

func Conversion(k Kind) string {
	switch k { case (Kind(Alpha)): return "one"; default: return "other" }
}

func Tagged(k Kind) string {
	switch label { case Alpha: return "alpha"; default: return "kind" }
}

func Shadow(k Kind) string {
	switch k { case label: return "two"; default: return "kind" }
}

func OnlyDefault(k Kind) string {
	switch k {
	default:
		return "kind"
	}
}

func Concat(k Kind) string {
	switch k { case Alpha: return "al" + "pha"; default: return "kind" }
}

func Variable(k Kind) string {
	switch k { case Alpha: return text; default: return "kind" }
}

func WithInit(k Kind) string {
 switch println(k); k {case 0: return "a"; default: return "b"}
}

func SideEffect(k Kind) string {
 switch k {case 0: println(k); return "a"; default: return "b"}
}

func Named(k Kind) (out string) {
 switch k {case 0: return "a"; default: return "b"}
}

// Even unreachable extra statements fall outside the exact source shape.
func AfterSwitch(k Kind) string {
 switch k {case 1: return "a"; default: return "b"}
 return "extra"
}

func AfterReturn(k Kind) string {
 switch k {case 1: return "a"; return "extra"; default: return "b"}
}

func Dup(k Kind) string {
	switch k {
	case Alpha:
		return "one"
	case Beta:
		return "two"
	default:
		return "kind"
	}
}

type Count = int
type IntAlias = Code[int]

func AliasedInput(c Count) string {
	switch c { case 1, 2: return "one"; default: return "other" }
}

func Instantiated(i Code[int]) string {
	switch i { case 0: return "zero"; default: return "many" }
}

func AliasedGeneric(i IntAlias) string {
	switch i { case 0: return "zero"; default: return "many" }
}

func Fraction(x float64) string {
	switch x { case 0: return "zero"; default: return "other" }
}
`

func TestSwitchConstantTime(t *testing.T) {
	report, _ := analyzeSource(t, switchFile)
	for _, expectation := range []struct {
		anchor string
		bound  string
	}{
		{"func (k Kind) Label", establishedBound},
		{"func Max", establishedBound},
		{"func AliasedInput", establishedBound},
		{"func Sibling", boundUnknown},
		{"func Instantiated", boundUnknown},
		{"func AliasedGeneric", boundUnknown},
		{"func Fraction", boundUnknown},
		{"func (c Code[T]) Label", boundUnknown},
		{"func Defined", boundUnknown},
		{"func Aliased", boundUnknown},
		{"func Arith", boundUnknown},
		{"func Conversion", boundUnknown},
		{"func Tagged", boundUnknown},
		{"func Shadow", boundUnknown},
		{"func OnlyDefault", boundUnknown},
		{"func Concat", boundUnknown},
		{"func Variable", boundUnknown},
		{"func Dup", boundUnknown},
		{"func AfterSwitch", boundUnknown},
		{"func AfterReturn", boundUnknown},
		{"func WithInit", boundUnknown},
		{"func SideEffect", boundUnknown},
		{"func Named", boundUnknown},
	} {
		result := findResult(t, report, switchFile, analysis.TargetFunction, expectation.anchor)
		if result == nil {
			t.Fatalf("no function result for %q", expectation.anchor)
		}
		if got := describeBound(*result); got != expectation.bound {
			t.Errorf("%s: bound = %s, want %s\n  reason: %s",
				expectation.anchor, got, expectation.bound, result.Reason)
		}
		if expectation.bound == establishedBound {
			if result.Space != nil {
				t.Errorf("%s: unexpected space measure", expectation.anchor)
			}
			if len(result.Time.Assumptions) != 0 ||
				!strings.Contains(result.Reason, "fixed list of integer cases") {
				t.Errorf("%s: reason %q with assumptions %v does not state the fixed case list",
					expectation.anchor, result.Reason, result.Time.Assumptions)
			}
		}
	}
}
