package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The setter fixtures below are checked well typed before the rule is asked
// anything: a fixture the checker refuses would prove nothing about the rule.
// The setter types are shared; each fixture keeps its own copy so an anchor
// resolves to exactly one statement.
const (
	setterTypes = `type Config struct{ N int }

type Worker struct {
	config *Config
	name   string
}`
)

// setterForbidden is what a setter proof must never claim: no word about
// allocation, retention, safety or concurrency.
var setterForbidden = []string{"allocat", "safe", "retain", "concurren"}

// TestDescriptorSetterDirect covers the plain assignment body: one descriptor
// parameter stored into one direct receiver field, for a pointer field and for
// a string field. The declaration and the assignment it covers both take the
// established bound, and the proof claims the fixed-size copy only.
func TestDescriptorSetterDirect(t *testing.T) {
	const src = `package demo

` + setterTypes + `

func (w *Worker) Set(c *Config) { w.config = c }

func (w *Worker) Rename(s string) { w.name = s }
`
	checkGuardReturn(t, src, "Set", establishedBound, 0)
	checkGuardProof(t, src, "Set",
		[]string{"fixed-size descriptor", "without traversing", "direct field of the receiver"},
		setterForbidden)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	declaration := declarationOf(t, report, "Set")
	if carriesAForeignFact(declaration) {
		t.Errorf("the declaration carried foreign facts: %+v", declaration)
	}
	assign := wantResult(t, report, src, analysis.TargetStatement, "w.config = c")
	if got := describeBound(assign); got != establishedBound {
		t.Errorf("Set's assignment: bound = %s, want %s\n  reason: %s", got, establishedBound, assign.Reason)
	}
	if len(assign.Time.Assumptions) != 0 || len(assign.Time.Evidence) == 0 ||
		carriesAForeignFact(assign) {
		t.Errorf("Set's assignment carried unexpected facts: %+v", assign)
	}

	checkGuardReturn(t, src, "Rename", establishedBound, 0)
	rename := wantResult(t, report, src, analysis.TargetStatement, "w.name = s")
	if got := describeBound(rename); got != establishedBound {
		t.Errorf("Rename's assignment: bound = %s, want %s\n  reason: %s", got, establishedBound, rename.Reason)
	}
	if len(rename.Time.Assumptions) != 0 {
		t.Errorf("Rename's assignment assumptions = %v", rename.Time.Assumptions)
	}
}

// TestDescriptorSetterGuards covers both nil-guarded shapes. The guarded
// declaration takes the conditional bound and carries the nil-shadow
// assumption; the assignment takes the established bound on its own store-only
// evidence, with no assumption and no word about the guard. The standalone if
// and the nil comparison keep their own facts.
func TestDescriptorSetterGuards(t *testing.T) {
	const enable = `package demo

` + setterTypes + `

func (w *Worker) Enable(c *Config) {
	if c != nil {
		w.config = c
	}
}
`
	checkGuardReturn(t, enable, "Enable", conditionalBound, 1)
	checkGuardProof(t, enable, "Enable",
		[]string{"nil test", "fixed-size descriptor", "without traversing", "direct field of the receiver"},
		setterForbidden)
	report, _ := analyzeSource(t, enable)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	declaration := declarationOf(t, report, "Enable")
	if len(declaration.Time.Assumptions) != 1 ||
		!strings.Contains(declaration.Time.Assumptions[0], "predeclared nil") {
		t.Errorf("Enable assumptions = %v", declaration.Time.Assumptions)
	}
	if carriesAForeignFact(declaration) {
		t.Errorf("the declaration carried foreign facts: %+v", declaration)
	}
	assign := wantResult(t, report, enable, analysis.TargetStatement, "w.config = c")
	if got := describeBound(assign); got != establishedBound || len(assign.Time.Assumptions) != 0 {
		t.Errorf("Enable's assignment: %s, assumptions %v\n  reason: %s",
			describeBound(assign), assign.Time.Assumptions, assign.Reason)
	}
	for _, line := range assign.Time.Evidence {
		if strings.Contains(line, "nil test") {
			t.Errorf("Enable's assignment evidence names the nil test: %q", line)
		}
	}
	branch := wantResult(t, report, enable, analysis.TargetStatement, "if c != nil")
	if got := describeBound(branch); got != boundUnknown {
		t.Errorf("the guard reports %s, want it to stay unknown", got)
	}
	test := wantResult(t, report, enable, analysis.TargetExpression, "c != nil")
	if got := describeBound(test); got != conditionalBound || len(test.Time.Assumptions) != 1 {
		t.Errorf("the nil comparison: %s, assumptions %v", describeBound(test), test.Time.Assumptions)
	}

	const configure = `package demo

` + setterTypes + `

func (w *Worker) Configure(c *Config) {
	if c == nil {
		return
	}
	w.config = c
}
`
	checkGuardReturn(t, configure, "Configure", conditionalBound, 1)
	configReport, _ := analyzeSource(t, configure)
	if configReport.IllTyped {
		t.Fatalf("unexpected type errors: %v", configReport.TypeErrors)
	}
	configured := declarationOf(t, configReport, "Configure")
	if len(configured.Time.Assumptions) != 1 ||
		!strings.Contains(configured.Time.Assumptions[0], "predeclared nil") {
		t.Errorf("Configure assumptions = %v", configured.Time.Assumptions)
	}
	assign = wantResult(t, configReport, configure, analysis.TargetStatement, "w.config = c")
	if got := describeBound(assign); got != establishedBound || len(assign.Time.Assumptions) != 0 {
		t.Errorf("Configure's assignment: %s, assumptions %v\n  reason: %s",
			describeBound(assign), assign.Time.Assumptions, assign.Reason)
	}
	for _, line := range assign.Time.Evidence {
		if strings.Contains(line, "nil test") {
			t.Errorf("Configure's assignment evidence names the nil test: %q", line)
		}
	}
	branch = wantResult(t, configReport, configure, analysis.TargetStatement, "if c == nil")
	if got := describeBound(branch); got != boundUnknown {
		t.Errorf("the guard reports %s, want it to stay unknown", got)
	}
	// The bare exit keeps its own general result; the setter rule does not
	// absorb it.
	exit := wantResult(t, configReport, configure, analysis.TargetStatement, "return")
	if got := describeBound(exit); got != establishedBound {
		t.Errorf("the bare return reports %s, want it to keep its own bound\n  reason: %s", got, exit.Reason)
	}
}

