package analysis

import (
	"go/ast"
	gobconstant "go/constant"
	"go/token"
	"go/types"
)

// composeSwitch proves the cost of selecting a label for one integer input.
// The fixed list of cases bounds the work, regardless of which label wins.
func (a *analyzer) composeSwitch(declaration *ast.FuncDecl) (classification, bool) {
	// The cheap structural refusals come first, so a declaration that is not this
	// shape never costs a scan of the checker's diagnostics.
	if declaration.Body == nil || len(declaration.Body.List) != 1 {
		return classification{}, false
	}
	switchStmt, ok := declaration.Body.List[0].(*ast.SwitchStmt)
	if !ok || switchStmt.Init != nil {
		return classification{}, false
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
	if results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 ||
		!a.isPredeclared(results.List[0].Type, types.Typ[types.String]) {
		return classification{}, false
	}
	if !a.switchClauses(switchStmt.Body.List) {
		return classification{}, false
	}
	if a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	return constant(switchEvidence(input.Name()), switchReason(declaration.Name.Name, input.Name())), true
}

// switchInput accepts either a value receiver or a single parameter.
// Check type arguments before relying on the underlying integer type.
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
	if name := input.Name(); name == "" || name == "_" || !isInteger(input.Type()) {
		return nil, false
	}
	if named, ok := types.Unalias(input.Type()).(*types.Named); ok && named.TypeArgs().Len() != 0 {
		return nil, false
	}
	return input, true
}

// The declaration's type check rejects duplicate and overflowing cases.
func (a *analyzer) switchClauses(clauses []ast.Stmt) bool {
	defaults, cases := 0, 0
	for _, statement := range clauses {
		clause, ok := statement.(*ast.CaseClause)
		if !ok || len(clause.Body) != 1 || !isStringLiteralReturn(clause.Body[0]) {
			return false
		}
		if len(clause.List) == 0 {
			defaults++
			continue
		}
		cases++
		for _, expr := range clause.List {
			if !a.switchCase(expr) {
				return false
			}
		}
	}
	return defaults == 1 && cases > 0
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
