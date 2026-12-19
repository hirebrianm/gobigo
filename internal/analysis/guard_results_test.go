package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// TestGuardedScalarResultGroups covers the guard rule over a fixed number of
// explicit unnamed fixed-width scalar results, applied uniformly to guards,
// else and else-if arms, short declarations and initializers, and the receivers
// the rule already admits. The single string result keeps its own exception, and
// a list holding a string beside scalars is TestGuardedMixedResults.
func TestGuardedScalarResultGroups(t *testing.T) {
	for _, tc := range []struct {
		name, function, src, want string
		assumptions               int
	}{
		{"pair over a slice", "First", decl(
			`func First(xs []int) (int, bool) { if len(xs) == 0 { return 0, false }; return xs[0], true }`,
		), conditionalBound, 1},
		{"established pair", "Positive", decl(
			`func Positive(x int) (int, bool) { if x <= 0 { return 0, false }; return x, true }`,
		), establishedBound, 0},
		{"triple", "Split", decl(
			`func Split(x int) (int, int, int) { if x < 0 { return 0, 0, 0 }; return x, x, x }`,
		), establishedBound, 0},
		{"assumptions in separate result positions", "Two", decl(
			`func Two(xs, ys []int) (int, int, bool) { if len(xs) == 0 { return 0, 0, false }; return len(ys), cap(ys), true }`,
		), conditionalBound, 2},
		{"scalar receiver", "Pick", decl(
			"type Rank int",
			`func (r Rank) Pick() (int, bool) { if r < 0 { return 0, false }; return 1, true }`,
		), establishedBound, 0},
		{"nil-guarded pointer receiver", "Label", decl(
			"type Row struct{ Count int }",
			`func (r *Row) Label() (int, bool) { if r == nil { return 0, false }; return r.Count, true }`,
		), conditionalBound, 1},
		{"else arm", "Either", decl(
			`func Either(x int) (int, bool) { if x < 0 { return 0, false } else { return x, true } }`,
		), establishedBound, 0},
		{"else if chain", "Chain", decl(
			`func Chain(x int) (int, bool) { if x < 0 { return -1, false } else if x == 0 { return 0, true } else { return x, true } }`,
		), establishedBound, 0},
		{"prefix and initializer", "Sized", decl(
			`func Sized(xs []int) (int, bool) { n := len(xs); if k := cap(xs); k > n { return k, true }; return 0, false }`,
		), conditionalBound, 2},
		{"string exception", "OrDefault", decl(
			`func OrDefault(s string) string { if s == "" { return "none" }; return s }`,
		), establishedBound, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			result := checkGuardResult(t, report, tc.function, tc.want, tc.assumptions)
			if len(result.Time.Evidence) == 0 {
				t.Error("a supported bound carries no evidence")
			}
			if result.Space != nil {
				t.Error("unexpected space measure")
			}
		})
	}
}

