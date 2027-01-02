package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The storage record is conditional on the same preconditions the time rule states
// for the same shape, so the wording is restated here rather than shared with the
// rule. A change to either wording fails a test.
func appendCloneAssumptionsOf(nilForm, stringForm bool) []string {
	list := []string{
		"append resolves to the built-in",
		"no unchecked source shadows the predeclared type byte",
	}
	if stringForm {
		list = append(list, "no unchecked source shadows the predeclared type string")
	}
	if nilForm {
		list = append(list, "the predeclared nil is not shadowed by a declaration in another file of the "+
			"same package, which this analysis cannot read")
	}
	return append(list, "the append completes successfully and its result is representable, "+
		"and the byte-copy cost model charges the allocation and copy work linear in the bytes copied, "+
		"claiming no guarantee about Go allocation or run-time behavior")
}

// appendCloneShape is one declaration of the family, the spelling it uses and the
// size its storage record states. The guarded spelling is the second statement
// form: a nil guard ahead of the copy, which changes no measure because it leaves
// before any byte is copied.
type appendCloneShape struct {
	name        string
	function    string
	parameter   string
	symbol      string
	stringInput bool
	guarded     bool
	source      string
}

func appendCloneShapes() []appendCloneShape {
	const guarded = `func Clone(b []byte) []byte {
	if b == nil {
		return nil
	}
	return append([]byte{}, b...)
}`
	return []appendCloneShape{
		{
			name: "nil conversion", function: "Snapshot", parameter: "data", symbol: "n",
			source: "func Snapshot(data []byte) []byte { return append([]byte(nil), data...) }",
		},
		{
			name: "empty literal", function: "Seed", parameter: "data", symbol: "n",
			source: "func Seed(data []byte) []byte { return append([]byte{}, data...) }",
		},
		{
			name: "parameter owns n", function: "OwnsN", parameter: "n", symbol: "m",
			source: "func OwnsN(n []byte) []byte { return append([]byte(nil), n...) }",
		},
		{
			name: "string nil conversion", function: "Copy", parameter: "s", symbol: "n", stringInput: true,
			source: "func Copy(s string) []byte { return append([]byte(nil), s...) }",
		},
		{
			name: "string empty literal", function: "Seed", parameter: "s", symbol: "n", stringInput: true,
			source: "func Seed(s string) []byte { return append([]byte{}, s...) }",
		},
		{
			name: "guarded literal", function: "Clone", parameter: "b", symbol: "n", guarded: true, source: guarded,
		},
		{
			name: "guarded nil conversion", function: "Clone", parameter: "b", symbol: "n", guarded: true,
			source: strings.ReplaceAll(guarded, "[]byte{}", "[]byte(nil)"),
		},
		{
			name: "guarded reversed comparison", function: "Clone", parameter: "b", symbol: "n", guarded: true,
			source: strings.ReplaceAll(guarded, "b == nil", "nil == b"),
		},
	}
}

// analyzeAppendCloneShape analyzes one shape and returns the whole report beside
// its declaration.
func analyzeAppendCloneShape(t *testing.T, shape appendCloneShape) (analysis.Report, analysis.Result) {
	t.Helper()
	src := decl(shape.source)
	checkFixtureClean(t, src)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the %s fixture is ill typed: %v", shape.name, report.TypeErrors)
	}
	if report.ModeledOperation {
		t.Errorf("the %s fixture claims a modeled operation", shape.name)
	}
	return report, declarationOf(t, report, shape.function)
}

