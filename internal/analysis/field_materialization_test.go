package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// fieldPremise is the condition the relation rests on, restated here rather than
// shared with the rule so a change to the wording fails a test. The built-ins are
// assumed rather than asserted, and a sibling file could shadow any of the three.
const fieldPremise = "assuming make, len and copy resolve to the built-ins and the allocation succeeds, "

// TestFieldMaterializationStatesTheRelation covers the declarations the weaker
// relationship reads: one direct field of one value, materialized into a fresh
// destination of exactly that field's length and handed back.
//
// Reasoning: the relation is the clone family's over storage the declaration does not
// own, so it is weaker evidence and stays an explanation. The declaration keeps its
// unknown and states no storage measure, the copy keeps its own explanation where the
// operation stands, and the reason names the proved relation, the unit the field's own
// element fixes, the destination's length and capacity and why no whole bound follows.
// A value receiver states the same relation as a value parameter, because the root is
// the one value either way.
//
// Each essential clause is asserted on its own rather than as one reimplemented
// sentence, so a case fails on the clause it actually loses.
func TestFieldMaterializationStatesTheRelation(t *testing.T) {
	tests := []struct {
		name     string
		source   string
		target   string
		path     string
		unit     string
		capacity bool
	}{
		{
			name: "a value parameter",
			source: decl(
				"type CompiledPath struct{ parts []string }",
				"func Parts(c CompiledPath) []string { parts := make([]string, len(c.parts)); copy(parts, c.parts); return parts }",
			),
			target: "Parts", path: "c.parts", unit: "string descriptors",
		},
		{
			name: "a value receiver",
			source: decl(
				"type CompiledPath struct{ parts []string }",
				"func (c CompiledPath) Parts() []string { parts := make([]string, len(c.parts)); copy(parts, c.parts); return parts }",
			),
			target: "Parts", path: "c.parts", unit: "string descriptors",
		},
		{
			name: "a byte field",
			source: decl(
				"type Frame struct{ data []byte }",
				"func Raw(f Frame) []byte { out := make([]byte, len(f.data)); copy(out, f.data); return out }",
			),
			target: "Raw", path: "f.data", unit: "bytes",
		},
		{
			name: "an int field",
			source: decl(
				"type Rows struct{ items []int }",
				"func Dup(r Rows) []int { out := make([]int, len(r.items)); copy(out, r.items); return out }",
			),
			target: "Dup", path: "r.items", unit: "elements",
		},
		{
			name: "a proved capacity",
			source: decl(
				"type CompiledPath struct{ parts []string }",
				"func Parts(c CompiledPath) []string { parts := make([]string, len(c.parts), len(c.parts)); copy(parts, c.parts); return parts }",
			),
			target: "Parts", path: "c.parts", unit: "string descriptors", capacity: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.source)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			declaration := declarationOf(t, report, tc.target)
			for _, want := range []string{
				fieldPremise,
				"builds one fresh destination of len(" + tc.path + ") " + tc.unit,
				"copies exactly that many out of " + tc.path,
				"the destination's length and capacity are both len(" + tc.path + ") and nothing else is written",
				"the count is one field's length, which no parameter dimension of this declaration names",
				tc.target + " states no bound and no storage measure from it",
			} {
				if !strings.Contains(declaration.Reason, want) {
					t.Errorf("the declaration does not state %q:\n%s", want, declaration.Reason)
				}
			}
			// The relation names the proved capacity only where the make spelled one
			// out, and names the destination's capacity either way.
			spelled := strings.Contains(declaration.Reason, "as the capacity too")
			if spelled != tc.capacity {
				t.Errorf("the declaration states a spelled capacity = %v, want %v:\n%s",
					spelled, tc.capacity, declaration.Reason)
			}
			// The relation is an explanation and not a cost, so nothing else follows
			// from it: no bound, no measure, and the copy's own explanation stays
			// where the operation stands.
			claimFreeOfMeasures(t, declaration)
			call := onlyResultAt(t, report, tc.source, "copy(", analysis.TargetExpression, "")
			if !strings.Contains(call.Reason, copyPremise) {
				t.Errorf("the copy states %q, want it to keep its own explanation", call.Reason)
			}
			claimFreeOfMeasures(t, call)
		})
	}
}

