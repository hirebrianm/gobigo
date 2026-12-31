package annotationplan

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// This file is the package's own: declarationSpace is unexported, so the collision
// rule it guards is checked where the function lives. Every record below is a real
// analyzed declaration, loaded read-only from a physical temporary directory and
// classified by the same analysis the CLI runs. Only the time bound is supplied
// here, and only to state the collision the rule refuses.

// A slice clone: the analysis proves its storage and states a conditional time
// bound over the very size and conditions the record rests on, so the two claims
// agree and the record is kept beside the bound.
const cloneDecl = `package demo

func Clone(values []int) []int {
	out := make([]int, len(values))
	copy(out, values)
	return out
}
`

// A scalar function: the analysis proves its storage as two unconditional measures.
const scalarDecl = `package demo

func Pair(a int, b int) int {
	total := a + b
	return total
}
`

// supportedTime is a bound the analysis never produced for these declarations. It
// asserts a relation, which is all Bound.Supported asks, so it stands in for any
// proved time without inventing a rule.
var supportedTime = analysis.Bound{
	Kind:       analysis.Theta,
	Expression: "1",
	Growth:     analysis.GrowthConstant,
	Certainty:  analysis.CertaintyEstablished,
}

// TestDeclarationSpaceRefusesAConditionalMeasureTheTimeDoesNotShare checks the one
// guard declarationSpace holds. A storage proof carrying a conditional measure is
// refused whole when the declaration's supported time bound states a size or rests
// on conditions the measure does not share, because the storage fields would
// otherwise print without them. The clone's own conditional time agrees with its
// record on the very size and the very conditions, so it keeps both, and an
// unknown time keeps them too; an unconditional record renders beside any
// supported time.
func TestDeclarationSpaceRefusesAConditionalMeasureTheTimeDoesNotShare(t *testing.T) {
	clone := analyzeFunctionWithSpace(t, cloneDecl)
	if clone.Space == nil || !clone.Space.Supported() {
		t.Fatal("the clone states no supported storage record")
	}
	if !clone.Time.Supported() {
		t.Fatal("the clone states no time bound, so the agreement under test is not this one")
	}
	conditional := clone.Space.ConditionalMeasure()
	if conditional == nil {
		t.Fatal("the clone states no conditional measure, so the agreement is not the one under test")
	}
	if clone.Time.Dimension != conditional.Dimension ||
		!slices.Equal(clone.Time.Assumptions, conditional.Assumptions) {
		t.Fatalf("the analyzed clone's time %+v and measure %+v disagree, so the agreement is not the one under test",
			clone.Time, conditional)
	}

	t.Run("the clone's own conditional time keeps record and measure", func(t *testing.T) {
		space, measure := declarationSpace(clone)
		if space != clone.Space {
			t.Errorf("space = %p, want the record itself at %p", space, clone.Space)
		}
		if measure != conditional {
			t.Fatalf("measure = %p, want the record's own conditional measure at %p", measure, conditional)
		}
	})

	t.Run("unknown time keeps record and measure", func(t *testing.T) {
		unknown := clone
		unknown.Time = analysis.Bound{}
		space, measure := declarationSpace(unknown)
		if space != clone.Space {
			t.Errorf("space = %p, want the record itself at %p", space, clone.Space)
		}
		if measure != conditional {
			t.Fatalf("measure = %p, want the record's own conditional measure at %p", measure, conditional)
		}
	})

	t.Run("a time of another condition refuses the record", func(t *testing.T) {
		colliding := clone
		colliding.Time = clone.Time
		colliding.Time.Assumptions = append(slices.Clone(clone.Time.Assumptions), "the result is retained")
		if space, measure := declarationSpace(colliding); space != nil || measure != nil {
			t.Errorf("declarationSpace = (%v, %v), want neither a record nor a measure: "+
				"a conditional storage claim would render without its preconditions", space, measure)
		}
	})

	t.Run("a time of another size refuses the record", func(t *testing.T) {
		colliding := clone
		colliding.Time = clone.Time
		colliding.Time.Dimension = analysis.Dimension{
			Name: "other", Symbol: "m", Definition: "m = len(other)",
		}
		colliding.Time.Expression = "1 + m"
		if space, measure := declarationSpace(colliding); space != nil || measure != nil {
			t.Errorf("declarationSpace = (%v, %v), want neither a record nor a measure: "+
				"a conditional storage claim would render without its preconditions", space, measure)
		}
	})

	t.Run("an unconditional supported time refuses the record", func(t *testing.T) {
		colliding := clone
		colliding.Time = supportedTime
		if space, measure := declarationSpace(colliding); space != nil || measure != nil {
			t.Errorf("declarationSpace = (%v, %v), want neither a record nor a measure: "+
				"a conditional storage claim would render without its preconditions", space, measure)
		}
	})

	scalar := analyzeFunctionWithSpace(t, scalarDecl)
	if scalar.Space == nil || !scalar.Space.Supported() {
		t.Fatal("the scalar function states no supported storage record")
	}
	if measure := scalar.Space.ConditionalMeasure(); measure != nil {
		t.Errorf("the scalar record states a conditional measure at %p, want none", measure)
	}
	t.Run("supported time keeps unconditional record", func(t *testing.T) {
		proved := scalar
		proved.Time = supportedTime
		space, measure := declarationSpace(proved)
		if space != scalar.Space {
			t.Errorf("space = %p, want the unconditional record itself at %p", space, scalar.Space)
		}
		if measure != nil {
			t.Errorf("measure = %v, want none for a record that states no conditional measure", measure)
		}
		if fields := spaceFields(space); len(fields) == 0 {
			t.Error("the unconditional record renders no storage fields")
		}
	})
}

