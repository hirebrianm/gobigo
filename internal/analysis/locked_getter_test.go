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

// lockedGetterReadExpectedAssumption states the one modeled assumption the
// read pair earns: the writer's assumption over sync.RWMutex's RLock and
// RUnlock, with the same exclusions and no guarantees.
func lockedGetterReadExpectedAssumption() string {
	return "the import of sync was not loaded, so the model assumes the standard zero-argument RLock and " +
		"RUnlock methods of sync.RWMutex, a valid receiver and a valid mutex, and fixed Θ(1) work per successful " +
		"uncontended acquisition, deferred registration, release and field copy, excluding waiting, contention " +
		"and scheduling, and claiming no latency, no progress, no safety and no space guarantee"
}

// TestLockedGetterReadsUnderRWMutex covers the read pair beside the writer's:
// one RLock, one deferred RUnlock and one return over a sync.RWMutex field.
// Both fixtures compile against real sync, both earn the conditional bound and
// the read-mode assumption, and the lock calls and the defer keep the
// classifications the general rules already give them.
func TestLockedGetterReadsUnderRWMutex(t *testing.T) {
	t.Run("a pointer return over a read lock", func(t *testing.T) {
		src := atomicLoadFile(`import "sync"`,
			"type Item struct{ name string }",
			"type Counter struct{ item *Item; mu sync.RWMutex }",
			"func (c *Counter) Item() *Item { c.mu.RLock(); defer c.mu.RUnlock(); return c.item }")
		checkFixtureClean(t, src)
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("invalid fixture: %v", report.TypeErrors)
		}
		if !report.ModeledOperation {
			t.Error("the report does not say a modeled operation was classified")
		}
		declaration := wantResult(t, report, src, analysis.TargetFunction, "func (c *Counter) Item")
		if got := describeBound(declaration); got != conditionalBound {
			t.Errorf("function: bound = %s, want %s\n  reason: %s", got, conditionalBound, declaration.Reason)
		}
		if got := declaration.Time.Assumptions; len(got) != 1 || got[0] != lockedGetterReadExpectedAssumption() {
			t.Errorf("function: assumptions = %q, want the one read-mode assumption", got)
		}
		// The proof names the read pair and the RWMutex field, and never the
		// writer's names.
		for _, evidence := range declaration.Time.Evidence {
			if strings.Contains(evidence, "sync.Mutex") {
				t.Errorf("the declaration's evidence calls the read mutex a sync.Mutex: %q", evidence)
			}
		}
		for _, evidence := range []string{
			"declared in this file as sync.RWMutex",
			"the acquisition is the zero-argument RLock call",
			"the registration is the deferred zero-argument RUnlock call",
			"which is a valid descriptor value",
		} {
			if !contains(declaration.Time.Evidence, evidence) {
				t.Errorf("the declaration's evidence does not state %q: %q", evidence, declaration.Time.Evidence)
			}
		}
		lock := wantResult(t, report, src, analysis.TargetStatement, "c.mu.RLock()")
		wantUnknown(t, lock, "not resolved to a supported operation")
		release := wantResult(t, report, src, analysis.TargetStatement, "defer c.mu.RUnlock()")
		wantUnknown(t, release, "a defer statement's cost depends on when the deferred call runs")
		returned := wantResult(t, report, src, analysis.TargetStatement, "return c.item")
		wantLockedGetterReturn(t, declaration, returned)
	})
	t.Run("a grouped second field under an aliased import", func(t *testing.T) {
		src := atomicLoadFile("import sm \"sync\"",
			"type Counter struct {\n\tcursor string\n\tpad, mu sm.RWMutex\n}",
			"func (c *Counter) Cursor() string { c.mu.RLock(); defer c.mu.RUnlock(); return c.cursor }")
		checkFixtureClean(t, src)
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("invalid fixture: %v", report.TypeErrors)
		}
		if !report.ModeledOperation {
			t.Error("the report does not say a modeled operation was classified")
		}
		declaration := wantResult(t, report, src, analysis.TargetFunction, "func (c *Counter) Cursor")
		if got := describeBound(declaration); got != conditionalBound {
			t.Errorf("function: bound = %s, want %s\n  reason: %s", got, conditionalBound, declaration.Reason)
		}
		if got := declaration.Time.Assumptions; len(got) != 1 || got[0] != lockedGetterReadExpectedAssumption() {
			t.Errorf("function: assumptions = %q, want the one read-mode assumption", got)
		}
		if !contains(declaration.Time.Evidence, "the field mu is one direct named field") {
			t.Errorf("the declaration's evidence does not name the mutex field: %q", declaration.Time.Evidence)
		}
		for _, evidence := range declaration.Time.Evidence {
			if strings.Contains(evidence, "sync.Mutex") {
				t.Errorf("the declaration's evidence calls the read mutex a sync.Mutex: %q", evidence)
			}
		}
		returned := wantResult(t, report, src, analysis.TargetStatement, "return c.cursor")
		wantLockedGetterReturn(t, declaration, returned)
	})
}

