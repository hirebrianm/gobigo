package analysis

import (
	"fmt"
	"go/ast"
	"go/types"
)

// indexScalarLeaves records eligibility by checker object before the
// ordinary traversal so file order cannot affect resolution. The body
// check excludes calls before any expression classification.
func (a *analyzer) indexScalarLeaves(parsed *ast.File) {
	for _, declaration := range parsed.Decls {
		funcDecl, ok := declaration.(*ast.FuncDecl)
		if !ok || funcDecl.Body == nil {
			continue
		}
		function, ok := a.evidence.defs[funcDecl.Name].(*types.Func)
		if !ok {
			continue
		}
		a.scalarLeaves[function] = a.scalarLeaf(function, funcDecl)
	}
}

// scalarLeaf checks the resolved signature, parameter and body together.
func (a *analyzer) scalarLeaf(function *types.Func, declaration *ast.FuncDecl) bool {
	if !scalarResult(function) {
		return false
	}
	parameter := function.Signature().Params()
	if parameter.Len() != 1 {
		return false
	}
	if name := parameter.At(0).Name(); name == "" || name == "_" {
		return false
	}
	if !isFixedWidthScalar(parameter.At(0).Type()) {
		return false
	}
	if a.declarationHasProblems(declaration) {
		return false
	}
	return a.leafBody(declaration)
}

// leafBody checks the straight-line operand rules before asking for a
// time bound. This order prevents following calls, including cycles.
func (a *analyzer) leafBody(declaration *ast.FuncDecl) bool {
	body := declaration.Body
	if len(body.List) != 1 {
		return false
	}
	closing, ok := body.List[0].(*ast.ReturnStmt)
	if !ok {
		return false
	}
	if !a.returnedOperandsComplete(closing, &traversal{declaration: declaration}) {
		return false
	}
	return constantPerExecution(a.classifyStatement(closing))
}

// Direct calls, recursion and storage proofs require a free function.
func scalarResult(function *types.Func) bool {
	signature := function.Signature()
	return scalarSignature(signature) && signature.Recv() == nil
}

// The guard rule shares the result checks and validates receivers separately.
func scalarSignature(signature *types.Signature) bool {
	if signature == nil || signature.Variadic() {
		return false
	}
	if typeParams := signature.TypeParams(); typeParams != nil && typeParams.Len() > 0 {
		return false
	}
	results := signature.Results()
	if results.Len() != 1 {
		return false
	}
	result := results.At(0)
	return result.Name() == "" && isFixedWidthScalar(result.Type())
}

// classifyLeafCall handles calls to functions declared with a body in the
// analyzed scope: this file for Analyze, the selection for AnalyzePackage.
// Only a leaf with an independently proved constant argument earns a bound.
// Other callees in the index get an explicit reason.
func (a *analyzer) classifyLeafCall(ident *ast.Ident, call *ast.CallExpr) (classification, bool) {
	callee, _ := a.evidence.object(ident).(*types.Func)
	leaf, declared := a.scalarLeaves[callee]
	if !declared {
		return classification{}, false
	}
	name := callee.Name()
	if !leaf {
		return unknown(fmt.Sprintf("the call to %s is not a supported operation; %s declares it, but "+
			"its declaration is not a scalar leaf, so no constant cost is established for it", name,
			a.calleeScope())), true
	}
	if call.Ellipsis.IsValid() {
		return unknown(fmt.Sprintf("%s is called with an ellipsis, so the invocation is not the supported "+
			"one-argument form", name)), true
	}
	if len(call.Args) != 1 {
		return unknown(fmt.Sprintf("%s is called with the wrong number of arguments, so the invocation is not "+
			"the supported one-argument form", name)), true
	}
	argument := call.Args[0]
	if !a.resolvedScalar(argument) {
		return unknown(fmt.Sprintf("the argument of the call to %s is not a resolved fixed-width scalar",
			name)), true
	}
	if discovered := a.nodes[call]; discovered != nil && a.unsound(discovered) {
		return unknown("the call is inside a subtree the type checker reported a problem for, so its cost " +
			"is not classified"), true
	}
	child := a.classifyExpr(argument)
	if !constantPerExecution(child) {
		return unsupported(fmt.Sprintf("the call to %s cannot be classified because its argument must have "+
			"established constant time", name), leafArgumentCause(child)), true
	}
	return promote(a.leafCallEvidence(name, argument), leafCallReason(name), child), true
}

// calleeScope words a statement about where a callee's declaration is. An
// isolated analysis has only the file it was given, and a selection says
// neither "this file" nor a path for a sibling.
func (a *analyzer) calleeScope() string {
	if a.packageMode {
		return "the package"
	}
	return "this file"
}

// leafArgumentCause names why one argument cannot carry the call. An argument the
// rules support but cannot bound as an established unconditional constant, a
// conditional read for instance, names no failed part, so the fallback says what the
// argument has to be instead.
func leafArgumentCause(child classification) string {
	var failed causeSet
	failed.add(child)
	if cause := failed.text(); cause != "" {
		return cause
	}
	return "the argument is not an established unconditional constant-time operation"
}

// Identify the resolved callee and the scope used to check its definition.
func (a *analyzer) leafCallEvidence(name string, argument ast.Expr) []string {
	resolved := "a function object the package declares as "
	if !a.packageMode {
		resolved = "the function object this file declares as "
	}
	return []string{
		"the checker resolved the callee to " + resolved + name,
		"that declaration is a scalar leaf, one named scalar parameter, one unnamed scalar result, and a body " +
			"of one return with no call, index, dereference, division, shift or external read",
		"the argument " + describe(argument) + " is an established unconditional Θ(1) operation with real " +
			"evidence, so evaluating it adds a constant",
	}
}

// leafCallReason states the cost one supported scalar-leaf call carries and what it
// rests on.
func leafCallReason(name string) string {
	return "call of the scalar leaf " + name + ", whose own inclusive cost is Θ(1) per invocation"
}