// TestDeclarationSpaceSelectsLifetimeMeasure checks that the validated lifetime
// record passes the same selection guards as every other conditional proof. Its
// measure supplies the two dimensions, and a supported time, a non-function target,
// a missing allocation measure or a malformed bound declines the record.
func TestDeclarationSpaceSelectsLifetimeMeasure(t *testing.T) {
	const source = `package demo

func Copied(n, m []int) int {
	total := 0
	for range n {
		tmp := make([]int, len(m))
		total += copy(tmp, m)
	}
	return total
}
`
	result := analyzeFunctionWithSpace(t, source)
	space, measure := declarationSpace(result)
	if space != result.Space {
		t.Errorf("space = %p, want the analyzed record itself at %p", space, result.Space)
	}
	if measure != &result.Space.Additional {
		t.Fatalf("measure = %p, want the record's working bound at %p", measure, &result.Space.Additional)
	}
	if measure.Dimension.Definition != "p = len(n)" || measure.InnerDimension.Definition != "q = len(m)" {
		t.Errorf("measure dimensions = %+v and %+v, want p = len(n) and q = len(m)",
			measure.Dimension, measure.InnerDimension)
	}

	t.Run("supported time refuses the record", func(t *testing.T) {
		colliding := result
		colliding.Time = supportedTime
		if space, measure := declarationSpace(colliding); space != nil || measure != nil {
			t.Errorf("declarationSpace = (%v, %v), want neither a record nor a measure", space, measure)
		}
	})
	t.Run("non-function target refuses the record", func(t *testing.T) {
		nonFunction := result
		nonFunction.Kind = analysis.TargetStatement
		if space, measure := declarationSpace(nonFunction); space != nil || measure != nil {
			t.Errorf("declarationSpace = (%v, %v), want neither a record nor a measure", space, measure)
		}
	})
	t.Run("partial record refuses the record", func(t *testing.T) {
		partial := result
		record := *result.Space
		record.CumulativeAllocation = nil
		partial.Space = &record
		if space, measure := declarationSpace(partial); space != nil || measure != nil {
			t.Errorf("declarationSpace = (%v, %v), want neither a record nor a measure", space, measure)
		}
	})
	t.Run("malformed record refuses the record", func(t *testing.T) {
		malformed := result
		record := *result.Space
		record.Additional.Expression = ""
		malformed.Space = &record
		if space, measure := declarationSpace(malformed); space != nil || measure != nil {
			t.Errorf("declarationSpace = (%v, %v), want neither a record nor a measure", space, measure)
		}
	})
}

