package analysis

import (
	"go/ast"
	gobconstant "go/constant"
	"go/token"
	"go/types"
	"strconv"
)

// utf8Path is the one import path the optional validity rejection models.
const utf8Path = "unicode/utf8"

// composeBoundedBytes proves a conditional Θ(1) per invocation for a byte
// validator that enforces a source-fixed cap before a bounded scan.
//
//	func Safe(text string) bool {
//	    if len(text) != 16 { return false }
//	    for i := 0; i < len(text); i++ {
//	        c := text[i]
//	        if (c < '0' || c > '9') && (c < 'a' || c > 'f') { return false }
//	    }
//	    return true
//	}
//
// The cap bounds the passes the scan can make, so the whole declaration is
// constant even though the scan alone can run once per byte of an arbitrarily
// long input. The bound stays conditional on the predeclared len, which a
// sibling file could shadow.
//
// One optional rejection may sit between the cap guard and the scan, refusing
// input the byte scan alone would admit:
//
//	func Safe(text string) bool {
//	    if len(text) != 16 { return false }
//	    if !utf8.ValidString(text) { return false }
//	    for i := 0; i < len(text); i++ {
//	        c := text[i]
//	        if c < 0x20 || c == 0x7f { return false }
//	    }
//	    return true
//	}
//
// A validator may also end at the cap and the validation, without an explicit loop:
//
//	func Safe(text string) bool {
//	    if len(text) > 64 { return false }
//	    return utf8.ValidString(text)
//	}
//
// That shape returns the modeled call directly, so its proof names the cap and
// the validation alone.
//
// The import of unicode/utf8 is never loaded, so the operation's signature and
// the work one validation can take are assumptions this bound carries beside the
// len one.
func (a *analyzer) composeBoundedBytes(declaration *ast.FuncDecl) (classification, bool) {
	if declaration == nil || declaration.Recv != nil || declaration.Body == nil ||
		declaration.Type.TypeParams != nil {
		return classification{}, false
	}
	input, ok := a.boundedBytesSignature(declaration)
	if !ok {
		return classification{}, false
	}
	body := declaration.Body.List
	// Three statements is the shape with no validity rejection, four the shape
	// with one and two the shape that returns the modeled validation directly,
	// so a body of any other length holds none of them.
	if len(body) != 2 && len(body) != 3 && len(body) != 4 {
		return classification{}, false
	}
	// A blank name provides no callable binding, so the forms with the modeled
	// rejection and with the direct return refuse it before any modeled flag is
	// set.
	if (len(body) == 2 || len(body) == 4) && declaration.Name.Name == "_" {
		return classification{}, false
	}
	limit, ok := a.boundedBytesGuard(body[0], input)
	if !ok {
		return classification{}, false
	}
	// Two statements hold nothing between the guard and the direct return of the
	// modeled validation, so no scan is involved and the proof names the cap and
	// the validation alone.
	if len(body) == 2 {
		return a.composeDirectUTF8Return(declaration, body, input, limit)
	}
	// The optional rejection is the one statement between the guard and the scan,
	// so no work of any kind is admitted ahead of the cap.
	operation := ""
	if len(body) == 4 {
		if operation, ok = a.boundedBytesValidity(body[1], input); !ok {
			return classification{}, false
		}
	}
	// The last statement always closes the declaration and the penultimate one
	// always holds the scan, so the shape of the body selects the statements
	// directly.
	closing, _ := body[len(body)-1].(*ast.ReturnStmt)
	if !a.predeclaredReturn(closing, types.Universe.Lookup("true")) {
		return classification{}, false
	}
	loop, ok := body[len(body)-2].(*ast.ForStmt)
	if !ok || loop.Body == nil {
		return classification{}, false
	}
	index, ok := a.searchHeader(loop, input)
	if !ok {
		return classification{}, false
	}
	if !a.boundedBytesBody(loop.Body, index, input) {
		return classification{}, false
	}
	if a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	fixed := strconv.FormatInt(limit.value, 10)
	evidence := boundedBytesEvidence(input.Name(), fixed, limit.upper)
	assumptions := []string{lenNamedShadowAssumption}
	if operation != "" {
		// An operation of an unloaded import contributed to this bound.
		a.modeledOperation = true
		evidence = append(evidence, boundedUTF8Evidence(operation, fixed)...)
		assumptions = appendAssumptions(assumptions, boundedUTF8Assumption(operation))
	}
	return conditionalConstant(
		evidence,
		assumptions,
		boundedBytesReason(declaration.Name.Name, fixed, limit.upper),
	), true
}

