package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

// Internal labels for the two cases of a search.
const (
	searchBest  = "best"
	searchWorst = "worst"
)

const searchScope = "per invocation of this declaration"

// Indexed scans and binary searches call len, which another file can
// shadow. A range scan reads the descriptor directly.
const searchAssumption = lenNamedShadowAssumption

// Match these exact integer literals in the syntax tree.
const (
	searchStart = "0"
	searchUnit  = "1"
)

// An enclosing operation reports the root cause of the indexed scan.
const searchCause = "the inclusive time of a first-match scan has two separate conditional cases and no " +
	"single tight bound"

// Only the individual cases carry bounds for this scan.
const searchReason = "the scan stops at the first match, so its inclusive time depends on where the target " +
	"is and is stated as two separate conditional cases rather than as one tight bound"

// At most six names are taken by the parameters, endpoints, midpoint and the
// accumulator of a first-occurrence search.
var searchSymbols = []string{"n", "m", "N", "M", "k", "L", "S"}

// searchSymbolFor chooses a size symbol distinct from the source variables.
func searchSymbolFor(taken ...string) string {
	for _, symbol := range searchSymbols {
		if !slices.Contains(taken, symbol) {
			return symbol
		}
	}
	// At most six objects are ever taken, so this fallback is unreachable.
	return searchSymbols[len(searchSymbols)-1]
}

// Cases returns a validated pair only for a named declaration without
// a single time bound. Range scans establish both cases. Indexed and
// binary searches depend on the predeclared len.
func (r Result) Cases() *SearchCases {
	if r.Search == nil || r.Kind != TargetFunction || strings.TrimSpace(r.Name) == "" ||
		r.Time.Supported() || !r.Search.Valid() {
		return nil
	}
	return r.Search
}

// Valid checks the size, bounds and evidence together. Each strategy determines
// the worst growth and whether the cases require the built-in len assumption.
func (f SearchCases) Valid() bool {
	if f.Scope != searchScope || !f.Best.valid(searchBest, GrowthConstant, "1") {
		return false
	}
	if f.Strategy == SearchRuneRange || f.Strategy == SearchPalindrome {
		if !validByteLengthDimension(f.Size) {
			return false
		}
	} else if !plausibleDimension(f.Size) {
		return false
	}
	var growth Growth
	var expression string
	switch f.Strategy {
	case SearchScan, SearchRange, SearchRuneRange, SearchPalindrome:
		growth, expression = GrowthLinear, linearExpression(f.Size.Symbol)
	case SearchBisect:
		growth, expression = GrowthLogarithmic, binarySearchWorstExpression(f.Size.Symbol)
	default:
		return false
	}
	if !f.Worst.valid(searchWorst, growth, expression) || f.Best.Expression == f.Worst.Expression {
		return false
	}
	if f.Strategy.readsDescriptorDirectly() {
		return f.Certainty == CertaintyEstablished && len(f.Assumptions) == 0
	}
	return f.Certainty == CertaintyConditional && len(f.Assumptions) == 1 &&
		isLenNamedShadowAssumption(f.Assumptions[0])
}

// A range reads the descriptor even if another file shadows len.
func (s SearchStrategy) readsDescriptorDirectly() bool {
	return s == SearchRange || s == SearchRuneRange
}

// Check the expected bound and require evidence and a reason.
func (c SearchCase) valid(caseName string, growth Growth, expression string) bool {
	if c.Case != caseName || c.Kind != Theta || c.Growth != growth || c.Expression != expression {
		return false
	}
	return hasEvidence(c.Evidence) && strings.TrimSpace(c.Reason) != ""
}

