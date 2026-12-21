package analysis

import (
	"go/ast"
	gobconstant "go/constant"
	"go/token"
	"go/types"
)

// composeStringConcat proves a conditional bound for a declaration that joins
// string parameters into one result, in the one-input and the two-input form.
//
//	func Quote(s string) string { return "[" + s + "]" }
//	func Mark(s string) string { return s + "!" }
//	func Repeat(s string) string { return s + s }
//	func Join(n, m string) string { return m + "." + n }
//	func Dynamic(s, t string) string { return s + t + s }
//
// With one parameter, require either a nonempty fixed part or repeated
// use of the parameter. With two, require both parameters and assume the
// full result is materialized even if one input is empty.
//
// The two-input form also admits one leaf that is a direct call of a
// normalization helper this file already models, over one of the two parameters
// unchanged:
//
//	func Join(id, suffix string) string { return id + "." + clean(suffix) }
//
// That one call accounts for the parameter it hands over, so the other parameter
// must still appear raw. The bound keeps both byte lengths, because the helper's
// scans account for the whole normalized entry length, even though its result
// can be shorter than its input.
//
// Each input byte of a raw join appears at least once in the result. Its copies
// are bounded by its parameter's multiplicity times the maximum join depth, both
// fixed by the source. The normalized form claims no such thing for the bytes a
// helper may trim away. The model assumes successful construction and linear
// copying cost. Empty inputs still pay the fixed setup cost.
func (a *analyzer) composeStringConcat(declaration *ast.FuncDecl) (classification, bool) {
	if declaration == nil || declaration.Recv != nil || declaration.Body == nil ||
		declaration.Name.Name == "_" || declaration.Type.TypeParams != nil ||
		a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	first, second, closing, ok := a.concatShape(declaration)
	if !ok {
		return classification{}, false
	}
	facts, ok := a.concatLeaves(closing.Results[0], first, second)
	if !ok {
		return classification{}, false
	}
	// A second parameter makes this the pair form, proved over both byte
	// lengths; one parameter keeps the single-input proof below.
	if second != nil {
		// The tree must hold both inputs at least once each: an input the tree
		// never holds proves nothing about it. The one admitted helper call stands
		// for the parameter it hands over, so that parameter need not also appear
		// raw, while the other one must.
		normalizedFirst := facts.normalized != nil && facts.normalized.parameter == first
		normalizedSecond := facts.normalized != nil && facts.normalized.parameter == second
		if (facts.parameter < 1 && !normalizedFirst) || (facts.second < 1 && !normalizedSecond) {
			return classification{}, false
		}
		firstDimension, secondDimension := concatPairDimensions(first, second)
		// Each target gets its own classification, so no evidence slice, assumption
		// slice or reason is shared between the declaration and the return. The walk
		// visits the return after the declaration, so the memo is written here.
		if facts.normalized == nil {
			a.statements[closing] = conditionalSequential(
				concatPairEvidence(), concatPairAssumptions(),
				firstDimension, secondDimension, concatPairReturnReason(firstDimension, secondDimension))
			return conditionalSequential(
				concatPairEvidence(), concatPairAssumptions(),
				firstDimension, secondDimension, concatPairDeclarationReason(firstDimension, secondDimension)), true
		}
		// The raw input states the bytes the tree copies and the normalized one the
		// bytes the helper scans, so each names its own parameter's dimension: the
		// normalized one holds its own, the raw one the other. The bound keeps the
		// declared parameter order either way.
		raw, normalized := firstDimension, secondDimension
		if normalizedFirst {
			raw, normalized = secondDimension, firstDimension
		}
		a.statements[closing] = conditionalSequential(
			concatNormalizeEvidence(facts.normalized, raw, normalized),
			concatNormalizeAssumptions(facts.normalized.shape),
			firstDimension, secondDimension, concatNormalizeReturnReason(firstDimension, secondDimension))
		return conditionalSequential(
			concatNormalizeEvidence(facts.normalized, raw, normalized),
			concatNormalizeAssumptions(facts.normalized.shape),
			firstDimension, secondDimension, concatNormalizeDeclarationReason(firstDimension, secondDimension)), true
	}
	// The tree must hold the parameter once beside a positive fixed part, or
	// two or more times with or without fixed parts. A single occurrence whose
	// fixed parts are all empty is a no-op, and a tree that never holds the
	// parameter proves nothing about it.
	repeated := facts.parameter >= 2
	if !repeated && (facts.parameter != 1 || facts.parts < 1 || !facts.nonempty) {
		return classification{}, false
	}
	dimension := concatDimension(first)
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

// conditionalSequential builds the additive Θ(1 + first + second) bound of one
// target whose cost the rules proved only under the assumptions listed here. It
// states the Bound shape sequentialRanges gives, but conditional: the two byte
// lengths rest on the byte-copy cost model, so the certainty and the assumptions
// keep the bound from ever being established.
func conditionalSequential(evidence, assumptions []string, first, second Dimension, reason string) classification {
	return classification{
		bound: Bound{
			Kind:           Theta,
			Expression:     SequentialExpression(first.Symbol, second.Symbol),
			Growth:         GrowthSequentialRanges,
			Dimension:      first,
			InnerDimension: second,
			Certainty:      CertaintyConditional,
			Evidence:       evidence,
			Assumptions:    assumptions,
		},
		reason:      reason,
		assumptions: assumptions,
	}
}

// concatShape returns the one or two parameter objects and the sole return
// statement of a declaration the rule can read: a named nonblank free function
// with one or two named nonblank predeclared string parameters, grouped or
// separate, and one unnamed predeclared string result, whose whole body is one
// return of one expression. A receiver, a type parameter, a variadic field, an
// unnamed field, a blank parameter, a third parameter, a named or aliased or
// defined result, and any other body shape are each refused. No signature is
// admitted by alias and no method qualifies. The second object is nil when the
// declaration declares one parameter, which is what separates the two forms.
func (a *analyzer) concatShape(declaration *ast.FuncDecl) (*types.Var, *types.Var, *ast.ReturnStmt, bool) {
	params, results := declaration.Type.Params, declaration.Type.Results
	if params == nil || len(params.List) == 0 || results == nil || len(results.List) != 1 ||
		len(results.List[0].Names) != 0 ||
		!a.isPredeclared(results.List[0].Type, types.Typ[types.String]) {
		return nil, nil, nil, false
	}
	var parameters [2]*types.Var
	count := 0
	for _, field := range params.List {
		if !a.isPredeclared(field.Type, types.Typ[types.String]) {
			return nil, nil, nil, false
		}
		// An unnamed field declares no parameter the rule can name, so it is
		// refused here rather than left to fall short of a count.
		if len(field.Names) == 0 {
			return nil, nil, nil, false
		}
		for _, name := range field.Names {
			if count == len(parameters) || name.Name == "_" {
				return nil, nil, nil, false
			}
			// A grouped field is read per identifier through the checker's own
			// definition map, the object searchParameter returns for one name.
			variable, _ := a.evidence.defs[name].(*types.Var)
			if variable == nil {
				return nil, nil, nil, false
			}
			parameters[count], count = variable, count+1
		}
	}
	body := declaration.Body.List
	if len(body) != 1 {
		return nil, nil, nil, false
	}
	closing, ok := body[0].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return nil, nil, nil, false
	}
	return parameters[0], parameters[1], closing, true
}

