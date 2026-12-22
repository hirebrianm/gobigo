package analysis_test

import (
	"testing"
)

// The isolated checker installs no importer, so a type spelling a member of an
// unloaded import keeps the checker's Invalid type, and two distinct members
// collapse into one shape. A setter or a direct return proved from that
// collapsed identity accepts code the real compiler rejects. Every fixture
// below pins the compiler's own diagnostic first, then requires the analysis
// to refuse the proof: the structural walk rejects an invalid placeholder
// anywhere in a component's identity, so the gate no longer relies on the
// collapsed shapes reading as one type. The controls at the end hold matched
// local nested and recursive named shapes, compile cleanly, and must still be
// proved: a named type's identity is settled even when it references an
// import, so the walk stops at the name and the matched proof stands.

// TestDescriptorIdentityRefusesNestedSetterMismatch covers the locked setter
// over two nested slices of distinct strings members: the parameter is
// [][]strings.Builder while the field declares [][]strings.Reader. The real
// compiler rejects the assignment, pinned below at the one operand; the
// isolated checker loads no signature, so it reports nothing here, and the two
// inner members read as one Invalid, the collapse the structural walk now
// refuses. The declaration keeps its unknown bound and the report earns no
// modeled-operation flag.
func TestDescriptorIdentityRefusesNestedSetterMismatch(t *testing.T) {
	const src = `package demo

import (
	"strings"
	"sync"
)

type Engine struct{ peers [][]strings.Reader; mu sync.Mutex }

func (e *Engine) SetPeers(p [][]strings.Builder) { e.mu.Lock(); defer e.mu.Unlock(); e.peers = p }
`
	checkFixtureIllTyped(t, src, "p }",
		"cannot use p (variable of type [][]strings.Builder) as [][]strings.Reader value in assignment")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the isolated checker reports nothing for this fixture: %v", report.TypeErrors)
	}
	declaration := declarationOf(t, report, "SetPeers")
	if got := describeBound(declaration); got != boundUnknown {
		t.Errorf("function: bound = %s, want %s\n  reason: %s", got, boundUnknown, declaration.Reason)
	}
	if report.ModeledOperation {
		t.Error("the report says a modeled operation was classified for a refused setter")
	}
	if hasLimitation(report, "modeled operations contribute to conditional bounds") {
		t.Errorf("the limitation claims a modeled exception for a refused setter: %v", report.Limitations)
	}
}

// TestDescriptorIdentityRefusesNestedReturnMismatch covers the direct single
// return over the same collapsed pair: the returned variable is
// [][]strings.Builder while the declared result is [][]strings.Reader. The
// compiler rejects the return, pinned below at the returned operand; the
// structural walk refuses the declared result, so the rule proves nothing and
// the declaration keeps its unknown bound.
func TestDescriptorIdentityRefusesNestedReturnMismatch(t *testing.T) {
	const src = `package demo

import "strings"

var built [][]strings.Builder

func Get() [][]strings.Reader { return built }
`
	checkFixtureIllTyped(t, src, "built }",
		"cannot use built (variable of type [][]strings.Builder) as [][]strings.Reader value in return statement")
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the isolated checker reports nothing for this fixture: %v", report.TypeErrors)
	}
	declaration := declarationOf(t, report, "Get")
	if got := describeBound(declaration); got != boundUnknown {
		t.Errorf("function: bound = %s, want %s\n  reason: %s", got, boundUnknown, declaration.Reason)
	}
}

