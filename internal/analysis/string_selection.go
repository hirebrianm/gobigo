package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

const stringSelectionCause = "a string selection has separate best and worst cases"

const stringSelectionReason = "a first match can stop the selection early, so no single tight bound covers every input"

// stringSelectionFacts recognizes the first-match selection of an existing
// string from a []string or ...string parameter by object identity.
//
//	func Choose(parts ...string) string {
//	    for _, part := range parts {
//	        if part != "" {
//	            return part
//	        }
//	    }
//	    return ""
//	}
//
// The guard compares the element with one fixed string literal, in either
// operand order, and the body ends with one source-fixed string literal
// fallback. Unequal byte lengths settle such a comparison at once and equal
// lengths cost at most the literal's byte length, so its cost does not grow
// with the input, and returning an existing element copies only its string
// descriptor. The model covers one invocation inside the callee only; it makes
// no claim for the variadic argument setup at the caller.
func (a *analyzer) stringSelectionFacts(declaration *ast.FuncDecl) (SearchCases, bool) {
	if !a.searchDeclarationReady(declaration) {
		return SearchCases{}, false
	}
	values, ok := a.stringSelectionParameter(declaration)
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
	element, ok := a.stringSelectionVariables(loop)
	if !ok || element.Name() == values.Name() {
		return SearchCases{}, false
	}
	condition, ok := a.stringSelectionGuard(loop.Body, element)
	if !ok || !a.stringSelectionComparison(condition, element) {
		return SearchCases{}, false
	}
	if !isStringLiteralReturn(body[1]) {
		return SearchCases{}, false
	}
	symbol := searchSymbolFor(values.Name(), element.Name())
	return stringSelectionCases(values, symbol), true
}

// stringSelectionParameter reports the one parameter a string selection ranges
// over. It requires exactly one named nonblank field spelled []string or
// ...string over the predeclared string, resolving to the slice of the
// predeclared string, and the single unnamed predeclared string result.
func (a *analyzer) stringSelectionParameter(declaration *ast.FuncDecl) (*types.Var, bool) {
	fields := declaration.Type.Params.List
	if len(fields) != 1 || !a.stringSliceType(fields[0].Type) {
		return nil, false
	}
	values, ok := a.searchParameter(fields[0])
	if !ok || values.Name() == "_" {
		return nil, false
	}
	slice, ok := types.Unalias(values.Type()).(*types.Slice)
	if !ok || types.Unalias(slice.Elem()) != types.Typ[types.String] {
		return nil, false
	}
	results := declaration.Type.Results
	if results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 ||
		!a.isPredeclared(results.List[0].Type, types.Typ[types.String]) {
		return nil, false
	}
	return values, true
}

// stringSliceType requires the []string or ...string spelling over an element
// spelled as the predeclared string. The variadic field wraps the element
// itself, so ...[]string fails here: an array type is not the predeclared
// string. The caller checks the parameter's resolved slice as well.
func (a *analyzer) stringSliceType(expr ast.Expr) bool {
	if ellipsis, ok := expr.(*ast.Ellipsis); ok {
		return a.isPredeclared(ellipsis.Elt, types.Typ[types.String])
	}
	slice, ok := expr.(*ast.ArrayType)
	return ok && slice.Len == nil && a.isPredeclared(slice.Elt, types.Typ[types.String])
}

// stringSelectionVariables reports the fresh element of the range header. The
// index is the blank identifier and the element a fresh nonblank variable the
// range itself defines; the type of the ranged slice makes it a string.
func (a *analyzer) stringSelectionVariables(loop *ast.RangeStmt) (*types.Var, bool) {
	blank, ok := loop.Key.(*ast.Ident)
	if !ok || blank.Name != "_" || loop.Value == nil {
		return nil, false
	}
	ident, ok := loop.Value.(*ast.Ident)
	if !ok || ident.Name == "_" {
		return nil, false
	}
	variable, ok := a.evidence.defs[ident].(*types.Var)
	if !ok || variable == nil {
		return nil, false
	}
	return variable, true
}

// stringSelectionGuard checks the one guard of the selection: a plain if with
// one statement, no initializer or else, comparing the element with one fixed
// string literal. A one-statement body returns the element on equality or
// inequality; a two-statement body skips with a bare continue on either
// comparison and returns the element after the if.
func (a *analyzer) stringSelectionGuard(body *ast.BlockStmt, element *types.Var) (*ast.BinaryExpr, bool) {
	// The direct form tests op and the skip form continues on its opposite,
	// so both operators are tried.
	for _, op := range []token.Token{token.EQL, token.NEQ} {
		if condition, ok := a.firstMatchShape(body, element, op, true); ok {
			return condition, true
		}
	}
	return nil, false
}

// stringSelectionComparison requires one operand to be the element by object
// identity and the other operand to be a string literal, in either order. Two
// runtime strings never qualify: the model bounds a comparison to fixed text,
// not one value against another.
func (a *analyzer) stringSelectionComparison(condition *ast.BinaryExpr, element *types.Var) bool {
	switch {
	case a.objectOf(condition.X) == element:
		return isStringLiteral(condition.Y)
	case a.objectOf(condition.Y) == element:
		return isStringLiteral(condition.X)
	}
	return false
}

// isStringLiteral matches a source-fixed string literal, interpreted or raw.
func isStringLiteral(expr ast.Expr) bool {
	literal, ok := expr.(*ast.BasicLit)
	return ok && literal.Kind == token.STRING
}

// stringSelectionCases writes the two cases of one proved string selection in
// the source's own names. The size counts the strings at entry, and the range
// reads the descriptor directly, so the cases are established.
func stringSelectionCases(values *types.Var, symbol string) SearchCases {
	return searchCasesPair(SearchRange, searchDimension(values, symbol),
		SearchCase{Evidence: stringSelectionBestEvidence(), Reason: stringSelectionBestReason()},
		SearchCase{Growth: GrowthLinear, Expression: linearExpression(symbol),
			Evidence: stringSelectionWorstEvidence(symbol), Reason: stringSelectionWorstReason()})
}

func stringSelectionBestEvidence() []string {
	return []string{
		"the range reads the slice descriptor once, even for an empty or nil slice",
		"a match at the first element ends the selection after one comparison to the fixed-size literal",
		"unequal byte lengths settle that comparison at once, and equal lengths require comparing at most the literal's bytes",
		"returning an existing element copies only its string descriptor",
	}
}

func stringSelectionWorstEvidence(symbol string) []string {
	return []string{
		"a nonempty slice needs 1 to " + symbol + " comparisons, each to the fixed-size literal",
		"unequal byte lengths settle each comparison at once, and equal lengths require comparing at most the literal's bytes",
		"an early match stops the selection sooner",
		"a first match at the last position and an input with no match both require all " + symbol + " comparisons",
		"every path returns the matched element or the fallback literal, copying only a string descriptor",
		"the initial descriptor read still takes constant time on an empty or nil slice",
	}
}

func stringSelectionBestReason() string {
	return "a match at the first element ends the selection after one comparison, and an empty or nil slice performs no comparison at all"
}

func stringSelectionWorstReason() string {
	return "a last-position match or an input with no match requires a full scan"
}
