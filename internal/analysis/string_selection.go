package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

const stringSelectionCause = "a string selection has separate best and worst cases"

const stringSelectionReason = "a first match can stop the selection early, so no single tight bound covers every input"

// stringSelectionFacts is the one entry of the two first-match string rules,
// sharing one traversal: the declaration restrictions, the single string-slice
// parameter, the two-statement body and the range iterating the parameter. The
// result shape picks the rule and keeps each rule's own policy, guard and
// fallback apart.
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
// The selection hands back an existing string. Its guard compares the element
// with one fixed string literal, in either operand order, and the body ends
// with one source-fixed string literal fallback. Unequal byte lengths settle
// such a comparison at once and equal lengths cost at most the literal's byte
// length, so its cost does not grow with the input, and returning an existing
// element copies only its string descriptor. The selection admits the variadic
// spelling and requires the blank index.
//
// The index search hands back the position of the first fixed string, over a
// plain []string with the named index the match returns; a blank name provides
// no callable binding for its cases to attach to, which the trim rule refuses
// the same way. The proof covers one invocation inside the callee for both
// rules; the selection's variadic caller assembles its arguments outside it.
func (a *analyzer) stringSelectionFacts(declaration *ast.FuncDecl) (classification, bool) {
	if !a.searchDeclarationReady(declaration) {
		return classification{}, false
	}
	byIndex := a.resultIsPlainInt(declaration)
	if !byIndex && !a.stringSelectionResult(declaration) {
		return classification{}, false
	}
	if byIndex && declaration.Name.Name == "_" {
		return classification{}, false
	}
	values, ok := a.stringSliceValues(declaration, !byIndex)
	if !ok {
		return classification{}, false
	}
	body := declaration.Body.List
	if len(body) != 2 {
		return classification{}, false
	}
	loop, ok := body[0].(*ast.RangeStmt)
	if !ok || loop.Tok != token.DEFINE || a.objectOf(loop.X) != values {
		return classification{}, false
	}
	if byIndex {
		fact, ok := a.fixedStringSearchMatch(loop, values, body)
		if !ok {
			return classification{}, false
		}
		class := searchClassification(fact, rangeSearchReason, rangeSearchCause)
		class.space = fixedLocalSpace(fixedStringSearchSpaceFact)
		return class, true
	}
	fact, ok := a.stringSelectionMatch(loop, values, body)
	if !ok {
		return classification{}, false
	}
	return searchClassification(fact, stringSelectionReason, stringSelectionCause), true
}

// stringSelectionResult requires the single unnamed predeclared string result
// the selection hands back.
func (a *analyzer) stringSelectionResult(declaration *ast.FuncDecl) bool {
	results := declaration.Type.Results
	return results != nil && len(results.List) == 1 && len(results.List[0].Names) == 0 &&
		a.isPredeclared(results.List[0].Type, types.Typ[types.String])
}

