package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// checkGuardResult asserts the bound and the assumption count of one
// declaration and returns the result for further checks.
func checkGuardResult(t *testing.T, report analysis.Report, function, want string, assumptions int) analysis.Result {
	t.Helper()
	result := declarationOf(t, report, function)
	if got := describeBound(result); got != want {
		t.Fatalf("bound = %s, want %s\n  reason: %s", got, want, result.Reason)
	}
	if got := len(result.Time.Assumptions); got != assumptions {
		t.Errorf("%d assumptions, want %d: %v", got, assumptions, result.Time.Assumptions)
	}
	return result
}

// TestGuardedStringReturns covers the guard rule over a predeclared string
// result: literal and named-constant arms, existing string variables, an
// else arm, chained guards, short declarations and initializers, and the
// assumptions a built-in condition carries. Every fixture names its tested
// function Pick, so the lookup never parses the source.
func TestGuardedStringReturns(t *testing.T) {
	for _, tc := range []struct {
		name, src, want string
		assumptions     int
	}{
		{"literal fallback",
			decl(`func Pick(s string) string { if s == "" { return "none" }; return s }`),
			establishedBound, 0},
		{"literal and else arm",
			decl(`func Pick(s string, ok bool) string { if ok { return s } else { return "missing" } }`),
			establishedBound, 0},
		{"chained guards",
			decl(`func Pick(s string) string { if s == "" { return "none" }; if s == "x" { return "ex" }; return s }`),
			establishedBound, 0},
		{"else if chain",
			decl(`func Pick(s string) string { if s == "" { return "none" } else if s == "x" { return "ex" } else { return s } }`),
			establishedBound, 0},
		{"named constant arm",
			decl(`const Fallback = "none"`, `func Pick(s string) string { if s == "" { return Fallback }; return s }`),
			establishedBound, 0},
		{"two string parameters",
			decl(`func Pick(s, fallback string) string { if s != "" { return s }; return fallback }`),
			establishedBound, 0},
		{"built-in length condition",
			decl(`func Pick(s string) string { if len(s) > 0 { return s }; return "none" }`),
			conditionalBound, 1},
		{"length prefix",
			decl(`func Pick(s string) string { n := len(s); if n == 0 { return "none" }; return s }`),
			conditionalBound, 1},
		{"length initializer",
			decl(`func Pick(s string) string { if n := len(s); n == 0 { return "none" }; return s }`),
			conditionalBound, 1},
		{"both assumptions",
			decl(`func Pick(xs []int, ys []int) string { if len(xs) == 0 { return "none" }; if cap(ys) == 0 { return "empty" }; return "ok" }`),
			conditionalBound, 2},
		{"aliased parameter",
			decl("type Text = string", `func Pick(s Text) string { if s == "" { return "none" }; return s }`),
			establishedBound, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			result := checkGuardResult(t, report, "Pick", tc.want, tc.assumptions)
			if tc.want != boundUnknown && len(result.Time.Evidence) == 0 {
				t.Error("a supported bound carries no evidence")
			}
			if result.Space != nil {
				t.Error("unexpected space measure")
			}
		})
	}
}

// TestGuardedStringMethods covers the receiver shapes: a pointer receiver over
// a string field, a nil guard, a fixed-width scalar receiver, and the value
// receiver the fixed-cost rule already turns away for scalars.
func TestGuardedStringMethods(t *testing.T) {
	for _, tc := range []struct {
		name, method, src, want string
		assumptions             int
	}{
		{"pointer receiver field", "Name", decl(
			"type Row struct{ name string }",
			`func (r *Row) Name() string { if r.name == "" { return "unset" }; return r.name }`,
		), establishedBound, 0},
		{"nil guard", "Label", decl(
			"type Row struct{ name string }",
			`func (r *Row) Label() string { if r == nil { return "none" }; return r.name }`,
		), conditionalBound, 1},
		{"scalar receiver", "Tag", decl(
			"type Rank int",
			`func (r Rank) Tag() string { if r == 0 { return "zero" }; return "many" }`,
		), establishedBound, 0},
		{"nil-tested pointer parameter", "Label", decl(
			"type Row struct{ name string }",
			`func Label(p *Row) string { if p == nil { return "none" }; return p.name }`,
		), conditionalBound, 1},
		{"value receiver struct", "Text", decl(
			"type Box struct{ text string }",
			`func (b Box) Text() string { if b.text == "" { return "x" }; return b.text }`,
		), boundUnknown, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			checkGuardResult(t, report, tc.method, tc.want, tc.assumptions)
		})
	}
}

