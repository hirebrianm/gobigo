package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The callback fixtures below are checked well typed before the rule is asked
// anything: a fixture the checker refuses would prove nothing about the rule.
// Each fixture is self-contained, so an anchor resolves to exactly one
// statement.

// callbackForbidden is what a callback setter proof must never claim: no word
// about allocation, safety, retention, concurrency, closures, or a guarantee.
// Storing a callback is a copy of an existing value; the proof says nothing
// about running one.
var callbackForbidden = []string{"allocat", "safe", "retain", "concurren", "closure", "guarantee"}

// TestCallbackSetterDirect covers the plain assignment body for callback
// shapes: a named callback type, an anonymous function type, an alias, a
// callback with neither parameter nor result, and callbacks carrying scalars,
// descriptors and named results. The declaration and the assignment it covers
// both take the conditional bound on the copy assumption, and the proof claims
// the copy of an existing value only.
func TestCallbackSetterDirect(t *testing.T) {
	tests := []struct {
		src    string
		name   string
		fn     string
		anchor string
	}{
		{
			src: `package demo

type Hook func(int) bool

type Worker struct{ hook Hook }

func (w *Worker) Install(h Hook) { w.hook = h }
`,
			name:   "named callback type",
			fn:     "Install",
			anchor: "w.hook = h",
		},
		{
			src: `package demo

type Worker struct{ hook func(int) bool }

func (w *Worker) Install(h func(int) bool) { w.hook = h }
`,
			name:   "anonymous function type",
			fn:     "Install",
			anchor: "w.hook = h",
		},
		{
			src: `package demo

type Handler = func(int) bool

type Worker struct{ handler Handler }

func (w *Worker) Attach(h Handler) { w.handler = h }
`,
			name:   "alias",
			fn:     "Attach",
			anchor: "w.handler = h",
		},
		{
			src: `package demo

type Ping func()

type Worker struct{ ping Ping }

func (w *Worker) Run(p Ping) { w.ping = p }
`,
			name:   "no parameter and no result",
			fn:     "Run",
			anchor: "w.ping = p",
		},
		{
			src: `package demo

type Calc func(a int, label string) (total int, err error)

type Worker struct{ calc Calc }

func (w *Worker) SetCalc(c Calc) { w.calc = c }
`,
			name:   "named results",
			fn:     "SetCalc",
			anchor: "w.calc = c",
		},
		{
			src: `package demo

type Config struct{ N int }

type Loader func(cfg *Config) []byte

type Worker struct{ load Loader }

func (w *Worker) SetLoad(l Loader) { w.load = l }
`,
			name:   "descriptor parameter and result",
			fn:     "SetLoad",
			anchor: "w.load = l",
		},
		{
			src: `package demo

type Loader interface{ Load() }

type Scanner func(counts map[string]int) Loader

type Worker struct{ scan Scanner }

func (w *Worker) SetScan(s Scanner) { w.scan = s }
`,
			name:   "map parameter and interface result",
			fn:     "SetScan",
			anchor: "w.scan = s",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkGuardReturn(t, tt.src, tt.fn, conditionalBound, 1)
			checkGuardProof(t, tt.src, tt.fn,
				[]string{"copies the existing function value", "never invokes", "direct field of the receiver"},
				callbackForbidden)
			report, _ := analyzeSource(t, tt.src)
			declaration := declarationOf(t, report, tt.fn)
			if len(declaration.Time.Assumptions) != 1 ||
				!strings.Contains(declaration.Time.Assumptions[0], "function value") {
				t.Errorf("%s assumptions = %v", tt.fn, declaration.Time.Assumptions)
			}
			if carriesAForeignFact(declaration) {
				t.Errorf("the declaration carried foreign facts: %+v", declaration)
			}
			assign := wantResult(t, report, tt.src, analysis.TargetStatement, tt.anchor)
			if got := describeBound(assign); got != conditionalBound {
				t.Errorf("%s's assignment: bound = %s, want %s\n  reason: %s",
					tt.fn, got, conditionalBound, assign.Reason)
			}
			if len(assign.Time.Assumptions) != 1 ||
				!strings.Contains(assign.Time.Assumptions[0], "function value") {
				t.Errorf("%s's assignment assumptions = %v", tt.fn, assign.Time.Assumptions)
			}
			if carriesAForeignFact(assign) {
				t.Errorf("the assignment carried foreign facts: %+v", assign)
			}
		})
	}
}

