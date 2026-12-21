package analysis

import (
	"go/ast"
	gobconstant "go/constant"
	"go/token"
	"go/types"
)

// composeSwitch proves the cost of selecting a label for one integer or string
// input. The fixed list of cases bounds the work, regardless of which label wins.
//
// Every ordinary clause returns a constant here. Two fallbacks may depart from
// that once the clauses are verified: an integer switch whose result is the
// predeclared string may format it, which switch_format.go proves
// conditionally, and a string switch whose result is bool may end in one fixed
// tree of modeled affix tests, which affixSwitchFallback below proves
// conditionally.
func (a *analyzer) composeSwitch(declaration *ast.FuncDecl) (classification, bool) {
	// The cheap structural refusals come first, so a declaration that is not this
	// shape never costs a scan of the checker's diagnostics.
	if declaration == nil || declaration.Body == nil || len(declaration.Body.List) == 0 || len(declaration.Body.List) > 2 {
		return classification{}, false
	}
	switchStmt, ok := declaration.Body.List[0].(*ast.SwitchStmt)
	if !ok || switchStmt.Body == nil || switchStmt.Init != nil {
		return classification{}, false
	}
	var fallback ast.Stmt
	if tail := declaration.Body.List[1:]; len(tail) > 0 {
		fallback = tail[0]
	}
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok {
		return classification{}, false
	}
	signature := function.Signature()
	input, ok := switchInput(signature)
	if !ok {
		return classification{}, false
	}
	tag, ok := switchStmt.Tag.(*ast.Ident)
	if !ok || a.evidence.object(tag) != input {
		return classification{}, false
	}
	results := declaration.Type.Results
	if results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 {
		return classification{}, false
	}
	result := results.List[0].Type
	var kind gobconstant.Kind
	switch {
	case a.isPredeclared(result, types.Typ[types.String]):
		kind = gobconstant.String
	case isInteger(a.evidence.typeOf(result)):
		kind = gobconstant.Int
	case isBooleanType(a.evidence.typeOf(result)):
		kind = gobconstant.Bool
	default:
		return classification{}, false
	}
	stringTag := underlyingOf(input.Type()) == types.Typ[types.String]
	fallback, ok = a.switchClauses(switchStmt.Body.List, stringTag, kind, fallback)
	if !ok || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	if stringTag && kind == gobconstant.Bool {
		if affixFallback, ok := a.affixSwitchFallback(declaration, fallback); ok {
			return affixFallback, true
		}
	}
	if kind == gobconstant.String && !stringTag {
		if formatted, ok := a.formattedSwitch(declaration.Name.Name, input, fallback); ok {
			return formatted, true
		}
	}
	if !a.switchReturn(fallback, kind) {
		if !a.isTagReturn(fallback, input, signature) {
			return classification{}, false
		}
		return switchConstantCost(declaration.Name.Name, input.Name(), stringTag, true), true
	}
	if len(declaration.Body.List) == 1 && !stringTag && kind == gobconstant.String {
		return constant(switchEvidence(input.Name()), switchReason(declaration.Name.Name, input.Name())), true
	}
	return switchConstantCost(declaration.Name.Name, input.Name(), stringTag, false), true
}

