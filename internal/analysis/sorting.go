package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// The only work outside the passes may be a length read and a
// return of the same slice. No early exit or length change is allowed.
func (a *analyzer) composeSort(decl *ast.FuncDecl) (classification, bool) {
	return a.sortPasses(decl, nil)
}

func (a *analyzer) sortLoop(loop *ast.ForStmt) (classification, bool) {
	decl, ok := a.directDeclaration(loop, loop.Body)
	if !ok {
		return classification{}, false
	}
	return a.sortPasses(decl, loop)
}

// A nil target requests the invocation bound. Otherwise the same proof
// must establish the precise outer loop requested by the statement walk.
func (a *analyzer) sortPasses(decl *ast.FuncDecl, target *ast.ForStmt) (classification, bool) {
	if decl == nil || decl.Body == nil || decl.Recv != nil || decl.Type == nil || decl.Type.TypeParams != nil {
		return classification{}, false
	}
	if decl.Type.Params == nil || len(decl.Type.Params.List) != 1 ||
		!a.plainIntSlice(decl.Type.Params.List[0].Type) {
		return classification{}, false
	}
	values, ok := a.triangularParameter(decl)
	if !ok || values.Name() == "_" {
		return classification{}, false
	}
	body := decl.Body.List
	if len(body) == 0 || len(body) > 3 {
		return classification{}, false
	}
	pos := 0
	if _, isFor := body[0].(*ast.ForStmt); !isFor {
		pos = 1
	}
	if pos >= len(body) {
		return classification{}, false
	}
	loop, isFor := body[pos].(*ast.ForStmt)
	if !isFor || loop.Body == nil {
		return classification{}, false
	}
	if target != nil && loop != target {
		return classification{}, false
	}
	if !a.sortResult(decl.Type.Results, body[pos+1:], values) || a.declarationHasProblems(decl) {
		return classification{}, false
	}
	outer, size, ok := a.sortHeader(decl, loop, values, body[:pos])
	if !ok {
		return classification{}, false
	}
	symbol := dimensionSymbolFor(values.Name())
	if size != nil {
		symbol = size.Name()
	}
	dim := searchDimension(values, symbol)
	if inner, ok := innerIndexedLoop(loop.Body); ok && a.adjacentInner(inner, values, size, outer) {
		return adjacentTime(dim, target == nil), true
	}
	if a.selectionPass(loop.Body, values, size, outer) {
		return selectionTime(dim, target == nil), true
	}
	return classification{}, false
}

func (a *analyzer) sortHeader(decl *ast.FuncDecl, loop *ast.ForStmt, values *types.Var, prefix []ast.Stmt) (*types.Var, *types.Var, bool) {
	outer, limit, ok := a.strictLoopHeader(loop)
	if !ok || !constantGuardCost(a.classifyExpr(loop.Cond)) {
		return nil, nil, false
	}
	switch len(prefix) {
	case 0:
		return outer, nil, a.indexedLengthGuard(limit, values)
	case 1:
		size, ok := a.triangularSize(prefix[0], decl, values, loop)
		if !ok || size == nil || a.objectOf(limit) != size {
			return nil, nil, false
		}
		if !triangularSizeCost(a.classifyStatement(prefix[0])) {
			return nil, nil, false
		}
		return outer, size, true
	default:
		return nil, nil, false
	}
}

func (a *analyzer) sortResult(results *ast.FieldList, tail []ast.Stmt, values *types.Var) bool {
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

// Both sorting rules require one strict comparison and one guarded
// action. An initializer, extra work or an else could change progress.
func orderedBranch(body *ast.BlockStmt) (*ast.BinaryExpr, ast.Stmt, bool) {
	if body == nil || len(body.List) != 1 {
		return nil, nil, false
	}
	branch, ok := body.List[0].(*ast.IfStmt)
	if !ok || branch.Init != nil || branch.Else != nil || branch.Body == nil || len(branch.Body.List) != 1 {
		return nil, nil, false
	}
	cmp, ok := branch.Cond.(*ast.BinaryExpr)
	if !ok || (cmp.Op != token.GTR && cmp.Op != token.LSS) {
		return nil, nil, false
	}
	return cmp, branch.Body.List[0], true
}

func sortTime(size Dimension, invocation bool, evidence []string, reason string) classification {
	evidence = append(evidence, "empty input still tests the outer guard")
	if invocation {
		evidence = append(evidence, "passing or returning a slice copies only a fixed-size descriptor")
		reason = "the number of comparisons grows quadratically with the slice length, even on sorted input"
	}
	return triangularTime(evidence, reason, size, []string{triangularAssumption})
}
