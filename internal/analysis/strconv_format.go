package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// strconvPath is the one import path the scalar formatting wrappers model. A
// qualifier bound to any other path stays outside the rule, including the
// internal path another package spells with the same qualifier.
const strconvPath = "strconv"

// strconvSignatureAssumption returns what the model assumes about the one member
// it does not load: the standard signature of that member and its fixed cost per
// call. The base clause appears only for the two members whose standard
// signature takes one.
func strconvSignatureAssumption(form strconvForm) string {
	arguments := "one " + form.value.Name() + " argument"
	if form.base {
		arguments += " and one int base argument"
	}
	return "the import of " + strconvPath + " was not loaded, so the model assumes the standard " +
		strconvPath + "." + form.member + " signature of " + arguments + " and one predeclared string " +
		"result, and fixed Θ(1) work per call over the text one value of that type holds"
}

// strconvMaterializeAssumption states the precondition of the bound: the call
// must run to completion and materialize its result. No check in one file
// establishes that for every input.
const strconvMaterializeAssumption = "the call completes successfully and materializes its result, " +
	"so the bound covers a successful materialization and no failure path"

// strconvReceiverAssumption states the precondition the method form adds over the
// free function: the argument reads through the receiver, so the receiver must
// not be nil. No check in one file establishes that for every caller.
const strconvReceiverAssumption = "the receiver is not nil, so reading through it completes; no check in " +
	"one file establishes that for every caller"

// strconvForm is the modeled shape of one standard scalar formatting member: its
// spelling, the exact predeclared type of its value parameter, whether its
// standard signature also takes a base, and the text claim one value of that
// type carries.
type strconvForm struct {
	member string
	value  *types.Basic
	// base reports that the standard signature takes a second base argument,
	// which the model requires to be the plain decimal literal 10.
	base bool
	// digits states the text one value of the member's own type holds, which is
	// what bounds the work the call does however the value reads.
	digits string
}

// strconvFormOf returns the modeled form of one member name and refuses every
// other member of the package, so the model admits these four spellings and
// nothing else.
func strconvFormOf(member string) (strconvForm, bool) {
	switch member {
	case "FormatInt":
		return strconvForm{"FormatInt", types.Typ[types.Int64], true,
			"an int64 holds at most 20 characters, its sign included, even at its most negative value"}, true
	case "FormatUint":
		return strconvForm{"FormatUint", types.Typ[types.Uint64], true,
			"a uint64 holds at most 20 characters"}, true
	case "Itoa":
		return strconvForm{"Itoa", types.Typ[types.Int], false,
			"the predeclared int has one fixed width, so its text holds at most that width's characters " +
				"and a sign"}, true
	case "FormatBool":
		return strconvForm{"FormatBool", types.Typ[types.Bool], false,
			"a bool formats to one of the two fixed literals true and false"}, true
	default:
		return strconvForm{}, false
	}
}

// strconvAssumptions returns the preconditions of one bound as a fresh slice, so
// the declaration, its return and the call never share one. The method form adds
// the non-nil receiver. A bound states the shadow of every predeclared name the
// source spells: the string result always, and the value type through the
// free-function parameter or the method's conversion to it.
func strconvAssumptions(form strconvForm, method bool) []string {
	assumptions := []string{strconvSignatureAssumption(form), strconvMaterializeAssumption}
	if method {
		assumptions = append(assumptions, strconvReceiverAssumption)
	}
	assumptions = append(assumptions, conversionTypeShadowAssumption(form.value.Name()))
	return append(assumptions, stringConversionShadow)
}

