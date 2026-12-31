package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

const guardFile = `package demo

type Rank int
type Grid struct{ X int }

var text, otherText = "alpha", "beta"

func twice(n int) int { return n + n }

func clamp(lo, hi int) int { if lo > hi { return lo }; return hi }
func high(lo, hi int) int { if lo > hi { return lo } else { return hi } }
func bothWays(lo, hi int) int { if lo > hi { return lo } else { return hi }; return lo }

// Conditions and returns the rules do cover: a boolean parameter, a named
// integer type, calls of a scalar leaf, and reads carried as assumptions.
func (r Rank) own() int { if r < 0 { return 0 }; return int(r) }
func seeded(lo, hi int) int { if mid := lo; mid > hi { return mid }; return hi }
func extra(lo, hi int) int { total := lo; if lo > hi { return total }; return hi }
func chained(lo, mid, hi int) int { if lo > mid { return lo } else if mid > hi { return mid } else { return hi } }
func sign(ok bool) int { if !ok { return 0 }; return 1 }
func rank(r Rank) int { if r < 0 { return -1 }; return 1 }
func leafy(a, b int) int { if a > b { return twice(a) }; return twice(b) }
func head(xs []int, fallback int) int { if len(xs) == 0 { return fallback }; return xs[0] }
func mixed(xs []int, ys []int) int { if len(xs) == cap(ys) { return 1 }; return 0 }

// A lone slice result qualifies through the guard rule; the nil arm makes the
// bound conditional on the predeclared nil.
func listy(lo, hi int) []int { if lo > hi { return nil }; return nil }

// Refused bodies and signatures: no if to guard, a condition that is not a
// boolean, an arm handing back anything but one value, and every shape the
// scalar signature rules already turn away.
func nothing() {}
func missingResult() int {}
func capacity(flag bool, xs []int) int { if flag { return 0 }; return cap(xs) }
func bothArms(flag bool, xs []int) int { if flag {return len(xs)} else {return cap(xs)} }
func another(lo,hi int) int {if lo > hi {return lo}; return hi; return 0}
func missingCall(flag bool) int {if flag {return mystery()};return 0}
func mystery() int

func words(word string) int { if word { return 1 }; return 0 }
func pairedArm(lo, hi int) int { if lo > hi { return lo, hi }; return hi }
func pairedElse(lo, hi int) int { if lo > hi { return lo }; return hi, hi }
func generic[T ~int](a, b T) int { if a > b { return 1 }; return 0 }
func spread(a int, rest ...int) int { if a > 0 { return 1 }; return 0 }
func anonymous(int, int) int { if true { return 1 }; return 0 }
func blanked(_ int, c int) int { if c > 0 { return 1 }; return 0 }
func indexed(idx map[int]int) int { if len(idx) == 0 { return 0 }; return 1 }
func pointed(g Grid) int { if g.X > 0 { return 1 }; return 0 }
func named(lo, hi int) (out int) { if lo > hi { return lo }; return hi }

// Refused arms and conditions: a type error, a string comparison, an arm that
// does only something else, an else holding two statements and an
// arm that no rule can bound.
func broken(lo, hi int) int { if lo > hi { return "wide" }; return hi }
func widened(lo, hi int) int { if text == otherText { return 1 }; return 0 }
func guarded(lo, hi int) int { if lo > hi { println(lo) }; return hi }
func otherwise(lo, hi int) int { if lo > hi { return lo } else { println(hi); return hi } }
func opaque(lo, hi int) int { if lo > hi { return opaqueCall(lo) }; return hi }

// Not a scalar leaf, so a call of it carries no bound and no arm can be proved.
func opaqueCall(n int) int { total := n; return total }

func stepped(lo int) int { if lo <= 0 { return 0 }; return 1 + stepped(lo-1) }

// The repeated parameter is a type error inside the declaration, while the
// condition and both arms still classify, so only the declaration's own
// problem check can refuse this one.
func dup(lo, lo int) int { if lo > 0 { return 1 }; return 2 }
`

