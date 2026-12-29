package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// TestNilErrorReturnStatement covers the ordinary shape: one guard arm of a
// declaration no rule bounds returns the bare predeclared nil into the single
// unnamed error result. The statement earns a conditional Θ(1) of its own and
// carries the nil assumption alone, while the declaration and the branch that
// holds it stay unknown.
func TestNilErrorReturnStatement(t *testing.T) {
	src := decl(`func Read(n int) error {
	if n == 0 {
		return nil
	}
	return Read(n - 1)
}`)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	if got := describeBound(declarationOf(t, report, "Read")); got != boundUnknown {
		t.Errorf("Read reports %s, want %s", got, boundUnknown)
	}
	if got := describeBound(wantResult(t, report, src, analysis.TargetStatement, "if n == 0 {")); got != boundUnknown {
		t.Errorf("the branch statement reports %s, want unknown", got)
	}
	stmt := wantResult(t, report, src, analysis.TargetStatement, "return nil")
	if got := describeBound(stmt); got != conditionalBound {
		t.Fatalf("the nil return reports %s, want %s\n  reason: %s", got, conditionalBound, stmt.Reason)
	}
	if len(stmt.Time.Assumptions) != 1 || !strings.Contains(stmt.Time.Assumptions[0], "predeclared nil") {
		t.Errorf("assumptions = %q, want the nil shadow alone", stmt.Time.Assumptions)
	}
	if stmt.Space != nil || carriesAForeignFact(stmt) {
		t.Errorf("carried storage or foreign facts: %+v", stmt)
	}
	text := stmt.Reason + " " + strings.Join(stmt.Time.Evidence, " ") + " " + strings.Join(stmt.Time.Assumptions, " ")
	if !strings.Contains(text, "fixed-size") {
		t.Errorf("the proof does not name the fixed-size value: %s", text)
	}
	// The proof is time-only: it names one fixed-size value and makes no allocation
	// claim, in either direction.
	if strings.Contains(strings.ToLower(text), "allocat") {
		t.Errorf("the time-only proof carries an allocation claim: %s", text)
	}
}

// The innermost enclosing function is what a bare nil return is checked
// against: a closure with an error result earns the bound, a closure with a
// defined error type does not, and a guard arm of the enclosing declaration is
// proved on its own without proving that declaration.
func TestNilErrorReturnClosureBoundary(t *testing.T) {
	for _, tc := range []struct{ name, src, want, declaration, declared string }{
		{"closure result",
			decl(`func Wrap(n int) int {
	inner := func() error { return nil }
	_ = inner
	return n
}`), conditionalBound, "", ""},
		{"defined result",
			decl(`type Failure error`,
				`func Wrap(n int) int {
	defined := func() Failure { return nil }
	_ = defined
	return n
}`), boundUnknown, "", ""},
		{"enclosing declaration",
			decl(`func Wrap(n int) error {
	report := func() string { return "x" }
	_ = report
	if n == 0 {
		return nil
	}
	return nil
}`), conditionalBound, "Wrap", boundUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			if got := describeBound(wantResult(t, report, tc.src, analysis.TargetStatement, "return nil")); got != tc.want {
				t.Errorf("the nil return reports %s, want %s", got, tc.want)
			}
			if tc.declaration != "" {
				if got := describeBound(declarationOf(t, report, tc.declaration)); got != tc.declared {
					t.Errorf("%s reports %s, want %s", tc.declaration, got, tc.declared)
				}
			}
		})
	}
}

// Every shape near the rule keeps its statement unknown: the proof admits one
// bare nil written as a direct identifier and handed to the one unnamed result
// the checker resolved to the predeclared error interface, and nothing beside it.
func TestNilErrorReturnNearMisses(t *testing.T) {
	for _, tc := range []struct{ name, anchor, src string }{
		{"parenthesized nil", `return (nil)`,
			decl(`func Paren(n int) error { if n == 0 { return (nil) }; return nil }`)},
		{"converted nil", `return error(nil)`,
			decl(`func Conv(n int) error { if n == 0 { return error(nil) }; return nil }`)},
		{"named result", `return nil`,
			decl(`func Named(n int) (err error) { if n == 0 { return nil }; return nil }`)},
		{"multiple results", `return nil, 0`,
			decl(`func Two(n int) (error, int) { if n == 0 { return nil, 0 }; return nil, 0 }`)},
		{"defined error type", `return nil`,
			decl(`type Failure error`,
				`func Defined(n int) Failure { if n == 0 { return nil }; return nil }`)},
		{"aliased error type", `return nil`,
			decl(`type Alias = error`,
				`func Aliased(n int) Alias { if n == 0 { return nil }; return nil }`)},
		{"shadowed error type", `return nil`,
			decl(`type error interface{}`,
				`func Shadowed(n int) error { if n == 0 { return nil }; return nil }`)},
		{"shadowed nil", `return nil`,
			decl(`func Shadowed(n int) error { nil := error(nil); _ = nil; if n == 0 { return nil }; return nil }`)},
		{"other interface result", `return nil`,
			decl(`func Other(n int) any { if n == 0 { return nil }; return nil }`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			if got := describeBound(wantResult(t, report, tc.src, analysis.TargetStatement, tc.anchor)); got != boundUnknown {
				t.Errorf("the statement reports %s, want unknown", got)
			}
		})
	}
}