// composeStrconvFormat proves the conditional Θ(1) bound of one of two standard
// wrapper shapes over the four scalar formatting members of strconv:
//
//	func formatInt(i int64) string    { return strconv.FormatInt(i, 10) }
//	func itoa(i int) string           { return strconv.Itoa(i) }
//	func (i *int8Value) String() string { return strconv.FormatInt(int64(*i), 10) }
//	func (b *boolValue) String() string { return strconv.FormatBool(bool(*b)) }
//
// The free-function form takes one non-generic named function over one named
// nonblank parameter the checker resolved to the member's own exact predeclared
// type, and hands that parameter itself to the call. The method form takes one
// non-generic named method with no parameters over one named nonblank pointer
// receiver to a locally defined non-generic fixed-width integer or bool, and
// passes the dereferenced receiver behind one explicit conversion to that exact
// predeclared type. A defined type is not assignable to a distinct predeclared
// numeric or bool target here, so that conversion is what makes the method's call
// well formed.
//
// Both forms state one unnamed predeclared string result and a body of exactly
// one return of one direct call, with no ellipsis. The call reads the qualifier
// through the checker's own package binding behind one unambiguous import of
// this file, so an alias is accepted and a qualifier bound to another path is
// not. Only the two members whose standard signature takes a base must be handed
// the plain decimal literal 10, which is the one radix the model admits.
//
// The bound is Θ(1) because the source names the width of the value: a
// fixed-width integer holds at most that width's decimal digits and a sign, even
// at its most negative value, and a bool holds one of two fixed literals. The
// model charges bounded work per character of that text and one fixed setup, and
// it claims no loop in the caller, no allocation, no space, no caller propagation
// and no safety property.
//
// The declaration, the sole return and the call each get their own
// classification, so no evidence slice, assumption slice or reason is shared
// between them, and the modeled operation is recorded only once one of them is
// proved. Methods over an alias, a float, a complex or a non-scalar type, a
// generic declaration, a named or multiple result, a shadowed or foreign
// operand, a computed base and a receiver or declaration a checker diagnostic
// reaches stay outside the rule.
func (a *analyzer) composeStrconvFormat(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil || len(declaration.Body.List) != 1 || declaration.Name.Name == "_" {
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
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return classification{}, false
	}
	form, modeled := strconvFormOf(selector.Sel.Name)
	if !modeled || !a.strconvCall(selector, call, form) {
		return classification{}, false
	}
	results := declaration.Type.Results
	if results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 ||
		!a.isPredeclared(results.List[0].Type, types.Typ[types.String]) {
		return classification{}, false
	}
	// The receiver decides the form, and nothing is classified until one of them
	// is settled, so no shape is half-proved.
	if declaration.Recv != nil {
		return a.classifyStrconvMethod(declaration, function, form, closing, call)
	}
	return a.classifyStrconvFunction(declaration, function, form, closing, call)
}

// strconvCall checks the call's own shape: no ellipsis, a qualifier this file
// binds unambiguously to strconv through the checker's own package binding, the
// argument count the member's standard signature takes and, for the two binary
// members, the plain decimal literal 10 as the base. The value argument is left
// to the form, which matches it by the checker's object.
func (a *analyzer) strconvCall(selector *ast.SelectorExpr, call *ast.CallExpr, form strconvForm) bool {
	if call.Ellipsis.IsValid() || !a.bindsUnambiguousImport(strconvPath) {
		return false
	}
	qualifier, ok := selector.X.(*ast.Ident)
	if !ok {
		return false
	}
	binding, ok := a.evidence.object(qualifier).(*types.PkgName)
	if !ok || binding.Imported() == nil || binding.Imported().Path() != strconvPath {
		return false
	}
	arguments := 1
	if form.base {
		arguments = 2
	}
	return len(call.Args) == arguments && (!form.base || isPlainTen(call.Args[1]))
}

// isPlainTen reports whether an argument is the plain decimal literal 10, the
// one base the model admits. A named constant, another radix, a computed base
// and a signed or underscored spelling of ten are all outside it.
func isPlainTen(expr ast.Expr) bool {
	literal, ok := expr.(*ast.BasicLit)
	return ok && literal.Kind == token.INT && literal.Value == "10"
}

// recordStrconv records one admitted wrapper in all three scopes the rule
// reports: the declaration, its sole return and the call. Each target gets its
// own evidence and assumption slice and its own reason, and the modeled
// operation is recorded once, because the shape is settled by the time this runs.
// The caller supplies the shape evidence, how the value reached the call and the
// declaration's own reason.
func (a *analyzer) recordStrconv(declaration *ast.FuncDecl, form strconvForm, closing *ast.ReturnStmt,
	call *ast.CallExpr, shape, operand, reason string) classification {
	classify := func(evidence []string, reason string) classification {
		return conditionalConstant(evidence, strconvAssumptions(form, declaration.Recv != nil), reason)
	}
	a.modeledOperation = true
	class := classify(append([]string{shape}, strconvWorkEvidence(form, operand)...), reason)
	// The walk visits the return and the call after the declaration.
	a.statements[closing] = classify(strconvReturnEvidence(form), strconvReturnReason)
	a.expressions[call] = classify(strconvCallEvidence(declaration.Name.Name, form, operand),
		strconvCallReason(form))
	return class
}