// Only a matching declaration can carry cases. Its single time stays unknown.
func (a *analyzer) searchCase(declaration *ast.FuncDecl) (classification, bool) {
	if fact, ok := a.searchFacts(declaration); ok {
		return searchClassification(fact, searchReason, searchCause), true
	}
	if fact, ok := a.binarySearchFacts(declaration); ok {
		return searchClassification(fact, binarySearchReason, binarySearchCause), true
	}
	if fact, ok := a.rangeSearchFacts(declaration); ok {
		return searchClassification(fact, rangeSearchReason, rangeSearchCause), true
	}
	if fact, ok := a.palindromeSearchFacts(declaration); ok {
		return searchClassification(fact, palindromeSearchReason,
			"a byte palindrome scan can stop before reaching the middle"), true
	}
	return classification{}, false
}

// Take the address of a successful match here so failed candidates can stay on the stack.
func searchClassification(fact SearchCases, reason, cause string) classification {
	return classification{reason: reason, cause: cause, search: &fact}
}

// searchFacts matches this indexed scan by object identity.
//
//	func FirstIndex(values []int, target int) int {
//	    for i := 0; i < len(values); i++ {
//	        if values[i] == target { return i }
//	    }
//	    return -1
//	}
//
// The two-statement body excludes extra work and changes to the inputs.
// Only a non-generic free function with one unnamed int result qualifies.
func (a *analyzer) searchFacts(declaration *ast.FuncDecl) (SearchCases, bool) {
	if declaration == nil || declaration.Recv != nil || declaration.Body == nil ||
		declaration.Type.TypeParams != nil || a.declarationHasProblems(declaration) {
		return SearchCases{}, false
	}
	values, target, ok := a.searchParameters(declaration)
	if !ok || !a.resultIsPlainInt(declaration) {
		return SearchCases{}, false
	}
	body := declaration.Body.List
	if len(body) != 2 {
		return SearchCases{}, false
	}
	loop, ok := body[0].(*ast.ForStmt)
	if !ok || !searchReturnsMissing(body[1]) {
		return SearchCases{}, false
	}
	// Check the fresh zero-based index, unit increment and constant-cost
	// guard against the built-in len of this slice.
	index, ok := a.indexedHeader(loop, values)
	if !ok || !a.searchGuard(loop.Body, values, target, index) {
		return SearchCases{}, false
	}
	return searchCases(values, searchSymbolFor(values.Name(), target.Name(), index.Name())), true
}

// Require distinct parameters with the expected spelling and resolved
// types. Each use must refer to the corresponding parameter object.
func (a *analyzer) searchParameters(declaration *ast.FuncDecl) (*types.Var, *types.Var, bool) {
	fields := declaration.Type.Params.List
	if len(fields) != 2 || !a.plainIntSlice(fields[0].Type) || !a.isPlainInt(fields[1].Type) {
		return nil, nil, false
	}
	values, ok := a.searchParameter(fields[0])
	if !ok {
		return nil, nil, false
	}
	target, ok := a.searchParameter(fields[1])
	if !ok || target == values {
		return nil, nil, false
	}
	return values, target, true
}

// Look up the definition, so assignments to existing storage cannot
// pass as fresh locals. Unaliasing preserves distinct named types.
func (a *analyzer) freshIntegerLocal(expr ast.Expr, kind types.BasicKind) (*types.Var, bool) {
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return nil, false
	}
	variable, ok := a.evidence.defs[ident].(*types.Var)
	if !ok || variable == nil {
		return nil, false
	}
	basic, ok := types.Unalias(variable.Type()).(*types.Basic)
	return variable, ok && basic.Kind() == kind
}

// searchParameter returns the one parameter object a field declares.
func (a *analyzer) searchParameter(field *ast.Field) (*types.Var, bool) {
	if len(field.Names) != 1 {
		return nil, false
	}
	variable, ok := a.evidence.defs[field.Names[0]].(*types.Var)
	return variable, ok && variable != nil
}

// The index form returns exactly -1 on a miss.
func searchReturnsMissing(statement ast.Stmt) bool {
	returnStatement, ok := statement.(*ast.ReturnStmt)
	if !ok || len(returnStatement.Results) != 1 {
		return false
	}
	return isMinusOne(returnStatement.Results[0])
}

