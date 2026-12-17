package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

const rangeSearchCause = "a range scan has separate best and worst cases"

const rangeSearchReason = "a first match can stop the scan early, so no single tight bound covers every input"

// A range scan reads the slice directly, so a shadowed len cannot change the traversal.
func (a *analyzer) rangeSearchFacts(declaration *ast.FuncDecl) (SearchCases, bool) {
	if declaration == nil || declaration.Recv != nil || declaration.Body == nil ||
		declaration.Type.TypeParams != nil || a.declarationHasProblems(declaration) {
		return SearchCases{}, false
	}
	values, key, ok := a.searchParameters(declaration)
	if !ok || !a.resultIsPlainInt(declaration) {
		return SearchCases{}, false
	}
	body := declaration.Body.List
	if len(body) != 2 || !searchReturnsMissing(body[1]) {
		return SearchCases{}, false
	}
	loop, ok := body[0].(*ast.RangeStmt)
	if !ok || loop.Tok != token.DEFINE || a.objectOf(loop.X) != values {
		return SearchCases{}, false
	}
	index, element, ok := a.rangeSearchVariables(loop)
	if !ok || rangeSearchShadows(index, element, values, key) ||
		!a.rangeSearchGuard(loop.Body, key, index, element) {
		return SearchCases{}, false
	}
	return rangeSearchCases(values,
		searchSymbolFor(values.Name(), key.Name(), index.Name(), element.Name())), true
}

// Both range variables must be fresh integer locals.
func (a *analyzer) rangeSearchVariables(loop *ast.RangeStmt) (*types.Var, *types.Var, bool) {
	if loop.Key == nil || loop.Value == nil {
		return nil, nil, false
	}
	index, ok := a.binarySearchLocal(loop.Key)
	if !ok {
		return nil, nil, false
	}
	element, ok := a.binarySearchLocal(loop.Value)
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

// The guard compares the current element to the key and returns its index.
func (a *analyzer) rangeSearchGuard(body *ast.BlockStmt, key, index, element *types.Var) bool {
	condition, ok := a.firstMatchGuard(body, index)
	if !ok {
		return false
	}
	return a.objectOf(condition.X) == element && a.objectOf(condition.Y) == key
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