// wantAppendCloneSpace asserts one supported storage record: the constant working
// measure and the pair of linear byte measures over the declaration's own size,
// every one conditional on the family's own preconditions, and nothing else.
func wantAppendCloneSpace(t *testing.T, shape appendCloneShape, declaration analysis.Result) *analysis.Space {
	t.Helper()
	space := declaration.Space
	if space == nil {
		t.Fatalf("the %s declaration states no storage record", shape.name)
	}
	if !space.Supported() {
		t.Errorf("the %s storage record is not supported by the rules", shape.name)
	}
	if space.Total != nil {
		t.Errorf("the %s record states total space", shape.name)
	}
	if space.Stack != nil {
		t.Errorf("the %s record states stack space", shape.name)
	}
	if space.Scope != analysis.SpaceScope {
		t.Errorf("%s scope = %q, want %q", shape.name, space.Scope, analysis.SpaceScope)
	}
	dimension := analysis.Dimension{
		Name: shape.parameter, Symbol: shape.symbol,
		Definition: shape.symbol + " = len(" + shape.parameter + ") in bytes",
	}
	want := appendCloneAssumptionsOf(shape.nilForm(), shape.stringInput)

	frame := space.Additional
	if frame.Kind != analysis.Theta || frame.Expression != "1" || frame.Growth != analysis.GrowthConstant {
		t.Errorf("%s working measure = %s(%s)/%v, want Θ(1)/constant",
			shape.name, frame.Kind, frame.Expression, frame.Growth)
	}
	if frame.Certainty != analysis.CertaintyConditional {
		t.Errorf("%s working certainty = %v, want conditional", shape.name, frame.Certainty)
	}
	if frame.Dimension != (analysis.Dimension{}) || frame.InnerDimension != (analysis.Dimension{}) {
		t.Errorf("%s working measure states a size %+v and %+v, want none",
			shape.name, frame.Dimension, frame.InnerDimension)
	}
	if !slices.Equal(frame.Assumptions, want) {
		t.Errorf("%s working assumptions = %q, want %q", shape.name, frame.Assumptions, want)
	}

	for _, measure := range []struct {
		label string
		bound analysis.Bound
	}{
		{"output", space.Output},
		{"cumulative allocation", dereference(t, shape.name, space.CumulativeAllocation)},
	} {
		bound := measure.bound
		if bound.Kind != analysis.Theta || bound.Expression != shape.symbol {
			t.Errorf("%s %s = %s(%s), want Θ(%s)", shape.name, measure.label, bound.Kind, bound.Expression, shape.symbol)
		}
		if bound.Growth != analysis.GrowthLinearElements {
			t.Errorf("%s %s growth = %v, want the pure element class", shape.name, measure.label, bound.Growth)
		}
		if bound.Certainty != analysis.CertaintyConditional {
			t.Errorf("%s %s certainty = %v, want conditional", shape.name, measure.label, bound.Certainty)
		}
		if bound.Dimension != dimension {
			t.Errorf("%s %s dimension = %+v, want %+v", shape.name, measure.label, bound.Dimension, dimension)
		}
		if bound.InnerDimension != (analysis.Dimension{}) {
			t.Errorf("%s %s states a second size %+v, want none", shape.name, measure.label, bound.InnerDimension)
		}
		if !slices.Equal(bound.Assumptions, want) {
			t.Errorf("%s %s assumptions = %q, want %q", shape.name, measure.label, bound.Assumptions, want)
		}
		if len(bound.Evidence) == 0 {
			t.Errorf("%s %s carries no evidence of its own", shape.name, measure.label)
		}
	}
	if space.CumulativeAllocation != nil && space.Output.Dimension != space.CumulativeAllocation.Dimension {
		t.Errorf("%s allocation dimension = %+v, want the output's %+v", shape.name,
			space.CumulativeAllocation.Dimension, space.Output.Dimension)
	}

	text := strings.Join(space.Evidence, " ")
	for _, phrase := range []string{
		"never added together",
		"copies no byte, so both linear measures are zero and only the constant frame remains",
		"the copy writes exactly " + shape.symbol + " logical bytes into the fresh destination",
		"no spare capacity",
		"no physical heap byte",
		"no number of allocations",
		"no statement about when the runtime reclaims",
	} {
		if !strings.Contains(text, phrase) {
			t.Errorf("%s record evidence does not state %q:\n%s", shape.name, phrase, text)
		}
	}
	// Only a byte slice can hold nil, so only it may be told that a nil argument
	// copies nothing. A string record names no nil at all.
	if shape.stringInput {
		if strings.Contains(text, "nil") {
			t.Errorf("the %s record tells a string parameter about nil:\n%s", shape.name, text)
		}
		if !strings.Contains(text, "an empty parameter copies no byte") {
			t.Errorf("the %s record does not state the empty-input measure:\n%s", shape.name, text)
		}
		if !strings.Contains(text, "no rune decoding") {
			t.Errorf("the %s record does not state that the string copies bytes without decoding runes", shape.name)
		}
	} else {
		if !strings.Contains(text, "a nil or empty parameter copies no byte") {
			t.Errorf("the %s record does not state the nil and empty-input measure:\n%s", shape.name, text)
		}
		if strings.Contains(text, "rune count") {
			t.Errorf("the %s record claims a rune count for a byte slice", shape.name)
		}
	}
	// A guarded nil argument never reaches the copy, so the record has to say so
	// instead of claiming the append always builds the result.
	guarded := strings.Contains(text, "a nil argument writes none because the guard exits before the copy")
	if guarded != shape.guarded {
		t.Errorf("%s record states the guarded nil = %v, want %v:\n%s", shape.name, guarded, shape.guarded, text)
	}
	if shape.guarded &&
		!strings.Contains(text, "the guard returns the predeclared nil before the copy runs") {
		t.Errorf("the %s record does not name the guard's own exit:\n%s", shape.name, text)
	}
	if strings.Contains(text, "allocated once") || strings.Contains(text, "not a second time") {
		t.Errorf("%s record counts allocations:\n%s", shape.name, text)
	}
	return space
}

