package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"strconv"
)

// fmtScalarAssumption states what the model assumes about fmt, which this
// analysis does not load: the standard fmt.Sprintf behavior for one exact
// format literal and one predeclared fixed-width primitive of the width the
// source spells, including the boxing of the argument into the variadic
// interface and bounded processing of that one value.
const fmtScalarAssumption = "fmt was not loaded, so the model assumes standard fmt.Sprintf behavior " +
	"for this exact format literal and one predeclared fixed-width primitive of the width the source " +
	"spells, including boxing the argument into the variadic interface and bounded processing of that value"

// fmtScalarMaterializeAssumption states the precondition of the bound: the call
// must run to completion and materialize its result. No check in one file
// establishes that for every input.
const fmtScalarMaterializeAssumption = "the call completes successfully and materializes its result, " +
	"so the bound covers a successful materialization and no failure path"

// fmtScalarPlainDecoded and fmtScalarEscapeDecoded state what each admitted
// literal holds beyond the format it decodes to. Only the escape carries a flag
// and a width, so no form claims a literal free of them.
const (
	fmtScalarPlainDecoded  = "with no flag, no width, no precision and no extra text"
	fmtScalarEscapeDecoded = "a literal backslash and the letter x before the verb, and the verb is the " +
		"only one, carrying the zero flag and a width of two and no precision"
)

// fmtScalarForm is one admitted pairing of the exact predeclared parameter type
// with the one format literal, what that literal decodes to beyond the verb, and
// the text claim the model bounds for it. The literal must decode to exactly the
// recorded format and hold nothing the recorded description does not name. The
// name is the predeclared name the source spells, which for byte is not the
// universe basic's own name.
type fmtScalarForm struct {
	value   *types.Basic
	name    string
	format  string
	decoded string
	text    string
}

// fmtScalarForms holds the admitted pairings and refuses every other one: %d
// over int32, int64 or uint, %f over float32 or float64, and the four-byte
// escape over byte. The predeclared int, the narrow integer kinds, the uint8
// spelling of byte and every named type stay outside them.
var fmtScalarForms = []fmtScalarForm{
	{types.Typ[types.Int32], "int32", "%d", fmtScalarPlainDecoded,
		"one int32 value holds at most ten decimal digits and at most one minus sign at its most negative value"},
	{types.Typ[types.Int64], "int64", "%d", fmtScalarPlainDecoded,
		"one int64 value holds at most nineteen decimal digits and at most one minus sign at its most negative value"},
	{types.Typ[types.Uint], "uint", "%d", fmtScalarPlainDecoded,
		"one uint holds at most the unsigned digits of the fixed-width word of the target the binary runs on " +
			"and no sign"},
	{types.Typ[types.Float32], "float32", "%f", fmtScalarPlainDecoded,
		"a finite float32 formats with the default precision of six fractional digits and an integer part " +
			"bounded by the float32 range, while NaN and the infinities format to a few fixed letters"},
	{types.Typ[types.Float64], "float64", "%f", fmtScalarPlainDecoded,
		"a finite float64 formats with the default precision of six fractional digits and an integer part " +
			"bounded by the float64 range, while NaN and the infinities format to a few fixed letters"},
	{types.Typ[types.Byte], "byte", "\\x%02x", fmtScalarEscapeDecoded,
		"the escape writes a literal backslash, the letter x and the two hex digits its verb writes, four " +
			"bytes in total"},
}

// fmtScalarFormOf returns the admitted form of one parameter type expression,
// read through the checker's own resolution of the predeclared spelling, and
// refuses every other expression, so an alias, a defined type and a shadowed
// name never reach the call check.
func (a *analyzer) fmtScalarForm(expr ast.Expr) (fmtScalarForm, bool) {
	for _, form := range fmtScalarForms {
		if a.fmtScalarParameter(form, expr) {
			return form, true
		}
	}
	return fmtScalarForm{}, false
}

// fmtScalarParameter reports whether one parameter type expression spells the
// form's own predeclared type and the checker resolved that spelling to the
// universe object of that name. The byte form reads the universe's byte object
// the way the byte rules do, because the checker gives byte a basic type of its
// own whose name is the uint8 it aliases, and the uint8 spelling stays outside
// the rule.
func (a *analyzer) fmtScalarParameter(form fmtScalarForm, expr ast.Expr) bool {
	if form.name == "byte" {
		return a.isPlainByte(expr)
	}
	return a.isPredeclared(expr, form.value)
}

// fmtScalarAssumptions returns the preconditions of the bound as a fresh slice,
// so the declaration, its return and the call never share one. The shadow is
// stated for the predeclared value type the parameter spells and for the
// predeclared string the result spells. The receiver adds none, because the
// method form never reads it.
func fmtScalarAssumptions(form fmtScalarForm) []string {
	return []string{
		fmtScalarAssumption,
		fmtScalarMaterializeAssumption,
		conversionTypeShadowAssumption(form.name),
		stringConversionShadow,
	}
}

