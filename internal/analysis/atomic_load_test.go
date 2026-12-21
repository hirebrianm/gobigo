package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

func atomicLoadExpectedAssumption() string {
	return "the import of sync/atomic was not loaded, so the model assumes the standard zero-argument Load " +
		"signature of the field's atomic type returning its matching predeclared type, a valid receiver and " +
		"fixed Θ(1) work per load, and claims no latency and no synchronization guarantee"
}

func atomicLoadFile(imports string, declarations ...string) string {
	return "package demo\n\n" + imports + "\n\n" + strings.Join(declarations, "\n\n") + "\n"
}

// These fixtures all load c.y. Each target needs its own conditional bound.
func wantAtomicLoadChain(t *testing.T, report analysis.Report, src, caller string) {
	t.Helper()
	if !report.ModeledOperation {
		t.Error("the report does not say a modeled operation was classified")
	}
	for _, target := range []struct {
		kind   analysis.TargetKind
		anchor string
	}{
		{analysis.TargetFunction, "func (c *Counter) " + caller},
		{analysis.TargetStatement, "return c.y.Load()"},
		{analysis.TargetExpression, "c.y.Load()"},
	} {
		result := wantResult(t, report, src, target.kind, target.anchor)
		if got := describeBound(result); got != conditionalBound {
			t.Errorf("%v at %q: bound = %s, want %s\n  reason: %s",
				target.kind, target.anchor, got, conditionalBound, result.Reason)
		}
		if got := result.Time.Assumptions; len(got) != 1 || got[0] != atomicLoadExpectedAssumption() {
			t.Errorf("%v at %q: assumptions = %q, want the one modeled assumption",
				target.kind, target.anchor, got)
		}
		if result.Space != nil || result.Trips != nil || result.Cumulative != nil {
			t.Errorf("%v at %q reports a measure the model does not prove", target.kind, target.anchor)
		}
	}
}