// nilForm reports whether one shape reads the predeclared nil, which the guarded
// spelling does in its own guard even when the destination is the empty literal.
func (s appendCloneShape) nilForm() bool {
	return strings.Contains(s.source, "[]byte(nil)") || s.guarded
}

// dereference fails when a required measure of the record is missing.
func dereference(t *testing.T, name string, bound *analysis.Bound) analysis.Bound {
	t.Helper()
	if bound == nil {
		t.Fatalf("the %s record states no cumulative allocation", name)
	}
	return *bound
}

// TestAppendCloneSpaceIsConditional covers the conditional logical storage the
// append-clone family proves, both spellings of it. Each fixture type-checks before
// its record is asserted, the three measures carry the byte length the declaration's
// own size names, and the record states no total, no stack and no second size.
//
// Reasoning: the two linear figures name one backing store seen from either side,
// so a record that added them, or that named spare capacity or a physical byte,
// would claim more than the copy establishes.
func TestAppendCloneSpaceIsConditional(t *testing.T) {
	for _, shape := range appendCloneShapes() {
		t.Run(shape.name, func(t *testing.T) {
			_, declaration := analyzeAppendCloneShape(t, shape)
			wantAppendCloneSpace(t, shape, declaration)
		})
	}
}

// TestAppendCloneSpaceSharesTheTimeConditions pins the contract the two consumers
// rely on: the record's three measures list exactly the preconditions the
// declaration's own time bound states, in order, over the very size that bound
// names. A consumer therefore states the size and the conditions once for both
// proofs, and the two can never drift apart on the page.
//
// The guarded spelling agrees all the same, over both destination forms and the
// reversed comparison, and the scan at the end is what proves the guard's own
// statements earn no time claim: exactly the three targets the time rule records
// carry the family's precondition, and none of the statements of the guard does.
func TestAppendCloneSpaceSharesTheTimeConditions(t *testing.T) {
	for _, shape := range appendCloneShapes() {
		t.Run(shape.name, func(t *testing.T) {
			report, declaration := analyzeAppendCloneShape(t, shape)
			space := wantAppendCloneSpace(t, shape, declaration)
			lists := [][]string{
				space.Additional.Assumptions, space.Output.Assumptions, space.CumulativeAllocation.Assumptions,
			}
			if !declaration.Time.Supported() {
				t.Fatalf("the %s declaration states no time bound, so the agreement is not the one under test", shape.name)
			}
			if declaration.Time.Dimension != space.Output.Dimension {
				t.Errorf("time dimension = %+v, want the record's %+v",
					declaration.Time.Dimension, space.Output.Dimension)
			}
			for _, list := range lists {
				if !slices.Equal(list, declaration.Time.Assumptions) {
					t.Errorf("record assumptions = %q, want the time bound's %q",
						list, declaration.Time.Assumptions)
				}
			}
			if shape.guarded {
				// The declaration, its closing return and the append call are the
				// only targets the time rule records, so a fourth carrier would be
				// a claim on the guard's own statements.
				var claims int
				for _, result := range report.Results {
					if strings.Contains(strings.Join(result.Time.Assumptions, " | "), "append resolves to the built-in") {
						claims++
					}
				}
				if claims != 3 {
					t.Errorf("the %s report states %d append time claims, want the three targets:\n%s",
						shape.name, claims, dumpResults(report))
				}
			}
			// Every measure carries its own copies, so a consumer editing one
			// measure's list cannot reach another's.
			shared := map[*string]bool{}
			for _, list := range [][]string{
				space.Additional.Assumptions, space.Output.Assumptions, space.CumulativeAllocation.Assumptions,
				space.Additional.Evidence, space.Output.Evidence, space.CumulativeAllocation.Evidence,
				space.Evidence,
			} {
				if len(list) == 0 {
					t.Error("a measure or the record states an empty list")
					continue
				}
				if shared[&list[0]] {
					t.Error("two measures or the record share one list")
				}
				shared[&list[0]] = true
			}
		})
	}
}

