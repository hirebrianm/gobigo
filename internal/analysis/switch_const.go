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
// Every clause returns a constant here. An integer switch whose result is the
// predeclared string may instead format its one fallback, which switch_format.go
// proves conditionally once the clauses below are verified.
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
