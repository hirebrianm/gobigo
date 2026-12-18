package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

const rangeSearchCause = "a range scan has separate best and worst cases"

const rangeSearchReason = "a first match can stop the scan early, so no single tight bound covers every input"

// A range search returns the first matching index or a membership flag.
// Neither form calls len, so a sibling cannot shadow the length operation.
func (a *analyzer) rangeSearchFacts(declaration *ast.FuncDecl) (SearchCases, bool) {
	if declaration == nil || declaration.Recv != nil || declaration.Body == nil ||
		declaration.Type.TypeParams != nil || a.declarationHasProblems(declaration) {
		return SearchCases{}, false
	}
	values, key, strategy, ok := a.rangeSearchShape(declaration)
	if !ok {
		return SearchCases{}, false
	}
	body := declaration.Body.List
	if len(body) != 2 {
		return SearchCases{}, false
	}
	loop, ok := body[0].(*ast.RangeStmt)
	if !ok || loop.Tok != token.DEFINE || a.objectOf(loop.X) != values {
		return SearchCases{}, false
	}
	index, element, ok := a.rangeSearchVariables(loop, strategy)
	if !ok || rangeSearchShadows(index, element, values, key) {
		return SearchCases{}, false
	}
	want := a.rangeMatchResult(declaration, index, body[1])
	if want == nil {
		return SearchCases{}, false
	}
	condition, ok := a.firstMatchGuard(loop.Body, want, token.EQL)
	if !ok || a.objectOf(condition.X) != element || a.objectOf(condition.Y) != key {
		return SearchCases{}, false
	}
	symbol := searchSymbolFor(values.Name(), key.Name(), index.Name(), element.Name())
	if strategy == SearchRuneRange {
		return runeSearchCases(values, symbol), true
	}
	return rangeSearchCases(values, symbol), true
}

// Check the result type and the miss before choosing the required match.
// A named index pairs with -1. A blank index pairs true with false.
func (a *analyzer) rangeMatchResult(declaration *ast.FuncDecl, index *types.Var, statement ast.Stmt) types.Object {
	if index.Name() != "_" {
		if a.resultIsPlainInt(declaration) && searchReturnsMissing(statement) {
			return index
		}
		return nil
	}
	if !a.booleanSearchResult(declaration, statement, types.Universe.Lookup("false")) {
		return nil
	}
	return types.Universe.Lookup("true")
}

// Check that the declaration has one unnamed predeclared bool result and that
// the statement returns exactly want.
func (a *analyzer) booleanSearchResult(declaration *ast.FuncDecl, statement ast.Stmt, want types.Object) bool {
	results := declaration.Type.Results
	if results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 ||
		!a.isPredeclared(results.List[0].Type, types.Typ[types.Bool]) {
		return false
	}
	returnStatement, ok := statement.(*ast.ReturnStmt)
	if !ok || len(returnStatement.Results) != 1 {
		return false
	}
	return a.objectIs(returnStatement.Results[0], want)
}

// The parameter types determine the range strategy and its unit of size.
func (a *analyzer) rangeSearchShape(declaration *ast.FuncDecl) (*types.Var, *types.Var, SearchStrategy, bool) {
	if values, key, ok := a.searchParameters(declaration); ok {
		return values, key, SearchRange, true
	}
	if text, key, ok := a.runeSearchParameters(declaration); ok {
		return text, key, SearchRuneRange, true
	}
	return nil, nil, SearchScan, false
}

// Go records a fresh int definition even for a discarded range index.
func (a *analyzer) rangeSearchVariables(loop *ast.RangeStmt, strategy SearchStrategy) (*types.Var, *types.Var, bool) {
	if loop.Key == nil || loop.Value == nil {
		return nil, nil, false
	}
	var elementKind types.BasicKind
	switch strategy {
	case SearchRange:
		elementKind = types.Int
	case SearchRuneRange:
		elementKind = types.Int32
	default:
		return nil, nil, false
	}
	index, ok := a.freshIntegerLocal(loop.Key, types.Int)
	if !ok {
		return nil, nil, false
	}
	element, ok := a.freshIntegerLocal(loop.Value, elementKind)
	if !ok || index == element {
		return nil, nil, false
	}
	return index, element, true
}

// Keep the input names unambiguous in the explanation.
func rangeSearchShadows(index, element, values, key *types.Var) bool {
	for _, variable := range []*types.Var{index, element} {
		if variable.Name() == values.Name() || variable.Name() == key.Name() {
			return true
		}
	}
	return false
}

func rangeSearchCases(values *types.Var, symbol string) SearchCases {
	return searchCasesPair(SearchRange, searchDimension(values, symbol),
		SearchCase{Evidence: rangeSearchBestEvidence(), Reason: searchBestReason()},
		SearchCase{Growth: GrowthLinear, Expression: linearExpression(symbol),
			Evidence: rangeSearchWorstEvidence(symbol), Reason: searchWorstReason()})
}

func rangeSearchBestEvidence() []string {
	return []string{
		"range reads the slice descriptor once, even for an empty or nil slice",
		"a match at the first element ends the scan after one comparison",
	}
}

func rangeSearchWorstEvidence(symbol string) []string {
	return []string{
		"a nonempty slice needs 1 to " + symbol + " comparisons, each with constant work",
		"an early match stops the scan sooner",
		"a first match at the last position and an absent key both require all " + symbol + " comparisons",
		"the initial descriptor read still takes constant time on an empty slice",
	}
}