// boundedBytesValidity accepts the one optional statement this rule admits
// between the cap guard and the scan: a plain if with no initializer or else
// whose only statement returns the predeclared false and whose condition is the
// direct negation of one unicode/utf8 validity call on the input itself.
//
// It reports the name of the operation the source spells. The import is never
// loaded, so nothing here establishes a type, a conversion or a result for the
// call. The qualifier's binding, the operation's name, the one argument, the
// absence of an ellipsis and the operation's agreement with the parameter's own
// type are therefore all that can be checked, and each is checked, so no validity
// is inferred from a name alone.
func (a *analyzer) boundedBytesValidity(statement ast.Stmt, input *types.Var) (string, bool) {
	reject, ok := statement.(*ast.IfStmt)
	if !ok || reject.Init != nil || reject.Else != nil {
		return "", false
	}
	if !a.predeclaredReturn(guardReturn(reject.Body), types.Universe.Lookup("false")) {
		return "", false
	}
	// The negation is direct, so a wrapped condition and any other operator are
	// refused rather than unwrapped.
	negated, ok := reject.Cond.(*ast.UnaryExpr)
	if !ok || negated.Op != token.NOT {
		return "", false
	}
	call, ok := negated.X.(*ast.CallExpr)
	if !ok {
		return "", false
	}
	return a.boundedUTF8ValidityCall(call, input)
}

// Both validation forms require the same package, operation and input.
func (a *analyzer) boundedUTF8ValidityCall(call *ast.CallExpr, input *types.Var) (string, bool) {
	// The file's import policy is shared by both forms: exactly one
	// unambiguous qualifier binds the modeled path, so a second import of it
	// leaves the binding ambiguous even though each alias compiles.
	if !a.bindsUTF8Import {
		return "", false
	}
	operation := boundedUTF8Operation(input)
	if operation == "" || call.Ellipsis.IsValid() || len(call.Args) != 1 {
		return "", false
	}
	selection, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || selection.Sel.Name != operation || !a.boundedUTF8Qualifier(selection) {
		return "", false
	}
	// The argument is the input itself by the checker's own object, so a package
	// variable of the same type, a conversion and a nested read are each refused.
	if a.objectOf(call.Args[0]) != input {
		return "", false
	}
	return operation, true
}

// composeDirectUTF8Return checks the return after a verified length guard.
func (a *analyzer) composeDirectUTF8Return(declaration *ast.FuncDecl, body []ast.Stmt, input *types.Var, limit boundedBytesCap) (classification, bool) {
	closing, ok := body[1].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return classification{}, false
	}
	call, ok := closing.Results[0].(*ast.CallExpr)
	if !ok {
		return classification{}, false
	}
	operation, ok := a.boundedUTF8ValidityCall(call, input)
	if !ok {
		return classification{}, false
	}
	if a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	// The flag is set only after every check has passed, so a refused shape
	// leaks nothing to the rest of the file.
	a.modeledOperation = true
	fixed := strconv.FormatInt(limit.value, 10)
	evidence := boundedDirectUTF8Evidence(input.Name(), fixed, limit.upper, operation)
	return conditionalConstant(
		evidence,
		appendAssumptions([]string{lenNamedShadowAssumption}, boundedUTF8Assumption(operation)),
		boundedDirectUTF8Reason(declaration.Name.Name, fixed, limit.upper),
	), true
}

