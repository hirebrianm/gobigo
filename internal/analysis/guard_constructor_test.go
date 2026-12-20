package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// guardConstructorHeader holds the self-contained types the fixtures build.
// Node carries a field so a near miss can test one, Handle is the keyed
// constructor's type, and Entry gives the positional literal a pointer field
// beside a scalar one.
const guardConstructorHeader = `type Node struct{ Next *Node }
type Handle struct{ P *Node }
type Entry struct {
	Source *Node
	Offset int64
}`

// TestGuardConstructorShapes covers the two constructor forms the rule
// proves, keyed and positional, plus one parameter spelled as an alias of the
// pointer. Each fixture is well typed on its own, each proof is conditional
// on the nil-shadowing and storage preconditions once each, names the one
// pointer test, the two paths and the one pointer, and claims no space.
func TestGuardConstructorShapes(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"Keyed", decl(guardConstructorHeader, `func New(p *Node) *Handle {
	if p == nil {
		return nil
	}
	return &Handle{P: p}
}`)},
		{"Positional", decl(guardConstructorHeader, `func New(n *Node) *Entry {
	if n == nil {
		return nil
	}
	return &Entry{n, -1}
}`)},
		{"Aliased parameter", decl(guardConstructorHeader, `type NodeRef = *Node

func New(p NodeRef) *Handle {
	if p == nil {
		return nil
	}
	return &Handle{P: p}
}`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			result := declarationOf(t, report, "New")
			if got := describeBound(result); got != conditionalBound {
				t.Fatalf("bound = %s, want %s\n  reason: %s", got, conditionalBound, result.Reason)
			}
			if result.Time.Certainty != analysis.CertaintyConditional {
				t.Errorf("certainty = %v, want conditional", result.Time.Certainty)
			}
			nilSeen, storageSeen := false, false
			for _, assumption := range result.Time.Assumptions {
				switch {
				case strings.Contains(assumption, "predeclared nil is not shadowed"):
					nilSeen = true
				case strings.Contains(assumption, "obtaining storage"):
					storageSeen = true
				}
			}
			if !nilSeen || !storageSeen || len(result.Time.Assumptions) != 2 {
				t.Errorf("assumptions = %v, want the nil-shadowing and storage preconditions once each",
					result.Time.Assumptions)
			}
			if result.Space != nil || carriesAForeignFact(result) {
				t.Errorf("carried facts: %+v", result)
			}
			if !strings.Contains(result.Reason, "nil-guarded constructor") {
				t.Errorf("reason %q does not name the shape", result.Reason)
			}
			joined := strings.Join(result.Time.Evidence, " ")
			for _, part := range []string{"one nil test and one constructor return", "tests one pointer parameter",
				"returns the predeclared nil", "fixed number of fields", "one fixed-size pointer",
				"performs no other work"} {
				if !strings.Contains(joined, part) {
					t.Errorf("evidence lacks %q: %s", part, joined)
				}
			}
			for _, forbidden := range []string{"allocat", "heap", "escap", "safety", "budget", "measure"} {
				if strings.Contains(joined+result.Reason, forbidden) {
					t.Errorf("proof claims %q: %s %s", forbidden, result.Reason, joined)
				}
			}
		})
	}
}

// TestGuardConstructorConditionForms covers the accepted spellings of the
// test: nil on either side and with or without parentheses. Every form rests
// on the same two preconditions.
func TestGuardConstructorConditionForms(t *testing.T) {
	for _, tc := range []struct{ name, condition string }{
		{"Reversed", "nil == p"},
		{"Parenthesized", "(p) == (nil)"},
		{"Parenthesized parameter", "(p) == nil"},
		{"Double parenthesized", "((p == nil))"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := decl(guardConstructorHeader, `func New(p *Node) *Handle {
	if `+tc.condition+` {
		return nil
	}
	return &Handle{P: p}
}`)
			checkGuardReturn(t, src, "New", conditionalBound, 2)
		})
	}
}

