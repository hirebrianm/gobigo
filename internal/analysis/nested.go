package analysis

import (
	"go/ast"
	"go/types"
)

// nestedScope is what one pair of nested range loops' counts are measured against.
const nestedScope = "per entry into this loop"

// nestedCumulativeScope is what one inner body statement's cumulative work is measured
// over. The statement sits in the inner loop, but the work is counted over one entry
// into the outer range, which is one execution of the pair rather than one entry into
// the inner loop the statement belongs to.
const nestedCumulativeScope = "one entry into the outer range"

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

// nestedFacts establishes the pair over one entry into the outer range and returns the
// fact and the inner range's syntax. Both lengths are defined at outer entry, even when
// the inner loop is never reached.
func (a *analyzer) nestedFacts(outer *ast.RangeStmt) (NestedRanges, *ast.RangeStmt, bool) {
	inner, ok := nestedShape(outer)
	if !ok {
		return NestedRanges{}, nil, false
	}
	declaration, ok := a.directDeclaration(outer, outer.Body)
	if !ok {
		return NestedRanges{}, nil, false
	}
	outerParameter, ok := a.rangeParameter(outer, declaration)
	if !ok {
		return NestedRanges{}, nil, false
	}
	innerParameter, ok := a.rangeParameter(inner, declaration)
	if !ok || outerParameter == innerParameter {
		return NestedRanges{}, nil, false
	}
	innerNode := a.nodes[inner]
	if innerNode == nil || !innerNode.Range.Valid() {
		return NestedRanges{}, nil, false
	}
	state := traversal{declaration: declaration, loop: outer, parameter: outerParameter}
	if !a.collectRangedVariables(outer, &state) || !a.collectRangedVariables(inner, &state) {
		return NestedRanges{}, nil, false
	}
	// One pass over the inner body is the whole store check. A slice is never
	// fixed-width scalar storage, so neither slice can be stored into and a rebinding of
	// either is refused here too.
	if !a.bodyCompletes(inner.Body, &state) {
		return NestedRanges{}, nil, false
	}
	if a.declarationHasProblems(declaration) {
		return NestedRanges{}, nil, false
	}
	symbols := NestedSymbols(outerParameter.Name(), innerParameter.Name())
	return NestedRanges{
		Scope:     nestedScope,
		Outer:     nestedDimension(outerParameter, symbols[0]),
		Inner:     nestedDimension(innerParameter, symbols[1]),
		InnerLine: innerNode.Range.Start.Line,
		Certainty: CertaintyEstablished,
		Evidence:  nestedEvidence(symbols[0], symbols[1]),
	}, inner, true
}

// nestedTime checks the cost of each statement separately from the count proof.
// An empty body still incurs range control on every iteration.
//
// The walker visits the outer range first. Store the inner result by AST
// identity only after every statement passes the constant-work check. Once every
// direct inner statement is proved constant, the same proof records each one's
// cumulative work over one entry into the outer range, so no statement is asked a
// second question.
func (a *analyzer) nestedTime(outerLoop *ast.RangeStmt, fact NestedRanges, innerRange *ast.RangeStmt) (classification, bool) {
	for _, statement := range innerRange.Body.List {
		if !constantPerExecution(a.classifyStatement(statement)) {
			return classification{}, false
		}
	}
	a.recordNestedBodyWork(outerLoop, innerRange.Body.List, fact.Outer, fact.Inner)
	outer, inner := fact.Outer, fact.Inner
	innerClass := linear(nestedInnerEvidence(inner.Symbol), inner, nestedInnerReason(inner))
	innerClass.cause = nestedInnerCause
	innerClass.trips = &Trips{
		Scope:     NestedInnerScope,
		Dimension: inner,
		Certainty: CertaintyEstablished,
		Evidence:  nestedInnerTripsEvidence(inner.Symbol),
	}
	a.statements[innerRange] = innerClass
	return nestedRanges(
		nestedTimeEvidence(outer.Symbol, inner.Symbol),
		outer, inner, nestedTimeReason(outer, inner),
	), true
}