// stringSelectionMatch checks the selection's own shape over the shared
// traversal: the blank index, the fresh element distinct from the parameter,
// the guard comparing the element with one fixed string literal in either
// order and the source-fixed string literal fallback.
func (a *analyzer) stringSelectionMatch(loop *ast.RangeStmt, values *types.Var, body []ast.Stmt) (SearchCases, bool) {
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

// stringSliceValues reports the one parameter a string traversal ranges over:
// exactly one named nonblank field spelled []string or, when allowVariadic is
// set, ...string over the predeclared string, resolving to the slice of the
// predeclared string. The caller checks the declaration's own result shape.
func (a *analyzer) stringSliceValues(declaration *ast.FuncDecl, allowVariadic bool) (*types.Var, bool) {
	fields := declaration.Type.Params.List
	if len(fields) != 1 {
		return nil, false
	}
	if !allowVariadic {
		if _, ok := fields[0].Type.(*ast.Ellipsis); ok {
			return nil, false
		}
	}
	if !a.stringSliceType(fields[0].Type) {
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

// stringSelectionVariables reports the fresh element of the selection's range
// header. The index is the blank identifier and the element the shared fresh
// element check reports; the type of the ranged slice makes it a string.
func (a *analyzer) stringSelectionVariables(loop *ast.RangeStmt) (*types.Var, bool) {
	blank, ok := loop.Key.(*ast.Ident)
	if !ok || blank.Name != "_" {
		return nil, false
	}
	return a.stringSelectionElement(loop)
}

// stringSelectionElement reports the fresh element both string rules share:
// the nonblank variable the range header names as its value, resolved through
// the checker's definition, so an assignment to existing storage cannot pass
// as fresh. A nil loop value fails the same type assertion.
func (a *analyzer) stringSelectionElement(loop *ast.RangeStmt) (*types.Var, bool) {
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

// fixedStringSearchMatch checks the index search's own shape over the shared
// traversal: the named fresh index and element, the guard whose match returns
// the index and whose other operand is one fixed string — a literal or a sound
// named string constant — in either order, admitted by the comparison evidence
// the scalar rules already state, and the -1 miss. The equality form returns
// the loop's index; the skip form continues on a mismatch and returns the
// index after the guard.
func (a *analyzer) fixedStringSearchMatch(loop *ast.RangeStmt, values *types.Var, body []ast.Stmt) (SearchCases, bool) {
	index, ok := a.freshIntegerLocal(loop.Key, types.Int)
	if !ok || index.Name() == "_" {
		return SearchCases{}, false
	}
	element, ok := a.stringSelectionElement(loop)
	if !ok || element == index || element.Name() == index.Name() ||
		index.Name() == values.Name() || element.Name() == values.Name() {
		return SearchCases{}, false
	}
	condition, ok := a.firstMatchOrSkip(loop.Body, index)
	if !ok {
		return SearchCases{}, false
	}
	// One operand is the element by object identity and the other is the fixed
	// string the scalar rules already bound: a literal or a sound named string
	// constant, never two runtime strings.
	other, ok := a.nonKeyOperand(condition, element)
	if !ok {
		return SearchCases{}, false
	}
	if _, ok := a.classifyStringComparison(condition); !ok {
		return SearchCases{}, false
	}
	if !searchReturnsMissing(body[1]) {
		return SearchCases{}, false
	}
	// The size symbol stays distinct from every name the source states, the
	// fixed string's constant identifier included.
	taken := []string{values.Name(), index.Name(), element.Name()}
	if ident, ok := ast.Unparen(other).(*ast.Ident); ok {
		taken = append(taken, ident.Name)
	}
	symbol := searchSymbolFor(taken...)
	return fixedStringSearchCases(values, symbol), true
}

// fixedStringSearchCases writes the two cases of one proved fixed-string index
// search in the source's own names. The size counts the strings at entry, and
// the range reads the descriptor directly, so the cases are established.
func fixedStringSearchCases(values *types.Var, symbol string) SearchCases {
	return searchCasesPair(SearchRange, searchDimension(values, symbol),
		SearchCase{Evidence: fixedStringSearchBestEvidence(), Reason: fixedStringSearchBestReason()},
		SearchCase{Growth: GrowthLinear, Expression: linearExpression(symbol),
			Evidence: fixedStringSearchWorstEvidence(symbol), Reason: stringSelectionWorstReason()})
}

// fixedStringSearchBestEvidence reuses the range search's first facts — the
// one descriptor read and the attainable first match — and adds the two the
// fixed text and the scalar return demand.
func fixedStringSearchBestEvidence() []string {
	return append(rangeSearchBestEvidence(),
		"unequal byte lengths settle that comparison at once, and equal lengths compare at most the fixed text's bytes",
		"returning the index hands back one scalar, never a string")
}

// fixedStringSearchWorstEvidence states the full-scan paths with the exact
// inputs that reach them and what each path hands back.
func fixedStringSearchWorstEvidence(symbol string) []string {
	return []string{
		"a nonempty slice needs 1 to " + symbol + " comparisons, each reading one string descriptor",
		"unequal byte lengths settle each comparison at once, and equal lengths compare at most the fixed text's bytes",
		"an early match stops the search sooner",
		"for every positive size, put the only match last or use only nonmatching strings, " +
			"so either input needs all " + symbol + " comparisons",
		"a hit returns its in-range index and a miss returns -1",
		"the initial descriptor read still takes constant time on an empty or nil slice",
	}
}

func fixedStringSearchBestReason() string {
	return "a match at the first element ends the search after one comparison, and an empty or nil slice performs no comparison at all"
}
