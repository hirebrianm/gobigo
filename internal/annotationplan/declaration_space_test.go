package annotationplan

import (
	"os"
	"path/filepath"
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

// A slice clone: the analysis proves its storage and states no time, so its record
// is the conditional one the rule must refuse beside a supported time.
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

// TestDeclarationSpaceRefusesConditionalMeasureBesideSupportedTime checks the one
// guard declarationSpace holds. A storage proof carrying a conditional measure is
// refused whole when the declaration also states a supported time, because that
// bound already states the size and the condition the measures rest on and the
// storage fields would otherwise print without them. The unknown time keeps both
// the record and its measure, and an unconditional record renders beside any
// supported time.
func TestDeclarationSpaceRefusesConditionalMeasureBesideSupportedTime(t *testing.T) {
	clone := analyzeFunctionWithSpace(t, cloneDecl)
	if clone.Space == nil || !clone.Space.Supported() {
		t.Fatal("the clone states no supported storage record")
	}
	if clone.Time.Supported() {
		t.Fatal("the analyzed clone states a time bound, so the collision is not the one under test")
	}
	conditional := clone.Space.ConditionalMeasure()
	if conditional == nil {
		t.Fatal("the clone states no conditional measure, so the collision is not the one under test")
	}

	t.Run("unknown time keeps record and measure", func(t *testing.T) {
		space, measure := declarationSpace(clone)
		if space != clone.Space {
			t.Errorf("space = %p, want the record itself at %p", space, clone.Space)
		}
		if measure != conditional {
			t.Fatalf("measure = %p, want the record's own conditional measure at %p", measure, conditional)
		}
	})

	t.Run("supported time refuses the record", func(t *testing.T) {
		colliding := clone
		colliding.Time = supportedTime
		space, measure := declarationSpace(colliding)
		if space != nil || measure != nil {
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
