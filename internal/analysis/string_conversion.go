package analysis

import (
	"go/ast"
	"go/types"
)

// Unchecked files can shadow the conversion target.
const stringConversionShadow = "no unchecked source shadows the predeclared type string"

// Unchecked files can shadow the conversion source type as well.
const byteConversionShadow = "no unchecked source shadows the predeclared type byte"

// bytesConversionMaterializeAssumption states the precondition of the byte
// bound: the conversion must run to completion and materialize its result. No
// check in one file establishes that for every input.
const bytesConversionMaterializeAssumption = "the conversion completes successfully and materializes its result, " +
	"so the bound covers a successful materialization and no failure path"

// A direct conversion of an existing string copies its fixed-size descriptor.
// The same single-return shape over one []byte parameter materializes the
// bytes instead; composeBytesToStringConversion classifies that variant after
// the shared walk matches the conversion to its exact input. The reverse shape
// converts one string parameter to a plain []byte; there the conversion target
// is the literal []byte syntax rather than a name, so the shared walk routes it
// to composeStringToBytesConversion.
func (a *analyzer) composeStringConversion(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil || len(declaration.Body.List) != 1 {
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
	// The reverse direction's conversion target is the literal []byte syntax, an
	// ast.ArrayType, not a predeclared name, so it cannot be the string target the
	// shared checks below resolve. Route it to its own check before those run.
	if _, isArray := call.Fun.(*ast.ArrayType); isArray {
		return a.composeStringToBytesConversion(declaration, closing, call, function)
	}
	if !a.stringConversionSignature(declaration, function) {
		return classification{}, false
	}
	// Match the exact input first; its underlying type then distinguishes a
	// string-backed input from literal []byte syntax.
	variable := a.stringConversionVariable(function, call)
	if variable == nil {
		return classification{}, false
	}
	if underlyingOf(variable.Type()) == types.Typ[types.String] {
		// Each target gets its own classification, so no evidence slice or reason is
		// shared between the declaration, the return and the conversion.
		classify := func(reason string) classification {
			return conditionalConstant([]string{
				"the expression is one direct string conversion of the receiver or parameter itself",
				"the checker resolved that conversion to the predeclared string type",
				"the conversion copies a fixed-size descriptor without traversing the bytes",
			}, []string{stringConversionShadow}, reason)
		}
		class := classify("each invocation converts and returns one existing string")
		// The walk visits the return and the call after the declaration.
		a.statements[closing] = classify("the return passes a fixed-size string descriptor")
		a.expressions[call] = classify("converting the string value reuses its bytes")
		return class, true
	}
	return a.composeBytesToStringConversion(declaration, closing, call, variable)
}

// Only a single receiver or parameter can supply the returned string.
func (a *analyzer) stringConversionSignature(declaration *ast.FuncDecl, function *types.Func) bool {
	signature := function.Signature()
	results := declaration.Type.Results
	if signature.TypeParams().Len() != 0 || signature.Variadic() || signature.Results().Len() != 1 ||
		results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 ||
		!a.isPredeclared(results.List[0].Type, types.Typ[types.String]) {
		return false
	}
	if signature.Recv() != nil {
		return declaration.Recv != nil && len(declaration.Recv.List) == 1 &&
			len(declaration.Recv.List[0].Names) == 1 && signature.Params().Len() == 0 &&
			a.namedStringReceiver(function)
	}
	return signature.Params().Len() == 1 && signature.Params().At(0).Name() != ""
}

// Check ownership and genericity here. The caller verifies the underlying type.
func (a *analyzer) namedStringReceiver(function *types.Func) bool {
	receiver := types.Unalias(function.Signature().Recv().Type())
	named, ok := receiver.(*types.Named)
	return ok && named.Obj().Pkg() == function.Pkg() && named.TypeParams().Len() == 0
}

// The conversion must read exactly the input that the signature identified.
func (a *analyzer) stringConversionVariable(function *types.Func, call *ast.CallExpr) *types.Var {
	if call.Ellipsis.IsValid() || len(call.Args) != 1 {
		return nil
	}
	target, ok := call.Fun.(*ast.Ident)
	if !ok || !a.evidence.isConversion(target) || !a.isPredeclared(target, types.Typ[types.String]) {
		return nil
	}
	argument, ok := call.Args[0].(*ast.Ident)
	if !ok {
		return nil
	}
	variable := a.objectOf(argument)
	signature := function.Signature()
	input := signature.Recv()
	if input == nil {
		input = signature.Params().At(0)
	}
	if variable == nil || variable != input {
		return nil
	}
	return variable
}

// composeBytesToStringConversion classifies the byte variant of the same
// single-return shape, after composeStringConversion has matched the sole
// return to one direct conversion of the exact input that the signature
// identified. The byte rule admits only the literal []byte syntax on a
// nonblank free function: it refuses a receiver, a blank declaration or
// parameter name, a parameter field that does not hold exactly one name, and
// a defined or aliased slice, []rune and []uint8.
//
//	func Text(b []byte) string { return string(b) }
//
// The declaration, the sole return and the conversion each get their own
// classification, so no evidence slice, assumption slice or reason is shared
// between them. Go preserves every input byte in the new string, so the byte
// content survives even invalid UTF-8 and no rune decoding runs; the byte-copy
// model charges the copy only when the result materializes. The bound is
// conditional on that successful materialization and the explicit cost model,
// and it states the unchecked shadowing of both predeclared types. It claims
// no rune decoding, no allocation guarantee, no space and no budget
// certification.
func (a *analyzer) composeBytesToStringConversion(declaration *ast.FuncDecl, closing *ast.ReturnStmt,
	call *ast.CallExpr, variable *types.Var) (classification, bool) {
	if declaration.Recv != nil || declaration.Name.Name == "_" {
		return classification{}, false
	}
	params := declaration.Type.Params
	if params == nil || len(params.List) != 1 {
		return classification{}, false
	}
	field := params.List[0]
	if len(field.Names) != 1 || field.Names[0].Name == "_" || !a.isPlainByteSlice(field.Type) {
		return classification{}, false
	}
	dimension := bytesToStringDimension(variable)
	classify := func(reason string) classification {
		return conditionalLinear(bytesToStringEvidence(dimension), bytesToStringAssumptions(), dimension, reason)
	}
	class := classify("the declaration converts its whole byte slice parameter into one new string and returns it, " +
		"so each invocation takes Θ(1 + " + dimension.Symbol + ") under the byte-copy model")
	// The walk visits the return and the call after the declaration.
	a.statements[closing] = classify("the return hands back the materialized string the conversion built, Θ(1 + " +
		dimension.Symbol + ") under the byte-copy model")
	a.expressions[call] = classify("materializing the result copies all " + dimension.Symbol +
		" input bytes into the new string, Θ(1 + " + dimension.Symbol + ") under the byte-copy model")
	return class, true
}

// composeStringToBytesConversion classifies the reverse of the byte variant: a
// non-generic free function whose one statement converts its single named
// predeclared string parameter to an unnamed plain []byte result and returns it.
// The conversion target is the literal []byte syntax, an ast.ArrayType with a nil
// Len, so composeStringConversion routes it here once the shared walk has matched
// the sole return to a conversion call. The declaration, the return and the
// conversion each get their own classification, so no evidence slice, assumption
// slice or reason is shared between them.
//
//	func Bytes(s string) []byte { return []byte(s) }
//
// Go preserves every input byte in the new slice, so the byte content survives
// even invalid UTF-8 and no rune decoding runs; the byte-copy model charges the
// copy only when the result materializes. The bound is conditional on that
// successful materialization and the explicit cost model, and it states the
// unchecked shadowing of both predeclared types. It claims no rune decoding, no
// allocation guarantee, no space and no budget certification.
func (a *analyzer) composeStringToBytesConversion(declaration *ast.FuncDecl, closing *ast.ReturnStmt,
	call *ast.CallExpr, function *types.Func) (classification, bool) {
	if declaration.Recv != nil || declaration.Name.Name == "_" {
		return classification{}, false
	}
	signature := function.Signature()
	results := declaration.Type.Results
	params := declaration.Type.Params
	if signature.TypeParams().Len() != 0 || signature.Variadic() || signature.Recv() != nil ||
		signature.Params().Len() != 1 || signature.Results().Len() != 1 ||
		results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 ||
		!a.isPlainByteSlice(results.List[0].Type) {
		return classification{}, false
	}
	if params == nil || len(params.List) != 1 {
		return classification{}, false
	}
	field := params.List[0]
	if len(field.Names) != 1 || field.Names[0].Name == "_" ||
		!a.isPredeclared(field.Type, types.Typ[types.String]) {
		return classification{}, false
	}
	// The conversion target is the literal []byte syntax, resolved by the checker
	// to a plain slice of the predeclared byte.
	target, ok := call.Fun.(*ast.ArrayType)
	if !ok || target.Len != nil || !a.isPlainByteSlice(target) {
		return classification{}, false
	}
	// One direct conversion of exactly that parameter.
	if call.Ellipsis.IsValid() || len(call.Args) != 1 {
		return classification{}, false
	}
	argument, ok := call.Args[0].(*ast.Ident)
	if !ok {
		return classification{}, false
	}
	parameter := signature.Params().At(0)
	if a.objectOf(argument) != parameter {
		return classification{}, false
	}
	dimension := bytesToStringDimension(parameter)
	classify := func(reason string) classification {
		return conditionalLinear(stringToBytesEvidence(dimension), bytesToStringAssumptions(), dimension, reason)
	}
	class := classify("the declaration converts its whole string parameter into one new byte slice and returns it, " +
		"so each invocation takes Θ(1 + " + dimension.Symbol + ") under the byte-copy model")
	// The walk visits the return and the call after the declaration.
	a.statements[closing] = classify("the return hands back the materialized byte slice the conversion built, Θ(1 + " +
		dimension.Symbol + ") under the byte-copy model")
	a.expressions[call] = classify("materializing the result copies all " + dimension.Symbol +
		" input bytes into the new slice, Θ(1 + " + dimension.Symbol + ") under the byte-copy model")
	return class, true
}

// bytesToStringDimension states the parameter's byte length in the first
// symbol the closed byte-length set offers for its name, the same choice the
// string range and concatenation rules make and the QA byte-length check
// admits.
func bytesToStringDimension(parameter *types.Var) Dimension {
	first, _ := StringByteSymbols(parameter.Name())
	return byteLengthDimension(parameter, first)
}

// bytesToStringAssumptions returns the preconditions of the bound as a fresh
// slice, so the declaration, its return and the conversion never share one.
func bytesToStringAssumptions() []string {
	return []string{
		bytesConversionMaterializeAssumption,
		concatCopyAssumption,
		stringConversionShadow,
		byteConversionShadow,
	}
}

// bytesToStringEvidence names what the bound rests on: the source-fixed shape,
// the checker's resolution of the conversion, the Go property that the byte
// content survives without rune decoding, the linear byte-copy charge the
// model makes when the result materializes, and the conversion overhead that
// an empty input still pays. It builds a fresh slice per call.
func bytesToStringEvidence(dimension Dimension) []string {
	return []string{
		"the source is one direct conversion of the byte slice parameter itself, returned whole",
		"the checker resolved that conversion to the predeclared string type",
		"Go preserves every input byte in the converted string, so the byte content survives even invalid UTF-8 and no rune decoding runs",
		"the byte-copy model charges work linear in the bytes copied only when the result materializes, " +
			"so the conversion costs Θ(1 + " + dimension.Symbol + ") where " + dimension.Definition,
		"an empty input still pays the constant overhead of the conversion",
	}
}

// stringToBytesEvidence names what the reverse direction's bound rests on: the
// source-fixed shape, the checker's resolution of the conversion, the Go
// property that the byte content survives without rune decoding, the linear
// byte-copy charge the model makes when the result materializes, and the
// conversion overhead that an empty input still pays. It builds a fresh slice
// per call, so the declaration, its return and the conversion never share one.
func stringToBytesEvidence(dimension Dimension) []string {
	return []string{
		"the source is one direct conversion of the string parameter itself, returned whole",
		"the checker resolved that conversion to a slice of the predeclared byte",
		"Go preserves every input byte in the converted slice, so the byte content survives even invalid UTF-8 and no rune decoding runs",
		"the byte-copy model charges work linear in the bytes copied only when the result materializes, " +
			"so the conversion costs Θ(1 + " + dimension.Symbol + ") where " + dimension.Definition,
		"an empty input still pays the constant overhead of the conversion",
	}
}