// appendCloneDecl is the direct append-clone spelling, the one declaration the
// analysis proves twice over: a conditional time bound and a conditional storage
// record of the same shape, stating one size and one set of conditions.
const appendCloneDecl = `package demo

func Snapshot(data []byte) []byte { return append([]byte(nil), data...) }
`

// TestDeclarationSpaceKeepsAnAppendCloneRecordBesideItsOwnTime checks the one case
// the collision rule was widened for. The append-clone declaration states a
// supported conditional time bound and a conditional storage record that rests on
// the very same size and the very same conditions, so the two claims agree and the
// record is kept beside the bound. Edit either side so it says something the other
// does not, and the agreement is gone: the record is then refused whole, which is
// the refusal the rule always made.
//
// Reasoning: the annotation states the size and the conditions once, from whichever
// of the two claims carries them. Two claims that disagree would each render their
// own, and a reader would see two sizes or two conditions for one declaration.
func TestDeclarationSpaceKeepsAnAppendCloneRecordBesideItsOwnTime(t *testing.T) {
	result := analyzeFunctionWithSpace(t, appendCloneDecl)
	if result.Name != "Snapshot" {
		t.Fatalf("the analyzed declaration is %q, want Snapshot", result.Name)
	}
	if !result.Time.Supported() {
		t.Fatal("the append clone states no time bound, so the agreement under test is not this one")
	}
	space := result.Space
	if space == nil || !space.Supported() {
		t.Fatal("the append clone states no supported storage record")
	}
	if measure := space.ConditionalMeasure(); measure == nil {
		t.Fatal("the record states no conditional measure, so the agreement is not the one under test")
	}
	if space.Output.Dimension != result.Time.Dimension {
		t.Errorf("record size = %+v, want the time bound's %+v", space.Output.Dimension, result.Time.Dimension)
	}
	if !slices.Equal(space.Output.Assumptions, result.Time.Assumptions) {
		t.Errorf("record conditions = %q, want the time bound's %q",
			space.Output.Assumptions, result.Time.Assumptions)
	}

	kept, measure := declarationSpace(result)
	if kept != space {
		t.Fatalf("space = %p, want the analyzed record itself at %p", kept, space)
	}
	if measure != &space.Output {
		t.Errorf("measure = %p, want the record's output measure at %p", measure, &space.Output)
	}
	var labels []string
	for _, field := range spaceFields(space) {
		labels = append(labels, field.Label)
	}
	if want := []string{"Additional space", "Output space", "Cumulative allocation"}; !slices.Equal(labels, want) {
		t.Errorf("fields = %v, want %v", labels, want)
	}

	t.Run("a time of another condition refuses the record", func(t *testing.T) {
		edited := result
		edited.Time = result.Time
		edited.Time.Assumptions = append(slices.Clone(result.Time.Assumptions), "the result is retained")
		if kept, measure := declarationSpace(edited); kept != nil || measure != nil {
			t.Errorf("declarationSpace = (%v, %v), want neither a record nor a measure", kept, measure)
		}
	})
	t.Run("a time of another size refuses the record", func(t *testing.T) {
		edited := result
		edited.Time = result.Time
		edited.Time.Dimension = analysis.Dimension{
			Name: "other", Symbol: "m", Definition: "m = len(other) in bytes",
		}
		if kept, measure := declarationSpace(edited); kept != nil || measure != nil {
			t.Errorf("declarationSpace = (%v, %v), want neither a record nor a measure", kept, measure)
		}
	})
	t.Run("a time carrying a second size refuses the record", func(t *testing.T) {
		edited := result
		edited.Time = result.Time
		edited.Time.InnerDimension = analysis.Dimension{
			Name: "extra", Symbol: "m", Definition: "m = len(extra) in bytes",
		}
		if kept, measure := declarationSpace(edited); kept != nil || measure != nil {
			t.Errorf("declarationSpace = (%v, %v), want neither a record nor a measure", kept, measure)
		}
	})
	t.Run("an unconditional time refuses the record", func(t *testing.T) {
		edited := result
		edited.Time = supportedTime
		if kept, measure := declarationSpace(edited); kept != nil || measure != nil {
			t.Errorf("declarationSpace = (%v, %v), want neither a record nor a measure", kept, measure)
		}
	})
}