// Go parses -1 as unary minus applied to the integer literal 1.
// Check both tokens to exclude other expressions with the same value.
func isMinusOne(expr ast.Expr) bool {
	unary, ok := expr.(*ast.UnaryExpr)
	return ok && unary.Op == token.SUB && isIntegerLiteral(unary.X, searchUnit)
}

// A match returns the loop index, the predeclared true or the predeclared
// false, checked against the supplied operator. Callers identify the operands.
func (a *analyzer) firstMatchGuard(body *ast.BlockStmt, want types.Object, op token.Token) (*ast.BinaryExpr, bool) {
	if body == nil || len(body.List) != 1 {
		return nil, false
	}
	statement, ok := body.List[0].(*ast.IfStmt)
	if !ok || statement.Init != nil || statement.Else != nil || statement.Body == nil ||
		len(statement.Body.List) != 1 {
		return nil, false
	}
	returnStatement, ok := statement.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(returnStatement.Results) != 1 || !a.objectIs(returnStatement.Results[0], want) {
		return nil, false
	}
	condition, ok := statement.Cond.(*ast.BinaryExpr)
	if !ok || condition.Op != op {
		return nil, false
	}
	return condition, true
}

// Compare objects because a declaration can shadow true or false.
func (a *analyzer) objectIs(expr ast.Expr, want types.Object) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && a.evidence.object(ident) == want
}

// The indexed scan must read and return the same index.
func (a *analyzer) searchGuard(body *ast.BlockStmt, values, target, index *types.Var) bool {
	condition, ok := a.firstMatchGuard(body, index, token.EQL)
	if !ok {
		return false
	}
	return a.indexedTerm(condition.X, values, index) && a.objectOf(condition.Y) == target
}

func searchCases(values *types.Var, symbol string) SearchCases {
	return searchCasesPair(SearchScan, searchDimension(values, symbol),
		SearchCase{Evidence: searchBestEvidence(), Reason: searchBestReason()},
		SearchCase{Growth: GrowthLinear, Expression: linearExpression(symbol),
			Evidence: searchWorstEvidence(symbol), Reason: searchWorstReason()})
}

func searchCasesPair(strategy SearchStrategy, size Dimension, best, worst SearchCase) SearchCases {
	best.Case, best.Kind, best.Growth, best.Expression = searchBest, Theta, GrowthConstant, "1"
	worst.Case, worst.Kind = searchWorst, Theta
	pair := SearchCases{Strategy: strategy, Scope: searchScope, Size: size, Best: best, Worst: worst}
	if strategy.readsDescriptorDirectly() {
		pair.Certainty = CertaintyEstablished
	} else {
		pair.Certainty = CertaintyConditional
		pair.Assumptions = []string{searchAssumption}
	}
	return pair
}

// Measure the slice length at entry using the chosen symbol.
func searchDimension(values *types.Var, symbol string) Dimension {
	name := values.Name()
	return Dimension{Name: name, Symbol: symbol, Definition: symbol + " = len(" + name + ")"}
}

func searchBestEvidence() []string {
	return []string{
		"every call evaluates the initial loop guard, even for an empty slice",
		"a match at the front needs just one fixed-width comparison, making the constant bound tight",
	}
}

func searchWorstEvidence(symbol string) []string {
	return []string{
		"the index starts at " + searchStart + " and increases by one up to " + symbol + " without overflowing",
		"a nonempty slice needs 1 to " + symbol + " comparisons, each with constant work",
		"a first match at the last position returns its index from inside the loop",
		"only an absent target reaches the failed guard and returns -1",
		"both paths compare all " + symbol + " elements, making the linear bound tight",
		"the initial guard still runs on an empty slice",
	}
}

// The renderer supplies the bound beside the reason.
func searchBestReason() string {
	return "a match at the front ends the scan after one comparison, and an empty slice performs no " +
		"comparison at all"
}

func searchWorstReason() string {
	return "a last-position match or a miss requires a full scan"
}
