package analysis

import (
	"go/ast"
	"go/types"
)

// composeSliceLiteral proves a conditional Θ(1) for a declaration whose whole
// body is one return of a positional []string literal fixed by the source.
//
//	func Words() []string { return []string{"a", "b"} }
//	func Echo(s string) []string { return []string{s, "!"} }
//
// The literal holds a source-fixed number of elements, each a checked string
// literal, a checked string constant or one of the declaration's own string
// parameters, matched by the checker's own variable identity and never by
// spelling. Forming it copies one fixed-size string descriptor per element
// without scanning any string's bytes, and the return copies the one slice
// descriptor, so the work stays constant even when the literal holds no
// elements and pays only the fixed setup.
//
// With exactly one string parameter, an element may instead be a + tree over
// it that the single-input rule of string_concat.go admits:
//
//	func Labels(symbol string) []string { return []string{"count", symbol, "each " + symbol + " steps"} }
//
// Such a literal reports a conditional Θ(1 + the parameter's byte length)
// instead, under the byte-copy model and the same fixed setup and slot cost.
//
// With exactly two string parameters, an element may instead be a + tree over
// them, and both parameters must be copied by those trees at least once:
//
//	func Nested(first, second string) []string { return []string{"first " + first, "mix " + second + first, second} }
//
// Such a literal reports a conditional Θ(1 + the two byte lengths summed)
// instead, under the pair rule of string_concat.go and the same fixed setup and
// slot cost.
//
// The bound is conditional on the construction succeeding and on the explicit
// cost model sliceLiteralAssumption names. It claims no promise about the Go
// runtime: nothing here establishes how Go allocates, grows or reuses storage,
// and no guarantee is made about the heap or the capacity of the result.
func (a *analyzer) composeSliceLiteral(declaration *ast.FuncDecl) (classification, bool) {
	if declaration == nil || declaration.Recv != nil || declaration.Body == nil ||
		declaration.Name.Name == "_" || declaration.Type.TypeParams != nil ||
		a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	if _, ok := a.evidence.defs[declaration.Name].(*types.Func); !ok {
		return classification{}, false
	}
	parameters, closing, ok := a.sliceLiteralShape(declaration)
	if !ok {
		return classification{}, false
	}
	literal, ok := ast.Unparen(closing.Results[0]).(*ast.CompositeLit)
	if !ok || !a.isSliceLiteralType(literal.Type) {
		return classification{}, false
	}
	copies, ok := a.sliceLiteralElements(literal, parameters)
	if !ok {
		return classification{}, false
	}
	if !copies.tree {
		// Only fixed leaves and parameter descriptors remain.
		a.statements[closing] = sliceLiteralCost()
		return sliceLiteralCost(), true
	}
	// Each target builds its own classification, so no evidence or assumption
	// slice is shared between the declaration and its return, and the memo is
	// written here because the walk visits the return after the declaration.
	switch len(parameters) {
	case 1:
		dimension := concatDimension(parameters[0])
		a.statements[closing] = conditionalLinear(sliceConcatEvidence(dimension), sliceConcatAssumptions(),
			dimension, sliceConcatReturnReason(dimension))
		return conditionalLinear(sliceConcatEvidence(dimension), sliceConcatAssumptions(),
			dimension, sliceConcatDeclarationReason(dimension)), true
	case 2:
		// Both inputs must be copied by the trees themselves: a bare parameter is
		// a descriptor read, so it never carries a byte into the result.
		if !copies.first || !copies.second {
			return classification{}, false
		}
		first, second := concatPairDimensions(parameters[0], parameters[1])
		a.statements[closing] = conditionalSequential(sliceConcatPairEvidence(), sliceConcatPairAssumptions(),
			first, second, sliceConcatPairReturnReason(first, second))
		return conditionalSequential(sliceConcatPairEvidence(), sliceConcatPairAssumptions(),
			first, second, sliceConcatPairDeclarationReason(first, second)), true
	}
	return classification{}, false
}