// TestGuardedScalarResultGroupsRefusals covers the well-typed shapes the rule
// turns away: a return handing back one expression that stands for the whole
// pair, a named result, an unsupported result type in any position, a call of
// unknown cost in a return, and a declaration with no results at all.
func TestGuardedScalarResultGroupsRefusals(t *testing.T) {
	for _, tc := range []struct{ name, function, src string }{
		{"implicit tuple at the final return", "Fold", decl(
			"func split(xs []int) (int, bool) { if len(xs) == 0 { return 0, false }; return xs[0], true }",
			`func Fold(xs []int) (int, bool) { if len(xs) == 0 { return 0, false }; return split(xs) }`,
		)},
		{"implicit tuple in a guard arm", "FoldArm", decl(
			"func pair(x int) (int, bool) { return x, true }",
			`func FoldArm(x int) (int, bool) { if x < 0 { return pair(x) }; return 0, false }`,
		)},
		{"implicit tuple in an else arm", "FoldElse", decl(
			"func pair(x int) (int, bool) { return x, true }",
			`func FoldElse(x int) (int, bool) { if x < 0 { return 0, false } else { return pair(x) } }`,
		)},
		{"named results", "Named", decl(
			`func Named(x int) (v int, ok bool) { if x < 0 { return 0, false }; return x, true }`,
		)},
		{"slice among scalars", "Late", decl(
			`func Late(x int) (int, []int) { if x < 0 { return 0, nil }; return x, nil }`,
		)},
		{"unknown call in a return", "Opaq", decl(
			"var work func(int) bool",
			`func Opaq(x int) (int, bool) { if x < 0 { return 0, false }; return x, work(x) }`,
		)},
		{"unknown first arm", "Fail", decl(
			"var work func() int",
			`func Fail(x int) (int, int) { if x < 0 { return work(), x }; return 1, x }`,
		)},
		{"unknown middle position in else", "Miss", decl(
			"var work func() int",
			`func Miss(x int) (int, int, bool) { if x < 0 { return 0, x, false } else { return x, work(), true } }`,
		)},
		{"variadic parameters", "Rest", decl(
			`func Rest(x int, args ...int) (int, bool) { if x < 0 { return 0, false }; return x, true }`,
		)},
		{"generic function", "Typed", decl(
			`func Typed[T any](x int) (int, bool) { if x < 0 { return 0, false }; return x, true }`,
		)},
		{"no results", "Bare", decl(
			`func Bare(x int) { if x < 0 { return }; return }`,
		)},
		{"an instantiated generic scalar", "Weight", decl(
			"type Count[T any] int",
			`func Weight(x int) Count[byte] { if x < 1 { return 0 }; return 1 }`,
		)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("fixture should be well typed, but is not: %v", report.TypeErrors)
			}
			result := declarationOf(t, report, tc.function)
			if got := describeBound(result); got != boundUnknown {
				t.Errorf("%s reports %s, want %s\n  reason: %s",
					tc.function, got, boundUnknown, result.Reason)
			}
		})
	}
}

// TestGuardedScalarResultsIllTyped isolates the malformed inputs: a return
// whose results do not match the declared types or count. The type error, not
// the rule, is the first thing found.
func TestGuardedScalarResultsIllTyped(t *testing.T) {
	for _, tc := range []struct{ name, function, src string }{
		{"a result of the wrong kind", "Bad", decl(
			`func Bad(x int) (int, bool) { if x < 0 { return 0, "no" }; return x, true }`)},
		{"one result where two are declared", "Short", decl(
			`func Short(x int) (int, bool) { if x < 0 { return 0 }; return x, true }`)},
		{"a string position handed a number", "Pair", decl(
			`func Pair(x int) (int, string) { if x < 0 { return 0, 1 }; return x, "ok" }`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if !report.IllTyped || len(report.TypeErrors) == 0 {
				t.Fatalf("the fixture should be ill typed, but is not: %v", report.TypeErrors)
			}
			result := declarationOf(t, report, tc.function)
			if got := describeBound(result); got != boundUnknown {
				t.Errorf("%s reports %s, want %s", tc.function, got, boundUnknown)
			}
		})
	}
}

// TestGuardedScalarResultGroupsKeepScope holds the line the result shape must
// not move: the guard of a multi-result function stays unknown in isolation.
func TestGuardedScalarResultGroupsKeepScope(t *testing.T) {
	src := decl(`func First(xs []int) (int, bool) { if len(xs) == 0 { return 0, false }; return xs[0], true }`)
	report, _ := analyzeSource(t, src)
	if got := describeBound(declarationOf(t, report, "First")); got != conditionalBound {
		t.Fatalf("the declaration reports %s, want %s", got, conditionalBound)
	}
	branch := findResult(t, report, src, analysis.TargetStatement, "if len(xs)")
	if branch == nil {
		t.Fatal("no statement result for the guard of First")
	}
	if got := describeBound(*branch); got != boundUnknown {
		t.Errorf("the if statement reports %s, want it to stay unknown", got)
	}
}