// recursionDecl is the direct halving recursion, the one proof that states a stack measure
// beside a proved time bound.
const recursionDecl = `package demo

func Depth(n int) int {
	if n <= 1 {
		return 0
	}
	return 1 + Depth(n/2)
}
`

// TestDeclarationSpaceProjectsTheRecursionStack checks that the recursion record renders all
// three of its measures in field order beside the time bound it proves, and that a record
// which lost its stack or gained one it never proved renders nothing at all.
//
// Reasoning: the declaration summary carries every measure of one validated record or none of
// them, so a partial record must not put two fields on the page and drop the third.
func TestDeclarationSpaceProjectsTheRecursionStack(t *testing.T) {
	result := analyzeFunctionWithSpace(t, recursionDecl)
	if result.Name != "Depth" {
		t.Fatalf("the analyzed declaration is %q, want Depth", result.Name)
	}
	if !result.Time.Supported() {
		t.Fatal("the recursion states no time bound, so the collision under test is not this one")
	}
	space, measure := declarationSpace(result)
	if space != result.Space {
		t.Fatalf("space = %p, want the analyzed record itself at %p", space, result.Space)
	}
	if measure != nil {
		t.Errorf("measure = %v, want none, because every measure of this record is unconditional", measure)
	}
	if space.Stack == nil {
		t.Fatal("the recursion states no stack measure")
	}
	var labels []string
	for _, field := range spaceFields(space) {
		labels = append(labels, field.Label)
	}
	want := []string{"Additional space", "Output space", "Stack space"}
	if !slices.Equal(labels, want) {
		t.Errorf("fields = %v, want %v", labels, want)
	}

	t.Run("a missing stack renders nothing", func(t *testing.T) {
		record := *result.Space
		record.Stack = nil
		partial := result
		partial.Space = &record
		if space, _ := declarationSpace(partial); space != nil {
			t.Error("a record with no stack measure renders, so a partial record reaches the page")
		}
	})
	t.Run("a grafted stack renders nothing", func(t *testing.T) {
		grafted := analyzeFunctionWithSpace(t, scalarDecl)
		record := *grafted.Space
		record.Stack = result.Space.Stack
		mixed := grafted
		mixed.Space = &record
		if space, _ := declarationSpace(mixed); space != nil {
			t.Error("a stack measure grafted onto another proof renders")
		}
	})
}

