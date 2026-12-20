package analysis

import (
	"go/ast"
	gobconstant "go/constant"
	"go/token"
	"go/types"
)

// composeStringConcat proves a conditional Θ(1 + n) for a declaration that
// joins one string parameter with source-fixed string parts, or repeats that
// parameter a source-fixed number of times.
//
//	func Quote(s string) string { return "[" + s + "]" }
//	func Mark(s string) string { return s + "!" }
//	func Repeat(s string) string { return s + s }
//
// The + tree is fixed by the source: it holds the parameter exactly once, by
// the checker's own variable identity, beside one or more string literals or
// checked string constants of which at least one is non-empty, or it holds the
// parameter two or more times, with or without fixed parts. The source
// therefore fixes the number of joins, and the byte-copy cost model
// materializes the result with at most one copy of each operand per join. A
// single occurrence beside a positive fixed part runs n bytes of the input
// plus a positive source-fixed number of bytes, and materializing the
// non-empty dynamic part is required, so the linear work is matched from
// below. Two or more occurrences run a fixed number k >= 2 of copies of the
// input in the result plus zero or more fixed bytes: a nonempty input
// materializes at least its n bytes, and an empty input still pays the
// constant overhead of the joins, the copies and the return. The result holds
// k copies of the input, but each enclosing join copies its operands, so an
// occurrence's bytes are copied at most once per enclosing join and an input
// byte is copied at most k times the maximum join depth; the source fixes both
// k and the depth. The linear work is matched from below in every admitted
// shape.
//
// The bound is conditional on both a successful construction whose result the
// string representation can hold and the explicit byte-copy cost model. It
// claims no promise about the Go runtime: nothing here establishes how Go
// allocates, grows or reuses storage.
func (a *analyzer) composeStringConcat(declaration *ast.FuncDecl) (classification, bool) {
	if declaration == nil || declaration.Recv != nil || declaration.Body == nil ||
		declaration.Name.Name == "_" || declaration.Type.TypeParams != nil ||
		a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	parameter, closing, ok := a.concatShape(declaration)
	if !ok {
		return classification{}, false
	}
	facts, ok := a.concatLeaves(closing.Results[0], parameter)
	if !ok {
		return classification{}, false
	}
	// The tree must hold the parameter once beside a positive fixed part, or
	// two or more times with or without fixed parts. A single occurrence whose
	// fixed parts are all empty is a no-op, and a tree that never holds the
	// parameter proves nothing about it.
	repeated := facts.parameter >= 2
	if !repeated && (facts.parameter != 1 || facts.parts < 1 || !facts.nonempty) {
		return classification{}, false
	}
	dimension := concatDimension(parameter)
	// Each target gets its own classification, so no evidence slice, assumption
	// slice or reason is shared between the declaration and the return. The walk
	// visits the return after the declaration, so the memo is written here.
	a.statements[closing] = conditionalLinear(
		concatEvidence(dimension, repeated), concatAssumptions(), dimension,
		concatReturnReason(dimension, repeated))
	return conditionalLinear(
		concatEvidence(dimension, repeated), concatAssumptions(), dimension,
		concatDeclarationReason(dimension, repeated)), true
}

// concatShape returns the parameter object and the sole return statement of a
// declaration the rule can read: a named nonblank free function with exactly
// one named nonblank predeclared string parameter and one unnamed predeclared
// string result, whose whole body is one return of one expression. A receiver,
// a type parameter, a variadic field, a blank or unnamed parameter, a second
// parameter, a named or aliased or defined result, and any other body shape are
// each refused. No signature is admitted by alias and no method qualifies.
func (a *analyzer) concatShape(declaration *ast.FuncDecl) (*types.Var, *ast.ReturnStmt, bool) {
	params := declaration.Type.Params
	results := declaration.Type.Results
	if params == nil || len(params.List) != 1 {
		return nil, nil, false
	}
	field := params.List[0]
	if len(field.Names) != 1 || field.Names[0].Name == "_" ||
		!a.isPredeclared(field.Type, types.Typ[types.String]) {
		return nil, nil, false
	}
	parameter, ok := a.searchParameter(field)
	if !ok {
		return nil, nil, false
	}
	if results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 ||
		!a.isPredeclared(results.List[0].Type, types.Typ[types.String]) {
		return nil, nil, false
	}
	body := declaration.Body.List
	if len(body) != 1 {
		return nil, nil, false
	}
	closing, ok := body[0].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return nil, nil, false
	}
	return parameter, closing, true
}

// concatFacts counts what one + tree holds: the parameter's occurrences by the
// checker's variable identity, the fixed parts, and whether at least one fixed
// part holds a byte.
type concatFacts struct {
	parameter int
	parts     int
	nonempty  bool
}

// concatLeaves walks one + tree and counts its leaves. Parentheses are
// transparent on both sides of every join. A leaf is either the parameter,
// matched by the checker's object and not by spelling, or a fixed part: a
// string literal, or an identifier the checker resolved to a checked constant
// of untyped string or of the identical predeclared string type, an alias of
// it included. A rune, a call, a conversion, an index, a variable, a constant
// of another type and every other form is refused, which is what keeps hidden
// work out of the tree. The joins are source-fixed operations; the count
// records every occurrence of the parameter, so a repeated tree is counted as
// fixed joins and never as a loop over the data.
func (a *analyzer) concatLeaves(expr ast.Expr, parameter *types.Var) (concatFacts, bool) {
	node := ast.Unparen(expr)
	if binary, ok := node.(*ast.BinaryExpr); ok {
		if binary.Op != token.ADD {
			return concatFacts{}, false
		}
		left, ok := a.concatLeaves(binary.X, parameter)
		if !ok {
			return concatFacts{}, false
		}
		right, ok := a.concatLeaves(binary.Y, parameter)
		if !ok {
			return concatFacts{}, false
		}
		return concatFacts{
			parameter: left.parameter + right.parameter,
			parts:     left.parts + right.parts,
			nonempty:  left.nonempty || right.nonempty,
		}, true
	}
	if a.objectOf(node) == parameter {
		return concatFacts{parameter: 1}, true
	}
	value, ok := a.concatFixedValue(node)
	if !ok {
		return concatFacts{}, false
	}
	return concatFacts{parts: 1, nonempty: value != ""}, true
}

