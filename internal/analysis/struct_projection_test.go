package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// projectionHeader holds the goal's types: a wide input whose descriptor fields
// travel by value with the parameter, and a narrow label the literals build.
// Every field of every type is a fixed-size scalar or descriptor, so all of
// them are within the rule whether the literal names the field or omits it.
const projectionHeader = `type Input struct {
	Enabled  bool
	Name     string
	Cache    []byte
	Revision *int
}
type Label struct {
	Name    string
	Enabled bool
}
`

// TestStructProjectionEstablished pins the by-value result rule on the goal's
// own shapes and the variants beside them: one keyed struct literal returned by
// value, proved established with no assumption, no storage record and no
// foreign fact. Every fixture is well typed on its own, so each proof is the
// rule's, and the proof lands on the declaration and its sole return only.
func TestStructProjectionEstablished(t *testing.T) {
	evidence := []string{"no other work", "explicit key", "zero value",
		"fixed number of copies", "traverses none", "by value", "one direct field",
		"fixed-size struct value"}
	forbidden := []string{"allocat", "heap", "escap", "safety", "budget", "storage", "measure"}
	for _, tc := range []struct{ name, src string }{
		{"Project", decl(projectionHeader, "func Project(in Input) Label { return Label{Name: in.Name, Enabled: in.Enabled} }")},
		{"New", decl(projectionHeader, "func New(name string) Label { return Label{Name: name, Enabled: true} }")},
		{"Paired", decl(projectionHeader, "func Paired(name string, on bool) Label { return Label{Name: name, Enabled: on} }")},
		{"Off", decl(projectionHeader, "func Off() Label { return Label{Enabled: false} }")},
		{"Relabeled", decl(projectionHeader, "func Relabeled(in Label) Label { return Label{Name: in.Name, Enabled: in.Enabled} }")},
		{"Tagged", decl(projectionHeader, "type Tag = Label", "func Tagged(name string) Tag { return Label{Name: name} }")},
		{"Renamed", decl(projectionHeader, "type Wide = Input", "func Renamed(in Wide) Label { return Label{Name: in.Name} }")},
		{"Wrapped", decl(projectionHeader, "type Memo struct{ Name string; Tags []string }", "func Wrapped(name string, tags []string) Memo { return Memo{Name: name, Tags: tags} }")},
		{"Bare", decl(projectionHeader, "type Memo struct{ Name string; Tags []string }", "func Bare(name string) Memo { return Memo{Name: name} }")},
		{"Copied", decl(projectionHeader, "type Slot struct{ Revision *int }", "func Copied(in Input) Slot { return Slot{Revision: in.Revision} }")},
		{"Mapped", decl(projectionHeader, "type Board struct{ Grid map[string]int }", "func Mapped(grid map[string]int) Board { return Board{Grid: grid} }")},
		{"Packed", decl(projectionHeader, "type Payload struct{ Data any }", "func Packed(v any) Payload { return Payload{Data: v} }")},
		{"Keyed", decl(projectionHeader, "type Text struct{ Source string; Offset int64; Previous int }", "func Keyed(s string) Text { return Text{Source:s, Previous:-1} }")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			fn := declarationOf(t, report, tc.name)
			if got := describeBound(fn); got != establishedBound {
				t.Fatalf("bound = %s, want %s\n  reason: %s", got, establishedBound, fn.Reason)
			}
			if fn.Time.Certainty != analysis.CertaintyEstablished || len(fn.Time.Assumptions) != 0 ||
				fn.Space != nil || carriesAForeignFact(fn) || len(fn.Time.Evidence) == 0 {
				t.Errorf("certainty, assumptions, storage or evidence wrong: %+v", fn)
			}
			joined := strings.Join(fn.Time.Evidence, " ")
			for _, part := range evidence {
				if !strings.Contains(joined, part) {
					t.Errorf("evidence lacks %q: %s", part, joined)
				}
			}
			for _, word := range forbidden {
				if strings.Contains(joined+fn.Reason, word) {
					t.Errorf("proof claims %q: %s %s", word, fn.Reason, joined)
				}
			}
			statement := wantResult(t, report, tc.src, analysis.TargetStatement, "return ")
			if got := describeBound(statement); got != establishedBound {
				t.Errorf("return bound = %s, want %s\n  reason: %s", got, establishedBound, statement.Reason)
			}
			if len(statement.Time.Evidence) == 0 || carriesAForeignFact(statement) {
				t.Errorf("the return carries %+v", statement)
			}
			supported := 0
			for _, result := range report.Results {
				if result.Supported() {
					supported++
				}
			}
			if supported != 2 {
				t.Errorf("%d supported results, want the declaration and its return:\n%s", supported, dumpResults(report))
			}
		})
	}
}

