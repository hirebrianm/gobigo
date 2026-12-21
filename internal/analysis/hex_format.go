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

// composeHexFormat proves Θ(1) for one standard wrapper that formats a
// source-fixed byte array as hex:
//
//	func Hex(h [32]byte) string { return fmt.Sprintf("%x", h) }
//
// The length may be any nonnegative integer literal fixed in the source,
// including zero, and the format literal must decode to exactly %x or %X.
// The declaration must be a named, nonblank, free, non-generic function with
// one named nonblank [K]byte parameter — the checker must resolve it to an
// array of the predeclared byte — one unnamed predeclared string result, and
// a body of exactly one return of one direct fmt.Sprintf call with exactly
// two arguments and no ellipsis, passing the parameter itself by the
// checker's own object. Methods, named or aliased arrays, []byte, a shadowed
// byte, a named-constant length, conversions, other values, other verbs and
// any extra work stay outside the rule.
//
// The declaration, the sole return and the call each get their own
// classification, so no evidence slice, assumption slice or reason is shared
// between them. The bound is conditional on the standard fmt behavior the
// model assumes for the import it does not load, on the call completing
// successfully and materializing its result, and on neither predeclared
// type being shadowed elsewhere. It claims no allocation, no space and no budget
// certification.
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
	if !ok || !a.hexFormatSignature(declaration, function) || !a.hexFormatCall(function, call) {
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

// hexFormatSignature checks the free-function shape: non-generic,
// non-variadic, one named nonblank parameter of the [K]byte syntax with an
// integer-literal length, and one unnamed predeclared string result.
func (a *analyzer) hexFormatSignature(declaration *ast.FuncDecl, function *types.Func) bool {
	signature := function.Signature()
	params, results := declaration.Type.Params, declaration.Type.Results
	if signature.TypeParams().Len() != 0 || signature.Variadic() || signature.Recv() != nil ||
		signature.Params().Len() != 1 || signature.Results().Len() != 1 ||
		params == nil || len(params.List) != 1 ||
		len(params.List[0].Names) != 1 || params.List[0].Names[0].Name == "_" ||
		results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 ||
		!a.isPredeclared(results.List[0].Type, types.Typ[types.String]) {
		return false
	}
	return a.isPlainByteArray(params.List[0].Type)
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