// recordNestedBodyWork uses the proved inner statement costs. The product
// counts executions over one outer traversal and excludes loop overhead.
func (a *analyzer) recordNestedBodyWork(outerLoop *ast.RangeStmt, statements []ast.Stmt,
	outerDim, innerDim Dimension) {
	count := outerDim.Symbol + "·" + innerDim.Symbol
	for _, statement := range statements {
		a.cumulative[statement] = &Cumulative{
			Loop:           a.nodes[outerLoop].Range.Start.Line,
			Over:           CumulativeNested,
			Scope:          nestedCumulativeScope,
			Dimension:      outerDim,
			InnerDimension: innerDim,
			Kind:           Theta,
			Expression:     count,
			Count:          count,
			Certainty:      CertaintyEstablished,
			Evidence:       nestedCumulativeEvidence(outerDim.Symbol, innerDim.Symbol),
		}
	}
}

// nestedCumulativeEvidence explains the work attributed to a single statement.
func nestedCumulativeEvidence(outerSymbol, innerSymbol string) []string {
	return []string{
		"each of the " + outerSymbol + " outer iterations runs the inner body " + innerSymbol + " times",
		"the statement costs Θ(1) each time and runs zero times if either slice is empty",
	}
}

// nestedInnerReason describes a single traversal using the length at outer entry.
func nestedInnerReason(inner Dimension) string {
	return "the inclusive cost per outer iteration of the inner range is Θ(1 + " + inner.Symbol +
		"): one fixed setup and " + inner.Symbol + " range control steps, where " + inner.Symbol +
		" is the length the inner slice held at outer range entry"
}

// nestedInnerEvidence names the facts that establish that inclusive time.
func nestedInnerEvidence(symbol string) []string {
	return []string{
		"each direct inner statement has an unconditional Θ(1) cost",
		"each traversal incurs setup even on an empty slice, then " + symbol + " range steps",
	}
}

// nestedInnerTripsEvidence explains the frequency independently of cost.
func nestedInnerTripsEvidence(symbol string) []string {
	return []string{
		"each outer iteration enters the inner range once",
		"each traversal runs the body once per element, exactly " + symbol + " times",
	}
}

// nestedInnerCause is the root cause an enclosing operation reports in place of the inner
// range's whole reason, once its inclusive cost is proved.
const nestedInnerCause = "the inclusive cost of the inner range of a proved pair grows with the inner slice"

// nestedDeclarationReason explains why a local bound covers the whole invocation.
func nestedDeclarationReason(outer, inner Dimension) string {
	return "each invocation reaches the nested ranges once with " + outer.Definition + " and " +
		inner.Definition + " unchanged. All surrounding work takes constant time"
}

// nestedDeclarationEvidence records the conditions that preserve both input sizes.
func nestedDeclarationEvidence(outerSymbol, innerSymbol string) []string {
	return []string{
		"the declaration type-checks and reaches the outer range exactly once",
		"the outer range has a proved bound in " + outerSymbol + " and " + innerSymbol,
		"all other statements are straight-line, constant-time scalar work and touch neither slice",
	}
}

// nestedTimeReason includes setup even when the inner slice is empty.
func nestedTimeReason(outer, inner Dimension) string {
	return "the inclusive cost per entry into the outer range includes setup and " + outer.Symbol +
		" inner traversals of Θ(1 + " + inner.Symbol + ") each"
}

// nestedTimeEvidence explains the two independent costs in the bound.
func nestedTimeEvidence(outerSymbol, innerSymbol string) []string {
	return []string{
		"each direct inner statement has an unconditional Θ(1) cost per execution",
		"each inner traversal pays for setup and " + innerSymbol + " range steps, even with an empty body",
		"the outer range pays for setup and enters the inner range " + outerSymbol + " times",
	}
}

// innerRangeOf requires a range as the outer body's only statement.
func innerRangeOf(body *ast.BlockStmt) (*ast.RangeStmt, bool) {
	if body == nil || len(body.List) != 1 {
		return nil, false
	}
	inner, ok := body.List[0].(*ast.RangeStmt)
	return inner, ok
}

// NestedSymbols selects the first two symbols in order that name neither slice.
// Four candidates suffice because the pair excludes at most two names.
func NestedSymbols(outerName, innerName string) [2]string {
	var chosen [2]string
	found := 0
	for _, candidate := range []string{"n", "m", "p", "q"} {
		if candidate == outerName || candidate == innerName {
			continue
		}
		chosen[found] = candidate
		found++
		if found == len(chosen) {
			break
		}
	}
	return chosen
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
