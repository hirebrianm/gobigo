package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// zeroStructType is the struct shape the ordinary case uses: one string, one
// slice and one pointer field, the shape a proof record of this tool carries.
const zeroStructType = `type Row struct {
	Name string
	Tags []string
	Next *Row
}`

// unbounded is the closing statement of every fixture here. No rule bounds a
// call to panic, so the declaration that holds it stays unknown and the return
// under test is the only bound the fixture earns.
const unbounded = `	panic("unsupported")`

// TestZeroStructBoolReturnStatement covers the ordinary shape: one arm of a
// declaration no rule bounds returns one empty struct literal and the predeclared
// false to the two unnamed results of the innermost function. The statement earns
// a conditional Θ(1) of its own and carries the two shadow assumptions, while the
// declaration and the branch that holds it stay unknown.
func TestZeroStructBoolReturnStatement(t *testing.T) {
	src := decl(zeroStructType,
		`func Build(n int) (Row, bool) {
	if n == 0 {
		return Row{}, false
	}
`+unbounded+`
}`)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	if got := describeBound(declarationOf(t, report, "Build")); got != boundUnknown {
		t.Errorf("Build reports %s, want %s", got, boundUnknown)
	}
	if got := describeBound(wantResult(t, report, src, analysis.TargetStatement, "if n == 0 {")); got != boundUnknown {
		t.Errorf("the branch statement reports %s, want unknown", got)
	}
	stmt := wantResult(t, report, src, analysis.TargetStatement, "return Row{}, false")
	if got := describeBound(stmt); got != conditionalBound {
		t.Fatalf("the empty struct return reports %s, want %s\n  reason: %s", got, conditionalBound, stmt.Reason)
	}
	assumptions := strings.Join(stmt.Time.Assumptions, " ")
	if !strings.Contains(assumptions, "predeclared false") ||
		!strings.Contains(assumptions, "predeclared type bool") {
		t.Errorf("assumptions = %q, want the false and bool shadow assumptions", stmt.Time.Assumptions)
	}
	if stmt.Space != nil || carriesAForeignFact(stmt) {
		t.Errorf("carried storage or foreign facts: %+v", stmt)
	}
	text := stmt.Reason + " " + strings.Join(stmt.Time.Evidence, " ")
	if !strings.Contains(text, "fixed-size") {
		t.Errorf("the proof does not name the fixed-size words: %s", text)
	}
	// The proof is time-only: it zeroes one fixed type and copies one boolean, and
	// makes no allocation claim, in either direction.
	if strings.Contains(strings.ToLower(text), "allocat") {
		t.Errorf("the time-only proof carries an allocation claim: %s", text)
	}
}

