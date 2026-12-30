package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The one fixture the scope and position tests share.
const guardNestedFixture = `func Label(s string) string { if s == "" { if s == "x" { return "ex" }; return "none" }; return s }`

// TestGuardedNestedReturns covers the one nesting the guard rule reads, with
// every condition and return accounted for as in a plain chain.
func TestGuardedNestedReturns(t *testing.T) {
	for _, tc := range []struct {
		name, function, src, want string
		assumptions               int
	}{
		{"nested byte test", "Terminator", decl(
			`func Terminator(data []byte, offset int, dominant string) string { if offset <= 0 { return dominant }; if data[offset-1] == '\n' { if offset >= 2 && data[offset-2] == '\r' { return "\r\n" }; return "\n" }; return dominant }`,
		), establishedBound, 0},
		{"scalar result", "Clamp", decl(
			`func Clamp(xs []int, n int) int { if len(xs) == 0 { return 0 }; if n > 0 { if n > 1 { return n }; return 1 }; return 0 }`,
		), conditionalBound, 1},
		{"inner built-in", "Head", decl(
			`func Head(xs []string, n int) string { if n < 0 { return "none" }; if n > 0 { if len(xs) == 0 { return "empty" }; return xs[n-1] }; return "first" }`,
		), conditionalBound, 1},
		{"beside a prefix and a chain", "Pick", decl(
			`func Pick(xs []int, x int) int { n := len(xs); if x < 0 { return n }; if n > 0 { if x > 1 { return 2 }; return 1 }; return 0 }`,
		), conditionalBound, 1},
		{"the guard holds no else block", "Pick", decl(
			`func Pick(ok bool, x int) int { if !ok { if x > 0 { return 1 }; return 0 }; return x }`,
		), establishedBound, 0},
		{"inside an else if arm", "Pick", decl(
			`func Pick(ok bool, x int) int { if !ok { return 0 } else if x > 0 { if x > 1 { return 2 }; return 1 } else { return 3 } }`,
		), establishedBound, 0},
		{"a nil test on either condition", "Choose", decl(
			"type Row struct{ Size int }",
			`func Choose(a, b *Row) int { if a == nil { if b == nil { return 0 }; return b.Size }; return a.Size }`,
		), conditionalBound, 1},
		{"each guard holds its own nest", "Both", decl(
			`func Both(s string) string { if s == "" { if s == "a" { return "1" }; return "2" }; if s == "b" { if s == "c" { return "3" }; return "4" }; return s }`,
		), establishedBound, 0},
		{"method receiver", "Label", decl(
			"type Row struct{ kind, name string }",
			`func (r *Row) Label() string { if r.kind == "" { if r.name == "" { return "unset" }; return "named" }; return r.kind }`,
		), establishedBound, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardReturn(t, tc.src, tc.function, tc.want, tc.assumptions)
		})
	}
}

// TestGuardedNestedReturnsProof checks what the proof says about the shape: the
// source fixes the number of conditions the chain tests and the body ends in one
// return on every path, while the single-guard wording stays out because the
// declaration holds more than one condition. A prefix declaration keeps its own
// wording, and an assumption stays an assumption.
func TestGuardedNestedReturnsProof(t *testing.T) {
	t.Run("one nested guard", func(t *testing.T) {
		checkGuardProof(t,
			decl(`func Pick(x int) int { if x < 0 { if x < -1 { return 0 }; return 1 }; return 2 }`),
			"Pick",
			[]string{"maximum number of conditions", "Θ(1)"},
			[]string{"one boolean condition", "two paths", "without an initializer"})
	})
	t.Run("a prefix declaration", func(t *testing.T) {
		checkGuardProof(t,
			decl(`func Pick(xs []int, x int) int { n := len(xs); if x < 0 { if n > 0 { return 1 }; return 0 }; return 2 }`),
			"Pick",
			[]string{"short declaration", "how many short declarations and conditions can run"},
			[]string{"one boolean condition", "two paths", "without an initializer"})
	})
	t.Run("an inner built-in stays an assumption", func(t *testing.T) {
		src := decl(`func Pick(s string) string { if s == "" { if len(s) > 1 { return "a" }; return "b" }; return s }`)
		report, _ := analyzeSource(t, src)
		result := checkGuardResult(t, report, "Pick", conditionalBound, 1)
		if !strings.Contains(strings.Join(result.Time.Assumptions, "\n"), "len") {
			t.Errorf("the assumption does not name the built-in: %v", result.Time.Assumptions)
		}
	})
}

