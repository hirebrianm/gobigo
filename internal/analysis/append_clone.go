package analysis

import (
	"go/ast"
	"go/types"
)

// appendBuiltinAssumption states that the call the shape spells is the
// language's own append: a sibling file of the same package could declare a
// function of the same name, which this analysis cannot read.
const appendBuiltinAssumption = "append resolves to the built-in"

// appendCopyAssumption states the precondition of the bound: the append must
// run to completion and its result must be representable, and the explicit
// byte-copy model charges the allocation and copy work linear in the bytes
// copied. No check in one file establishes the first half for every input, and
// the second half is a model the bound names, not a promise about the Go
// runtime.
const appendCopyAssumption = "the append completes successfully and its result is representable, " +
	"and the byte-copy cost model charges the allocation and copy work linear in the bytes copied, " +
	"claiming no guarantee about Go allocation or run-time behavior"

// appendCloneAssumptions returns the preconditions of the bound as a fresh
// slice, so the declaration, its return and the call never share one. The nil
// shadow qualifies only the []byte(nil) form, which reads the predeclared nil,
// and the string shadow only the string input, whose spelling the source names
// as the parameter's own type.
func appendCloneAssumptions(nilForm, stringForm bool) []string {
	assumptions := []string{appendBuiltinAssumption, byteConversionShadow}
	if stringForm {
		assumptions = append(assumptions, stringConversionShadow)
	}
	if nilForm {
		assumptions = append(assumptions, nilShadowAssumption)
	}
	return append(assumptions, appendCopyAssumption)
}

// composeAppendClone classifies the snapshot-copy shape of one plain []byte or
// one plain predeclared string parameter: a non-generic free function whose
// single statement returns one append that spreads the parameter into a fresh
// destination spelled either as the conversion []byte(nil) of the predeclared
// nil or as the empty literal []byte{}.
//
//	func Snapshot(data []byte) []byte { return append([]byte(nil), data...) }
//	func Seed(data []byte) []byte     { return append([]byte{}, data...) }
//	func Copy(s string) []byte        { return append([]byte(nil), s...) }
//
// Both destination forms start at zero length and zero capacity, so the call
// copies the parameter's bytes into the storage the append builds. Go's append
// special case spreads the bytes of a string operand with no rune
// decoding, so the string form copies arbitrary bytes, including any invalid
// UTF-8. The bound is the conditional Θ(1 + n) of the byte-copy model: the
// fixed setup an empty input still pays, then one Θ(1) unit for every input
// byte. The declaration, the sole return and the append call each get their own
// classification, so no evidence slice, assumption slice or reason is shared
// between them.
//
// The rule refuses a preexisting destination, a parameter type the source does
// not spell as the plain []byte or the predeclared string, a conversion of the
// parameter, extra work, a shadowed built-in and any declaration the checker
// reported a problem in. It claims no exact capacity, no allocation count, no
// space, no promise about whether either form's result is nil and nothing
// about any modeled import.
func (a *analyzer) composeAppendClone(declaration *ast.FuncDecl) (classification, bool) {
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
	if !ok || !a.builtinCall(call, "append") {
		return classification{}, false
	}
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
	if len(field.Names) != 1 || field.Names[0].Name == "_" {
		return classification{}, false
	}
	plain := a.isPlainByteSlice(field.Type)
	// Go also permits append(dst, s...) for a byte slice dst and a string s.
	stringForm := !plain && a.isPredeclared(field.Type, types.Typ[types.String])
	if !plain && !stringForm {
		return classification{}, false
	}
	// The second argument is the parameter itself by the checker's own object,
	// spread into the destination, and never a name another object answers to.
	parameter := signature.Params().At(0)
	if !call.Ellipsis.IsValid() || len(call.Args) != 2 || a.objectOf(call.Args[1]) != parameter {
		return classification{}, false
	}
	// The first argument is one of the two fresh destinations, so no preexisting
	// storage can pass for them.
	nilForm, ok := a.appendCloneDestination(call.Args[0])
	if !ok {
		return classification{}, false
	}
	dimension := bytesToStringDimension(parameter)
	input := "byte slice parameter"
	if stringForm {
		input = "string parameter"
	}
	classify := func(reason string) classification {
		return conditionalLinear(appendCloneEvidence(dimension, stringForm),
			appendCloneAssumptions(nilForm, stringForm), dimension, reason)
	}
	class := classify("the declaration copies its whole " + input + " into one fresh slice and returns it, " +
		"so each invocation takes Θ(1 + " + dimension.Symbol + ") under the byte-copy model")
	// The walk visits the return and the call after the declaration.
	a.statements[closing] = classify("the return hands back the fresh slice the append built, Θ(1 + " +
		dimension.Symbol + ") under the byte-copy model")
	a.expressions[call] = classify("building the result copies all " + dimension.Symbol +
		" input bytes into the fresh destination, Θ(1 + " + dimension.Symbol + ") under the byte-copy model")
	return class, true
}

// appendCloneDestination reports whether the first argument is one of the two
// fresh destinations the rule admits, and reports which: the conversion of the
// sole predeclared nil to a plain []byte, or the empty plain []byte literal. A
// conversion whose argument is anything else, a literal that already holds
// elements, a named or aliased destination and any other expression are all
// refused.
func (a *analyzer) appendCloneDestination(argument ast.Expr) (nilForm, ok bool) {
	switch destination := argument.(type) {
	case *ast.CallExpr:
		// A conversion, not a call: its function is the literal []byte syntax.
		target, isArray := destination.Fun.(*ast.ArrayType)
		if !isArray || destination.Ellipsis.IsValid() || len(destination.Args) != 1 {
			return false, false
		}
		if !a.isPlainByteSlice(target) || !a.isNilLiteral(destination.Args[0]) {
			return false, false
		}
		return true, true
	case *ast.CompositeLit:
		if len(destination.Elts) != 0 || !a.isPlainByteSlice(destination.Type) {
			return false, false
		}
		return false, true
	default:
		return false, false
	}
}

// appendCloneEvidence names what the bound rests on: the source-fixed shape,
// the zero start both destination forms share, the linear allocation and copy
// charge the byte-copy model makes when the parameter holds bytes, and the
// constant setup an empty parameter still pays. The string input adds the Go
// property that append spreads its bytes without decoding runes, and drops the
// nil word a string parameter cannot take. It builds a fresh slice per call,
// so the declaration, its return and the call never share one.
func appendCloneEvidence(dimension Dimension, stringForm bool) []string {
	parameter, empty := "the byte slice parameter itself", "an empty or nil parameter"
	if stringForm {
		parameter, empty = "the string parameter itself", "an empty parameter"
	}
	evidence := []string{
		"the source is one append that spreads " + parameter + " into a fresh destination " +
			"spelled []byte(nil) or []byte{}",
	}
	if stringForm {
		evidence = append(evidence, "append spreads a string operand one byte at a time and no rune decoding runs, "+
			"so the arbitrary bytes of the parameter, including any invalid UTF-8, are copied into the destination")
	}
	return append(evidence,
		"both destination forms start at zero length and zero capacity, so a parameter of "+dimension.Symbol+" bytes "+
			"has exactly those "+dimension.Symbol+" bytes copied into the storage the append builds and nothing else",
		"the byte-copy model charges work linear in the bytes copied only when the append completes successfully, "+
			"so one invocation costs Θ(1 + "+dimension.Symbol+") where "+dimension.Definition,
		empty+" still pays the constant setup of the call and of the fresh destination")
}