// TestStructProjectionPositional covers the positional literals the shared
// walker admits for the by-value rule: one is the former refusal fixture,
// supplying both fields of Label in declaration order, and the other supplies
// one field a signed integer literal. Each fixture is well typed on its own,
// and each proof lands on the declaration and its return as established with
// no assumption, with evidence that says positional and declaration order and
// claims neither an explicit key nor a zero value.
func TestStructProjectionPositional(t *testing.T) {
	for _, tc := range []struct{ name, src, anchor string }{
		{"Unkeyed", decl(projectionHeader, "func Unkeyed(name string) Label { return Label{name, true} }"), "return Label{"},
		{"Negated", decl(projectionHeader, "type Counter struct{ N int }", "func Negated() Counter { return Counter{-1} }"), "return Counter{"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			fn := declarationOf(t, report, tc.name)
			ret := wantResult(t, report, tc.src, analysis.TargetStatement, tc.anchor)
			for _, result := range []analysis.Result{fn, ret} {
				if got := describeBound(result); got != establishedBound {
					t.Fatalf("bound = %s, want %s\n  reason: %s", got, establishedBound, result.Reason)
				}
				if result.Time.Certainty != analysis.CertaintyEstablished || len(result.Time.Assumptions) != 0 ||
					result.Space != nil || carriesAForeignFact(result) || len(result.Time.Evidence) == 0 {
					t.Errorf("certainty, assumptions, storage or evidence wrong: %+v", result)
				}
				joined := strings.Join(result.Time.Evidence, " ")
				for _, part := range []string{"positional", "no other work", "by value", "one direct field",
					"declaration order", "fixed number of copies", "traverses none", "fixed-size struct value"} {
					if !strings.Contains(joined, part) {
						t.Errorf("evidence lacks %q: %s", part, joined)
					}
				}
				for _, forbidden := range []string{"explicit key", "zero value", "omitted",
					"allocat", "heap", "escap", "safety", "budget", "storage", "measure"} {
					if strings.Contains(joined+result.Reason, forbidden) {
						t.Errorf("proof claims %q: %s %s", forbidden, result.Reason, joined)
					}
				}
			}
			if !strings.Contains(fn.Reason, "positional struct literal") {
				t.Errorf("declaration reason %q does not name the positional shape", fn.Reason)
			}
			if !strings.Contains(ret.Reason, "positional") || !strings.Contains(ret.Reason, "fixed-size value") {
				t.Errorf("return reason %q does not name the positional shape and its fixed-size value", ret.Reason)
			}
			supported := 0
			for _, result := range report.Results {
				if result.Supported() {
					supported++
				}
			}
			if supported != 2 {
				t.Errorf("%d supported results, want the declaration and its return:\n%s", supported, dumpResults(report))
			}
		})
	}
}

// emptySliceHeader holds the types the empty-slice fixtures build. Every field
// is a fixed-width scalar or a fixed-size descriptor, so each struct is within
// the rule, and Strings is a true alias of the slice the literals spell.
const emptySliceHeader = `type Strings = []string
type Memo struct {
	Name   string
	Tags   []string
	Cache  []byte
	Rows   [][]byte
}
type Tagged struct {
	Name string
	Tags Strings
}
type Pair struct {
	Labels []string
	Keys   []int
}
type Bound struct {
	Kind     string
	Sizes    []int
	Notes    []string
	Evidence []string
}
`

