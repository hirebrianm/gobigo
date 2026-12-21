package analysis

import (
	"fmt"
	"go/ast"
	gobconstant "go/constant"
	"go/token"
	"go/types"
)

// This file models the four fixed string affix operations of one standard
// library package without loading it. No importer is installed, so nothing here
// reads the package's source, its export data, a build list, or a cache. What
// the model holds is an explicit assumption about the standard signatures, and
// every bound it produces carries that assumption. An operation that is not one
// of the four below stays unknown.
//
// The modeled wrappers each return one call of one operation over one
// source-fixed affix. The two tests return one bool:
//
//	import "strings"
//
//	const reserved = "gobigo"
//
//	func IsMarker(body string) bool { return strings.HasPrefix(body, reserved) }
//
// The two trims return the string the source-fixed affix leaves behind:
//
//	const prefix = "urn:"
//
//	func Remove(s string) string { return strings.TrimPrefix(s, prefix) }
//
// One return may also combine the two tests into a single boolean expression
// tree joined by && and ||, possibly wrapped in parentheses. The source fixes
// the whole tree, so the declaration and the return take the conditional Θ(1)
// together, and the leaves keep no claim of their own.
//
// The source fixes the affix, so the standard operation tests a fixed maximum
// number of bytes whatever the input holds, and a trim reads the rest of the
// input as a constant-time substring descriptor under the model. No bound is
// claimed for an affix that is only known at runtime, no allocation or other
// runtime promise is made, and no other operation of the package is modeled.

// stringAffixPath is the one import path the affix rule models operations of.
const stringAffixPath = "strings"

// affixKind names the affix one modeled operation compares and the result type
// its standard signature returns. The switch is exhaustive over the four
// operations, so no table has to be kept in step.
func affixKind(name string) (string, *types.Basic, bool) {
	switch name {
	case "HasPrefix":
		return "prefix", types.Typ[types.Bool], true
	case "HasSuffix":
		return "suffix", types.Typ[types.Bool], true
	case "TrimPrefix":
		return "prefix", types.Typ[types.String], true
	case "TrimSuffix":
		return "suffix", types.Typ[types.String], true
	default:
		return "", nil, false
	}
}

// classifyStringAffixCall classifies a package-qualified call of one modeled
// affix operation, behind the file's own unambiguous import of the package.
//
// A false second result leaves the call to the ordinary rules, so another
// operation of the package keeps its generic unresolved-selector result.
func (a *analyzer) classifyStringAffixCall(selector *ast.SelectorExpr, call *ast.CallExpr) (classification, bool) {
	if !a.bindsStringsImport {
		return classification{}, false
	}
	name := selector.Sel.Name
	kind, result, modeled := affixKind(name)
	if !modeled {
		return classification{}, false
	}
	return a.classifyStringAffixOperation(name, kind, result, call), true
}

// classifyStringAffixOperation applies the model to one qualified call of a
// modeled affix operation, or refuses it with a specific reason.
//
// The bound is conditional and carries the one assumption the model rests on.
// Nothing here establishes a type for the call, because the checker resolved no
// member of a package it did not load, so the arity and the argument shapes are
// checked here rather than trusted to a missing signature.
func (a *analyzer) classifyStringAffixOperation(name, kind string, result *types.Basic, call *ast.CallExpr) classification {
	declaration, refused := a.modeledCaller(stringAffixPath, name, types.Typ[types.String], result, call)
	if refused != "" {
		return unknown(refused)
	}
	parameter, affix, refused := a.stringAffixArguments(name, declaration, call)
	if refused != "" {
		return unknown(refused)
	}
	a.modeledOperation = true
	return conditionalConstant(
		stringAffixEvidence(name, declaration.Name.Name, parameter.Name, affix, result),
		[]string{stringAffixAssumption(name, kind, result)},
		fmt.Sprintf("call of the modeled %s.%s operation on a source-fixed %s", stringAffixPath, name, kind),
	)
}

