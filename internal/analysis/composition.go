package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// The straight-line cost combination the ordinary rules share.
//
// One execution of a straight-line operation performs each of its parts exactly once:
// the statements of a body, the operands of one expression, the initializer and the
// destination of one assignment, the results of one return or the arguments of one
// call. The cost of the whole is the sum of those parts, so every rule that composes
// one such operation reads this one combination instead of deciding on its own what a
// proved part contributes.
//
// Nothing here recognizes a body by its syntax and nothing here proves a new fact.
// Every part arrives carrying a bound a rule already established, and this states only
// what those bounds add up to. A part the rules left unsupported stays a gap no rule
// may fill, and a part that grows in a size or a class this combination cannot add up
// refuses the whole rather than reporting one part's bound as the whole's.

// straightLineSum is what the proved parts of one straight-line operation add up to.
type straightLineSum struct {
	// dimension is the one input size every growing part is stated in. The zero value
	// states no growing part at all, so the operation adds up to a constant.
	dimension Dimension
	// assumptions are the preconditions the parts could not settle themselves, gathered
	// in part order and free of duplicates. A consumer reads the stated forms off the
	// bound; this is the short form the rest of the package carries.
	assumptions []string
}

// combineStraightLine adds up the per-execution costs of the parts of one straight-line
// operation and reports whether the rules state one.
//
// operation is the syntax the parts belong to — an expression, a statement or a body —
// and the completion premise below reads it. A constant part adds a constant. The
// growing parts add up to one Θ(1 + symbol) bound only when every one of them is linear
// in the same input size and the operation runs to completion: costs add, so several
// parts over one size give a multiple of that size, which is the same bound, while a
// part that grows in another size, or that grows logarithmically or as a nested pair,
// is a sum this combination does not perform.
//
// The refusal names the first part that keeps the sum from being stated, and a caller
// frames it however its own operation is framed.
func (a *analyzer) combineStraightLine(operation ast.Node, parts []classification) (straightLineSum, string, bool) {
	var failed causeSet
	var sum straightLineSum
	growing := false
	for _, part := range parts {
		if part.failed() {
			failed.addCause(part.cause)
			continue
		}
		if !part.growing() {
			sum.assumptions = appendAssumptions(sum.assumptions, part.assumptions...)
			continue
		}
		if !statableGrowth(part) {
			failed.add(part)
			continue
		}
		if !a.completes(operation) {
			failed.addCause(incompleteCause)
			continue
		}
		if growing && sum.dimension != part.bound.Dimension {
			failed.addCause(straightSizesCause)
			continue
		}
		growing = true
		sum.dimension = part.bound.Dimension
		sum.assumptions = appendAssumptions(sum.assumptions, part.assumptions...)
	}
	if cause := failed.text(); cause != "" {
		return straightLineSum{}, cause, false
	}
	return sum, "", true
}

// straightSizesCause is the root cause the combination reports when two parts grow in
// two different input sizes, which the sum of their two bounds is not a bound this
// package states.
const straightSizesCause = "the parts of the operation grow in more than one input size, and the cost of two " +
	"distinct sizes is a sum no single bound here states"

// incompleteCause is the root cause the combination reports when a part grows inside
// an operation that may not run to completion.
const incompleteCause = "the operation may not run to completion — a division or remainder may divide by zero, " +
	"a shift may use a negative count, an index may fall outside the storage it reads, or an access may go " +
	"through a nil pointer — so no bound may state work every invocation pays for"

// completes reports whether one piece of straight-line work always runs to completion,
// whatever its inputs are, and keeps the verdict per node.
//
// The memo is what keeps a composed operation from reading a subtree twice: a nested
// arithmetic step is an operation in its own right, so the walk answering for an outer
// one reaches a node an inner one already answered for and takes the verdict it holds.
func (a *analyzer) completes(operation ast.Node) bool {
	if cached, ok := a.completion[operation]; ok {
		return cached
	}
	finishes := true
	ast.Inspect(operation, func(child ast.Node) bool {
		if !finishes {
			return false
		}
		if cached, ok := a.completion[child]; ok {
			finishes = cached
			return false
		}
		finishes = !a.haltedBy(child)
		return finishes
	})
	a.completion[operation] = finishes
	return finishes
}