// TestCallbackSetterScopes pins the scope of the callback proof on every target
// a body produces. The declaration and the one assignment it covers carry the
// conditional bound; every other target keeps its own result: the guard
// statement stays unknown, the nil comparison stays unknown — the general nil
// rule does not admit function comparisons and this rule does not change that
// — and the bare exit keeps its own established bound.
func TestCallbackSetterScopes(t *testing.T) {
	tests := []struct {
		src         string
		name        string
		fn          string
		assumptions int
		guard       string
		compare     string
		exit        string
	}{
		{
			src: `package demo

type Hook func(int) bool

type Worker struct{ hook Hook }

func (w *Worker) Store(h Hook) { w.hook = h }
`,
			name:        "direct",
			fn:          "Store",
			assumptions: 1,
		},
		{
			src: `package demo

type Hook func(int) bool

type Worker struct{ hook Hook }

func (w *Worker) Guard(h Hook) {
	if h != nil {
		w.hook = h
	}
}
`,
			name:        "positive guard",
			fn:          "Guard",
			assumptions: 2,
			guard:       "if h != nil",
			compare:     "h != nil",
		},
		{
			src: `package demo

type Hook func(int) bool

type Worker struct{ hook Hook }

func (w *Worker) Skip(h Hook) {
	if h == nil {
		return
	}
	w.hook = h
}
`,
			name:        "early exit",
			fn:          "Skip",
			assumptions: 2,
			guard:       "if h == nil",
			compare:     "h == nil",
			exit:        "return",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			declaration := checkGuardResult(t, report, tt.fn, conditionalBound, tt.assumptions)
			if carriesAForeignFact(declaration) {
				t.Errorf("the declaration carried foreign facts: %+v", declaration)
			}
			assign := wantResult(t, report, tt.src, analysis.TargetStatement, "w.hook = h")
			if got := describeBound(assign); got != conditionalBound || len(assign.Time.Assumptions) != 1 {
				t.Errorf("%s's assignment: %s, assumptions %v\n  reason: %s",
					tt.fn, describeBound(assign), assign.Time.Assumptions, assign.Reason)
			}
			if tt.guard != "" {
				branch := wantResult(t, report, tt.src, analysis.TargetStatement, tt.guard)
				if got := describeBound(branch); got != boundUnknown || len(branch.Time.Assumptions) != 0 {
					t.Errorf("the guard reports %s with %v, want it to stay unknown with no assumptions",
						got, branch.Time.Assumptions)
				}
			}
			if tt.compare != "" {
				test := wantResult(t, report, tt.src, analysis.TargetExpression, tt.compare)
				if got := describeBound(test); got != boundUnknown {
					t.Errorf("the nil comparison reports %s, want it to stay unknown\n  reason: %s",
						got, test.Reason)
				}
			}
			if tt.exit != "" {
				exit := wantResult(t, report, tt.src, analysis.TargetStatement, tt.exit)
				if got := describeBound(exit); got != establishedBound {
					t.Errorf("the bare exit reports %s, want it to keep its own bound\n  reason: %s",
						got, exit.Reason)
				}
			}
		})
	}
}

// TestCallbackSetterGuardAssumptions checks the exact assumptions the guarded
// shape carries and what they say: the declaration rests on the nil shadow and
// on the copy, the assignment rests on the copy alone, and the assignment's
// evidence names no nil test.
func TestCallbackSetterGuardAssumptions(t *testing.T) {
	const src = `package demo

type Hook func(int) bool

type Worker struct{ hook Hook }

func (w *Worker) Guard(h Hook) {
	if h != nil {
		w.hook = h
	}
}
`
	checkGuardReturn(t, src, "Guard", conditionalBound, 2)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	declaration := declarationOf(t, report, "Guard")
	nilSeen, copySeen := false, false
	for _, assumption := range declaration.Time.Assumptions {
		switch {
		case strings.Contains(assumption, "predeclared nil"):
			nilSeen = true
		case strings.Contains(assumption, "function value"):
			copySeen = true
		}
	}
	if !nilSeen || !copySeen {
		t.Errorf("Guard assumptions = %v, want the nil shadow and the copy", declaration.Time.Assumptions)
	}
	checkGuardProof(t, src, "Guard",
		[]string{"nil test", "copies the existing function value", "never invokes", "direct field of the receiver"},
		callbackForbidden)
	assign := wantResult(t, report, src, analysis.TargetStatement, "w.hook = h")
	if len(assign.Time.Assumptions) != 1 ||
		!strings.Contains(assign.Time.Assumptions[0], "function value") {
		t.Errorf("the assignment assumptions = %v, want the copy alone", assign.Time.Assumptions)
	}
	proof := strings.Join(assign.Time.Evidence, " ")
	for _, phrase := range []string{"copies the existing function value", "never invokes"} {
		if !strings.Contains(proof, phrase) {
			t.Errorf("the assignment evidence lacks %q:\n%s", phrase, proof)
		}
	}
	for _, line := range assign.Time.Evidence {
		if strings.Contains(line, "nil") {
			t.Errorf("the assignment evidence names the nil test: %q", line)
		}
	}
}

