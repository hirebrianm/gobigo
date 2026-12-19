package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

const rangeSearchCause = "a range scan has separate best and worst cases"

const rangeSearchReason = "a first match can stop the scan early, so no single tight bound covers every input"

// searchDeclarationReady reports the declaration restrictions the range-based
// search rules share: one declaration with a body, without a receiver and
// without type parameters, which the checker reported no problems inside.
func (a *analyzer) searchDeclarationReady(declaration *ast.FuncDecl) bool {
	return declaration != nil && declaration.Recv == nil && declaration.Body != nil &&
		declaration.Type.TypeParams == nil && !a.declarationHasProblems(declaration)
}

// A range search returns the first matching index or a membership flag.
// The loop either pairs a fresh index with an element or names a fresh
// index alone and reads the slice at it. Neither form calls len, so a
// sibling cannot shadow the length operation.
func (a *analyzer) rangeSearchFacts(declaration *ast.FuncDecl) (SearchCases, bool) {
	if !a.searchDeclarationReady(declaration) {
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
	want := a.scanMatchResult(declaration, index, element, body[1])
	if want == nil {
		return SearchCases{}, false
	}
	condition, ok := a.firstMatchOrSkip(loop.Body, want)
	if !ok {
		return SearchCases{}, false
	}
	operand, ok := a.nonKeyOperand(condition, key)
	if !ok {
		return SearchCases{}, false
	}
	if element != nil {
		if a.objectOf(operand) != element {
			return SearchCases{}, false
		}
	} else if !a.indexedTerm(operand, values, index) ||
		!constantPerExecution(a.classifyExpr(operand)) {
		return SearchCases{}, false
	}
	taken := []string{values.Name(), key.Name(), index.Name()}
	if element != nil {
		taken = append(taken, element.Name())
	}
	symbol := searchSymbolFor(taken...)
	switch strategy {
	case SearchRuneRange:
		return runeSearchCases(values, symbol), true
	case SearchByteRange:
		return byteRangeCases(values, symbol), true
	}
	return rangeSearchCases(values, symbol), true
}

// Choose the object a first match hands back from the result type and the miss.
// Over elements a named index pairs with the -1 miss and a blank index with the
// bool miss. The single-variable range and the explicitly indexed scan have no
// element, so the result type alone decides whether a match returns the index or
// the predeclared true. A nil result refuses the shape.
func (a *analyzer) scanMatchResult(declaration *ast.FuncDecl, index, element *types.Var, statement ast.Stmt) types.Object {
	if a.resultIsPlainInt(declaration) && searchReturnsMissing(statement) {
		if element != nil && index.Name() == "_" {
			return nil
		}
		return index
	}
	if element != nil && index.Name() != "_" {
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
	if data, key, ok := a.byteRangeParameters(declaration); ok {
		return data, key, SearchByteRange, true
	}
	return nil, nil, SearchScan, false
}

// Go records a fresh int definition even for a discarded range index, so
// every present variable must be a fresh integer or byte. The
// single-variable form has no element, its index must be named, and only a
// slice strategy supports it.
func (a *analyzer) rangeSearchVariables(loop *ast.RangeStmt, strategy SearchStrategy) (*types.Var, *types.Var, bool) {
	if loop.Key == nil {
		return nil, nil, false
	}
	index, ok := a.freshIntegerLocal(loop.Key, types.Int)
	if !ok {
		return nil, nil, false
	}
	if loop.Value == nil {
		if (strategy != SearchRange && strategy != SearchByteRange) || index.Name() == "_" {
			return nil, nil, false
		}
		return index, nil, true
	}
	var elementKind types.BasicKind
	switch strategy {
	case SearchRange:
		elementKind = types.Int
	case SearchRuneRange:
		elementKind = types.Int32
	case SearchByteRange:
		elementKind = types.Uint8
	default:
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
		if variable != nil && (variable.Name() == values.Name() || variable.Name() == key.Name()) {
			return true
		}
	}
	return false
}

func rangeSearchCases(values *types.Var, symbol string) SearchCases {
	return searchCasesPair(SearchRange, searchDimension(values, symbol),
		SearchCase{Evidence: rangeSearchBestEvidence(), Reason: searchBestReason("slice")},
		SearchCase{Growth: GrowthLinear, Expression: linearExpression(symbol),
			Evidence: rangeSearchWorstEvidence(symbol), Reason: searchWorstReason()})
}

func byteRangeCases(values *types.Var, symbol string) SearchCases {
	return searchCasesPair(SearchByteRange, byteLengthDimension(values, symbol),
		SearchCase{Evidence: rangeSearchBestEvidence(), Reason: searchBestReason("slice")},
		SearchCase{Growth: GrowthLinear, Expression: linearExpression(symbol),
			Evidence: byteRangeWorstEvidence(symbol), Reason: searchWorstReason()})
}

// byteRangeWorstEvidence adds the one fact a byte range states beyond the
// slice pair: every step compares a single byte and never decodes a rune.
func byteRangeWorstEvidence(symbol string) []string {
	return append([]string{"each step compares one byte and decodes no runes"},
		rangeSearchWorstEvidence(symbol)...)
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
