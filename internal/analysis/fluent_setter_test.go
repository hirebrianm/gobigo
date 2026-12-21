package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The fluent setter fixtures are checked well typed before the rule is asked
// anything: a fixture the checker refuses would prove nothing about the rule.
// Each method stores one parameter into one direct field of its receiver and
// hands that same receiver back, which is what lets calls chain.
const fluentTypes = `type Config struct {
	Name string
	Next *Config
	Hook func(int) bool
}
`

// fluentDescriptorProof is what a descriptor fluent setter must state, and
// setterForbidden is what it must never claim: no word about allocation,
// retention, safety or concurrency.
var fluentDescriptorProof = []string{
	"one store and one return",
	"direct field of that struct",
	"fixed-size descriptor",
	"copies one fixed-size pointer",
}

// checkFluentSetter is the positive check the descriptor cases share: the
// declaration, its store and its return each take the established bound with no
// assumption, the declaration states the store and the return together, and it
// never describes the body as a single assignment.
func checkFluentSetter(t *testing.T, src, function, store, closing string) {
	t.Helper()
	checkGuardReturn(t, src, function, establishedBound, 0)
	checkGuardProof(t, src, function, fluentDescriptorProof, setterForbidden)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v\n  source: %s", report.TypeErrors, src)
	}
	declaration := declarationOf(t, report, function)
	if carriesAForeignFact(declaration) {
		t.Errorf("%s carried foreign facts: %+v", function, declaration)
	}
	for _, line := range declaration.Time.Evidence {
		if strings.Contains(line, "one assignment") {
			t.Errorf("%s describes a one-assignment body: %q", function, line)
		}
	}
	assign := wantResult(t, report, src, analysis.TargetStatement, store)
	if got := describeBound(assign); got != establishedBound || len(assign.Time.Assumptions) != 0 {
		t.Errorf("%s's store: %s with %v assumptions\n  reason: %s",
			function, describeBound(assign), assign.Time.Assumptions, assign.Reason)
	}
	returned := wantResult(t, report, src, analysis.TargetStatement, closing)
	if got := describeBound(returned); got != establishedBound || len(returned.Time.Assumptions) != 0 {
		t.Errorf("%s's return: %s with %v assumptions\n  reason: %s",
			function, describeBound(returned), returned.Time.Assumptions, returned.Reason)
	}
	if !strings.Contains(returned.Reason, "return of the receiver pointer") {
		t.Errorf("%s's return reason = %q, want it to name the receiver", function, returned.Reason)
	}
	if joined := strings.Join(returned.Time.Evidence, " "); !strings.Contains(joined, "fixed-size pointer") {
		t.Errorf("%s's return evidence lacks the pointer copy:\n%s", function, joined)
	}
}

// TestFluentSetterPointerField covers a fluent setter over a pointer field: the
// store copies one pointer at a fixed offset and the return copies the receiver.
func TestFluentSetterPointerField(t *testing.T) {
	const src = `package demo

` + fluentTypes + `

func (c *Config) Chain(p *Config) *Config { c.Next = p; return c }
`
	checkFluentSetter(t, src, "Chain", "c.Next = p", "return c")
}

// TestFluentSetterStringField covers the same shape over a string field, and
// the parenthesized return: parentheses around the receiver change nothing the
// proof reads.
func TestFluentSetterStringField(t *testing.T) {
	const src = `package demo

` + fluentTypes + `

func (c *Config) WithName(s string) *Config { c.Name = s; return c }
`
	checkFluentSetter(t, src, "WithName", "c.Name = s", "return c")

	const parenthesized = `package demo

` + fluentTypes + `

func (c *Config) WithName(s string) *Config { c.Name = s; return (c) }
`
	checkFluentSetter(t, parenthesized, "WithName", "c.Name = s", "return (c)")
}