// TestLockedGetterRefusesReadModeNearMisses lists the near misses beside the
// writer's refusals: a mixed pair, a writer pair on a read mutex, a second
// read mutex object, a missing defer, a conversion on the return and two
// aliases of one sync import. Every fixture compiles against real sync, so
// each refusal is the model's own, and the report-wide modeled flag is
// checked apart from the target assertions.
func TestLockedGetterRefusesReadModeNearMisses(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{
			// Both methods exist on sync.RWMutex, but releasing a read
			// lock requires RUnlock. Only type-check this example.
			name: "a mixed method pair",
			src: atomicLoadFile(`import "sync"`,
				"type Counter struct{ cursor string; mu sync.RWMutex }",
				"func (c *Counter) Cursor() string { c.mu.RLock(); defer c.mu.Unlock(); return c.cursor }"),
		},
		{
			// The writer pair is coherent, but the field declares
			// sync.RWMutex, so it is not the member this pair models.
			name: "a writer pair on a read mutex",
			src: atomicLoadFile(`import "sync"`,
				"type Counter struct{ cursor string; mu sync.RWMutex }",
				"func (c *Counter) Cursor() string { c.mu.Lock(); defer c.mu.Unlock(); return c.cursor }"),
		},
		{
			// Both fields are sync.RWMutex, but the release runs on the
			// second one: the two calls do not name one mutex object.
			name: "mismatched read mutex objects",
			src: atomicLoadFile(`import "sync"`,
				"type Counter struct{ cursor string; first, second sync.RWMutex }",
				"func (c *Counter) Cursor() string { c.first.RLock(); defer c.second.RUnlock(); return c.cursor }"),
		},
		{
			name: "a missing deferred release",
			src: atomicLoadFile(`import "sync"`,
				"type Counter struct{ cursor string; mu sync.RWMutex }",
				"func (c *Counter) Cursor() string { c.mu.RLock(); c.mu.RUnlock(); return c.cursor }"),
		},
		{
			name: "an explicit conversion on the return",
			src: atomicLoadFile(`import "sync"`,
				"type Counter struct{ cursor string; mu sync.RWMutex }",
				"func (c *Counter) Cursor() string { c.mu.RLock(); defer c.mu.RUnlock(); return string(c.cursor) }"),
		},
		{
			// Two aliases of one import are not one unambiguous binding,
			// even though both compile and both are used.
			name: "a duplicated sync import",
			src: atomicLoadFile("import (\n\tsm \"sync\"\n\tsync2 \"sync\"\n)",
				"type Counter struct{ cursor string; mu sync2.RWMutex }",
				"var fallback sm.Mutex",
				"func (c *Counter) Cursor() string { c.mu.RLock(); defer c.mu.RUnlock(); return c.cursor }"),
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
			wantUnknown(t, wantResult(t, report, tt.src, analysis.TargetFunction, "func (c *Counter) Cursor"),
				"is not a supported constant-time")
		})
	}
}

// lockedGetterNilGuardAssumption is the one assumption the guarded shape adds
// to the lock model: the predeclared nil is not shadowed by a declaration in
// another file of the same package, which this analysis cannot read.
func lockedGetterNilGuardAssumption() string {
	return "the predeclared nil is not shadowed by a declaration in another file of the " +
		"same package, which this analysis cannot read"
}

// lockedGetterGuardedExpectedAssumption states the modeled assumption the
// guarded shape earns beside the nil assumption: the mode's lock model scoped
// to the non-nil receiver path only.
func lockedGetterGuardedExpectedAssumption(member, lock, release string) string {
	return "the import of sync was not loaded, so the model assumes the standard zero-argument " + lock +
		" and " + release + " methods of sync." + member + ", a valid receiver and a valid mutex, and fixed Θ(1) " +
		"work per successful uncontended acquisition, deferred registration, release and field copy on the " +
		"non-nil receiver path only, excluding waiting, contention and scheduling, and claiming no latency, no " +
		"progress, no safety and no space guarantee"
}