// TestDeclarationSpaceDeclinesAStackRecordWithoutALogarithmicTime checks that the
// recursion's stack projection is declined whenever the proved time no longer supplies the
// size the stack measure is stated in. The storage measures carry no size of their own, so
// a stack field rendered against a time that states none, or states one of another size,
// growth class, or asymptotic relation, would leave a reader a size they cannot resolve.
//
// Reasoning: each case starts from the real analyzed recursion, which carries a supported
// logarithmic time over N = max(1, n) and a stack measure over the same dimension, then
// edits only the time. The projection must survive only the unedited record.
func TestDeclarationSpaceDeclinesAStackRecordWithoutALogarithmicTime(t *testing.T) {
	base := analyzeFunctionWithSpace(t, recursionDecl)
	if base.Space == nil || base.Space.Stack == nil {
		t.Fatal("the recursion states no stack measure, so the guard under test is not this one")
	}
	if !base.Time.Supported() {
		t.Fatal("the recursion states no time bound, so the guard under test is not this one")
	}

	// A supported time over the very dimension the stack measure names keeps the record.
	kept, measure := declarationSpace(base)
	if kept != base.Space || measure != nil {
		t.Fatalf("declarationSpace = (%v, %v), want the record itself and no measure", kept, measure)
	}

	constantTime := analysis.Bound{
		Kind:       analysis.Theta,
		Expression: "1",
		Growth:     analysis.GrowthConstant,
		Certainty:  analysis.CertaintyEstablished,
		Evidence:   []string{"one fixed-width scalar returned"},
	}
	otherSize := analysis.Bound{
		Kind:       analysis.Theta,
		Expression: "1 + log₂ m",
		Growth:     analysis.GrowthLogarithmic,
		Dimension:  analysis.Dimension{Name: "m", Symbol: "m", Definition: "m = max(1, m)"},
		Certainty:  analysis.CertaintyEstablished,
		Evidence:   []string{"the frames are the whole of the growth"},
	}
	otherDefinition := analysis.Bound{
		Kind:       analysis.Theta,
		Expression: "1 + log₂ N",
		Growth:     analysis.GrowthLogarithmic,
		Dimension:  analysis.Dimension{Name: "m", Symbol: "N", Definition: "N = max(1, m)"},
		Certainty:  analysis.CertaintyEstablished,
		Evidence:   []string{"the frames are the whole of the growth"},
	}
	unsupported := analysis.Bound{Kind: analysis.Unknown}
	noEvidence := analysis.Bound{
		Kind:       analysis.Theta,
		Expression: "1 + log₂ N",
		Growth:     analysis.GrowthLogarithmic,
		Dimension:  base.Time.Dimension,
		Certainty:  analysis.CertaintyEstablished,
	}
	conditional := analysis.Bound{
		Kind:        analysis.Theta,
		Expression:  "1 + log₂ N",
		Growth:      analysis.GrowthLogarithmic,
		Dimension:   base.Time.Dimension,
		Certainty:   analysis.CertaintyConditional,
		Assumptions: []string{"the frame is fixed"},
		Evidence:    []string{"the frames are the whole of the growth"},
	}

	cases := []struct {
		name  string
		clean func(analysis.Bound) analysis.Bound
	}{
		{"a zeroed time", func(analysis.Bound) analysis.Bound { return analysis.Bound{} }},
		{"a constant time", func(analysis.Bound) analysis.Bound { return constantTime }},
		{"a time over another size", func(analysis.Bound) analysis.Bound { return otherSize }},
		{"a time over a mismatched definition", func(analysis.Bound) analysis.Bound {
			return otherDefinition
		}},
		// Each of these edits exactly one field of the real bound, which is otherwise
		// the supported Θ the record renders against. An upper bound is a supported
		// relation and an unnamed numeric Kind is one this package does not have yet,
		// and neither is the exact established Θ the rule requires.
		{"an upper-bound time", func(bound analysis.Bound) analysis.Bound {
			bound.Kind = analysis.BigO
			return bound
		}},
		{"a time of an unnamed relation", func(bound analysis.Bound) analysis.Bound {
			bound.Kind = analysis.Kind(99)
			return bound
		}},
		{"an unsupported time", func(analysis.Bound) analysis.Bound { return unsupported }},
		{"a time with no evidence", func(analysis.Bound) analysis.Bound { return noEvidence }},
		{"a conditional time", func(analysis.Bound) analysis.Bound { return conditional }},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			edited := base
			edited.Time = testCase.clean(base.Time)
			if space, measure := declarationSpace(edited); space != nil || measure != nil {
				t.Errorf("declarationSpace = (%v, %v), want neither a record nor a measure: "+
					"a stack field would render against a time that no longer supplies its size", space, measure)
			}
		})
	}
}

// analyzeFunctionWithSpace loads src, analyzes it, and returns the first function
// result whose storage record the rules proved.
func analyzeFunctionWithSpace(t *testing.T, src string) analysis.Result {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("resolve the temporary root: %v", err)
	}
	path := filepath.Join(root, "decl.go")
	if err := os.WriteFile(path, []byte(src), 0o644); // #nosec G304 -- the path is the test's own fixture.
	err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	snapshots, err := source.Load([]string{path})
	if err != nil {
		t.Fatalf("load fixture: %v", err)
	}
	file := syntax.Discover(snapshots)[0]
	if !file.Complete {
		t.Fatalf("fixture did not parse completely: %v", file.Diagnostics)
	}
	report, err := analysis.Analyze(file)
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	for _, result := range report.Results {
		if result.Kind == analysis.TargetFunction && result.Space != nil && result.Space.Supported() {
			return result
		}
	}
	t.Fatal("no function result states supported storage")
	return analysis.Result{}
}
