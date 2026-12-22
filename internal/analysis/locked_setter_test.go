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
// conditional bound under the one modeled assumption, with no measure the
// model does not prove.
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

// TestLockedSetterRefusesNearMisses lists the near misses. Every one compiles
// against real sync, so each refusal is the model's own: the declaration keeps
// its unknown bound, and the report-wide modeled flag is checked apart from the
// target assertions. Every fixture holds exactly one method, so the flag speaks
// only for this rule.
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
			// The writer pair is coherent, but the field declares
			// sync.RWMutex: no setter shape admits the read mutex yet.
			name: "an RWMutex field",
			src: atomicLoadFile(`import "sync"`,
				"type PeerSource interface{ Dial() string }",
				"type Engine struct{ peers PeerSource; mu sync.RWMutex }",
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
			// A callback is not a descriptor: the store would copy a function
			// value, which this rule does not admit.
			name: "a callback parameter",
			src: atomicLoadFile(`import "sync"`,
				"type Engine struct{ hook func() string; mu sync.Mutex }",
				"func (e *Engine) SetHook(f func() string) { e.mu.Lock(); defer e.mu.Unlock(); e.hook = f }"),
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