// TestDescriptorSetterNilOrder covers nil on either side of both guarded
// shapes: the rule reads the comparison the checker's own nil rule reads.
func TestDescriptorSetterNilOrder(t *testing.T) {
	const src = `package demo

` + setterTypes + `

func (w *Worker) Left(c *Config) { if nil != c { w.config = c } }

func (w *Worker) EarlyExit(c *Config) { if nil == c { return }; w.config = c }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	for _, function := range []string{"Left", "EarlyExit"} {
		result := checkGuardResult(t, report, function, conditionalBound, 1)
		if len(result.Time.Evidence) == 0 || result.Space != nil {
			t.Errorf("%s: carried %+v", function, result)
		}
	}
	for _, anchor := range []string{"if nil != c", "if nil == c"} {
		branch := wantResult(t, report, src, analysis.TargetStatement, anchor)
		if got := describeBound(branch); got != boundUnknown {
			t.Errorf("%s reports %s, want the guard to stay unknown", anchor, got)
		}
	}
}

// TestDescriptorSetterDescriptors covers the descriptor types beside the
// pointer: an interface and an alias of a pointer, each stored directly and,
// for the interface, behind a nil guard.
func TestDescriptorSetterDescriptors(t *testing.T) {
	const src = `package demo

type Config struct{ N int }

type ConfigRef = *Config

type Loader interface{ Load() }

type Box struct {
	item Loader
	conf ConfigRef
}

func (b *Box) Set(l Loader) { b.item = l }

func (b *Box) Point(c ConfigRef) { b.conf = c }

func (b *Box) LoadIf(l Loader) { if l != nil { b.item = l } }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	checkGuardResult(t, report, "Set", establishedBound, 0)
	checkGuardResult(t, report, "Point", establishedBound, 0)
	checkGuardResult(t, report, "LoadIf", conditionalBound, 1)
	assign := wantResult(t, report, src, analysis.TargetStatement, "b.item = l")
	if got := describeBound(assign); got != establishedBound {
		t.Errorf("Set's assignment: bound = %s, want %s\n  reason: %s", got, establishedBound, assign.Reason)
	}
	conf := wantResult(t, report, src, analysis.TargetStatement, "b.conf = c")
	if got := describeBound(conf); got != establishedBound {
		t.Errorf("Point's assignment: bound = %s, want %s\n  reason: %s", got, establishedBound, conf.Reason)
	}
	branch := wantResult(t, report, src, analysis.TargetStatement, "if l != nil")
	if got := describeBound(branch); got != boundUnknown {
		t.Errorf("the guard reports %s, want it to stay unknown", got)
	}
}