// concatFacts counts what one + tree holds: the first parameter's occurrences,
// the second parameter's occurrences, both by the checker's variable identity,
// the fixed parts, whether at least one fixed part holds a byte, and the one
// modeled helper call the tree holds as a leaf. The counts name raw occurrences
// only, so the call is kept apart from them. The one-input form passes no second
// parameter, admits no call, and its counts stay zero.
type concatFacts struct {
	parameter  int
	second     int
	parts      int
	nonempty   bool
	normalized *concatNormalizedLeaf
}

// concatNormalizedLeaf is the one modeled helper call the two-input form admits
// as a leaf of its + tree.
type concatNormalizedLeaf struct {
	// callee is the checker's own function object of the direct call, and the key
	// of the index entry that proved the helper's body.
	callee *types.Func
	// parameter is the declaration's own parameter the call hands over, by the
	// checker's own object.
	parameter *types.Var
	// shape is the body the helper index holds for the callee, so the bound
	// carries exactly the assumptions of that helper.
	shape normalizeShape
}

// concatLeaves accepts a fixed tree of additions over the parameters,
// string literals and checked constants, plus in the two-input form one call of
// a helper this file models over one bare parameter. An absent second parameter
// must never match a leaf with no variable binding.
func (a *analyzer) concatLeaves(expr ast.Expr, first, second *types.Var) (concatFacts, bool) {
	node := ast.Unparen(expr)
	if binary, ok := node.(*ast.BinaryExpr); ok {
		if binary.Op != token.ADD {
			return concatFacts{}, false
		}
		left, ok := a.concatLeaves(binary.X, first, second)
		if !ok {
			return concatFacts{}, false
		}
		right, ok := a.concatLeaves(binary.Y, first, second)
		if !ok {
			return concatFacts{}, false
		}
		// One call is the whole admission, so a tree holding two is refused here,
		// where both sides are already in hand and no further walk is needed.
		if left.normalized != nil && right.normalized != nil {
			return concatFacts{}, false
		}
		normalized := left.normalized
		if normalized == nil {
			normalized = right.normalized
		}
		return concatFacts{
			parameter:  left.parameter + right.parameter,
			second:     left.second + right.second,
			parts:      left.parts + right.parts,
			nonempty:   left.nonempty || right.nonempty,
			normalized: normalized,
		}, true
	}
	object := a.objectOf(node)
	if first != nil && object == first {
		return concatFacts{parameter: 1}, true
	}
	if second != nil && object == second {
		return concatFacts{second: 1}, true
	}
	// A call leaf is admitted only where a second parameter gives the rule an
	// input the call can stand for. In the one-input form it falls through to the
	// fixed leaf check and is refused there.
	if second != nil {
		if call, ok := node.(*ast.CallExpr); ok {
			leaf, ok := a.concatNormalizedCall(call, first, second)
			if !ok {
				return concatFacts{}, false
			}
			return concatFacts{normalized: &leaf}, true
		}
	}
	value, ok := a.concatFixedValue(node)
	if !ok {
		return concatFacts{}, false
	}
	return concatFacts{parts: 1, nonempty: value != ""}, true
}