// TestStructProjectionEmptySlices covers the explicit empty slice literals the
// by-value rule admits, keyed and positional alike, beside parameter and
// descriptor copies and through a true alias on either side. Each fixture is
// well typed on its own and earns the established bound with no assumption and
// no storage record. Only the declaration and its return earn a bound.
func TestStructProjectionEmptySlices(t *testing.T) {
	for _, tc := range []struct{ name, src, anchor string }{
		{"One", decl(emptySliceHeader,
			"func One(name string) Memo { return Memo{Name: name, Tags: []string{}} }"), "return Memo{"},
		{"Both", decl(emptySliceHeader,
			"func Both() Pair { return Pair{Labels: []string{}, Keys: []int{}} }"), "return Pair{"},
		{"Sized", decl(emptySliceHeader,
			`func Sized() Bound { return Bound{Kind: "unknown", Sizes: []int{}, Notes: []string{}, Evidence: []string{}} }`),
			"return Bound{"},
		{"Nested", decl(emptySliceHeader,
			"func Nested() Memo { return Memo{Rows: [][]byte{}} }"), "return Memo{"},
		{"AliasedField", decl(emptySliceHeader,
			"func AliasedField(name string) Tagged { return Tagged{Name: name, Tags: []string{}} }"), "return Tagged{"},
		{"AliasedLiteral", decl("type Strings = []string", "type Holder struct{ Tags []string }",
			"func AliasedLiteral() Holder { return Holder{Tags: Strings{}} }"), "return Holder{"},
		{"AliasedResult", decl(emptySliceHeader, "type Report = Memo",
			"func AliasedResult(name string) Report { return Memo{Name: name, Tags: []string{}} }"), "return Memo{"},
		{"Positional", decl(emptySliceHeader,
			"func Positional() Pair { return Pair{[]string{}, []int{}} }"), "return Pair{"},
		{"Descriptor", decl(emptySliceHeader,
			"func Descriptor(in Memo) Memo { return Memo{Name: in.Name, Tags: []string{}, Cache: in.Cache} }"), "return Memo{"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			fn := declarationOf(t, report, tc.name)
			ret := wantResult(t, report, tc.src, analysis.TargetStatement, tc.anchor)
			for _, result := range []analysis.Result{fn, ret} {
				if got := describeBound(result); got != establishedBound {
					t.Fatalf("bound = %s, want %s\n  reason: %s", got, establishedBound, result.Reason)
				}
				if result.Time.Certainty != analysis.CertaintyEstablished || len(result.Time.Assumptions) != 0 ||
					result.Space != nil || carriesAForeignFact(result) || len(result.Time.Evidence) == 0 {
					t.Errorf("certainty, assumptions, storage or evidence wrong: %+v", result)
				}
				joined := strings.Join(result.Time.Evidence, " ")
				for _, part := range []string{"no other work", "by value", "one direct field",
					"fixed number of copies", "traverses none", "empty slice", "zero elements",
					"fixed-size descriptor", "independent of every input"} {
					if !strings.Contains(joined, part) {
						t.Errorf("evidence lacks %q: %s", part, joined)
					}
				}
				for _, word := range []string{"allocat", "heap", "escap", "safety", "budget", "storage",
					"measure", "successful"} {
					if strings.Contains(joined+result.Reason, word) {
						t.Errorf("proof claims %q: %s %s", word, result.Reason, joined)
					}
				}
			}
			supported := 0
			for _, result := range report.Results {
				if result.Supported() {
					supported++
				}
			}
			if supported != 2 {
				t.Errorf("%d supported results, want the declaration and its return:\n%s", supported, dumpResults(report))
			}
		})
	}
}

// TestStructProjectionEmptySlicesStayOutOfPlainProofs pins that the new clause
// belongs to the literals the rule admits: a projection with no empty slice
// keeps the evidence it already carried, so the extension changes no unrelated
// proof.
func TestStructProjectionEmptySlicesStayOutOfPlainProofs(t *testing.T) {
	src := decl(emptySliceHeader,
		"func Plain(name string, in Memo) Memo { return Memo{Name: name, Cache: in.Cache} }")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	for _, result := range []analysis.Result{
		declarationOf(t, report, "Plain"),
		wantResult(t, report, src, analysis.TargetStatement, "return Memo{"),
	} {
		if got := describeBound(result); got != establishedBound {
			t.Fatalf("bound = %s, want %s\n  reason: %s", got, establishedBound, result.Reason)
		}
		joined := strings.Join(result.Time.Evidence, " ")
		for _, claim := range []string{"empty slice", "zero elements", "fixed-size descriptor"} {
			if strings.Contains(joined, claim) {
				t.Errorf("a projection with no empty slice claims %q: %s", claim, joined)
			}
		}
	}
}

