package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"strconv"
)

// hexFormatAssumption states what the model assumes about fmt, which this
// analysis does not load: the standard fmt.Sprintf behavior for one fixed
// format literal holding exactly one %x or %X verb over one source-fixed byte
// array.
const hexFormatAssumption = "fmt was not loaded, so the model assumes standard fmt.Sprintf behavior " +
	"for this fixed format and one source-fixed byte array"

// hexFormatMaterializeAssumption states the precondition of the bound: the
// call must run to completion and materialize its result. No check in one
// file establishes that for every input.
const hexFormatMaterializeAssumption = "the call completes successfully and materializes its result, " +
	"so the bound covers a successful materialization and no failure path"

// hexFormatDynamicAssumption states what the model assumes about fmt for the
// dynamic-size form, whose input length no source literal fixes.
const hexFormatDynamicAssumption = "fmt was not loaded, so the model assumes standard fmt.Sprintf behavior " +
	"for this exact format and one parameter type whose names the checker verified as predeclared"

// hexFormatDynamicMaterializeAssumption states the precondition of the
// dynamic-size bound: the call must run to completion and its result must fit
// the string representation, which no check in one file establishes for every
// input length.
const hexFormatDynamicMaterializeAssumption = "the call completes successfully and its result is representable, " +
	"so the bound covers a successful materialization and no failure path"

// hexEncodePath is the one import path the encoding/hex wrapper models.
const hexEncodePath = "encoding/hex"

// hexEncodeMember and hexDecodeMember name the one encoding/hex member each
// wrapper calls.
const (
	hexEncodeMember = "EncodeToString"
	hexDecodeMember = "DecodeString"
)

// hexEncodeAssumption states what the model assumes about encoding/hex, which
// this analysis does not load: the standard encoding/hex.EncodeToString
// behavior for one plain []byte parameter whose names the checker verified as
// predeclared.
const hexEncodeAssumption = "encoding/hex was not loaded, so the model assumes standard " +
	"encoding/hex.EncodeToString behavior for one plain []byte parameter whose names the checker " +
	"verified as predeclared"

// hexDecodeAssumption states what the model assumes about encoding/hex for the
// decoding wrapper: the standard encoding/hex.DecodeString behavior for one
// plain string parameter whose names the checker verified as predeclared.
const hexDecodeAssumption = "encoding/hex was not loaded, so the model assumes standard " +
	"encoding/hex.DecodeString behavior for one plain string parameter whose names the checker " +
	"verified as predeclared"

// hexDecodeErrorShadow states the shadow precondition the decoding wrapper adds
// over the encoding one: its second result spells error, so no unchecked file
// may redeclare that name.
const hexDecodeErrorShadow = "no unchecked source shadows the predeclared type error"

// hexDecodeDestinationAssumption returns the cost precondition the decoding
// bound's Θ term rests on, which no check in one file establishes for every
// input: the model assumes the standard DecodeString successfully prepares a
// representable destination of floor(n/2) bytes before it validates any of the
// input, and charges a constant positive amount of work per destination byte
// over those floor(n/2) bytes even when invalid or odd input stops the call
// early. It states a modeling assumption, not a runtime guarantee, and it
// requires no success from the decoding itself.
func hexDecodeDestinationAssumption(symbol string) string {
	return "the model assumes the standard DecodeString successfully prepares a representable " +
		"destination of floor(" + symbol + "/2) bytes before it validates any of the input, and " +
		"charges a constant positive amount of work per destination byte over those floor(" + symbol +
		"/2) bytes even when invalid or odd input stops the call early with a partial result and an " +
		"error; this is a modeling assumption, not a runtime guarantee, and it requires no success " +
		"from the decoding itself"
}

