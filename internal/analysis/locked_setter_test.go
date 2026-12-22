package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// lockedSetterBase declares the struct and method the default fixture reads,
// around one import specification the callers supply.
func lockedSetterBase(imports string) string {
	return atomicLoadFile(imports,
		"type PeerSource interface{ Dial() string }",
		"type Engine struct{ peers PeerSource; mu sync.Mutex }",
		"func (e *Engine) SetPeerSource(p PeerSource) { e.mu.Lock(); defer e.mu.Unlock(); e.peers = p }")
}

// wantLockedSetterDeclaration asserts what the declaration earns: the one
// conditional bound under the one modeled assumption the writer's sync.Mutex
// field carries, with no measure the model does not prove. The exclusive pair
// over sync.RWMutex carries a wider assumption and checks it inline, beside
// the getter's read-mode test.
func wantLockedSetterDeclaration(t *testing.T, report analysis.Report, src, anchor string) analysis.Result {
	t.Helper()
	declaration := wantResult(t, report, src, analysis.TargetFunction, anchor)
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
	return declaration
}

// wantLockedSetterAssignment asserts what the assignment earns on its own: an
// established Θ(1) under no assumption, on evidence that names neither the
// mutex nor the unloaded import. The assignment's proof is independent of the
// mutex model the declaration carries.
func wantLockedSetterAssignment(t *testing.T, report analysis.Report, src, anchor string) {
	t.Helper()
	assign := wantResult(t, report, src, analysis.TargetStatement, anchor)
	if got := describeBound(assign); got != establishedBound {
		t.Errorf("assignment: bound = %s, want %s\n  reason: %s", got, establishedBound, assign.Reason)
	}
	if len(assign.Time.Assumptions) != 0 {
		t.Errorf("assignment: assumptions = %q, want none: the store rests on no unloaded import",
			assign.Time.Assumptions)
	}
	for _, evidence := range assign.Time.Evidence {
		if strings.Contains(evidence, "sync") || strings.Contains(evidence, "the field mu") {
			t.Errorf("the assignment's evidence rests on the mutex the model assumes: %q", evidence)
		}
	}
}

// TestLockedSetterReport reads the whole success shape: the declaration takes
// the one conditional bound under the one modeled assumption, the report flags
// the modeled operation, the assignment earns the established bound on its own
// store-only proof, and the two lock calls and the defer keep the
// classifications the general rules already give them.
func TestLockedSetterReport(t *testing.T) {
	src := lockedSetterBase(`import "sync"`)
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
	declaration := wantLockedSetterDeclaration(t, report, src, "func (e *Engine) SetPeerSource")
	for _, evidence := range []string{
		"the declaration of SetPeerSource is a non-generic method with one pointer receiver",
		"one named parameter and no results",
		"the entire body is exactly three statements",
		"the field mu is one direct named field of the receiver",
		"declared in this file as sync.Mutex",
		"the acquisition is the zero-argument Lock call",
		"the registration is the deferred zero-argument Unlock call",
		"descriptor parameter",
		"performed before the deferred release runs",
	} {
		if !contains(declaration.Time.Evidence, evidence) {
			t.Errorf("the declaration's evidence does not state %q: %q", evidence, declaration.Time.Evidence)
		}
	}
	// The evidence is specific to the store: it claims no copy-out and says
	// nothing about any getter.
	for _, evidence := range declaration.Time.Evidence {
		if strings.Contains(evidence, "return") || strings.Contains(evidence, "getter") {
			t.Errorf("the declaration's evidence makes a copy-out or getter claim: %q", evidence)
		}
	}
	wantLockedSetterAssignment(t, report, src, "e.peers = p")
	// The lock calls and the defer keep the classifications the general rules
	// already give them; this rule claims nothing about them.
	lock := wantResult(t, report, src, analysis.TargetStatement, "e.mu.Lock()")
	wantUnknown(t, lock, "not resolved to a supported operation")
	release := wantResult(t, report, src, analysis.TargetStatement, "defer e.mu.Unlock()")
	wantUnknown(t, release, "a defer statement's cost depends on when the deferred call runs")
}

