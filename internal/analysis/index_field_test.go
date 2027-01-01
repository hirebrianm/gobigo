package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// Key is scalar. Payload is a slice, even when its length is zero.
const rowTypes = "type Row struct{ Key int; Payload []byte }\ntype Rows []Row"

// wantEstablishedConstant asserts one established Θ(1) bound with no assumptions.
func wantEstablishedConstant(t *testing.T, label string, result analysis.Result) {
	t.Helper()
	if describeBound(result) != establishedBound || len(result.Time.Assumptions) != 0 {
		t.Errorf("%s: bound = %s with %d assumptions (%v), want %s\n  reason: %s",
			label, describeBound(result), len(result.Time.Assumptions), result.Time.Assumptions,
			establishedBound, result.Reason)
	}
}

// TestIndexedScalarFieldAccess covers the shapes the rule accepts: a direct
// fixed-width scalar field of one element of a slice, read, returned and
// written, on unnamed and named slice types and on aliased element types.
func TestIndexedScalarFieldAccess(t *testing.T) {
	tests := []struct{ name, src, anchor, function string }{
		{
			"named slice method",
			decl(rowTypes, "func (r Rows) Less(i, j int) bool { return r[i].Key < r[j].Key }"),
			"return r[i].Key", "Less",
		},
		{
			"unnamed slice return",
			decl(rowTypes, "func first(xs []Row) int { return xs[0].Key }"),
			"return xs[0].Key", "first",
		},
		{
			"aliased element type",
			decl(rowTypes, "type Pair = Row", "func key(xs []Pair) int { return xs[0].Key }"),
			"return xs[0].Key", "key",
		},
		{
			"aliased named slice",
			decl(rowTypes, "type RowSet = Rows", "func first(rs RowSet) int { return rs[0].Key }"),
			"return rs[0].Key", "first",
		},
		{
			"field write",
			decl(rowTypes, "func bump(xs Rows, i int) { xs[i].Key = i }"),
			"xs[i].Key = i", "bump",
		},
		{
			"field increment",
			decl(rowTypes, "func bump(xs Rows, i int) { xs[i].Key++ }"),
			"xs[i].Key++", "bump",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			wantEstablishedConstant(t, "declaration", declarationOf(t, report, tc.function))
			wantEstablishedConstant(t, "statement", resultAt(t, report, tc.src, tc.anchor))
		})
	}
}

// TestIndexedScalarFieldConditionalSubscript covers the subscript whose own
// computation carries an assumption: len(rows)-1 keeps the built-in shadowing
// precondition and must never read as an established constant.
func TestIndexedScalarFieldConditionalSubscript(t *testing.T) {
	src := decl(rowTypes, "func last(xs Rows) int { return xs[len(xs)-1].Key }")
	report, _ := analyzeSource(t, src)
	statement := resultAt(t, report, src, "return xs[len(xs)-1].Key")
	if describeBound(statement) != conditionalBound {
		t.Fatalf("statement bound = %s, want %s\n  reason: %s",
			describeBound(statement), conditionalBound, statement.Reason)
	}
	if len(statement.Time.Assumptions) != 1 || !strings.Contains(statement.Time.Assumptions[0], "shadowed") {
		t.Errorf("statement carries %d assumptions, want the one len shadowing assumption: %v",
			len(statement.Time.Assumptions), statement.Time.Assumptions)
	}
	declaration := declarationOf(t, report, "last")
	if describeBound(declaration) != conditionalBound {
		t.Errorf("declaration bound = %s, want %s", describeBound(declaration), conditionalBound)
	}
}

// A callback or a scan used as an index must prevent a constant bound.
//
// The scan is a costable operand now: a proved one-pass traversal over the caller's
// own slice states Θ(1 + n) for the call itself. A subscript still has to be a
// constant, so the enclosing statement is refused and the refusal says the subscript
// grows rather than naming a callee the rules do not hold.
func TestIndexedScalarFieldIndexCost(t *testing.T) {
	unknownCallback := decl(rowTypes,
		"func pick(xs Rows, next func() int) int { return xs[next()].Key }")
	report, _ := analyzeSource(t, unknownCallback)
	statement := resultAt(t, report, unknownCallback, "return xs[next()].Key")
	wantUnknown(t, statement, "call to next")

	scan := decl(rowTypes,
		"func total(xs []int) int { sum := 0; for _, v := range xs { sum += v }; return sum }",
		"func pick(xs []int, rows Rows) int { return rows[total(xs)].Key }")
	report, _ = analyzeSource(t, scan)
	operand := resultAt(t, report, scan, "total(xs)")
	if got := describeBound(operand); got != "Θ(1 + n)/established" {
		t.Errorf("total(xs) is %s, want Θ(1 + n)/established\n  reason: %s", got, operand.Reason)
	}
	statement = resultAt(t, report, scan, "return rows[total(xs)].Key")
	wantUnknown(t, statement, "grows with an input size")
}

// TestIndexedScalarFieldNegative covers the shapes that keep the ordinary
// classifications: aggregates and promoted fields, pointer elements, maps,
// computed bases, non-integer subscripts and type-erroneous input. None may
// claim a bound and none may panic.
func TestIndexedScalarFieldNegative(t *testing.T) {
	tests := []struct{ name, src, anchor, reason string }{
		{
			"slice field",
			decl(rowTypes, "func grab(xs Rows) []byte { return xs[0].Payload }"),
			"return xs[0].Payload", "not a resolved fixed-width scalar",
		},
		{
			"aggregate field",
			decl("type Cell struct{ Block [8]byte }", "func grab(xs []Cell) [8]byte { return xs[0].Block }"),
			"return xs[0].Block", "not a resolved fixed-width scalar",
		},
		{
			"promoted field",
			decl(rowTypes, "type Wrap struct{ Row }",
				"func key(ws []Wrap) int { return ws[0].Key }"),
			"return ws[0].Key", "not a fixed-width scalar",
		},
		{
			"pointer element",
			decl(rowTypes, "func key(ps []*Row) int { return ps[0].Key }"),
			"return ps[0].Key", "not a fixed-width scalar",
		},
		{
			"map value",
			decl(rowTypes, "func key(m map[int]Row) int { return m[0].Key }"),
			"return m[0].Key", "slice or array",
		},
		{
			"computed slice base",
			decl(rowTypes, "func key() int { return make(Rows, 1)[0].Key }"),
			"return make(Rows, 1)[0].Key", "not a plain reference",
		},
		{
			"non-integer subscript",
			decl(rowTypes, `func key(xs Rows) int { return xs["no"].Key }`),
			"return xs[\"no\"].Key", "not a resolved integer subscript",
		},
		{
			"callback index in a store",
			decl(rowTypes, "func set(xs Rows, next func() int) { xs[next()].Key = 0 }"),
			"xs[next()].Key = 0", "call to next",
		},
		{
			"unknown field",
			decl(rowTypes, "func key(xs Rows) int { return xs[0].Missing }"),
			"return xs[0].Missing", "is not resolved",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			statement := resultAt(t, report, tc.src, tc.anchor)
			wantUnknown(t, statement, tc.reason)
		})
	}
}