// concatNormalizedCall admits one call as a leaf of the two-input form: a direct
// identifier call of a helper this file already models, without an ellipsis,
// handing over one of the declaration's own two parameters by the checker's own
// object.
//
// A selector call, a call the checker resolved to anything but a function, a
// variable alias, a helper this file does not model, a chain through another
// helper and every transformed argument are refused, because the bound is stated
// in the bytes the declaration received and only the parameter's own object
// establishes that the helper normalizes those same bytes.
func (a *analyzer) concatNormalizedCall(call *ast.CallExpr,
	first, second *types.Var) (concatNormalizedLeaf, bool) {
	if call.Ellipsis.IsValid() || len(call.Args) != 1 {
		return concatNormalizedLeaf{}, false
	}
	identifier, ok := call.Fun.(*ast.Ident)
	if !ok {
		return concatNormalizedLeaf{}, false
	}
	callee, ok := a.evidence.object(identifier).(*types.Func)
	if !ok || callee == nil {
		return concatNormalizedLeaf{}, false
	}
	form, indexed := a.normalizeHelpers[callee]
	if !indexed {
		return concatNormalizedLeaf{}, false
	}
	// objectOf refuses every expression that is not a plain identifier, so one of
	// the two parameters' own objects alone establishes the unchanged argument.
	parameter := a.objectOf(call.Args[0])
	if parameter == nil || (parameter != first && parameter != second) {
		return concatNormalizedLeaf{}, false
	}
	return concatNormalizedLeaf{callee: callee, parameter: parameter, shape: form.shape}, true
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
	first, _ := StringByteSymbols(parameter.Name())
	return concatByteDimension(parameter, first)
}

// concatPairDimensions states the two parameters' byte lengths in the first two
// symbols the shared selection picks for the pair, in parameter order: the
// first parameter on Dimension, the second on InnerDimension, the order the QA
// byte-length check reads.
func concatPairDimensions(first, second *types.Var) (Dimension, Dimension) {
	symbols := NestedSymbols(first.Name(), second.Name())
	return concatByteDimension(first, symbols[0]), concatByteDimension(second, symbols[1])
}