// TestLockedSetterCoversDescriptorAndFieldForms reads the descriptor kinds the
// rule admits beside the default — string, slice and pointer parameters — plus
// the mutex as the second name of a grouped field declaration and the sync
// import under an alias. Every fixture compiles against real sync, and every
// one earns the same conditional declaration bound and the established
// assignment bound.
func TestLockedSetterCoversDescriptorAndFieldForms(t *testing.T) {
	tests := []struct {
		name   string
		assign string
		src    string
	}{
		{
			name:   "a string parameter",
			assign: "e.peers = s",
			src: atomicLoadFile(`import "sync"`,
				"type Engine struct{ peers string; mu sync.Mutex }",
				"func (e *Engine) SetPeerSource(s string) { e.mu.Lock(); defer e.mu.Unlock(); e.peers = s }"),
		},
		{
			name:   "a slice parameter",
			assign: "e.peers = addrs",
			src: atomicLoadFile(`import "sync"`,
				"type Engine struct{ peers []string; mu sync.Mutex }",
				"func (e *Engine) SetPeerSource(addrs []string) { e.mu.Lock(); defer e.mu.Unlock(); e.peers = addrs }"),
		},
		{
			name:   "a pointer parameter",
			assign: "e.cfg = c",
			src: atomicLoadFile(`import "sync"`,
				"type Config struct{ N int }",
				"type Engine struct{ cfg *Config; mu sync.Mutex }",
				"func (e *Engine) SetConfig(c *Config) { e.mu.Lock(); defer e.mu.Unlock(); e.cfg = c }"),
		},
		{
			name:   "the mutex is the second name of a grouped declaration",
			assign: "e.peers = p",
			src: atomicLoadFile(`import "sync"`,
				"type PeerSource interface{ Dial() string }",
				"type Engine struct {\n\tpeers PeerSource\n\tpad, mu sync.Mutex\n}",
				"func (e *Engine) SetPeerSource(p PeerSource) { e.mu.Lock(); defer e.mu.Unlock(); e.peers = p }"),
		},
		{
			name:   "an aliased sync import",
			assign: "e.peers = p",
			src: atomicLoadFile(`import sm "sync"`,
				"type PeerSource interface{ Dial() string }",
				"type Engine struct{ peers PeerSource; mu sm.Mutex }",
				"func (e *Engine) SetPeerSource(p PeerSource) { e.mu.Lock(); defer e.mu.Unlock(); e.peers = p }"),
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
			declaration := wantLockedSetterDeclaration(t, report, tt.src, "func (e *Engine) Set")
			if !contains(declaration.Time.Evidence, "the field mu is one direct named field") {
				t.Errorf("the declaration's evidence does not name the mutex field: %q",
					declaration.Time.Evidence)
			}
			wantLockedSetterAssignment(t, report, tt.src, tt.assign)
		})
	}
}

// lockedSetterRWExclusiveExpectedAssumption states the one modeled assumption
// the exclusive pair over sync.RWMutex earns: the writer's wording over
// RWMutex's Lock and Unlock, plus the explicit waiting clause, because an
// exclusive Unlock can wake many waiting readers at once.
func lockedSetterRWExclusiveExpectedAssumption() string {
	return "the import of sync was not loaded, so the model assumes the standard zero-argument Lock and " +
		"Unlock methods of sync.RWMutex, a valid receiver and a valid mutex, no reader and no writer waiting " +
		"through the release, although an exclusive Unlock can wake many readers at once, and fixed Θ(1) work " +
		"per successful uncontended acquisition, deferred registration, release and field store, excluding " +
		"wakeup, waiting, contention and scheduling, and claiming no latency, no progress, no safety and no " +
		"space guarantee"
}