// boundedUTF8Qualifier reports whether one selector's qualifier denotes the
// package this rule models, by the checker's own binding and never by the name
// the source spells. An alias of the path binds the same object and is accepted,
// while another package under the same name, a dot import, a blank import and a
// local declaration of the name each denote something else.
func (a *analyzer) boundedUTF8Qualifier(selection *ast.SelectorExpr) bool {
	qualifier, ok := selection.X.(*ast.Ident)
	if !ok {
		return false
	}
	binding, ok := a.evidence.object(qualifier).(*types.PkgName)
	return ok && binding.Imported() != nil && binding.Imported().Path() == utf8Path
}

// boundedUTF8Operation names the one unicode/utf8 validity operation whose
// standard argument is the input's own type: ValidString reads the predeclared
// string and Valid the plain []byte. An input that is neither names no operation,
// so no validity call is admitted for it.
func boundedUTF8Operation(input *types.Var) string {
	parameter := types.Unalias(input.Type())
	if types.Identical(parameter, types.Typ[types.String]) {
		return "ValidString"
	}
	if slice, ok := parameter.(*types.Slice); ok &&
		types.Unalias(slice.Elem()) == types.Universe.Lookup("byte").Type() {
		return "Valid"
	}
	return ""
}

// boundedUTF8Evidence names what the validity rejection adds to the proof, in
// proof order after the cap facts: the binding of the qualifier, the one call the
// rule admits, the work one validation of the capped input can take, and the fact
// that the rejection ends the declaration before the scan starts.
func boundedUTF8Evidence(operation, fixed string) []string {
	return []string{
		"the checker bound the qualifier of this selector to the package this file imports as " + utf8Path,
		"the selection names " + operation + ", one of the two " + utf8Path + " validity operations this rule " +
			"models, and its one argument is the input itself with no conversion and no ellipsis",
		"one validation of at most " + fixed + " bytes costs at most constant setup plus work linear in the " +
			"length of that capped input, including invalid and empty inputs",
		"the rejection returns false before the scan starts, so it adds no pass to the passes the cap admits",
	}
}

// boundedUTF8Assumption states what the model assumes about the one import it
// does not load: the standard signature of the operation and the work one
// validation of the capped input can take. It claims nothing about a byte value,
// a cycle count or anything a compiler promises.
func boundedUTF8Assumption(operation string) string {
	return "the import of " + utf8Path + " was not loaded, so the model assumes " + utf8Path + "." + operation +
		" takes one argument of the input's own type and returns the predeclared bool, and validates it in at " +
		"most linear time in the number of bytes it examines, which the fixed cap bounds"
}

// The direct return has no indexed loop to account for.
func boundedDirectUTF8Evidence(input, fixed string, upper bool, operation string) []string {
	rejection := "the guard rejects inputs longer than " + fixed + " bytes, so the call sees inputs of at most " + fixed + " bytes"
	if !upper {
		rejection = "the guard rejects inputs whose length differs from " + fixed + " bytes, so the call sees inputs of exactly " + fixed + " bytes"
	}
	return []string{
		"len(" + input + ") reads the input's count of bytes, so one unit of the cap is one byte",
		rejection,
		"the checker bound the qualifier of this selector to the package this file imports as " + utf8Path,
		"the return hands back " + operation + ", one of the two " + utf8Path + " validity operations this rule " +
			"models, and its one argument is the input itself with no conversion and no ellipsis",
		"after the guard, one validation of at most " +
			fixed + " bytes costs at most constant setup plus work linear in the length of that capped input, " +
			"including invalid and empty inputs",
	}
}

// boundedDirectUTF8Reason states why the cap plus the returned validation makes
// the whole declaration constant. Unlike the scan family's reason it names no
// scan, because this shape holds none.
func boundedDirectUTF8Reason(caller, fixed string, upper bool) string {
	refusal := "rejects inputs longer than " + fixed + " bytes"
	if !upper {
		refusal = "rejects inputs whose length is not exactly " + fixed + " bytes"
	}
	return caller + " " + refusal + " and then returns one validation of the capped input, so each invocation takes Θ(1)"
}