// TestAppendCloneSpaceIsTheOnlyRecordOnTheDeclaration checks that the storage rule
// states its record on the declaration and nowhere else: the time rule's own
// targets inside a supported body, and every other result of the report, carry no
// space of their own.
func TestAppendCloneSpaceIsTheOnlyRecordOnTheDeclaration(t *testing.T) {
	for _, shape := range appendCloneShapes() {
		t.Run(shape.name, func(t *testing.T) {
			src := decl(shape.source)
			report, _ := analyzeSource(t, src)
			var states int
			for _, result := range report.Results {
				if result.Space == nil {
					continue
				}
				states++
				if result.Kind != analysis.TargetFunction || result.Name != shape.function {
					t.Errorf("the %s %v result %q states a storage record:\n%s",
						shape.name, result.Kind, result.Name, dumpResults(report))
				}
			}
			if states != 1 {
				t.Errorf("%s states %d storage records, want exactly one:\n%s", shape.name, states, dumpResults(report))
			}
		})
	}
}

// editAllocation applies one edit to a fresh copy of the record's allocation
// measure. The record holds that measure by pointer, so a shallow copy of the
// record would otherwise edit the proved record itself.
func editAllocation(space *analysis.Space, edit func(*analysis.Bound)) {
	bound := *space.CumulativeAllocation
	edit(&bound)
	space.CumulativeAllocation = &bound
}