// TestStructProjectionEmptySlicesRejectFaultyTypeNames holds the line the
// extension must not cross. go/types keeps a usable type for a name a diagnostic
// rejected, so a field declared through a duplicate alias still compares equal to
// a literal that spells what that alias resolves to. The broken-name index reads
// the destination and the literal before either is unaliased, an instantiated
// alias owes its own type arguments that read, and a name the declaration spells
// anywhere — a rejected result alias above all — refuses the proof too. Every
// faulty fixture keeps its declaration and its return unknown; the sound
// controls at the end keep their bounds.
func TestStructProjectionEmptySlicesRejectFaultyTypeNames(t *testing.T) {
	for _, tc := range []struct{ name, src, anchor string }{
		{"FieldAlias", decl(
			"type Strings = []string",
			"type Strings = []int",
			"type Row struct{ Tags Strings }",
			"func FieldAlias() Row { return Row{Tags: []string{}} }"), "return Row{"},
		{"Reversed", decl(
			"type Strings = []int",
			"type Strings = []string",
			"type Row struct{ Tags Strings }",
			"func Reversed() Row { return Row{Tags: []string{}} }"), "return Row{"},
		{"LiteralAlias", decl(
			"type Strings = []string",
			"type Strings = []int",
			"type Row struct{ Tags []string }",
			"func LiteralAlias() Row { return Row{Tags: Strings{}} }"), "return Row{"},
		{"BothSides", decl(
			"type Strings = []string",
			"type Strings = []int",
			"type Row struct{ Tags Strings }",
			"func BothSides() Row { return Row{Tags: Strings{}} }"), "return Row{"},
		{"NestedAlias", decl(
			"type Strings = []string",
			"type Strings = []int",
			"type Row struct{ Tags [][]Strings }",
			"func NestedAlias() Row { return Row{Tags: [][][]string{}} }"), "return Row{"},
		{"DefinedName", decl(
			"type Strings = []string",
			"type Strings []string",
			"type Row struct{ Tags []Strings }",
			"func DefinedName() Row { return Row{Tags: []Strings{}} }"), "return Row{"},
		{"DuplicateField", decl(
			"type Item struct{ Name string; Name string }",
			"type Row struct{ Items []Item }",
			"func DuplicateField() Row { return Row{[]Item{}} }"), "return Row{"},
		// The rejected name reaches the proof only through the result: the
		// field and the literal both spell sound types.
		{"RejectedResult", decl(
			"type Row = Result",
			"type Row = int",
			"type Result struct{ Tags []string }",
			"func RejectedResult() Row { return Result{Tags: []string{}} }"), "return Result{"},
		// The rejected name survives only as a type argument, which
		// unaliasing an instantiated generic alias drops.
		{"AliasedArgument", decl(
			"type Item = string",
			"type Item = int",
			"type List[T any] = []string",
			"type Row struct{ Tags List[Item] }",
			"func AliasedArgument() Row { return Row{Tags: []string{}} }"), "return Row{"},
		{"AliasedArgumentLiteral", decl(
			"type Item = string",
			"type Item = int",
			"type List[T any] = []string",
			"type Row struct{ Tags []string }",
			"func AliasedArgumentLiteral() Row { return Row{Tags: List[Item]{}} }"), "return Row{"},
		{"DuplicatedArgumentAlias", decl(
			"type E = string",
			"type E = int",
			"type S[T any] = []string",
			"type R struct{ A S[[]E] }",
			"func DuplicatedArgumentAlias() R { return R{[]string{}} }"), "return R{"},
		{"UnresolvedArgumentType", decl(
			"type E = Missing",
			"type S[T any] = []string",
			"type R struct{ A S[[]E] }",
			"func UnresolvedArgumentType() R { return R{[]string{}} }"), "return R{"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if !report.IllTyped || len(report.TypeErrors) == 0 {
				t.Fatalf("the fixture should be ill typed, but is not: %v\n  source: %s", report.TypeErrors, tc.src)
			}
			wantUnknownDecl(t, report, tc.name)
			wantNoCarriedFacts(t, wantAt(t, report, tc.src, analysis.TargetStatement, tc.anchor, boundUnknown))
		})
	}
	t.Run("an unrelated faulty declaration", func(t *testing.T) {
		src := decl(
			"type Strings = []string",
			"type Strings = []int",
			"type Row struct{ Name string; Tags []string }",
			"func Sound(name string) Row { return Row{Name: name, Tags: []string{}} }")
		report, _ := analyzeSource(t, src)
		if !report.IllTyped {
			t.Fatalf("the fixture should be ill typed, but is not: %v", report.TypeErrors)
		}
		for _, result := range []analysis.Result{
			declarationOf(t, report, "Sound"),
			wantAt(t, report, src, analysis.TargetStatement, "return Row{", establishedBound),
		} {
			if result.Time.Certainty != analysis.CertaintyEstablished || len(result.Time.Assumptions) != 0 {
				t.Errorf("certainty or assumptions wrong: %+v", result)
			}
		}
	})
	t.Run("a valid alias beside an unrelated error", func(t *testing.T) {
		src := decl(
			"type E = string",
			"type Bad = Missing",
			"type S[T any] = []string",
			"type R struct{ A S[[]E] }",
			"func Sound() R { return R{[]string{}} }")
		report, _ := analyzeSource(t, src)
		if !report.IllTyped {
			t.Fatalf("the fixture should be ill typed, but is not: %v", report.TypeErrors)
		}
		for _, result := range []analysis.Result{
			declarationOf(t, report, "Sound"),
			wantAt(t, report, src, analysis.TargetStatement, "return R{", establishedBound),
		} {
			if result.Time.Certainty != analysis.CertaintyEstablished || len(result.Time.Assumptions) != 0 {
				t.Errorf("certainty or assumptions wrong: %+v", result)
			}
		}
	})
	// The same three shapes with the name the checker accepted: an instantiated
	// generic alias on the destination, that alias spelled by the literal, and a
	// result that is a plain true alias. A clean check leaves the broken-name
	// index empty, so each of these keeps the bound.
	for _, tc := range []struct{ name, src, anchor string }{
		{"sound generic argument", decl("type List[T any] = []string",
			"type Row struct{ Tags List[int] }",
			"func Sound() Row { return Row{Tags: []string{}} }"), "return Row{"},
		{"sound aliased argument literal", decl("type List[T any] = []string",
			"type Row struct{ Tags []string }",
			"func Sound() Row { return Row{Tags: List[int]{}} }"), "return Row{"},
		{"sound result alias", decl("type Row = Result", "type Result struct{ Tags []string }",
			"func Sound() Row { return Result{Tags: []string{}} }"), "return Result{"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			for _, result := range []analysis.Result{
				declarationOf(t, report, "Sound"),
				wantAt(t, report, tc.src, analysis.TargetStatement, tc.anchor, establishedBound),
			} {
				if got := describeBound(result); got != establishedBound {
					t.Fatalf("bound = %s, want %s\n  reason: %s", got, establishedBound, result.Reason)
				}
				if len(result.Time.Assumptions) != 0 {
					t.Errorf("assumptions wrong: %+v", result)
				}
			}
		})
	}
}

