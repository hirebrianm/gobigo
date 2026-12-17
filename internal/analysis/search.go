package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

// The names the two cases are carried by, and the scope both bounds are measured
// over. They are the analysis's own vocabulary, not text a consumer reads back.
const (
	searchBest  = "best"
	searchWorst = "worst"
)

// searchScope is what both cases are measured against.
const searchScope = "per invocation of this declaration"

// searchAssumption is the one precondition both cases share. The size is a read of
// the predeclared len, so a sibling file that shadows the name would settle a
// different quantity than the guard reads.
const searchAssumption = lenNamedShadowAssumption

// The literals the canonical scan is written with, matched as the source's own
// integer literal tokens and never as a name or as text inside a string.
const (
	searchStart = "0"
	searchUnit  = "1"
)

// searchCause is the root cause an enclosing operation reports in place of such a
// declaration's whole reason.
const searchCause = "the inclusive time of a first-match scan has two separate conditional cases and no " +
	"single tight bound"

// searchReason states why the declaration reports no single time and points at the two
// cases the same result carries.
//
// It names no figure. A consumer reports it beside a bound it renders as unknown, and a
// number there would read as a bound of the declaration when each of the two belongs to
// one case of it and neither to the declaration.
const searchReason = "the scan stops at the first match, so its inclusive time depends on where the target " +
	"is and is stated as two separate conditional cases rather than as one tight bound"

// At most five names are taken by the parameters, endpoints and midpoint.
var searchSymbols = []string{"n", "m", "N", "M", "k", "L"}

// searchSymbolFor chooses a size symbol distinct from the source variables.
func searchSymbolFor(taken ...string) string {
	for _, symbol := range searchSymbols {
		if !slices.Contains(taken, symbol) {
			return symbol
		}
	}
	// At most five objects are ever taken, so this fallback is unreachable.
	return searchSymbols[len(searchSymbols)-1]
}

// Cases selects the two conditional time cases of one recognized scan, and reports none
// for every result that is not a named function declaration, carries no record, holds a
// record the gate refuses, or also carries a supported single time.
//
// The last clause is what keeps the pair from overriding a bound. Two conditional cases
// and one supported time are two answers to one question, so a result stating both
// states neither and renders neither. Every consumer reads this one selection, so no
// consumer can render a record another has refused.
func (r Result) Cases() *SearchCases {
	if r.Search == nil || r.Kind != TargetFunction || strings.TrimSpace(r.Name) == "" ||
		r.Time.Supported() || !r.Search.Valid() {
		return nil
	}
	return r.Search
}

// Valid reports whether both cases and the pair around them state one coherent
// answer, and is the gate Result.Cases reads before it hands a record to a consumer.
//
// Every half of the record is checked: the strategy, the one scope, the certainty, the
// size and its canonical definition, the one shared precondition, and the kind, growth
// class, expression, evidence and explanation of each case. The strategy fixes the
// growth class and expression the worst case must state, so a record pairing one
// shape's strategy with the other shape's bound is refused. A record that fails states
// nothing, so an incomplete or contradictory pair is never rendered as a bound.
func (f SearchCases) Valid() bool {
	if f.Scope != searchScope || f.Certainty != CertaintyConditional ||
		!plausibleDimension(f.Size) || len(f.Assumptions) != 1 ||
		!isLenNamedShadowAssumption(f.Assumptions[0]) ||
		!f.Best.valid(searchBest, GrowthConstant, "1") {
		return false
	}
	var growth Growth
	var expression string
	switch f.Strategy {
	case SearchScan:
		growth, expression = GrowthLinear, linearExpression(f.Size.Symbol)
	case SearchBisect:
		growth, expression = GrowthLogarithmic, binarySearchWorstExpression(f.Size.Symbol)
	default:
		return false
	}
	if !f.Worst.valid(searchWorst, growth, expression) {
		return false
	}
	return f.Best.Expression != f.Worst.Expression
}

// valid reports whether one case states the bound it is expected to state, with real
// evidence and a real explanation.
func (c SearchCase) valid(caseName string, growth Growth, expression string) bool {
	if c.Case != caseName || c.Kind != Theta || c.Growth != growth || c.Expression != expression {
		return false
	}
	return hasEvidence(c.Evidence) && strings.TrimSpace(c.Reason) != ""
}

// searchCase reports the two conditional time cases of one recognized search
// declaration, with the declaration's own single time left unknown beside them.
//
// The linear scan is tried first and the bounded binary search beside it; the two
// shapes are disjoint, so at most one of them can hold. The shape proof is the whole
// declaration and runs once per declaration, so no target inside the body is asked
// about this rule and no statement, expression or child carries the record.
func (a *analyzer) searchCase(declaration *ast.FuncDecl) (classification, bool) {
	if fact, ok := a.searchFacts(declaration); ok {
		return classification{reason: searchReason, cause: searchCause, search: &fact}, true
	}
	if fact, ok := a.binarySearchFacts(declaration); ok {
		return classification{reason: binarySearchReason, cause: binarySearchCause, search: &fact}, true
	}
	return classification{}, false
}