// affixSwitchFallback proves a string switch with a bool result whose one
// fallback is a fixed affix expression.
//
//	func isExcludedDir(name string) bool {
//	    switch name {
//	    case "vendor", "testdata":
//	        return true
//	    }
//	    return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
//	}
//
// The clauses already hold constant results and source-fixed labels. The
// fallback runs only when no label matched, and its shape is the standalone
// tree rule's: one modeled test per leaf over the declaration's own parameter
// and a source-fixed affix, joined only by && and ||, or a single test. Like
// the formatted fallback, only the declaration takes the bound and the modeled
// flag is set after the whole shape matches.
func (a *analyzer) affixSwitchFallback(declaration *ast.FuncDecl, fallback ast.Stmt) (classification, bool) {
	if declaration.Name.Name == "_" {
		// A declaration named _ has no callable binding for the bound to describe.
		return classification{}, false
	}
	if !a.bindsStringsImport {
		return classification{}, false
	}
	// The signature is the modeled one for the two tests: one named nonblank
	// string parameter and one unnamed bool result, with no receiver, no type
	// parameter and no variadic field.
	if !a.modeledSignature(declaration, types.Typ[types.String], types.Typ[types.Bool]) {
		return classification{}, false
	}
	returning, ok := fallback.(*ast.ReturnStmt)
	if !ok || len(returning.Results) != 1 {
		return classification{}, false
	}
	var operations []string
	if !a.affixLogicOperand(returning.Results[0], declaration, &operations) {
		return classification{}, false
	}
	parameter := declaration.Type.Params.List[0].Names[0].Name
	a.modeledOperation = true
	return conditionalConstant(
		affixSwitchEvidence(parameter),
		affixLogicAssumptions(operations),
		affixSwitchReason(declaration.Name.Name)), true
}

// affixSwitchEvidence names the facts the declaration's bound rests on. The
// clauses and the fallback are proved apart, so no clause claims every test
// runs for the same input: the source fixes the labels, the fallback runs only
// when no label matched, and the fallback expression is bounded by its
// source-fixed affixes. It builds a fresh slice per call.
func affixSwitchEvidence(parameter string) []string {
	return []string{
		"the switch tests the string input " + parameter + " against source-fixed case labels, and a length mismatch ends each test immediately, so fixed case strings bound the byte comparison work",
		"the source fixes the number of case labels, and every ordinary clause returns one bool constant directly",
		"the fallback runs only when no case label matched, and returns one source-fixed tree of modeled " + stringAffixPath +
			".HasPrefix and .HasSuffix tests, possibly a single test, over the parameter " + parameter +
			" itself by the checker's own object and source-fixed affixes, joined only by && and ||",
		"each test compares at most its affix's fixed number of bytes",
		"&& and || short-circuit, so a later test can be skipped once an operand decides the result",
	}
}

// affixSwitchReason states why the whole declaration is conditionally constant
// per invocation.
func affixSwitchReason(caller string) string {
	return caller + " selects a bool constant from a fixed list of string cases, or falls back to one source-fixed tree of modeled " +
		stringAffixPath + " affix tests only when no case matches, and no path does work proportional to any input"
}

// switchInput accepts either a value receiver or a single parameter.
// Check type arguments before relying on the underlying type.
func switchInput(signature *types.Signature) (*types.Var, bool) {
	if signature.Variadic() || signature.TypeParams().Len() != 0 {
		return nil, false
	}
	input := signature.Recv()
	if input == nil {
		if signature.Params().Len() != 1 {
			return nil, false
		}
		input = signature.Params().At(0)
	} else if signature.RecvTypeParams().Len() != 0 || signature.Params().Len() != 0 {
		return nil, false
	}
	if name := input.Name(); name == "" || name == "_" {
		return nil, false
	}
	if named, ok := types.Unalias(input.Type()).(*types.Named); ok && named.TypeArgs().Len() != 0 {
		return nil, false
	}
	return input, isInteger(input.Type()) || underlyingOf(input.Type()) == types.Typ[types.String]
}

// One fallback is required. It can be a default clause or an
// immediate return after the switch, never both.
func (a *analyzer) switchClauses(clauses []ast.Stmt, stringTag bool, kind gobconstant.Kind, fallback ast.Stmt) (ast.Stmt, bool) {
	cases := 0
	for _, stmt := range clauses {
		clause, ok := stmt.(*ast.CaseClause)
		if !ok || len(clause.Body) != 1 {
			return nil, false
		}
		if len(clause.List) == 0 {
			if fallback != nil {
				return nil, false
			}
			fallback = clause.Body[0]
			continue
		}
		if !a.switchReturn(clause.Body[0], kind) {
			return nil, false
		}
		cases++
		for _, expr := range clause.List {
			if stringTag {
				if !a.fixedStringOperand(expr) {
					return nil, false
				}
			} else if !a.switchCase(expr) {
				return nil, false
			}
		}
	}
	return fallback, fallback != nil && cases > 0
}

