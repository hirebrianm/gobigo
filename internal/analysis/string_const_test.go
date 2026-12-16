package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// Keep literal text separate from call syntax. The built-ins below
// could resolve to ordinary functions in a sibling file.
const stringConstFile = `package demo

const kept = "alpha"
var held = "beta"

type Name string
type Alias = string

func Quoted() string  { return "alpha" }
func Raw() string     { return ` + "`alpha\nbeta`" + ` }
func Paren() string   { return ("alpha") }
func Constant() string { return kept }
func Joined() string  { return "al" + "pha" }
func QuotedCall() string { return "min(a, b)" }

func Folded() string { return string(kept) }
func Label() string  { return min("a", "b") }
func Nested() string { return "x" + max("a", "b") }
func Letter() string { return string(rune(len("A"))) }
func (r Name) Method() string { return "alpha" }

func Variable() string { return held }
func Wrapper() string  { return Quoted() }
func Named() (out string) { return "alpha" }
func Defined() Name { return "alpha" }
func Aliased() Alias { return "alpha" }
func Iface() interface{} { return "alpha" }
func Two() (string, string) { return "alpha", "beta" }
func Param(s string) string { return "alpha" }
func Vargs(xs ...string) string { return "alpha" }
func Generic[T any]() string { return "alpha" }
func Unreachable() string { return "alpha"; return "other" }
func Extra() string { println("x"); return "alpha" }
func NoBody() string
`

func TestStringConstConstantTime(t *testing.T) {
	report, _ := analyzeSource(t, stringConstFile)
	for _, expectation := range []struct {
		anchor  string
		bound   string
		literal bool
	}{
		{"func Quoted", establishedBound, true},
		{"func Raw", establishedBound, true},
		{"func Paren", establishedBound, false},
		{"func Constant", establishedBound, false},
		{"func Joined", establishedBound, false},
		{"func QuotedCall", establishedBound, true},
		{"func Folded", boundUnknown, false},
		{"func Label", boundUnknown, false},
		{"func Nested", boundUnknown, false},
		{"func Letter", boundUnknown, false},
		{"func (r Name) Method", boundUnknown, false},
		{"func Variable", boundUnknown, false},
		{"func Wrapper", boundUnknown, false},
		{"func Named", boundUnknown, false},
		{"func Defined", boundUnknown, false},
		{"func Aliased", boundUnknown, false},
		{"func Iface", boundUnknown, false},
		{"func Two", boundUnknown, false},
		{"func Param", boundUnknown, false},
		{"func Vargs", boundUnknown, false},
		{"func Generic", boundUnknown, false},
		{"func Unreachable", boundUnknown, false},
		{"func Extra", boundUnknown, false},
		{"func NoBody", boundUnknown, false},
	} {
		result := findResult(t, report, stringConstFile, analysis.TargetFunction, expectation.anchor)
		if result == nil {
			t.Fatalf("no function result for %q", expectation.anchor)
		}
		if got := describeBound(*result); got != expectation.bound {
			t.Errorf("%s: bound = %s, want %s\n  reason: %s",
				expectation.anchor, got, expectation.bound, result.Reason)
		}
		if expectation.bound != establishedBound {
			continue
		}
		if result.Space != nil {
			t.Errorf("%s: unexpected space measure", expectation.anchor)
		}
		if len(result.Time.Evidence) == 0 || len(result.Time.Assumptions) != 0 {
			t.Errorf("%s: evidence %v with assumptions %v", expectation.anchor,
				result.Time.Evidence, result.Time.Assumptions)
		}
		want := "one compile-time string constant"
		if expectation.literal {
			want = "string literal"
		}
		for _, text := range []string{result.Reason, strings.Join(result.Time.Evidence, " ")} {
			if strings.Contains(text, "alpha") || strings.Contains(text, "min(a, b)") || strings.ContainsAny(text, "\r\n") {
				t.Errorf("%s leaked literal text or line breaks", expectation.anchor)
			}
		}
		if !strings.Contains(result.Reason, want) {
			t.Errorf("%s: reason %q does not name %q", expectation.anchor, result.Reason, want)
		}
	}
}

// This shadow is a valid interface type. The literal can be returned,
// but the result is no longer the predeclared string type.
func TestStringConstRefusesShadowedResultType(t *testing.T) {
	src := "package demo\n\ntype string interface{}\n\nfunc Shadowed() string { return \"alpha\" }\n"
	report, _ := analyzeSource(t, src)
	result := findResult(t, report, src, analysis.TargetFunction, "func Shadowed")
	if result == nil {
		t.Fatal("no function result for the shadowed declaration")
	}
	if got := describeBound(*result); got != boundUnknown {
		t.Errorf("bound = %s, want %s\n  reason: %s", got, boundUnknown, result.Reason)
	}
}

// An unresolved expression leaves the returned expression without a string
// value, so the declaration stays unknown rather than being guessed at.
func TestStringConstRefusesIllTypedReturn(t *testing.T) {
	src := "package demo\n\nfunc Broken() string { return missing }\n"
	report, _ := analyzeSource(t, src)
	result := findResult(t, report, src, analysis.TargetFunction, "func Broken")
	if result == nil {
		t.Fatal("no function result for the ill-typed declaration")
	}
	if got := describeBound(*result); got != boundUnknown {
		t.Errorf("bound = %s, want %s\n  reason: %s", got, boundUnknown, result.Reason)
	}
}
