package analysis

import (
	"go/ast"
	gobconstant "go/constant"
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

// scanSize is the typed identity of one input size a growing part is stated in: the
// object whose length the size counts, beside the dimension that size is rendered in.
//
// The object is the whole of the identity, and nothing else is. Two parts state the same
// size only when their terms name the same *types.Var, so a symbol the source reuses, a
// definition that reads alike and two objects that share a name each stay distinct
// sizes, and one object scanned twice stays one size no matter how many parts read it.
type scanSize struct {
	parameter *types.Var
	dimension Dimension
}

// maxStraightSizes is how many independent input sizes one straight-line sum states.
//
// The bound the package renders carries a size and at most a second one, so a sum over
// a third distinct size is refused rather than stated with one of its sizes dropped.
const maxStraightSizes = 2

// straightLineSum is what the proved parts of one straight-line operation add up to.
type straightLineSum struct {
	// sizes are the independent input sizes the growing parts add up to, in the order
	// the parts state them: none when the operation adds up to a constant, one when it
	// grows in a single size and two when two of them each contribute a length.
	sizes []scanSize
	// assumptions are the preconditions the parts could not settle themselves, gathered
	// in part order and free of duplicates. A consumer reads the stated forms off the
	// bound; this is the short form the rest of the package carries.
	assumptions []string
}

// absorbs takes one part's sizes into the sum and reports whether the sum still states
// every one of them.
//
// A size the sum already carries adds no second term: a part that reads it still does the
// work of reading it, but work over one length twice is still linear in it, so the sum
// deduplicates the asymptotic term and keeps that one length. A size the sum does not
// carry becomes a second term only while it holds fewer than two, and a third distinct
// size refuses the whole rather than reporting a partial sum as the whole's bound.
//
// A term naming no object states no identity and refuses here, which additiveSizes already
// rules out upstream.
func (s *straightLineSum) absorbs(sizes []scanSize) bool {
	for _, size := range sizes {
		if size.parameter == nil {
			return false
		}
		if s.holds(size.parameter) {
			continue
		}
		if len(s.sizes) == maxStraightSizes {
			return false
		}
		s.sizes = append(s.sizes, size)
	}
	return true
}

// holds reports whether the sum already carries a size over one object.
func (s straightLineSum) holds(parameter *types.Var) bool {
	for _, size := range s.sizes {
		if size.parameter == parameter {
			return true
		}
	}
	return false
}

// rendered restates the sum's sizes in the dimensions the bound renders them in, and so
// is what a consumer states the sum's bound over.
//
// One size keeps the dimension its own part brought, which is the size every rule that
// states a single length already renders it in. Two sizes are named in the collision-safe
// pair NestedSymbols picks over the two objects instead, because a rule that states one
// length writes that one length in one symbol whichever parameter it counts, and a sum of
// two of them has to tell the two apart rather than render the same symbol twice. The
// objects stay the same, so an enclosing operation still reads these identities.
func (s straightLineSum) rendered() []scanSize {
	if len(s.sizes) != maxStraightSizes {
		return s.sizes
	}
	pair := pairSizes(s.sizes[0], s.sizes[1])
	return pair[:]
}

// renderedOver states the rendered size the sum carries over one object, which is how a
// rule names the part that is its own in a sum that also carries another: the rendered
// dimension is the one the stated bound uses, and the dimension a single-size part
// brought may name that same object in another symbol once a second size joins, since the
// pair naming picks its own symbols over the two objects rather than over the dimensions
// the parts arrived in.
//
// The lookup is by the object the size counts and never by name or symbol. Every part the
// sum absorbed brought a size naming its own object, so the entry is there; the fallback
// states the one size over that object alone.
func (s straightLineSum) renderedOver(parameter *types.Var) scanSize {
	for _, size := range s.rendered() {
		if size.parameter == parameter {
			return size
		}
	}
	return scanSize{parameter: parameter, dimension: scanDimension(parameter)}
}

// pairSizes states the two independent sizes of one sum over two distinct objects in the
// collision-safe symbols the pair naming picks over the two names, in the order the parts
// spell them.
func pairSizes(first, second scanSize) [2]scanSize {
	symbols := NestedSymbols(first.parameter.Name(), second.parameter.Name())
	return [2]scanSize{
		{parameter: first.parameter, dimension: nestedDimension(first.parameter, symbols[0])},
		{parameter: second.parameter, dimension: nestedDimension(second.parameter, symbols[1])},
	}
}

// combineStraightLine adds up the per-execution costs of the parts of one straight-line
// operation and reports whether the rules state one.
//
// operation is the syntax the parts belong to — an expression, a statement or a body —
// and the completion premise below reads it. A constant part adds a constant. The growing
// parts add up to one bound only when the operation runs to completion and their sizes
// add up to at most the two independent lengths a rendered bound carries: costs add, so
// several parts over one size give a multiple of that size, which is the same bound, and
// two parts over two distinct sizes give the sum of the two lengths. A part that grows in
// a class this combination cannot add up, or a third distinct size, is a sum this
// combination does not perform.
//
// Whether two parts state the same size is read off the typed size identity each carries
// and never off the dimension either one renders, so two parameters that happen to share
// a symbol stay two sizes and one object read by two parts stays one.
//
// The refusal names the first part that keeps the sum from being stated, and a caller
// frames it however its own operation is framed.
func (a *analyzer) combineStraightLine(operation ast.Node, parts []classification) (straightLineSum, string, bool) {
	var failed causeSet
	var sum straightLineSum
	for _, part := range parts {
		if part.failed() {
			failed.addCause(part.cause)
			continue
		}
		if !part.growing() {
			sum.assumptions = appendAssumptions(sum.assumptions, part.assumptions...)
			continue
		}
		sizes, ok := additiveSizes(part)
		if !ok {
			failed.add(part)
			continue
		}
		if !a.completes(operation) {
			failed.addCause(incompleteCause)
			continue
		}
		if !sum.absorbs(sizes) {
			failed.addCause(straightSizesCause)
			continue
		}
		sum.assumptions = appendAssumptions(sum.assumptions, part.assumptions...)
	}
	if cause := failed.text(); cause != "" {
		return straightLineSum{}, cause, false
	}
	return sum, "", true
}

// straightSizesCause is the root cause the combination reports when the parts grow in
// more independent input sizes than one bound carries, which the sum of their bounds is
// not a bound this package states.
const straightSizesCause = "the parts of the operation grow in more than one input size, and a bound here " +
	"states at most two of them, so the cost of a third distinct size is a sum no bound states"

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
// own: a division or a remainder whose divisor is not a strictly positive integer
// constant, a shift whose count is not a nonnegative integer constant, an index which
// may fall outside the storage it reads, a dereference that panics on a nil pointer —
// spelled or not, since `p.N` dereferences `p` without writing it and the checker's
// own selection says so — or a call of a declaration the table chain proved to be a
// constant-table read, or of an established constant callee whose own body refuses
// this premise. Every selector on a path is read this way, so a field two hops away
// refuses on the hop through the pointer, while the same field of a value refuses
// nothing.
//
// A compound assignment keeps the accumulating tokens and no other, so a compound
// division, remainder or shift stays refused whatever its right-hand side is. The
// right operand of an admitted operation is read only in constantOperandCompletes
// below; the caller's traversal still walks every child, and whether the stores in a
// body stay local is a separate premise this one never reads.
func (a *analyzer) haltedBy(node ast.Node) bool {
	switch typed := node.(type) {
	case *ast.BinaryExpr:
		switch typed.Op {
		case token.QUO, token.REM:
			return !a.constantOperandCompletes(typed, true)
		case token.SHL, token.SHR:
			return !a.constantOperandCompletes(typed, false)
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

// constantOperandCompletes reports whether one shift or divide/remainder always runs
// to completion because its count or divisor is a constant the checker vouched for.
//
// A shift halts only on a negative count, so a nonnegative integer constant count —
// zero included — completes whatever the count is. A quotient or a remainder halts on
// a zero divisor, so the same constant must be strictly positive. The right operand
// is read here with wordConstant, which refuses a runtime count even when it is
// unsigned, a negative constant, a constant the broken index reaches and one whose
// value the checker never resolved, and the operation's own recovered result must be
// an integer, so the premise reads the checker's type and not the source's spelling.
// The positive lookup reads the value off the unparenthesizing the same read used.
//
// The left operand is not read here: the caller's traversal walks the children as
// before, so a trap inside either operand — an index, a dereference, a halting call —
// still refuses the whole operation.
func (a *analyzer) constantOperandCompletes(binary *ast.BinaryExpr, positive bool) bool {
	if !isInteger(a.evidence.typeOf(binary)) {
		return false
	}
	plain := ast.Unparen(binary.Y)
	if !a.wordConstant(plain) {
		return false
	}
	if !positive {
		return true
	}
	value := a.evidence.types[plain].Value
	return value != nil && gobconstant.Sign(value) > 0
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

// additiveSizes returns the independent input sizes one growing part contributes to a
// sum, and reports whether the part states them at all.
//
// Only the two classes whose sizes are independent lengths that may be added answer: a
// bound that grows in one size contributes that one size, and a bound this package
// already proved over two of them contributes both. Every other class states something
// else — a product, a logarithm, a dependent count, a cumulative total — and the sum of
// it is not one of these, so it refuses here exactly where the linear-only check used to.
//
// The typed halves are what answer, and the rendered ones only cross-check them. A bound
// whose growth class, expression and size record disagree is refused rather than read, a
// bound that states no size for the class it claims refuses, and a size that names no
// object states no identity and refuses too.
func additiveSizes(part classification) ([]scanSize, bool) {
	bound := part.bound
	switch bound.Growth {
	case GrowthLinear:
		if !linearGrowth(bound) || len(part.sizes) != 1 || part.sizes[0].parameter == nil ||
			bound.Dimension != part.sizes[0].dimension {
			return nil, false
		}
	case GrowthSequentialRanges:
		if bound.Dimension.Name == "" || bound.InnerDimension.Name == "" ||
			bound.Expression != SequentialExpression(bound.Dimension.Symbol, bound.InnerDimension.Symbol) ||
			len(part.sizes) != maxStraightSizes || part.sizes[0].parameter == nil ||
			part.sizes[1].parameter == nil || bound.Dimension != part.sizes[0].dimension ||
			bound.InnerDimension != part.sizes[1].dimension {
			return nil, false
		}
	default:
		return nil, false
	}
	return part.sizes, true
}

// linearGrowth reports whether one bound states a linear growth in a single size whose
// own halves agree: the growth class, the rendered expression and the size the bound
// carries all have to agree, so a bound whose halves disagree is refused rather than
// read.
func linearGrowth(bound Bound) bool {
	if bound.Growth != GrowthLinear || bound.Dimension.Name == "" || bound.Dimension.Symbol == "" {
		return false
	}
	return bound.Expression == linearExpression(bound.Dimension.Symbol)
}

// composeStraightLine states the per-execution cost of one straight-line operation over
// parts some rule already proved, and frames the operation in the refusal of a part the
// rules did not prove.
//
// A growing part makes the whole cost grow in the size its own bound states, and two
// independent sizes make it grow in the sum of the two. The parts keep what they arrived
// with: every assumption any part carries rides up onto the whole, so one conditional
// part leaves the whole conditional on the same premise rather than dropping it.
func (a *analyzer) composeStraightLine(operation ast.Node, framing, reason string, evidence []string, added string,
	parts ...classification,
) classification {
	sum, cause, ok := a.combineStraightLine(operation, parts)
	if !ok {
		return unsupported(framing+" is not a supported constant-time operation", cause)
	}
	if len(sum.sizes) == 0 {
		return promote(evidence, reason, parts...)
	}
	sizes := sum.rendered()
	clauses := append([]string{added}, evidence...)
	clauses = append(clauses, straightGrowthEvidence(sizes)...)
	return classifySizes(clauses, sum.assumptions, sizes, reason+straightGrowthClause(sizes))
}

// classifySizes builds the bound one straight-line sum states over the sizes its parts
// add up to: the single size a one-size sum states keeps the bound that size is already
// rendered in, and two independent sizes take the sequential bound the proved pair of
// traversals already uses. Both carry the typed sizes back, so an enclosing operation
// composes them without reading a rendered symbol.
func classifySizes(clauses []string, assumptions []string, sizes []scanSize, grown string) classification {
	first := sizes[0].dimension
	second := Dimension{}
	if len(sizes) == maxStraightSizes {
		second = sizes[1].dimension
	}
	var class classification
	switch {
	case second.Name == "" && len(assumptions) == 0:
		class = linear(clauses, first, grown)
	case second.Name == "":
		class = conditionalLinear(clauses, assumptions, first, grown)
	default:
		// A proved pair of traversals has no conditional constructor of its own, so the
		// sequential bound takes the assumptions the same way the linear one does.
		class = sequentialRanges(clauses, first, second, grown)
		if len(assumptions) > 0 {
			class.bound.Certainty = CertaintyConditional
			class.bound.Assumptions = statedAssumptions(assumptions)
			class.assumptions = assumptions
		}
	}
	class.sizes = sizes
	return class
}

// straightGrowthClause states the bound the parts of one operation add up to, and says
// that each part is charged where it is executed.
func straightGrowthClause(sizes []scanSize) string {
	return ", whose parts are charged once each where they run and add up to " + straightBoundClause(sizes)
}

// straightBoundClause renders the bound one set of sizes states, over the definition each
// of them carries: Θ(1 + symbol) for a sum of one size and the sequential sum of the two
// for a sum of two independent ones.
//
// Every consumer that states a growing composed bound reads this one rendering, so no
// caller renders a size its own way and none states a bound over one size while dropping
// a second term the sum already carries.
func straightBoundClause(sizes []scanSize) string {
	if len(sizes) == maxStraightSizes {
		first, second := sizes[0].dimension, sizes[1].dimension
		return "Θ(" + SequentialExpression(first.Symbol, second.Symbol) + ") where " + first.Definition +
			" and " + second.Definition
	}
	dimension := sizes[0].dimension
	return "Θ(" + linearExpression(dimension.Symbol) + ") where " + dimension.Definition
}

// straightGrowthEvidence names the facts that let the parts' costs add up to one growing
// bound, one clause per fact, and every growing composition reads them from here so the
// facts one composition states are the ones the next states.
//
// A sum over two independent sizes states the extra facts that pair needs and nothing it
// does not: the two lengths stay independent even where the two objects share backing
// storage, and each of the two enters the asymptotic sum once. Its boundary clause states
// the case the two lengths actually leave, since an input empty in one size still leaves
// the other length to traverse and only an input empty in both reduces to the constant.
func straightGrowthEvidence(sizes []scanSize) []string {
	facts := []string{
		"the operation performs one fixed amount of its own work and evaluates every part exactly once, so " +
			"the parts' costs add to it and no part is charged twice",
		straightPartsClause(sizes),
		"each evaluation is charged once where it runs, so reading a saved result costs constant time " +
			"and does not repeat the scan",
	}
	if len(sizes) == maxStraightSizes {
		first, second := sizes[0].dimension, sizes[1].dimension
		return append(facts,
			"the two sizes are the lengths of two distinct objects, so they stay independent even where the two "+
				"share backing storage, and each of the two lengths enters the sum once",
			"each part still pays the fixed setup of its own, so an input empty in "+first.Name+" still leaves "+
				"the part that counts "+second.Name+" to pay Θ(1 + "+second.Symbol+"), and an input empty in both "+
				"sizes costs the constant the setups and the operation's own work add up to",
			"no part performs work that may not run to completion, so every invocation pays the whole sum")
	}
	return append(facts,
		"every part pays a fixed setup of its own, so an empty input still costs Θ(1) and the bound holds there",
		"no part performs work that may not run to completion, so every invocation pays the whole sum")
}

// straightPartsClause names the fact every growing composition rests on: every part is
// constant or carries a proved bound over a size the sum states, so the parts add to one
// bound rather than to a product or to a sum of sizes it does not carry.
//
// The two-size clause says a part carries a proved bound over one or both of the two
// sizes and not that it is linear in one, since a part this package proved over a pair
// grows in both of them and still adds to the one bound the two sizes give.
func straightPartsClause(sizes []scanSize) string {
	if len(sizes) == maxStraightSizes {
		first, second := sizes[0].dimension.Symbol, sizes[1].dimension.Symbol
		return "every part is constant-time work with real evidence or carries a proved bound over one or both " +
			"of the two sizes " + first + " and " + second + ", and a part that reads a size another part already " +
			"states is charged into that one size, so the parts add to one Θ(" + SequentialExpression(first, second) +
			") and not to a product of the two and not to a third size"
	}
	symbol := sizes[0].dimension.Symbol
	return "every part is constant-time work with real evidence or linear in the one size " + symbol +
		", so the parts add to one Θ(" + linearExpression(symbol) + ") and not to a sum of two sizes"
}
