package analysis_test

import (
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// constructorBrokenNames is one package holding every way a name the checker
// rejected reaches a constructor. Bad and Alias are each declared twice, Thru
// derives from Bad and a field of Fail or Ptr names a broken type without
// marking that struct broken, so the recovered types alone would establish a
// bound the source cannot support. Valid, Other and Good read sound types only
// and keep the bounds the constructors carry. The three sound constructors
// spell distinct literal values and Wrap names its parameter apart from
// Guard's, so each anchored check below resolves to exactly one construct.
const constructorBrokenNames = `package sample

type Bad = string
type Bad = int

type Thru = Bad

type Text struct {
	x string
	i int
}

type Fail struct {
	x Bad
	i int
}

type Data struct {
	x []byte
	i int
}

type Alias = Text
type Alias = int

func Valid(v string) *Text { return &Text{v, 1} }
func Param(v Bad) *Text { return &Text{v, 0} }
func Param2(v Thru) *Text { return &Text{v, 0} }
func Field(v string) *Fail { return &Fail{v, 0} }
func Lit(v string) *Text { return &Alias{v, 0} }
func Result(v string) *Alias { return &Text{v, 0} }
func Other(v []byte) *Data { return &Data{v, 0} }
func Zero() Fail { return Fail{} }
func ZeroP() *Fail { return &Fail{} }
func ByVal(v Bad) Text { return Text{v, 0} }
func Keyed(v Bad) *Text { return &Text{x: v} }
func Good(v string) Text { return Text{v, 2} }
func Guard(v *Bad) *Fail { if v == nil { return nil }; return &Fail{} }

type Ptr struct {
	s *Bad
}

func Wrap(p *Bad) *Ptr { if p == nil { return nil }; return &Ptr{p} }
`

// TestStructConstructorRejectsBrokenNames holds the line the constructors must
// not cross. go/types keeps a usable type for a name a diagnostic rejected, so
// an identity test alone cannot tell two recoveries of one faulty declaration
// apart: a parameter, a result, a literal or one field of the constructed
// struct may each read such a name. Every constructor that does keeps its
// declaration and its return unknown, and no return passes a cost the
// constructor no longer claims. The three sound constructors keep their bounds.
func TestStructConstructorRejectsBrokenNames(t *testing.T) {
	report, _ := analyzeSource(t, constructorBrokenNames)
	if !report.IllTyped {
		t.Fatalf("the fixture must be ill typed: %v\n  source: %s", report.TypeErrors, constructorBrokenNames)
	}
	// The ten constructors that read a rejected name, and Guard, whose empty
	// literal already left the constructor rule before this fix.
	for _, function := range []string{"Param", "Param2", "Field", "Lit", "Result", "Zero", "ZeroP",
		"ByVal", "Keyed", "Guard", "Wrap"} {
		wantUnknownDecl(t, report, function)
	}
	for _, tc := range []struct {
		name, bound string
		assumptions int
	}{
		{"Valid", conditionalBound, 1},
		{"Other", conditionalBound, 1},
		{"Good", establishedBound, 0},
	} {
		checkGuardResult(t, report, tc.name, tc.bound, tc.assumptions)
	}
	// The refusal costs no bound the three sound constructors do not carry and
	// promotes no refused return: the package supports exactly the eight
	// results the fixture spells — the three declarations, the return
	// statement of each and the two nil comparisons, which are the guard
	// classifier's own. Valid and Other are the paired positional descriptor
	// constructors, so their declarations state the storage record exactly;
	// every other result, their returns included, claims no storage measure.
	var supported int
	for _, result := range report.Results {
		if result.Supported() {
			supported++
		}
		if result.Kind == analysis.TargetFunction && (result.Name == "Valid" || result.Name == "Other") {
			wantDescriptorConstructorSpace(t, result, result.Name)
		} else if result.Space != nil {
			t.Errorf("%q carries a space measure: %+v", result.Name, result.Space)
		}
	}
	if supported != 8 {
		t.Errorf("the package supports %d results, want the eight the fixture spells", supported)
	}
	for _, tc := range []struct {
		kind   analysis.TargetKind
		anchor string
		bound  string
	}{
		{analysis.TargetStatement, "return &Text{v, 1}", conditionalBound},
		{analysis.TargetStatement, "return &Data{v, 0}", conditionalBound},
		{analysis.TargetStatement, "return Text{v, 2}", establishedBound},
		{analysis.TargetExpression, "v == nil", conditionalBound},
		{analysis.TargetExpression, "p == nil", conditionalBound},
	} {
		wantAt(t, report, constructorBrokenNames, tc.kind, tc.anchor, tc.bound)
	}
}

// TestStructConstructorBrokenNamesAcrossFiles covers the same refusal in a
// package selection: the two declarations of one alias sit in different files
// and a constructor in a third reads that alias through a field. The recovered
// object is the checker's, not the file's, so the constructor file owns no
// diagnostic and still refuses, while a constructor over an untouched field
// beside it keeps its proof.
func TestStructConstructorBrokenNamesAcrossFiles(t *testing.T) {
	const declared = "type Text = string\ntype Cell struct{ s Text; n int }\n" +
		"type Plain struct{ s string; n int }"
	const conflict = "type Text = int"
	const used = "func Build(v string) *Cell { return &Cell{v, 0} }\n" +
		"func PlainBuild(v string) *Plain { return &Plain{v, 0} }"
	snapshot := packageInput("c.go", used)
	files, set := syntax.DiscoverTogether([]source.Snapshot{
		packageInput("a.go", declared),
		packageInput("b.go", conflict),
		snapshot,
	})
	byPath := map[string]analysis.Report{}
	for _, report := range packageReports(t, files, set) {
		byPath[report.Path] = report
	}
	using := byPath["/fixtures/c.go"]
	if using.IllTyped {
		t.Errorf("the file that only reads the alias owns a diagnostic: %v", using.TypeErrors)
	}
	wantUnknownDecl(t, using, "Build")
	wantNoCarriedFacts(t, wantAt(t, using, string(snapshot.Data), analysis.TargetStatement,
		"return &Cell{v, 0}", boundUnknown))
	checkGuardResult(t, using, "PlainBuild", conditionalBound, 1)
	// PlainBuild is the paired positional descriptor constructor over a sound
	// struct, so its declaration states the storage record and its return
	// states none.
	wantDescriptorConstructorSpace(t, declarationOf(t, using, "PlainBuild"), "PlainBuild")
	if stmt := wantAt(t, using, string(snapshot.Data), analysis.TargetStatement,
		"return &Plain{v, 0}", conditionalBound); stmt.Space != nil {
		t.Errorf("PlainBuild's return carries a storage record: %+v", stmt.Space)
	}
}

// TestStructConstructorValidAliases covers the true aliases a constructor may
// read. An alias is the same type, so a clean package spells one for the
// parameter, for the literal, for the result or for the empty literal and
// keeps the bound: the refusal is about a name the checker rejected, never
// about the spelling. The two pointer constructors are also the paired
// positional descriptor constructor, so their declarations state the storage
// record over their aliased spellings.
func TestStructConstructorValidAliases(t *testing.T) {
	src := decl(
		"type Text struct{ s string; i int }",
		"type Alias = Text",
		"type Words = string",
		"func ByParam(v Words) *Text { return &Text{v, 0} }",
		"func ByLiteral(v string) *Text { return &Alias{v, 0} }",
		"func ByResult(v string) Alias { return Text{v, 0} }",
		"func ZeroValue() Alias { return Alias{} }")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the fixture must be well typed: %v\n  source: %s", report.TypeErrors, src)
	}
	for _, function := range []string{"ByParam", "ByLiteral"} {
		wantDescriptorConstructorSpace(t,
			checkGuardResult(t, report, function, conditionalBound, 1), function)
	}
	for _, function := range []string{"ByResult", "ZeroValue"} {
		checkGuardResult(t, report, function, establishedBound, 0)
	}
}
