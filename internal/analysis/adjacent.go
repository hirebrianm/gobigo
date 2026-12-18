package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// Check both operands and all four swap positions by object identity.
func (a *analyzer) adjacentSwap(body *ast.BlockStmt, values, index *types.Var) bool {
	cond, stmt, ok := orderedBranch(body)
	if !ok || !a.indexedTerm(cond.X, values, index) || !a.indexedSuccessor(cond.Y, values, index) {
		return false
	}
	swap, ok := stmt.(*ast.AssignStmt)
	if !ok || swap.Tok != token.ASSIGN || len(swap.Lhs) != 2 || len(swap.Rhs) != 2 {
		return false
	}
	if !a.indexedTerm(swap.Lhs[0], values, index) || !a.indexedSuccessor(swap.Lhs[1], values, index) {
		return false
	}
	if !a.indexedSuccessor(swap.Rhs[0], values, index) || !a.indexedTerm(swap.Rhs[1], values, index) {
		return false
	}
	return triangularUnitCost(a.classifyExpr(cond)) && triangularUnitCost(a.classifyStatement(swap))
}

func (a *analyzer) adjacentInner(loop *ast.ForStmt, values, size, outer *types.Var) bool {
	if loop == nil {
		return false
	}
	init, cond, post, ok := triangularParts(loop)
	if !ok {
		return false
	}
	index, ok := a.declaredInteger(init)
	if !ok || !zeroLiteral(init.Rhs[0]) || post.Tok != token.INC || a.objectOf(post.X) != index {
		return false
	}
	if !constantGuardCost(a.classifyExpr(cond)) {
		return false
	}
	// Each pass has at least one element left. The last guard can
	// reach the length, but the last successful guard is below it.
	var bound ast.Expr
	if add, ok := cond.X.(*ast.BinaryExpr); ok {
		if add.Op != token.ADD || a.objectOf(add.X) != index || !isIntegerLiteral(add.Y, searchUnit) {
			return false
		}
		bound = cond.Y
	} else {
		if a.objectOf(cond.X) != index {
			return false
		}
		sub, ok := cond.Y.(*ast.BinaryExpr)
		if !ok || sub.Op != token.SUB || !isIntegerLiteral(sub.Y, searchUnit) {
			return false
		}
		bound = sub.X
	}
	if !a.remainingLength(bound, values, size, outer) {
		return false
	}
	return a.adjacentSwap(loop.Body, values, index)
}

func (a *analyzer) remainingLength(expr ast.Expr, values, size, outer *types.Var) bool {
	bin, ok := expr.(*ast.BinaryExpr)
	if !ok || bin.Op != token.SUB || a.objectOf(bin.Y) != outer {
		return false
	}
	if size != nil {
		return a.objectOf(bin.X) == size
	}
	return a.indexedLengthGuard(bin.X, values)
}

// Only the function bound includes passing the slice and any return.
func adjacentTime(size Dimension, invocation bool) classification {
	s := size.Symbol
	evidence := []string{
		s + "·(" + s + "-1)/2 adjacent comparisons in total",
		"each pass compares one fewer adjacent pair",
		"comparing two integers and swapping them if needed takes constant time",
		"the next index can reach the length in the test but stays below it at every access",
	}
	return sortTime(size, invocation, evidence, "the outer loop makes one pass per element, comparing one fewer pair on each pass")
}
