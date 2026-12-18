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

func TestSwitchConstantCases(t *testing.T) {
	for _, tc := range []struct{ name, extra, param, result, body, want string }{
		{"string label", "", "string", "bool", `case "a", "b": return true; default: return false`, establishedBound},
		{"variable result", "var x int", "string", "int", `case "yes": return x; default: return -1`, boundUnknown},
		{"named string", "type Mode string;const enabled Mode = \"on\"", "Mode", "bool", `case enabled: return true; default: return false`, establishedBound},
		{"string to rune", "", "string", "rune", `case "one": return '1'; default: return 0`, establishedBound},
		{"string to string literal", "", "string", "string", `case "go": return "golang"; default: return ""`, establishedBound},
		{"integer to boolean", "", "int", "bool", `case 1: return true; default: return false`, establishedBound},
		{"integer to negative literal", "", "int", "int", `case 7: return -1; default: return 0`, establishedBound},
		{"integer to plus signed literal", "", "int", "int", `case 8: return +2; default: return 0`, establishedBound},
		{"case concatenation", "", "string", "bool", `case "x" + "!": return true; default: return false`, boundUnknown},
		{"case conversion", "", "string", "bool", `case string("x"): return true; default: return false`, boundUnknown},
		{"mutable case", "var c string", "string", "bool", `case c: return true; default: return false`, boundUnknown},
		{"callback case", "var f func() string", "string", "bool", `case f(): return true; default: return false`, boundUnknown},
		{"shadowed true", "var true bool", "string", "bool", `case "a": return true; default: return false`, boundUnknown},
		{"computed return", "", "string", "int", `case "a": return len(tag); default: return 0`, boundUnknown},
		{"arithmetic case", "", "int", "bool", `case tag * 2: return true; default: return false`, boundUnknown},
		{"concatenated string return", "", "string", "string", `case "a": return "go" + "lang"; default: return ""`, boundUnknown},
		{"side effect before return", "var x int", "string", "bool", `case "a": x = 1; return true; default: return false`, boundUnknown},
		{"callback result in default", "var f func() bool", "string", "bool", `case "a": return true; default: return f()`, boundUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(tc.extra, "func Pick(tag "+tc.param+") "+tc.result+" {switch tag {"+tc.body+"}}")
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			r := declarationOf(t, report, "Pick")
			if got := describeBound(r); got != tc.want {
				t.Fatalf("got %s, want %s: %s", got, tc.want, r.Reason)
			}
			if tc.want == establishedBound && tc.param == "string" && !strings.Contains(strings.Join(r.Time.Evidence, " "), "byte comparison") {
				t.Errorf("missing string comparison evidence: %v", r.Time.Evidence)
			}
		})
	}
}

func TestSwitchFallbacks(t *testing.T) {
	for _, tc := range []struct{ name, extra, code, want string }{
		{"after switch", "", `func Pick(tag string) bool {switch tag {case "a", "b":return true};return false}`, establishedBound},
		{"default keeps input", "", `func Pick(tag string) string {switch tag {case "a":return "b";default:return tag}}`, establishedBound},
		{"different object", "var other string", `func Pick(tag string) string {switch tag {case "a":return "b"};return other}`, boundUnknown},
		{"trailing tag return", "", `func Pick(tag string) string {switch tag {case "a":return "b"};return tag}`, establishedBound},
		{"integer tag return", "", `func Pick(n int) int {switch n {case 1:return 2;case 2:return 3};return n}`, establishedBound},
		{"method receiver", "type label int", `func (l label) Pick() bool {switch l {case 1:return true};return false}`, establishedBound},
		{"extra return after default", "", `func Pick(tag string) string {switch tag {case "a":return "b";default:return tag};return "c"}`, boundUnknown},
		{"side effect after switch", "var side int", `func Pick(tag string) int {switch tag {case "a":return 1};side = 1;return 0}`, boundUnknown},
		{"computed return", "", `func Pick(tag string) string {switch tag {case "a":return "b"};return tag + tag}`, boundUnknown},
		{"mutated tag", "", `func Pick(tag string) string {switch tag {case "a":tag = "c"};return tag}`, boundUnknown},
		{"default only", "", `func Pick(tag string) string {switch tag {default:return tag}}`, boundUnknown},
		{"nondefault case returns tag", "", `func Pick(tag string) string {switch tag {case "a":return tag;default:return "b"}}`, boundUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, decl(tc.extra, tc.code))
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			r := declarationOf(t, report, "Pick")
			if got := describeBound(r); got != tc.want {
				t.Fatalf("got %s, want %s: %s", got, tc.want, r.Reason)
			}
			if tc.want != establishedBound {
				return
			}
			proof := strings.Join(r.Time.Evidence, " ")
			if strings.Contains(tc.code, ";return ") && strings.Contains(proof, "entire body is one switch") {
				t.Errorf("ignored trailing return: %s", proof)
			}
			if strings.Contains(tc.code, "return tag") && !strings.Contains(proof, "fixed-size descriptor") {
				t.Errorf("missing cost for returning the input: %s", proof)
			}
		})
	}
}