func (a *analyzer) isTagReturn(statement ast.Stmt, input *types.Var, signature *types.Signature) bool {
	returnStmt, ok := statement.(*ast.ReturnStmt)
	if !ok || len(returnStmt.Results) != 1 {
		return false
	}
	ident, ok := returnStmt.Results[0].(*ast.Ident)
	if !ok {
		return false
	}
	return a.evidence.object(ident) == input &&
		types.Identical(input.Type(), signature.Results().At(0).Type())
}

// Every clause must return a constant directly, with no call or conversion.
func (a *analyzer) switchReturn(statement ast.Stmt, kind gobconstant.Kind) bool {
	if kind == gobconstant.String {
		return isStringLiteralReturn(statement)
	}
	closing, ok := statement.(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return false
	}
	expr := closing.Results[0]
	switch node := expr.(type) {
	case *ast.BasicLit:
		if node.Kind != token.INT && node.Kind != token.CHAR {
			return false
		}
	case *ast.Ident:
		if _, ok := a.evidence.object(node).(*types.Const); !ok {
			return false
		}
	case *ast.UnaryExpr:
		literal, ok := node.X.(*ast.BasicLit)
		if (node.Op != token.ADD && node.Op != token.SUB) || !ok || literal.Kind != token.INT {
			return false
		}
	default:
		return false
	}
	value := a.evidence.types[expr].Value
	return value != nil && value.Kind() == kind
}

// Use the checker's integer value without narrowing a uint64 to int64.
func (a *analyzer) switchCase(expr ast.Expr) bool {
	switch node := expr.(type) {
	case *ast.BasicLit:
		if node.Kind != token.INT && node.Kind != token.CHAR {
			return false
		}
	case *ast.Ident:
		if _, ok := a.evidence.object(node).(*types.Const); !ok {
			return false
		}
	default:
		return false
	}
	value := a.evidence.types[expr].Value
	return value != nil && value.Kind() == gobconstant.Int
}

// isStringLiteralReturn reports whether one statement is a return of a string
// literal and nothing else.
func isStringLiteralReturn(statement ast.Stmt) bool {
	closing, ok := statement.(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return false
	}
	literal, ok := closing.Results[0].(*ast.BasicLit)
	return ok && literal.Kind == token.STRING
}

// switchEvidence names the facts one flat integer switch's bound rests on.
func switchEvidence(input string) []string {
	return []string{
		"the entire body is one switch on the integer input " + input,
		"every clause holds one return of a string literal and performs no other work",
		"the source fixes the number of integer constants to check",
	}
}

// switchReason states why one flat integer switch is constant per invocation.
func switchReason(caller, input string) string {
	return caller + " selects a string literal from a fixed list of integer cases. " +
		"The value of " + input + " cannot increase the work beyond that fixed limit"
}

func switchConstantCost(caller, input string, stringTag, returnsTag bool) classification {
	tag := "integer"
	if stringTag {
		tag = "string"
	}
	evidence := []string{
		"the switch tests the " + tag + " input " + input,
		"the source bounds the number of case tests",
	}
	if returnsTag {
		evidence = append(evidence,
			"the fallback returns the unchanged tag and all other paths return constants")
		if stringTag {
			evidence = append(evidence,
				"returning a string copies only its fixed-size descriptor")
		}
	} else {
		evidence = append(evidence,
			"every path returns a constant without other work")
	}
	if stringTag {
		evidence = append(evidence,
			"a length mismatch ends each test immediately, so fixed case strings bound the byte comparison work")
	}
	reason := caller + " chooses a constant result from a fixed list of " + tag + " cases"
	if returnsTag {
		reason = caller + " returns a constant or the original " + tag + " input"
	}
	return constant(evidence, reason)
}
