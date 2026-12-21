package analysis_test

import (
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

func atomicAddExpectedAssumption() string {
	return "the import of sync/atomic was not loaded, so the model assumes the standard one-argument Add " +
		"signature of the field's atomic type, a valid receiver and fixed Θ(1) work per add, and claims no " +
		"latency and no synchronization guarantee"
}

// atomicAddCallResult returns the one expression result at an anchor. The
// statement and the call of a bare call statement start at the same position,
// so findResult cannot tell the two apart there.
func atomicAddCallResult(t *testing.T, report analysis.Report, src, anchor string) analysis.Result {
	t.Helper()
	line, column := positionOf(t, src, anchor)
	for _, result := range report.Results {
		if result.Kind == analysis.TargetExpression &&
			result.Target.Range.Start.Line == line && result.Target.Range.Start.Column == column {
			return result
		}
	}
	t.Fatalf("the report holds no expression result at %q", anchor)
	return analysis.Result{}
}

// These fixtures all increment c.y. Each target needs its own conditional bound.
func wantAtomicAddChain(t *testing.T, report analysis.Report, src, caller string) {
	t.Helper()
	if !report.ModeledOperation {
		t.Error("the report does not say a modeled operation was classified")
	}
	declaration := wantResult(t, report, src, analysis.TargetFunction, "func (c *Counter) "+caller)
	statement := wantResult(t, report, src, analysis.TargetStatement, "c.y.Add(1)")
	call := atomicAddCallResult(t, report, src, "c.y.Add(1)")
	for _, result := range []analysis.Result{declaration, statement, call} {
		if got := describeBound(result); got != conditionalBound {
			t.Errorf("%v: bound = %s, want %s\n  reason: %s", result.Kind, got, conditionalBound, result.Reason)
		}
		if got := result.Time.Assumptions; len(got) != 1 || got[0] != atomicAddExpectedAssumption() {
			t.Errorf("%v: assumptions = %q, want the one modeled assumption", result.Kind, got)
		}
		if result.Space != nil || result.Trips != nil || result.Cumulative != nil {
			t.Errorf("%v reports a measure the model does not prove", result.Kind)
		}
	}
}

// The second field in a grouped declaration must be identified as y.
func TestAtomicAddReport(t *testing.T) {
	const src = `package demo

import "sync/atomic"

type Counter struct{ x, y atomic.Uint64 }

func (c *Counter) Bump() { c.y.Add(1) }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	checkResults(t, report, src, []want{
		{kind: analysis.TargetStatement, anchor: "import ",
			bound: boundUnknown, reason: "import declaration"},
		{kind: analysis.TargetStatement, anchor: "type Counter",
			bound: boundUnknown, reason: "introduces a type"},
		{kind: analysis.TargetFunction, name: "Bump", anchor: "func (c *Counter) Bump",
			bound: conditionalBound, certainty: analysis.CertaintyConditional, assumptions: 1,
			reason: "the method increments one direct atomic field"},
		{kind: analysis.TargetStatement, anchor: "c.y.Add(1)",
			bound: conditionalBound, certainty: analysis.CertaintyConditional, assumptions: 1,
			reason: "the statement performs the one fixed-size unit increment"},
		{kind: analysis.TargetExpression, anchor: "c.y.Add(1)",
			bound: conditionalBound, certainty: analysis.CertaintyConditional, assumptions: 1,
			reason: "call of the modeled Add method of sync/atomic.Uint64"},
	})
	if !report.ModeledOperation {
		t.Error("the report does not say a modeled operation was classified")
	}
	if !hasLimitation(report, "modeled operations contribute to conditional bounds") {
		t.Errorf("the modeled report does not state the modeled case: %v", report.Limitations)
	}
	wantAtomicAddChain(t, report, src, "Bump")
	declaration := declarationOf(t, report, "Bump")
	for _, evidence := range []string{
		"the declaration of Bump is a non-generic method with one pointer receiver",
		"the field y is declared in this file as sync/atomic.Uint64",
		"the one argument is the literal 1",
	} {
		if !contains(declaration.Time.Evidence, evidence) {
			t.Errorf("the declaration's evidence does not state %q: %q", evidence, declaration.Time.Evidence)
		}
	}
	statement := wantResult(t, report, src, analysis.TargetStatement, "c.y.Add(1)")
	if !contains(statement.Time.Evidence, "the receiver and the field are the checker's own objects") {
		t.Errorf("the statement's evidence does not state the field identity: %q", statement.Time.Evidence)
	}
	call := atomicAddCallResult(t, report, src, "c.y.Add(1)")
	for _, evidence := range []string{
		"the checker bound the qualifier of the field's declared type to the package this file imports as sync/atomic",
		"given a valid receiver, the atomic field is at a fixed offset and its Add method adds one fixed-size scalar",
		"the call is Add with the literal argument 1 and no ellipsis",
	} {
		if !contains(call.Time.Evidence, evidence) {
			t.Errorf("the call's evidence does not state %q: %q", evidence, call.Time.Evidence)
		}
	}
}

func TestAtomicAddCoversTheAtomicTypes(t *testing.T) {
	tests := []struct {
		name   string
		atomic string
	}{
		{"int32", "Int32"},
		{"int64", "Int64"},
		{"uint32", "Uint32"},
		{"uint64", "Uint64"},
		{"uintptr", "Uintptr"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := atomicLoadFile(`import "sync/atomic"`,
				"type Counter struct{ y atomic."+tt.atomic+" }",
				"func (c *Counter) Bump() { c.y.Add(1) }")
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			wantAtomicAddChain(t, report, src, "Bump")
			call := atomicAddCallResult(t, report, src, "c.y.Add(1)")
			evidence := "the selection names y at the receiver's own field index, and its object is the field " +
				"definition this file declares as sync/atomic." + tt.atomic
			if !contains(call.Time.Evidence, evidence) {
				t.Errorf("the call's evidence does not state %q: %q", evidence, call.Time.Evidence)
			}
		})
	}
	t.Run("explicit import alias", func(t *testing.T) {
		src := atomicLoadFile(`import at "sync/atomic"`,
			"type Counter struct{ y at.Uint64 }",
			"func (c *Counter) Bump() { c.y.Add(1) }")
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("invalid fixture: %v", report.TypeErrors)
		}
		wantAtomicAddChain(t, report, src, "Bump")
	})
}

// The near misses all compile. The refusal is the model's own, so each fixture
// asserts only the target the shape is about.
func TestAtomicAddRefusesShapesOutsideTheModel(t *testing.T) {
	tests := []struct {
		name   string
		src    string
		anchor string
	}{
		{
			// The lookalike compiles for real: it declares its own Add and the
			// struct holds one real atomic field beside it, so the refusal is the
			// field's declared type and nothing the compiler could say.
			name: "a local type with its own Add",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Mirror struct{ value uint64 }",
				"func (m *Mirror) Add(delta uint64) { m.value += delta }",
				"type Counter struct{ y Mirror; z atomic.Uint64 }",
				"func (c *Counter) Bump() { c.y.Add(1) }"),
			anchor: "c.y.Add(1)",
		},
		{
			name: "a promoted field",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Inner struct{ y atomic.Uint64 }",
				"type Outer struct{ Inner }",
				"func (c *Outer) Bump() { c.y.Add(1) }"),
			anchor: "c.y.Add(1)",
		},
		{
			name: "a delta of two",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Counter struct{ y atomic.Uint64 }",
				"func (c *Counter) Bump() { c.y.Add(2) }"),
			anchor: "c.y.Add(2)",
		},
		{
			name: "another object's field",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Counter struct{ y atomic.Uint64 }",
				"var shared Counter",
				"func (c *Counter) Bump() { shared.y.Add(1) }"),
			anchor: "shared.y.Add(1)",
		},
		{
			name: "a pointer field",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Counter struct{ y *atomic.Uint64 }",
				"func (c *Counter) Bump() { c.y.Add(1) }"),
			anchor: "c.y.Add(1)",
		},
		{
			name: "an alias of the atomic type",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Counter64 = atomic.Uint64",
				"type Counter struct{ y Counter64 }",
				"func (c *Counter) Bump() { c.y.Add(1) }"),
			anchor: "c.y.Add(1)",
		},
		{
			name: "a field of another package's qualifier",
			src: atomicLoadFile("import (\n\t\"sync/atomic\"\n\t\"time\"\n)",
				"var _ atomic.Uint64",
				"type Counter struct{ y time.Time }",
				"func (c *Counter) Bump() { c.y.Add(1) }"),
			anchor: "c.y.Add(1)",
		},
		{
			name: "a value receiver",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Counter struct{ y atomic.Uint64 }",
				"func (c Counter) Bump() { c.y.Add(1) }"),
			anchor: "c.y.Add(1)",
		},
		{
			name: "an embedded atomic field",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Counter struct{ atomic.Uint64 }",
				"func (c *Counter) Bump() { c.Uint64.Add(1) }"),
			anchor: "c.Uint64.Add(1)",
		},
		{
			name: "a second statement",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Counter struct{ y atomic.Uint64 }",
				"func (c *Counter) Bump() { c.y.Add(1); c.y.Add(1) }"),
			anchor: "c.y.Add(1)",
		},
		{
			name: "a parameter",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Counter struct{ y atomic.Uint64 }",
				"func (c *Counter) Bump(delta uint64) { c.y.Add(delta) }"),
			anchor: "c.y.Add(delta)",
		},
		{
			name: "a computed argument",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Counter struct{ y atomic.Uint64 }",
				"func (c *Counter) Bump() { c.y.Add(1 + 0) }"),
			anchor: "c.y.Add(1 + 0)",
		},
		{
			name: "a duplicate sync/atomic import",
			src: atomicLoadFile("import (\n\t\"sync/atomic\"\n\tat \"sync/atomic\"\n)",
				"var _ at.Uint64",
				"type Counter struct{ y atomic.Uint64 }",
				"func (c *Counter) Bump() { c.y.Add(1) }"),
			anchor: "c.y.Add(1)",
		},
		{
			// The blank name declares nothing a caller can name, so no invocation
			// of the increment can bind to it and the model refuses it.
			name: "a blank method name",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Counter struct{ y atomic.Uint64 }",
				"func (c *Counter) _() { c.y.Add(1) }"),
			anchor: "c.y.Add(1)",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped {
				t.Fatalf("the valid fixture is not well typed: %v", report.TypeErrors)
			}
			call := atomicAddCallResult(t, report, tt.src, tt.anchor)
			wantUnknown(t, call, "not resolved to a supported operation")
			// Every refused fixture declares its method on a receiver named c, so
			// that anchor is the declaration whose bound the model refused.
			wantUnknown(t, wantResult(t, report, tt.src, analysis.TargetFunction, "func (c "),
				"is not a supported constant-time")
			if report.ModeledOperation {
				t.Error("the report says a modeled operation was classified for a refused increment")
			}
		})
	}
}

// Both fixtures are invalid Go: atomic.Bool has no Add method, and the
// ellipsis call spreads the literal 1, which is not a slice. The isolated
// checker loads no signature to reject them against, so it reports no
// diagnostic; the model still refuses both.
func TestAtomicAddRefusesBoolAndSpread(t *testing.T) {
	tests := []struct {
		name   string
		src    string
		anchor string
	}{
		{
			name: "atomic.Bool has no Add",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Counter struct{ y atomic.Bool }",
				"func (c *Counter) Bump() { c.y.Add(1) }"),
			anchor: "c.y.Add(1)",
		},
		{
			name: "a spread argument",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Counter struct{ y atomic.Uint64 }",
				"func (c *Counter) Bump() { c.y.Add(1 ...) }"),
			anchor: "c.y.Add(1 ...)",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped {
				t.Fatalf("the isolated checker does not load the import, so it reports no diagnostic: %v",
					report.TypeErrors)
			}
			call := atomicAddCallResult(t, report, tt.src, tt.anchor)
			wantUnknown(t, call, "not resolved to a supported operation")
			wantUnknown(t, wantResult(t, report, tt.src, analysis.TargetFunction, "func (c "),
				"is not a supported constant-time")
			if report.ModeledOperation {
				t.Error("the report says a modeled operation was classified for a refused increment")
			}
		})
	}
}