// The innermost enclosing function is what the two results are checked against:
// a free function, a method and a closure each judge their own return, and a
// populated literal, a named result, a second result that is not the predeclared
// bool, an alias, a defined bool, a shadowed false and a local type all keep the
// statement unknown.
func TestZeroStructBoolReturnShapes(t *testing.T) {
	for _, tc := range []struct{ name, src, anchor, want string }{
		{"a recursive pointer field", decl(
			"type Node struct{ Next *Node }",
			`func Build(n int) (Node, bool) {
	if n == 0 {
		return Node{}, false
	}
`+unbounded+`
}`), "return Node{}, false", conditionalBound},
		{"an empty struct", decl(
			"type Mark struct{}",
			`func Build(n int) (Mark, bool) {
	if n == 0 {
		return Mark{}, false
	}
`+unbounded+`
}`), "return Mark{}, false", conditionalBound},
		{"a method", decl(zeroStructType,
			`func (r *Row) Build(n int) (Row, bool) {
	if n == 0 {
		return Row{}, false
	}
`+unbounded+`
}`), "return Row{}, false", conditionalBound},
		{"a closure", decl(zeroStructType,
			`func Wrap(n int) {
	inner := func() (Row, bool) {
		if n == 0 {
			return Row{}, false
		}
		panic("unsupported")
	}
	_ = inner
}`), "return Row{}, false", conditionalBound},
		{"a populated literal", decl(zeroStructType,
			`func Build(n int) (Row, bool) {
	if n == 0 {
		return Row{Name: "x"}, false
	}
`+unbounded+`
}`), "return Row{Name:", boundUnknown},
		{"a called element", decl("type One struct{ Value string }",
			`func Build(n int) (One, bool) {
	if n == 0 {
		return One{Label()}, false
	}
`+unbounded+`
}`,
			`func Label() string { return "" }`), "return One{Label()}", boundUnknown},
		{"a named result", decl(zeroStructType,
			`func Build(n int) (kept Row, ok bool) {
	if n == 0 {
		return Row{}, false
	}
`+unbounded+`
}`), "return Row{}, false", boundUnknown},
		{"a second result that is not bool", decl(zeroStructType,
			`func Build(n int) (Row, error) {
	if n == 0 {
		return Row{}, nil
	}
`+unbounded+`
}`), "return Row{}, nil", boundUnknown},
		{"a defined bool result", decl(zeroStructType, "type Flag bool",
			`func Build(n int) (Row, Flag) {
	if n == 0 {
		return Row{}, false
	}
`+unbounded+`
}`), "return Row{}, false", boundUnknown},
		{"an aliased result", decl(zeroStructType, "type Alias = Row",
			`func Build(n int) (Alias, bool) {
	if n == 0 {
		return Row{}, false
	}
`+unbounded+`
}`), "return Row{}, false", boundUnknown},
		{"a shadowed false", decl(zeroStructType,
			`func Build(n int) (Row, bool) {
	false := true
	_ = false
	if n == 0 {
		return Row{}, false
	}
`+unbounded+`
}`), "return Row{}, false", boundUnknown},
		{"an inner closure", decl(zeroStructType,
			`func Build(n int) (Row, bool) {
	inner := func() (Row, int) { return Row{}, 0 }
	_ = inner
	if n == 0 {
		return Row{}, false
	}
`+unbounded+`
}`), "return Row{}, 0", boundUnknown},
		{"a local type", decl(
			`func Wrap(n int) int {
	type Local struct{ Value string }
	inner := func() (Local, bool) { return Local{}, false }
	_ = inner
	return n
}`), "return Local{}, false", boundUnknown},
		{"a local type in a generic function", decl(
			`func Wrap[T any](n int) T {
	type Local struct{ Value string }
	inner := func() (Local, bool) { return Local{}, false }
	_ = inner
	var zero T
	return zero
}`), "return Local{}, false", boundUnknown},
		// The literal's own type decides the shape, so a literal spelled through an
		// alias denotes the alias and never reaches the plain defined struct.
		{"an aliased literal", decl(zeroStructType, "type Alias = Row",
			`func Build(n int) (Row, bool) {
	if n == 0 {
		return Alias{}, false
	}
`+unbounded+`
}`), "return Alias{}, false", boundUnknown},
		// The bool result must be the predeclared bool by object, so an alias and a
		// parenthesized spelling — which still carry the bool type — both fail.
		{"an aliased bool result", decl(zeroStructType, "type Bool = bool",
			`func Build(n int) (Row, Bool) {
	if n == 0 {
		return Row{}, false
	}
`+unbounded+`
}`), "return Row{}, false", boundUnknown},
		{"a parenthesized bool result", decl(zeroStructType,
			`func Build(n int) (Row, (bool)) {
	if n == 0 {
		return Row{}, false
	}
`+unbounded+`
}`), "return Row{}, false", boundUnknown},
		{"a parenthesized false", decl(zeroStructType,
			`func Build(n int) (Row, bool) {
	if n == 0 {
		return Row{}, (false)
	}
`+unbounded+`
}`), "return Row{}, (false)", boundUnknown},
		// A nested by-value struct is read into its own fields, and a pointer field
		// stops at its fixed address, so this shape earns the bound.
		{"a nested by-value struct", decl(
			"type Inner struct{ Value string }",
			"type Outer struct {\n\tIn   Inner\n\tTags []string\n\tNext *Outer\n}",
			`func Build(n int) (Outer, bool) {
	if n == 0 {
		return Outer{}, false
	}
`+unbounded+`
}`), "return Outer{}, false", conditionalBound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			if got := describeBound(wantResult(t, report, tc.src, analysis.TargetStatement, tc.anchor)); got != tc.want {
				t.Errorf("the return reports %s, want %s", got, tc.want)
			}
		})
	}
}