// classifyStrconvFunction records the bound of the free-function form: one
// named parameter of the member's own exact predeclared type, handed to the call
// by the checker's own object.
func (a *analyzer) classifyStrconvFunction(declaration *ast.FuncDecl, function *types.Func,
	form strconvForm, closing *ast.ReturnStmt, call *ast.CallExpr) (classification, bool) {
	signature := function.Signature()
	parameters := declaration.Type.Params
	if signature.Recv() != nil || signature.TypeParams().Len() != 0 || signature.Variadic() ||
		parameters == nil || len(parameters.List) != 1 ||
		len(parameters.List[0].Names) != 1 || parameters.List[0].Names[0].Name == "_" ||
		!a.isPredeclared(parameters.List[0].Type, form.value) ||
		a.objectOf(call.Args[0]) != signature.Params().At(0) {
		return classification{}, false
	}
	operand := "the argument is the parameter itself by the checker's own object, and the parameter type " +
		"is the predeclared " + form.value.Name() + " the member takes"
	shape := "the declaration of " + declaration.Name.Name + " is one non-generic free function with one " +
		"named " + form.value.Name() + " parameter and one unnamed predeclared string result"
	return a.recordStrconv(declaration, form, closing, call, shape, operand,
		"the function formats its one parameter through one "+strconvPath+"."+form.member+" call in a "+
			"single return, so each invocation takes Θ(1) under the conditional strconv model"), true
}

// classifyStrconvMethod records the bound of the method form: one pointer
// receiver to a locally defined fixed-width integer or bool, read behind one
// explicit conversion to the member's own exact predeclared type.
func (a *analyzer) classifyStrconvMethod(declaration *ast.FuncDecl, function *types.Func,
	form strconvForm, closing *ast.ReturnStmt, call *ast.CallExpr) (classification, bool) {
	signature := function.Signature()
	parameters := declaration.Type.Params
	if len(declaration.Recv.List) != 1 || len(declaration.Recv.List[0].Names) != 1 ||
		declaration.Recv.List[0].Names[0].Name == "_" || signature.Recv() == nil ||
		signature.TypeParams().Len() != 0 || signature.Variadic() || signature.Params().Len() != 0 ||
		(parameters != nil && len(parameters.List) != 0) {
		return classification{}, false
	}
	kind, ok := a.strconvReceiver(declaration, function)
	if !ok {
		return classification{}, false
	}
	operand, ok := a.strconvOperand(call.Args[0], signature.Recv(), form.value)
	if !ok {
		return classification{}, false
	}
	shape := "the declaration of " + declaration.Name.Name + " is one non-generic method with no parameters, " +
		"one named pointer receiver to " + kind + " and one unnamed predeclared string result"
	return a.recordStrconv(declaration, form, closing, call, shape, operand,
		"the method formats the scalar its receiver holds through one "+strconvPath+"."+form.member+" call "+
			"in a single return, so each invocation takes Θ(1) under the conditional strconv model"), true
}

// strconvReceiver resolves the receiver to one locally defined non-generic named
// type over a fixed-width integer or bool, and returns the kind the evidence
// names. The source must spell the receiver as a pointer to one plain name that
// denotes such a type of the declaring package: a value receiver, an alias, a
// generic type, a foreign, predeclared or unresolved type name, a type the
// checker left invalid and every other kind are refused.
//
// The broken-name index is consulted before the pointee is read, because
// go/types keeps a usable object for a redeclared or derived name the checker
// rejected, so a recovered type alone does not show the declaration was sound.
// The index is consulted per name, so one faulty declaration elsewhere never
// vetoes a sibling receiver.
func (a *analyzer) strconvReceiver(declaration *ast.FuncDecl, function *types.Func) (string, bool) {
	star, ok := declaration.Recv.List[0].Type.(*ast.StarExpr)
	if !ok {
		return "", false
	}
	name, ok := star.X.(*ast.Ident)
	if !ok {
		return "", false
	}
	typeName, ok := a.evidence.object(name).(*types.TypeName)
	if !ok || typeName.IsAlias() || a.evidence.brokenTypeNames[typeName] {
		return "", false
	}
	receiver, ok := typeName.Type().(*types.Named)
	if !ok || receiver.TypeParams().Len() != 0 || receiver.Obj().Pkg() != function.Pkg() {
		return "", false
	}
	kind, admitted := strconvOperandKind(receiver.Underlying())
	if !admitted {
		return "", false
	}
	return kind, true
}