// TestLockedGetterNilGuardedReceiver covers the one guarded shape the rule
// admits: "if e == nil { return nil }" ahead of the same three statements. Both
// orientations of the nil test, both lock modes and both admitted result kinds
// are read here. The declaration takes the conditional bound under the nil
// shadow assumption and the lock model scoped to the non-nil path only; the
// guard's own return takes the nil comparison's conditional bound and no lock
// assumption; the final return keeps the established copy; and the lock calls
// and the defer keep the classifications the general rules already give them.
func TestLockedGetterNilGuardedReceiver(t *testing.T) {
	tests := []struct {
		name        string
		src         string
		declaration string
		lock        string
		release     string
		returned    string
		assumption  string
		member      string
	}{
		{
			name: "the writer lock under a nil exit, receiver tested first",
			src: atomicLoadFile(`import "sync"`,
				"type Guard interface{ Ready() bool }",
				"type Counter struct{ guard Guard; mu sync.Mutex }",
				"func (c *Counter) Guard() Guard { if c == nil { return nil }; c.mu.Lock(); defer c.mu.Unlock(); return c.guard }"),
			declaration: "func (c *Counter) Guard",
			lock:        "c.mu.Lock()",
			release:     "defer c.mu.Unlock()",
			returned:    "return c.guard",
			assumption:  lockedGetterGuardedExpectedAssumption("Mutex", "Lock", "Unlock"),
			member:      "sync.Mutex",
		},
		{
			name: "the writer lock under a nil exit, nil tested first",
			src: atomicLoadFile(`import "sync"`,
				"type Guard interface{ Ready() bool }",
				"type Counter struct{ guard Guard; mu sync.Mutex }",
				"func (c *Counter) Guard() Guard { if nil == c { return nil }; c.mu.Lock(); defer c.mu.Unlock(); return c.guard }"),
			declaration: "func (c *Counter) Guard",
			lock:        "c.mu.Lock()",
			release:     "defer c.mu.Unlock()",
			returned:    "return c.guard",
			assumption:  lockedGetterGuardedExpectedAssumption("Mutex", "Lock", "Unlock"),
			member:      "sync.Mutex",
		},
		{
			name: "the read lock under a nil exit, receiver tested first",
			src: atomicLoadFile(`import "sync"`,
				"type Item struct{ name string }",
				"type Counter struct{ item *Item; mu sync.RWMutex }",
				"func (c *Counter) Item() *Item { if c == nil { return nil }; c.mu.RLock(); defer c.mu.RUnlock(); return c.item }"),
			declaration: "func (c *Counter) Item",
			lock:        "c.mu.RLock()",
			release:     "defer c.mu.RUnlock()",
			returned:    "return c.item",
			assumption:  lockedGetterGuardedExpectedAssumption("RWMutex", "RLock", "RUnlock"),
			member:      "sync.RWMutex",
		},
		{
			name: "the read lock under a nil exit, nil tested first",
			src: atomicLoadFile(`import "sync"`,
				"type Item struct{ name string }",
				"type Counter struct{ item *Item; mu sync.RWMutex }",
				"func (c *Counter) Item() *Item { if nil == c { return nil }; c.mu.RLock(); defer c.mu.RUnlock(); return c.item }"),
			declaration: "func (c *Counter) Item",
			lock:        "c.mu.RLock()",
			release:     "defer c.mu.RUnlock()",
			returned:    "return c.item",
			assumption:  lockedGetterGuardedExpectedAssumption("RWMutex", "RLock", "RUnlock"),
			member:      "sync.RWMutex",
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
			if !hasLimitation(report, "modeled operations contribute to conditional bounds") {
				t.Errorf("the modeled report does not state the modeled case: %v", report.Limitations)
			}
			declaration := wantResult(t, report, tt.src, analysis.TargetFunction, tt.declaration)
			if got := describeBound(declaration); got != conditionalBound {
				t.Errorf("function: bound = %s, want %s\n  reason: %s", got, conditionalBound, declaration.Reason)
			}
			if declaration.Time.Certainty != analysis.CertaintyConditional {
				t.Errorf("function: certainty = %v, want conditional", declaration.Time.Certainty)
			}
			want := []string{lockedGetterNilGuardAssumption(), tt.assumption}
			if got := declaration.Time.Assumptions; len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
				t.Errorf("function: assumptions = %q, want %q", got, want)
			}
			for _, evidence := range []string{
				"the body leads with one guard",
				"the nil path returns early and acquires nothing",
				"after the guard the body is exactly three statements",
				"only the non-nil path acquires",
				"the field mu is one direct named field",
				"declared in this file as " + tt.member,
				"identical to the one declared result",
			} {
				if !contains(declaration.Time.Evidence, evidence) {
					t.Errorf("the declaration's evidence does not state %q: %q", evidence, declaration.Time.Evidence)
				}
			}
			// The guarded method makes no whole-body three-statement claim, and its
			// reason distinguishes the early nil return from the non-nil path.
			if contains(declaration.Time.Evidence, "the entire body is exactly three statements") {
				t.Errorf("the guarded declaration claims the whole body is three statements: %q",
					declaration.Time.Evidence)
			}
			if !strings.Contains(declaration.Reason, "without acquiring anything when its receiver is nil") ||
				!strings.Contains(declaration.Reason, "otherwise acquires") {
				t.Errorf("the guarded declaration's reason does not distinguish the two paths: %q",
					declaration.Reason)
			}
			if declaration.Space != nil || declaration.Trips != nil || declaration.Cumulative != nil {
				t.Error("the declaration reports a measure the model does not prove")
			}
			// The guard's own return runs only on the nil path and acquires nothing:
			// the nil comparison's conditional bound and no lock assumption.
			guard := wantResult(t, report, tt.src, analysis.TargetStatement, "return nil")
			if got := describeBound(guard); got != conditionalBound {
				t.Errorf("guard return: bound = %s, want %s\n  reason: %s", got, conditionalBound, guard.Reason)
			}
			if guard.Time.Certainty != analysis.CertaintyConditional {
				t.Errorf("guard return: certainty = %v, want conditional", guard.Time.Certainty)
			}
			if got := guard.Time.Assumptions; len(got) != 1 || got[0] != lockedGetterNilGuardAssumption() {
				t.Errorf("guard return: assumptions = %q, want the one nil assumption and no lock assumption", got)
			}
			if !contains(guard.Time.Evidence, "the checker resolved the returned expression to the predeclared nil") {
				t.Errorf("the guard return's evidence does not state the nil resolution: %q", guard.Time.Evidence)
			}
			// The lock calls and the defer keep the classifications the general
			// rules already give them; no lock assumption reaches any statement.
			wantUnknown(t, wantResult(t, report, tt.src, analysis.TargetStatement, tt.lock),
				"not resolved to a supported operation")
			wantUnknown(t, wantResult(t, report, tt.src, analysis.TargetStatement, tt.release),
				"a defer statement's cost depends on when the deferred call runs")
			returned := wantResult(t, report, tt.src, analysis.TargetStatement, tt.returned)
			wantLockedGetterReturn(t, declaration, returned)
		})
	}
}