// haltedBy reports whether one node is a shape the completion premise refuses on its
// own: a division or a remainder whose divisor may be zero, a shift whose count nothing
// here bounds, an index which may fall outside the storage it reads, a dereference
// that panics on a nil pointer — spelled or not, since `p.N` dereferences `p` without
// writing it and the checker's own selection says so — or a call of a declaration the
// table chain proved to be a constant-table read, or of an established constant callee
// whose own body refuses this premise. Every selector on a path is read this way, so a
// field two hops away refuses on the hop through the pointer, while the same field of a
// value refuses nothing.
//
// A compound assignment keeps the accumulating tokens and no other. The premise is
// conservative on purpose: a literal divisor and a shift by a literal count are refused
// with the rest. A negative runtime shift count can panic, so this proof conservatively
// excludes every shift, even a safe constant one. The same conservatism covers a safe
// table index: nothing here proves one index in bounds, so the call refuses like the
// index it hides.
func (a *analyzer) haltedBy(node ast.Node) bool {
	switch typed := node.(type) {
	case *ast.BinaryExpr:
		switch typed.Op {
		case token.QUO, token.REM, token.SHL, token.SHR:
			return true
		}
	case *ast.AssignStmt:
		return !isAccumulatingAssign(typed.Tok)
	case *ast.IndexExpr, *ast.IndexListExpr, *ast.StarExpr:
		return true
	case *ast.CallExpr:
		return a.tableReadCallHalts(typed) || a.constantCalleeCallHalts(typed)
	case *ast.SelectorExpr:
		selection := a.evidence.selections[typed]
		return selection != nil && selection.Indirect()
	}
	return false
}

// tableReadCallHalts reports whether one call is of a declaration the table chain
// proved to be a constant-table read.
//
// The trap the caller's own syntax cannot show is inside the callee: the declaration
// reads an element of a constant string at an index nothing here bounds, so the call
// may end the invocation before the work after it runs. The premise reads the chain's
// settled verdict and proves nothing of its own, so a leaf, a transform, a conversion,
// a method and a callee the chain never considered all answer false here.
//
// Settling the verdict cannot reach this call again: a proved read's body holds no call
// but one the checker verified as a fixed-width scalar conversion, and a conversion
// names a type, so no second table proof runs below the first.
func (a *analyzer) tableReadCallHalts(call *ast.CallExpr) bool {
	ident, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok {
		return false
	}
	callee, ok := a.evidence.object(ident).(*types.Func)
	if !ok {
		return false
	}
	return a.tables.proved(callee).ok
}

// statableGrowth reports whether one growing part states a linear bound the
// combination can add up: the typed growth class, the rendered expression and the size
// the bound carries all have to agree, so a bound whose own halves disagree is refused
// rather than read.
func statableGrowth(part classification) bool {
	bound := part.bound
	if bound.Growth != GrowthLinear || bound.Dimension.Name == "" || bound.Dimension.Symbol == "" {
		return false
	}
	return bound.Expression == linearExpression(bound.Dimension.Symbol)
}

// composeStraightLine states the per-execution cost of one straight-line operation over
// parts some rule already proved, and frames the operation in the refusal of a part the
// rules did not prove.
//
// A growing part makes the whole cost Θ(1 + symbol) in the size its own bound states,
// and the parts keep what they arrived with: every assumption any part carries rides up
// onto the whole, so one conditional part leaves the whole conditional on the same
// premise rather than dropping it.
func (a *analyzer) composeStraightLine(operation ast.Node, framing, reason string, evidence []string, added string,
	parts ...classification,
) classification {
	sum, cause, ok := a.combineStraightLine(operation, parts)
	if !ok {
		return unsupported(framing+" is not a supported constant-time operation", cause)
	}
	if sum.dimension.Name == "" {
		return promote(evidence, reason, parts...)
	}
	clauses := append([]string{added}, evidence...)
	clauses = append(clauses, straightGrowthEvidence(sum.dimension)...)
	grown := reason + straightGrowthClause(sum.dimension)
	if len(sum.assumptions) > 0 {
		return conditionalLinear(clauses, sum.assumptions, sum.dimension, grown)
	}
	return linear(clauses, sum.dimension, grown)
}

// straightGrowthClause states the bound the parts of one operation add up to, and says
// that each part is charged where it is executed.
func straightGrowthClause(dimension Dimension) string {
	return ", whose parts are charged once each where they run and add up to Θ(" +
		linearExpression(dimension.Symbol) + ") where " + dimension.Definition
}

// straightGrowthEvidence names the facts that let the parts' costs add up to one growing
// bound, one clause per fact.
func straightGrowthEvidence(dimension Dimension) []string {
	return []string{
		"the operation performs one fixed amount of its own work and evaluates every part exactly once, so " +
			"the parts' costs add to it and no part is charged twice",
		straightPartsClause(dimension),
		"every part pays a fixed setup of its own, so an empty input still costs Θ(1) and the bound holds there",
		"no part performs work that may not run to completion, so every invocation pays the whole sum",
	}
}

// straightPartsClause names the one fact every growing composition rests on: the parts
// are constant or linear in the same size, so their costs add to one bound rather than
// to a sum of two sizes.
func straightPartsClause(dimension Dimension) string {
	symbol := dimension.Symbol
	return "every part is constant-time work with real evidence or linear in the one size " + symbol +
		", so the parts add to one Θ(" + linearExpression(symbol) + ") and not to a sum of two sizes"
}