func TestGuardReturnConstantTime(t *testing.T) {
	report, _ := analyzeSource(t, guardFile)
	for _, expectation := range []struct {
		anchor string
		bound  string
	}{
		{"func clamp", establishedBound},
		{"func high", establishedBound},
		{"func bothWays", boundUnknown},
		{"func sign", establishedBound},
		{"func rank", establishedBound},
		{"func leafy", establishedBound},
		{"func head", conditionalBound},
		{"func mixed", conditionalBound},
		{"func nothing", establishedBound},
		{"func missingResult", boundUnknown},
		{"func capacity", conditionalBound},
		{"func bothArms", conditionalBound},
		{"func another", boundUnknown},
		{"func missingCall", boundUnknown},
		{"func words", boundUnknown},
		{"func pairedArm", boundUnknown},
		{"func pairedElse", boundUnknown},
		{"func (r Rank) own", conditionalBound},
		{"func generic", boundUnknown},
		{"func spread", boundUnknown},
		{"func anonymous", boundUnknown},
		{"func blanked", boundUnknown},
		{"func indexed", boundUnknown},
		// A fixed-cost struct value parameter is copied by value, so the
		// extended guard rule bounds this signature too.
		{"func pointed", establishedBound},
		{"func named", boundUnknown},
		{"func listy", conditionalBound},
		{"func broken", boundUnknown},
		{"func widened", boundUnknown},
		{"func guarded", boundUnknown},
		{"func otherwise", boundUnknown},
		{"func chained", establishedBound},
		{"func seeded", establishedBound},
		{"func opaque", boundUnknown},
		{"func stepped", boundUnknown},
		{"func extra", establishedBound},
		{"func dup", boundUnknown},
	} {
		result := findResult(t, report, guardFile, analysis.TargetFunction, expectation.anchor)
		if result == nil {
			t.Fatalf("no function result for %q", expectation.anchor)
		}
		if got := describeBound(*result); got != expectation.bound {
			t.Errorf("%s: bound = %s, want %s\n  reason: %s",
				expectation.anchor, got, expectation.bound, result.Reason)
		}
		if expectation.bound != boundUnknown && len(result.Time.Evidence) == 0 {
			t.Errorf("%s: a supported bound carries no evidence", expectation.anchor)
		}
		if result.Space != nil {
			t.Errorf("%s: unexpected space measure", expectation.anchor)
		}
	}
}

// TestGuardReturnCarriesEveryPrecondition covers the union of assumptions: a
// condition reading both built-ins lists both, however few arms each one reaches.
func TestGuardReturnCarriesEveryPrecondition(t *testing.T) {
	report, _ := analyzeSource(t, guardFile)
	for _, expectation := range []struct {
		anchor      string
		assumptions int
	}{
		{"func clamp", 0},
		{"func high", 0},
		{"func head", 1},
		{"func mixed", 2},
		{"func capacity", 1},
		{"func bothArms", 2},
	} {
		result := findResult(t, report, guardFile, analysis.TargetFunction, expectation.anchor)
		if result == nil {
			t.Fatalf("no function result for %q", expectation.anchor)
		}
		if got := len(result.Time.Assumptions); got != expectation.assumptions {
			t.Errorf("%s: %d assumptions, want %d: %v", expectation.anchor, got,
				expectation.assumptions, result.Time.Assumptions)
		}
		want := analysis.CertaintyConditional
		if expectation.assumptions == 0 {
			want = analysis.CertaintyEstablished
		}
		if result.Time.Certainty != want {
			t.Errorf("%s: certainty = %s, want %s", expectation.anchor, result.Time.Certainty, want)
		}
	}
}

// TestGuardReturnRefusalsKeepTheOrdinaryReason covers what a declaration this
// rule declines is told. One whose arm cannot be proved, one holding a type
// error, and one that recurses are all left to the ordinary composition, so the
// reason names the shape that failed rather than this rule's claim.
func TestGuardReturnRefusalsKeepTheOrdinaryReason(t *testing.T) {
	report, _ := analyzeSource(t, guardFile)
	for _, name := range []string{"opaque", "stepped", "dup", "broken"} {
		result := findResult(t, report, guardFile, analysis.TargetFunction, "func "+name)
		if result == nil {
			t.Fatalf("no function result for %q", "func "+name)
		}
		if !strings.Contains(result.Reason, name+" is not a supported constant-time function") {
			t.Errorf("%s: reason %q does not name the ordinary composition", name, result.Reason)
		}
	}
}