// TestLockedGetterNilGuardedRefusals lists the guard near misses, each isolated
// on the one shape that would otherwise qualify. Every fixture compiles against
// real sync — including the shadowed nil, whose result type keeps the guard's
// return well typed — so each refusal is the model's own: the declaration keeps
// its unknown bound, and the report-wide modeled flag is checked apart from the
// target assertions.
func TestLockedGetterNilGuardedRefusals(t *testing.T) {
	tests := []struct {
		name   string
		src    string
		anchor string
	}{
		{
			// The guard tests the receiver and returns nil exactly as the rule
			// admits, but nil is a package variable of the receiver's own type, so
			// neither side of the test is the predeclared nil and the guard's
			// return denotes that variable's storage.
			name: "a shadowed nil",
			src: atomicLoadFile(`import "sync"`,
				"type Item struct{ name string; next *Item; mu sync.Mutex }",
				"var nil *Item",
				"func (i *Item) Next() *Item { if i == nil { return nil }; i.mu.Lock(); defer i.mu.Unlock(); return i.next }"),
			anchor: "func (i *Item) Next",
		},
		{
			// The test passes the general nil rule, but it is no test of the
			// receiver at all.
			name: "another receiver guards instead of the receiver",
			src: atomicLoadFile(`import "sync"`,
				"type Item struct{ name string }",
				"type Counter struct{ item *Item; mu sync.Mutex }",
				"var probe *Counter",
				"func (c *Counter) Item() *Item { if probe == nil { return nil }; c.mu.Lock(); defer c.mu.Unlock(); return c.item }"),
			anchor: "func (c *Counter) Item",
		},
		{
			// The guard's exit hands back another pointer instead of the
			// predeclared nil.
			name: "the guard returns a nonnil fallback",
			src: atomicLoadFile(`import "sync"`,
				"type Item struct{ name string }",
				"type Counter struct{ item *Item; mu sync.Mutex }",
				"var spare *Item",
				"func (c *Counter) Item() *Item { if c == nil { return spare }; c.mu.Lock(); defer c.mu.Unlock(); return c.item }"),
			anchor: "func (c *Counter) Item",
		},
		{
			// The guard holds more than the one return, so it is no longer the
			// shape the pointer load rule proves.
			name: "the guard performs extra work",
			src: atomicLoadFile(`import "sync"`,
				"type Item struct{ name string }",
				"type Counter struct{ item *Item; mu sync.Mutex }",
				"func (c *Counter) Item() *Item { if c == nil { _ = 1; return nil }; c.mu.Lock(); defer c.mu.Unlock(); return c.item }"),
			anchor: "func (c *Counter) Item",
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
			wantUnknown(t, wantResult(t, report, tt.src, analysis.TargetFunction, tt.anchor),
				"is not a supported constant-time")
		})
	}
}

