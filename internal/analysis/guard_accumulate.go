package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// A chain of guards stores into its input, its result or both before one
// final return. The body is then one or more consecutive guards each holding
// nothing but single assignments to those two values, and one explicit return.
//
// The rule reads exactly one shape: a free non-generic non-variadic function
// with one named nonblank fixed-width scalar parameter and one named nonblank
// fixed-width scalar result. Each guard is an if with no initializer and no
// else block whose body is a nonempty list of single assignments — a plain
// store, a right-shift store or an addition store — aimed at one or both of
// those two objects and nothing else. No guard is required to shift, the
// parameter may go untouched, and the return need not read both. No nesting,
// no other statement, no other target and no work the ordinary rules do not
// already charge a constant to is read.
//
// The proof claims no bounds safety for an index the return reads, no value
// for the arithmetic the guards perform, and nothing about storage or the
// caller.
func (a *analyzer) composeGuardAccumulation(declaration *ast.FuncDecl) (classification, bool) {
	if declaration == nil || declaration.Body == nil || declaration.Recv != nil ||
		a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok {
		return classification{}, false
	}
	parameter, result, ok := a.guardAccumulateSignature(declaration, function)
	if !ok {
		return classification{}, false
	}
	list := declaration.Body.List
	if len(list) < 2 {
		return classification{}, false
	}
	closing, ok := list[len(list)-1].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return classification{}, false
	}
	var proof guardProof
	for _, stmt := range list[:len(list)-1] {
		branch, isGuard := stmt.(*ast.IfStmt)
		if !isGuard || branch.Init != nil || branch.Else != nil {
			return classification{}, false
		}
		if !isBooleanType(a.evidence.typeOf(branch.Cond)) || !proof.accept(a.classifyExpr(branch.Cond)) {
			return classification{}, false
		}
		if !a.guardAccumulateArm(&proof, parameter, result, branch.Body) {
			return classification{}, false
		}
	}
	// The return is charged what the ordinary return checks already prove for
	// it, carrying every assumption it leaves.
	if !proof.accept(a.classifyStatement(closing)) {
		return classification{}, false
	}
	// The proof rests on the scalar types the checker recovers, so a name the
	// checker rejected anywhere in the declaration refuses it. Only a shape the
	// rule reads consults the index; every other declaration keeps the proof it
	// already carries.
	if len(a.evidence.brokenTypeNames) != 0 && a.usesBrokenTypeName(declaration) {
		return classification{}, false
	}
	return proof.conclude([]string{
		"the source fixes the number of guards: one or more consecutive ifs with no initializer and no else block",
		"each guard body holds only single assignments to the one parameter or the one result, and performs no " +
			"other work",
		"every condition, every store and the one final return is constant per evaluation",
	}, declaration.Name.Name+
		" tests a source-fixed number of conditions, stores only into its parameter and its result inside its "+
		"guards, and returns once, so the call takes Θ(1)"), true
}

// guardAccumulateSignature reports the one parameter and the one result the
// guards may write. Both must be named, nonblank and of fixed-width scalar
// type on the signature and in the declaration's own field list, and the field
// names must denote those same two objects. An unnamed, blank, generic,
// variadic or non-scalar position reports nothing.
func (a *analyzer) guardAccumulateSignature(declaration *ast.FuncDecl, function *types.Func) (parameter, result *types.Var, ok bool) {
	signature := function.Signature()
	if signature.Variadic() || signature.TypeParams().Len() != 0 ||
		signature.Params().Len() != 1 || signature.Results().Len() != 1 {
		return nil, nil, false
	}
	parameter, result = signature.Params().At(0), signature.Results().At(0)
	if unnamed(parameter.Name()) || unnamed(result.Name()) ||
		!isFixedWidthScalar(parameter.Type()) || !isFixedWidthScalar(result.Type()) {
		return nil, nil, false
	}
	declared := declaration.Type
	if declared.Params == nil || len(declared.Params.List) != 1 || len(declared.Params.List[0].Names) != 1 ||
		declared.Results == nil || len(declared.Results.List) != 1 || len(declared.Results.List[0].Names) != 1 {
		return nil, nil, false
	}
	// The two spellings must agree on one object each, so a name the checker
	// recovered elsewhere is not read as this declaration's storage.
	if a.objectOf(declared.Params.List[0].Names[0]) != parameter ||
		a.objectOf(declared.Results.List[0].Names[0]) != result {
		return nil, nil, false
	}
	return parameter, result, true
}

// unnamed reports whether one declared name is absent or the blank one, either
// of which names no storage the rules read.
func unnamed(name string) bool { return name == "" || name == "_" }

// guardAccumulateArm checks one guard body: a nonempty list of single
// assignments whose one target is the parameter or the result, matched by the
// checker's own object. A short declaration, a compound target, another
// operator, a nested statement and any other work refuse the whole proof.
func (a *analyzer) guardAccumulateArm(proof *guardProof, parameter, result *types.Var, body *ast.BlockStmt) bool {
	if body == nil || len(body.List) == 0 {
		return false
	}
	for _, stmt := range body.List {
		assign, ok := stmt.(*ast.AssignStmt)
		// The allowlist is the three stores the family reads: plain, shift and addition.
		if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 ||
			(assign.Tok != token.ASSIGN && assign.Tok != token.SHR_ASSIGN && assign.Tok != token.ADD_ASSIGN) {
			return false
		}
		target := a.objectOf(assign.Lhs[0])
		if target != parameter && target != result {
			return false
		}
		if !proof.accept(a.classifyStatement(assign)) {
			return false
		}
	}
	return true
}