// TestFieldMaterializationRefusesWhatItDoesNotOwn covers the declarations the weaker
// relationship has to leave alone.
//
// Reasoning: every one of these breaks a premise the relation rests on — a root the
// declaration does not own, a second value, a path that is not one direct field of the
// root, a length or a capacity the source does not prove equal, a result that is not
// the one unnamed plain slice of the same element, an alias standing over the field's
// slice or element, hidden work inside an operand, a shadowed built-in, a rejected
// type, a mutation, a reassignment or a return of another value. Each keeps the
// ordinary unknown, states none of the new wording and claims no measure, and a healthy
// neighbor beside it keeps what it earns.
//
// The targeted declaration has to be in the report for the refusal to mean anything,
// so the count is asserted too, including the fixture that declares the method twice.
func TestFieldMaterializationRefusesWhatItDoesNotOwn(t *testing.T) {
	const healthy = "func Good(x int) int { return x + 1 }"
	tests := []struct {
		name       string
		source     string
		duplicates bool
	}{
		{
			name: "another root",
			source: decl(
				"type Path struct{ parts []string }",
				"var fallback []string",
				"func Parts(c Path) []string { parts := make([]string, len(c.parts)); copy(parts, fallback); return parts }",
				healthy,
			),
		},
		{
			name: "a second value",
			source: decl(
				"type Path struct{ parts []string }",
				"func Parts(c Path, limit int) []string { parts := make([]string, len(c.parts)); copy(parts, c.parts); return parts }",
				healthy,
			),
		},
		{
			name: "a pointer parameter",
			source: decl(
				"type Path struct{ parts []string }",
				"func Parts(c *Path) []string { parts := make([]string, len(c.parts)); copy(parts, c.parts); return parts }",
				healthy,
			),
		},
		{
			name: "a pointer receiver",
			source: decl(
				"type Path struct{ parts []string }",
				"func (c *Path) Parts() []string { parts := make([]string, len(c.parts)); copy(parts, c.parts); return parts }",
				healthy,
			),
		},
		{
			name: "a generic receiver",
			source: decl(
				"type Box[T any] struct{ parts []string }",
				"func (b Box[T]) Parts() []string { parts := make([]string, len(b.parts)); copy(parts, b.parts); return parts }",
				healthy,
			),
		},
		{
			name: "a promoted field",
			source: decl(
				"type Inner struct{ parts []string }",
				"type Path struct{ Inner }",
				"func Parts(c Path) []string { parts := make([]string, len(c.parts)); copy(parts, c.parts); return parts }",
				healthy,
			),
		},
		{
			name: "a mutated destination",
			source: decl(
				"type Path struct{ parts []string }",
				"func Parts(c Path) []string { parts := make([]string, len(c.parts)); copy(parts, c.parts); parts[0] = \"x\"; return parts }",
				healthy,
			),
		},
		{
			name: "a reassigned destination",
			source: decl(
				"type Path struct{ parts []string }",
				"func Parts(c Path) []string { parts := make([]string, len(c.parts)); copy(parts, c.parts); parts = nil; return parts }",
				healthy,
			),
		},
		{
			name: "another field's length",
			source: decl(
				"type Path struct{ parts, other []string }",
				"func Parts(c Path) []string { parts := make([]string, len(c.other)); copy(parts, c.parts); return parts }",
				healthy,
			),
		},
		{
			name: "a length of n plus one",
			source: decl(
				"type Path struct{ parts []string }",
				"func Parts(c Path) []string { parts := make([]string, len(c.parts)+1); copy(parts, c.parts); return parts }",
				healthy,
			),
		},
		{
			name: "a doubled length",
			source: decl(
				"type Path struct{ parts []string }",
				"func Parts(c Path) []string { parts := make([]string, len(c.parts)+len(c.parts)); copy(parts, c.parts); return parts }",
				healthy,
			),
		},
		{
			name: "a capacity read from cap",
			source: decl(
				"type Path struct{ parts []string }",
				"func Parts(c Path) []string { parts := make([]string, len(c.parts), cap(c.parts)); copy(parts, c.parts); return parts }",
				healthy,
			),
		},
		{
			name: "a longer capacity",
			source: decl(
				"type Path struct{ parts []string }",
				"func Parts(c Path) []string { parts := make([]string, len(c.parts), len(c.parts)+1); copy(parts, c.parts); return parts }",
				healthy,
			),
		},
		{
			name: "hidden work in the length",
			source: decl(
				"type Path struct{ parts []string }",
				"func widen(xs []string) []string { return xs }",
				"func Parts(c Path) []string { parts := make([]string, len(widen(c.parts))); copy(parts, c.parts); return parts }",
				healthy,
			),
		},
		{
			name: "a selector call operand",
			source: decl(
				"type Path struct{ parts []string }",
				"func (c Path) Segments() []string { return c.parts }",
				"func Parts(c Path) []string { parts := make([]string, len(c.Segments())); copy(parts, c.Segments()); return parts }",
				healthy,
			),
		},
		{
			name: "hidden work in the copy",
			source: decl(
				"type Path struct{ parts []string }",
				"func widen(xs []string) []string { return xs }",
				"func Parts(c Path) []string { parts := make([]string, len(c.parts)); copy(parts, widen(c.parts)); return parts }",
				healthy,
			),
		},
		{
			name: "a copy into the destination itself",
			source: decl(
				"type Path struct{ parts []string }",
				"func Parts(c Path) []string { parts := make([]string, len(c.parts)); copy(parts, parts); return parts }",
				healthy,
			),
		},
		{
			name: "a shadowed len",
			source: decl(
				"type Path struct{ parts []string }",
				"func len(xs []string) int { return 0 }",
				"func Parts(c Path) []string { parts := make([]string, len(c.parts)); copy(parts, c.parts); return parts }",
				healthy,
			),
		},
		{
			name: "a shadowed copy",
			source: decl(
				"type Path struct{ parts []string }",
				"func copy(dst, src []string) {}",
				"func Parts(c Path) []string { parts := make([]string, len(c.parts)); copy(parts, c.parts); return parts }",
				healthy,
			),
		},
		{
			name: "a type declared twice",
			source: decl(
				"type Path struct{ parts []string }",
				"type Path struct{ parts []string }",
				"func Parts(c Path) []string { parts := make([]string, len(c.parts)); copy(parts, c.parts); return parts }",
				healthy,
			),
		},
		{
			name: "a rejected element",
			source: decl(
				`import "github.com/example/nope/nope"`,
				"type Path struct{ parts []nope.Missing }",
				"func Parts(c Path) []string { parts := make([]string, len(c.parts)); copy(parts, c.parts); return parts }",
				healthy,
			),
		},
		{
			name: "an aliased destination type",
			source: decl(
				"type Path struct{ parts []string }",
				"type Strings = []string",
				"func Parts(c Path) Strings { parts := make(Strings, len(c.parts)); copy(parts, c.parts); return parts }",
				healthy,
			),
		},
		{
			name: "a wrong return",
			source: decl(
				"type Path struct{ parts []string }",
				"func Parts(c Path) []string { parts := make([]string, len(c.parts)); copy(parts, c.parts); return c.parts }",
				healthy,
			),
		},
		{
			name: "an aliased field type",
			source: decl(
				"type Strings = []string",
				"type Path struct{ parts Strings }",
				"func Parts(c Path) []string { parts := make([]string, len(c.parts)); copy(parts, c.parts); return parts }",
				healthy,
			),
		},
		{
			name: "an aliased field element",
			source: decl(
				"type Word = string",
				"type Path struct{ parts []Word }",
				"func Parts(c Path) []string { parts := make([]string, len(c.parts)); copy(parts, c.parts); return parts }",
				healthy,
			),
		},
		{
			name: "an aliased result",
			source: decl(
				"type Strings = []string",
				"type Path struct{ parts []string }",
				"func Parts(c Path) Strings { parts := make([]string, len(c.parts)); copy(parts, c.parts); return parts }",
				healthy,
			),
		},
		{
			name: "a named result",
			source: decl(
				"type Path struct{ parts []string }",
				"func Parts(c Path) (out []string) { parts := make([]string, len(c.parts)); copy(parts, c.parts); return parts }",
				healthy,
			),
		},
		{
			name: "an interface result",
			source: decl(
				"type Path struct{ parts []string }",
				"func Parts(c Path) any { parts := make([]string, len(c.parts)); copy(parts, c.parts); return parts }",
				healthy,
			),
		},
		{
			name: "differing nested paths",
			source: decl(
				"type Inner struct{ first, second []string }",
				"type Path struct{ meta Inner }",
				"func Parts(c Path) []string { parts := make([]string, len(c.meta.first)); copy(parts, c.meta.second); return parts }",
				healthy,
			),
		},
		{
			name:       "a second declaration of the method",
			duplicates: true,
			source: decl(
				"type Path struct{ parts []string }",
				"func (c Path) Parts() []string { parts := make([]string, len(c.parts)); copy(parts, c.parts); return parts }",
				"func (c Path) Parts() []string { parts := make([]string, len(c.parts)); copy(parts, c.parts); return parts }",
				healthy,
			),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.source)
			// Only the declaration under test is held to the refusal. A helper beside
			// it keeps the bound its own shape earns, and so does the healthy neighbor.
			found := 0
			for _, result := range report.Results {
				if result.Kind != analysis.TargetFunction || result.Name != "Parts" {
					continue
				}
				found++
				if strings.Contains(result.Reason, "builds one fresh destination") {
					t.Errorf("Parts states the field relation: %s", result.Reason)
				}
				claimFreeOfMeasures(t, result)
			}
			want := 1
			if tc.duplicates {
				want = 2
			}
			if found != want {
				t.Fatalf("the report holds %d declarations named Parts, want %d:\n%s",
					found, want, dumpResults(report))
			}
			if got := describeBound(declarationOf(t, report, "Good")); got != establishedBound {
				t.Errorf("Good states %s, want %s:\n%s", got, establishedBound, dumpResults(report))
			}
		})
	}
}
