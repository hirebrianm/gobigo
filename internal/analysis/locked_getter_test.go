package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

func lockedGetterExpectedAssumption() string {
	return "the import of sync was not loaded, so the model assumes the standard zero-argument Lock and " +
		"Unlock methods of sync.Mutex, a valid receiver and a valid mutex, and fixed Θ(1) work per successful " +
		"uncontended acquisition, deferred registration, release and field copy, excluding waiting, contention " +
		"and scheduling, and claiming no latency, no progress, no safety and no space guarantee"
}

// lockedGetterBase declares the struct and method the default fixture reads,
// around one import specification the callers supply.
func lockedGetterBase(imports string) string {
	return atomicLoadFile(imports,
		"type Counter struct{ cursor string; mu sync.Mutex }",
		"func (c *Counter) Cursor() string { c.mu.Lock(); defer c.mu.Unlock(); return c.cursor }")
}

// TestLockedGetterReport reads the whole success shape: the declaration takes
// the one conditional bound under the one modeled assumption, the report flags
// the modeled operation, and the two lock calls and the defer keep the
// classifications the general rules already give them.
func TestLockedGetterReport(t *testing.T) {
	src := lockedGetterBase(`import "sync"`)
	checkFixtureClean(t, src)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	if !report.ModeledOperation {
		t.Error("the report does not say a modeled operation was classified")
	}
	if !hasLimitation(report, "modeled operations contribute to conditional bounds") {
		t.Errorf("the modeled report does not state the modeled case: %v", report.Limitations)
	}
	declaration := wantResult(t, report, src, analysis.TargetFunction, "func (c *Counter) Cursor")
	if got := describeBound(declaration); got != conditionalBound {
		t.Errorf("function: bound = %s, want %s\n  reason: %s", got, conditionalBound, declaration.Reason)
	}
	if declaration.Time.Certainty != analysis.CertaintyConditional {
		t.Errorf("function: certainty = %v, want conditional", declaration.Time.Certainty)
	}
	if got := declaration.Time.Assumptions; len(got) != 1 || got[0] != lockedGetterExpectedAssumption() {
		t.Errorf("function: assumptions = %q, want the one modeled assumption", got)
	}
	if declaration.Space != nil || declaration.Trips != nil || declaration.Cumulative != nil {
		t.Error("the declaration reports a measure the model does not prove")
	}
	for _, evidence := range []string{
		"the declaration of Cursor is a non-generic method with one pointer receiver",
		"the entire body is exactly three statements",
		"the field mu is one direct named field of the receiver",
		"declared in this file as sync.Mutex",
		"the acquisition is the zero-argument Lock call",
		"the registration is the deferred zero-argument Unlock call",
		"performed before the deferred release runs",
		"identical to the one declared result",
	} {
		if !contains(declaration.Time.Evidence, evidence) {
			t.Errorf("the declaration's evidence does not state %q: %q", evidence, declaration.Time.Evidence)
		}
	}
	// The lock calls and the defer keep the classifications the general rules
	// already give them; this rule claims nothing about them.
	lock := wantResult(t, report, src, analysis.TargetStatement, "c.mu.Lock()")
	wantUnknown(t, lock, "not resolved to a supported operation")
	release := wantResult(t, report, src, analysis.TargetStatement, "defer c.mu.Unlock()")
	wantUnknown(t, release, "a defer statement's cost depends on when the deferred call runs")
	returned := wantResult(t, report, src, analysis.TargetStatement, "return c.cursor")
	wantLockedGetterReturn(t, declaration, returned)
}