// TestFluentSetterCallback covers the callback shape. The declaration and the
// store rest on the copy assumption alone — this shape carries no guard, so the
// nil assumption never enters — while the return of the receiver is established
// whatever the callback captures.
func TestFluentSetterCallback(t *testing.T) {
	const src = `package demo

` + fluentTypes + `

func (c *Config) WithHook(h func(int) bool) *Config { c.Hook = h; return c }
`
	checkGuardReturn(t, src, "WithHook", conditionalBound, 1)
	checkGuardProof(t, src, "WithHook",
		[]string{"one store and one return", "copies the existing function value", "never invokes",
			"copies one fixed-size pointer"},
		setterForbidden)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v\n  source: %s", report.TypeErrors, src)
	}
	declaration := declarationOf(t, report, "WithHook")
	if carriesAForeignFact(declaration) {
		t.Errorf("WithHook carried foreign facts: %+v", declaration)
	}
	if len(declaration.Time.Assumptions) != 1 ||
		!strings.Contains(declaration.Time.Assumptions[0], "function value") ||
		strings.Contains(declaration.Time.Assumptions[0], "predeclared nil") {
		t.Errorf("WithHook assumptions = %v, want the copy assumption alone", declaration.Time.Assumptions)
	}
	assign := wantResult(t, report, src, analysis.TargetStatement, "c.Hook = h")
	if got := describeBound(assign); got != conditionalBound || len(assign.Time.Assumptions) != 1 {
		t.Errorf("WithHook's store: %s with %v assumptions\n  reason: %s",
			describeBound(assign), assign.Time.Assumptions, assign.Reason)
	}
	returned := wantResult(t, report, src, analysis.TargetStatement, "return c")
	if got := describeBound(returned); got != establishedBound || len(returned.Time.Assumptions) != 0 {
		t.Errorf("WithHook's return: %s with %v assumptions\n  reason: %s",
			describeBound(returned), returned.Time.Assumptions, returned.Reason)
	}
}

// fluentRefusals holds well-typed near misses of the fluent rule. Each stays
// unknown: the rule is specific about the result, the returned object, the
// receiver, the destination and the body.
const fluentRefusals = `package demo

` + fluentTypes + `

type Base struct{ Label string }

type Outer struct{ *Base }

type Node struct{ Name string }

var spare *Config

// The returned object is the parameter, not the receiver.
func (c *Config) Peer(p *Config) *Config { c.Next = p; return p }

// The result is named.
func (c *Config) Named(s string) (out *Config) { c.Name = s; return out }

// The result is boxed in an interface.
func (c *Config) Boxed(s string) any { c.Name = s; return c }

// The receiver is a value, so the body would write a copy.
func (c Config) ValueReceiver(s string) Config { c.Name = s; return c }

// The destination is promoted through an embedded pointer.
func (o *Outer) Promoted(s string) *Outer { o.Label = s; return o }

// A guard precedes the store.
func (c *Config) Guarded(s string) *Config { if c != nil { c.Name = s }; return c }

// A second store hides work.
func (c *Config) Stamped(s string, n int) *Config { c.Name = s; c.Next = spare; return c }

// The returned object is converted.
func (c *Config) Cast(s string) *Config { c.Name = s; return (*Config)(c) }

// The result is another pointer type.
func (c *Config) AsNode(s string) *Node { c.Name = s; return &Node{Name: s} }
`

// TestFluentSetterRefusals asserts every well-typed near miss stays unknown,
// and that a body handing back another object records no proof on its return.
func TestFluentSetterRefusals(t *testing.T) {
	report, _ := analyzeSource(t, fluentRefusals)
	if report.IllTyped {
		t.Fatalf("the refusals fixture must be well typed: %v\n  source: %s",
			report.TypeErrors, fluentRefusals)
	}
	for _, function := range []string{"Peer", "Named", "Boxed", "ValueReceiver", "Promoted",
		"Guarded", "Stamped", "Cast", "AsNode"} {
		checkGuardRefusal(t, fluentRefusals, function)
	}
	returned := wantResult(t, report, fluentRefusals, analysis.TargetStatement, "return p")
	if got := describeBound(returned); got != boundUnknown {
		t.Errorf("the return of another object reports %s, want it to stay unknown\n  reason: %s",
			got, returned.Reason)
	}
}

// TestFluentSetterMalformed separates the malformed fixtures: the type error,
// not the rule, is found first, and the declaration then reports an unknown
// bound.
func TestFluentSetterMalformed(t *testing.T) {
	const typo = `package demo

` + fluentTypes + `

func (c *Config) Typo(s string) *Config { c.Nmae = s; return c }
`
	checkGuardIllTyped(t, typo, "Typo")

	const mismatch = `package demo

` + fluentTypes + `

func (c *Config) Wrong(s int) *Config { c.Name = s; return c }
`
	checkGuardIllTyped(t, mismatch, "Wrong")
}

// fluentScalarProof is what the scalar fluent setter must state: the store and
// the return together, in the words the rule uses for a fixed-width scalar.
// fluentScalarForbidden is what it must never claim: no descriptor or callback
// wording enters a scalar proof, alongside the facts every setter proof
// forbids.
var fluentScalarProof = []string{
	"one store and one return",
	"direct field of that struct",
	"fixed-width scalar",
	"copies one fixed-size pointer",
}

var fluentScalarForbidden = append([]string{
	"descriptor", "callback", "function value",
}, setterForbidden...)