// TestStructProjectionProofTargets pins where the proof lands and what each
// target says: the declaration and its one return each carry the established
// bound with their own wording and their own evidence storage, and no other
// target earns a bound.
func TestStructProjectionProofTargets(t *testing.T) {
	src := decl(projectionHeader, "func Project(in Input) Label { return Label{Name: in.Name, Enabled: in.Enabled} }")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	fn := declarationOf(t, report, "Project")
	ret := wantResult(t, report, src, analysis.TargetStatement, "return Label{")
	for _, result := range []analysis.Result{fn, ret} {
		if got := describeBound(result); got != establishedBound {
			t.Fatalf("bound = %s, want %s\n  reason: %s", got, establishedBound, result.Reason)
		}
		if result.Time.Certainty != analysis.CertaintyEstablished || len(result.Time.Assumptions) != 0 ||
			result.Space != nil || carriesAForeignFact(result) || len(result.Time.Evidence) == 0 {
			t.Fatalf("certainty, assumptions, storage or evidence wrong: %+v", result)
		}
	}
	if !strings.Contains(fn.Reason, "keyed struct literal") {
		t.Errorf("declaration reason %q does not name the shape", fn.Reason)
	}
	if !strings.Contains(ret.Reason, "fixed-size value") {
		t.Errorf("return reason %q does not name the fixed-size value", ret.Reason)
	}
	if fn.Reason == ret.Reason || &fn.Time.Evidence[0] == &ret.Time.Evidence[0] {
		t.Error("declaration and return share a reason or evidence storage")
	}
	supported := 0
	for _, result := range report.Results {
		if result.Supported() {
			supported++
		}
	}
	if supported != 2 {
		t.Errorf("%d supported results, want the declaration and its return:\n%s", supported, dumpResults(report))
	}
}