// composeHexFormat proves one of three bounds for a standard wrapper that
// turns its whole parameter into hex and returns it:
//
//	func Hex(h [32]byte) string { return fmt.Sprintf("%x", h) }
//	func Hex(b []byte) string   { return fmt.Sprintf("%X", b) }
//	func Hex(s string) string   { return fmt.Sprintf("%x", s) }
//
// The array form takes Θ(1), and its length may be any nonnegative integer
// literal fixed in the source, including zero. The dynamic-size form takes
// conditional Θ(1 + n), where n is the parameter's byte length, over one plain
// []byte or one predeclared string parameter whose length no source literal
// fixes; both kinds state the same size, because the verb writes two hex digits
// per input byte either way. In both forms the format literal must decode to
// exactly %x or %X. The declaration must be a named, nonblank, free,
// non-generic function with one named nonblank parameter — the checker must
// resolve its type syntax to an array of the predeclared byte, a plain slice of
// it, or the predeclared string — one unnamed predeclared string result, and a
// body of exactly one return of one direct fmt.Sprintf call with exactly two
// arguments and no ellipsis, passing the parameter itself by the checker's own
// object. Methods, named, aliased or shadowed types, a named-constant length,
// conversions, other values, other verbs and any extra work stay outside the
// rule.
//
// The plain []byte form has one more proven call: the one-argument
// encoding/hex.EncodeToString call over the parameter itself, dispatched
// before the fmt call check and bounded by classifyHexEncode in the same
// conditional Θ(1 + n) over the parameter's byte length, under the standard
// encoding/hex behavior the model assumes.
//
// The decoding form is the one whose declaration states two unnamed results, a
// plain []byte and the universe's error, over one named nonblank non-variadic
// predeclared string parameter:
//
//	func Decode(s string) ([]byte, error) { return hex.DecodeString(s) }
//
// Its one proven call is the one-argument encoding/hex.DecodeString call over
// the parameter itself, dispatched on the declaration's result list before the
// single-result signature check and bounded by classifyHexDecode in the same
// conditional Θ(1 + n) over the parameter's byte length. The declaration
// passes its whole parameter string to DecodeString; it claims no scan of
// every input byte. The Θ term rests on the stated cost assumption that the
// standard DecodeString successfully prepares a representable destination of
// floor(n/2) bytes before it validates any of the input and that the model
// charges a constant positive amount of work per destination byte over those
// floor(n/2) bytes even when invalid or odd input stops the call early with a
// partial result and an error. That assumption is not a runtime guarantee and
// requires no success from the decoding itself, so the bound also claims no
// value for the result.
//
// The declaration, the sole return and the call each get their own
// classification, so no evidence slice, assumption slice or reason is shared
// between them. Every bound is conditional on the standard behavior the model
// assumes for the import it does not load, and on the predeclared types the
// source spells not being shadowed in a file this analysis does not check. The
// two fmt forms add the condition that the call completes successfully and
// materializes a result that fits the string representation. They claim no
// allocation, no space and no budget certification.
func (a *analyzer) composeHexFormat(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil || len(declaration.Body.List) != 1 ||
		declaration.Recv != nil || declaration.Name.Name == "_" {
		return classification{}, false
	}
	closing, ok := declaration.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return classification{}, false
	}
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	call, ok := closing.Results[0].(*ast.CallExpr)
	if !ok {
		return classification{}, false
	}
	// The declaration's own result list picks the form, and nothing is
	// classified until one of them is settled, so no shape is half-proved: two
	// unnamed results are the decoding wrapper, and the single-result signature
	// check below never sees it.
	if declaration.Type.Results != nil && len(declaration.Type.Results.List) == 2 {
		return a.classifyHexDecode(declaration, function, closing, call)
	}
	if !a.hexFormatSignature(declaration, function) {
		return classification{}, false
	}
	// Only the parameter's type syntax picks the form.
	parameter := declaration.Type.Params.List[0]
	slice := a.isPlainByteSlice(parameter.Type)
	if slice && a.hexMemberCall(function, call, hexEncodeMember) {
		return a.classifyHexEncode(closing, call, function)
	}
	if !a.hexFormatCall(function, call) {
		return classification{}, false
	}
	if slice || a.isPredeclared(parameter.Type, types.Typ[types.String]) {
		return a.classifyHexFormatSized(closing, call, function, slice)
	}
	if !a.isPlainByteArray(parameter.Type) {
		return classification{}, false
	}
	a.modeledOperation = true
	classify := func(reason string) classification {
		return conditionalConstant(hexFormatEvidence(), hexFormatAssumptions(), reason)
	}
	class := classify("the declaration formats its whole source-fixed byte array parameter into one hex " +
		"string and returns it, so each invocation takes Θ(1) under the standard fmt model")
	// The walk visits the return and the call after the declaration.
	a.statements[closing] = classify("the return hands back the formatted string the call built, " +
		"Θ(1) under the standard fmt model")
	a.expressions[call] = classify("the call writes the source-fixed hex digits of the parameter, " +
		"Θ(1) under the standard fmt model")
	return class, true
}