// TestGuardedMixedResults covers the guard rule over a fixed list of unnamed
// results holding the predeclared string beside scalars, in both orders and in
// more than one position. Every position is proved on its own: a string
// position by the descriptor-copy rule and a scalar position by the constant
// cost proof, which is also where a built-in assumption enters.
func TestGuardedMixedResults(t *testing.T) {
	for _, tc := range []struct {
		name, function, src, want string
		assumptions               int
	}{
		{"string beside a scalar", "Present", decl(
			`func Present(s string) (string, bool) { if s == "" { return "", false }; return s, true }`,
		), establishedBound, 0},
		{"scalar beside a string", "Label", decl(
			`func Label(x int) (int, string) { if x < 0 { return 0, "zero" }; return x, "many" }`,
		), establishedBound, 0},
		{"two strings", "Either", decl(
			`func Either(s, fallback string) (string, string) { if s == "" { return "", fallback }; return s, "" }`,
		), establishedBound, 0},
		{"a triple over a built-in", "Split", decl(
			`func Split(s string) (string, int, bool) { if s == "" { return "", 0, false }; return s, len(s), true }`,
		), conditionalBound, 1},
		{"a named constant arm", "Present", decl(
			`const Fallback = "none"`,
			`func Present(s string) (string, bool) { if s == "" { return Fallback, false }; return s, true }`,
		), establishedBound, 0},
		{"a field behind a pointer receiver", "Label", decl(
			"type Row struct{ Name string; Active bool }",
			`func (r *Row) Label() (string, bool) { if r == nil { return "", false }; return r.Name, r.Active }`,
		), conditionalBound, 1},
		{"several guards", "Chain", decl(
			`func Chain(s string) (string, bool) { if s == "" { return "", false }; if s == "x" { return "ex", true }; return s, true }`,
		), establishedBound, 0},
		{"else if chain", "Chain", decl(
			`func Chain(x int) (string, bool) { if x < 0 { return "neg", false } else if x == 0 { return "zero", false } else { return "pos", true } }`,
		), establishedBound, 0},
		{"prefix and initializer", "Sized", decl(
			`func Sized(xs []int) (string, int) { n := len(xs); if k := cap(xs); k > n { return "big", k }; return "", 0 }`,
		), conditionalBound, 2},
		{"one assumption over two positions", "Sized", decl(
			`func Sized(xs []int) (string, int, bool) { if len(xs) == 0 { return "", 0, false }; return "many", len(xs), true }`,
		), conditionalBound, 1},
		{"a named numeric and a scalar alias beside a string", "Weight", decl(
			"type Mass int",
			"type Count = int",
			`func Weight(x int) (Mass, Count, string) { if x < 0 { return 0, 0, "" }; return 1, 2, "two" }`,
		), establishedBound, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			result := checkGuardResult(t, report, tc.function, tc.want, tc.assumptions)
			if len(result.Time.Evidence) == 0 {
				t.Error("a supported bound carries no evidence")
			}
			if result.Space != nil {
				t.Error("unexpected space measure")
			}
		})
	}
}

// TestGuardedMixedResultsRefusals covers the mixed signatures and returns the
// rule turns away. Every fixture type-checks, so no refusal comes from a
// malformed source: the result list, an expression a string position cannot
// take, or a cost the rules do not bound decides each one.
func TestGuardedMixedResultsRefusals(t *testing.T) {
	for _, tc := range []struct{ name, function, src string }{
		{"a named string result", "Tag", decl(
			"type Label string",
			`func Tag(s string) (Label, bool) { if s == "" { return "", false }; return Label(s), true }`,
		)},
		{"an aliased string result", "Present", decl(
			"type Text = string",
			`func Present(s string) (Text, bool) { if s == "" { return "", false }; return s, true }`,
		)},
		{"a shadowed string result", "Present", decl(
			"type string interface{}",
			`func Present(x int) (int, string) { if x < 0 { return 0, nil }; return x, nil }`,
		)},
		{"named results", "Present", decl(
			`func Present(s string) (out string, ok bool) { if s == "" { return "", false }; return s, true }`,
		)},
		{"a pointer result", "Pick", decl(
			"type Row struct{ Name string }",
			`func Pick(r *Row) (string, *Row) { if r == nil { return "", nil }; return r.Name, r }`,
		)},
		{"a concatenated string", "Joined", decl(
			`func Joined(s string) (string, bool) { if s == "" { return "", false }; return s + "!", true }`,
		)},
		{"a call of unknown cost in a scalar position", "Late", decl(
			"var work func() int",
			`func Late(x int) (string, int) { if x < 0 { return "none", 0 }; return "many", work() }`,
		)},
		{"a comparison of two variable strings", "Both", decl(
			`func Both(a, b string) (string, bool) { if a == b { return a, true }; return b, false }`,
		)},
		{"a tuple-valued call", "Fold", decl(
			`func pair(x int) (int, string) { return x, "p" }`,
			`func Fold(x int) (int, string) { if x < 0 { return 0, "n" }; return pair(x) }`,
		)},
		{"an instantiated generic scalar beside a string", "Weight", decl(
			"type Count[T any] int",
			`func Weight(x int) (string, Count[byte]) { if x < 1 { return "", 0 }; return "one", 1 }`,
		)},
		{"an unsupported scalar in a middle position", "Weight", decl(
			"type Count[T any] int",
			`func Weight(x int) (string, Count[byte], bool) { if x < 0 { return "", 0, false } else { return "one", 1, true } }`,
		)},
		{"an aliased string in a middle position", "Weight", decl(
			"type Text = string",
			`func Weight(x int) (bool, Text, int) { if x < 0 { return false, "", 0 }; return true, "one", 1 }`,
		)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("fixture should be well typed, but is not: %v", report.TypeErrors)
			}
			result := declarationOf(t, report, tc.function)
			if got := describeBound(result); got != boundUnknown {
				t.Errorf("%s reports %s, want %s\n  reason: %s",
					tc.function, got, boundUnknown, result.Reason)
			}
		})
	}
}