// composeFmtScalar proves the conditional Θ(1) bound of one of two wrapper
// shapes over the standard fmt.Sprintf for one predeclared fixed-width
// primitive:
//
//	func escaped(value byte) string { return fmt.Sprintf(`\x%02x`, value) }
//	func (s *float32SliceValue) toString(val float32) string { return fmt.Sprintf("%f", val) }
//
// The declaration must be a named, nonblank, non-generic free function or
// method with one named nonblank parameter of one of the exact predeclared
// types int32, int64, uint, float32, float64 or byte, one unnamed predeclared
// string result, and a body of exactly one return of one direct fmt.Sprintf
// call with exactly two arguments and no ellipsis, passing the parameter itself
// by the checker's own object. The format literal must decode to exactly %d
// for the three integer types, %f for the two floats, or \x%02x for byte. The
// method form states one named nonblank pointer receiver to a locally defined
// non-generic struct; the body never reads the receiver, so the caller still hands
// over one fixed-size pointer the body neither reads nor dereferences, and the
// argument is the parameter itself, never a dereference of the receiver. Methods
// over an alias, a generic, a foreign, predeclared or unresolved or
// checker-rejected type name, a non-struct receiver, a receiver the body reads and
// a method name the receiver type declares twice over stay outside the rule,
// together with other verbs, extra text, dynamic widths, flags and precision,
// conversions of the argument, named types and custom formatters.
//
// The bound is Θ(1) because the source names the width of the value: the fixed
// format writes a bounded number of characters for one value of that type, the
// argument is boxed into the variadic interface once, and the result is copied
// out as a fixed-size descriptor. The declaration, the sole return and the call
// each get their own classification, so no evidence slice, assumption slice or
// reason is shared between them. Every bound is conditional on the standard
// behavior the model assumes for the fmt import it does not load, on successful
// materialization, and on the predeclared types the source spells not being
// shadowed in a file this analysis does not check. They claim no allocation, no
// space and no budget certification.
func (a *analyzer) composeFmtScalar(declaration *ast.FuncDecl) (classification, bool) {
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
	results := declaration.Type.Results
	if results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 ||
		!a.isPredeclared(results.List[0].Type, types.Typ[types.String]) {
		return classification{}, false
	}
	signature := function.Signature()
	parameters := declaration.Type.Params
	if signature.TypeParams().Len() != 0 || signature.Variadic() || signature.Results().Len() != 1 ||
		signature.Params().Len() != 1 ||
		parameters == nil || len(parameters.List) != 1 ||
		len(parameters.List[0].Names) != 1 || parameters.List[0].Names[0].Name == "_" {
		return classification{}, false
	}
	form, admitted := a.fmtScalarForm(parameters.List[0].Type)
	if !admitted {
		return classification{}, false
	}
	if !a.fmtScalarCall(form, call, signature.Params().At(0)) {
		return classification{}, false
	}
	// The receiver decides the form, and nothing is classified until one of them
	// is settled, so no shape is half-proved.
	if declaration.Recv != nil {
		return a.classifyFmtScalarMethod(declaration, function, form, closing, call)
	}
	if signature.Recv() != nil {
		return classification{}, false
	}
	return a.classifyFmtScalar(declaration, form, closing, call,
		"the declaration of "+declaration.Name.Name+" is one non-generic free function with one named "+
			form.name+" parameter and one unnamed predeclared string result",
		"the function formats its one parameter into one bounded label, so each invocation takes Θ(1) "+
			"under the conditional fmt model")
}

// fmtScalarCall checks the one call: fmt.Sprintf through one unambiguous fmt
// binding, a format literal decoding to exactly the form's format, no ellipsis,
// exactly two arguments, and the parameter itself as the second argument by the
// checker's own object, so a dereference of a receiver and any other operand
// refuse.
func (a *analyzer) fmtScalarCall(form fmtScalarForm, call *ast.CallExpr, parameter *types.Var) bool {
	if call.Ellipsis.IsValid() || len(call.Args) != 2 || !a.formattedQualifier(call) {
		return false
	}
	literal, ok := call.Args[0].(*ast.BasicLit)
	if !ok || literal.Kind != token.STRING {
		return false
	}
	format, err := strconv.Unquote(literal.Value)
	if err != nil || format != form.format {
		return false
	}
	return a.objectOf(call.Args[1]) == parameter
}

// classifyFmtScalarMethod records the bound of the method form: one named
// nonblank pointer receiver to a locally defined non-generic struct the body
// never reads, beside the one named parameter of the form's own predeclared
// type.
func (a *analyzer) classifyFmtScalarMethod(declaration *ast.FuncDecl, function *types.Func,
	form fmtScalarForm, closing *ast.ReturnStmt, call *ast.CallExpr) (classification, bool) {
	if !a.fmtScalarReceiver(declaration, function) {
		return classification{}, false
	}
	return a.classifyFmtScalar(declaration, form, closing, call,
		"the declaration of "+declaration.Name.Name+" is one non-generic method with one named pointer "+
			"receiver to a local defined struct the body never reads, one named "+form.name+" parameter and "+
			"one unnamed predeclared string result",
		"the method formats its one parameter into one bounded label and never reads its receiver, so each "+
			"invocation takes Θ(1) under the conditional fmt model")
}