// TestAppendCloneSpaceRefusesAnEditedRecord checks the validator against the real
// record: each case starts from a proved record and edits exactly one field, and
// the record must stop being supported. The unedited record is the control, so a
// case that passes for the wrong reason cannot pass.
func TestAppendCloneSpaceRefusesAnEditedRecord(t *testing.T) {
	shape := appendCloneShapes()[0]
	_, base := analyzeAppendCloneShape(t, shape)
	if base.Space == nil || !base.Space.Supported() {
		t.Fatal("the control record is not supported, so the cases below are not about the validator")
	}
	wantAppendCloneSpace(t, shape, base)

	cases := []struct {
		name string
		edit func(*analysis.Space)
	}{
		{"a working measure of another relation", func(s *analysis.Space) { s.Additional.Kind = analysis.BigO }},
		{"a working measure that asserts nothing", func(s *analysis.Space) { s.Additional.Expression = "" }},
		{"an unconditional working measure", func(s *analysis.Space) {
			s.Additional.Certainty = analysis.CertaintyEstablished
		}},
		{"a working measure that states a size", func(s *analysis.Space) {
			s.Additional.Dimension = s.Output.Dimension
		}},
		{"an unconditional output", func(s *analysis.Space) { s.Output.Certainty = analysis.CertaintyEstablished }},
		{"an output of another growth class", func(s *analysis.Space) { s.Output.Growth = analysis.GrowthLinear }},
		{"an output over another size", func(s *analysis.Space) {
			s.Output.Expression = "1 + " + s.Output.Expression
		}},
		{"an output with no size", func(s *analysis.Space) { s.Output.Dimension = analysis.Dimension{} }},
		{
			"an output over a size of another symbol",
			func(s *analysis.Space) {
				s.Output.Dimension.Symbol = "m"
				s.Output.Expression = "m"
			},
		},
		{
			"an output whose size definition says nothing about bytes",
			func(s *analysis.Space) {
				s.Output.Dimension = analysis.Dimension{
					Name: s.Output.Dimension.Name, Symbol: s.Output.Dimension.Symbol,
					Definition: s.Output.Dimension.Name + " = len(" + s.Output.Dimension.Name + ")",
				}
			},
		},
		{"an output with a second size", func(s *analysis.Space) {
			s.Output.InnerDimension = s.Output.Dimension
		}},
		{"an output with no evidence", func(s *analysis.Space) { s.Output.Evidence = nil }},
		{"an allocation measure dropped", func(s *analysis.Space) { s.CumulativeAllocation = nil }},
		{"an allocation of another growth class", func(s *analysis.Space) {
			editAllocation(s, func(bound *analysis.Bound) { bound.Growth = analysis.GrowthConstant })
		}},
		{"an allocation over another size", func(s *analysis.Space) {
			editAllocation(s, func(bound *analysis.Bound) { bound.Expression = "1" })
		}},
		{"an allocation with no evidence", func(s *analysis.Space) {
			editAllocation(s, func(bound *analysis.Bound) { bound.Evidence = nil })
		}},
		{"a total grafted on", func(s *analysis.Space) {
			bound := s.Output
			s.Total = &bound
		}},
		{"a stack grafted on", func(s *analysis.Space) {
			bound := s.Output
			s.Stack = &bound
		}},
		{"a record with no evidence", func(s *analysis.Space) { s.Evidence = nil }},
		{"a record of another scope", func(s *analysis.Space) { s.Scope = "package" }},
		{"one measure with another assumption", func(s *analysis.Space) {
			s.Output.Assumptions = append(slices.Clone(s.Output.Assumptions), "the result is retained")
		}},
		{"the assumptions in another order", func(s *analysis.Space) {
			list := slices.Clone(s.Additional.Assumptions)
			list[0], list[1] = list[1], list[0]
			s.Additional.Assumptions = list
		}},
		{"one measure that drops a shared assumption", func(s *analysis.Space) {
			editAllocation(s, func(bound *analysis.Bound) { bound.Assumptions = bound.Assumptions[:1] })
		}},
		{"a measure that states another family's condition", func(s *analysis.Space) {
			s.Output.Assumptions = append(slices.Clone(s.Output.Assumptions), "allocation succeeds")
		}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			edited := *base.Space
			testCase.edit(&edited)
			if edited.Supported() {
				t.Errorf("the edited record is still supported, so the validator admits it")
			}
			if !base.Space.Supported() {
				t.Error("an edit reached the proved record, so the case edited shared data")
			}
		})
	}
	// The control: the untouched record stays supported.
	untouched := *base.Space
	if !untouched.Supported() {
		t.Error("the untouched record is not supported, so no case above proves anything")
	}
}

// TestAppendCloneSpaceIsScopedInPackageMode checks that a package selection
// restates the shadow preconditions of every measure of the record into its own
// words, so the conditions a reader sees beside the storage measures are the same
// conditions the declaration's time bound states.
func TestAppendCloneSpaceIsScopedInPackageMode(t *testing.T) {
	const src = "package demo\nfunc Snapshot(data []byte) []byte { return append([]byte(nil), data...) }"
	report := withSibling(t, src)
	declaration := declarationOf(t, report, "Snapshot")
	space := declaration.Space
	if space == nil || !space.Supported() {
		t.Fatalf("the package mode states no supported storage record:\n%s", dumpResults(report))
	}
	want := "no file outside the checked set shadows the predeclared nil"
	if !slices.Contains(declaration.Time.Assumptions, want) {
		t.Fatalf("the time bound does not state the checked-set nil condition: %q", declaration.Time.Assumptions)
	}
	for _, list := range [][]string{
		space.Additional.Assumptions, space.Output.Assumptions, space.CumulativeAllocation.Assumptions,
	} {
		if !slices.Equal(list, declaration.Time.Assumptions) {
			t.Errorf("record assumptions = %q, want the time bound's %q", list, declaration.Time.Assumptions)
		}
	}
	// Isolated mode keeps the wording that names another file of the same package.
	isolated, _ := analyzeSource(t, src)
	own := isolated.Results
	for index := range own {
		if own[index].Space == nil {
			continue
		}
		for _, list := range [][]string{
			own[index].Space.Additional.Assumptions, own[index].Space.Output.Assumptions,
			own[index].Space.CumulativeAllocation.Assumptions,
		} {
			for _, assumption := range list {
				if strings.Contains(assumption, "no file outside the checked set") {
					t.Errorf("isolated mode restated a precondition: %q", assumption)
				}
			}
		}
	}
}