// TestGuardConstructorDeclarationOnly pins where the proof lands: the
// declaration carries the conditional bound and the rule's own reason, while
// the guard statement and both returns stay unknown. The proof is the
// declaration's alone.
func TestGuardConstructorDeclarationOnly(t *testing.T) {
	src := decl(guardConstructorHeader, `func New(p *Node) *Handle {
	if p == nil {
		return nil
	}
	return &Handle{P: p}
}`)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	result := declarationOf(t, report, "New")
	if got := describeBound(result); got != conditionalBound {
		t.Fatalf("bound = %s, want %s\n  reason: %s", got, conditionalBound, result.Reason)
	}
	if !strings.Contains(result.Reason, "nil-guarded constructor") {
		t.Errorf("reason %q does not name the shape", result.Reason)
	}
	for _, anchor := range []string{"if p == nil {", "return nil", "return &Handle{P: p}"} {
		stmt := findResult(t, report, src, analysis.TargetStatement, anchor)
		if stmt == nil {
			t.Fatalf("no statement result for %q", anchor)
		}
		if got := describeBound(*stmt); got != boundUnknown {
			t.Errorf("%q reports %s, want it to stay unknown", anchor, got)
		}
	}
}

// TestGuardConstructorNearMisses covers the well-typed shapes the rule turns
// away: a wrong comparison, an initializer or an else arm, extra work in the
// guard or after it, a guard that returns anything but nil, a test of
// something other than the parameter itself, a shadowed nil, a method, a map
// parameter, a signature the single-result rule does not read, implicit
// boxing of the pointer into an interface field, and a literal the
// constructor rule does not accept. Each fixture is well typed on its own, so
// the refusals are the rule's, not the checker's.
func TestGuardConstructorNearMisses(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"not equal test", decl(guardConstructorHeader, `func New(p *Node) *Handle {
	if p != nil {
		return nil
	}
	return &Handle{P: p}
}`)},
		{"initializer", decl(guardConstructorHeader, `func New(p *Node) *Handle {
	if q := p; q == nil {
		return nil
	}
	return &Handle{P: p}
}`)},
		{"else arm", decl(guardConstructorHeader, `func New(p *Node) *Handle {
	if p == nil {
		return nil
	} else {
		_ = 1
	}
	return &Handle{P: p}
}`)},
		{"extra statement in guard", decl(guardConstructorHeader, `func New(p *Node) *Handle {
	if p == nil {
		_ = 1
		return nil
	}
	return &Handle{P: p}
}`)},
		{"extra statement after guard", decl(guardConstructorHeader, `func New(p *Node) *Handle {
	if p == nil {
		return nil
	}
	_ = 1
	return &Handle{P: p}
}`)},
		{"guard returns a value", decl(guardConstructorHeader, `func New(p *Node) *Handle {
	if p == nil {
		return &Handle{}
	}
	return &Handle{P: p}
}`)},
		{"other variable tested", decl(guardConstructorHeader, `var other *Node

func New(p *Node) *Handle {
	if other == nil {
		return nil
	}
	return &Handle{P: p}
}`)},
		{"field tested", decl(guardConstructorHeader, `func New(p *Node) *Handle {
	if p.Next == nil {
		return nil
	}
	return &Handle{P: p}
}`)},
		{"shadowed nil", decl("type Handle struct{ P *Handle }", `var nil = &Handle{}`, `func New(p *Handle) *Handle {
	if p == nil {
		return nil
	}
	return &Handle{P: p}
}`)},
		{"value outside the constructor", decl(guardConstructorHeader, `var seed = &Node{}

func New(p *Node) *Handle {
	if p == nil {
		return nil
	}
	return &Handle{P: seed}
}`)},
		{"method", decl(guardConstructorHeader, `func (h *Handle) New(p *Node) *Handle {
	if p == nil {
		return nil
	}
	return &Handle{P: p}
}`)},
		{"named result", decl(guardConstructorHeader, `func New(p *Node) (out *Handle) {
	if p == nil {
		return nil
	}
	return &Handle{P: p}
}`)},
		{"two results", decl(guardConstructorHeader, `func New(p *Node) (*Handle, error) {
	if p == nil {
		return nil, nil
	}
	return &Handle{P: p}, nil
}`)},
		{"two parameters", decl(guardConstructorHeader, `func New(p, q *Node) *Handle {
	if p == nil {
		return nil
	}
	return &Handle{P: p}
}`)},
		{"variadic parameter", decl(guardConstructorHeader, `func New(p ...*Node) *Handle {
	if p == nil {
		return nil
	}
	return &Handle{}
}`)},
		{"map parameter", decl(guardConstructorHeader, `func New(m map[string]int) *Entry {
	if m == nil {
		return nil
	}
	return &Entry{Offset: 1}
}`)},
		{"generic", decl(guardConstructorHeader, `func New[T any](p *Node) *Handle {
	if p == nil {
		return nil
	}
	return &Handle{P: p}
}`)},
		{"implicit boxing", decl(guardConstructorHeader,
			"type Payload struct{ Data any }", `func New(p *Node) *Payload {
	if p == nil {
		return nil
	}
	return &Payload{Data: p}
}`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardRefusal(t, tc.src, "New")
		})
	}
}