// The second field in a grouped declaration must be identified as y.
func TestAtomicLoadReport(t *testing.T) {
	const src = `package demo

import "sync/atomic"

type Counter struct{ x, y atomic.Uint64 }

func (c *Counter) Count() uint64 { return c.y.Load() }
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
		{kind: analysis.TargetFunction, name: "Count", anchor: "func (c *Counter) Count",
			bound: conditionalBound, certainty: analysis.CertaintyConditional, assumptions: 1,
			reason: "the method loads one direct atomic field of its receiver"},
		{kind: analysis.TargetStatement, anchor: "return c.y.Load()",
			bound: conditionalBound, certainty: analysis.CertaintyConditional, assumptions: 1,
			reason: "the return hands back the one fixed-size load"},
		{kind: analysis.TargetExpression, anchor: "c.y.Load()",
			bound: conditionalBound, certainty: analysis.CertaintyConditional, assumptions: 1,
			reason: "call of the modeled Load method of sync/atomic.Uint64"},
	})
	if !report.ModeledOperation {
		t.Error("the report does not say a modeled operation was classified")
	}
	if !hasLimitation(report, "modeled operations contribute to conditional bounds") {
		t.Errorf("the modeled report does not state the modeled case: %v", report.Limitations)
	}
	wantAtomicLoadChain(t, report, src, "Count")
	declaration := declarationOf(t, report, "Count")
	for _, evidence := range []string{
		"the declaration of Count is a non-generic method with one pointer receiver",
		"the field y is declared in this file as sync/atomic.Uint64",
		"the result type uint64 is the predeclared type the Load method of sync/atomic.Uint64 returns",
	} {
		if !contains(declaration.Time.Evidence, evidence) {
			t.Errorf("the declaration's evidence does not state %q: %q", evidence, declaration.Time.Evidence)
		}
	}
	returned := wantResult(t, report, src, analysis.TargetStatement, "return c.y.Load()")
	if !contains(returned.Time.Evidence, "the receiver and the field are the checker's own objects") {
		t.Errorf("the return's evidence does not state the field identity: %q", returned.Time.Evidence)
	}
	call := wantResult(t, report, src, analysis.TargetExpression, "c.y.Load()")
	for _, evidence := range []string{
		"the checker bound the qualifier of the field's declared type to the package this file imports as sync/atomic",
		"given a valid receiver, the atomic field is at a fixed offset and its Load method returns one fixed-size scalar",
		"the call is Load with no arguments and no ellipsis",
	} {
		if !contains(call.Time.Evidence, evidence) {
			t.Errorf("the call's evidence does not state %q: %q", evidence, call.Time.Evidence)
		}
	}
}

func TestAtomicLoadCoversTheAtomicTypes(t *testing.T) {
	tests := []struct {
		name   string
		atomic string
		result string
	}{
		{"bool", "Bool", "bool"},
		{"int32", "Int32", "int32"},
		{"int64", "Int64", "int64"},
		{"uint32", "Uint32", "uint32"},
		{"uint64", "Uint64", "uint64"},
		{"uintptr", "Uintptr", "uintptr"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := atomicLoadFile(`import "sync/atomic"`,
				"type Counter struct{ y atomic."+tt.atomic+" }",
				"func (c *Counter) Count() "+tt.result+" { return c.y.Load() }")
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			wantAtomicLoadChain(t, report, src, "Count")
			declaration := declarationOf(t, report, "Count")
			evidence := "the result type " + tt.result + " is the predeclared type the Load method of sync/atomic." +
				tt.atomic + " returns"
			if !contains(declaration.Time.Evidence, evidence) {
				t.Errorf("the declaration's evidence does not state %q: %q", evidence, declaration.Time.Evidence)
			}
		})
	}
	t.Run("explicit import alias", func(t *testing.T) {
		src := atomicLoadFile(`import at "sync/atomic"`,
			"type Counter struct{ y at.Uint64 }",
			"func (c *Counter) Count() uint64 { return c.y.Load() }")
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("invalid fixture: %v", report.TypeErrors)
		}
		wantAtomicLoadChain(t, report, src, "Count")
	})
}

// Malformed inputs have a local type error. The compilerInvalid cases
// need loaded imports to expose the error. Other cases compile.
func TestAtomicLoadRefusesShapesOutsideTheModel(t *testing.T) {
	tests := []struct {
		name            string
		src             string
		anchor          string
		malformed       bool
		compilerInvalid bool
		declReason      string
	}{
		{
			name: "a promoted field",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Inner struct{ y atomic.Uint64 }",
				"type Outer struct{ Inner }",
				"func (c *Outer) Count() uint64 { return c.y.Load() }"),
			anchor: "c.y.Load()",
		},
		{
			name: "an embedded atomic field",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Counter struct{ atomic.Uint64 }",
				"func (c *Counter) Count() uint64 { return c.Uint64.Load() }"),
			anchor: "c.Uint64.Load()",
		},
		{
			name: "a value receiver",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Counter struct{ y atomic.Uint64 }",
				"func (c Counter) Count() uint64 { return c.y.Load() }"),
			anchor: "c.y.Load()",
		},
		{
			name: "a named result",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Counter struct{ y atomic.Uint64 }",
				"func (c *Counter) Count() (value uint64) { return c.y.Load() }"),
			anchor: "c.y.Load()",
		},
		{
			name: "a result that does not match the field",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Counter struct{ y atomic.Uint64 }",
				"func (c *Counter) Count() int32 { return c.y.Load() }"),
			anchor:          "c.y.Load()",
			compilerInvalid: true,
		},
		{
			name: "a parameter",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Counter struct{ y atomic.Uint64 }",
				"func (c *Counter) Count(n int) uint64 { return c.y.Load() }"),
			anchor: "c.y.Load()",
		},
		{
			name: "a second statement",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Counter struct{ y atomic.Uint64 }",
				"func (c *Counter) Count() uint64 { v := c.y.Load(); return v }"),
			anchor: "c.y.Load()",
		},
		{
			name: "an argument",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Counter struct{ y atomic.Uint64 }",
				"func (c *Counter) Count() uint64 { return c.y.Load(1) }"),
			anchor:          "c.y.Load(1)",
			compilerInvalid: true,
		},
		{
			name: "another operation",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Counter struct{ y atomic.Uint64 }",
				"func (c *Counter) Count() uint64 { return c.y.Add(1) }"),
			anchor: "c.y.Add(1)",
		},
		{
			name: "a generic method",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Counter struct{ y atomic.Uint64 }",
				"func (c *Counter) Count[T any]() uint64 { return c.y.Load() }"),
			anchor:     "c.y.Load()",
			declReason: "is generic",
		},
		{
			name: "a generic receiver type",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Counter[T any] struct{ y atomic.Uint64 }",
				"func (c *Counter[T]) Count() uint64 { return c.y.Load() }"),
			anchor: "c.y.Load()",
		},
		{
			// The blank name declares nothing a caller can name, so no invocation
			// of the accessor can bind to it and the model refuses it.
			name: "a blank method name",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Counter struct{ y atomic.Uint64 }",
				"func (c *Counter) _() uint64 { return c.y.Load() }"),
			anchor: "c.y.Load()",
		},
		{
			name: "a field of another package's qualifier",
			src: atomicLoadFile("import (\n\t\"strings\"\n\t\"sync/atomic\"\n)",
				"var _ atomic.Bool",
				"type Counter struct{ y strings.Uint64 }",
				"func (c *Counter) Count() uint64 { return c.y.Load() }"),
			anchor:          "c.y.Load()",
			compilerInvalid: true,
		},
		{
			// The lookalike compiles for real: it declares its own Load and the
			// struct holds one real atomic field beside it, so the refusal is the
			// field's declared type and nothing the compiler could say.
			name: "a local lookalike with its own Load",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Mirror struct{ value uint64 }",
				"type Counter struct{ y Mirror; z atomic.Uint64 }",
				"func (m *Mirror) Load() uint64 { return m.value }",
				"func (c *Counter) Count() uint64 { return c.y.Load() }"),
			anchor: "c.y.Load()",
		},
		{
			name: "a field of a plain type",
			src: atomicLoadFile(`import "sync/atomic"`,
				"var _ atomic.Bool",
				"type Counter struct{ y uint64 }",
				"func (c *Counter) Count() uint64 { return c.y.Load() }"),
			anchor:    "c.y.Load()",
			malformed: true,
		},
		{
			name: "an undefined receiver type",
			src: atomicLoadFile(`import "sync/atomic"`,
				"var _ atomic.Bool",
				"func (c *Missing) Count() uint64 { return c.y.Load() }"),
			anchor:    "c.y.Load()",
			malformed: true,
		},
		{
			name: "an invalid struct spec",
			src: atomicLoadFile(`import "sync/atomic"`,
				"type Counter struct{ y atomic.Uint64; y atomic.Uint64 }",
				"func (c *Counter) Count() uint64 { return c.y.Load() }"),
			anchor:    "c.y.Load()",
			malformed: true,
		},
		{
			name: "a duplicate sync/atomic import",
			src: atomicLoadFile("import (\n\t\"sync/atomic\"\n\tat \"sync/atomic\"\n)",
				"var _ at.Bool",
				"type Counter struct{ y atomic.Uint64 }",
				"func (c *Counter) Count() uint64 { return c.y.Load() }"),
			anchor: "c.y.Load()",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if tt.malformed {
				if !report.IllTyped || len(report.TypeErrors) == 0 {
					t.Fatalf("the malformed fixture should be ill typed, but is not: %v", report.TypeErrors)
				}
			}
			if tt.compilerInvalid {
				// The isolated checker loads no signature to reject this against,
				// so a diagnostic here would be a defect of the fixture's own
				// rather than the shape the case is about.
				if report.IllTyped {
					t.Fatalf("the compiler-invalid fixture carries an isolated diagnostic: %v", report.TypeErrors)
				}
			} else if !tt.malformed && report.IllTyped {
				t.Fatalf("the valid fixture is not well typed: %v", report.TypeErrors)
			}
			call := findResult(t, report, tt.src, analysis.TargetExpression, tt.anchor)
			if call == nil {
				t.Fatalf("the report holds no expression result at %q", tt.anchor)
			}
			wantUnknown(t, *call, "not resolved to a supported operation")
			// Every refused fixture declares its method on a receiver named c, so
			// that anchor is the declaration whose bound the model refused.
			reason := tt.declReason
			if reason == "" {
				reason = "is not a supported constant-time"
			}
			wantUnknown(t, wantResult(t, report, tt.src, analysis.TargetFunction, "func (c "), reason)
			if report.ModeledOperation {
				t.Error("the report says a modeled operation was classified for a refused accessor")
			}
			if strings.Contains(strings.Join(report.Limitations, "\n"), "modeled operations contribute to conditional bounds") {
				t.Errorf("the limitation claims a modeled exception for a refused accessor: %v", report.Limitations)
			}
		})
	}
}