// strconvOperandKind names the value one underlying type holds, and admits only
// a fixed-width integer or a bool. A float, a complex number, a string, a
// pointer and every other kind are outside the model, because the claim about
// the text one value holds does not hold for them.
func strconvOperandKind(typ types.Type) (string, bool) {
	basic, ok := underlyingOf(typ).(*types.Basic)
	if !ok {
		return "", false
	}
	info := basic.Info()
	switch {
	case info&types.IsBoolean != 0:
		return "a local defined bool", true
	case info&types.IsInteger != 0:
		return "a local defined fixed-width integer", true
	default:
		return "", false
	}
}

// strconvOperand matches the one argument the method form may pass: the
// dereferenced receiver behind one explicit conversion to the member's own exact
// predeclared type. The receiver is matched by the checker's own object, so a
// foreign variable, a field and a shadowed spelling all refuse, and the
// conversion target is read through the checker rather than from its spelling,
// so an alias of that type refuses too.
func (a *analyzer) strconvOperand(argument ast.Expr, receiver *types.Var, want *types.Basic) (string, bool) {
	conversion, ok := argument.(*ast.CallExpr)
	if !ok || conversion.Ellipsis.IsValid() || len(conversion.Args) != 1 {
		return "", false
	}
	name, ok := conversion.Fun.(*ast.Ident)
	if !ok || !a.isPredeclared(name, want) {
		return "", false
	}
	dereference, ok := conversion.Args[0].(*ast.StarExpr)
	if !ok || a.objectOf(dereference.X) != receiver {
		return "", false
	}
	return "the argument is the dereferenced receiver by the checker's own object, converted to the " +
		"predeclared " + want.Name() + " the member takes", true
}

// strconvWorkEvidence names the facts every bound of one member rests on: the
// qualifier binding, the modeled member, how the value reached the call, the
// base the two binary members are handed and the width that bounds the text. It
// builds a fresh slice per call.
func strconvWorkEvidence(form strconvForm, operand string) []string {
	evidence := []string{
		"the checker bound the qualifier of this selector to the package this file imports as " + strconvPath,
		"the selection names " + form.member + ", one of the four " + strconvPath + " members the rules model",
		operand,
	}
	if form.base {
		evidence = append(evidence, "the base is the plain decimal literal 10, the one radix the model admits")
	}
	return append(evidence,
		"the source names the width of the value: "+form.digits,
		"the model charges bounded work per character of that text and one fixed setup, so the total work "+
			"is constant")
}

// strconvReturnEvidence names what the sole return's bound rests on. It builds a
// fresh slice per call.
func strconvReturnEvidence(form strconvForm) []string {
	return []string{
		"the entire body is this one return and performs no other work",
		"the returned call is the one direct " + strconvPath + "." + form.member + " call the model admits",
		"the return hands back the one string the call built and copies only its fixed-size descriptor",
	}
}

// strconvCallEvidence names what the call's own bound rests on beside the shared
// work facts, and states the declaration the call belongs to. It builds a fresh
// slice per call.
func strconvCallEvidence(caller string, form strconvForm, operand string) []string {
	return append(strconvWorkEvidence(form, operand),
		"the call belongs to the declaration of "+caller+", whose body is this one return")
}

const strconvReturnReason = "the return hands back the one string the call built and copies only its " +
	"fixed-size descriptor"

func strconvCallReason(form strconvForm) string {
	return "call of the modeled " + strconvPath + "." + form.member + " operation on one scalar of bounded text"
}
