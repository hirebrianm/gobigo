package annotate_test

import (
	"go/ast"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// The enclosing slot matters even when an inner function literal has a body
// containing ordinary standalone statements.
func TestInsertSkipsAdditionalExpressionInteriors(t *testing.T) {
	cases := []struct {
		name, src, reason string
	}{
		{"select send header", "package p\n\nfunc F(ch chan int) {\n\tselect {\n\tcase ch <- func() int {\n\t\tv := 1\n\t\treturn v\n\t}():\n\tdefault:\n\t}\n\t_ = 0\n}\n", "control-structure header"},
		{"select receive header", "package p\n\nfunc F(ch chan int) {\n\tselect {\n\tcase <-func() chan int {\n\t\tv := ch\n\t\treturn v\n\t}():\n\tdefault:\n\t}\n\t_ = 0\n}\n", "control-structure header"},
		{"binary operand", "package p\n\nfunc F() {\n\tx := 1 + func() int {\n\t\tv := 2\n\t\treturn v\n\t}()\n\t_ = x\n}\n", "expression operand"},
		{"unary operand", "package p\n\nfunc F() {\n\tx := -func() int {\n\t\tv := 2\n\t\treturn v\n\t}()\n\t_ = x\n}\n", "expression operand"},
		{"index expression", "package p\n\nfunc F(xs []int) {\n\tx := xs[func() int {\n\t\tv := 0\n\t\treturn v\n\t}()]\n\t_ = x\n}\n", "expression operand"},
		{"slice expression", "package p\n\nfunc F(xs []int) {\n\tx := xs[:func() int {\n\t\tv := 0\n\t\treturn v\n\t}()]\n\t_ = x\n}\n", "expression operand"},
		{"selector expression", "package p\n\nfunc F() {\n\tx := func() struct{ N int } {\n\t\tv := 1\n\t\treturn struct{ N int }{v}\n\t}().N\n\t_ = x\n}\n", "expression operand"},
		{"type assertion", "package p\n\nfunc F() {\n\tx := func() any {\n\t\tv := 1\n\t\treturn v\n\t}().(int)\n\t_ = x\n}\n", "expression operand"},
		{"pointer dereference", "package p\n\nfunc F() {\n\tx := *func() *int {\n\t\tv := 1\n\t\treturn &v\n\t}()\n\t_ = x\n}\n", "expression operand"},
		{"go call", "package p\n\nfunc F() {\n\tgo func() {\n\t\tv := 1\n\t\t_ = v\n\t}()\n\t_ = 0\n}\n", "go statement"},
		{"defer call", "package p\n\nfunc F() {\n\tdefer func() {\n\t\tv := 1\n\t\t_ = v\n\t}()\n\t_ = 0\n}\n", "defer statement"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snap, file := discoverOne(t, tc.src)
			requireParsed(t, file)
			inside := nodeWhere(t, file, func(n *syntax.Node) bool { return isAssign(n) && underFuncLit(n) })
			// The final assignment is outside the excluded interior and must
			// retain its annotation in the same transformation.
			var outside *syntax.Node
			for _, n := range file.Nodes {
				if isAssign(n) && !underFuncLit(n) {
					outside = n
				}
			}
			if outside == nil {
				t.Fatal("fixture lacks independent assignment")
			}
			res := runInsert(t, snap, file, []annotate.Request{
				{Target: inside, Annotation: compact(field("Time", "O(1)"))},
				{Target: outside, Annotation: compact(field("Time", "O(1)"))},
			})
			if res.Outcome != annotate.OutcomeInserted || len(res.Plan.Placements) != 1 || len(res.Plan.Skips) != 1 {
				t.Fatalf("outcome=%v placements=%d skips=%d reason=%q; want one insertion and one skip", res.Outcome, len(res.Plan.Placements), len(res.Plan.Skips), res.Reason)
			}
			requireSkipReason(t, res, tc.reason)
			requireRoundTrip(t, snap, res)
		})
	}
}

// A local GenDecl has the same statement boundary as its DeclStmt wrapper.
// Requesting the inner AST node must not bypass label or shared-line guards.
func TestInsertChecksLocalGenDeclBoundary(t *testing.T) {
	for _, tc := range []struct{ name, src, reason string }{
		{"label", "package p\n\nfunc F() {\nlabel:\n\tvar x = 1\n\t_ = x\n}\n", "label"},
		{"shared line", "package p\n\nfunc F() {\n\tvar x = 1; _ = x\n}\n", "shares its physical line"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap, file := discoverOne(t, tc.src)
			requireParsed(t, file)
			target := nodeWhere(t, file, func(n *syntax.Node) bool { return isKind[*ast.GenDecl](n.Node) })
			res := runInsert(t, snap, file, []annotate.Request{{Target: target, Annotation: summary(field("Time", "O(1)"))}})
			requireNoPlacement(t, res)
			requireSkipReason(t, res, tc.reason)
			requireUnchangedBytes(t, snap, res)
		})
	}
}