// TestLockedSetterWritesUnderRWMutex covers the exclusive pair over a
// sync.RWMutex field beside the writer's: one Lock, one deferred Unlock and
// one store of a named interface parameter. Both fixtures compile against real
// sync, both earn the conditional bound and the read/write-mode assumption,
// the lock calls and the defer keep the classifications the general rules
// already give them, and the assignment earns the established bound on its own
// store-only proof.
func TestLockedSetterWritesUnderRWMutex(t *testing.T) {
	t.Run("an interface parameter over an exclusive lock", func(t *testing.T) {
		src := atomicLoadFile(`import "sync"`,
			"type PeerSource interface{ Dial() string }",
			"type Engine struct{ peers PeerSource; mu sync.RWMutex }",
			"func (e *Engine) SetPeerSource(p PeerSource) { e.mu.Lock(); defer e.mu.Unlock(); e.peers = p }")
		checkFixtureClean(t, src)
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("invalid fixture: %v", report.TypeErrors)
		}
		if !report.ModeledOperation {
			t.Error("the report does not say a modeled operation was classified")
		}
		declaration := wantResult(t, report, src, analysis.TargetFunction, "func (e *Engine) SetPeerSource")
		if got := describeBound(declaration); got != conditionalBound {
			t.Errorf("function: bound = %s, want %s\n  reason: %s", got, conditionalBound, declaration.Reason)
		}
		if declaration.Time.Certainty != analysis.CertaintyConditional {
			t.Errorf("function: certainty = %v, want conditional", declaration.Time.Certainty)
		}
		if got := declaration.Time.Assumptions; len(got) != 1 ||
			got[0] != lockedSetterRWExclusiveExpectedAssumption() {
			t.Errorf("function: assumptions = %q, want the one read/write-mode assumption", got)
		}
		if declaration.Space != nil || declaration.Trips != nil || declaration.Cumulative != nil {
			t.Error("the declaration reports a measure the model does not prove")
		}
		// The proof names the exclusive pair and the RWMutex field, and never
		// the writer's member.
		for _, evidence := range declaration.Time.Evidence {
			if strings.Contains(evidence, "sync.Mutex") {
				t.Errorf("the declaration's evidence calls the RWMutex field a sync.Mutex: %q", evidence)
			}
		}
		for _, evidence := range []string{
			"the field mu is one direct named field of the receiver",
			"declared in this file as sync.RWMutex",
			"the acquisition is the zero-argument Lock call",
			"the registration is the deferred zero-argument Unlock call",
			"performed before the deferred release runs",
		} {
			if !contains(declaration.Time.Evidence, evidence) {
				t.Errorf("the declaration's evidence does not state %q: %q", evidence, declaration.Time.Evidence)
			}
		}
		// The lock calls and the defer keep the classifications the general
		// rules already give them; this rule claims nothing about them.
		lock := wantResult(t, report, src, analysis.TargetStatement, "e.mu.Lock()")
		wantUnknown(t, lock, "not resolved to a supported operation")
		release := wantResult(t, report, src, analysis.TargetStatement, "defer e.mu.Unlock()")
		wantUnknown(t, release, "a defer statement's cost depends on when the deferred call runs")
		wantLockedSetterAssignment(t, report, src, "e.peers = p")
	})
	t.Run("a grouped second field under an aliased import", func(t *testing.T) {
		src := atomicLoadFile(`import sm "sync"`,
			"type PeerSource interface{ Dial() string }",
			"type Engine struct {\n\tpeers PeerSource\n\tpad, mu sm.RWMutex\n}",
			"func (e *Engine) SetPeerSource(p PeerSource) { e.mu.Lock(); defer e.mu.Unlock(); e.peers = p }")
		checkFixtureClean(t, src)
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("invalid fixture: %v", report.TypeErrors)
		}
		if !report.ModeledOperation {
			t.Error("the report does not say a modeled operation was classified")
		}
		declaration := wantResult(t, report, src, analysis.TargetFunction, "func (e *Engine) SetPeerSource")
		if got := describeBound(declaration); got != conditionalBound {
			t.Errorf("function: bound = %s, want %s\n  reason: %s", got, conditionalBound, declaration.Reason)
		}
		if got := declaration.Time.Assumptions; len(got) != 1 ||
			got[0] != lockedSetterRWExclusiveExpectedAssumption() {
			t.Errorf("function: assumptions = %q, want the one read/write-mode assumption", got)
		}
		if !contains(declaration.Time.Evidence, "the field mu is one direct named field") {
			t.Errorf("the declaration's evidence does not name the mutex field: %q",
				declaration.Time.Evidence)
		}
		for _, evidence := range declaration.Time.Evidence {
			if strings.Contains(evidence, "sync.Mutex") {
				t.Errorf("the declaration's evidence calls the RWMutex field a sync.Mutex: %q", evidence)
			}
		}
		wantLockedSetterAssignment(t, report, src, "e.peers = p")
	})
}