// boundedBytesSignature reports the single byte input of a bounded validator.
// The declaration must be a free function with one named non-blank parameter
// spelled as the predeclared string or the plain []byte, and one unnamed
// predeclared bool result. An alias, a defined type, an array, a second
// parameter, a blank name and a named or non-bool result are each refused.
func (a *analyzer) boundedBytesSignature(declaration *ast.FuncDecl) (*types.Var, bool) {
	params := declaration.Type.Params
	results := declaration.Type.Results
	if params == nil || len(params.List) != 1 {
		return nil, false
	}
	field := params.List[0]
	if len(field.Names) != 1 || field.Names[0].Name == "_" {
		return nil, false
	}
	if !a.isPredeclared(field.Type, types.Typ[types.String]) && !a.isPlainByteSlice(field.Type) {
		return nil, false
	}
	input, ok := a.searchParameter(field)
	if !ok {
		return nil, false
	}
	if results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 ||
		!a.isPredeclared(results.List[0].Type, types.Typ[types.Bool]) {
		return nil, false
	}
	return input, true
}

// boundedBytesGuard checks the statement before the scan: a plain if with no
// initializer or else whose condition refuses every input above the fixed cap
// or of a different fixed length, and whose only statement returns the
// predeclared false.
func (a *analyzer) boundedBytesGuard(statement ast.Stmt, input *types.Var) (boundedBytesCap, bool) {
	guard, ok := statement.(*ast.IfStmt)
	if !ok || guard.Init != nil || guard.Else != nil {
		return boundedBytesCap{}, false
	}
	if !a.predeclaredReturn(guardReturn(guard.Body), types.Universe.Lookup("false")) {
		return boundedBytesCap{}, false
	}
	return a.boundedBytesCapTest(guard.Cond, input)
}

// boundedBytesCapTest reports whether one condition is len(input) compared
// with a fixed cap K so that entering the loop implies the input holds at most
// K bytes: len(input) != K, K != len(input), len(input) > K or K < len(input).
// A lower-bound or equality test states no cap and is refused.
func (a *analyzer) boundedBytesCapTest(condition ast.Expr, input *types.Var) (boundedBytesCap, bool) {
	binary, ok := condition.(*ast.BinaryExpr)
	if !ok {
		return boundedBytesCap{}, false
	}
	// Normalize the length side once: exactly one operand may be len(input),
	// and only these operators refuse every input the cap does not admit.
	lengthLeft, lengthRight := a.indexedLengthGuard(binary.X, input), a.indexedLengthGuard(binary.Y, input)
	var limit boundedBytesCap
	switch {
	case lengthLeft && !lengthRight:
		// Recognize only rejection for a different length or a length
		// above the cap.
		switch binary.Op {
		case token.NEQ:
		case token.GTR:
			limit.upper = true
		default:
			return boundedBytesCap{}, false
		}
		value, ok := a.boundedBytesCapOperand(binary.Y)
		if !ok {
			return boundedBytesCap{}, false
		}
		limit.value = value
	case lengthRight && !lengthLeft:
		// K != len(input) and K < len(input), the same refusals reversed.
		switch binary.Op {
		case token.NEQ:
		case token.LSS:
			limit.upper = true
		default:
			return boundedBytesCap{}, false
		}
		value, ok := a.boundedBytesCapOperand(binary.X)
		if !ok {
			return boundedBytesCap{}, false
		}
		limit.value = value
	default:
		// Neither operand or both is the length the cap counts, so no fixed
		// cap is compared against it.
		return boundedBytesCap{}, false
	}
	return limit, true
}

// boundedBytesCapOperand reports the value of one cap operand: a nonnegative
// integer literal or an identifier the checker resolved to a nonnegative
// integer constant that fits an int64. Variables, calls, computations, other
// lengths, cap and every other operand are refused.
func (a *analyzer) boundedBytesCapOperand(expr ast.Expr) (int64, bool) {
	switch node := expr.(type) {
	case *ast.BasicLit:
		if node.Kind != token.INT {
			return 0, false
		}
	case *ast.Ident:
		object, ok := a.evidence.object(node).(*types.Const)
		if !ok || !isInteger(object.Type()) {
			return 0, false
		}
	default:
		return 0, false
	}
	value := a.evidence.types[expr].Value
	if value == nil || value.Kind() != gobconstant.Int {
		return 0, false
	}
	number, ok := gobconstant.Int64Val(value)
	if !ok || number < 0 || !isInteger(a.evidence.typeOf(expr)) {
		return 0, false
	}
	return number, true
}