// concatFixedValue returns the value of one fixed leaf. A string literal
// contributes its recorded value; an identifier must denote a checked constant
// whose own type is untyped string or the identical predeclared string type,
// an alias of it included, and whose value is a string. An invalid constant
// object, a constant of another type and every non-literal form are refused.
func (a *analyzer) concatFixedValue(expr ast.Expr) (string, bool) {
	var value gobconstant.Value
	switch node := expr.(type) {
	case *ast.BasicLit:
		if node.Kind != token.STRING {
			return "", false
		}
		value = a.evidence.types[expr].Value
	case *ast.Ident:
		object, ok := a.evidence.object(node).(*types.Const)
		if !ok {
			return "", false
		}
		typ := types.Unalias(object.Type())
		if !types.Identical(typ, types.Typ[types.String]) &&
			!types.Identical(typ, types.Typ[types.UntypedString]) {
			return "", false
		}
		value = object.Val()
	default:
		return "", false
	}
	if value == nil || value.Kind() != gobconstant.String {
		return "", false
	}
	return gobconstant.StringVal(value), true
}

// concatDimension states the parameter's byte length in the first symbol the
// closed byte-length set offers for its name, the same choice the string range
// rule makes and the QA byte-length check admits.
func concatDimension(parameter *types.Var) Dimension {
	name := parameter.Name()
	first, _ := StringByteSymbols(name)
	return Dimension{Name: name, Symbol: first, Definition: first + " = len(" + name + ") in bytes"}
}

// concatBuildAssumption states the first precondition of the bound: the
// concatenation must actually build, and its result must fit the string
// representation. No check in one file establishes that for every input.
const concatBuildAssumption = "the concatenation completes successfully and its result is representable, " +
	"so the bound covers a successful build and no failure path"

// concatCopyAssumption states the second precondition, the explicit cost model
// the bound rests on: materializing the result copies bytes, and the work is
// linear in the number of bytes copied. It is a model the bound names, not a
// promise about the Go runtime, and it claims no guarantee about how Go
// allocates, grows or reuses storage.
const concatCopyAssumption = "the byte-copy cost model materializes the result with work linear in the " +
	"number of bytes copied, and claims no guarantee about Go allocation or run-time behavior"

// concatAssumptions returns the pair of preconditions as a fresh slice, so the
// declaration and its return never share one.
func concatAssumptions() []string {
	return []string{concatBuildAssumption, concatCopyAssumption}
}

// concatEvidence names what either target's bound rests on: the source-fixed
// tree and its joins, the copies the model makes of each operand at each join,
// the result's length over the input, the lower bound the dynamic part
// supplies, and the overhead an empty input still pays. A repeated tree states
// the fixed copies the source holds instead of the single occurrence's
// positive fixed part, and claims no positive constant byte of its own. It
// builds a fresh slice per call, so the declaration and its return never share
// one.
func concatEvidence(dimension Dimension, repeated bool) []string {
	if repeated {
		return []string{
			"the source fixes the + tree and its joins, so the number of joins is source-fixed",
			"the byte-copy model makes at most one copy of each operand at each individual join",
			"the result holds a fixed number of copies of the input, at least two, " +
				"plus zero or more fixed bytes",
			"for nonempty input the model materializes at least " + dimension.Symbol +
				" input bytes, so the linear work is matched from below",
			"each occurrence's bytes are copied at most once per enclosing join, so the copies of " +
				"each input byte are bounded by the number of occurrences times the maximum join " +
				"depth, both source-fixed",
			"an empty input still pays the constant overhead of the joins, the copies and the return",
		}
	}
	return []string{
		"the source fixes the + tree and its joins, so the number of joins is source-fixed",
		"the byte-copy model makes at most one copy of each operand at each individual join",
		"the result is " + dimension.Symbol + " input bytes plus a positive source-fixed number of bytes",
		"materializing those bytes is required, so the linear work is matched from below",
		"an empty input still pays the constant overhead of the joins, the copies and the return",
	}
}

func concatDeclarationReason(dimension Dimension, repeated bool) string {
	if repeated {
		return "the declaration repeats the string parameter a source-fixed number of times, at least twice, " +
			"with or without fixed parts into one result, so each invocation takes Θ(1 + " +
			dimension.Symbol + ") under the byte-copy model"
	}
	return "the declaration joins the string parameter with source-fixed parts into one result, " +
		"so each invocation takes Θ(1 + " + dimension.Symbol + ") under the byte-copy model"
}

func concatReturnReason(dimension Dimension, repeated bool) string {
	if repeated {
		return "the return hands back the concatenation the same source-fixed repeated + tree built, " +
			"Θ(1 + " + dimension.Symbol + ") under the byte-copy model"
	}
	return "the return hands back the concatenation the same source-fixed + tree built, " +
		"Θ(1 + " + dimension.Symbol + ") under the byte-copy model"
}