// TestStructProjectionPointerControls pins that the by-value rule left the
// address rule untouched: &T{...} still proves conditional on the storage
// precondition, a field read inside an address literal is still unknown, and a
// struct parameter still refuses the address rule's inputs.
func TestStructProjectionPointerControls(t *testing.T) {
	const header = "type Box struct{ Name string }"
	conditional := decl(header, "func Tagged(name string) *Box { return &Box{Name: name} }")
	report, _ := analyzeSource(t, conditional)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	fn := declarationOf(t, report, "Tagged")
	if got := describeBound(fn); got != conditionalBound {
		t.Errorf("bound = %s, want %s\n  reason: %s", got, conditionalBound, fn.Reason)
	} else if len(fn.Time.Assumptions) != 1 || !strings.Contains(fn.Time.Assumptions[0], "obtaining storage") {
		t.Errorf("assumptions = %v, want the one storage precondition", fn.Time.Assumptions)
	}
	for _, tc := range []struct{ name, src, anchor string }{
		{"field access", decl(header, "func FromField(b *Box) *Box { return &Box{Name: b.Name} }"), "func FromField"},
		{"struct parameter", decl(projectionHeader, "func Ptr(in Input) *Label { return &Label{Name: in.Name} }"), "func Ptr"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			wantNoCarriedFacts(t, wantAt(t, report, tc.src, analysis.TargetFunction, tc.anchor, boundUnknown))
		})
	}
}

// TestStructProjectionPointerRuleKeepsEmptySlicesOut pins the boundary the
// by-value extension must not cross: the address and nil-guarded constructors
// charge their elements through constructorValue alone, so a pointer literal
// holding an empty slice keeps the bound it had before and earns no clause of
// the by-value proof.
func TestStructProjectionPointerRuleKeepsEmptySlicesOut(t *testing.T) {
	const header = "type Box struct{ Tags []string }"
	for _, tc := range []struct{ name, src, anchor string }{
		{"address", decl(header,
			"func Seeded() *Box { return &Box{Tags: []string{}} }"), "func Seeded"},
		{"guarded", decl(header, `func Guarded(seed *Box) *Box {
	if seed == nil {
		return nil
	}
	return &Box{Tags: []string{}}
}`), "func Guarded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			wantNoCarriedFacts(t, wantAt(t, report, tc.src, analysis.TargetFunction, tc.anchor, boundUnknown))
		})
	}
}