// searchFacts verifies the canonical scan declaration and returns the two cases it
// states.
//
//	func FirstIndex(values []int, target int) int {
//	    for i := 0; i < len(values); i++ {
//	        if values[i] == target { return i }
//	    }
//	    return -1
//	}
//
// The declaration is a free non-generic function with two named parameters written
// in separate fields, one `[]int` and one plain `int`, and one plain unnamed `int`
// result. The body holds the scan and nothing else, so no statement can change an
// input, end the invocation early, or read the slice by another route. Every
// reference is matched by the checker's own object identity, so the slice, the
// target, the index and the result cannot be confused with one another however the
// source names them.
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
	// indexedHeader is the whole scan header: one fresh integer index from the
	// literal zero, the less-than guard against the predeclared len of exactly this
	// slice parameter, a guard that costs a constant, and a post that increments
	// that same index by one.
	index, ok := a.indexedHeader(loop, values)
	if !ok || !a.searchGuard(loop.Body, values, target, index) {
		return SearchCases{}, false
	}
	return searchCases(values, searchSymbolFor(values.Name(), target.Name(), index.Name())), true
}

// searchParameters returns the checker's own objects for the scan's two parameters.
//
// The parameter list has to hold exactly two fields with exactly one name each, the
// first written `[]int` and the second plain `int`, both in the source and as the
// checker resolved it. A named slice type, an alias of one, an array, a named
// integer type, a second name in either field, one name listed twice, and a
// parameter that denotes the same object twice are each refused, because a case is a
// claim about which quantity the guard counts and which value it compares against.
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

// searchParameter returns the one parameter object a field declares.
func (a *analyzer) searchParameter(field *ast.Field) (*types.Var, bool) {
	if len(field.Names) != 1 {
		return nil, false
	}
	variable, ok := a.evidence.defs[field.Names[0]].(*types.Var)
	return variable, ok && variable != nil
}

// searchReturnsMissing reports whether one statement is the closing return of the
// scan, which hands back the literal minus one and nothing else.
func searchReturnsMissing(statement ast.Stmt) bool {
	returnStatement, ok := statement.(*ast.ReturnStmt)
	if !ok || len(returnStatement.Results) != 1 {
		return false
	}
	return isMinusOne(returnStatement.Results[0])
}

// isMinusOne reports whether one operand is the value the closing return is written
// with, which Go parses as the unary minus applied to the literal one rather than as a
// single token.
//
// A name that denotes the same value, a constant declared elsewhere, a negated variable,
// and a subtraction are all something else, and the literal is matched on its own kind
// and text so no other spelling passes for it.
func isMinusOne(expr ast.Expr) bool {
	unary, ok := expr.(*ast.UnaryExpr)
	return ok && unary.Op == token.SUB && isIntegerLiteral(unary.X, searchUnit)
}

// searchGuard checks the loop's one body statement, which has to be a single
// comparison of the element at the scan's own index against the declaration's own
// target, guarding a single return of that index.
//
// The if has no initialiser and no else, the comparison reads the element on the
// left and the target on the right, and its one statement returns the very index the
// header declares. A second statement, a branch, another operator, an element of
// another slice, a comparison against something other than the target parameter and
// a return of anything else are each refused, because the best case is a claim about
// the first element that matches and nothing else decides which that is.
func (a *analyzer) searchGuard(body *ast.BlockStmt, values, target, index *types.Var) bool {
	if body == nil || len(body.List) != 1 {
		return false
	}
	statement, ok := body.List[0].(*ast.IfStmt)
	if !ok || statement.Init != nil || statement.Else != nil || statement.Body == nil ||
		len(statement.Body.List) != 1 {
		return false
	}
	returnStatement, ok := statement.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(returnStatement.Results) != 1 || a.objectOf(returnStatement.Results[0]) != index {
		return false
	}
	condition, ok := statement.Cond.(*ast.BinaryExpr)
	if !ok || condition.Op != token.EQL {
		return false
	}
	return a.indexedTerm(condition.X, values, index) && a.objectOf(condition.Y) == target
}

// searchCases writes the two cases of one proved scan in the source's own names.
func searchCases(values *types.Var, symbol string) SearchCases {
	return searchCasesPair(SearchScan, searchDimension(values, symbol),
		SearchCase{Evidence: searchBestEvidence(), Reason: searchBestReason()},
		SearchCase{Growth: GrowthLinear, Expression: linearExpression(symbol),
			Evidence: searchWorstEvidence(symbol), Reason: searchWorstReason()})
}

// Both searches have a constant best case. Each strategy supplies its worst
// bound and the evidence and explanation for both cases.
func searchCasesPair(strategy SearchStrategy, size Dimension, best, worst SearchCase) SearchCases {
	best.Case, best.Kind, best.Growth, best.Expression = searchBest, Theta, GrowthConstant, "1"
	worst.Case, worst.Kind = searchWorst, Theta
	return SearchCases{
		Strategy:    strategy,
		Scope:       searchScope,
		Size:        size,
		Best:        best,
		Worst:       worst,
		Certainty:   CertaintyConditional,
		Assumptions: []string{searchAssumption},
	}
}

// searchDimension states the one input size both cases are stated in, which is the
// length the slice parameter held at entry, in the symbol chosen for this declaration.
func searchDimension(values *types.Var, symbol string) Dimension {
	name := values.Name()
	return Dimension{Name: name, Symbol: symbol, Definition: symbol + " = len(" + name + ")"}
}

// searchBestEvidence names the facts that make one comparison the whole cost when the
// first element matches, and the fact that makes one a floor and not merely a ceiling.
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

// searchBestReason states what the best case covers. It does not restate the bound, which
// is rendered beside it, so the figure appears once.
func searchBestReason() string {
	return "a match at the front ends the scan after one comparison, and an empty slice performs no " +
		"comparison at all"
}

// searchWorstReason states what the worst case covers, for the same reason.
func searchWorstReason() string {
	return "a last-position match or a miss requires a full scan"
}