// setterRefusals holds well-typed near misses of the setter rule. Each must
// stay unknown: the rule is specific about the receiver, the parameter, the
// destination and the body.
const setterRefusals = `package demo

` + setterTypes + `

type Label string

type Tagged struct{ name Label }

type ChanHolder struct{ stream <-chan int }

type AnyHolder struct{ value any }

type Base struct{ config *Config }

type Outer struct{ *Base }

type Holder struct{ items []*Config }

var fallback *Config

var global *Worker

// The receiver is a value: the store would write a copy.
func (w Worker) SetCopy(c *Config) { w.config = c }

// The source is another variable, not the parameter.
func (w *Worker) FromFallback(c *Config) { w.config = fallback }

// The source is the receiver's own field, not the parameter.
func (w *Worker) SelfStore(c *Config) { w.config = w.config }

// The parameter is string and the field Label: an explicit conversion.
func (t *Tagged) RenameTagged(s string) { t.name = Label(s) }

// The field is a receive-only channel and the parameter is bidirectional.
func (h *ChanHolder) Receive(stream chan int) { h.stream = stream }

// The field is any and the parameter is string.
func (h *AnyHolder) StoreAny(value string) { h.value = value }

// The field is promoted through an embedded pointer.
func (o *Outer) Promoted(c *Config) { o.config = c }

// The parameter is variadic.
func (h *Holder) SetAll(cs ...*Config) { h.items = cs }

// A second parameter.
func (w *Worker) Both(c *Config, s string) { w.config = c }

// A declared result.
func (w *Worker) With(c *Config) *Config { w.config = c; return c }

// The guard assigns under the equal test.
func (w *Worker) Backwards(c *Config) { if c == nil { w.config = c } }

// The guard exits under the non-nil test.
func (w *Worker) Misplaced(c *Config) { if c != nil { return }; w.config = c }

// The guard carries an else arm.
func (w *Worker) Either(c *Config) { if c != nil { w.config = c } else { w.config = nil } }

// The guard tests the fallback, not the parameter.
func (w *Worker) GuardFallback(c *Config) { if fallback != nil { w.config = c } }

// The destination is a global Worker, not the receiver.
func (w *Worker) StoreGlobal(c *Config) { global.config = c }

// A second assignment hides work.
func (w *Worker) Hide(c *Config) { w.config = c; w.name = "x" }

// The assignment sits inside a bare block.
func (w *Worker) Nested(c *Config) { { w.config = c } }

// A statement follows the positive guard.
func (w *Worker) Twice(c *Config) { if c != nil { w.config = c }; w.config = c }
`

// TestDescriptorSetterRefusals asserts every well-typed near miss stays
// unknown.
func TestDescriptorSetterRefusals(t *testing.T) {
	for _, function := range []string{"SetCopy", "FromFallback", "SelfStore", "RenameTagged",
		"Receive", "StoreAny", "Promoted", "SetAll", "Both", "With", "Backwards", "Misplaced",
		"Either", "GuardFallback", "StoreGlobal", "Hide", "Nested", "Twice"} {
		checkGuardRefusal(t, setterRefusals, function)
	}
}

// TestDescriptorSetterShadowedNil covers a file that declares its own nil: the
// comparison names a variable, so the guard is not the predeclared nil test
// and the declaration stays unknown.
func TestDescriptorSetterShadowedNil(t *testing.T) {
	const src = `package demo

` + setterTypes + `

var nil *Config

func (w *Worker) Set(c *Config) { if c != nil { w.config = c } }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	declaration := declarationOf(t, report, "Set")
	if got := describeBound(declaration); got != boundUnknown {
		t.Errorf("bound = %s, want %s\n  reason: %s", got, boundUnknown, declaration.Reason)
	}
}

// TestDescriptorSetterMalformed separates the malformed fixtures: the type
// error, not the rule, is found first, and the declaration then reports an
// unknown bound. A struct the checker rejected cannot carry the proof either.
func TestDescriptorSetterMalformed(t *testing.T) {
	const src = `package demo

` + setterTypes + `

func (w *Worker) Set(c *Config) { w.config = c.N }

func (w *Worker) Rename(s string) { w.missing = s }
`
	checkGuardIllTyped(t, src, "Set")
	checkGuardIllTyped(t, src, "Rename")

	// The refusal fixture's original RenameTagged body: the implicit
	// string-to-Label assignment is a type error, not a well-typed near miss.
	const implicit = `package demo

type Label string

type Tagged struct{ name Label }

func (t *Tagged) RenameTagged(s string) { t.name = s }
`
	checkGuardIllTyped(t, implicit, "RenameTagged")

	const broken = `package demo

type Config struct{ N int }

type Broken struct {
	config *Config
	name   missing
}

func (b *Broken) Set(c *Config) { b.config = c }
`
	checkGuardIllTyped(t, broken, "Set")
}

// TestScalarSetterUnchanged pins the scalar setter's existing behavior: a
// scalar parameter is outside the descriptor rule, and the declaration keeps
// the general scalar composition it always had.
func TestScalarSetterUnchanged(t *testing.T) {
	const src = `package demo

type Counter struct{ n int }

func (c *Counter) Set(n int) { c.n = n }
`
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v", report.TypeErrors)
	}
	declaration := checkGuardResult(t, report, "Set", establishedBound, 0)
	if len(declaration.Time.Evidence) == 0 || declaration.Space != nil {
		t.Errorf("the declaration carried %+v", declaration)
	}
	if !strings.Contains(declaration.Reason, "supported constant-time operations") {
		t.Errorf("the scalar setter left its general path: %s", declaration.Reason)
	}
	assign := wantResult(t, report, src, analysis.TargetStatement, "c.n = n")
	if got := describeBound(assign); got != establishedBound {
		t.Errorf("the scalar assignment: bound = %s, want %s\n  reason: %s", got, establishedBound, assign.Reason)
	}
	if !strings.Contains(assign.Reason, "assignment") {
		t.Errorf("the scalar assignment reason changed: %s", assign.Reason)
	}
}