// TestStructProjectionRefusals covers the well-typed near misses: a method, a
// promoted read, values that are not the function's own parameters or direct
// fields of its struct value parameters, signatures and result shapes the rule
// does not read, structs whose fields the rule cannot charge, and the initializer
// shapes beside the admitted empties: a populated literal, a make call, an
// opaque call, a runtime string join, an append of a parameter, a defined named
// slice type and a boxing destination. Each fixture is well typed on its own, so
// the refusals are the rule's, not the checker's.
func TestStructProjectionRefusals(t *testing.T) {
	const header = "type Box struct{ Name string }\ntype Label struct{ Name string; Enabled bool }"
	for _, tc := range []struct{ name, src, anchor string }{
		{"method", decl(header, "func (b Box) Dup() Box { return Box{Name: b.Name} }"), "func (b Box) Dup"},
		{"nested read", decl("type Base struct{ Name string }", "type Derived struct{ Base }", "type Label struct{ Name string }",
			"func Promoted(b Derived) Label { return Label{Name: b.Base.Name} }"), "func Promoted"},
		{"promoted read", decl("type Base struct{ Name string }", "type Derived struct{ *Base }", "type Label struct{ Name string }",
			"func Promoted(b Derived) Label { return Label{Name: b.Name} }"), "func Promoted"},
		{"boxed field read", decl("type From struct{ N int }", "type To struct{ N any }",
			"func BoxedField(f From) To { return To{N: f.N} }"), "func BoxedField"},
		{"package variable", decl(header, `var who = "alpha"`,
			"func FromGlobal() Label { return Label{Name: who} }"), "func FromGlobal"},
		{"shadowed true", decl("type Flag struct{ Enabled bool }",
			"const true = false", "func Shadowed() Flag { return Flag{Enabled: true} }"), "func Shadowed"},
		{"call result", decl(header, "func FromCall() Label { return Label{Name: label()} }",
			`func label() string { return "x" }`), "func FromCall"},
		{"conversion", decl("type Counted struct{ Code int }",
			"func Converted(n int) Counted { return Counted{Code: int(n)} }"), "func Converted"},
		{"concatenated value", decl(header,
			`func Joined() Label { return Label{Name: "a" + "b"} }`), "func Joined"},
		{"predeclared nil", decl("type ErrBox struct{ Cause error }",
			"func NoCause() ErrBox { return ErrBox{Cause: nil} }"), "func NoCause"},
		{"numeric literal into any", decl("type Payload struct{ Data any }",
			"func Boxed() Payload { return Payload{Data: 42} }"), "func Boxed"},
		{"int parameter into any", decl("type Payload struct{ Data any }",
			"func Wrapped(v int) Payload { return Payload{Data: v} }"), "func Wrapped"},
		{"interface result", decl(header,
			`func AnyLabel() any { return Label{Name: "x"} }`), "func AnyLabel"},
		{"pointer field read", decl(header,
			"func Deref(b *Box) Label { return Label{Name: b.Name} }"), "func Deref"},
		{"named pointer result", decl(header, "type PtrLabel *Label",
			`func Ptred() PtrLabel { return &Label{Name: "x"} }`), "func Ptred"},
		{"anonymous struct result", "package demo\n\nfunc Anon() struct{ Name string } { return struct{ Name string }{Name: \"x\"} }\n", "func Anon"},
		{"generic instantiation", decl("type Slot[T any] struct{ V T }",
			"func NewSlot(v int) Slot[int] { return Slot[int]{V: v} }"), "func NewSlot"},
		{"non-struct named type", decl("type Names []string",
			`func Made() Names { return Names{"a"} }`), "func Made"},
		{"positional computed value", decl("type Text struct{ Source string; Offset int64; Previous int }",
			"func Computed(s string, i int) Text { return Text{s, 0, -i} }"), "func Computed"},
		{"positional blank field", decl("type Padded struct{ N int; _ int }",
			"func Pad(n int) Padded { return Padded{n, 2} }"), "func Pad"},
		{"positional into any", decl("type Slot struct{ N any; M int }",
			"func Other() Slot { return Slot{-1, 0} }"), "func Other"},
		{"named result", decl(header,
			`func Named() (out Label) { return Label{Name: "x"} }`), "func Named"},
		{"two results", decl(header,
			`func Two() (Label, bool) { return Label{Name: "x"}, true }`), "func Two"},
		{"variadic parameter", decl(header,
			"func Varied(names ...string) Label { return Label{Name: names[0]} }"), "func Varied"},
		{"blank parameter", decl(header,
			`func Blanked(_ string) Label { return Label{Name: "x"} }`), "func Blanked"},
		{"anonymous struct parameter", decl(header,
			"func AnonParam(in struct{ Name string }) Label { return Label{Name: in.Name} }"), "func AnonParam"},
		{"generic struct parameter", decl("type Gen[T any] struct{ V T }", "type Label struct{ Name string }",
			`func G(g Gen[int]) Label { return Label{Name: "x"} }`), "func G"},
		{"array field result", decl("type Padded struct{ Name string; Data [8]byte }",
			"func Built(name string) Padded { return Padded{Name: name} }"), "func Built"},
		{"function field result", decl("type Runner struct{ Run func(); Name string }",
			"func H(name string) Runner { return Runner{Name: name} }"), "func H"},
		{"nested struct result", decl("type Inner struct{ N int }", "type Outer struct{ In Inner }",
			"func O(n int) Outer { return Outer{In: Inner{N: n}} }"), "func O"},
		{"mutation", decl(projectionHeader,
			"func Dirty(in Input) Label { in.Enabled = false; return Label{Name: in.Name} }"), "func Dirty"},
		{"package variable field base", decl("type Settings struct{ Name string }", "type Label struct{ Name string }",
			"var cfg = Settings{}", "func FromVar() Label { return Label{Name: cfg.Name} }"), "func FromVar"},
		{"index read", decl(header,
			"func Indexed(tags []string) Label { return Label{Name: tags[0]} }"), "func Indexed"},
		{"populated slice", decl(emptySliceHeader,
			`func Seeded() Pair { return Pair{Labels: []string{"a"}, Keys: []int{}} }`), "func Seeded"},
		{"make call", decl(emptySliceHeader,
			"func Built() Pair { return Pair{Labels: make([]string, 0), Keys: []int{}} }"), "func Built"},
		// The empty literal is admitted and the opaque call beside it is not, so
		// the refusal is the call's own and not the empty's.
		{"opaque call", decl(emptySliceHeader,
			"func opaque() []string",
			`func Opaque() Pair { return Pair{Keys: []int{}, Labels: opaque()} }`), "func Opaque"},
		{"runtime join", decl(emptySliceHeader,
			`func Joined(name string) Bound {
	return Bound{Sizes: []int{}, Kind: name + name, Notes: []string{}}
}`), "func Joined"},
		{"growing initializer", decl(emptySliceHeader,
			`func Grown(labels []string) Pair { return Pair{Labels: append(labels, "x"), Keys: []int{}} }`), "func Grown"},
		{"named slice literal", decl("type Labels []string", "type Holder struct{ Tags Labels }",
			"func Named() Holder { return Holder{Tags: Labels{}} }"), "func Named"},
		{"implicit conversion", decl("type Labels []string", "type Holder struct{ Tags Labels }",
			"func Converted() Holder { return Holder{Tags: []string{}} }"), "func Converted"},
		{"boxing value", decl("type Payload struct{ Data any }",
			"func Boxed() Payload { return Payload{Data: []string{}} }"), "func Boxed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("fixture should be well typed: %v", report.TypeErrors)
			}
			wantNoCarriedFacts(t, wantAt(t, report, tc.src, analysis.TargetFunction, tc.anchor, boundUnknown))
		})
	}
}

