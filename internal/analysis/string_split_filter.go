package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"strconv"
)

// The split-filter rule recognizes this complete body:
//
//	func Fields(s string) []string {
//	    parts := strings.Split(s, ",")
//	    result := make([]string, 0, len(parts))
//	    for _, p := range parts {
//	        p = strings.TrimSpace(p)
//	        if p != "" {
//	            result = append(result, p)
//	        }
//	    }
//	    return result
//	}
//
// The split accounts for the entry bytes and the filter then meets each piece
// once: it trims the piece, compares it with the empty string and appends it at
// most once. The pieces are disjoint substrings of the input that exclude the
// separator matches, so their lengths total at most n.
// The result's capacity equals the piece count, so the at-most-one
// append per piece stays inside it, and the whole body fits the conditional
// Θ(1 + n) bound, where n is the input's byte length on entry. The scan of
// every byte supplies the matching lower bound. The cost is a model of the
// calls, not a guarantee about the Go implementation, and nothing here claims
// anything about the heap or about safety.
//
// The caller has already checked the modeled signature, the strings import and
// the absence of reported problems, so only the body is read here.
func (a *analyzer) composeStringSplitFilter(body []ast.Stmt, parameter *types.Var) (classification, bool) {
	if len(body) != 4 {
		return classification{}, false
	}
	pieces, result, ok := a.splitFilterStorage(body[0], body[1], parameter)
	if !ok {
		return classification{}, false
	}
	loop, ok := body[2].(*ast.RangeStmt)
	if !ok || !a.splitFilterLoop(loop, pieces, result) {
		return classification{}, false
	}
	closing, ok := body[3].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 || a.objectOf(closing.Results[0]) != result {
		return classification{}, false
	}
	a.modeledOperation = true
	dimension := concatDimension(parameter)
	return conditionalLinear(splitFilterEvidence(dimension), splitFilterAssumptions(), dimension,
		splitFilterDeclarationReason(dimension)), true
}

// splitFilterStorage reports the two fresh locals the filter form builds: the
// pieces the modeled split defines and the result the filter appends into and
// returns. Each is the object the checker recorded for that short variable
// declaration's own name, so a rename, an alias and a shadowing declaration are
// all read as the source reads them.
func (a *analyzer) splitFilterStorage(first, second ast.Stmt, parameter *types.Var) (*types.Var, *types.Var, bool) {
	piecesDefine, pieces, ok := a.splitFilterDefine(first)
	if !ok || !a.splitCall(piecesDefine.Rhs[0], parameter) {
		return nil, nil, false
	}
	resultDefine, result, ok := a.splitFilterDefine(second)
	if !ok {
		return nil, nil, false
	}
	return pieces, result, a.splitFilterMake(resultDefine.Rhs[0], pieces)
}

// splitFilterDefine reports one short variable declaration of a single name and
// a single right-hand side, together with the fresh object its name defines.
func (a *analyzer) splitFilterDefine(stmt ast.Stmt) (*ast.AssignStmt, *types.Var, bool) {
	assign, ok := stmt.(*ast.AssignStmt)
	if !ok || assign.Tok != token.DEFINE || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return nil, nil, false
	}
	ident, ok := assign.Lhs[0].(*ast.Ident)
	if !ok {
		return nil, nil, false
	}
	variable, ok := a.evidence.defs[ident].(*types.Var)
	return assign, variable, ok && variable != nil
}

// splitFilterMake requires the result to start as one built-in make of the
// []string spelling: the standard three-argument form, neither call spreading
// an argument, whose length is the literal zero and whose capacity is the
// built-in len of the pieces by the checker's own object.
func (a *analyzer) splitFilterMake(expr ast.Expr, pieces *types.Var) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok || !a.builtinCall(call, "make") || len(call.Args) != 3 || call.Ellipsis.IsValid() {
		return false
	}
	if !a.stringSliceType(call.Args[0]) || !zeroLiteral(call.Args[1]) {
		return false
	}
	capacity, ok := call.Args[2].(*ast.CallExpr)
	if !ok || !a.builtinCall(capacity, "len") || len(capacity.Args) != 1 || capacity.Ellipsis.IsValid() {
		return false
	}
	return a.objectOf(capacity.Args[0]) == pieces
}

