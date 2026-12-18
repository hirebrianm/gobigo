package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

func (a *analyzer) selectionPass(body *ast.BlockStmt, values, size, outer *types.Var) bool {
	if body == nil || len(body.List) != 3 {
		return false
	}

	// best := outer
	init, ok := body.List[0].(*ast.AssignStmt)
	if !ok || init.Tok != token.DEFINE || len(init.Lhs) != 1 || len(init.Rhs) != 1 {
		return false
	}
	if a.objectOf(init.Rhs[0]) != outer {
		return false
	}
	best, ok := a.declaredInteger(init)
	if !ok || !triangularUnitCost(a.classifyStatement(init)) {
		return false
	}

	// for scan := outer + 1; scan < limit; scan++ { ... }
	loop, ok := body.List[1].(*ast.ForStmt)
	if !ok {
		return false
	}
	scan, limit, ok := a.suffixHeader(loop, outer)
	if !ok || !constantGuardCost(a.classifyExpr(loop.Cond)) {
		return false
	}
	if size == nil {
		if !a.indexedLengthGuard(limit, values) {
			return false
		}
	} else if a.objectOf(limit) != size {
		return false
	}

	// The selected index starts at outer and can only move to a valid scan index.
	return a.selectIndex(loop.Body, values, scan, best) && a.selectionSwap(body.List[2], values, outer, best)
}

func (a *analyzer) selectIndex(body *ast.BlockStmt, values, scan, best *types.Var) bool {
	cmp, stmt, ok := orderedBranch(body)
	if !ok || !a.indexedTerm(cmp.X, values, scan) || !a.indexedTerm(cmp.Y, values, best) {
		return false
	}

	update, ok := stmt.(*ast.AssignStmt)
	if !ok || update.Tok != token.ASSIGN || len(update.Lhs) != 1 || len(update.Rhs) != 1 {
		return false
	}
	if a.objectOf(update.Lhs[0]) != best || a.objectOf(update.Rhs[0]) != scan {
		return false
	}

	return triangularUnitCost(a.classifyExpr(cmp)) &&
		triangularUnitCost(a.classifyStatement(update))
}

func (a *analyzer) selectionSwap(stmt ast.Stmt, values, outer, best *types.Var) bool {
	swap, ok := stmt.(*ast.AssignStmt)
	if !ok || swap.Tok != token.ASSIGN || len(swap.Lhs) != 2 || len(swap.Rhs) != 2 {
		return false
	}
	if !a.indexedTerm(swap.Lhs[0], values, outer) ||
		!a.indexedTerm(swap.Lhs[1], values, best) ||
		!a.indexedTerm(swap.Rhs[0], values, best) ||
		!a.indexedTerm(swap.Rhs[1], values, outer) {
		return false
	}
	return triangularUnitCost(a.classifyStatement(swap))
}

func selectionTime(size Dimension, invocation bool) classification {
	s := size.Symbol
	evidence := []string{
		s + "·(" + s + "-1)/2 selection comparisons in total",
		"each pass scans one fewer element with constant work per comparison",
		"the selected index starts at the outer index and changes only to an in-bounds scan index",
		"one constant-cost swap per pass, possibly with the same index",
	}
	return sortTime(size, invocation, evidence, "the outer loop selects one element per pass from a shrinking suffix")
}