// checkFluentScalarSetter is the positive check the scalar cases share: the
// declaration takes the established bound with no assumption and states the
// fixed-width store and the receiver return together, with no descriptor or
// callback wording; the store keeps the ordinary scalar assignment proof; and
// the return carries the receiver-return proof the descriptor shape shares.
func checkFluentScalarSetter(t *testing.T, src, function, store, closing string) {
	t.Helper()
	checkGuardReturn(t, src, function, establishedBound, 0)
	checkGuardProof(t, src, function, fluentScalarProof, fluentScalarForbidden)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("unexpected type errors: %v\n  source: %s", report.TypeErrors, src)
	}
	declaration := declarationOf(t, report, function)
	if carriesAForeignFact(declaration) {
		t.Errorf("%s carried foreign facts: %+v", function, declaration)
	}
	if !strings.Contains(declaration.Reason, "fixed-width scalar") ||
		!strings.Contains(declaration.Reason, "return of the receiver") {
		t.Errorf("%s reason = %q, want the fixed-width store and the receiver return",
			function, declaration.Reason)
	}
	for _, line := range declaration.Time.Evidence {
		if strings.Contains(line, "one assignment") {
			t.Errorf("%s describes a one-assignment body: %q", function, line)
		}
	}
	assign := wantResult(t, report, src, analysis.TargetStatement, store)
	if got := describeBound(assign); got != establishedBound || len(assign.Time.Assumptions) != 0 {
		t.Errorf("%s's store: %s with %v assumptions\n  reason: %s",
			function, describeBound(assign), assign.Time.Assumptions, assign.Reason)
	}
	if !strings.Contains(assign.Reason, "assignment") {
		t.Errorf("%s's store left the ordinary scalar proof: %s", function, assign.Reason)
	}
	returned := wantResult(t, report, src, analysis.TargetStatement, closing)
	if got := describeBound(returned); got != establishedBound || len(returned.Time.Assumptions) != 0 {
		t.Errorf("%s's return: %s with %v assumptions\n  reason: %s",
			function, describeBound(returned), returned.Time.Assumptions, returned.Reason)
	}
	if !strings.Contains(returned.Reason, "return of the receiver pointer") {
		t.Errorf("%s's return reason = %q, want it to name the receiver", function, returned.Reason)
	}
	if joined := strings.Join(returned.Time.Evidence, " "); !strings.Contains(joined, "fixed-size pointer") {
		t.Errorf("%s's return evidence lacks the pointer copy:\n%s", function, joined)
	}
}

// TestFluentSetterScalarInt covers the fluent shape over a numeric parameter:
// the store keeps the ordinary scalar assignment proof, the return copies the
// receiver, and the declaration covers both with an established bound and no
// assumption.
func TestFluentSetterScalarInt(t *testing.T) {
	const src = `package demo

type S struct{ I int }

func (s *S) Update(i int) *S { s.I = i; return s }
`
	checkFluentScalarSetter(t, src, "Update", "s.I = i", "return s")
}

// TestFluentSetterScalarNamed covers a named numeric type: the rule reads the
// checked type, so a defined type over a fixed-width scalar qualifies exactly
// as the predeclared type does.
func TestFluentSetterScalarNamed(t *testing.T) {
	const src = `package demo

type Depth int

type S struct{ Level Depth }

func (s *S) SetLevel(d Depth) *S { s.Level = d; return s }
`
	checkFluentScalarSetter(t, src, "SetLevel", "s.Level = d", "return s")
}

// TestFluentSetterScalarBool covers the boolean parameter, a fixed-width
// scalar like every numeric type above.
func TestFluentSetterScalarBool(t *testing.T) {
	const src = `package demo

type S struct{ B bool }

func (s *S) SetFlag(b bool) *S { s.B = b; return s }
`
	checkFluentScalarSetter(t, src, "SetFlag", "s.B = b", "return s")
}

// TestFluentSetterScalarRefusals holds well-typed near misses of the scalar
// fluent shape: the stored value must be the parameter itself, and the
// returned object must be the receiver. Both declarations stay unknown, and
// the return of another object records no proof of its own.
func TestFluentSetterScalarRefusals(t *testing.T) {
	const src = `package demo

type S struct{ I int }

var elsewhere *S

// The returned object is another variable of the same pointer type.
func (s *S) Peer(i int) *S { s.I = i; return elsewhere }

// The stored value is an arithmetic expression, not the parameter itself.
func (s *S) Bumped(i int) *S { s.I = i + 1; return s }
`
	for _, function := range []string{"Peer", "Bumped"} {
		checkGuardRefusal(t, src, function)
	}
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the refusals fixture must be well typed: %v\n  source: %s", report.TypeErrors, src)
	}
	returned := wantResult(t, report, src, analysis.TargetStatement, "return elsewhere")
	if got := describeBound(returned); got != boundUnknown {
		t.Errorf("the return of another object reports %s, want it to stay unknown\n  reason: %s",
			got, returned.Reason)
	}
}