// stringAffixArguments checks that the call passes the declaration's own
// parameter and one source-fixed affix, and returns both.
//
// The parameter is matched by the checker's object and not by spelling, so a
// variable of the same name in an inner scope is refused. The affix must be a
// string literal or an identifier the checker bound to a string constant whose
// value is a string and whose type is the untyped string or the predeclared
// string itself; an alias of the string is that same type, but a defined string
// type is not, because the unloaded package hides the signature that would
// refuse one. Variables, imported selectors, computations and calls are all
// refused.
func (a *analyzer) stringAffixArguments(name string, declaration *ast.FuncDecl, call *ast.CallExpr) (*ast.Ident, ast.Expr, string) {
	if call.Ellipsis.IsValid() {
		return nil, nil, fmt.Sprintf("%s.%s is called with an ellipsis, so the invocation is not the "+
			"two-argument form", stringAffixPath, name)
	}
	if len(call.Args) != 2 {
		return nil, nil, fmt.Sprintf("%s.%s is called with the wrong number of arguments, so the invocation is not "+
			"the two-argument form", stringAffixPath, name)
	}
	ident, ok := call.Args[0].(*ast.Ident)
	if !ok {
		return nil, nil, fmt.Sprintf("the first argument of the call to %s.%s is not a plain variable reference, so the "+
			"model admits no conversion, index, selector or nested call there", stringAffixPath, name)
	}
	parameter := declaration.Type.Params.List[0].Names[0]
	resolved := a.evidence.object(ident)
	if resolved == nil || resolved != a.evidence.object(parameter) {
		return nil, nil, fmt.Sprintf("the first argument of the call to %s.%s is not the parameter %s of the enclosing "+
			"declaration by the checker's own object, so no operand was established", stringAffixPath, name,
			parameter.Name)
	}
	affix := call.Args[1]
	if !a.stringAffixOperand(affix) {
		return nil, nil, fmt.Sprintf("the second argument of the call to %s.%s is not a string literal or a checked "+
			"string constant of the untyped string or string type, so the affix is not fixed by the source",
			stringAffixPath, name)
	}
	return parameter, affix, ""
}

// stringAffixOperand reports whether the affix argument is a source-fixed
// string constant: a string literal, or an identifier the checker bound to a
// constant whose value is a string and whose type is the untyped string or the
// predeclared string, an alias of which is still that same type.
//
// The constant's own type answers the test, not the argument's recorded type:
// the unloaded package hides the call that would otherwise check one, and the
// constant object and its type are settled by the declaration itself. A
// defined string type is not the predeclared string, so it is refused. A
// malformed declaration can still recover a constant with a string type, but
// its value is not a string, so the value test refuses it as well.
func (a *analyzer) stringAffixOperand(affix ast.Expr) bool {
	switch node := affix.(type) {
	case *ast.BasicLit:
		return node.Kind == token.STRING
	case *ast.Ident:
		object, ok := a.evidence.object(node).(*types.Const)
		if !ok {
			return false
		}
		if object.Val() == nil || object.Val().Kind() != gobconstant.String {
			return false
		}
		kind := types.Unalias(object.Type())
		return kind == types.Typ[types.UntypedString] || kind == types.Typ[types.String]
	default:
		return false
	}
}

// stringAffixEvidence names the facts one modeled affix call rests on, one
// clause per fact. It claims no type for the call the checker did not resolve.
func stringAffixEvidence(name, caller, parameter string, affix ast.Expr, result *types.Basic) []string {
	clauses := []string{
		"the checker bound the qualifier of this selector to the package this file imports as " + stringAffixPath,
		"the selection names " + name + ", one of the " + stringAffixPath + " affix operations the rules model",
		"the declaration of " + caller + " is one named string parameter and one unnamed " + result.Name() +
			" result whose body is this one return",
		"the first argument is the parameter " + parameter + " itself by the checker's own object",
		"the affix is " + describe(affix) + ", fixed by the source, so the operation tests at most its fixed number " +
			"of bytes",
	}
	if result == types.Typ[types.Bool] {
		return append(clauses, "the length check rejects shorter inputs before comparing bytes, so the work is bounded by the source and "+
			"never by the length of the input")
	}
	return append(clauses, "the comparison is bounded by the source-fixed affix, and the result is one substring "+
		"descriptor of the input that the model forms in constant time, so the work is bounded by the source and "+
		"never by the length of the input")
}