// wantLockedSetterCallbackDeclaration asserts what a callback declaration
// earns: the conditional bound under the mode's lock assumption beside the
// function-copy assumption, in that order, with no descriptor claim and no
// measure the model does not prove. The lock assumption is the mode's own,
// passed by the caller, because the writer and the exclusive read/write pair
// word it differently.
func wantLockedSetterCallbackDeclaration(t *testing.T, report analysis.Report, src, anchor,
	lockAssumption string) analysis.Result {
	t.Helper()
	declaration := wantResult(t, report, src, analysis.TargetFunction, anchor)
	if got := describeBound(declaration); got != conditionalBound {
		t.Errorf("function: bound = %s, want %s\n  reason: %s", got, conditionalBound, declaration.Reason)
	}
	if declaration.Time.Certainty != analysis.CertaintyConditional {
		t.Errorf("function: certainty = %v, want conditional", declaration.Time.Certainty)
	}
	if got := declaration.Time.Assumptions; len(got) != 2 || got[0] != lockAssumption ||
		got[1] != importedCallbackCopyAssumption() {
		t.Errorf("function: assumptions = %q, want the lock assumption beside the copy assumption", got)
	}
	if declaration.Space != nil || declaration.Trips != nil || declaration.Cumulative != nil {
		t.Error("the declaration reports a measure the model does not prove")
	}
	for _, evidence := range declaration.Time.Evidence {
		if strings.Contains(evidence, "descriptor") {
			t.Errorf("the declaration's evidence makes a descriptor claim on a callback: %q", evidence)
		}
	}
	if !strings.Contains(declaration.Reason, "stores one callback parameter") ||
		strings.Contains(declaration.Reason, "descriptor") {
		t.Errorf("the declaration's reason does not state the callback store: %q", declaration.Reason)
	}
	return declaration
}

// wantLockedSetterCallbackAssignment asserts what a callback assignment earns
// on its own: the conditional bound under the copy assumption alone, since the
// store's own proof never rests on the mutex model. The evidence states the
// copy, never an invocation, and names neither the mutex nor the unloaded
// import.
func wantLockedSetterCallbackAssignment(t *testing.T, report analysis.Report, src, anchor string) {
	t.Helper()
	assign := wantResult(t, report, src, analysis.TargetStatement, anchor)
	if got := describeBound(assign); got != conditionalBound {
		t.Errorf("assignment: bound = %s, want %s\n  reason: %s", got, conditionalBound, assign.Reason)
	}
	if assign.Time.Certainty != analysis.CertaintyConditional {
		t.Errorf("assignment: certainty = %v, want conditional", assign.Time.Certainty)
	}
	if got := assign.Time.Assumptions; len(got) != 1 || got[0] != importedCallbackCopyAssumption() {
		t.Errorf("assignment: assumptions = %q, want the copy assumption alone", got)
	}
	for _, evidence := range assign.Time.Evidence {
		if strings.Contains(evidence, "sync") || strings.Contains(evidence, "the field mu") {
			t.Errorf("the assignment's evidence rests on the mutex the model assumes: %q", evidence)
		}
		if strings.Contains(evidence, "descriptor") {
			t.Errorf("the assignment's evidence makes a descriptor claim on a callback: %q", evidence)
		}
	}
	if !contains(assign.Time.Evidence, "the store copies the existing function value itself and never invokes it") {
		t.Errorf("the assignment's evidence does not state the copy: %q", assign.Time.Evidence)
	}
}