// lockedGetterBoolGuardAssumption is the one assumption a boolean guard adds
// beside the nil assumption: the predeclared boolean the early return hands
// back is not shadowed by a declaration in another file of the same package,
// which this analysis cannot read.
func lockedGetterBoolGuardAssumption(name string) string {
	return "the predeclared " + name + " is not shadowed by a declaration in another file of the " +
		"same package, which this analysis cannot read"
}

// TestLockedGetterBoolGuardedReceiver covers the boolean fallback beside the
// nil exit: "if e == nil { return true }" — or false — ahead of the same three
// statements, over a boolean result. Both predeclared values, both orientations
// of the nil test, both lock modes and a named boolean result are read here.
// The declaration takes the conditional bound under the nil shadow assumption,
// the lock model scoped to the non-nil path only and the shadow assumption of
// the one name the early return uses; the early return takes the conditional
// bound under that one assumption alone; the final return keeps the established
// copy; and the lock calls and the defer keep the classifications the general
// rules already give them.
func TestLockedGetterBoolGuardedReceiver(t *testing.T) {
	tests := []struct {
		name        string
		src         string
		declaration string
		lock        string
		release     string
		exit        string
		returned    string
		assumption  string
		member      string
		fallback    string
	}{
		{
			name: "a writer lock under a true fallback, receiver tested first",
			src: atomicLoadFile(`import "sync"`,
				"type Tracker struct{ complete bool; mu sync.Mutex }",
				"func (t *Tracker) Complete() bool { if t == nil { return true }; t.mu.Lock(); defer t.mu.Unlock(); return t.complete }"),
			declaration: "func (t *Tracker) Complete",
			lock:        "t.mu.Lock()",
			release:     "defer t.mu.Unlock()",
			exit:        "return true",
			returned:    "return t.complete",
			assumption:  lockedGetterGuardedExpectedAssumption("Mutex", "Lock", "Unlock"),
			member:      "sync.Mutex",
			fallback:    "true",
		},
		{
			name: "a writer lock under a false fallback, nil tested first",
			src: atomicLoadFile(`import "sync"`,
				"type Tracker struct{ complete bool; mu sync.Mutex }",
				"func (t *Tracker) Complete() bool { if nil == t { return false }; t.mu.Lock(); defer t.mu.Unlock(); return t.complete }"),
			declaration: "func (t *Tracker) Complete",
			lock:        "t.mu.Lock()",
			release:     "defer t.mu.Unlock()",
			exit:        "return false",
			returned:    "return t.complete",
			assumption:  lockedGetterGuardedExpectedAssumption("Mutex", "Lock", "Unlock"),
			member:      "sync.Mutex",
			fallback:    "false",
		},
		{
			name: "a read lock under a true fallback, receiver tested first",
			src: atomicLoadFile(`import "sync"`,
				"type Tracker struct{ complete bool; mu sync.RWMutex }",
				"func (t *Tracker) Complete() bool { if t == nil { return true }; t.mu.RLock(); defer t.mu.RUnlock(); return t.complete }"),
			declaration: "func (t *Tracker) Complete",
			lock:        "t.mu.RLock()",
			release:     "defer t.mu.RUnlock()",
			exit:        "return true",
			returned:    "return t.complete",
			assumption:  lockedGetterGuardedExpectedAssumption("RWMutex", "RLock", "RUnlock"),
			member:      "sync.RWMutex",
			fallback:    "true",
		},
		{
			name: "a read lock under a false fallback, nil tested first",
			src: atomicLoadFile(`import "sync"`,
				"type Tracker struct{ complete bool; mu sync.RWMutex }",
				"func (t *Tracker) Complete() bool { if nil == t { return false }; t.mu.RLock(); defer t.mu.RUnlock(); return t.complete }"),
			declaration: "func (t *Tracker) Complete",
			lock:        "t.mu.RLock()",
			release:     "defer t.mu.RUnlock()",
			exit:        "return false",
			returned:    "return t.complete",
			assumption:  lockedGetterGuardedExpectedAssumption("RWMutex", "RLock", "RUnlock"),
			member:      "sync.RWMutex",
			fallback:    "false",
		},
		{
			// The result is a named boolean, so the fallback is still the
			// predeclared true and the field carries the named type.
			name: "a named boolean result",
			src: atomicLoadFile(`import "sync"`,
				"type Done bool",
				"type Tracker struct{ complete Done; mu sync.Mutex }",
				"func (t *Tracker) Complete() Done { if t == nil { return true }; t.mu.Lock(); defer t.mu.Unlock(); return t.complete }"),
			declaration: "func (t *Tracker) Complete",
			lock:        "t.mu.Lock()",
			release:     "defer t.mu.Unlock()",
			exit:        "return true",
			returned:    "return t.complete",
			assumption:  lockedGetterGuardedExpectedAssumption("Mutex", "Lock", "Unlock"),
			member:      "sync.Mutex",
			fallback:    "true",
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
			if !hasLimitation(report, "modeled operations contribute to conditional bounds") {
				t.Errorf("the modeled report does not state the modeled case: %v", report.Limitations)
			}
			declaration := wantResult(t, report, tt.src, analysis.TargetFunction, tt.declaration)
			if got := describeBound(declaration); got != conditionalBound {
				t.Errorf("function: bound = %s, want %s\n  reason: %s", got, conditionalBound, declaration.Reason)
			}
			if declaration.Time.Certainty != analysis.CertaintyConditional {
				t.Errorf("function: certainty = %v, want conditional", declaration.Time.Certainty)
			}
			want := []string{lockedGetterNilGuardAssumption(), tt.assumption,
				lockedGetterBoolGuardAssumption(tt.fallback)}
			if got := declaration.Time.Assumptions; len(got) != 3 || got[0] != want[0] || got[1] != want[1] ||
				got[2] != want[2] {
				t.Errorf("function: assumptions = %q, want %q", got, want)
			}
			for _, evidence := range []string{
				"the body leads with one guard",
				"the nil path returns early and acquires nothing",
				"after the guard the body is exactly three statements",
				"only the non-nil path acquires",
				"the field mu is one direct named field",
				"declared in this file as " + tt.member,
				"identical to the one declared result",
			} {
				if !contains(declaration.Time.Evidence, evidence) {
					t.Errorf("the declaration's evidence does not state %q: %q", evidence, declaration.Time.Evidence)
				}
			}
			// The guard's evidence names the one predeclared boolean the early
			// return hands back, and the declaration claims no whole-body
			// three-statement shape.
			if !contains(declaration.Time.Evidence, "a return of the predeclared "+tt.fallback+" itself") {
				t.Errorf("the declaration's evidence does not name the fallback: %q", declaration.Time.Evidence)
			}
			if contains(declaration.Time.Evidence, "the entire body is exactly three statements") {
				t.Errorf("the guarded declaration claims the whole body is three statements: %q",
					declaration.Time.Evidence)
			}
			// The reason distinguishes the nil test from the boolean fallback:
			// the early return hands back the predeclared boolean, not nil.
			if !strings.Contains(declaration.Reason,
				"the method returns the predeclared "+tt.fallback+
					" without acquiring anything when its receiver is nil") ||
				!strings.Contains(declaration.Reason, "otherwise acquires") {
				t.Errorf("the guarded declaration's reason does not distinguish the two paths: %q",
					declaration.Reason)
			}
			if declaration.Space != nil || declaration.Trips != nil || declaration.Cumulative != nil {
				t.Error("the declaration reports a measure the model does not prove")
			}
			// The early return runs only on the nil path and acquires nothing:
			// the conditional bound under the one shadow assumption of the name
			// it uses, with no nil claim and no lock assumption.
			guard := wantResult(t, report, tt.src, analysis.TargetStatement, tt.exit)
			if got := describeBound(guard); got != conditionalBound {
				t.Errorf("guard return: bound = %s, want %s\n  reason: %s", got, conditionalBound, guard.Reason)
			}
			if guard.Time.Certainty != analysis.CertaintyConditional {
				t.Errorf("guard return: certainty = %v, want conditional", guard.Time.Certainty)
			}
			if got := guard.Time.Assumptions; len(got) != 1 ||
				got[0] != lockedGetterBoolGuardAssumption(tt.fallback) {
				t.Errorf("guard return: assumptions = %q, want the one boolean shadow assumption", got)
			}
			if !contains(guard.Time.Evidence,
				"the checker resolved the returned expression to the predeclared "+tt.fallback) {
				t.Errorf("the guard return's evidence does not state the resolution: %q", guard.Time.Evidence)
			}
			if contains(guard.Time.Evidence, "the checker resolved the returned expression to the predeclared nil") {
				t.Errorf("the boolean guard return claims the nil path's resolution: %q", guard.Time.Evidence)
			}
			// The lock calls and the defer keep the classifications the general
			// rules already give them; no lock assumption reaches any statement.
			wantUnknown(t, wantResult(t, report, tt.src, analysis.TargetStatement, tt.lock),
				"not resolved to a supported operation")
			wantUnknown(t, wantResult(t, report, tt.src, analysis.TargetStatement, tt.release),
				"a defer statement's cost depends on when the deferred call runs")
			returned := wantResult(t, report, tt.src, analysis.TargetStatement, tt.returned)
			wantLockedGetterReturn(t, declaration, returned)
		})
	}
}