// TestGuardedMixedResultsEvidence checks what the proof of a mixed result list
// says. It states every returned value instead of one descriptor, and it never
// calls the whole list scalar.
func TestGuardedMixedResultsEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		function  string
		forbidden []string
		required  []string
	}{
		{
			"string beside a scalar",
			decl(`func Present(s string) (string, bool) { if s == "" { return "", false }; return s, true }`),
			"Present",
			[]string{"both scalar returns", "one fixed-size string descriptor"},
			[]string{"every returned value", "fixed-size descriptor", "one boolean condition", "Θ(1)"},
		},
		{
			"two strings over several guards",
			decl(`func Chain(a, b string) (string, string) { if a == "" { return "", "" }; if b == "" { return "", "x" }; return a, b }`),
			"Chain",
			[]string{"both scalar returns", "one fixed-size string descriptor"},
			[]string{"every returned value", "maximum number of conditions", "Θ(1)"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			result := declarationOf(t, report, tc.function)
			if !result.Time.Supported() {
				t.Fatalf("bound = %s, want a supported bound\n  reason: %s",
					describeBound(result), result.Reason)
			}
			proof := result.Reason + " " + strings.Join(result.Time.Evidence, " ")
			for _, want := range tc.required {
				if !strings.Contains(proof, want) {
					t.Errorf("the proof lacks %q:\n%s", want, proof)
				}
			}
			for _, forbidden := range tc.forbidden {
				if strings.Contains(proof, forbidden) {
					t.Errorf("the proof carries %q:\n%s", forbidden, proof)
				}
			}
		})
	}
}

// TestGuardedMixedResultsKeepScope holds the line the declaration proof must
// not move: the guard of a mixed result list stays unknown in isolation, and
// its returns keep the standalone cost the ordinary rules give them.
func TestGuardedMixedResultsKeepScope(t *testing.T) {
	src := decl(`func Present(s string) (string, bool) { if s == "" { return "", false }; return s, true }`)
	report, _ := analyzeSource(t, src)
	if got := describeBound(declarationOf(t, report, "Present")); got != establishedBound {
		t.Fatalf("the declaration reports %s, want %s", got, establishedBound)
	}
	branch := findResult(t, report, src, analysis.TargetStatement, "if s ==")
	if branch == nil {
		t.Fatal("no statement result for the guard of Present")
	}
	if got := describeBound(*branch); got != boundUnknown {
		t.Errorf("the if statement reports %s, want it to stay unknown", got)
	}
	for _, anchor := range []string{`return "", false`, "return s, true"} {
		stmt := findResult(t, report, src, analysis.TargetStatement, anchor)
		if stmt == nil {
			t.Fatalf("no statement result for %q", anchor)
		}
		if got := describeBound(*stmt); got != boundUnknown {
			t.Errorf("the mixed return %q reports %s, want it to stay unknown", anchor, got)
		}
	}
}