// TestDescriptorIdentityRefusesStructuralMismatchShapes covers the distinct
// structural shapes the collapse takes: a function result, an interface
// method result, a struct field, a channel element and a map element, each
// spelling strings.Builder on the returned side and strings.Reader on the
// declared side. The compiler rejects every one, pinned below at the returned
// operand, and the structural walk refuses every declared result, so each
// declaration keeps its unknown bound.
func TestDescriptorIdentityRefusesStructuralMismatchShapes(t *testing.T) {
	tests := []struct {
		name    string
		src     string
		anchor  string
		message string
	}{
		{
			name: "a function result",
			src: `package demo

import "strings"

var fns []func() strings.Builder

func Get() []func() strings.Reader { return fns }
`,
			anchor:  "fns }",
			message: "cannot use fns (variable of type []func() strings.Builder) as []func() strings.Reader value in return statement",
		},
		{
			name: "an interface method result",
			src: `package demo

import "strings"

var rd interface{ Read() strings.Builder }

func Get() interface{ Read() strings.Reader } { return rd }
`,
			anchor: "rd }",
			// The compiler's own explanation of the method mismatch follows
			// the assignment error, and the two continuation lines carry the
			// have and want spellings the checker recovered.
			message: "cannot use rd (variable of type interface{Read() strings.Builder}) as interface{Read() strings.Reader} value in return statement: " +
				"interface{Read() strings.Builder} does not implement interface{Read() strings.Reader} (wrong type for method Read)" +
				"\n\t\thave Read() strings.Builder" +
				"\n\t\twant Read() strings.Reader",
		},
		{
			name: "a struct field",
			src: `package demo

import "strings"

var cols []struct{ v strings.Builder }

func Get() []struct{ v strings.Reader } { return cols }
`,
			anchor:  "cols }",
			message: "cannot use cols (variable of type []struct{v strings.Builder}) as []struct{v strings.Reader} value in return statement",
		},
		{
			name: "a channel element",
			src: `package demo

import "strings"

var ch chan []strings.Builder

func Get() chan []strings.Reader { return ch }
`,
			anchor:  "ch }",
			message: "cannot use ch (variable of type chan []strings.Builder) as chan []strings.Reader value in return statement",
		},
		{
			name: "a map element",
			src: `package demo

import "strings"

var m map[string][]strings.Builder

func Get() map[string][]strings.Reader { return m }
`,
			anchor:  "m }",
			message: "cannot use m (variable of type map[string][]strings.Builder) as map[string][]strings.Reader value in return statement",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkFixtureIllTyped(t, tt.src, tt.anchor, tt.message)
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped {
				t.Fatalf("the isolated checker reports nothing for this fixture: %v", report.TypeErrors)
			}
			declaration := declarationOf(t, report, "Get")
			if got := describeBound(declaration); got != boundUnknown {
				t.Errorf("function: bound = %s, want %s\n  reason: %s", got, boundUnknown, declaration.Reason)
			}
		})
	}
}

// TestDescriptorIdentityAdmitsMatchedLocalNestedSetter covers the control the
// nested mismatch rests on: the parameter and the field both declare
// [][]Bundle over one local named struct whose own field references
// strings.Reader. The fixture compiles cleanly, the walk stops at the named
// type — its identity is settled even though the field references an import
// the checker never loads — and the locked setter is proved as usual.
func TestDescriptorIdentityAdmitsMatchedLocalNestedSetter(t *testing.T) {
	const src = `package demo

import (
	"strings"
	"sync"
)

type Bundle struct{ r strings.Reader }

type Engine struct{ rows [][]Bundle; mu sync.Mutex }

func (e *Engine) SetRows(rows [][]Bundle) { e.mu.Lock(); defer e.mu.Unlock(); e.rows = rows }
`
	checkFixtureClean(t, src)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the valid fixture is not well typed: %v", report.TypeErrors)
	}
	if !report.ModeledOperation {
		t.Error("the report does not say a modeled operation was classified")
	}
	wantLockedSetterDeclaration(t, report, src, "func (e *Engine) Set")
	wantLockedSetterAssignment(t, report, src, "e.rows = rows")
}

// TestDescriptorIdentityAdmitsRecursiveNamedSetter covers the recursive named
// control: Node refers to itself, the parameter and the field both declare
// *Node, the fixture compiles cleanly, and the walk stops at the named type,
// so the self-reference never loops. The setter is proved as usual.
func TestDescriptorIdentityAdmitsRecursiveNamedSetter(t *testing.T) {
	const src = `package demo

import "sync"

type Node struct{ next *Node }

type Engine struct{ head *Node; mu sync.Mutex }

func (e *Engine) SetHead(n *Node) { e.mu.Lock(); defer e.mu.Unlock(); e.head = n }
`
	checkFixtureClean(t, src)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the valid fixture is not well typed: %v", report.TypeErrors)
	}
	if !report.ModeledOperation {
		t.Error("the report does not say a modeled operation was classified")
	}
	wantLockedSetterDeclaration(t, report, src, "func (e *Engine) Set")
	wantLockedSetterAssignment(t, report, src, "e.head = n")
}

// TestDescriptorIdentityAdmitsMatchedLocalNestedReturn covers the matched
// direct return over the same nested local named shape: the returned variable
// and the declared result both read [][]Bundle, the fixture compiles cleanly,
// and the return keeps its established bound with no assumption.
func TestDescriptorIdentityAdmitsMatchedLocalNestedReturn(t *testing.T) {
	const src = `package demo

import "strings"

type Bundle struct{ r strings.Reader }

var rows [][]Bundle

func Get() [][]Bundle { return rows }
`
	checkFixtureClean(t, src)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the valid fixture is not well typed: %v", report.TypeErrors)
	}
	declaration := declarationOf(t, report, "Get")
	if got := describeBound(declaration); got != establishedBound {
		t.Errorf("function: bound = %s, want %s\n  reason: %s", got, establishedBound, declaration.Reason)
	}
	if len(declaration.Time.Assumptions) != 0 {
		t.Errorf("function: assumptions = %q, want none", declaration.Time.Assumptions)
	}
}