// hexFormatSignature checks the free-function shape both forms share:
// non-generic, non-variadic, one named nonblank parameter, and one unnamed
// predeclared string result. The parameter's own type syntax is left to the
// caller, which picks the form from it.
func (a *analyzer) hexFormatSignature(declaration *ast.FuncDecl, function *types.Func) bool {
	signature := function.Signature()
	params, results := declaration.Type.Params, declaration.Type.Results
	if signature.TypeParams().Len() != 0 || signature.Variadic() || signature.Recv() != nil ||
		signature.Params().Len() != 1 || signature.Results().Len() != 1 ||
		params == nil || len(params.List) != 1 ||
		len(params.List[0].Names) != 1 || params.List[0].Names[0].Name == "_" ||
		results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 {
		return false
	}
	return a.isPredeclared(results.List[0].Type, types.Typ[types.String])
}

// hexDecodeSignature checks the free-function shape the decoding wrapper states:
// non-generic, non-variadic, one named nonblank predeclared string parameter,
// and two unnamed results — a plain []byte and the universe's error.
// Every name is read through the checker's own object, so an alias, a defined
// type, a blank name and a shadowed spelling all stay out.
func (a *analyzer) hexDecodeSignature(declaration *ast.FuncDecl, function *types.Func) bool {
	signature := function.Signature()
	params, results := declaration.Type.Params, declaration.Type.Results
	if signature.TypeParams().Len() != 0 || signature.Variadic() || signature.Recv() != nil ||
		signature.Params().Len() != 1 || signature.Results().Len() != 2 ||
		params == nil || len(params.List) != 1 ||
		len(params.List[0].Names) != 1 || params.List[0].Names[0].Name == "_" ||
		results == nil || len(results.List) != 2 ||
		len(results.List[0].Names) != 0 || len(results.List[1].Names) != 0 {
		return false
	}
	return a.isPredeclared(params.List[0].Type, types.Typ[types.String]) &&
		a.isPlainByteSlice(results.List[0].Type) && a.isPredeclaredError(results.List[1].Type)
}

// isPredeclaredError requires both the error spelling and the checker's
// resolution of that spelling to the universe's own error object, the same two
// halves isPlainByte reads for byte, so a package-level alias of the name is
// refused as not the predeclared object at all.
func (a *analyzer) isPredeclaredError(expr ast.Expr) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == "error" && a.evidence.object(ident) == types.Universe.Lookup("error")
}

// hexFormatCall checks the one call: fmt.Sprintf through one unambiguous fmt
// binding, a format literal decoding to exactly %x or %X, no ellipsis,
// exactly two arguments, and the parameter itself as the second argument by
// the checker's own object.
func (a *analyzer) hexFormatCall(function *types.Func, call *ast.CallExpr) bool {
	if call.Ellipsis.IsValid() || len(call.Args) != 2 || !a.formattedQualifier(call) {
		return false
	}
	literal, ok := call.Args[0].(*ast.BasicLit)
	if !ok || literal.Kind != token.STRING {
		return false
	}
	format, err := strconv.Unquote(literal.Value)
	if err != nil || (format != "%x" && format != "%X") {
		return false
	}
	return a.objectOf(call.Args[1]) == function.Signature().Params().At(0)
}

