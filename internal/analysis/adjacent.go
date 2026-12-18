package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// The only work outside the passes may be a length read and a
// return of the same slice. No early exit or length change is allowed.
func (a *analyzer) adjacentPasses(decl *ast.FuncDecl) (*ast.ForStmt, Dimension, bool) {
	if decl == nil || decl.Body == nil || decl.Recv != nil || decl.Type == nil || decl.Type.TypeParams != nil {
		return nil, Dimension{}, false
	}
	if decl.Type.Params == nil || len(decl.Type.Params.List) != 1 ||
		!a.plainIntSlice(decl.Type.Params.List[0].Type) {
		return nil, Dimension{}, false
	}
	values, ok := a.triangularParameter(decl)
	if !ok || values.Name() == "_" {
		return nil, Dimension{}, false
	}
	body := decl.Body.List
	if len(body) == 0 || len(body) > 3 {
		return nil, Dimension{}, false
	}
	pos := 0
	if _, isFor := body[0].(*ast.ForStmt); !isFor {
		pos = 1
	}
	if pos >= len(body) {
		return nil, Dimension{}, false
	}
	loop, isFor := body[pos].(*ast.ForStmt)
	if !isFor || loop.Body == nil {
		return nil, Dimension{}, false
	}
	if !a.adjacentResult(decl.Type.Results, body[pos+1:], values) || a.declarationHasProblems(decl) {
		return nil, Dimension{}, false
	}
	dim, ok := a.adjacentHeaders(decl, loop, values, body[:pos])
	if !ok {
		return nil, Dimension{}, false
	}
	return loop, dim, true
}

func (a *analyzer) adjacentResult(results *ast.FieldList, tail []ast.Stmt, values *types.Var) bool {
	if results == nil {
		return len(tail) == 0
	}
	if len(results.List) != 1 || len(tail) != 1 {
		return false
	}
	field := results.List[0]
	if len(field.Names) != 0 || !a.plainIntSlice(field.Type) {
		return false
	}
	ret, isRet := tail[0].(*ast.ReturnStmt)
	if !isRet || len(ret.Results) != 1 {
		return false
	}
	return a.objectOf(ret.Results[0]) == values
}

func (a *analyzer) adjacentHeaders(decl *ast.FuncDecl, loop *ast.ForStmt, values *types.Var, prefix []ast.Stmt) (Dimension, bool) {
	outer, limit, ok := a.strictLoopHeader(loop)
	if !ok || !constantGuardCost(a.classifyExpr(loop.Cond)) {
		return Dimension{}, false
	}
	var size *types.Var
	var symbol string
	switch len(prefix) {
	case 0:
		if !a.indexedLengthGuard(limit, values) {
			return Dimension{}, false
		}
		symbol = dimensionSymbolFor(values.Name())
	case 1:
		size, ok = a.triangularSize(prefix[0], decl, values, loop)
		if !ok || size == nil || a.objectOf(limit) != size {
			return Dimension{}, false
		}
		if !triangularSizeCost(a.classifyStatement(prefix[0])) {
			return Dimension{}, false
		}
		symbol = size.Name()
	default:
		return Dimension{}, false
	}
	inner, ok := innerIndexedLoop(loop.Body)
	if !ok || !a.adjacentInner(inner, values, size, outer) {
		return Dimension{}, false
	}
	return searchDimension(values, symbol), true
}

// Check both operands and all four swap positions by object identity.
func (a *analyzer) adjacentSwap(body *ast.BlockStmt, values, index *types.Var) bool {
	if body == nil || len(body.List) != 1 {
		return false
	}
	ifStmt, ok := body.List[0].(*ast.IfStmt)
	if !ok || ifStmt.Init != nil || ifStmt.Else != nil || ifStmt.Body == nil || len(ifStmt.Body.List) != 1 {
		return false
	}
	cond, ok := ifStmt.Cond.(*ast.BinaryExpr)
	if !ok || (cond.Op != token.GTR && cond.Op != token.LSS) {
		return false
	}
	if !a.indexedTerm(cond.X, values, index) || !a.indexedSuccessor(cond.Y, values, index) {
		return false
	}
	swap, ok := ifStmt.Body.List[0].(*ast.AssignStmt)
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
		"empty input still tests the outer guard",
	}
	if invocation {
		evidence = append(evidence, "passing or returning a slice copies only a fixed-size descriptor")
	}
	reason := "the outer loop makes one pass per element, comparing one fewer pair on each pass"
	if invocation {
		reason = "the number of comparisons grows quadratically with the slice length, even on sorted input"
	}
	return triangularTime(evidence, reason, size, []string{triangularAssumption})
}

func (a *analyzer) composeAdjacentPasses(decl *ast.FuncDecl) (classification, bool) {
	_, size, ok := a.adjacentPasses(decl)
	if !ok {
		return classification{}, false
	}
	return adjacentTime(size, true), true
}

func (a *analyzer) adjacentLoop(loop *ast.ForStmt) (classification, bool) {
	decl, ok := a.directDeclaration(loop, loop.Body)
	if !ok {
		return classification{}, false
	}
	outer, size, ok := a.adjacentPasses(decl)
	if !ok || outer != loop {
		return classification{}, false
	}
	return adjacentTime(size, false), true
}