// TestStructProjectionMalformedSpecs keeps the checker's diagnostics apart from
// the rule's refusals: a spec the checker rejects still yields recovered fields,
// and the broken-struct index is what turns the proof away, with the declaration
// left unknown.
func TestStructProjectionMalformedSpecs(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"duplicate result field", decl("type R struct{ Name string; X int; X string }",
			"func Build(name string) R { return R{Name: name} }")},
		{"unresolved result field type", decl("type R struct{ Name string; Bad Missing }",
			"func Build(name string) R { return R{Name: name} }")},
		{"duplicate parameter field", decl("type R struct{ Name string; X int; X string }",
			"type Label struct{ Name string }",
			"func Build(r R) Label { return Label{Name: r.Name} }")},
		{"unresolved slice element type", decl("type R struct{ Name string; Tags []Missing }",
			"func Build(name string) R { return R{Name: name, Tags: []Missing{}} }")},
		{"elided slice literal", decl("type R struct{ Name string; Tags []string }",
			"func Build(name string) R { return R{Name: name, Tags: {}} }")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardIllTyped(t, tc.src, "Build")
		})
	}
}

// TestStructProjectionPositionalErrors checks that a missing field, mixed
// elements and int8 overflow each produce a diagnostic and leave Make unknown.
func TestStructProjectionPositionalErrors(t *testing.T) {
	for _, tc := range []struct{ name, items string }{
		{"missing", "s"},
		{"mixed", "s, I: 0, -1"},
		{"overflow", "s,0,-129"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardIllTyped(t, decl("type Out struct {S string; I int64; P int8}",
				"func Make(s string) Out { return Out{"+tc.items+"} }"), "Make")
		})
	}
}

// TestStructProjectionPackageOrder pins that the proof does not depend on
// declaration or file order: the types may follow the function in one file, or
// sit in a sibling that sorts before or after it. The checker sees the whole
// package at once, and the established bound carries no assumption in package
// mode either.
func TestStructProjectionPackageOrder(t *testing.T) {
	const types = projectionHeader
	const use = "func Project(in Input) Label { return Label{Name: in.Name, Enabled: in.Enabled} }"
	single := "package demo\n\n" + use + "\n\n" + types + "\n"
	report, _ := analyzeSource(t, single)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	fn := declarationOf(t, report, "Project")
	if got := describeBound(fn); got != establishedBound {
		t.Errorf("function before type: bound = %s, want %s\n  reason: %s", got, establishedBound, fn.Reason)
	} else if len(fn.Time.Assumptions) != 0 {
		t.Errorf("function before type: assumptions = %v", fn.Time.Assumptions)
	}
	for _, order := range [][]source.Snapshot{
		{packageInput("a_use.go", use), packageInput("z_types.go", types)},
		{packageInput("z_types.go", types), packageInput("a_use.go", use)},
	} {
		files, set := syntax.DiscoverTogether(order)
		reports := packageReports(t, files, set)
		found := false
		for _, report := range reports {
			if report.IllTyped {
				t.Errorf("split package report %s is ill typed: %v", report.Path, report.TypeErrors)
			}
			for _, result := range report.Results {
				if result.Kind != analysis.TargetFunction || result.Name != "Project" {
					continue
				}
				found = true
				if got := describeBound(result); got != establishedBound {
					t.Errorf("split package: bound = %s, want %s\n  reason: %s", got, establishedBound, result.Reason)
				}
				if len(result.Time.Assumptions) != 0 || result.Space != nil {
					t.Errorf("split package: the declaration carries %+v", result)
				}
			}
		}
		if !found {
			t.Error("no Project result in the package reports")
		}
	}
}
