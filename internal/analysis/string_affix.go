package analysis

import (
	"fmt"
	"go/ast"
	gobconstant "go/constant"
	"go/token"
	"go/types"
)

// This file models the two fixed string affix operations of one standard
// library package without loading it. No importer is installed, so nothing here
// reads the package's source, its export data, a build list, or a cache. What
// the model holds is an explicit assumption about two standard signatures, and
// every bound it produces carries that assumption. An operation that is not one
// of the two below stays unknown.
//
// The modeled wrappers each return one call of one operation over one
// source-fixed affix:
//
//	import "strings"
//
//	const reserved = "gobigo"
//
//	func IsMarker(body string) bool { return strings.HasPrefix(body, reserved) }
//
// The source fixes the affix, so the standard operation tests a fixed maximum
// number of bytes whatever the input holds. No bound is claimed for an affix
// that is only known at runtime, and no other operation of the package is
// modeled.

// stringAffixPath is the one import path the affix rule models operations of.
const stringAffixPath = "strings"

// affixKind names the affix one modeled operation compares. The switch is
// exhaustive over the two operations, so no table has to be kept in step.
func affixKind(name string) (string, bool) {
	switch name {
	case "HasPrefix":
		return "prefix", true
	case "HasSuffix":
		return "suffix", true
	default:
		return "", false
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
	kind, modeled := affixKind(name)
	if !modeled {
		return classification{}, false
	}
	return a.classifyStringAffixOperation(name, kind, call), true
}

// classifyStringAffixOperation applies the model to one qualified call of a
// modeled affix operation, or refuses it with a specific reason.
//
// The bound is conditional and carries the one assumption the model rests on.
// Nothing here establishes a type for the call, because the checker resolved no
// member of a package it did not load, so the arity and the argument shapes are
// checked here rather than trusted to a missing signature.
func (a *analyzer) classifyStringAffixOperation(name, kind string, call *ast.CallExpr) classification {
	declaration, refused := a.modeledCaller(stringAffixPath, name, types.Typ[types.String],
		types.Typ[types.Bool], call)
	if refused != "" {
		return unknown(refused)
	}
	parameter, affix, refused := a.stringAffixArguments(name, declaration, call)
	if refused != "" {
		return unknown(refused)
	}
	a.modeledOperation = true
	return conditionalConstant(
		stringAffixEvidence(name, declaration.Name.Name, parameter.Name, affix),
		[]string{stringAffixAssumption(name, kind)},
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
func stringAffixEvidence(name, caller, parameter string, affix ast.Expr) []string {
	return []string{
		"the checker bound the qualifier of this selector to the package this file imports as " + stringAffixPath,
		"the selection names " + name + ", one of the two " + stringAffixPath + " affix operations the rules model",
		"the declaration of " + caller + " is one named string parameter and one unnamed bool result whose body is " +
			"this one return",
		"the first argument is the parameter " + parameter + " itself by the checker's own object",
		"the affix is " + describe(affix) + ", fixed by the source, so the operation tests at most its fixed number " +
			"of bytes",
		"the length check rejects shorter inputs before comparing bytes, so the work is bounded by the source and " +
			"never by the length of the input",
	}
}

// stringAffixAssumption states what the model assumes about the one import it
// does not load. It names the path and the operation and the fixed affix the
// source fixes, and it claims no work for an affix that is only known at
// runtime.
func stringAffixAssumption(name, kind string) string {
	return "the import of " + stringAffixPath + " was not loaded, so the model assumes " + stringAffixPath + "." + name +
		" has the standard signature of two string arguments and one bool result and takes Θ(1) for the source-fixed " +
		kind + " under the fixed-affix model"
}
