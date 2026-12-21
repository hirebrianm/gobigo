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
	if !a.sliceLiteralElements(literal, parameters) {
		return classification{}, false
	}
	// The walk visits the return after the declaration, so the memo is written
	// here, and each target builds its own classification.
	a.statements[closing] = sliceLiteralCost()
	return sliceLiteralCost(), true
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
