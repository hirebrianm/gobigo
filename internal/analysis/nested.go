package analysis

import (
	"go/ast"
	"go/types"
)

// nestedScope is what one pair of nested range loops' counts are measured against.
const nestedScope = "per entry into this loop"

// nestedShape checks the two headers and the outer body before resolving types.
func nestedShape(outer *ast.RangeStmt) (*ast.RangeStmt, bool) {
	if outer == nil || !declaresFreshVariables(outer) {
		return nil, false
	}
	inner, ok := innerRangeOf(outer.Body)
	if !ok || !declaresFreshVariables(inner) {
		return nil, false
	}
	return inner, true
}

// nestedFacts establishes counts over one entry into the outer range. Both
// lengths are defined there, even when the inner loop is never reached.
// The inner length stays fixed because the body cannot change either slice.
func (a *analyzer) nestedFacts(outer *ast.RangeStmt) (NestedRanges, bool) {
	inner, ok := nestedShape(outer)
	if !ok {
		return NestedRanges{}, false
	}
	declaration, ok := a.directDeclaration(outer, outer.Body)
	if !ok {
		return NestedRanges{}, false
	}
	outerParameter, ok := a.rangeParameter(outer, declaration)
	if !ok {
		return NestedRanges{}, false
	}
	innerParameter, ok := a.rangeParameter(inner, declaration)
	if !ok || outerParameter == innerParameter {
		return NestedRanges{}, false
	}
	innerNode := a.nodes[inner]
	if innerNode == nil || !innerNode.Range.Valid() {
		return NestedRanges{}, false
	}
	state := traversal{declaration: declaration, loop: outer, parameter: outerParameter}
	if !a.collectRangedVariables(outer, &state) || !a.collectRangedVariables(inner, &state) {
		return NestedRanges{}, false
	}
	// One pass over the inner body is the whole store check. The state holds the outer
	// parameter and both loops' iteration variables, and a slice is never fixed-width
	// scalar storage, so neither slice can be stored into and a rebinding of either is
	// refused here too.
	if !a.bodyCompletes(inner.Body, &state) {
		return NestedRanges{}, false
	}
	if a.declarationHasProblems(declaration) {
		return NestedRanges{}, false
	}
	outerSymbol, innerSymbol := nestedSymbolsFor(outerParameter.Name(), innerParameter.Name())
	return NestedRanges{
		Scope:     nestedScope,
		Outer:     nestedDimension(outerParameter, outerSymbol),
		Inner:     nestedDimension(innerParameter, innerSymbol),
		InnerLine: innerNode.Range.Start.Line,
		Certainty: CertaintyEstablished,
		Evidence:  nestedEvidence(outerSymbol, innerSymbol),
	}, true
}

// innerRangeOf requires a range as the outer body's only statement.
func innerRangeOf(body *ast.BlockStmt) (*ast.RangeStmt, bool) {
	if body == nil || len(body.List) != 1 {
		return nil, false
	}
	inner, ok := body.List[0].(*ast.RangeStmt)
	return inner, ok
}

// nestedSymbolsFor returns the two size symbols a nested pair is stated in.
//
// Both parameter names are excluded, because a definition that reads `xs = len(xs)` while
// the loop's own body reads xs as the slice would name one letter for two quantities. The
// default reading is n then m, which is why a pair over parameters named n and m is
// stated in p and q instead.
func nestedSymbolsFor(outerName, innerName string) (string, string) {
	candidates := []string{"n", "m", "p", "q"}
	var chosen [2]string
	found := 0
	for _, candidate := range candidates {
		if candidate == outerName || candidate == innerName {
			continue
		}
		chosen[found] = candidate
		found++
		if found == len(chosen) {
			break
		}
	}
	return chosen[0], chosen[1]
}

// nestedDimension states one of the pair's input sizes over a slice parameter.
func nestedDimension(parameter *types.Var, symbol string) Dimension {
	name := parameter.Name()
	return Dimension{Name: name, Symbol: symbol, Definition: symbol + " = len(" + name + ")"}
}

// nestedEvidence explains why the product counts executions.
func nestedEvidence(outerSymbol, innerSymbol string) []string {
	return []string{
		"the outer range is a direct statement of a non-generic declaration and its only body statement is the inner range",
		"the loops traverse distinct slice parameters with fixed-width scalar elements",
		"the inner body completes without changing either slice length or writing to iteration variables",
		"the lengths at outer entry are independent even when the parameters share storage",
		"each of the " + outerSymbol + " outer iterations enters the inner loop once, so its body runs " +
			innerSymbol + " times per entry and " + outerSymbol + "·" + innerSymbol + " times in total",
	}
}
