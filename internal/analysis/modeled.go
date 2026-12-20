package analysis

import (
	"fmt"
	"go/ast"
	"go/types"
	"strconv"
)

// This file dispatches package-qualified calls of the modeled packages to
// their models, and models the two fixed-width operations of one standard
// library package without loading it. No importer is installed, so nothing
// here reads a package's source, its export data, a build list, or a cache.
// What a model holds is an explicit assumption about standard signatures, and
// every bound it produces carries that assumption. An operation that is not
// modeled stays unknown.

// modeledPath is the one import path this file models operations of.
const modeledPath = "math/bits"

// modeledResult returns the predeclared type one modeled operation's standard
// signature returns, and whether the name is modeled at all. The switch is
// exhaustive over the two operations, so no table has to be kept in step.
func modeledResult(name string) (*types.Basic, bool) {
	switch name {
	case "OnesCount64":
		return types.Typ[types.Int], true
	case "Reverse64":
		return types.Typ[types.Uint64], true
	default:
		return nil, false
	}
}

// modeledOperand is the predeclared type both modeled operations read.
var modeledOperand = types.Typ[types.Uint64]

// modelsMathBitsImport reports whether the file declares exactly one import and
// that import is the package the rules model, in a form that binds a qualifier.
//
// Exactly one import is required so a qualifier has one binding to resolve
// against. A blank import declares no qualifier and a dot import puts the
// members in the file's own scope, so neither is the package-qualified call this
// model covers.
func modelsMathBitsImport(parsed *ast.File) bool {
	if len(parsed.Imports) != 1 {
		return false
	}
	spec := parsed.Imports[0]
	if spec.Name != nil && (spec.Name.Name == "_" || spec.Name.Name == ".") {
		return false
	}
	path, err := strconv.Unquote(spec.Path.Value)
	return err == nil && path == modeledPath
}

// classifyModeledCall classifies a package-qualified call of one modeled
// operation.
//
// A false second result leaves the call to the ordinary rules, so an operation
// of a modeled package the rules do not model keeps its generic
// unresolved-selector result. The qualifier's binding picks the model: the
// fixed-width operations of one package and the fixed affix operations of
// another, each behind its own import gate and its own texts.
func (a *analyzer) classifyModeledCall(call *ast.CallExpr) (classification, bool) {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return classification{}, false
	}
	// The qualifier must be one plain name, which rules out a chained selector.
	// The binding is the checker's own *types.PkgName and never that name's
	// spelling, so an alias is accepted and a local declaration of the same name
	// is not the package.
	qualifier, ok := selector.X.(*ast.Ident)
	if !ok {
		return classification{}, false
	}
	binding, ok := a.evidence.object(qualifier).(*types.PkgName)
	if !ok || binding.Imported() == nil {
		return classification{}, false
	}
	switch binding.Imported().Path() {
	case modeledPath:
		// With one import of the modeled path, the binding above is the one this
		// file's import specification declares.
		if !a.modelsMathBits {
			return classification{}, false
		}
		name := selector.Sel.Name
		result, modeled := modeledResult(name)
		if !modeled {
			return classification{}, false
		}
		return a.classifyModeledOperation(name, result, call), true
	case stringAffixPath:
		return a.classifyStringAffixCall(selector, call)
	default:
		return classification{}, false
	}
}

// classifyModeledOperation applies the model to one qualified call of a modeled
// operation, or refuses it with a specific reason.
//
// The bound is conditional and carries the one assumption the model rests on.
// Nothing here establishes a type for the call, because the checker resolved no
// member of a package it did not load.
func (a *analyzer) classifyModeledOperation(name string, result *types.Basic, call *ast.CallExpr) classification {
	declaration, refused := a.modeledCaller(modeledPath, name, modeledOperand, result, call)
	if refused != "" {
		return unknown(refused)
	}
	argument, refused := a.modeledArgument(name, declaration, call)
	if refused != "" {
		return unknown(refused)
	}
	a.modeledOperation = true
	return conditionalConstant(
		modeledEvidence(name, result, declaration.Name.Name, argument),
		[]string{modeledAssumption(name, result)},
		fmt.Sprintf("call of the modeled %s.%s operation on a fixed-width operand", modeledPath, name),
	)
}

// modeledCaller returns the declaration a modeled call earns a bound in, or the
// reason it earns none.
//
// The declaration is the innermost function the analysis's own record names, so
// a call inside a function literal is not judged against its enclosing
// declaration. Every part of the wrapper is checked, because a missing import
// hides a type error and a declaration spelling the wrong type produces no
// diagnostic at all.
func (a *analyzer) modeledCaller(path, name string, operand, result *types.Basic, call *ast.CallExpr) (*ast.FuncDecl, string) {
	discovered := a.nodes[call]
	if discovered == nil || discovered.Func == nil {
		return nil, "the modeled call is not inside a declaration this analysis holds a record for"
	}
	declaration, ok := discovered.Func.Node.(*ast.FuncDecl)
	if !ok {
		return nil, "the modeled call is inside a function literal, so no caller signature was checked"
	}
	caller := declaration.Name.Name
	if caller == "_" {
		return nil, "the declaration is named _, so it has no callable binding for the model to check"
	}
	if !a.modeledSignature(declaration, operand, result) {
		return nil, fmt.Sprintf("the declaration of %s is not the modeled signature of %s.%s, one named %s "+
			"parameter and one unnamed %s result", caller, path, name, operand.Name(), result.Name())
	}
	if !a.modeledBody(declaration, call) {
		return nil, fmt.Sprintf("the body of %s is not the one direct return of this call", caller)
	}
	if a.declarationHasProblems(declaration) {
		return nil, fmt.Sprintf("the type checker reported a problem in the declaration of %s", caller)
	}
	return declaration, ""
}

