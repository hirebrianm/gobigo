package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// forwardCaller is the declaration the rule admits: one return of one direct call
// that hands the caller's own parameter, unchanged, to a helper the file models.
const forwardCaller = "func Wrap(n string) string { return clean(n) }"

// The two helper bodies a caller can forward to, behind the aliased import.
const (
	forwardDirectHelper = "func clean(s string) string { return st.ToLower(st.TrimSpace(s)) }"
	forwardSuffixHelper = "func clean(s string) string {\n" +
		"\ts = st.ToLower(st.TrimSpace(s))\n" +
		"\ts = st.TrimSuffix(s, \".\")\n" +
		"\treturn s\n" +
		"}"
)

// forwardPackage assembles one well-formed file of package demo holding the given
// declarations behind the aliased strings import, so a case states the order it
// needs and a fixture holds nothing but the shapes it is about.
func forwardPackage(declarations ...string) string {
	return "package demo\n\nimport st \"strings\"\n\n" + strings.Join(declarations, "\n\n") + "\n"
}

// TestNormalizeForward covers a declaration whose whole body is one direct call
// forwarding its one string parameter, unchanged, to a normalization helper the
// same file already models.
//
// Reasoning: the caller's declaration and its one return each take the conditional
// Θ(1 + m) bound of the helper's own shape, where m is the caller's parameter's
// byte length, under exactly that shape's assumptions and fresh evidence. The call
// earns no bound of its own, because the helper's scan is charged once, inside the
// declaration and the return that carry it. The helper keeps the classification
// and the evidence it already had, and neither target shares a slice with the
// other.
func TestNormalizeForward(t *testing.T) {
	for _, tt := range []struct {
		name   string
		decls  []string
		suffix bool
	}{
		{
			name:   "the direct helper after the caller",
			decls:  []string{forwardCaller, forwardDirectHelper},
			suffix: false,
		},
		{
			name:   "the direct helper before the caller",
			decls:  []string{forwardDirectHelper, forwardCaller},
			suffix: false,
		},
		{
			name:   "the suffix helper after the caller",
			decls:  []string{forwardCaller, forwardSuffixHelper},
			suffix: true,
		},
		{
			name:   "the suffix helper before the caller",
			decls:  []string{forwardSuffixHelper, forwardCaller},
			suffix: true,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := forwardPackage(tt.decls...)
			assumptions := normalizeExpectedAssumptions()
			if !tt.suffix {
				assumptions = normalizeDirectExpectedAssumptions()
			}
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			if !report.ModeledOperation {
				t.Error("the report does not say a modeled operation was classified")
			}
			dimension := analysis.Dimension{Name: "n", Symbol: "m", Definition: "m = len(n) in bytes"}
			declaration := declarationOf(t, report, "Wrap")
			returned := wantResult(t, report, src, analysis.TargetStatement, "return clean(n)")
			for _, target := range []struct {
				label  string
				result analysis.Result
			}{{"declaration", declaration}, {"return", returned}} {
				if got := describeBound(target.result); got != "Θ(1 + m)/conditional" {
					t.Errorf("%s: bound = %s, want Θ(1 + m)/conditional\n  reason: %s",
						target.label, got, target.result.Reason)
				}
				if target.result.Time.Growth != analysis.GrowthLinear ||
					target.result.Time.Dimension != dimension {
					t.Errorf("%s: growth or dimension = %v %+v, want linear %+v",
						target.label, target.result.Time.Growth, target.result.Time.Dimension, dimension)
				}
				if !slices.Equal(target.result.Time.Assumptions, assumptions) {
					t.Errorf("%s: assumptions = %v, want exactly the helper's modeled pair",
						target.label, target.result.Time.Assumptions)
				}
				if len(target.result.Time.Evidence) == 0 {
					t.Errorf("%s: supported bound carries no evidence", target.label)
				}
				if target.result.Space != nil || carriesAForeignFact(target.result) {
					t.Errorf("%s: unexpected space or foreign facts", target.label)
				}
				proof := target.result.Reason + " " + strings.Join(target.result.Time.Evidence, " ")
				for _, phrase := range []string{"on entry", "removed plus remaining", "all-whitespace",
					"UTF-8 width", "passed unchanged", "no linear bound of their own"} {
					if !strings.Contains(proof, phrase) {
						t.Errorf("%s: the proof lacks %q:\n%s", target.label, phrase, proof)
					}
				}
				// The proof states exactly the shape its helper holds, so a direct
				// forwarder never claims a suffix and a suffix forwarder does.
				if stated := strings.Contains(proof, "suffix"); stated != tt.suffix {
					t.Errorf("%s: the proof states the suffix shape = %v, want %v:\n%s",
						target.label, stated, tt.suffix, proof)
				}
			}
			if len(declaration.Time.Assumptions) > 0 && len(returned.Time.Assumptions) > 0 &&
				&declaration.Time.Assumptions[0] == &returned.Time.Assumptions[0] {
				t.Error("declaration and return share the assumption slice")
			}
			if len(declaration.Time.Evidence) > 0 && len(returned.Time.Evidence) > 0 &&
				&declaration.Time.Evidence[0] == &returned.Time.Evidence[0] {
				t.Error("declaration and return share the evidence slice")
			}
			// The call earns no bound of its own: the helper's scan is charged once,
			// inside the declaration and the return that carry it.
			call := wantResult(t, report, src, analysis.TargetExpression, "clean(n)")
			wantUnknown(t, call, "not a supported operation")
			// The helper keeps the classification it already had.
			helper := declarationOf(t, report, "clean")
			if got := describeBound(helper); got != "Θ(1 + n)/conditional" {
				t.Errorf("helper: bound = %s, want Θ(1 + n)/conditional\n  reason: %s",
					got, helper.Reason)
			}
		})
	}
}