// TestGuardConstructorBlankName pins that the rule reads no declaration the
// package cannot name: a blank function carries the constructor's exact
// shape, and the refusal is the rule's own.
func TestGuardConstructorBlankName(t *testing.T) {
	src := decl(guardConstructorHeader, `func _(p *Node) *Handle {
	if p == nil {
		return nil
	}
	return &Handle{P: p}
}`)
	checkGuardRefusal(t, src, "_")
}

// TestGuardConstructorIllTyped keeps the checker's diagnostics apart from the
// rule's refusals: a declaration the checker rejects stays unknown whatever
// shape it spells.
func TestGuardConstructorIllTyped(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"nil test on a scalar parameter", decl(guardConstructorHeader, `func New(p int) *Handle {
	if p == nil {
		return nil
	}
	return &Handle{P: p}
}`)},
		{"field of the wrong type", decl(guardConstructorHeader, `func New(p *Handle) *Handle {
	if p == nil {
		return nil
	}
	return &Handle{P: p}
}`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGuardIllTyped(t, tc.src, "New")
		})
	}
}

// TestGuardConstructorPackageOrder pins that the proof does not depend on
// declaration or file order: the type may follow the function in one file, or
// sit in a sibling that sorts before or after it. The checker sees the whole
// package at once, and both assumptions remain in package mode.
func TestGuardConstructorPackageOrder(t *testing.T) {
	const types = "type Node struct{}\ntype Handle struct{ P *Node }"
	const use = "func New(p *Node) *Handle {\n\tif p == nil {\n\t\treturn nil\n\t}\n\treturn &Handle{P: p}\n}"
	single := "package demo\n\n" + use + "\n\n" + types + "\n"
	report, _ := analyzeSource(t, single)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	result := declarationOf(t, report, "New")
	if got := describeBound(result); got != conditionalBound {
		t.Errorf("function before type: bound = %s, want %s\n  reason: %s", got, conditionalBound, result.Reason)
	}
	for _, order := range [][]source.Snapshot{
		{packageInput("a_use.go", use), packageInput("z_types.go", types)},
		{packageInput("z_types.go", types), packageInput("a_use.go", use)},
	} {
		files, set := syntax.DiscoverTogether(order)
		reports := packageReports(t, files, set)
		found := false
		for _, report := range reports {
			if report.IllTyped {
				t.Errorf("split package report %s is ill typed: %v", report.Path, report.TypeErrors)
			}
			for _, result := range report.Results {
				if result.Kind != analysis.TargetFunction || result.Name != "New" {
					continue
				}
				found = true
				if got := describeBound(result); got != conditionalBound {
					t.Errorf("split package: bound = %s, want %s\n  reason: %s", got, conditionalBound, result.Reason)
				}
				if len(result.Time.Assumptions) != 2 {
					t.Errorf("split package: assumptions = %v", result.Time.Assumptions)
				}
			}
		}
		if !found {
			t.Error("no New result in the package reports")
		}
	}
}