// hexMemberCall checks the one call either wrapper may make: one direct member
// of the encoding/hex package this file binds unambiguously, exactly one
// argument, no ellipsis, and the parameter itself as the argument by the
// checker's own object. The member name is the only thing the two wrappers
// differ in, so neither gets a check of its own here.
func (a *analyzer) hexMemberCall(function *types.Func, call *ast.CallExpr, member string) bool {
	if !a.bindsHexImport || call.Ellipsis.IsValid() || len(call.Args) != 1 {
		return false
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != member {
		return false
	}
	qualifier, ok := selector.X.(*ast.Ident)
	if !ok {
		return false
	}
	binding, ok := a.evidence.object(qualifier).(*types.PkgName)
	return ok && binding.Imported() != nil && binding.Imported().Path() == hexEncodePath &&
		a.objectOf(call.Args[0]) == function.Signature().Params().At(0)
}

// isPlainByteArray requires both the [K]byte syntax with an integer-literal
// length and a resolved array of the predeclared byte, the array counterpart
// of the byte-slice spelling check. The checker gives byte a basic type of
// its own, so the element is compared against the universe's byte object.
func (a *analyzer) isPlainByteArray(expr ast.Expr) bool {
	array, ok := expr.(*ast.ArrayType)
	if !ok || array.Len == nil || !a.isPlainByte(array.Elt) || !isSourceFixedLength(array.Len) {
		return false
	}
	resolved, ok := types.Unalias(a.evidence.typeOf(expr)).(*types.Array)
	return ok && types.Unalias(resolved.Elem()) == types.Universe.Lookup("byte").Type()
}

// isSourceFixedLength reports whether an array length is one nonnegative
// integer literal fixed in the source, in any integer literal form. A length
// expressed with a named constant or a computation is outside this rule.
func isSourceFixedLength(expr ast.Expr) bool {
	literal, ok := expr.(*ast.BasicLit)
	if !ok || literal.Kind != token.INT {
		return false
	}
	_, err := strconv.ParseUint(literal.Value, 0, 64)
	return err == nil
}

// hexFormatAssumptions returns the preconditions of the bound as a fresh
// slice, so the declaration, its return and the call never share one.
func hexFormatAssumptions() []string {
	return []string{
		hexFormatAssumption,
		hexFormatMaterializeAssumption,
		byteConversionShadow,
		stringConversionShadow,
	}
}

// hexFormatEvidence names what the bound rests on: the source-fixed shape,
// the checker's resolution of the parameter type, the two hex digits each
// byte contributes, the bounded per-byte work and setup, the fixed-size
// copies, and the setup an empty array still pays. It builds a fresh slice
// per call.
func hexFormatEvidence() []string {
	return []string{
		"the parameter is one array of the predeclared byte whose length is an integer literal fixed in the source, " +
			"so the call reads a source-fixed number of bytes",
		"the checker resolved the parameter type to an array of the predeclared byte",
		"the format literal decodes to exactly one %x or %X verb",
		"the argument is the parameter itself by the checker's own object, and a literal array type admits no " +
			"user-defined method, so the verb never consults a custom Formatter, String or Error method",
		"each input byte contributes exactly two hex digits and the setup is fixed, so the model charges bounded " +
			"work per byte over a source-fixed count and the total work is constant",
		"passing the parameter copies a fixed-size array and returning the formatted string copies only its " +
			"fixed-size descriptor",
		"the call pays its setup even for a zero-length array, so the constant term covers the empty case",
	}
}

// classifyHexFormatSized records the dynamic-size bound over one plain []byte
// or one predeclared string parameter, whose byte length no source literal
// fixes. The declaration, the sole return and the call each get their own
// conditional Θ(1 + n), so no evidence slice, assumption slice or reason is
// shared between them. The byte shadow is stated only for the []byte spelling,
// the one whose element type the source names; both state the string shadow,
// because the result is spelled string either way.
func (a *analyzer) classifyHexFormatSized(closing *ast.ReturnStmt, call *ast.CallExpr,
	function *types.Func, slice bool) (classification, bool) {
	dimension := bytesToStringDimension(function.Signature().Params().At(0))
	syntax := "string"
	if slice {
		syntax = "[]byte"
	}
	classify := func(reason string) classification {
		return conditionalLinear(hexFormatDynamicEvidence(dimension, syntax),
			hexFormatDynamicAssumptions(slice), dimension, reason)
	}
	a.modeledOperation = true
	class := classify("the declaration formats its whole parameter into one hex string and returns it, " +
		"so each invocation takes Θ(1 + " + dimension.Symbol + ") under the standard fmt model")
	// The walk visits the return and the call after the declaration.
	a.statements[closing] = classify("the return hands back the formatted string the call built, Θ(1 + " +
		dimension.Symbol + ") under the standard fmt model")
	a.expressions[call] = classify("the call writes the hex digits of every one of the " + dimension.Symbol +
		" input bytes, Θ(1 + " + dimension.Symbol + ") under the standard fmt model")
	return class, true
}

// hexFormatDynamicAssumptions returns the preconditions of the dynamic-size
// bound as a fresh slice, so the declaration, its return and the call never
// share one.
func hexFormatDynamicAssumptions(slice bool) []string {
	assumptions := []string{hexFormatDynamicAssumption, hexFormatDynamicMaterializeAssumption}
	if slice {
		assumptions = append(assumptions, byteConversionShadow)
	}
	return append(assumptions, stringConversionShadow)
}

// classifyHexEncode records the conditional Θ(1 + n) bound of the one-argument
// encoding/hex.EncodeToString wrapper over a plain []byte parameter, whose byte
// length no source literal fixes. The declaration, the sole return and the call
// each get their own conditional Θ(1 + n), so no evidence slice, assumption
// slice or reason is shared between them.
func (a *analyzer) classifyHexEncode(closing *ast.ReturnStmt, call *ast.CallExpr,
	function *types.Func) (classification, bool) {
	dimension := bytesToStringDimension(function.Signature().Params().At(0))
	classify := func(reason string) classification {
		return conditionalLinear(hexEncodeEvidence(dimension), hexEncodeAssumptions(), dimension, reason)
	}
	a.modeledOperation = true
	class := classify("the declaration encodes its whole parameter into one hex string and returns it, " +
		"so each invocation takes Θ(1 + " + dimension.Symbol + ") under the standard encoding/hex model")
	// The walk visits the return and the call after the declaration.
	a.statements[closing] = classify("the return hands back the encoded string the call built, Θ(1 + " +
		dimension.Symbol + ") under the standard encoding/hex model")
	a.expressions[call] = classify("the call writes the hex digits of every one of the " + dimension.Symbol +
		" input bytes, Θ(1 + " + dimension.Symbol + ") under the standard encoding/hex model")
	return class, true
}

// classifyHexDecode records the conditional Θ(1 + n) bound of the one-argument
// encoding/hex.DecodeString wrapper over a plain string parameter, whose byte
// length no source literal fixes. The declaration, the sole return and the call
// each get their own conditional Θ(1 + n), so no evidence slice, assumption
// slice or reason is shared between them. The Θ term rests on the destination
// cost assumption, which no check in one file establishes for every input.
func (a *analyzer) classifyHexDecode(declaration *ast.FuncDecl, function *types.Func,
	closing *ast.ReturnStmt, call *ast.CallExpr) (classification, bool) {
	if !a.hexDecodeSignature(declaration, function) || !a.hexMemberCall(function, call, hexDecodeMember) {
		return classification{}, false
	}
	dimension := bytesToStringDimension(function.Signature().Params().At(0))
	classify := func(reason string) classification {
		return conditionalLinear(hexDecodeEvidence(dimension), hexDecodeAssumptions(dimension), dimension, reason)
	}
	a.modeledOperation = true
	class := classify("the declaration passes its whole parameter string to encoding/hex.DecodeString and " +
		"returns the bytes and the error the call produced, so each invocation takes Θ(1 + " +
		dimension.Symbol + ") under the standard encoding/hex model")
	// The walk visits the return and the call after the declaration.
	a.statements[closing] = classify("the return hands back the decoded bytes and the error the call built, Θ(1 + " +
		dimension.Symbol + ") under the standard encoding/hex model")
	a.expressions[call] = classify("the call prepares its destination and reads at most the " + dimension.Symbol +
		" input bytes, Θ(1 + " + dimension.Symbol + ") under the standard encoding/hex model")
	return class, true
}

// hexDecodeAssumptions returns the preconditions of the decoding bound as a
// fresh slice, so the declaration, its return and the call never share one. The
// byte shadow is stated because the first result spells []byte, the string
// shadow because the parameter and the size are spelled string, and the error
// shadow because the second result spells error. The destination assumption
// states the cost the Θ term charges over the prepared destination even when
// the call stops early, which no check in one file establishes.
func hexDecodeAssumptions(dimension Dimension) []string {
	return []string{
		hexDecodeAssumption,
		byteConversionShadow,
		stringConversionShadow,
		hexDecodeErrorShadow,
		hexDecodeDestinationAssumption(dimension.Symbol),
	}
}

// hexDecodeEvidence names what the decoding bound rests on: the parameter's byte
// length as the one size the call reads, the checker's verification of the
// predeclared names and of the qualifier binding, the destination the standard
// DecodeString prepares before it validates anything and the bounded work the
// model charges per prepared destination byte and per consumed input byte, the
// early stop an invalid or odd input allows, and the setup a call over an empty
// or one-byte string still pays. It claims no scan of every input byte, no value
// for the result, and no allocation, latency or space. It builds a fresh slice
// per call.
func hexDecodeEvidence(dimension Dimension) []string {
	return []string{
		"the parameter is one plain string whose length no source literal fixes, so the size the call reads " +
			"is " + dimension.Definition,
		"the checker verified the predeclared names in that spelling of the parameter type and of the two " +
			"results, the plain []byte and the universe's error",
		"the checker bound the qualifier of this selector to the package this file imports as " + hexEncodePath,
		"the call is one direct " + hexEncodePath + "." + hexDecodeMember + " call with exactly one argument, no " +
			"ellipsis, and the parameter itself by the checker's own object",
		"the standard DecodeString prepares a destination of floor(" + dimension.Symbol + "/2) bytes before it " +
			"validates any of the input, so the model charges that preparation over the full destination " +
			"length even when the call stops early",
		"the call consumes at most the " + dimension.Symbol + " input bytes and does bounded work per pair of " +
			"them, and it may stop early with a partial result and an error for invalid or odd input, so the " +
			"bound claims no scan of every input byte and no value for the result",
		"the model charges bounded work per prepared destination byte and per consumed input byte, so the total " +
			"work is linear in " + dimension.Symbol + " plus a fixed setup",
		"a call over an empty or a one-byte string still pays the call's setup, so the constant term covers the " +
			"empty case",
	}
}

// hexEncodeAssumptions returns the preconditions of the encoding/hex bound as a
// fresh slice, so the declaration, its return and the call never share one.
// The materialization precondition is the one the sized fmt form states: both
// bound a call whose result must fit the string representation. The byte shadow
// is stated because the []byte spelling names the element type, and the string
// shadow because the result is spelled string.
func hexEncodeAssumptions() []string {
	return []string{
		hexEncodeAssumption,
		hexFormatDynamicMaterializeAssumption,
		byteConversionShadow,
		stringConversionShadow,
	}
}

// hexEncodeEvidence names what the encoding/hex bound rests on: the parameter's
// byte length as the one size the call reads, the checker's verification of the
// predeclared names and of the qualifier binding, the two hex digits every
// input byte contributes and the lower bound their writing puts on the work,
// the bounded per-byte and per-digit work the model charges, and the setup a
// nil slice still pays. It builds a fresh slice per call.
func hexEncodeEvidence(dimension Dimension) []string {
	return []string{
		"the parameter is one plain []byte whose length no source literal fixes, so the size the call reads " +
			"is " + dimension.Definition,
		"the checker verified the predeclared names in that spelling of the parameter type",
		"the checker bound the qualifier of this selector to the package this file imports as " + hexEncodePath,
		"the call is one direct " + hexEncodePath + ".EncodeToString call with exactly one argument, no " +
			"ellipsis, and the parameter itself by the checker's own object",
		"EncodeToString writes exactly two hex digits for every input byte, counting the bytes of a " +
			"multi-byte rune separately rather than the rune itself, so the output holds twice the " +
			dimension.Symbol + " input bytes, and the work is bounded below by the cost of writing every " +
			"one of the digits of that output",
		"the model charges bounded work per input byte and per output digit, so the total work is linear in " +
			dimension.Symbol + " plus a fixed setup",
		"a nil slice still pays the call's setup, so the constant term covers the empty case",
	}
}

// hexFormatDynamicEvidence names what the dynamic-size bound rests on: the
// parameter's byte length as the one size the call reads, the checker's
// verification of the predeclared names in its spelling, the two hex digits
// every input byte contributes and the lower bound their writing puts on the
// work, the bounded per-byte and per-digit work the model charges, and the
// setup a nil slice or an empty string still pays. It builds a fresh slice
// per call.
func hexFormatDynamicEvidence(dimension Dimension, syntax string) []string {
	return []string{
		"the parameter is one " + syntax + " whose length no source literal fixes, so the size the call reads " +
			"is " + dimension.Definition,
		"the checker verified the predeclared names in that spelling of the parameter type",
		"the format literal decodes to exactly one %x or %X verb",
		"the argument is the parameter itself by the checker's own object, and a plain " + syntax +
			" spelling admits no user-defined method, so the verb never consults a custom Formatter, String or " +
			"Error method",
		"the verb writes exactly two hex digits for every input byte, counting the bytes of a multi-byte rune " +
			"separately rather than the rune itself, so the output holds twice the " + dimension.Symbol +
			" input bytes, and the work is bounded below by the cost of writing every one of the digits of " +
			"that output",
		"the model charges bounded work per input byte and per output digit, so the total work is linear in " +
			dimension.Symbol + " plus a fixed setup",
		"a nil slice or an empty string still pays the call's setup, so the constant term covers the empty case",
	}
}