// TestNormalizeForwardRefusals checks the fail-closed shapes: nothing but the one
// precise return of a direct call to a helper this file already models earns the
// bound, and every refusal keeps the ordinary unknown of the body it could not
// prove.
//
// A fixture can hold a positive helper that sets the modeled operation flag and
// carries its own linear bound even when the caller is refused, so no check here
// reads the whole report.
func TestNormalizeForwardRefusals(t *testing.T) {
	for _, tt := range []struct {
		name  string
		decls []string
	}{
		{
			name:  "the helper holds another body",
			decls: []string{forwardCaller, "func clean(s string) string { return st.ToLower(s) }"},
		},
		{
			name: "the helper chains through another helper",
			decls: []string{"func Wrap(n string) string { return middle(n) }",
				"func middle(s string) string { return clean(s) }", forwardDirectHelper},
		},
		{
			name:  "the helper is recursive",
			decls: []string{forwardCaller, "func clean(s string) string { return clean(st.TrimSpace(s)) }"},
		},
		{
			name: "the helper is a variable alias",
			decls: []string{forwardCaller,
				`var clean = func(s string) string { return st.ToLower(st.TrimSpace(s)) }`},
		},
		{
			name: "the caller has a receiver",
			decls: []string{"type marker struct{}",
				"func (marker) Wrap(n string) string { return clean(n) }", forwardDirectHelper},
		},
		{
			name:  "the caller takes a second parameter",
			decls: []string{"func Wrap(n, t string) string { return clean(n) }", forwardDirectHelper},
		},
		{
			name:  "the argument is transformed",
			decls: []string{"func Wrap(n string) string { return clean(st.TrimSpace(n)) }", forwardDirectHelper},
		},
		{
			name:  "the argument is another variable",
			decls: []string{"var other string", "func Wrap(n string) string { return clean(other) }", forwardDirectHelper},
		},
		{
			name: "the helper is variadic and the call carries an ellipsis",
			decls: []string{"func Wrap(n string) string { return clean([]string{n}...) }",
				"func clean(ss ...string) string { return st.ToLower(st.TrimSpace(ss[0])) }"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, forwardPackage(tt.decls...))
			if report.IllTyped {
				t.Fatalf("valid fixture is not well typed: %v", report.TypeErrors)
			}
			wantUnknown(t, declarationOf(t, report, "Wrap"), "not a supported constant-time")
		})
	}
}

// TestNormalizeForwardRefusesMalformed covers the two fixtures the checker
// rejects: a problem the checker reports inside the helper's own declaration, and
// a caller the checker cannot resolve. Both refuse the rule and keep the ordinary
// unknown of the body it could not prove.
func TestNormalizeForwardRefusesMalformed(t *testing.T) {
	for _, tt := range []struct {
		name  string
		decls []string
	}{
		{
			name:  "the helper holds a type problem",
			decls: []string{forwardCaller, forwardDirectHelper, "var clean = 1"},
		},
		{
			name:  "the caller is called with the wrong number of arguments",
			decls: []string{"func Wrap(n string) string { return clean(n, n) }", forwardDirectHelper},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, forwardPackage(tt.decls...))
			if !report.IllTyped || len(report.TypeErrors) == 0 {
				t.Fatalf("the malformed fixture should be ill typed, but is not: %v", report.TypeErrors)
			}
			wantUnknown(t, declarationOf(t, report, "Wrap"), "not a supported constant-time")
		})
	}
}

// TestNormalizeForwardIsSameFileOnly checks the evidence boundary: the helper
// index is this file's alone, so a caller whose helper is declared in another file
// of the same selection stays unknown even though that file models the helper.
// The caller file imports strings and uses it, so its own index is built and empty.
func TestNormalizeForwardIsSameFileOnly(t *testing.T) {
	files, set := syntax.DiscoverTogether([]source.Snapshot{
		packageInput("caller.go", "import \"strings\"\n\nvar trimmed = strings.TrimSpace(\"demo\")\n\n"+
			"func Wrap(n string) string { return clean(n) }"),
		packageInput("helper.go", "import \"strings\"\n\n"+
			"func clean(s string) string { return strings.ToLower(strings.TrimSpace(s)) }"),
	})
	reports := packageReports(t, files, set)
	caller := declarationOf(t, reports[0], "Wrap")
	if caller.Time.Supported() {
		t.Errorf("a helper in another file earned a bound: %s\n  reason: %s",
			describeBound(caller), caller.Reason)
	}
	if !strings.Contains(caller.Reason, "not a supported constant-time") {
		t.Errorf("the caller's reason = %q, want the ordinary unsupported one", caller.Reason)
	}
	// The helper keeps its own bound in the file that declares it.
	helper := declarationOf(t, reports[1], "clean")
	if got := describeBound(helper); got != "Θ(1 + n)/conditional" {
		t.Errorf("helper: bound = %s, want Θ(1 + n)/conditional\n  reason: %s", got, helper.Reason)
	}
}