// stringAffixAssumption states what the model assumes about the one import it
// does not load. It names the path and the operation and the fixed affix the
// source fixes, and it claims no work for an affix that is only known at
// runtime.
func stringAffixAssumption(name, kind string, result *types.Basic) string {
	if result == types.Typ[types.Bool] {
		return "the import of " + stringAffixPath + " was not loaded, so the model assumes " + stringAffixPath + "." + name +
			" has the standard signature of two string arguments and one bool result and takes Θ(1) for the source-fixed " +
			kind + " under the fixed-affix model"
	}
	return "the import of " + stringAffixPath + " was not loaded, so the model assumes " + stringAffixPath + "." + name +
		" has the standard signature of two string arguments and one string result and takes Θ(1) for the source-fixed " +
		kind + " under the fixed-byte comparison and constant-time substring descriptor model"
}

// composeStringTrim handles a direct return of strings.TrimPrefix or
// strings.TrimSuffix with a fixed affix.
//
//	func Remove(s string) string { return strings.TrimPrefix(s, prefix) }
//	func Clean(s string) string { return strings.TrimSuffix(s, ".") }
//
// The generic return rule only handles scalar results. For strings, reuse
// the modeled call's import, signature and argument checks and pass its
// assumptions to both the return statement and the declaration.
func (a *analyzer) composeStringTrim(declaration *ast.FuncDecl) (classification, bool) {
	if declaration == nil || declaration.Body == nil || len(declaration.Body.List) != 1 {
		return classification{}, false
	}
	closing, ok := declaration.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return classification{}, false
	}
	call, ok := closing.Results[0].(*ast.CallExpr)
	if !ok {
		return classification{}, false
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return classification{}, false
	}
	name := selector.Sel.Name
	_, result, modeled := affixKind(name)
	if !modeled || result != types.Typ[types.String] {
		return classification{}, false
	}
	class, ok := a.classifyModeledCall(call)
	if !ok || !constantCost(class.bound) {
		return classification{}, false
	}
	// Each target gets its own classification, so no evidence slice or reason is
	// shared between the declaration and the return. The walk visits the return
	// and the call after the declaration, so both memos are written here.
	a.expressions[call] = class
	a.statements[closing] = promote(
		stringTrimEvidence(name, declaration.Name.Name),
		"the return hands back the trimmed string one modeled "+stringAffixPath+"."+name+
			" call produces over the source-fixed affix",
		class)
	return promote(
		stringTrimEvidence(name, declaration.Name.Name),
		"the declaration returns one modeled "+stringAffixPath+"."+name+
			" call over a source-fixed affix, so each invocation takes Θ(1) under the fixed-byte comparison and "+
			"constant-time substring descriptor model",
		class), true
}

// The two enclosing targets each receive a fresh evidence slice.
func stringTrimEvidence(name, caller string) []string {
	return []string{
		"the entire body is this one direct return and performs no other work",
		"the declaration of " + caller + " is one named string parameter and one unnamed string result",
		"the returned call is the modeled " + stringAffixPath + "." + name +
			" operation over the declaration's own parameter and a source-fixed affix",
		"the operation compares at most the affix's fixed number of bytes and forms its result as a constant-time " +
			"substring descriptor of the input",
	}
}

// composeStringAffixLogic handles a direct return of a boolean expression tree
// whose leaves are strings.HasPrefix or strings.HasSuffix tests over a
// source-fixed affix, joined by && and || and possibly wrapped in parentheses.
//
//	func isExcludedName(name string) bool {
//	    return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
//	}
//
// The source fixes the whole tree, so one or more tests run bounded by the
// source, and && and || short-circuit, so a later test can be skipped. The
// declaration and the return each take the conditional Θ(1). The leaf calls and
// the operators stay unknown as in normalization, with no extra claims.
func (a *analyzer) composeStringAffixLogic(declaration *ast.FuncDecl) (classification, bool) {
	if declaration == nil || declaration.Body == nil || len(declaration.Body.List) != 1 ||
		declaration.Name.Name == "_" || a.declarationHasProblems(declaration) || !a.bindsStringsImport {
		return classification{}, false
	}
	closing, ok := declaration.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return classification{}, false
	}
	// The signature is the modeled one for the two tests: one named nonblank
	// string parameter and one unnamed bool result, with no receiver, no type
	// parameter and no variadic field.
	if !a.modeledSignature(declaration, types.Typ[types.String], types.Typ[types.Bool]) {
		return classification{}, false
	}
	// The root must be one && or || join, so a single test stays with the
	// single-call rule and nothing else changes.
	root, ok := ast.Unparen(closing.Results[0]).(*ast.BinaryExpr)
	if !ok || (root.Op != token.LAND && root.Op != token.LOR) {
		return classification{}, false
	}
	var operations []string
	if !a.affixLogicOperand(root, declaration, &operations) {
		return classification{}, false
	}
	parameter := declaration.Type.Params.List[0].Names[0].Name
	caller := declaration.Name.Name
	a.modeledOperation = true
	// Each target gets its own classification, evidence and assumption list, so
	// nothing is shared between the declaration and the return. The walk visits
	// the return after the declaration, so its memo is written here.
	a.statements[closing] = conditionalConstant(
		affixLogicReturnEvidence(parameter),
		affixLogicAssumptions(operations),
		"the return hands back the bool one source-fixed tree of modeled "+stringAffixPath+" affix tests computes, "+
			"and short-circuit evaluation can skip later tests, so evaluating the return takes Θ(1)")
	return conditionalConstant(
		affixLogicDeclarationEvidence(caller, parameter),
		affixLogicAssumptions(operations),
		"the declaration returns one source-fixed tree of modeled "+stringAffixPath+" affix tests joined only by "+
			"&& and ||, so each invocation takes Θ(1) under the fixed-affix model"), true
}