// wantLockedGetterReturn asserts what the copy alone earns on the return
// statement: an established Θ(1) under no assumption, on evidence that names
// neither the mutex nor the unloaded import and repeats none of the
// declaration's proof. The declaration keeps the conditional bound and the one
// modeled assumption beside it.
func wantLockedGetterReturn(t *testing.T, declaration, closing analysis.Result) {
	t.Helper()
	if got := describeBound(closing); got != establishedBound {
		t.Errorf("return: bound = %s, want %s\n  reason: %s", got, establishedBound, closing.Reason)
	}
	if closing.Time.Certainty != analysis.CertaintyEstablished {
		t.Errorf("return: certainty = %v, want established", closing.Time.Certainty)
	}
	if got := closing.Time.Assumptions; len(got) != 0 {
		t.Errorf("return: assumptions = %q, want none: the copy rests on no unloaded import", got)
	}
	for _, evidence := range []string{
		"one direct field of the receiver",
		"copies that one field as a fixed-size value",
		"the declaration's own bound charges them",
	} {
		if !contains(closing.Time.Evidence, evidence) {
			t.Errorf("the return's evidence does not state %q: %q", evidence, closing.Time.Evidence)
		}
	}
	for _, evidence := range closing.Time.Evidence {
		if strings.Contains(evidence, "sync") || strings.Contains(evidence, "the field mu") {
			t.Errorf("the return's evidence rests on the mutex the model assumes: %q", evidence)
		}
		if contains(declaration.Time.Evidence, evidence) {
			t.Errorf("the return repeats the declaration's evidence %q instead of stating its own", evidence)
		}
	}
}

// TestLockedGetterCoversFieldAndImportForms reads the two shapes the rule
// admits beside the default: the mutex as the second name of a grouped field
// declaration, and the sync import under an alias. Both fixtures compile
// against real sync and both earn the same conditional bound.
func TestLockedGetterCoversFieldAndImportForms(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{
			name: "the mutex is the second name of a grouped declaration",
			src: atomicLoadFile(`import "sync"`,
				"type Counter struct {\n\tcursor string\n\tpad, mu sync.Mutex\n}",
				"func (c *Counter) Cursor() string { c.mu.Lock(); defer c.mu.Unlock(); return c.cursor }"),
		},
		{
			name: "an aliased sync import",
			src: atomicLoadFile(`import sm "sync"`,
				"type Counter struct{ cursor string; mu sm.Mutex }",
				"func (c *Counter) Cursor() string { c.mu.Lock(); defer c.mu.Unlock(); return c.cursor }"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkFixtureClean(t, tt.src)
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			if !report.ModeledOperation {
				t.Error("the report does not say a modeled operation was classified")
			}
			declaration := wantResult(t, report, tt.src, analysis.TargetFunction, "func (c *Counter) Cursor")
			if got := describeBound(declaration); got != conditionalBound {
				t.Errorf("function: bound = %s, want %s\n  reason: %s", got, conditionalBound, declaration.Reason)
			}
			if got := declaration.Time.Assumptions; len(got) != 1 || got[0] != lockedGetterExpectedAssumption() {
				t.Errorf("function: assumptions = %q, want the one modeled assumption", got)
			}
			if !contains(declaration.Time.Evidence, "the field mu is one direct named field") {
				t.Errorf("the declaration's evidence does not name the mutex field: %q",
					declaration.Time.Evidence)
			}
			returned := wantResult(t, report, tt.src, analysis.TargetStatement, "return c.cursor")
			wantLockedGetterReturn(t, declaration, returned)
		})
	}
}

// TestLockedGetterReturnsANamedScalar covers the one admitted result kind the
// general return rule leaves unknown here: a named scalar field. The fixture
// compiles against real sync, so the declaration keeps the conditional bound
// and the return still earns the established copy. The declaration's evidence
// names the scalar it read rather than calling it a descriptor.
func TestLockedGetterReturnsANamedScalar(t *testing.T) {
	src := atomicLoadFile(`import "sync"`,
		"type Count int",
		"type Counter struct{ total Count; mu sync.Mutex }",
		"func (c *Counter) Total() Count { c.mu.Lock(); defer c.mu.Unlock(); return c.total }")
	checkFixtureClean(t, src)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	if !report.ModeledOperation {
		t.Error("the report does not say a modeled operation was classified")
	}
	declaration := wantResult(t, report, src, analysis.TargetFunction, "func (c *Counter) Total")
	if got := describeBound(declaration); got != conditionalBound {
		t.Errorf("function: bound = %s, want %s\n  reason: %s", got, conditionalBound, declaration.Reason)
	}
	if got := declaration.Time.Assumptions; len(got) != 1 || got[0] != lockedGetterExpectedAssumption() {
		t.Errorf("function: assumptions = %q, want the one modeled assumption", got)
	}
	if !contains(declaration.Time.Evidence, "which is one fixed-width scalar copied as a single value") {
		t.Errorf("the declaration's evidence does not name the scalar result: %q", declaration.Time.Evidence)
	}
	for _, evidence := range declaration.Time.Evidence {
		if strings.Contains(evidence, "valid descriptor value") {
			t.Errorf("the declaration's evidence calls the scalar result a descriptor: %q", evidence)
		}
	}
	returned := wantResult(t, report, src, analysis.TargetStatement, "return c.total")
	wantLockedGetterReturn(t, declaration, returned)
}