// classifyFmtScalar records the admitted bound in all three scopes the rule
// reports: the declaration, its sole return and the call. Each target gets its
// own evidence and assumption slice and its own reason, and the modeled
// operation is recorded once, because the shape is settled by the time this
// runs.
func (a *analyzer) classifyFmtScalar(declaration *ast.FuncDecl, form fmtScalarForm,
	closing *ast.ReturnStmt, call *ast.CallExpr, shape, reason string) (classification, bool) {
	classify := func(evidence []string, reason string) classification {
		return conditionalConstant(evidence, fmtScalarAssumptions(form), reason)
	}
	a.modeledOperation = true
	evidence := fmtScalarWorkEvidence(form, declaration.Recv != nil)
	evidence = append(evidence, shape)
	class := classify(append(evidence, fmtScalarDescriptorEvidence()...), reason)
	// The walk visits the return and the call after the declaration.
	a.statements[closing] = classify(fmtScalarReturnEvidence(),
		"the return hands back the one string the call built and copies only its fixed-size descriptor")
	a.expressions[call] = classify(append(fmtScalarWorkEvidence(form, declaration.Recv != nil),
		"the call belongs to the declaration of "+declaration.Name.Name+", whose body is this one return"),
		"call of the modeled fmt.Sprintf operation on one predeclared fixed-width primitive of bounded text")
	return class, true
}

// fmtScalarReceiver resolves the receiver to one named nonblank pointer to a
// locally defined non-generic struct, and refuses everything else. The source
// must spell the receiver as a pointer to one plain name that denotes such a
// type of the declaring package: a value receiver, an alias, a generic type, a
// foreign, predeclared or unresolved type name, a type the checker left invalid
// and a non-struct type are refused. The checker reports a redeclared method at
// its second declaration only, so the first keeps a usable object and clean
// diagnostics of its own, and a name the source declares twice over on one
// receiver type answers to no single method whatever either copy looks like; the
// slot index refuses that pair before the pointee is read. The broken-name index
// is consulted for the same reason, because go/types keeps a usable object for a
// redeclared or derived name the checker rejected, so a recovered type alone does
// not show the declaration was sound.
func (a *analyzer) fmtScalarReceiver(declaration *ast.FuncDecl, function *types.Func) bool {
	declared := function.Signature().Recv()
	if declared == nil {
		return false
	}
	if entry, unique := a.indexedMethod(declared, function.Name()); !unique || entry.function != function {
		return false
	}
	if len(declaration.Recv.List) != 1 || len(declaration.Recv.List[0].Names) != 1 ||
		declaration.Recv.List[0].Names[0].Name == "_" {
		return false
	}
	star, ok := declaration.Recv.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	name, ok := star.X.(*ast.Ident)
	if !ok {
		return false
	}
	typeName, ok := a.evidence.object(name).(*types.TypeName)
	if !ok || typeName.IsAlias() || a.evidence.brokenTypeNames[typeName] {
		return false
	}
	receiver, ok := typeName.Type().(*types.Named)
	if !ok || receiver.TypeParams().Len() != 0 || receiver.Obj().Pkg() != function.Pkg() {
		return false
	}
	_, ok = types.Unalias(receiver.Underlying()).(*types.Struct)
	return ok
}

// fmtScalarWorkEvidence names the facts every bound of one form rests on: the
// qualifier binding, the exact format, how the value reached the call, the text
// one value of the type holds and the bounded processing the model charges. It
// builds a fresh slice per call.
func fmtScalarWorkEvidence(form fmtScalarForm, method bool) []string {
	evidence := []string{
		"the checker bound the qualifier of this selector to the package this file imports under the " +
			"import path fmt",
		"the format literal decodes to exactly " + form.format + ", " + form.decoded,
		"the argument is the parameter itself by the checker's own object, and the checker resolved the " +
			"parameter type to the predeclared " + form.name,
		"the argument is a value of that predeclared type, which admits no user-defined method, so the verb " +
			"never consults a custom Formatter, String or Error method",
		"the source names the width of the value: " + form.text,
		"the model charges bounded work per character of that text, the boxing of the one argument into " +
			"the variadic interface and one fixed setup, so the total work is constant",
	}
	if method {
		evidence = append(evidence, "the body never reads the receiver, so the one fixed-size pointer the "+
			"caller passes is never read or dereferenced and the handover of that pointer is all the "+
			"receiver costs")
	}
	return evidence
}

// fmtScalarDescriptorEvidence names the fixed-size descriptor the bound copies
// back. It builds a fresh slice per call.
func fmtScalarDescriptorEvidence() []string {
	return []string{
		"returning the formatted string copies only its fixed-size descriptor",
	}
}

// fmtScalarReturnEvidence names what the sole return's bound rests on. It
// builds a fresh slice per call.
func fmtScalarReturnEvidence() []string {
	return []string{
		"the entire body is this one return and performs no other work",
		"the returned call is the one direct fmt.Sprintf call the model admits",
		"the return hands back the one string the call built and copies only its fixed-size descriptor",
	}
}