// The proof rests on declarations the checker accepted, so a faulty struct spec
// keeps its statement unknown while a sound declaration beside it keeps its bound,
// and so does a declaration the checker derives from that faulty name.
func TestZeroStructBoolReturnRejectsBrokenTypes(t *testing.T) {
	for _, tc := range []struct {
		name, src, broken, sound string
	}{
		{"a faulty struct spec", decl(
			"type Row struct {\n\tValue string\n\tValue int\n}",
			"type Sound struct{ Value string }",
			`func Build(n int) (Row, bool) {
	if n == 0 {
		return Row{}, false
	}
`+unbounded+`
}`,
			`func Keep(n int) (Sound, bool) {
	if n == 0 {
		return Sound{}, false
	}
`+unbounded+`
}`), "return Row{}, false", "return Sound{}, false"},
		{"a declaration derived from a faulty name", decl(
			"type Row struct {\n\tValue Missing\n}",
			"type Derived Row",
			`func Build(n int) (Derived, bool) {
	if n == 0 {
		return Derived{}, false
	}
`+unbounded+`
}`,
			`func Keep(n int) (Derived, bool) {
	if n == 0 {
		return Derived{}, false
	}
`+unbounded+`
}`), "return Derived{}, false", ""},
		// A sound declaration whose field names a faulty type depends on it: the
		// field walk reads that name and refuses the bound, while a struct beside it
		// that names nothing faulty keeps its own.
		{"a field naming a faulty type", decl(
			"type Inner struct {\n\tValue Missing\n}",
			"type Outer struct{ In Inner }",
			"type Sound struct{ Value string }",
			`func Build(n int) (Outer, bool) {
	if n == 0 {
		return Outer{}, false
	}
`+unbounded+`
}`,
			`func Keep(n int) (Sound, bool) {
	if n == 0 {
		return Sound{}, false
	}
`+unbounded+`
}`), "return Outer{}, false", "return Sound{}, false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if !report.IllTyped || len(report.TypeErrors) == 0 {
				t.Fatalf("the fixture should be ill typed, but is not: %v", report.TypeErrors)
			}
			if got := describeBound(wantResult(t, report, tc.src, analysis.TargetStatement, tc.broken)); got != boundUnknown {
				t.Errorf("the broken return reports %s, want unknown", got)
			}
			if tc.sound == "" {
				return
			}
			if got := describeBound(wantResult(t, report, tc.src, analysis.TargetStatement, tc.sound)); got != conditionalBound {
				t.Errorf("the sound return reports %s, want %s", got, conditionalBound)
			}
		})
	}
}

// A type this file cannot resolve leaves the literal with no established type, so
// the statement stays unknown even though the declaration is right there.
func TestZeroStructBoolReturnUnresolvedType(t *testing.T) {
	src := decl(
		`import "github.com/example/nope/nope"`,
		`func Build(n int) (nope.Value, bool) {
	if n == 0 {
		return nope.Value{}, false
	}
`+unbounded+`
}`)
	report, _ := analyzeSource(t, src)
	if !hasLimitation(report, "imports were not loaded") {
		t.Errorf("the report does not state the import limitation: %v", report.Limitations)
	}
	if got := describeBound(wantResult(t, report, src, analysis.TargetStatement, "return nope.Value{}, false")); got != boundUnknown {
		t.Errorf("the statement reports %s, want unknown", got)
	}
}

// TestZeroStructBoolReturnInvalidField covers the false positive the correction
// removes. An unloaded import leaves a field the invalid type, and the checker
// reports nothing inside the struct spec, so the broken indexes hold no mark and
// the recovered fields alone cannot show the spec was sound. The field walk reads
// the fields the zero value writes and refuses the bound, while a sound sibling
// beside it and a nested by-value struct whose own fields are sound keep theirs.
func TestZeroStructBoolReturnInvalidField(t *testing.T) {
	src := decl(
		`import "io"`,
		"type Row struct{ R io.Reader }",
		"type Inner struct{ R io.Reader }",
		"type Outer struct{ In Inner }",
		"type Sound struct{ V int }",
		`func Build(n int) (Row, bool) {
	if n == 0 {
		return Row{}, false
	}
`+unbounded+`
}`,
		`func Nest(n int) (Outer, bool) {
	if n == 0 {
		return Outer{}, false
	}
`+unbounded+`
}`,
		`func Keep(n int) (Sound, bool) {
	if n == 0 {
		return Sound{}, false
	}
`+unbounded+`
}`)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("an unloaded import alone is not a type error: %v", report.TypeErrors)
	}
	if !hasLimitation(report, "imports were not loaded") {
		t.Errorf("the report does not state the import limitation: %v", report.Limitations)
	}
	// Row holds the invalid field directly and Outer reaches it through the nested
	// by-value Inner, so both stay unknown.
	for _, anchor := range []string{"return Row{}, false", "return Outer{}, false"} {
		if got := describeBound(wantResult(t, report, src, analysis.TargetStatement, anchor)); got != boundUnknown {
			t.Errorf("%s reports %s, want unknown", anchor, got)
		}
	}
	if got := describeBound(wantResult(t, report, src, analysis.TargetStatement, "return Sound{}, false")); got != conditionalBound {
		t.Errorf("the sound sibling reports %s, want %s", got, conditionalBound)
	}
}

