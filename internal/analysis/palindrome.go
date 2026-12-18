package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

const palindromeSearchReason = "the first mismatch can end the scan early, so the best and worst cases differ"

// palindromeSearchFacts recognizes a two-pointer byte palindrome scan by object identity.
func (a *analyzer) palindromeSearchFacts(declaration *ast.FuncDecl) (SearchCases, bool) {
	if declaration == nil || declaration.Recv != nil || declaration.Body == nil ||
		declaration.Type.TypeParams != nil || a.declarationHasProblems(declaration) {
		return SearchCases{}, false
	}
	text, ok := a.palindromeParameter(declaration)
	if !ok {
		return SearchCases{}, false
	}
	body := declaration.Body.List
	if len(body) != 2 {
		return SearchCases{}, false
	}
	loop, ok := body[0].(*ast.ForStmt)
	if !ok {
		return SearchCases{}, false
	}
	low, high, ok := a.binarySearchEndpoints(loop.Init, text)
	if !ok || !a.intervalGuard(loop, low, high) ||
		!a.palindromeUpdate(loop.Post, low, high) ||
		!a.palindromeCompare(loop.Body, text, low, high) {
		return SearchCases{}, false
	}
	if !a.booleanSearchResult(declaration, body[1], types.Universe.Lookup("true")) {
		return SearchCases{}, false
	}
	symbol := searchSymbolFor(text.Name(), low.Name(), high.Name())
	return palindromeCases(text, symbol), true
}

func (a *analyzer) palindromeParameter(declaration *ast.FuncDecl) (*types.Var, bool) {
	fields := declaration.Type.Params.List
	if len(fields) != 1 || !a.isPredeclared(fields[0].Type, types.Typ[types.String]) {
		return nil, false
	}
	text, ok := a.searchParameter(fields[0])
	return text, ok && text.Name() != "_"
}

func (a *analyzer) palindromeUpdate(statement ast.Stmt, low, high *types.Var) bool {
	assign, ok := statement.(*ast.AssignStmt)
	if !ok || assign.Tok != token.ASSIGN || len(assign.Lhs) != 2 || len(assign.Rhs) != 2 {
		return false
	}
	if a.objectOf(assign.Lhs[0]) != low || a.objectOf(assign.Lhs[1]) != high {
		return false
	}
	plus, ok := assign.Rhs[0].(*ast.BinaryExpr)
	if !ok || plus.Op != token.ADD || a.objectOf(plus.X) != low || !isIntegerLiteral(plus.Y, searchUnit) {
		return false
	}
	minus, ok := assign.Rhs[1].(*ast.BinaryExpr)
	return ok && minus.Op == token.SUB && a.objectOf(minus.X) == high && isIntegerLiteral(minus.Y, searchUnit)
}

func (a *analyzer) palindromeCompare(body *ast.BlockStmt, text, low, high *types.Var) bool {
	condition, ok := a.firstMatchGuard(body, types.Universe.Lookup("false"), token.NEQ)
	if !ok {
		return false
	}
	return a.indexedTerm(condition.X, text, low) && a.indexedTerm(condition.Y, text, high)
}

func palindromeCases(text *types.Var, symbol string) SearchCases {
	return searchCasesPair(SearchPalindrome, byteLengthDimension(text, symbol),
		SearchCase{Evidence: palindromeBestEvidence(), Reason: "a mismatch can end the scan at the first pair"},
		SearchCase{Growth: GrowthLinear, Expression: linearExpression(symbol),
			Evidence: palindromeWorstEvidence(symbol), Reason: "a full scan compares every mirrored pair"})
}

func palindromeBestEvidence() []string {
	return []string{
		"the guard is checked once before any pair can be read",
		"empty and single-byte strings skip the loop. A mismatch at the ends takes one comparison",
	}
}

func palindromeWorstEvidence(symbol string) []string {
	return []string{
		"each step compares two bytes and stops on a mismatch or moves both indexes inward",
		"matching bytes require floor(" + symbol + "/2) comparisons, plus constant setup",
		"this compares bytes only, with no UTF-8 decoding",
	}
}