// boundedBytesBody checks the scan's body. The body is either one fresh byte
// read followed by the rejection if, or the rejection if alone with its input
// reads inline. The fresh read declares a byte local under a name that is
// neither the parameter's nor the index's, so it cannot shadow them. Both
// forms hold nothing but the rejection, whose condition must test exactly the
// byte of this pass against fixed literals.
func (a *analyzer) boundedBytesBody(body *ast.BlockStmt, index, input *types.Var) bool {
	list := body.List
	if len(list) != 1 && len(list) != 2 {
		return false
	}
	if len(list) == 2 {
		fresh, ok := a.freshIndexedByte(list[0], body, input, index)
		if !ok {
			return false
		}
		return a.boundedBytesRejection(list[1], fresh, input, index)
	}
	return a.boundedBytesRejection(list[0], nil, input, index)
}

// freshIndexedByte checks the one statement a byte pass opens with: a short
// declaration of one fresh byte local, read from exactly the input at exactly the
// loop's own index, and it reports that local. The name has to differ from both the
// input's and the index's, so a fresh read cannot spell either of them, and the local
// has to be byte storage this very body declares, so neither the parameter nor an
// outer local stands in for the read. The object identity is checked beside the
// spelling.
func (a *analyzer) freshIndexedByte(statement ast.Stmt, body *ast.BlockStmt,
	input, index *types.Var) (*types.Var, bool) {
	assign, ok := statement.(*ast.AssignStmt)
	if !ok || assign.Tok != token.DEFINE || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return nil, false
	}
	// A fresh read spelled like the parameter or the index shadows it, so
	// the name must differ even though object identity is checked too.
	target, ok := assign.Lhs[0].(*ast.Ident)
	if !ok || target.Name == "_" || target.Name == input.Name() || target.Name == index.Name() {
		return nil, false
	}
	read, isRead := assign.Rhs[0].(*ast.IndexExpr)
	fresh := a.objectOf(target)
	if fresh == nil || !isRead || !a.boundedByteLocal(fresh, body) ||
		a.objectOf(read.X) != input || a.objectOf(read.Index) != index {
		return nil, false
	}
	return fresh, true
}

// boundedBytesRejection requires one plain if with no initializer or else whose
// only statement returns the predeclared false and whose condition tests
// exactly the byte of this pass against fixed literals.
func (a *analyzer) boundedBytesRejection(statement ast.Stmt, fresh *types.Var, input, index *types.Var) bool {
	reject, ok := statement.(*ast.IfStmt)
	if !ok || reject.Init != nil || reject.Else != nil {
		return false
	}
	if !a.predeclaredReturn(guardReturn(reject.Body), types.Universe.Lookup("false")) {
		return false
	}
	return a.boundedBytesPredicate(reject.Cond, fresh, input, index)
}

// boundedByteLocal requires the fresh local to be byte storage declared inside
// the loop body itself, so neither the parameter nor an outer local can stand
// in for the read.
func (a *analyzer) boundedByteLocal(variable *types.Var, body *ast.BlockStmt) bool {
	if !types.Identical(variable.Type(), types.Typ[types.Uint8]) {
		return false
	}
	position := variable.Pos()
	return position.IsValid() && position > body.Lbrace && position < body.End()
}