// TestLockedSetterStoresCallbacks covers the callback form: an
// already-created function value stored into one direct field of the same
// signature under the exclusive lock. The declaration carries the mode's lock
// assumption beside the copy assumption, and the assignment carries the copy
// assumption alone; neither claims an invocation, a synchronization guarantee
// beyond the lock, or a descriptor copy. Both fixtures compile against real
// sync.
func TestLockedSetterStoresCallbacks(t *testing.T) {
	t.Run("a grouped callback parameter over an exclusive RWMutex lock", func(t *testing.T) {
		src := atomicLoadFile(`import "sync"`,
			"type Machine struct{ hook func(prev, next, reason string); mu sync.RWMutex }",
			"func (m *Machine) SetTransitionHook(hook func(prev, next, reason string)) { m.mu.Lock(); defer m.mu.Unlock(); m.hook = hook }")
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
		declaration := wantLockedSetterCallbackDeclaration(t, report, src,
			"func (m *Machine) SetTransitionHook", lockedSetterRWExclusiveExpectedAssumption())
		for _, evidence := range []string{
			"the entire body is exactly three statements",
			"the field mu is one direct named field of the receiver",
			"declared in this file as sync.RWMutex",
			"the acquisition is the zero-argument Lock call",
			"the registration is the deferred zero-argument Unlock call",
			"the assignment stores the method's own callback parameter into one other direct field of the receiver",
			"the store copies the existing function value itself and never invokes it",
			"performed before the deferred release runs",
		} {
			if !contains(declaration.Time.Evidence, evidence) {
				t.Errorf("the declaration's evidence does not state %q: %q", evidence, declaration.Time.Evidence)
			}
		}
		// The proof names the exclusive pair and the RWMutex field, and never
		// the writer's member.
		for _, evidence := range declaration.Time.Evidence {
			if strings.Contains(evidence, "sync.Mutex") {
				t.Errorf("the declaration's evidence calls the RWMutex field a sync.Mutex: %q", evidence)
			}
		}
		// The lock calls and the defer keep the classifications the general
		// rules already give them; this rule claims nothing about them.
		lock := wantResult(t, report, src, analysis.TargetStatement, "m.mu.Lock()")
		wantUnknown(t, lock, "not resolved to a supported operation")
		release := wantResult(t, report, src, analysis.TargetStatement, "defer m.mu.Unlock()")
		wantUnknown(t, release, "a defer statement's cost depends on when the deferred call runs")
		wantLockedSetterCallbackAssignment(t, report, src, "m.hook = hook")
	})
	t.Run("a named callback type over a sync.Mutex", func(t *testing.T) {
		src := atomicLoadFile(`import "sync"`,
			"type Hook func(int) bool",
			"type Engine struct{ hook Hook; mu sync.Mutex }",
			"func (e *Engine) SetHook(h Hook) { e.mu.Lock(); defer e.mu.Unlock(); e.hook = h }")
		checkFixtureClean(t, src)
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("invalid fixture: %v", report.TypeErrors)
		}
		if !report.ModeledOperation {
			t.Error("the report does not say a modeled operation was classified")
		}
		declaration := wantLockedSetterCallbackDeclaration(t, report, src,
			"func (e *Engine) SetHook", lockedGetterExpectedAssumption())
		if !contains(declaration.Time.Evidence, "the field mu is one direct named field") {
			t.Errorf("the declaration's evidence does not name the mutex field: %q", declaration.Time.Evidence)
		}
		if !contains(declaration.Time.Evidence, "declared in this file as sync.Mutex") {
			t.Errorf("the declaration's evidence does not name the mutex member: %q", declaration.Time.Evidence)
		}
		wantLockedSetterCallbackAssignment(t, report, src, "e.hook = h")
	})
}