// TestLockedGetterRefusesShapesOutsideTheModel lists the near misses. Every
// one compiles against real sync, so each refusal is the model's own: the
// declaration keeps its unknown bound, and the report-wide modeled flag is
// checked apart from the target assertions.
func TestLockedGetterRefusesShapesOutsideTheModel(t *testing.T) {
	tests := []struct {
		name   string
		anchor string
		src    string
	}{
		{
			name: "a named result",
			src: atomicLoadFile(`import "sync"`,
				"type Counter struct{ cursor string; mu sync.Mutex }",
				"func (c *Counter) Cursor() (value string) { c.mu.Lock(); defer c.mu.Unlock(); return c.cursor }"),
		},
		{
			// Both fields are sync.Mutex, but the release runs on the second
			// one: the two calls do not name one mutex object.
			name: "mismatched mutex objects",
			src: atomicLoadFile(`import "sync"`,
				"type Counter struct{ cursor string; first, second sync.Mutex }",
				"func (c *Counter) Cursor() string { c.first.Lock(); defer c.second.Unlock(); return c.cursor }"),
		},
		{
			name: "a promoted mutex field",
			src: atomicLoadFile(`import "sync"`,
				"type Inner struct{ mu sync.Mutex }",
				"type Counter struct{ Inner; cursor string }",
				"func (c *Counter) Cursor() string { c.mu.Lock(); defer c.mu.Unlock(); return c.cursor }"),
		},
		{
			// The lookalike compiles for real: the local type declares its own
			// Lock and Unlock, so the refusal is the field's declared type.
			name: "a fake lock",
			src: atomicLoadFile(`import "sync"`,
				"type fakeLock struct{}",
				"func (f *fakeLock) Lock() {}",
				"func (f *fakeLock) Unlock() {}",
				"var pool sync.Mutex",
				"type Counter struct{ cursor string; mu fakeLock }",
				"func (c *Counter) Cursor() string { c.mu.Lock(); defer c.mu.Unlock(); return c.cursor }"),
		},
		{
			name: "another returned base",
			src: atomicLoadFile(`import "sync"`,
				"type Counter struct{ cursor string; mu sync.Mutex }",
				"var fallback Counter",
				"func (c *Counter) Cursor() string { c.mu.Lock(); defer c.mu.Unlock(); return fallback.cursor }"),
		},
		{
			// The blank name declares nothing a caller can name, so no
			// invocation of the getter can bind to it and the model refuses it.
			name:   "a blank method",
			anchor: "func (c *Counter) _",
			src: atomicLoadFile(`import "sync"`,
				"type Counter struct{ cursor string; mu sync.Mutex }",
				"func (c *Counter) _() string { c.mu.Lock(); defer c.mu.Unlock(); return c.cursor }"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkFixtureClean(t, tt.src)
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped {
				t.Fatalf("the valid fixture is not well typed: %v", report.TypeErrors)
			}
			if report.ModeledOperation {
				t.Error("the report says a modeled operation was classified for a refused getter")
			}
			if hasLimitation(report, "modeled operations contribute to conditional bounds") {
				t.Errorf("the limitation claims a modeled exception for a refused getter: %v", report.Limitations)
			}
			anchor := tt.anchor
			if anchor == "" {
				anchor = "func (c *Counter) Cursor"
			}
			wantUnknown(t, wantResult(t, report, tt.src, analysis.TargetFunction, anchor),
				"is not a supported constant-time")
		})
	}
}