// splitFilterLoop requires the filter's range over the pieces: the blank key and
// one fresh element the range itself defines, a body of the modeled trim of that
// element and one guard that appends the element into the result when it differs
// from the empty string. Every read and every write is matched by the resolved
// object, so an element that shadows another local is still the element.
func (a *analyzer) splitFilterLoop(loop *ast.RangeStmt, pieces, result *types.Var) bool {
	if loop.Tok != token.DEFINE || a.objectOf(loop.X) != pieces {
		return false
	}
	element, ok := a.stringSelectionVariables(loop)
	if !ok {
		return false
	}
	body := loop.Body
	if body == nil || len(body.List) != 2 {
		return false
	}
	trim, ok := body.List[0].(*ast.AssignStmt)
	if !ok || trim.Tok != token.ASSIGN || len(trim.Lhs) != 1 || len(trim.Rhs) != 1 ||
		a.objectOf(trim.Lhs[0]) != element {
		return false
	}
	call, ok := a.normalizeStringsCall(trim.Rhs[0], "TrimSpace")
	if !ok || len(call.Args) != 1 || a.objectOf(call.Args[0]) != element {
		return false
	}
	guard, ok := body.List[1].(*ast.IfStmt)
	if !ok || guard.Init != nil || guard.Else != nil || guard.Body == nil || len(guard.Body.List) != 1 {
		return false
	}
	condition, ok := guard.Cond.(*ast.BinaryExpr)
	if !ok || condition.Op != token.NEQ || !a.splitFilterEmptyTest(condition, element) {
		return false
	}
	return a.splitFilterAppend(guard.Body.List[0], element, result)
}

// splitFilterAppend requires the guard's one statement to be the single
// assignment that appends the element to the result by the checker's own objects
// without spreading the element, and stores that result back into the same
// object. The spread is refused by position: the element's type is not resolved
// here, so a spread of a string element would otherwise match.
func (a *analyzer) splitFilterAppend(stmt ast.Stmt, element, result *types.Var) bool {
	assign, ok := stmt.(*ast.AssignStmt)
	if !ok || assign.Tok != token.ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 ||
		a.objectOf(assign.Lhs[0]) != result {
		return false
	}
	call, ok := assign.Rhs[0].(*ast.CallExpr)
	if !ok || !a.builtinCall(call, "append") || len(call.Args) != 2 || call.Ellipsis.IsValid() {
		return false
	}
	return a.objectOf(call.Args[0]) == result && a.objectOf(call.Args[1]) == element
}

// splitFilterEmptyTest requires one operand to be the element by object identity
// and the other the empty string literal, in either order. Two runtime strings
// never qualify: the model bounds a comparison to fixed text.
func (a *analyzer) splitFilterEmptyTest(condition *ast.BinaryExpr, element *types.Var) bool {
	if a.objectOf(condition.X) == element && isEmptyStringLiteral(condition.Y) {
		return true
	}
	return a.objectOf(condition.Y) == element && isEmptyStringLiteral(condition.X)
}

// isEmptyStringLiteral reports whether expr is the empty string literal, in the
// interpreted or the raw spelling.
func isEmptyStringLiteral(expr ast.Expr) bool {
	literal, ok := expr.(*ast.BasicLit)
	if !ok || literal.Kind != token.STRING {
		return false
	}
	value, err := strconv.Unquote(literal.Value)
	return err == nil && value == ""
}

const splitFilterTrimAssumption = "the model assumes the standard signature of strings.TrimSpace " +
	"and bounds the work for each piece by a constant plus its original byte length"

const splitFilterBuiltinAssumption = "make, len and append resolve to the built-ins. The model assumes " +
	"make succeeds with a representable slice in at most linear time in its capacity, and copying a " +
	"string descriptor and appending within capacity take constant time"

// splitFilterAssumptions returns the shared split pair beside the filter's own
// two preconditions, as a fresh slice.
func splitFilterAssumptions() []string {
	return append(splitAssumptions(), splitFilterTrimAssumption, splitFilterBuiltinAssumption)
}

// splitFilterEvidence names what the declaration's bound rests on: the
// source-fixed body, the checker's own qualifier binding, the size the bound is
// stated in, the piece accounting the filter performs, the shared scan cost
// model and the lower bound the full scan supplies. It builds a fresh slice per
// call.
func splitFilterEvidence(dimension Dimension) []string {
	evidence := []string{
		"the checker binds both calls to strings. The function splits its parameter on a source-fixed " +
			"separator, trims each piece with TrimSpace and appends only nonempty results",
		dimension.Symbol + " is the input's byte length on entry",
		"the pieces are disjoint substrings excluding separator matches. Their lengths total at most " +
			dimension.Symbol + " bytes, so trimming all pieces costs at most linear time",
		"the result starts empty with capacity equal to the piece count. At most one append per piece " +
			"keeps every append within that capacity",
	}
	evidence = append(evidence, splitScanEvidence(dimension)...)
	return append(evidence,
		"the scan of every byte supplies the matching linear lower bound, and neither modeled call earns a "+
			"bound of its own: the work is accounted for inside the invocation")
}

func splitFilterDeclarationReason(dimension Dimension) string {
	return "the declaration splits the input, trims every piece and appends the nonempty ones, so each " +
		"invocation takes Θ(1 + " + dimension.Symbol + ") under the conditional splitting model"
}