// boundedBytesPredicate reports whether one rejection condition tests exactly
// the byte of this pass against fixed integer or rune literals, combined only
// with the boolean operators, negation and parentheses the family admits. The
// fresh local carries the read when the body declares one; with no fresh local,
// every operand must be the inline indexed read itself.
func (a *analyzer) boundedBytesPredicate(condition ast.Expr, fresh *types.Var, values, index *types.Var) bool {
	switch node := ast.Unparen(condition).(type) {
	case *ast.BinaryExpr:
		if node.Op == token.LAND || node.Op == token.LOR {
			return a.boundedBytesPredicate(node.X, fresh, values, index) &&
				a.boundedBytesPredicate(node.Y, fresh, values, index)
		}
		if !isComparison(node.Op) {
			return false
		}
		// One operand is the byte and the other a fixed literal, in either order.
		byteLeft, literalLeft := a.boundedBytesByte(node.X, fresh, values, index), a.boundedBytesLiteral(node.X)
		byteRight, literalRight := a.boundedBytesByte(node.Y, fresh, values, index), a.boundedBytesLiteral(node.Y)
		return (byteLeft && literalRight) || (byteRight && literalLeft)
	case *ast.UnaryExpr:
		return node.Op == token.NOT && a.boundedBytesPredicate(node.X, fresh, values, index)
	default:
		return false
	}
}

// boundedBytesByte reports whether one predicate operand is the byte this pass
// reads: the fresh local when the body declares one, or the inline indexed read
// of the input at the loop's own index when it does not.
func (a *analyzer) boundedBytesByte(expr ast.Expr, fresh *types.Var, values, index *types.Var) bool {
	node := ast.Unparen(expr)
	if fresh != nil {
		return a.objectOf(node) == fresh
	}
	read, ok := node.(*ast.IndexExpr)
	return ok && a.objectOf(read.X) == values && a.objectOf(read.Index) == index
}

// boundedBytesLiteral reports whether one predicate operand is a fixed integer
// or rune literal.
func (a *analyzer) boundedBytesLiteral(expr ast.Expr) bool {
	literal, ok := ast.Unparen(expr).(*ast.BasicLit)
	return ok && (literal.Kind == token.INT || literal.Kind == token.CHAR)
}

// predeclaredReturn reports whether one return hands back the given predeclared
// constant as its only result.
func (a *analyzer) predeclaredReturn(closing *ast.ReturnStmt, want types.Object) bool {
	return closing != nil && len(closing.Results) == 1 && a.objectIs(closing.Results[0], want)
}

// boundedBytesCap is the fixed cap one validator's guard enforces before the
// scan, together with the kind of test that enforces it.
type boundedBytesCap struct {
	// value is the cap, resolved to its nonnegative int64 value.
	value int64
	// upper reports that the guard refuses inputs over the cap with len(s) > K,
	// rather than inputs of a different length with len(s) != K.
	upper bool
}

// boundedBytesEvidence names what the bound rests on, in proof order: the byte
// length the cap counts, the rejection that enforces it, the passes the cap
// admits with the early return, the index and the bounds check of one pass,
// the fixed reads and predicate of a pass, and the constant cost of the whole
// declaration. It never claims that every admitted pass runs.
func boundedBytesEvidence(input, fixed string, upper bool) []string {
	rejection := "the guard rejects inputs longer than " + fixed + " bytes, so the loop is entered only for inputs of at most " + fixed + " bytes"
	if !upper {
		rejection = "the guard rejects inputs whose length differs from " + fixed + " bytes, so the loop is entered only for inputs of exactly " + fixed + " bytes"
	}
	return []string{
		"len(" + input + ") reads the input's count of bytes, so one unit of the cap is one byte",
		rejection,
		"the loop makes at most " + fixed + " passes, and a rejection returns false immediately, so the scan can stop earlier",
		"the index starts at zero and advances by one each pass, and the loop condition checks it against len(" + input + "), so every read of the current byte is in bounds",
		"each pass has a fixed number of possible reads of the current byte and a fixed predicate of literal comparisons",
		"a pass costs Θ(1), and the whole declaration costs Θ(1) per invocation even at zero bytes",
	}
}

// boundedBytesReason states why the cap makes the whole declaration constant.
func boundedBytesReason(caller, fixed string, upper bool) string {
	refusal := "rejects inputs longer than " + fixed + " bytes before the scan"
	if !upper {
		refusal = "rejects inputs whose length is not exactly " + fixed + " bytes"
	}
	return caller + " " + refusal + ", so each invocation takes Θ(1)"
}
