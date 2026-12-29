package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// wantVariableReturn asserts one return of an existing variable carries the bound
// and the reason this fallback earns, and nothing else: no assumption, no storage
// record and no foreign fact. The reason is what separates it from any other rule
// that could bound a statement, so the scope tests that replaced an unknown with
// this bound name the rule that owns it instead of accepting any constant bound.
func wantVariableReturn(t *testing.T, report analysis.Report, src, anchor string) {
	t.Helper()
	stmt := wantResult(t, report, src, analysis.TargetStatement, anchor)
	if got := describeBound(stmt); got != establishedBound {
		t.Errorf("the return %q reports %s, want %s\n  reason: %s", anchor, got, establishedBound, stmt.Reason)
	}
	if !strings.Contains(stmt.Reason, "return of an existing variable copies one fixed-size value") {
		t.Errorf("the return %q reports %q, want the variable return rule's own reason", anchor, stmt.Reason)
	}
	if len(stmt.Time.Assumptions) != 0 || stmt.Space != nil || carriesAForeignFact(stmt) {
		t.Errorf("the return %q carries assumptions, storage or foreign facts: %+v", anchor, stmt)
	}
}

// TestVariableReturnStatement covers the ordinary shape: one arm of a declaration
// no rule bounds returns one existing variable to the single unnamed result of the
// innermost function. The statement earns an established Θ(1) of its own with no
// assumption, while the declaration and the branch that holds it stay unknown.
func TestVariableReturnStatement(t *testing.T) {
	src := decl(`func Read(n int) []byte {
	data := make([]byte, n)
	if n == 0 {
		return data
	}
	return slow(n)
}`,
		`func slow(n int) []byte {
	out := make([]byte, 0)
	for i := 0; i < n; i++ {
		out = append(out, byte(i))
	}
	return out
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
	stmt := wantResult(t, report, src, analysis.TargetStatement, "return data")
	if got := describeBound(stmt); got != establishedBound {
		t.Fatalf("the variable return reports %s, want %s\n  reason: %s", got, establishedBound, stmt.Reason)
	}
	// The bound rests on the resolved identity and the descriptor shape alone, so it
	// carries no assumption and stays established rather than conditional.
	if len(stmt.Time.Assumptions) != 0 {
		t.Errorf("assumptions = %q, want none", stmt.Time.Assumptions)
	}
	if stmt.Space != nil || carriesAForeignFact(stmt) {
		t.Errorf("carried storage or foreign facts: %+v", stmt)
	}
	text := stmt.Reason + " " + strings.Join(stmt.Time.Evidence, " ")
	if !strings.Contains(text, "fixed-size") {
		t.Errorf("the proof does not name the fixed-size value: %s", text)
	}
	// The proof is time-only: it copies the variable's own fixed-size value and makes
	// no allocation claim, in either direction, and scans none of the contents a
	// descriptor refers to.
	if strings.Contains(strings.ToLower(text), "allocat") {
		t.Errorf("the time-only proof carries an allocation claim: %s", text)
	}
}

// The shapes real code returns from cover one parameter, one variable a preceding
// statement bound and one method parameter. Each earns the statement's own bound
// inside a declaration the rules leave unknown.
func TestVariableReturnShapes(t *testing.T) {
	for _, tc := range []struct{ name, src, anchor, declaration string }{
		{"a parameter",
			decl(`func Label(fallback string, n int) string {
	if n == 0 {
		return fallback
	}
	return Label(fallback+"!", n - 1)
}`), "return fallback", "Label"},
		{"a variable a call bound",
			decl(`func Render(data []byte) []byte {
	out := build(data)
	if len(data) == 0 {
		return out
	}
	return out
}`,
				`func build(data []byte) []byte {
	out := make([]byte, 0)
	for _, item := range data {
		out = append(out, item)
	}
	return out
}`), "return out", "Render"},
		{"a method parameter",
			decl("type Row struct{ Name string }",
				`func (r *Row) Render(fallback string, n int) string {
	if n == 0 {
		return fallback
	}
	out := ""
	for i := 0; i < n; i++ {
		out += r.Name
	}
	return out
}`), "return fallback", "Render"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			stmt := wantResult(t, report, tc.src, analysis.TargetStatement, tc.anchor)
			if got := describeBound(stmt); got != establishedBound {
				t.Fatalf("the return reports %s, want %s\n  reason: %s", got, establishedBound, stmt.Reason)
			}
			if got := describeBound(declarationOf(t, report, tc.declaration)); got != boundUnknown {
				t.Errorf("%s reports %s, want %s", tc.declaration, got, boundUnknown)
			}
		})
	}
}

// The innermost enclosing function is what the returned variable is checked
// against: a closure returning a variable of the enclosing declaration earns the
// bound on its own statement, a closure with a named result does not, and neither
// proves the declaration that holds it.
func TestVariableReturnClosureBoundary(t *testing.T) {
	for _, tc := range []struct{ name, src, anchor, want, declaration, declared string }{
		{"a closure returning an outer variable",
			decl(`func Wrap(n int) []byte {
	data := make([]byte, n)
	inner := func() []byte { return data }
	_ = inner()
	return slow(n)
}`,
				`func slow(n int) []byte {
	out := make([]byte, 0)
	for i := 0; i < n; i++ {
		out = append(out, byte(i))
	}
	return out
}`), "return data", establishedBound, "Wrap", boundUnknown},
		{"a closure with a named result",
			decl(`func Wrap(n int) []byte {
	data := make([]byte, n)
	inner := func() (out []byte) { return data }
	_ = inner()
	return slow(n)
}`,
				`func slow(n int) []byte {
	out := make([]byte, 0)
	for i := 0; i < n; i++ {
		out = append(out, byte(i))
	}
	return out
}`), "return data", boundUnknown, "Wrap", boundUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			if got := describeBound(wantResult(t, report, tc.src, analysis.TargetStatement, tc.anchor)); got != tc.want {
				t.Errorf("the return reports %s, want %s", got, tc.want)
			}
			if got := describeBound(declarationOf(t, report, tc.declaration)); got != tc.declared {
				t.Errorf("%s reports %s, want %s", tc.declaration, got, tc.declared)
			}
		})
	}
}

// An interface result copies the interface value the variable already holds.
// Handing a concrete value to an error result would convert it first, which is a
// different value, so only the copy of the interface earns the bound.
func TestVariableReturnInterfaceIdentity(t *testing.T) {
	copied := decl("type Failure struct{}",
		`func (Failure) Error() string { return "" }`,
		`func Wrap(ok bool) error {
	var err error
	if ok {
		err = Failure{}
		return err
	}
	return err
}`)
	report, _ := analyzeSource(t, copied)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	stmt := wantResult(t, report, copied, analysis.TargetStatement, "return err")
	if got := describeBound(stmt); got != establishedBound {
		t.Fatalf("the interface copy reports %s, want %s\n  reason: %s", got, establishedBound, stmt.Reason)
	}

	converted := decl("type Failure struct{}",
		`func (Failure) Error() string { return "" }`,
		`func Wrap(f Failure, ok bool) error {
	if ok {
		return f
	}
	return nil
}`)
	report, _ = analyzeSource(t, converted)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	if got := describeBound(wantResult(t, report, converted, analysis.TargetStatement, "return f")); got != boundUnknown {
		t.Errorf("the converted value reports %s, want unknown", got)
	}
}

// Every shape near the rule keeps its statement unknown: the proof admits one
// plain identifier naming an existing variable and the one unnamed result of the
// identical declared type, and nothing beside them.
func TestVariableReturnNearMisses(t *testing.T) {
	for _, tc := range []struct{ name, anchor, src string }{
		{"a named result", `return out`,
			decl(`func Named(out []byte, n int) (kept []byte) {
	if n == 0 {
		return out
	}
	return out
}`)},
		{"several results", `return out, err`,
			decl(`func Two(out []byte, err error, n int) ([]byte, error) {
	if n == 0 {
		return out, err
	}
	return out, err
}`)},
		{"a field", `return r.Name`,
			decl("type Row struct{ Name string }",
				`func Field(r Row, n int) string { if n == 0 { return r.Name }; return r.Name }`)},
		{"a conversion", `return []byte(data)`,
			decl(`func Conv(data []byte, n int) []byte {
	if n == 0 {
		return []byte(data)
	}
	return data
}`)},
		{"a channel direction change", `return c`,
			decl(`func Narrow(c chan int, n int) <-chan int { if n == 0 { return c }; return c }`)},
		{"a type parameter", `return v`,
			decl(`func Copy[T ~[]byte](v T, n int) T { if n == 0 { return v }; return v }`)},
		{"the predeclared nil", `return nil`,
			decl(`func Nil(out []byte, n int) []byte { if n == 0 { return nil }; return out }`)},
		{"an array result", `return a`,
			decl(`func Block(a [4096]byte, n int) [4096]byte { if n == 0 { return a }; return a }`)},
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

// A result or variable this file cannot resolve has no established type on either
// side, so the statement stays unknown even though the declaration is right there.
// The slice fixture reaches the same refusal one layer down: a supported outer
// shape whose component on both sides spells the unloaded member.
func TestVariableReturnUnresolvedImport(t *testing.T) {
	for _, tc := range []struct{ name, src, anchor string }{
		{"a top-level type",
			decl(`import "github.com/example/nope/nope"`,
				`func Use(v nope.Value, n int) nope.Value { if n == 0 { return v }; return v }`),
			"return v"},
		{"a component type",
			decl(`import "github.com/example/nope/nope"`,
				`func Use(v []nope.Value, n int) []nope.Value { if n == 0 { return v }; return v }`),
			"return v"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if !hasLimitation(report, "imports were not loaded") {
				t.Errorf("the report does not state the import limitation: %v", report.Limitations)
			}
			if got := describeBound(wantResult(t, report, tc.src, analysis.TargetStatement, tc.anchor)); got != boundUnknown {
				t.Errorf("the statement reports %s, want unknown", got)
			}
		})
	}
}

// The proof rests on the types the checker recovered, and a redeclared name still
// leaves one usable, so a return beside a type name a checker diagnostic reached
// keeps its statement unknown while a sound declaration keeps its bound.
func TestVariableReturnRejectsBrokenTypeNames(t *testing.T) {
	src := decl(
		"type Broken []byte",
		"type Broken int",
		`func Use(out Broken, n int) Broken { if n == 0 { return out }; return out }`,
		`func Sound(kept []byte, n int) []byte { if n == 0 { return kept }; return kept }`,
	)
	report, _ := analyzeSource(t, src)
	if !report.IllTyped || len(report.TypeErrors) == 0 {
		t.Fatalf("the fixture should be ill typed, but is not: %v", report.TypeErrors)
	}
	if got := describeBound(wantResult(t, report, src, analysis.TargetStatement, "return out")); got != boundUnknown {
		t.Errorf("the broken name return reports %s, want unknown", got)
	}
	if got := describeBound(wantResult(t, report, src, analysis.TargetStatement, "return kept")); got != establishedBound {
		t.Errorf("the sound name return reports %s, want %s", got, establishedBound)
	}
}

// A transparent alias of a sound type keeps that type's identity, so a file that
// spells the result through an alias of its own earns the bound once the package
// selection resolves the alias. Alone, the same file cannot resolve the name.
func TestVariableReturnSiblingAlias(t *testing.T) {
	use := packageInput("use.go", `
func Render(out []byte, n int) Text {
	if n == 0 {
		return out
	}
	return out
}
`)
	src := string(use.Data)
	isolated, err := analysis.Analyze(syntax.Discover([]source.Snapshot{use})[0])
	if err != nil {
		t.Fatal(err)
	}
	wantAt(t, isolated, src, analysis.TargetStatement, "return out", boundUnknown)

	files, set := syntax.DiscoverTogether([]source.Snapshot{
		packageInput("sib.go", "\ntype Text = []byte\n"), use,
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
	wantAt(t, reports[1], src, analysis.TargetStatement, "return out", establishedBound)
}

// The whole-body direct return rule already proves one return of an existing
// variable, and this extension changes nothing there: the statement keeps that
// rule's bound and its own reason.
func TestVariableReturnLeavesDirectProof(t *testing.T) {
	src := decl(`func Done(v []byte) []byte { return v }`)
	report, _ := analyzeSource(t, src)
	if got := describeBound(declarationOf(t, report, "Done")); got != establishedBound {
		t.Errorf("Done reports %s, want %s", got, establishedBound)
	}
	stmt := wantResult(t, report, src, analysis.TargetStatement, "return v")
	if got := describeBound(stmt); got != establishedBound {
		t.Fatalf("the return reports %s, want %s\n  reason: %s", got, establishedBound, stmt.Reason)
	}
	if !strings.Contains(stmt.Reason, "return of an existing reference or descriptor") {
		t.Errorf("the direct return rule no longer states its own reason: %s", stmt.Reason)
	}
}