// affixLogicOperand checks one operand of the tree: either a paren-stripped
// sub-tree joined by && or ||, or one modeled bool test behind the package's
// own qualifier over the declaration's own parameter and a source-fixed affix.
// The distinct operations the operands hold are collected in first-appearance
// order, so the assumptions stay deterministic.
func (a *analyzer) affixLogicOperand(expr ast.Expr, declaration *ast.FuncDecl, operations *[]string) bool {
	switch node := ast.Unparen(expr).(type) {
	case *ast.BinaryExpr:
		if node.Op != token.LAND && node.Op != token.LOR {
			return false
		}
		return a.affixLogicOperand(node.X, declaration, operations) &&
			a.affixLogicOperand(node.Y, declaration, operations)
	case *ast.CallExpr:
		selector, ok := node.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		name := selector.Sel.Name
		_, result, modeled := affixKind(name)
		if !modeled || result != types.Typ[types.Bool] {
			return false
		}
		if !a.normalizeStringsQualifier(selector) {
			return false
		}
		if _, _, refused := a.stringAffixArguments(name, declaration, node); refused != "" {
			return false
		}
		for _, seen := range *operations {
			if seen == name {
				return true
			}
		}
		*operations = append(*operations, name)
		return true
	default:
		return false
	}
}

// affixLogicAssumptions states one precondition per distinct operation the tree
// holds, in first-appearance order, as a fresh slice, so the declaration and
// the return never share one.
func affixLogicAssumptions(operations []string) []string {
	assumptions := make([]string, 0, len(operations))
	for _, name := range operations {
		kind, _, _ := affixKind(name)
		assumptions = append(assumptions, stringAffixAssumption(name, kind, types.Typ[types.Bool]))
	}
	return assumptions
}

// affixLogicDeclarationEvidence names what the declaration's bound rests on.
// It builds a fresh slice per call, so the declaration and the return never
// share one.
func affixLogicDeclarationEvidence(caller, parameter string) []string {
	return []string{
		"the entire body is this one direct return and performs no other work",
		"the declaration of " + caller + " is one named string parameter and one unnamed bool result",
		"the returned expression is a tree of modeled " + stringAffixPath + ".HasPrefix and .HasSuffix tests joined " +
			"only by && and ||, possibly wrapped in parentheses",
		"every leaf of the tree is one modeled test over the parameter " + parameter +
			" itself by the checker's own object and a source-fixed affix",
		"&& and || short-circuit, so a later test can be skipped once an operand decides the result",
		"the source fixes the whole tree, so one or more tests run bounded by the source and never by the " +
			"length of the input",
	}
}

// affixLogicReturnEvidence names what the return's bound rests on. It builds a
// fresh slice per call.
func affixLogicReturnEvidence(parameter string) []string {
	return []string{
		"the return hands back the bool one source-fixed tree of modeled " + stringAffixPath +
			" affix tests computes",
		"every leaf of the tree is one modeled test over the parameter " + parameter +
			" itself by the checker's own object, and each test compares at most its affix's fixed number of bytes",
		"&& and || short-circuit, so evaluating the tree takes Θ(1) under the fixed-affix model",
	}
}