// TestGuardedStringReturnsNearMisses covers the arms and signatures the rule
// must turn away: work instead of a descriptor copy, a comparison of two
// variable strings, and every shape the scalar guard eligibility already
// refuses. Every fixture must type-check, so a refusal never comes from a
// malformed source; the intentional type errors live in the ill-typed test
// below. A fixture may carry a helper the ordinary rules prove, which is not
// what this test is about.
func TestGuardedStringReturnsNearMisses(t *testing.T) {
	for _, tc := range []struct{ name, function, src string }{
		{"concatenation arm", "Joined",
			decl(`func Joined(s string) string { if s == "" { return s + "!" }; return s }`)},
		{"constant concatenation arm", "ConstJoin",
			decl(`func ConstJoin(s string) string { if s == "" { return "a" + "b" }; return s }`)},
		{"call arm", "Called",
			decl("func trim(s string) string { return s }",
				`func Called(s string) string { if s == "" { return trim(s) }; return s }`)},
		{"callback arm", "Cb",
			decl("func apply(f func() string) string { return f() }",
				`func Cb(s string) string { if s == "" { return apply(func() string { return s }) }; return s }`)},
		{"two variable strings", "Both",
			decl(`func Both(a, b string) string { if a == b { return a }; return b }`)},
		{"slice element arm", "First",
			decl(`func First(xs []string) string { if len(xs) == 0 { return "none" }; return xs[0] }`)},
		{"dereference arm", "Deref",
			decl(`func Deref(p *string) string { if p == nil { return "none" }; return *p }`)},
		{"named result", "Named",
			decl(`func Named(s string) (out string) { if s == "" { return "none" }; return s }`)},
		{"blank parameter", "Blanked",
			decl(`func Blanked(_ string, s string) string { if s == "" { return "none" }; return s }`)},
		{"variadic", "Spread",
			decl(`func Spread(s string, rest ...string) string { if s == "" { return "none" }; return s }`)},
		{"generic", "Gen",
			decl(`func Gen[T ~string](a, b T) string { if a == b { return "x" }; return "y" }`)},
		{"imported parameter type", "Title",
			decl(`import "strings"`,
				`func Title(xs strings.Reader, ok bool) string { if ok { return "a" }; return "b" }`)},
		{"trailing return after else", "Tail",
			decl(`func Tail(s string) string { if s == "" { return "none" } else { return "x" }; return s }`)},
		{"extra statement", "Extra",
			decl(`func Extra(s string) string { if s == "" { return "none" }; println(s); return s }`)},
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

// TestGuardedStringReturnsIllTyped covers inputs the checker refuses inside
// the declaration. The type error, not the rule, is the first thing found.
func TestGuardedStringReturnsIllTyped(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"condition compares a string to an int",
			decl(`func Bad(s string) string { if s == 0 { return "none" }; return s }`)},
		{"arm returns an int",
			decl(`func Bad2(s string) string { if s == "" { return 0 }; return s }`)},
		{"field is not a string",
			decl("type Row struct{ count int }",
				`func (r *Row) Name() string { if r.count == 0 { return "x" }; return r.name }`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if !report.IllTyped || len(report.TypeErrors) == 0 {
				t.Fatalf("the fixture should be ill typed, but is not: %v", report.TypeErrors)
			}
			for _, result := range report.Results {
				if result.Kind != analysis.TargetFunction {
					continue
				}
				if got := describeBound(result); got != boundUnknown {
					t.Errorf("%s reports %s, want %s", result.Name, got, boundUnknown)
				}
			}
		})
	}
}

// TestGuardedStringEvidence checks what the proof says. A string guard names
// the fixed-size descriptor, never a scalar return, and the sequence and short
// declaration wording stays accurate for the shape it covers.
func TestGuardedStringEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		function  string
		forbidden []string
		required  []string
	}{
		{
			"one guard",
			decl(`func OrDefault(s string) string { if s == "" { return "none" }; return s }`),
			"OrDefault",
			[]string{"scalar"},
			[]string{"fixed-size string descriptor", "one boolean condition", "Θ(1)"},
		},
		{
			"chained guards",
			decl(`func Chain(s string) string { if s == "" { return "none" }; if s == "x" { return "ex" }; return s }`),
			"Chain",
			[]string{"scalar", "one boolean condition", "two paths"},
			[]string{"fixed-size string descriptor", "maximum number of conditions"},
		},
		{
			"short declaration",
			decl(`func Counted(s string) string { n := len(s); if n == 0 { return "none" }; return s }`),
			"Counted",
			[]string{"scalar", "without an initializer"},
			[]string{"fixed-size string descriptor", "short declaration"},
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

// TestGuardedStringStatementScope covers the two facts the declaration proof
// must not disturb: the if statement stays unknown in isolation, and the
// string returns keep their own standalone cost, which the rules do not bound.
func TestGuardedStringStatementScope(t *testing.T) {
	src := decl(`func OrDefault(s string) string { if s == "" { return "none" }; return s }`)
	report, _ := analyzeSource(t, src)
	if got := describeBound(declarationOf(t, report, "OrDefault")); got != establishedBound {
		t.Fatalf("the declaration reports %s, want %s", got, establishedBound)
	}
	branch := findResult(t, report, src, analysis.TargetStatement, "if s ==")
	if branch == nil {
		t.Fatal("no statement result for the guard of OrDefault")
	}
	if got := describeBound(*branch); got != boundUnknown {
		t.Errorf("the if statement reports %s, want it to stay unknown", got)
	}
	for _, anchor := range []string{`return "none"`, "return s"} {
		stmt := findResult(t, report, src, analysis.TargetStatement, anchor)
		if stmt == nil {
			t.Fatalf("no statement result for %q", anchor)
		}
		if got := describeBound(*stmt); got != boundUnknown {
			t.Errorf("the string return %q reports %s, want it to stay unknown", anchor, got)
		}
	}
}

// TestStringGuardLeavesLeafCallsUnknown holds the line the scalar rules draw:
// a string guard does not make its declaration a scalar leaf, so a call of it
// still carries no constant cost.
func TestStringGuardLeavesLeafCallsUnknown(t *testing.T) {
	src := decl(
		`func OrDefault(s string) string { if s == "" { return "none" }; return s }`,
		`func Use() string { return OrDefault("x") }`,
	)
	report, _ := analyzeSource(t, src)
	if got := describeBound(declarationOf(t, report, "Use")); got != boundUnknown {
		t.Errorf("Use reports %s, want %s: a string guard is not a scalar leaf", got, boundUnknown)
	}
}
