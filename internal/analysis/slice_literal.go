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
	if a.sliceLiteralElements(literal, parameters) {
		// The walk visits the return after the declaration, so the memo is written
		// here, and each target builds its own classification.
		a.statements[closing] = sliceLiteralCost()
		return sliceLiteralCost(), true
	}
	// The fixed-leaf allowlist refused an element. The one-parameter form may
	// still admit a + tree over that parameter as one dynamic element, proved
	// linear in the parameter's byte length by the single-input rule of
	// string_concat.go.
	parameter, ok := sliceLiteralSingleParameter(parameters)
	if !ok || !a.sliceLiteralConcatElements(literal, parameter) {
		return classification{}, false
	}
	dimension := concatDimension(parameter)
	// Each target builds its own classification, so no evidence or assumption
	// slice is shared between the declaration and its return, and the memo is
	// written here because the walk visits the return after the declaration.
	a.statements[closing] = conditionalLinear(sliceConcatEvidence(dimension), sliceConcatAssumptions(),
		dimension, sliceConcatReturnReason(dimension))
	return conditionalLinear(sliceConcatEvidence(dimension), sliceConcatAssumptions(),
		dimension, sliceConcatDeclarationReason(dimension)), true
}

// sliceLiteralShape returns the parameter set and the sole return of a
// declaration the rule can read: a named nonblank free function whose every
// parameter is a named nonblank predeclared string spelling, and whose result
// is one unnamed exact []string spelling, with a whole body of one return of
// one expression. Anything else is refused.
func (a *analyzer) sliceLiteralShape(declaration *ast.FuncDecl) (map[*types.Var]bool, *ast.ReturnStmt, bool) {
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
	parameters := map[*types.Var]bool{}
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
				parameters[variable] = true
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

// sliceLiteralElements checks every element of the literal. A keyed element is
// refused even when its key is zero: the rule reads only positional literals.
// Each value leaf is either one of the parameters by the checker's own object
// — an identifier that denotes nothing is never a parameter — or a fixed leaf
// concatFixedValue admits. A call, a conversion, a global variable, a field read
// and every computed expression is refused by that same allowlist, which is
// what keeps hidden work out of the literal.
func (a *analyzer) sliceLiteralElements(literal *ast.CompositeLit, parameters map[*types.Var]bool) bool {
	for _, element := range literal.Elts {
		if _, keyed := element.(*ast.KeyValueExpr); keyed {
			return false
		}
		value := ast.Unparen(element)
		if parameters[a.objectOf(value)] {
			continue
		}
		if _, ok := a.concatFixedValue(value); !ok {
			return false
		}
	}
	return true
}

// sliceLiteralSingleParameter returns the declaration's only parameter object.
// The dynamic form requires exactly one: a tree over two parameters names a
// cost this rule does not state, and a declaration without a parameter has no
// input a tree can carry.
func sliceLiteralSingleParameter(parameters map[*types.Var]bool) (*types.Var, bool) {
	if len(parameters) != 1 {
		return nil, false
	}
	for variable := range parameters {
		return variable, true
	}
	return nil, false
}

// sliceLiteralConcatElements checks the literal for the dynamic one-parameter
// form. Every element is a descriptor leaf — one of the declaration's own
// parameters by the checker's object or a fixed leaf concatFixedValue admits —
// or a + tree the single-input rule of string_concat.go accepts over the one
// parameter: concatLeaves with no second parameter, holding the parameter at
// least twice or once beside a fixed part that holds a byte. At least one
// element must be such a tree; a literal of descriptor leaves alone is the
// earlier proof's, not this one's. A keyed element, a call, a conversion, a
// global and every other form concatLeaves refuses fail the whole literal, so
// a valid element ahead of unsupported work never proves anything.
func (a *analyzer) sliceLiteralConcatElements(literal *ast.CompositeLit, parameter *types.Var) bool {
	dynamic := false
	for _, element := range literal.Elts {
		if _, keyed := element.(*ast.KeyValueExpr); keyed {
			return false
		}
		value := ast.Unparen(element)
		if a.objectOf(value) == parameter {
			continue
		}
		if _, ok := a.concatFixedValue(value); ok {
			continue
		}
		facts, ok := a.concatLeaves(value, parameter, nil)
		if !ok || !sliceConcatDynamic(facts) {
			return false
		}
		dynamic = true
	}
	return dynamic
}

// sliceConcatDynamic states the single-input admission one + tree must meet:
// the parameter held at least twice, or once beside a fixed part that holds a
// byte. A tree without the parameter is a fixed-only computation and one
// occurrence whose fixed parts are all empty is a no-op; neither carries a
// linear term.
func sliceConcatDynamic(facts concatFacts) bool {
	return facts.parameter >= 2 || (facts.parameter == 1 && facts.nonempty)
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