// sliceLiteralShape returns the declaration's parameter objects in declaration
// order and the sole return of a declaration the rule can read: a named nonblank
// free function whose every parameter is a named nonblank predeclared string
// spelling, and whose result is one unnamed exact []string spelling, with a whole
// body of one return of one expression. Anything else is refused. A grouped field
// is walked per identifier, so the order the pair form states its dimensions in
// survives, and each object is the checker's own, so identity decides what a
// name denotes.
func (a *analyzer) sliceLiteralShape(declaration *ast.FuncDecl) ([]*types.Var, *ast.ReturnStmt, bool) {
	results := declaration.Type.Results
	if results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 ||
		!a.isSliceLiteralType(results.List[0].Type) {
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
	var parameters []*types.Var
	if declaration.Type.Params != nil {
		for _, field := range declaration.Type.Params.List {
			// A variadic field is refused here as well: its type is an
			// ellipsis, which isPredeclared will not read as an ident.
			if len(field.Names) == 0 || !a.isPredeclared(field.Type, types.Typ[types.String]) {
				return nil, nil, false
			}
			for _, name := range field.Names {
				if name.Name == "_" {
					return nil, nil, false
				}
				variable, ok := a.evidence.defs[name].(*types.Var)
				if !ok || variable == nil {
					return nil, nil, false
				}
				parameters = append(parameters, variable)
			}
		}
	}
	return parameters, closing, true
}

// isSliceLiteralType reports whether a type expression spells the exact
// predeclared []string: an array type with no length whose element is spelled
// as the predeclared string and bound by the checker to the universe object of
// that name. A length, a named, aliased or defined spelling and a shadowed
// name are all refused.
func (a *analyzer) isSliceLiteralType(expr ast.Expr) bool {
	array, ok := expr.(*ast.ArrayType)
	return ok && array.Len == nil && a.isPredeclared(array.Elt, types.Typ[types.String])
}

// sliceLiteralCopies records the dynamic + trees one literal admits: that at
// least one element carried a tree, and whether each of the declaration's first
// and second parameter is copied at least once across those trees. A descriptor
// read is not a copy, so a bare parameter marks nothing, and a tree that holds
// only one of the pair marks only that one.
type sliceLiteralCopies struct {
	tree   bool
	first  bool
	second bool
}

// sliceLiteralElements checks all positional elements in one pass. A descriptor
// leaf copies no bytes. Only qualifying concatenations contribute to the byte
// counts, and any unsupported element invalidates the whole proof.
func (a *analyzer) sliceLiteralElements(literal *ast.CompositeLit,
	parameters []*types.Var) (sliceLiteralCopies, bool) {
	index := sliceLiteralIndex(parameters)
	var copies sliceLiteralCopies
	for _, element := range literal.Elts {
		if _, keyed := element.(*ast.KeyValueExpr); keyed {
			return sliceLiteralCopies{}, false
		}
		value := ast.Unparen(element)
		if index[a.objectOf(value)] {
			continue
		}
		if _, ok := a.concatFixedValue(value); ok {
			continue
		}
		admitted, ok := a.sliceLiteralTree(value, parameters)
		if !ok {
			return sliceLiteralCopies{}, false
		}
		copies.tree = true
		copies.first = copies.first || admitted.first
		copies.second = copies.second || admitted.second
	}
	return copies, true
}

// sliceLiteralIndex indexes the declaration's parameters once by the checker's own
// object, so every element's membership test costs one probe instead of a scan
// over all of them. Identity, never spelling, decides what an object is, and every
// entry is non-nil, so the object objectOf refuses cannot match.
func sliceLiteralIndex(parameters []*types.Var) map[*types.Var]bool {
	index := make(map[*types.Var]bool, len(parameters))
	for _, parameter := range parameters {
		index[parameter] = true
	}
	return index
}

// sliceLiteralTree accepts a join of both inputs or a qualifying single-input
// join. Neither a constant-only expression nor an input joined solely with
// empty constants establishes a linear copy cost.
func (a *analyzer) sliceLiteralTree(expr ast.Expr, parameters []*types.Var) (sliceLiteralCopies, bool) {
	switch len(parameters) {
	case 1:
		facts, ok := a.concatLeaves(expr, parameters[0], nil)
		if !ok || !sliceConcatDynamic(facts.parameter, facts.nonempty) {
			return sliceLiteralCopies{}, false
		}
		return sliceLiteralCopies{tree: true, first: true}, true
	case 2:
		facts, ok := a.concatLeaves(expr, parameters[0], parameters[1])
		// The pair form admits no call: concatLeaves offers the one modeled
		// normalization helper wherever a second parameter is present, and the
		// bytes that helper hands over are not the bytes this rule counts.
		if !ok || facts.normalized != nil {
			return sliceLiteralCopies{}, false
		}
		switch {
		case facts.parameter > 0 && facts.second > 0:
			return sliceLiteralCopies{tree: true, first: true, second: true}, true
		case facts.second == 0 && sliceConcatDynamic(facts.parameter, facts.nonempty):
			return sliceLiteralCopies{tree: true, first: true}, true
		case facts.parameter == 0 && sliceConcatDynamic(facts.second, facts.nonempty):
			return sliceLiteralCopies{tree: true, second: true}, true
		}
		// A tree no parameter appears in is a fixed-only computation.
		return sliceLiteralCopies{}, false
	}
	return sliceLiteralCopies{}, false
}

// sliceConcatDynamic requires a repeated input or a single occurrence
// joined with at least one fixed byte.
func sliceConcatDynamic(occurrences int, nonempty bool) bool {
	return occurrences >= 2 || (occurrences == 1 && nonempty)
}

// sliceConcatAssumptions returns the dynamic form's preconditions as a fresh
// slice, so the declaration and its return never share one: the concatenation
// pair the byte-copy model states, then the literal's own fixed setup and slot
// cost, charged apart from computing the elements.
func sliceConcatAssumptions() []string {
	return append(concatAssumptions(), sliceLiteralAssumption)
}

// sliceConcatEvidence names what the dynamic form's bound rests on: the
// source-fixed tree and the copies its joins make, bounded by the fixed
// occurrences and join depth; the input bytes the result carries at least once,
// which matches the linear work from below; and the constant setup and slot
// charges an empty input still pays. It builds a fresh slice per call, so the
// declaration and its return never share one.
func sliceConcatEvidence(dimension Dimension) []string {
	return []string{
		"the entire body is one return and performs no other work",
		"the source fixes the literal's elements and each dynamic element's + tree and its joins",
		"the byte-copy model makes at most one copy of each operand at each individual join, " +
			"so the copies of each input byte are bounded by its source-fixed occurrences times the maximum join depth",
		"at least one concatenation materializes the parameter, so the result carries at least " +
			dimension.Symbol + " input bytes and the linear work is matched from below",
		"the fixed setup of forming the returned descriptor and every element slot charge at most " +
			"constant work, so an empty input still pays the constant setup",
	}
}

func sliceConcatDeclarationReason(dimension Dimension) string {
	return "the function builds a fixed-length []string literal with at least one concatenation " +
		"using its string parameter, so each invocation takes Θ(1 + " + dimension.Symbol +
		") under the byte-copy model"
}

func sliceConcatReturnReason(dimension Dimension) string {
	return "the return constructs a fixed-length list and copies the parameter's bytes into at least " +
		"one element, taking Θ(1 + " + dimension.Symbol + ") under the byte-copy model"
}

// sliceConcatPairAssumptions returns the pair form's preconditions as a fresh
// slice: the pair the byte-copy model states, including the full-result
// materialization that holds even when one input is empty, then the literal's own
// fixed setup and slot cost. Each target gets its own, so no slice is shared.
func sliceConcatPairAssumptions() []string {
	return append(concatPairAssumptions(), sliceLiteralAssumption)
}

// sliceConcatPairEvidence names what the pair form's bound rests on: the
// source-fixed trees and the copies their joins make, bounded per input by its
// source-fixed occurrences times the maximum join depth; the bytes of both inputs
// the trees themselves carry, which matches the additive work from below; and the
// constant setup and slot charges an empty input still pays. The two lengths add
// because each join copies its operands once, so no product of the two appears.
// It claims nothing about the space the result occupies. It builds a fresh slice
// per call, so the declaration and its return never share one.
func sliceConcatPairEvidence() []string {
	return []string{
		"the entire body is one return and performs no other work",
		"the source fixes the literal's elements and each dynamic element's + tree and its joins",
		"the byte-copy model makes at most one copy of each operand at each individual join, " +
			"so the copies of each input byte are bounded by its source-fixed occurrences times the maximum join depth",
		"the trees copy both inputs at least once each, so the result carries at least both inputs' bytes " +
			"and the additive work is matched from below",
		"the fixed setup of forming the returned descriptor and every element slot charge at most " +
			"constant work, so an empty input still pays the constant setup",
	}
}

func sliceConcatPairDeclarationReason(first, second Dimension) string {
	return "the function builds a fixed-length []string literal whose concatenations copy both of its " +
		"string parameters, so each invocation takes Θ(" + SequentialExpression(first.Symbol, second.Symbol) +
		") under the byte-copy model"
}

func sliceConcatPairReturnReason(first, second Dimension) string {
	return "the return constructs a fixed-length list whose concatenations copy each parameter's bytes " +
		"at least once across the list, taking Θ(" + SequentialExpression(first.Symbol, second.Symbol) +
		") under the byte-copy model"
}

// sliceLiteralAssumption states the precondition the bound rests on: the
// construction of the literal completes successfully, and the explicit cost
// model charges at most constant work for every element slot plus the fixed
// setup of forming the descriptor.
const sliceLiteralAssumption = "the literal construction succeeds, and the explicit cost model charges " +
	"at most constant work for every element slot plus the fixed setup"

// sliceLiteralEvidence names what the bound rests on, one clause per fact. It
// builds a fresh slice per call, so the declaration and its return never share
// one.
func sliceLiteralEvidence() []string {
	return []string{
		"the entire body is one return and performs no other work",
		"the literal is fixed by the source: it holds a source-fixed number of elements, " +
			"each a checked string literal, a checked string constant or one of the parameters " +
			"matched by the checker's own identity",
		"each element copies one fixed-size string descriptor without scanning the string's bytes",
		"even an empty literal pays the fixed setup of forming the returned descriptor",
	}
}

// sliceLiteralCost builds one target's conditional classification. Each call
// builds fresh evidence and assumption slices, so the declaration and its
// return never share one.
func sliceLiteralCost() classification {
	return conditionalConstant(sliceLiteralEvidence(), []string{sliceLiteralAssumption},
		"return of a fixed literal of string descriptors")
}