// TestGuardedNestedReturnsRefusals covers the shapes the rule must turn away.
// Each keeps the outer guard and the signature the rule admits, so the refused
// part is the nesting itself: work the body holds beside the two returns, a
// second level of depth, an initializer or an else block on the inner guard, or
// a path whose cost the rules do not prove.
func TestGuardedNestedReturnsRefusals(t *testing.T) {
	for _, tc := range []struct{ name, function, src string }{
		{"a costlier fallback", "Joined",
			decl(`func Joined(s string) string { if s == "" { if s == "x" { return "a" }; return "b" }; return s + "!" }`)},
		{"an unknown call inside", "Called",
			decl("func trim(s string) string { return s }",
				`func Called(s string) string { if s == "" { if s == "x" { return trim(s) }; return "b" }; return s }`)},
		{"an unknown call as the fallback", "Called",
			decl("var call func() int",
				`func Called(x int) int { if x < 0 { if x < -1 { return 0 }; return 1 }; return call() }`)},
		{"two variable strings", "Both",
			decl(`func Both(a, b string) string { if a == "" { if a == b { return "x" }; return "y" }; return a }`)},
		{"work beside the inner return", "Worked",
			decl(`func Worked(s string) string { if s == "" { if s == "x" { s = "a" }; return s }; return s }`)},
		{"a second statement before the return", "Worked",
			decl(`func Worked(s string) string { if s == "" { if s == "x" { return "a" }; println(s); return "b" }; return s }`)},
		{"a second level of nesting", "Deep",
			decl(`func Deep(s string) string { if s == "" { if s == "x" { if s == "y" { return "a" }; return "b" }; return "c" }; return s }`)},
		{"an inner initializer", "Init",
			decl(`func Init(s string) string { if s == "" { if t := s; t == "x" { return "a" }; return "b" }; return s }`)},
		{"an inner else block", "Else",
			decl(`func Else(s string) string { if s == "" { if s == "x" { return "a" } else { return "b" }; return "c" }; return s }`)},
		{"an else block holding a nest", "Else",
			decl(`func Else(s string) string { if s == "" { return "a" } else { if s == "x" { return "b" }; return "c" } }`)},
		{"a body that does not end in a return", "Fell",
			decl(`func Fell(s string) string { if s == "" { if s == "x" { return "a" } }; return s }`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardRefusal(t, tc.src, tc.function)
		})
	}
}

// TestGuardedNestedReturnsIllTyped covers an inner condition the checker
// refuses. The type error, not the rule, is the first thing found.
func TestGuardedNestedReturnsIllTyped(t *testing.T) {
	src := decl(`func Bad(s string) string { if s == "" { if s == 0 { return "a" }; return "b" }; return s }`)
	checkGuardIllTyped(t, src, "Bad")
}

// TestGuardedNestedReturnsKeepScope holds the line the declaration proof must
// not move: each if keeps the standalone result the ordinary rules give it, and
// every return keeps the local bound of its own rule.
func TestGuardedNestedReturnsKeepScope(t *testing.T) {
	src := decl(guardNestedFixture)
	report, _ := analyzeSource(t, src)
	label := declarationOf(t, report, "Label")
	if got := describeBound(label); got != establishedBound {
		t.Fatalf("Label reports %s, want %s\n  reason: %s", got, establishedBound, label.Reason)
	}
	for _, anchor := range []string{`if s == "" {`, `if s == "x" {`} {
		if got := describeBound(wantResult(t, report, src, analysis.TargetStatement, anchor)); got != boundUnknown {
			t.Errorf("%q reports %s, want it to stay unknown", anchor, got)
		}
	}
	for _, anchor := range []string{`return "ex"`, `return "none"`, `return s`} {
		stmt := wantResult(t, report, src, analysis.TargetStatement, anchor)
		if got := describeBound(stmt); got != establishedBound {
			t.Errorf("the return %q reports %s, want the local %s\n  reason: %s", anchor, got, establishedBound, stmt.Reason)
		}
		if len(stmt.Time.Assumptions) != 0 || stmt.Space != nil || carriesAForeignFact(stmt) {
			t.Errorf("the return %q carries assumptions, storage or foreign facts: %+v", anchor, stmt)
		}
	}
}

// TestGuardedNestedReturnsStayInsideTheGuardBody holds the position boundary:
// the nesting is read in a guard's own body only, so the inner if keeps the
// standalone wording the ordinary rules give an unreached branch.
func TestGuardedNestedReturnsStayInsideTheGuardBody(t *testing.T) {
	src := decl(guardNestedFixture)
	report, _ := analyzeSource(t, src)
	inner := wantResult(t, report, src, analysis.TargetStatement, `if s == "x" {`)
	if want := "GoBigO combines branch costs only when it recognizes the surrounding function or loop"; inner.Reason != want {
		t.Errorf("the inner if reports %q, want %q", inner.Reason, want)
	}
}

// TestGuardedNestedReturnsLeaveCallersUnknown holds the leaf line the scalar
// rules draw: the declaration gains a bound, and a call of it still carries no
// constant cost at the call site.
func TestGuardedNestedReturnsLeaveCallersUnknown(t *testing.T) {
	src := decl(guardNestedFixture, `func Use() string { return Label("y") }`)
	report, _ := analyzeSource(t, src)
	if got := describeBound(declarationOf(t, report, "Use")); got != boundUnknown {
		t.Errorf("Use reports %s, want %s", got, boundUnknown)
	}
}

// TestGuardedNestedReturnsKeepNeighbours covers the declarations beside a nested
// shape: a plain chain keeps the bound it already had, and a sibling whose own
// body the rule refuses keeps its unknown bound.
func TestGuardedNestedReturnsKeepNeighbours(t *testing.T) {
	src := decl(
		`func Chain(s string) string { if s == "" { return "none" }; if s == "x" { return "ex" }; return s }`,
		`func Nested(s string) string { if s == "" { if s == "x" { return "ex" }; return "none" }; return s }`,
		`func Plain(s string) string { if s == "" { println(s) }; return s }`,
	)
	report, _ := analyzeSource(t, src)
	for _, tc := range []struct{ function, want string }{
		{"Chain", establishedBound},
		{"Nested", establishedBound},
		{"Plain", boundUnknown},
	} {
		if got := describeBound(declarationOf(t, report, tc.function)); got != tc.want {
			t.Errorf("%s reports %s, want %s", tc.function, got, tc.want)
		}
	}
	chain := declarationOf(t, report, "Chain")
	if !strings.Contains(strings.Join(chain.Time.Evidence, " "), "maximum number of conditions") {
		t.Errorf("the plain chain lost its wording: %v", chain.Time.Evidence)
	}
}