// TestLockedSetterRefusesNearMisses lists the near misses. Every one compiles
// against the real standard library, so each refusal is the model's own: the
// declaration keeps its unknown bound, and the report-wide modeled flag is
// checked apart from the target assertions. Every fixture holds exactly one
// method, so the flag speaks only for this rule.
func TestLockedSetterRefusesNearMisses(t *testing.T) {
	tests := []struct {
		name   string
		anchor string
		src    string
	}{
		{
			// Both fields are sync.Mutex, but the release runs on the second
			// one: the two calls do not name one mutex object.
			name: "mismatched mutex objects",
			src: atomicLoadFile(`import "sync"`,
				"type PeerSource interface{ Dial() string }",
				"type Engine struct{ peers PeerSource; first, second sync.Mutex }",
				"func (e *Engine) SetPeerSource(p PeerSource) { e.first.Lock(); defer e.second.Unlock(); e.peers = p }"),
		},
		{
			// The store reads another object, not the method's own parameter.
			name: "a wrong source",
			src: atomicLoadFile(`import "sync"`,
				"type PeerSource interface{ Dial() string }",
				"type Engine struct{ peers PeerSource; mu sync.Mutex }",
				"var fallback PeerSource",
				"func (e *Engine) SetPeerSource(p PeerSource) { e.mu.Lock(); defer e.mu.Unlock(); e.peers = fallback }"),
		},
		{
			name: "a promoted mutex field",
			src: atomicLoadFile(`import "sync"`,
				"type PeerSource interface{ Dial() string }",
				"type Inner struct{ mu sync.Mutex }",
				"type Engine struct{ Inner; peers PeerSource }",
				"func (e *Engine) SetPeerSource(p PeerSource) { e.mu.Lock(); defer e.mu.Unlock(); e.peers = p }"),
		},
		{
			// The blank name declares nothing a caller can name, so no
			// invocation of the setter can bind to it and the model refuses it.
			name:   "a blank method",
			anchor: "func (e *Engine) _",
			src: atomicLoadFile(`import "sync"`,
				"type PeerSource interface{ Dial() string }",
				"type Engine struct{ peers PeerSource; mu sync.Mutex }",
				"func (e *Engine) _(p PeerSource) { e.mu.Lock(); defer e.mu.Unlock(); e.peers = p }"),
		},
		{
			// The read pair is valid Go on a sync.RWMutex and the store is
			// well formed, but the setter admits only the exclusive Lock and
			// Unlock pair.
			name: "a read pair over an RWMutex",
			src: atomicLoadFile(`import "sync"`,
				"type PeerSource interface{ Dial() string }",
				"type Engine struct{ peers PeerSource; mu sync.RWMutex }",
				"func (e *Engine) SetPeerSource(p PeerSource) { e.mu.RLock(); defer e.mu.RUnlock(); e.peers = p }"),
		},
		{
			// All four methods exist on sync.RWMutex, but releasing an
			// exclusive lock with RUnlock is not the pair this proof holds.
			name: "a mixed method pair",
			src: atomicLoadFile(`import "sync"`,
				"type PeerSource interface{ Dial() string }",
				"type Engine struct{ peers PeerSource; mu sync.RWMutex }",
				"func (e *Engine) SetPeerSource(p PeerSource) { e.mu.Lock(); defer e.mu.RUnlock(); e.peers = p }"),
		},
		{
			// Both fields are sync.RWMutex, but the release runs on the
			// second one: the two calls do not name one mutex object.
			name: "mismatched read mutex objects",
			src: atomicLoadFile(`import "sync"`,
				"type PeerSource interface{ Dial() string }",
				"type Engine struct{ peers PeerSource; first, second sync.RWMutex }",
				"func (e *Engine) SetPeerSource(p PeerSource) { e.first.Lock(); defer e.second.Unlock(); e.peers = p }"),
		},
		{
			// Two aliases of one import are not one unambiguous binding,
			// even though both compile and both are used.
			name: "a duplicated sync import",
			src: atomicLoadFile("import (\n\tsm \"sync\"\n\tsync2 \"sync\"\n)",
				"type PeerSource interface{ Dial() string }",
				"type Engine struct{ peers PeerSource; mu sync2.RWMutex }",
				"var fallback sm.Mutex",
				"func (e *Engine) SetPeerSource(p PeerSource) { e.mu.Lock(); defer e.mu.Unlock(); e.peers = p }"),
		},
		{
			// The lookalike compiles for real: the local type declares its
			// own Lock and Unlock, so the refusal is the field's declared
			// type, which is no sync member.
			name: "a fake lock",
			src: atomicLoadFile(`import "sync"`,
				"type PeerSource interface{ Dial() string }",
				"type fakeMutex struct{}",
				"func (m *fakeMutex) Lock() {}",
				"func (m *fakeMutex) Unlock() {}",
				"var pool sync.Mutex",
				"type Engine struct{ peers PeerSource; mu fakeMutex }",
				"func (e *Engine) SetPeerSource(p PeerSource) { e.mu.Lock(); defer e.mu.Unlock(); e.peers = p }"),
		},
		{
			// The calls run on another object's mutex, not on a direct field
			// of this method's receiver.
			name: "a mutex of another receiver",
			src: atomicLoadFile(`import "sync"`,
				"type PeerSource interface{ Dial() string }",
				"type Engine struct{ peers PeerSource; mu sync.Mutex }",
				"var other Engine",
				"func (e *Engine) SetPeerSource(p PeerSource) { other.mu.Lock(); defer other.mu.Unlock(); e.peers = p }"),
		},
		{
			// A variadic callback is well typed, but the ellipsis leaves the
			// call unsettled, so the signature is not one the copy proof
			// covers.
			name: "a variadic callback",
			src: atomicLoadFile(`import "sync"`,
				"type Engine struct{ hook func(string, ...string); mu sync.Mutex }",
				"func (e *Engine) SetHook(hook func(string, ...string)) { e.mu.Lock(); defer e.mu.Unlock(); e.hook = hook }"),
		},
		{
			// The fixture compiles against the real strings package, but the
			// isolated checker loads no import, so the result member keeps no
			// type and the signature is not one the copy proof covers.
			name: "a callback whose result the checker cannot resolve",
			src: atomicLoadFile("import (\n\t\"strings\"\n\t\"sync\"\n)",
				"type Engine struct{ now func() strings.Reader; mu sync.Mutex }",
				"func (e *Engine) SetClock(r func() strings.Reader) { e.mu.Lock(); defer e.mu.Unlock(); e.now = r }"),
		},
		{
			// The store reads the result of a call, not the parameter
			// itself: the field and the parameter are one type and the lock
			// is right, so the only defect is the run, which this rule does
			// not admit.
			name: "a call instead of the store",
			src: atomicLoadFile(`import "sync"`,
				"type Engine struct{ hook func() string; mu sync.Mutex }",
				"func fallback() func() string { return nil }",
				"func (e *Engine) SetHook(hook func() string) { e.mu.Lock(); defer e.mu.Unlock(); e.hook = fallback() }"),
		},
		{
			// The read pair is valid Go on a sync.RWMutex and the callback is
			// well typed, but the setter admits only the exclusive pair.
			name: "a callback under a read pair",
			src: atomicLoadFile(`import "sync"`,
				"type Engine struct{ hook func() string; mu sync.RWMutex }",
				"func (e *Engine) SetHook(hook func() string) { e.mu.RLock(); defer e.mu.RUnlock(); e.hook = hook }"),
		},
		{
			// The store writes another object's field: the destination is
			// no direct field of this method's receiver, even though the
			// field, the parameter and the lock are all right.
			name: "a mismatched field object",
			src: atomicLoadFile(`import "sync"`,
				"type Engine struct{ hook func() string; mu sync.Mutex }",
				"var other Engine",
				"func (e *Engine) SetHook(hook func() string) { e.mu.Lock(); defer e.mu.Unlock(); other.hook = hook }"),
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
				t.Error("the report says a modeled operation was classified for a refused setter")
			}
			if hasLimitation(report, "modeled operations contribute to conditional bounds") {
				t.Errorf("the limitation claims a modeled exception for a refused setter: %v", report.Limitations)
			}
			anchor := tt.anchor
			if anchor == "" {
				anchor = "func (e *Engine) Set"
			}
			wantUnknown(t, wantResult(t, report, tt.src, analysis.TargetFunction, anchor),
				"is not a supported constant-time")
		})
	}
}