// concatByteDimension states one parameter's byte length in the given symbol,
// in the exact "<symbol> = len(<name>) in bytes" form the QA byte-length check
// admits.
func concatByteDimension(parameter *types.Var, symbol string) Dimension {
	name := parameter.Name()
	return Dimension{Name: name, Symbol: symbol, Definition: symbol + " = len(" + name + ") in bytes"}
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

// concatPairMaterializeAssumption states the pair form's extra precondition:
// under the byte-copy model the materialization copies the full result even
// when either input is empty, so neither an empty input nor an empty fixed part
// makes the build cheaper than the full result's bytes.
const concatPairMaterializeAssumption = "the byte-copy model materializes the full result even when either input is empty"

// concatPairAssumptions returns the pair form's preconditions as a fresh slice,
// so the declaration and its return never share one.
func concatPairAssumptions() []string {
	return append(concatAssumptions(), concatPairMaterializeAssumption)
}

// concatPairEvidence names what the pair bound rests on: the source-fixed tree,
// its joins, each input's multiplicity and the maximum join depth, the copies
// the model makes of each operand at each join, the result's length over the
// two inputs, the lower bound the inputs' bytes supply, and the overhead an
// empty input still pays. It builds a fresh slice per call, so the declaration
// and its return never share one.
func concatPairEvidence() []string {
	return []string{
		"the source fixes the + tree and its joins, so the number of joins is source-fixed",
		"the byte-copy model makes at most one copy of each operand at each individual join",
		"each input appears in the tree at least once, so every byte of each input appears at least once in the result",
		"materializing those bytes is required, so the linear work is matched from below",
		"each occurrence's bytes are copied at most once per enclosing join, so the copies of each input byte are bounded by " +
			"its source-fixed multiplicity times the maximum join depth",
		"an empty input still pays the constant overhead of the joins, the copies and the return",
	}
}

func concatPairDeclarationReason(first, second Dimension) string {
	return "the declaration joins both string parameters into one result, " +
		"so each invocation takes Θ(" + SequentialExpression(first.Symbol, second.Symbol) + ") under the byte-copy model"
}

func concatPairReturnReason(first, second Dimension) string {
	return "the return hands back the concatenation the same source-fixed + tree built over both inputs, " +
		"Θ(" + SequentialExpression(first.Symbol, second.Symbol) + ") under the byte-copy model"
}

// concatNormalizeAssumptions returns the normalized pair form's preconditions as
// a fresh slice: the pair form's own, then exactly the two the helper's shape
// carries. The declaration and its return each get their own, so no slice is
// shared and the bound rests on the helper's own model of its scans.
func concatNormalizeAssumptions(shape normalizeShape) []string {
	return append(concatPairAssumptions(), normalizeShapeAssumptions(shape)...)
}

// concatNormalizeEvidence accounts for the scan of the original argument
// and the copy of the other input, even if normalization removes all text.
func concatNormalizeEvidence(leaf *concatNormalizedLeaf, raw, normalized Dimension) []string {
	// The shape the helper holds decides what this call brings with it, so the
	// statement of it stays short and the fixed suffix clause appears only for the
	// suffix shape.
	charges := "the helper's whole body is the chain of the two modeled scans over its own parameter"
	if leaf.shape == normalizeShapeSuffix {
		charges = "the helper's whole body is the case assignment, the fixed suffix assignment and the return " +
			"of its parameter"
	}
	evidence := []string{
		"the source fixes the + tree and its joins, so the number of joins is source-fixed",
		"the byte-copy model makes at most one copy of each operand at each individual join",
		"the source holds " + raw.Name + " itself in the tree at least once, so the full-result copy carries " +
			"every one of its bytes",
		"the call of " + leaf.callee.Name() + " resolves to a free function declaration this file already models, " +
			"and its one argument " + leaf.parameter.Name() + " is the declaration's own parameter by the " +
			"checker's own object and is passed unchanged",
		charges,
		normalized.Symbol + " is the normalized input's byte length on entry, before any operation removes a byte",
		"trimming only removes bytes. Lowercasing can change a rune's UTF-8 width, but each input " +
			"rune or invalid byte contributes a bounded number of bytes. The helper's output size is at most linear in " +
			normalized.Symbol,
		"the raw input's bytes are all copied into the result and the scans process the whole normalized entry " +
			"length, so the linear work is matched from below by both lengths",
		"the call earns no bound of its own: the scans it performs are charged once, inside this invocation and " +
			"the return that carries it",
		"the model makes no allocation promise",
		"an empty input still pays the constant overhead of the joins, the copies and the return",
	}
	return append(evidence, normalizeScanCostEvidence(normalized)...)
}

func concatNormalizeDeclarationReason(first, second Dimension) string {
	return "the declaration joins both string parameters into one result, one of them through the one modeled " +
		"normalization call the source holds, so each invocation takes Θ(" +
		SequentialExpression(first.Symbol, second.Symbol) + ") under the byte-copy model"
}

func concatNormalizeReturnReason(first, second Dimension) string {
	return "the return hands back the concatenation the same source-fixed + tree built over both inputs, one of " +
		"them normalized by the modeled helper call, Θ(" + SequentialExpression(first.Symbol, second.Symbol) +
		") under the byte-copy model"
}