// TestLockedGetterBoolGuardedRefusals lists the boolean guard's near misses,
// each isolated on the one shape that would otherwise qualify. Every fixture
// compiles against real sync — including the shadowed constant, whose spelling
// keeps the guard's return well typed — so each refusal is the model's own:
// the declaration keeps its unknown bound, and the report-wide modeled flag is
// checked apart from the target assertions.
func TestLockedGetterBoolGuardedRefusals(t *testing.T) {
	tests := []struct {
		name   string
		src    string
		anchor string
	}{
		{
			// The guard tests the receiver and returns a boolean exactly as
			// the rule admits, but the package declares its own true, so the
			// return denotes that constant's storage and not the predeclared
			// boolean. The clean test reads the same body without this
			// declaration: it is the control for this refusal.
			name: "a shadowed true",
			src: atomicLoadFile(`import "sync"`,
				"const true = false",
				"type Tracker struct{ complete bool; mu sync.Mutex }",
				"func (t *Tracker) Complete() bool { if t == nil { return true }; t.mu.Lock(); defer t.mu.Unlock(); return t.complete }"),
			anchor: "func (t *Tracker) Complete",
		},
		{
			// The test passes the general nil rule, but it is no test of the
			// receiver at all.
			name: "another receiver guards instead of the receiver",
			src: atomicLoadFile(`import "sync"`,
				"type Tracker struct{ complete bool; mu sync.Mutex }",
				"var probe *Tracker",
				"func (t *Tracker) Complete() bool { if probe == nil { return true }; t.mu.Lock(); defer t.mu.Unlock(); return t.complete }"),
			anchor: "func (t *Tracker) Complete",
		},
		{
			// The guard's exit hands back a named constant whose value is
			// true, so it denotes that constant's storage and not the
			// predeclared boolean: no constant expression qualifies by value.
			name: "a named constant instead of the predeclared one",
			src: atomicLoadFile(`import "sync"`,
				"const ready = true",
				"type Tracker struct{ complete bool; mu sync.Mutex }",
				"func (t *Tracker) Complete() bool { if t == nil { return ready }; t.mu.Lock(); defer t.mu.Unlock(); return t.complete }"),
			anchor: "func (t *Tracker) Complete",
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
			wantUnknown(t, wantResult(t, report, tt.src, analysis.TargetFunction, tt.anchor),
				"is not a supported constant-time")
		})
	}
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