// TestGuardReturnLeavesLocalFactsUnchanged covers the two facts this proof must
// not disturb: the if statement stays unknown in isolation, and the arm returns
// keep the constant cost they already had.
func TestGuardReturnLeavesLocalFactsUnchanged(t *testing.T) {
	report, _ := analyzeSource(t, guardFile)
	if statement := findResult(t, report, guardFile, analysis.TargetStatement, "if lo > hi {"); statement == nil {
		t.Fatal("no statement result for the guard of clamp")
	} else if describeBound(*statement) != boundUnknown {
		t.Errorf("the if statement reports %s, want it to stay unknown", describeBound(*statement))
	}
	if arm := findResult(t, report, guardFile, analysis.TargetStatement, "return lo"); arm == nil {
		t.Fatal("no statement result for the guarded return of clamp")
	} else if describeBound(*arm) != establishedBound {
		t.Errorf("the guarded return reports %s, want %s", describeBound(*arm), establishedBound)
	}
}

func TestGuardedMethods(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want string
	}{
		{"active condition", decl(
			"type Row struct{ Count int; Active bool }",
			"func (a *Row) Choose() int { if a.Active { return a.Count }; return 0 }",
		), establishedBound},
		{"nil guard", decl(
			"type Row struct{ Count int; Active bool }",
			"func (a *Row) Choose() int { if a == nil { return 0 }; return a.Count }",
		), conditionalBound},
		{"scalar receiver", decl(
			"type Rank int",
			"func (a Rank) Choose() Rank { if a < 0 {return -a}; return a }",
		), establishedBound},
		{"value receiver", decl(
			"type Row struct{ Count int; Active bool }",
			"func (a Row) Choose() int { if a.Active {return a.Count};return 0 }",
		), establishedBound},
		{"generic receiver", decl(
			"type Row[T any] struct{ Count int; Active bool }",
			"func (a *Row[T]) Choose() int { if a.Active {return a.Count};return 0 }",
		), boundUnknown},
		{"callback return arm", decl(
			"type Row struct{ Count int; Active bool }",
			"func apply(f func() int) int { return f() }",
			"func (a *Row) Choose() int { if a.Active { return apply(func() int { return a.Count }) }; return 0 }",
		), boundUnknown},
		// A pointer parameter held by the caller forwards to the bounded guard
		// through the one-hop method rule, which mirrors the callee's bound.
		{"free function call", decl(
			"type Row struct{ Count int }",
			"func (a *Row) Value() int {if a.Count<0{return 0};return a.Count}",
			"func Choose(a *Row) int { return a.Value() }",
		), establishedBound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			got := describeBound(declarationOf(t, report, "Choose"))
			if got != tc.want {
				t.Fatalf("describeBound(Choose) = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestGuardSequence(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
		assumptions      int
	}{
		{"separate guards", "if x<0{return -1}; if x>0{return 1}; return 0", establishedBound, 0},
		{"mixed", "if x<0{return -1}; if x==0{return 0}else if x==1{return 1}else{return 2}", establishedBound, 0},
		{"both assumptions", "if x<0{return len(a)};if x==0{return cap(a)};return 0", conditionalBound, 2},
		{"later test", "if x<0{return 0};if len(a)==0{return 1};return 2", conditionalBound, 1},
		{"later callback", "if x<0{return 0};if work(){return 1};return 2", boundUnknown, 0},
		{"later arm", "if x<0{return 0}else if x==0{return call()}else{return 2}", boundUnknown, 0},
		{"final arm", "if x<0{return 0};if x==0{return 1};return call()", boundUnknown, 0},
		{"later initializer", "if x<0{return 0};if y:=x;y>0{return y};return 1", establishedBound, 0},
		{"extra work", "if x<0{return 0};if x==0{x++;return x};return 2", boundUnknown, 0},
		{"trailing return", "if x<0{return 0};if x==0{return 1}else{return 2};return 3", boundUnknown, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl("var work func() bool", "var call func() int", "func Pick(x int,a []int)int{"+tc.body+"}")
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			r := declarationOf(t, report, "Pick")
			if got := describeBound(r); got != tc.want || len(r.Time.Assumptions) != tc.assumptions {
				t.Errorf("got %s with %v, want %s with %d assumptions", got, r.Time.Assumptions, tc.want, tc.assumptions)
			}
			if r.Time.Supported() {
				proof := r.Reason + " " + strings.Join(r.Time.Evidence, " ")
				if strings.Contains(proof, "one condition") || strings.Contains(proof, "two paths") || strings.Contains(proof, "one boolean condition") {
					t.Errorf("single-guard explanation for a chain: %s", proof)
				}
			}
		})
	}
}

func TestGuardDeclarations(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
		assumptions      int
	}{
		{"prefix", "d:=x+1; y:=d+d;if y<0{return d};return y", establishedBound, 0},
		{"prefix and initializer", "n:=len(a);if k:=cap(a);k>n{return k-n};return 0", conditionalBound, 2},
		{"single initializer", "if n:=len(a);n>0{return n}else{return 0}", conditionalBound, 1},
		{"else if", "if x<0{return 0}else if k:=cap(a);k<x{return k}else{return x}", conditionalBound, 1},
		{"repeated", "if k:=len(a);k==x{return x};if j:=len(a);j<1{return 1};return 2", conditionalBound, 1},
		{"several values", "if m,n:=x,x+1;m<n{return m};return x", establishedBound, 0},
		{"opaque prefix", "d:=call();if x>0{return d};return x", boundUnknown, 0},
		{"later prefix", "d:=x;y:=call();if d>0{return y};return 1", boundUnknown, 0},
		{"opaque init", "if k:=call();k==x{return k};return x", boundUnknown, 0},
		{"later callback", "if x==1{return 0}else if k:=call();k==x{return 1}else{return x}", boundUnknown, 0},
		{"second value opaque", "if m,n:=x,call();m<n{return m};return x", boundUnknown, 0},
		{"assignment", "if x=x+1;x>0{return x};return 0", boundUnknown, 0},
		{"between guards", "if x<0{return 1}; n:=x+1; if n>3{return n};return 0", boundUnknown, 0},
		{"leading assignment", "x=x+1;if x==0{return 2};return x", boundUnknown, 0},
		{"initial side effect", "x++;if x==0{return 2};return x", boundUnknown, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl("var call func() int", "func Pick(x int,a []int)int{"+tc.body+"}")
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			r := declarationOf(t, report, "Pick")
			if got := describeBound(r); got != tc.want || len(r.Time.Assumptions) != tc.assumptions {
				t.Fatalf("got %s with %v for %s, want %s with %d assumptions", got, r.Time.Assumptions, tc.body, tc.want, tc.assumptions)
			}
			if r.Time.Supported() {
				proof := strings.Join(r.Time.Evidence, " ")
				if !strings.Contains(proof, "short declaration") || strings.Contains(proof, "without an initializer") {
					t.Errorf("inaccurate proof: %s", proof)
				}
			}
		})
	}
}

func TestGuardStatementScope(t *testing.T) {
	for _, tc := range []struct{ fallback, want string }{
		{"x", establishedBound},
		{"next()", boundUnknown},
	} {
		src := decl("var next func() int", "func Pick(x int) int { if x < 0 { return 0 }; return "+tc.fallback+" }")
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("fallback %q: source is ill-typed", tc.fallback)
		}
		if got := describeBound(declarationOf(t, report, "Pick")); got != tc.want {
			t.Fatalf("fallback %q: Pick bound = %q, want %q", tc.fallback, got, tc.want)
		}
		stmt := findResult(t, report, src, analysis.TargetStatement, "if x")
		if stmt == nil {
			t.Fatalf("fallback %q: no result for statement \"if x\"", tc.fallback)
		}
		if got := describeBound(*stmt); got != boundUnknown {
			t.Fatalf("fallback %q: statement bound = %q, want %q", tc.fallback, got, boundUnknown)
		}
		if stmt.Reason != "GoBigO combines branch costs only when it recognizes the surrounding function or loop" {
			t.Fatalf("fallback %q: unexpected statement reason %q", tc.fallback, stmt.Reason)
		}
	}
}