// modeledSignature checks the declaration's own signature against one modeled
// operation's standard one, which the operand and result types state.
//
// The declaration must be a receiverless non-generic function with exactly one
// named nonblank parameter of the operand type and exactly one unnamed result
// of the result type. A receiver, a type parameter, a second parameter, a blank
// or unnamed parameter, and any named result are all outside the model.
func (a *analyzer) modeledSignature(declaration *ast.FuncDecl, operand, result *types.Basic) bool {
	signature := declaration.Type
	if signature == nil || declaration.Recv != nil {
		return false
	}
	if typeParams := signature.TypeParams; typeParams != nil && len(typeParams.List) > 0 {
		return false
	}
	parameters := signature.Params
	if parameters == nil || len(parameters.List) != 1 {
		return false
	}
	parameter := parameters.List[0]
	if len(parameter.Names) != 1 || parameter.Names[0].Name == "" || parameter.Names[0].Name == "_" {
		return false
	}
	if !a.isPredeclared(parameter.Type, operand) {
		return false
	}
	results := signature.Results
	if results == nil || len(results.List) != 1 {
		return false
	}
	closing := results.List[0]
	if len(closing.Names) != 0 {
		return false
	}
	return a.isPredeclared(closing.Type, result)
}

// modeledBody checks that the declaration performs nothing but this one call.
//
// One return statement holding exactly one result expression, and that
// expression is this call. Comparing the nodes rules out a chain in both
// directions.
func (a *analyzer) modeledBody(declaration *ast.FuncDecl, call *ast.CallExpr) bool {
	body := declaration.Body
	if body == nil || len(body.List) != 1 {
		return false
	}
	closing, ok := body.List[0].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return false
	}
	return closing.Results[0] == call
}

// modeledArgument checks that the call passes the declaration's own parameter
// and that reading it is an established constant.
//
// The parameter is matched by the checker's object and not by spelling, so a
// variable of the same name in an inner scope is refused.
func (a *analyzer) modeledArgument(name string, declaration *ast.FuncDecl, call *ast.CallExpr) (ast.Expr, string) {
	if call.Ellipsis.IsValid() {
		return nil, fmt.Sprintf("%s.%s is called with an ellipsis, so the invocation is not the one-argument form",
			modeledPath, name)
	}
	if len(call.Args) != 1 {
		return nil, fmt.Sprintf("%s.%s is called with the wrong number of arguments, so the invocation is not "+
			"the one-argument form", modeledPath, name)
	}
	argument := call.Args[0]
	ident, ok := argument.(*ast.Ident)
	if !ok {
		return nil, fmt.Sprintf("the argument of the call to %s.%s is not a plain variable reference, so the "+
			"model admits no conversion, index, selector or nested call there", modeledPath, name)
	}
	parameter := declaration.Type.Params.List[0].Names[0]
	resolved := a.evidence.object(ident)
	if resolved == nil || resolved != a.evidence.object(parameter) {
		return nil, fmt.Sprintf("the argument of the call to %s.%s is not the parameter %s of the enclosing "+
			"declaration by the checker's own object, so no operand was established", modeledPath, name,
			parameter.Name)
	}
	if !constantPerExecution(a.classifyExpr(argument)) {
		return nil, fmt.Sprintf("the argument of the call to %s.%s is not an established unconditional Θ(1) "+
			"scalar read, so the model does not apply", modeledPath, name)
	}
	return argument, ""
}

// isPredeclared reports whether a type expression spells one predeclared type
// and the checker resolved that spelling to the universe object of that name.
//
// Both halves matter. The spelling test excludes a composite, a qualified name,
// and an alias, because an alias is spelled as its own name. The identity test
// compares the checker's object against types.Universe rather than comparing two
// types, so a declaration that shadows the name is refused as not the predeclared
// object at all.
func (a *analyzer) isPredeclared(expr ast.Expr, want *types.Basic) bool {
	ident, ok := expr.(*ast.Ident)
	if !ok || ident.Name != want.Name() {
		return false
	}
	predeclared := types.Universe.Lookup(want.Name())
	return predeclared != nil && a.evidence.object(ident) == predeclared
}

// modeledEvidence names the facts one modeled call rests on, one clause per
// fact. It claims no type for the call the checker did not resolve.
func modeledEvidence(name string, result *types.Basic, caller string, argument ast.Expr) []string {
	return []string{
		"the checker bound the qualifier of this selector to the package this file imports as " + modeledPath,
		"the selection names " + name + ", one of the two " + modeledPath + " operations the rules model",
		"the declaration of " + caller + " is one named " + modeledOperand.Name() + " parameter and one unnamed " +
			result.Name() + " result whose body is this one return",
		"the argument " + describe(argument) + " is the parameter itself by the checker's own object, and reading " +
			"it is an established unconditional Θ(1) operation",
	}
}

// modeledAssumption states what the model assumes about the one import it does
// not load. It names the path and the operation, and it claims no work per
// operand value, no cycle count and nothing a compiler promises.
func modeledAssumption(name string, result *types.Basic) string {
	return "the import of " + modeledPath + " was not loaded, so the model assumes " + modeledPath + "." + name +
		" has the standard signature of one " + modeledOperand.Name() + " argument and one " + result.Name() +
		" result and takes Θ(1) under the fixed-width model"
}