// TestZeroStructBoolReturnNestedRecord preserves the shape the rule exists for:
// the analysis's own classification record, with named nested struct fields, a
// slice and a pointer. The zero value writes each nested struct's fields inline,
// so the walk reads them, and a repeated nested type is entered once.
func TestZeroStructBoolReturnNestedRecord(t *testing.T) {
	src := decl(
		"type Dimension struct{ Name, Symbol, Definition string }",
		"type Kind int",
		`type Bound struct {
	Kind           Kind
	Expression     string
	Dimension      Dimension
	InnerDimension Dimension
	Evidence       []string
}`,
		`type classification struct {
	bound       Bound
	reason      string
	assumptions []string
	space       *Bound
}`,
		`func Classify(n int) (classification, bool) {
	if n == 0 {
		return classification{}, false
	}
`+unbounded+`
}`)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	if got := describeBound(declarationOf(t, report, "Classify")); got != boundUnknown {
		t.Errorf("Classify reports %s, want %s", got, boundUnknown)
	}
	stmt := wantResult(t, report, src, analysis.TargetStatement, "return classification{}, false")
	if got := describeBound(stmt); got != conditionalBound {
		t.Fatalf("the nested record return reports %s, want %s\n  reason: %s", got, conditionalBound, stmt.Reason)
	}
}

// A declaration in another file of the same package can bind the name false,
// which this analysis cannot read on its own. Read alone the return is
// conditional on that shadow; beside a sibling that binds the name the checker
// resolves it to the sibling's declaration and the statement earns no bound.
func TestPackageZeroStructBoolReturnScope(t *testing.T) {
	use := packageInput("use.go", `
type Row struct{ Name string }

func Build(n int) (Row, bool) {
	if n == 0 {
		return Row{}, false
	}
	panic("unsupported")
}
`)
	src := string(use.Data)
	isolated, err := analysis.Analyze(syntax.Discover([]source.Snapshot{use})[0])
	if err != nil {
		t.Fatal(err)
	}
	wantAt(t, isolated, src, analysis.TargetStatement, "return Row{}, false", conditionalBound)
	wantAt(t, isolated, src, analysis.TargetFunction, "func Build", boundUnknown)

	files, set := syntax.DiscoverTogether([]source.Snapshot{
		packageInput("sib.go", "\nvar false = true\n"), use,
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
	wantAt(t, reports[1], src, analysis.TargetStatement, "return Row{}, false", boundUnknown)
	wantAt(t, reports[1], src, analysis.TargetFunction, "func Build", boundUnknown)
}

// The whole-body fixed list rule already proves one return of a fixed list of
// fixed-size values, and this extension changes nothing there: the declaration
// and its sole return keep that rule's bound and its own reason.
func TestZeroStructBoolReturnLeavesDirectProof(t *testing.T) {
	src := decl(zeroStructType, `func Build() (Row, bool) { return Row{}, false }`)
	report, _ := analyzeSource(t, src)
	if got := describeBound(declarationOf(t, report, "Build")); got != establishedBound {
		t.Errorf("Build reports %s, want %s", got, establishedBound)
	}
	stmt := wantResult(t, report, src, analysis.TargetStatement, "return Row{}, false")
	if got := describeBound(stmt); got != establishedBound {
		t.Fatalf("the return reports %s, want %s\n  reason: %s", got, establishedBound, stmt.Reason)
	}
	if !strings.Contains(stmt.Reason, "return of a fixed list of fixed-size values") {
		t.Errorf("the fixed list rule no longer states its own reason: %s", stmt.Reason)
	}
}