// A result type this file cannot resolve gives the return no error result to
// hand its value to, so the statement stays unknown even though the declaration
// that holds it is right there.
func TestNilErrorReturnUnresolvedResult(t *testing.T) {
	src := decl(`func Missing(n int) Nope { if n == 0 { return nil }; return nil }`)
	report, _ := analyzeSource(t, src)
	if !report.IllTyped || len(report.TypeErrors) == 0 {
		t.Fatalf("the fixture should be ill typed, but is not: %v", report.TypeErrors)
	}
	if got := describeBound(wantResult(t, report, src, analysis.TargetStatement, "return nil")); got != boundUnknown {
		t.Errorf("the nil return reports %s, want unknown", got)
	}
}

// A type error the checker places on another statement leaves that statement
// unknown and leaves the nil return undisturbed: the local claim rests on the
// statement itself, and an error it does not contain blocks nothing.
func TestNilErrorReturnIllTypedDeclaration(t *testing.T) {
	src := decl(`func Bad(n int) error { if n == 0 { return "none" }; return nil }`)
	report, _ := analyzeSource(t, src)
	if !report.IllTyped || len(report.TypeErrors) == 0 {
		t.Fatalf("the fixture should be ill typed, but is not: %v", report.TypeErrors)
	}
	if got := describeBound(declarationOf(t, report, "Bad")); got != boundUnknown {
		t.Errorf("Bad reports %s, want %s", got, boundUnknown)
	}
	if got := describeBound(wantResult(t, report, src, analysis.TargetStatement, `return "none"`)); got != boundUnknown {
		t.Errorf("the ill-typed return reports %s, want unknown", got)
	}
	if got := describeBound(wantResult(t, report, src, analysis.TargetStatement, "return nil")); got != conditionalBound {
		t.Errorf("the nil return reports %s, want %s", got, conditionalBound)
	}
}

// The whole-body direct return rule already proves one return of the predeclared
// nil, and this extension changes nothing there: the statement keeps that rule's
// bound and its own reason.
func TestNilErrorReturnLeavesDirectProof(t *testing.T) {
	src := decl(`func Done() error { return nil }`)
	report, _ := analyzeSource(t, src)
	if got := describeBound(declarationOf(t, report, "Done")); got != conditionalBound {
		t.Errorf("Done reports %s, want %s", got, conditionalBound)
	}
	stmt := wantResult(t, report, src, analysis.TargetStatement, "return nil")
	if got := describeBound(stmt); got != conditionalBound {
		t.Fatalf("the nil return reports %s, want %s\n  reason: %s", got, conditionalBound, stmt.Reason)
	}
	if !strings.Contains(stmt.Reason, "fixed-size reference or descriptor") {
		t.Errorf("the direct return rule no longer states its own reason: %s", stmt.Reason)
	}
}

// A sibling declaration decides whether a bare nil return is proved. Read alone is
// conditional on the predeclared nil and the predeclared error; a sibling that
// spells the result through its own alias of error, declares its own nil or shadows
// error replaces one of those two names, so the same return stays unknown beside
// it. The enclosing declaration is unknown in every view.
func TestPackageNilErrorReturnScope(t *testing.T) {
	for _, tc := range []struct{ name, sibling, use, alone, together string }{
		{"aliased result", "type Err = error",
			`func Read(n int) Err { if n == 0 { return nil }; return Read(n - 1) }`,
			boundUnknown, boundUnknown},
		{"sibling declares nil", "var nil error",
			`func Read(n int) error { if n == 0 { return nil }; return Read(n - 1) }`,
			conditionalBound, boundUnknown},
		{"sibling shadows error", "type error interface{}",
			`func Read(n int) error { if n == 0 { return nil }; return Read(n - 1) }`,
			conditionalBound, boundUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			use := packageInput("use.go", tc.use)
			src := string(use.Data)
			isolated, err := analysis.Analyze(syntax.Discover([]source.Snapshot{use})[0])
			if err != nil {
				t.Fatal(err)
			}
			// The aliased case names its result type in the sibling, so use.go alone
			// cannot resolve it and is ill typed; the bound is checked either way.
			wantAt(t, isolated, src, analysis.TargetStatement, "return nil", tc.alone)
			wantAt(t, isolated, src, analysis.TargetFunction, "func Read", boundUnknown)

			files, set := syntax.DiscoverTogether([]source.Snapshot{
				packageInput("sib.go", tc.sibling), use,
			})
			reports := packageReports(t, files, set)
			if len(reports) != 2 {
				t.Fatalf("got %d reports, want 2", len(reports))
			}
			for _, report := range reports {
				if report.IllTyped {
					t.Fatalf("%s: unexpected type errors: %v", report.Path, report.TypeErrors)
				}
			}
			// packageReports preserves the input order, so index 1 is use.go.
			if !strings.HasSuffix(reports[1].Path, "/use.go") {
				t.Fatalf("report order changed: %s is not use.go", reports[1].Path)
			}
			wantAt(t, reports[1], src, analysis.TargetStatement, "return nil", tc.together)
			wantAt(t, reports[1], src, analysis.TargetFunction, "func Read", boundUnknown)
		})
	}
}