// TestCallbackSetterSignatureLimits covers the well-typed callback signatures
// the rule refuses: a variadic callback, an instantiated generic callback, a
// callback carrying a struct parameter, and one returning an array. Each is
// well typed, so the refusal is the rule's and not the checker's.
func TestCallbackSetterSignatureLimits(t *testing.T) {
	const src = `package demo

type Config struct{ N int }

type Variadic func(items ...int)

type Box[T any] func(T) bool

type StructCB func(value Config) bool

type ArrayCB func() [4]int

type Holder struct {
	variadic Variadic
	box      Box[int]
	str      StructCB
	arr      ArrayCB
}

func (h *Holder) SetVariadic(cb Variadic) { h.variadic = cb }

func (h *Holder) SetBox(cb Box[int]) { h.box = cb }

func (h *Holder) SetStruct(cb StructCB) { h.str = cb }

func (h *Holder) SetArray(cb ArrayCB) { h.arr = cb }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	for _, function := range []string{"SetVariadic", "SetBox", "SetStruct", "SetArray"} {
		checkGuardRefusal(t, src, function)
	}
}

// callbackRefusals holds well-typed near misses of the callback setter rule.
// Each must stay unknown: the rule is specific about the receiver, the
// parameter, the callback signature, the destination and the body, and the
// general rules claim no bound for a function-value store either.
const callbackRefusals = `package demo

type Hook func(int) bool

type Other func(int) bool

type Latch struct{}

func (l *Latch) Lock() {}

type Dep struct{ Ready bool }

func (d *Dep) Run(int) bool { return d.Ready }

func makeHook(h Hook) Hook { return h }

type Outer struct{ *Worker }

type Worker struct {
	hook  Hook
	other Other
	dep   Dep
	latch Latch
}

var fallback Hook

// The body calls a method before the store: hidden work.
func (w *Worker) LockFirst(h Hook) { w.latch.Lock(); w.hook = h }

// The right-hand side calls a function: the store would receive a new value.
func (w *Worker) CallStore(h Hook) { w.hook = makeHook(h) }

// The source is a method value, not the parameter.
func (w *Worker) MethodValue(h Hook) { w.hook = w.dep.Run }

// The source is an explicit conversion.
func (w *Worker) Convert(h Hook) { w.other = Other(h) }

// The receiver is a value: the store would write a copy.
func (w Worker) StoreCopy(h Hook) { w.hook = h }

// The source is another variable, not the parameter.
func (w *Worker) FromFallback(h Hook) { w.hook = fallback }

// The guard tests the fallback, not the parameter.
func (w *Worker) GuardFallback(h Hook) { if fallback != nil { w.hook = h } }

// A second statement hides work.
func (w *Worker) Hide(h Hook) { w.hook = h; w.dep.Ready = true }

// The guard assigns under the equal test.
func (w *Worker) Backwards(h Hook) { if h == nil { w.hook = h } }

// The guard exits under the non-nil test.
func (w *Worker) Misplaced(h Hook) { if h != nil { return }; w.hook = h }

// The guard carries an else arm.
func (w *Worker) Either(h Hook) { if h != nil { w.hook = h } else { w.hook = nil } }

// A second parameter.
func (w *Worker) Both(h Hook, n int) { w.hook = h }

// A declared result.
func (w *Worker) With(h Hook) Hook { w.hook = h; return h }

// The destination is promoted through an embedded pointer.
func (o *Outer) Promoted(h Hook) { o.hook = h }
`

// TestCallbackSetterRefusals asserts every well-typed near miss stays
// unknown.
func TestCallbackSetterRefusals(t *testing.T) {
	for _, function := range []string{"LockFirst", "CallStore", "MethodValue", "Convert",
		"StoreCopy", "FromFallback", "GuardFallback", "Hide", "Backwards", "Misplaced",
		"Either", "Both", "With", "Promoted"} {
		checkGuardRefusal(t, callbackRefusals, function)
	}
}

// TestCallbackSetterShadowedNil covers a file that declares its own nil: the
// package-level nil shadows the predeclared one, so the guard compares a func
// value against a variable, which the spec refuses — a func can only be
// compared to nil. The fixture is invalid Go: the file is ill typed, the one
// diagnostic sits at the comparison, and the declaration stays unknown.
func TestCallbackSetterShadowedNil(t *testing.T) {
	const src = `package demo

type Hook func(int) bool

type Worker struct{ hook Hook }

var nil Hook

func (w *Worker) Guard(h Hook) { if h != nil { w.hook = h } }
`
	report, _ := analyzeSource(t, src)
	if !report.IllTyped {
		t.Fatalf("the fixture should be ill typed, but is not: %v", report.TypeErrors)
	}
	if len(report.TypeErrors) != 1 {
		t.Fatalf("the fixture should report exactly one diagnostic, but reports %d: %v",
			len(report.TypeErrors), report.TypeErrors)
	}
	if got := report.TypeErrors[0]; !strings.HasPrefix(got, "line 9, column 37: type error reported") {
		t.Errorf("the diagnostic does not sit at the comparison: %q", got)
	}
	declaration := declarationOf(t, report, "Guard")
	if got := describeBound(declaration); got != boundUnknown {
		t.Errorf("bound = %s, want %s\n  reason: %s", got, boundUnknown, declaration.Reason)
	}
}

// TestCallbackSetterIllTyped separates the malformed fixtures: the type error,
// not the rule, is found first, and the declaration then reports an unknown
// bound. An unresolved callback parameter or result type cannot carry the
// proof, and neither can a struct the checker rejected.
func TestCallbackSetterIllTyped(t *testing.T) {
	const unresolved = `package demo

type Hook func(int) missing

type Worker struct{ hook Hook }

func (w *Worker) Install(h Hook) { w.hook = h }
`
	checkGuardIllTyped(t, unresolved, "Install")

	const inline = `package demo

type Worker struct{ hook func(int) missing }

func (w *Worker) Install(h func(int) missing) { w.hook = h }
`
	checkGuardIllTyped(t, inline, "Install")

	const broken = `package demo

type Hook func(int) bool

type Broken struct {
	hook Hook
	name missing
}

func (b *Broken) Install(h Hook) { b.hook = h }
`
	checkGuardIllTyped(t, broken, "Install")
}

// TestCallbackSetterDuplicateNames covers the callback declarations the
// checker refuses but recovers: a repeated parameter name, a repeated result
// name, and one name carried by a parameter and a result. The file is ill
// typed, the recovered signature carries the repeated name, and the setter
// stays unknown — the rule covers one concrete signature, and a name the spec
// declares twice leaves it unsettled. The last two fixtures carry the name
// through an alias instead: types.Identical accepts both stores, so the
// duplicate must be refused on the destination side, and the corrected alias
// stays covered. Blanks are not declarations: a signature that repeats them
// stays well typed and covered.
func TestCallbackSetterDuplicateNames(t *testing.T) {
	const repeatedParam = `package demo

type Hook func(x int, x int)

type Worker struct{ hook Hook }

func (w *Worker) Install(h Hook) { w.hook = h }
`
	checkGuardIllTyped(t, repeatedParam, "Install")

	const repeatedResult = `package demo

type Hook func() (x int, x int)

type Worker struct{ hook Hook }

func (w *Worker) Install(h Hook) { w.hook = h }
`
	checkGuardIllTyped(t, repeatedResult, "Install")

	const sharedName = `package demo

type Hook func(v int) (v bool)

type Worker struct{ hook Hook }

func (w *Worker) Install(h Hook) { w.hook = h }
`
	checkGuardIllTyped(t, sharedName, "Install")

	const blanks = `package demo

type Hook func(_ int, _ int) bool

type Worker struct{ hook Hook }

func (w *Worker) Install(h Hook) { w.hook = h }
`
	checkGuardReturn(t, blanks, "Install", conditionalBound, 1)

	const aliasDuplicate = `package demo

type Hook = func(x int, x int)

type Worker struct{ hook Hook }

func (w *Worker) Install(h func(a int, b int)) { w.hook = h }
`
	checkGuardIllTyped(t, aliasDuplicate, "Install")

	const aliasDistinct = `package demo

type Hook = func(x int, y int)

type Worker struct{ hook Hook }

func (w *Worker) Install(h func(a int, b int)) { w.hook = h }
`
	checkGuardReturn(t, aliasDistinct, "Install", conditionalBound, 1)
}
