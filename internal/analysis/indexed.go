package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

const indexedScope = "per entry into the outer loop"

const indexedCause = "the inclusive cost of a pair of indexed loops depends on two independent lengths"

type indexedShape struct {
	inner           *ast.ForStmt
	outer, innerDim Dimension
}

// indexedFacts verifies the whole declaration before publishing any loop facts.
// The guard, post statement and element access must use the same index object.
// The guard and access must also agree on which slice that index belongs to.
func (a *analyzer) indexedFacts(loop *ast.ForStmt) (indexedShape, bool) {
	if loop == nil {
		return indexedShape{}, false
	}
	declaration, ok := a.directDeclaration(loop, loop.Body)
	if !ok || a.declarationHasProblems(declaration) {
		return indexedShape{}, false
	}
	body := declaration.Body.List
	if len(body) != 3 || body[1] != ast.Stmt(loop) {
		return indexedShape{}, false
	}
	accumulator, ok := a.zeroedPrelude(body[0], declaration, loop)
	if !ok || !a.resultIsPlainInt(declaration) || !a.returnsAccumulator(body[2], accumulator) {
		return indexedShape{}, false
	}
	outerSlice, innerSlice, ok := a.indexedSlices(declaration)
	if !ok || outerSlice == innerSlice {
		return indexedShape{}, false
	}
	inner, ok := innerIndexedLoop(loop.Body)
	if !ok {
		return indexedShape{}, false
	}
	if a.nodes[inner] == nil || !a.nodes[inner].Range.Valid() {
		return indexedShape{}, false
	}
	outerIndex, ok := a.indexedHeader(loop, outerSlice)
	if !ok {
		return indexedShape{}, false
	}
	innerIndex, ok := a.indexedHeader(inner, innerSlice)
	if !ok || innerIndex == outerIndex {
		return indexedShape{}, false
	}
	product, ok := a.indexedProduct(inner.Body, accumulator, outerSlice, outerIndex, innerSlice, innerIndex)
	if !ok || !constantPerExecution(a.classifyStatement(product)) {
		return indexedShape{}, false
	}
	symbols := NestedSymbols(outerSlice.Name(), innerSlice.Name())
	return indexedShape{
		inner:    inner,
		outer:    nestedDimension(outerSlice, symbols[0]),
		innerDim: nestedDimension(innerSlice, symbols[1]),
	}, true
}

// indexedLoop caches the inner classification only after both loops qualify.
func (a *analyzer) indexedLoop(shape indexedShape) classification {
	outer, inner := shape.outer, shape.innerDim
	assumptions := []string{lenShadowAssumption}
	evidence := indexedTimeEvidence(outer, inner)

	a.statements[shape.inner] = conditionalLinear(
		indexedInnerTimeEvidence(outer, inner), assumptions, inner, indexedInnerTimeReason(outer, inner))

	class := conditionalNested(evidence, assumptions, outer, inner, indexedLoopReason(outer, inner))
	class.cause = indexedCause
	class.indexed = &IndexedPair{
		Scope:            indexedScope,
		Outer:            outer,
		Inner:            inner,
		InnerLine:        a.nodes[shape.inner].Range.Start.Line,
		OuterIterations:  outer.Symbol,
		OuterEvaluations: outer.Symbol + " + 1",
		InnerIterations:  inner.Symbol,
		InnerEvaluations: inner.Symbol + " + 1",
		BodyExecutions:   outer.Symbol + "·" + inner.Symbol,
		Certainty:        CertaintyConditional,
		Assumptions:      assumptions,
		Evidence:         indexedCountsEvidence(outer, inner),
	}
	return class
}

// composeIndexed reuses the proof of the entire three-statement function.
// Only the outer loop of a verified pair can carry the indexed record.
// A mixed pair — one plain range and one strict indexed loop over the declaration's
// two slice parameters, nested in either order — is proved beside the pure pair and
// gated on its own shape, so neither existing gate is broadened.
func (a *analyzer) composeIndexed(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	body := declaration.Body.List
	if len(body) != 3 {
		return classification{}, false
	}
	if lifted, ok := a.composeMixedTraversal(declaration, body); ok {
		return lifted, true
	}
	loop, ok := body[1].(*ast.ForStmt)
	if !ok {
		return classification{}, false
	}
	pair := a.classifyStatement(loop).indexed
	if pair == nil {
		return classification{}, false
	}
	return conditionalNested(
		indexedDeclarationEvidence(),
		pair.Assumptions,
		pair.Outer, pair.Inner,
		indexedDeclarationReason(pair.Outer, pair.Inner),
	), true
}

// composeMixedTraversal proves the pair whose two full traversals are different kinds:
// a plain range over one slice parameter and a strict indexed loop over the other,
// nested in either order.
//
// The roles are resolved by object, never by parameter order or by loop spelling
// alone: the range loop ranges over one of the declaration's two plain []int
// parameters and the indexed loop guards on the built-in len of the other, so a pair
// written with the parameters reversed states the same bound in the same symbols.
// The outer loop is whichever of the two is the declaration's own statement: it runs
// to completion over its slice's entry length and starts one inner traversal per
// visit, and the outer body must hold exactly one loop of the other kind.
//
// One traversal state guards the whole inner body: it ranges over the indexed slice
// at the indexed loop's own index, so only that one element access is admitted, and
// it carries both loops' induction variables among its ranged variables, so no
// statement of the body can write either loop variable, rebind either parameter or
// leave the traversal early. Every direct statement of the body must complete and
// carry an established unconditional Θ(1) bound, which is the fixed work per visit
// the product adds up, and no call or conversion is admitted yet.
//
// The rule states free functions only: a receiver adds a value the proof never reads.
//
// The bound rests on the built-in len the indexed header reads, the one premise the
// pure indexed pair carries. No count, cumulative work, storage or record of either
// pure pair rides along: the pair states its inclusive time on the outer loop and
// the declaration and Θ(1 + inner) per outer visit on the inner loop, and nothing
// else.
func (a *analyzer) composeMixedTraversal(declaration *ast.FuncDecl, body []ast.Stmt) (classification, bool) {
	if declaration.Body == nil || declaration.Recv != nil {
		return classification{}, false
	}
	// The shared premise decides the declaration before the shape is read, so a
	// declaration the broken-name closure reaches earns no bound here.
	if _, valid := a.semanticValidity(declaration); !valid {
		return classification{}, false
	}
	outer := body[1]
	if _, ok := a.directDeclaration(outer, declaration.Body); !ok {
		return classification{}, false
	}
	accumulator, ok := a.zeroedPrelude(body[0], declaration, outer)
	if !ok || !a.resultIsPlainInt(declaration) || !a.returnsAccumulator(body[2], accumulator) {
		return classification{}, false
	}
	first, second, ok := a.indexedSlices(declaration)
	if !ok || first == second {
		return classification{}, false
	}
	// Resolve the two roles by the loops themselves: the outer body holds exactly one
	// loop of the other kind, and each kind then brings its own header checks.
	var rangeLoop *ast.RangeStmt
	var indexedLoop *ast.ForStmt
	var visitBody *ast.BlockStmt
	outerIsRange := false
	if asRange, isRange := outer.(*ast.RangeStmt); isRange {
		inner, ok := innerIndexedLoop(asRange.Body)
		if !ok {
			return classification{}, false
		}
		rangeLoop, indexedLoop, visitBody, outerIsRange = asRange, inner, inner.Body, true
	} else if asFor, isFor := outer.(*ast.ForStmt); isFor {
		inner, ok := innerRangeOf(asFor.Body)
		if !ok {
			return classification{}, false
		}
		rangeLoop, indexedLoop, visitBody = inner, asFor, inner.Body
	} else {
		return classification{}, false
	}
	if !declaresFreshVariables(rangeLoop) {
		return classification{}, false
	}
	ranged, ok := a.rangeParameter(rangeLoop, declaration)
	if !ok {
		return classification{}, false
	}
	// The ranged parameter is one of the two slice parameters and the indexed loop
	// takes the other: a pair over one slice, or an indexed guard over any other
	// object, states nothing here. The two parameters are distinct objects by the
	// check above, so the cases name exactly one match each.
	var indexed *types.Var
	switch ranged {
	case first:
		indexed = second
	case second:
		indexed = first
	default:
		return classification{}, false
	}
	index, ok := a.indexedHeader(indexedLoop, indexed)
	if !ok {
		return classification{}, false
	}
	// The guard's own bound decides the pair's certainty, and only an actual
	// discharge promotes: indexedHeader has already admitted the guard's supported
	// Θ(1), so this takes a copy of its classification and settles that copy
	// against the analyzer's active-set evidence. The pair states all three bounds
	// established carrying the settlement's evidence only where settling discharges
	// the guard's one len premise; an intact set that settles nothing, and a bound
	// already established before any settlement, leave the conditional form and its
	// wording exactly as they were.
	guard := a.classifyExpr(indexedLoop.Cond).bound
	settled := guard.Certainty == CertaintyConditional &&
		len(guard.Assumptions) == 1 && guard.Assumptions[0] == lenShadowAssumption &&
		a.settled != nil
	if settled {
		settleActiveSetAssumption(&guard, a.settled)
		settled = guard.Certainty == CertaintyEstablished
	}
	// One state protects both sets of induction variables: the range header's own
	// iteration variables plus the indexed counter, with the indexed slice and its
	// index as the one element access the body may perform.
	state := traversal{declaration: declaration, parameter: indexed, key: index}
	if !a.collectRangedVariables(rangeLoop, &state) {
		return classification{}, false
	}
	state.ranged = append(state.ranged, index)
	if !a.straightLine(visitBody.List, &state) {
		return classification{}, false
	}
	// The pair's own symbols follow the loops' roles, so a declaration may spell the
	// two parameters in either order without changing what the bound states.
	outerParam, innerParam := ranged, indexed
	if !outerIsRange {
		outerParam, innerParam = indexed, ranged
	}
	symbols := NestedSymbols(outerParam.Name(), innerParam.Name())
	outerDim, innerDim := nestedDimension(outerParam, symbols[0]), nestedDimension(innerParam, symbols[1])
	assumptions := []string{lenShadowAssumption}
	innerLoop := ast.Stmt(indexedLoop)
	if !outerIsRange {
		innerLoop = rangeLoop
	}
	// The walk reaches both loops after this rule has run, and either loop's own rule
	// would find a body it does not cover, so their results are recorded here by
	// identity after the full proof and the walk keeps them.
	if settled {
		a.statements[outer] = nestedRanges(
			append(mixedPairEvidence(symbols[0], symbols[1]), guard.Evidence...),
			outerDim, innerDim, mixedLoopReason(symbols[0], symbols[1]))
		a.statements[innerLoop] = linear(
			append(mixedInnerEvidence(symbols[1]), guard.Evidence...), innerDim,
			mixedInnerReason(symbols[1]))
		return nestedRanges(
			append(mixedDeclarationEvidence(symbols[0], symbols[1]), guard.Evidence...),
			outerDim, innerDim, mixedDeclarationReason(symbols[0], symbols[1])), true
	}
	a.statements[outer] = conditionalNested(
		mixedPairEvidence(symbols[0], symbols[1]), assumptions, outerDim, innerDim,
		mixedLoopReason(symbols[0], symbols[1]))
	a.statements[innerLoop] = conditionalLinear(
		mixedInnerEvidence(symbols[1]), assumptions, innerDim,
		mixedInnerReason(symbols[1]))
	return conditionalNested(
		mixedDeclarationEvidence(symbols[0], symbols[1]), assumptions, outerDim, innerDim,
		mixedDeclarationReason(symbols[0], symbols[1])), true
}

func mixedLoopReason(outer, inner string) string {
	return "The outer loop pays for setup once and starts " + outer +
		" inner traversals. Each costs Θ(1 + " + inner + "): one fixed setup, " + inner +
		" body visits and the final control step."
}

func mixedInnerReason(inner string) string {
	return "Each outer visit starts a fresh inner traversal of " + inner +
		" elements, including its setup, its final control step and " + inner +
		" visits that each take constant time."
}

func mixedDeclarationReason(outer, inner string) string {
	return "The function runs the loop pair once, so its " + outer +
		" outer visits each start one inner traversal. Initializing and returning the accumulator " +
		"add constant work to Θ(" + NestedExpression(outer, inner) + ")."
}

func mixedPairEvidence(outer, inner string) []string {
	return []string{
		"the outer loop is a complete traversal of its slice parameter, so it runs " + outer +
			" times at the length the outer slice held at entry and never stops early",
		"each outer visit starts exactly one inner traversal, so the inner body runs " + inner +
			" times per outer visit and " + outer + "·" + inner + " times across the pair",
		"each inner body visit is straight-line fixed-width scalar work that completes and costs " +
			"Θ(1), so the " + outer + "·" + inner + " visits add up and no single visit costs more",
		"every inner traversal pays one fixed setup and one final control step even when the inner " +
			"slice is empty, so an empty inner slice still leaves Θ(" + outer + ") of inner work, and " +
			"the leading 1 covers the outer loop's setup when the outer slice is empty",
	}
}

func mixedInnerEvidence(inner string) []string {
	return []string{
		"the inner traversal pays one fixed setup, " + inner + " constant-work body visits and the " +
			"final control step, so one entry costs Θ(1 + " + inner + ")",
		"each outer visit enters the inner traversal once, at the length its slice held then",
	}
}

func mixedDeclarationEvidence(outer, inner string) []string {
	return append(mixedPairEvidence(outer, inner),
		"the only work outside the pair zeroes one local integer and returns it, and control "+
			"reaches the pair once, so one invocation pays the pair's whole cost and never runs it again",
		"neither slice changes length. The range ends at its entry length. The index starts "+
			"at zero and increments by one only below the indexed slice's length, so it stops at "+
			"that length, at most MaxInt, which is the termination argument for the pair",
		"any indexed element access uses the guarded index. Fixed-width arithmetic on the "+
			"accumulator cannot change either loop's control")
}

// indexedHeader checks the indexed loop's own header and returns the fresh index.
func (a *analyzer) indexedHeader(loop *ast.ForStmt, parameter *types.Var) (*types.Var, bool) {
	index, bound, ok := a.strictLoopHeader(loop)
	if !ok || !a.indexedLengthGuard(bound, parameter) || !constantGuardCost(a.classifyExpr(loop.Cond)) {
		return nil, false
	}
	return index, true
}

// indexedSumHeader accepts each direction the sum rule proves and reports which one,
// using the same direction enum the integer traversal uses. The two countdown headers are
// the only other shapes this rule admits, and each one pairs with its own access.
func (a *analyzer) indexedSumHeader(loop *ast.ForStmt, parameter *types.Var) (*types.Var, integerDirection, bool) {
	if index, ok := a.indexedHeader(loop, parameter); ok {
		return index, integerCountUp, true
	}
	if index, ok := a.indexedCountdownHeader(loop, parameter); ok {
		return index, integerCountDown, true
	}
	if index, ok := a.indexedInclusiveHeader(loop, parameter); ok {
		return index, integerCountDownInclusive, true
	}
	return nil, integerCountUp, false
}

// indexedCountdownHeader checks a descending indexed sum's own header. The fresh index
// has to start at exactly the built-in len over the same parameter — a literal, another
// object or an expression never stands in for the length — and each of the length call
// and the guard has to carry its own constant cost, the way the forward header requires
// of the guard that holds the length. The post is that index's own one-step decrement
// the shared header admits, which has already checked its established constant cost.
func (a *analyzer) indexedCountdownHeader(loop *ast.ForStmt, parameter *types.Var) (*types.Var, bool) {
	index, ok := a.guardedCountdownHeader(loop, func(start ast.Expr) bool {
		return a.indexedLengthGuard(start, parameter) && constantGuardCost(a.classifyExpr(start))
	}, a.positiveGuard)
	if !ok || !constantGuardCost(a.classifyExpr(loop.Cond)) {
		return nil, false
	}
	return index, true
}

// indexedInclusiveHeader checks the reverse indexed sum's own header, which is the one
// that reads the element at the index itself. The fresh index has to start at exactly the
// built-in len over the same parameter minus the literal one — the last valid position, as
// the searches' upper endpoint requires it — so a literal, another object, another offset
// or the bare length never stands in for it. Each of the length call, the guard and the
// decrement has to carry its own constant cost, the way the other two indexed headers do.
// The guard has to admit exactly the nonnegative integers, and the post is that index's
// own one-step decrement the shared header admits, which has already checked its
// established constant cost.
func (a *analyzer) indexedInclusiveHeader(loop *ast.ForStmt, parameter *types.Var) (*types.Var, bool) {
	index, ok := a.guardedCountdownHeader(loop, func(start ast.Expr) bool {
		return a.lengthMinusOne(start, parameter) && constantGuardCost(a.classifyExpr(start))
	}, a.nonNegativeGuard)
	if !ok || !constantGuardCost(a.classifyExpr(loop.Cond)) {
		return nil, false
	}
	return index, true
}

// nonNegativeGuard reports whether condition is one of the two spellings admitting exactly
// the nonnegative integers: i >= 0 and 0 <= i. The threshold has to be the bare literal 0
// and the other operand the exact index object, so an equivalent spelling such as i > -1,
// a named constant, another object and any other operator are all refused.
func (a *analyzer) nonNegativeGuard(condition *ast.BinaryExpr, variable *types.Var) bool {
	switch condition.Op {
	case token.GEQ:
		return a.objectOf(condition.X) == variable && isIntegerLiteral(condition.Y, "0")
	case token.LEQ:
		return isIntegerLiteral(condition.X, "0") && a.objectOf(condition.Y) == variable
	default:
		return false
	}
}

// strictLoopHeader matches for i := 0; i < limit; i++ or the equivalent
// spellings for i := 0; limit > i; i++ and for a post statement that adds
// exactly one — i += 1, i = i + 1 or i = 1 + i — by object identity. Every
// accepted post advances that same fresh index from zero by one, so the strict
// comparison still stops the loop before the index would pass MaxInt, exactly
// as i++ does, and the update itself costs no more than that increment. The
// caller checks the limit against its own cost rule.
func (a *analyzer) strictLoopHeader(loop *ast.ForStmt) (*types.Var, ast.Expr, bool) {
	if loop.Init == nil || loop.Cond == nil || loop.Post == nil {
		return nil, nil, false
	}
	init, ok := loop.Init.(*ast.AssignStmt)
	if !ok || init.Tok != token.DEFINE || len(init.Lhs) != 1 || len(init.Rhs) != 1 {
		return nil, nil, false
	}
	index, ok := a.declaredInteger(init)
	if !ok || !zeroLiteral(init.Rhs[0]) {
		return nil, nil, false
	}
	condition, ok := loop.Cond.(*ast.BinaryExpr)
	if !ok {
		return nil, nil, false
	}
	bound, ok := a.strictBound(condition, index)
	if !ok {
		return nil, nil, false
	}
	if !a.counterStep(loop.Post, index) {
		return nil, nil, false
	}
	return index, bound, true
}

// strictBound returns the limit operand of one guard that admits the strict
// comparison in exactly its two spellings: the index on the left of < or the
// index on the right of >. Both stop the loop before the bound, so an index
// advanced to MaxInt is compared one last time and never incremented past it.
// The index must be the exact object on its required side, so an inclusive
// operator, a swapped operand order and a guard written over another object
// are each refused.
func (a *analyzer) strictBound(condition *ast.BinaryExpr, index *types.Var) (ast.Expr, bool) {
	switch condition.Op {
	case token.LSS:
		if a.objectOf(condition.X) == index {
			return condition.Y, true
		}
	case token.GTR:
		if a.objectOf(condition.Y) == index {
			return condition.X, true
		}
	}
	return nil, false
}

// indexedLengthGuard reports whether one guard operand is a call to the predeclared
// built-in len over exactly the parameter this loop is proved over.
func (a *analyzer) indexedLengthGuard(expr ast.Expr, parameter *types.Var) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return false
	}
	name, ok := call.Fun.(*ast.Ident)
	if !ok || name.Name != "len" || !a.evidence.isBuiltin(name) {
		return false
	}
	return a.objectOf(call.Args[0]) == parameter
}

// constantGuardCost reports whether one loop guard costs a constant, whether the rules
// settled that outright or only under the one precondition a built-in len carries.
//
// It is a guard of this rule and not a loosening of the composition test. Only the
// shadowing assumption a len call states is admitted, so a guard carrying any other
// precondition, or none at all beside an unsupported bound, is refused.
func constantGuardCost(class classification) bool {
	bound := class.bound
	if !bound.Supported() || bound.Growth != GrowthConstant || bound.Expression != "1" {
		return false
	}
	if !hasEvidence(bound.Evidence) {
		return false
	}
	switch bound.Certainty {
	case CertaintyEstablished:
		return true
	case CertaintyConditional:
		return len(bound.Assumptions) == 1 && bound.Assumptions[0] == lenShadowAssumption
	default:
		return false
	}
}

// zeroedAccumulator checks the declaration's opening statement and returns the object
// the fresh local it declares denotes.
//
// The accumulator has to be storage the declaration's own body declares ahead of the
// loop, from the literal zero, so it is a local the loops add up into rather than one of
// the parameters, one of the loop indices, or something another scope owns.
func (a *analyzer) zeroedAccumulator(statement ast.Stmt, declaration *ast.FuncDecl,
	loop ast.Node) (*types.Var, bool) {
	assign, ok := statement.(*ast.AssignStmt)
	if !ok || assign.Tok != token.DEFINE || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return nil, false
	}
	variable := a.objectOf(assign.Lhs[0])
	if variable == nil || !isInteger(variable.Type()) || !zeroLiteral(assign.Rhs[0]) {
		return nil, false
	}
	body := declaration.Body
	if body == nil || !variable.Pos().IsValid() || variable.Pos() <= body.Lbrace || variable.Pos() >= loop.Pos() {
		return nil, false
	}
	return variable, true
}

// zeroedPrelude accepts either spelling of the zeroed local a proof adds up into: the
// short declaration `c := 0` and the bare `var c int`, whose fixed-width storage the
// language itself starts at zero. Each spelling keeps its own checks; neither is
// broader than the other.
func (a *analyzer) zeroedPrelude(statement ast.Stmt, declaration *ast.FuncDecl,
	loop ast.Node) (*types.Var, bool) {
	if variable, ok := a.zeroedAccumulator(statement, declaration, loop); ok {
		return variable, true
	}
	return a.varZeroedLocal(statement, declaration, loop)
}

// resultIsPlainInt reports whether a declaration hands back exactly one unnamed
// result written as plain int.
func (a *analyzer) resultIsPlainInt(declaration *ast.FuncDecl) bool {
	results := declaration.Type.Results
	if results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 {
		return false
	}
	return a.isPlainInt(results.List[0].Type)
}

// isPlainInt requires the literal spelling int and a compatible resolved type.
func (a *analyzer) isPlainInt(expr ast.Expr) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == "int" && isInt(a.evidence.typeOf(expr))
}

// isInt checks the resolved type. The syntax check in isPlainInt excludes other spellings.
func isInt(typ types.Type) bool {
	basic, ok := types.Unalias(typ).(*types.Basic)
	return ok && basic.Kind() == types.Int
}

// returnsAccumulator reports whether one statement is an ordinary return handing back the
// accumulator and nothing else.
func (a *analyzer) returnsAccumulator(statement ast.Stmt, accumulator *types.Var) bool {
	returnStatement, ok := statement.(*ast.ReturnStmt)
	if !ok || len(returnStatement.Results) != 1 {
		return false
	}
	return a.objectOf(returnStatement.Results[0]) == accumulator
}

// indexedSlices returns the two distinct parameters of a declaration and the checker's
// own object for each.
//
// The parameter list has to hold exactly two names, each on a slice written `[]int`,
// both in the source and as the checker resolved it. A named slice type, an alias of
// one, an array, a third parameter, one name listed twice, and any element type other
// than plain int are each refused. The two objects are then compared by identity, which
// is what refuses a pair over the same slice written twice.
func (a *analyzer) indexedSlices(declaration *ast.FuncDecl) (*types.Var, *types.Var, bool) {
	var found [2]*types.Var
	for _, field := range declaration.Type.Params.List {
		if !a.plainIntSlice(field.Type) {
			return nil, nil, false
		}
		for _, name := range field.Names {
			variable, ok := a.evidence.defs[name].(*types.Var)
			if !ok || variable == nil {
				return nil, nil, false
			}
			switch {
			case found[0] == nil:
				found[0] = variable
			case found[1] == nil:
				found[1] = variable
			default:
				return nil, nil, false
			}
		}
	}
	if found[0] == nil || found[1] == nil {
		return nil, nil, false
	}
	return found[0], found[1], true
}

// indexedProduct checks the inner loop's one body statement and returns its syntax.
//
// The statement has to accumulate a product into the declaration's own accumulator, and
// each of the two factors has to read one element of one slice at that loop's own index.
// Every one of those references is matched by the checker's object, so an operand of
// another operator, an index belonging to the other loop, and a store anywhere but the
// accumulator are each refused.
func (a *analyzer) indexedProduct(body *ast.BlockStmt, accumulator *types.Var, outerSlice, outerIndex,
	innerSlice, innerIndex *types.Var) (ast.Stmt, bool) {
	assign, ok := a.addendInto(body, accumulator)
	if !ok {
		return nil, false
	}
	product, ok := assign.Rhs[0].(*ast.BinaryExpr)
	if !ok || product.Op != token.MUL {
		return nil, false
	}
	if !a.indexedTerm(product.X, outerSlice, outerIndex) || !a.indexedTerm(product.Y, innerSlice, innerIndex) {
		return nil, false
	}
	return assign, true
}

// addendInto requires one loop body to be a single += into the declaration's own
// accumulator and returns that statement.
func (a *analyzer) addendInto(body *ast.BlockStmt, accumulator *types.Var) (*ast.AssignStmt, bool) {
	if body == nil || len(body.List) != 1 {
		return nil, false
	}
	assign, ok := body.List[0].(*ast.AssignStmt)
	if !ok || assign.Tok != token.ADD_ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return nil, false
	}
	return assign, a.objectOf(assign.Lhs[0]) == accumulator
}

// indexedTerm reports whether one factor reads one element of one slice at one loop's
// own index.
func (a *analyzer) indexedTerm(expr ast.Expr, parameter, index *types.Var) bool {
	term, ok := expr.(*ast.IndexExpr)
	if !ok {
		return false
	}
	return a.objectOf(term.X) == parameter && a.objectOf(term.Index) == index
}

// Match an access immediately to the left of the given index, the one the descending
// indexed sum reads: the same slice at the same index minus the literal 1.
func (a *analyzer) indexedPredecessor(right ast.Expr, values, center *types.Var) bool {
	index, ok := right.(*ast.IndexExpr)
	if !ok || a.objectOf(index.X) != values {
		return false
	}
	term, ok := index.Index.(*ast.BinaryExpr)
	if !ok || term.Op != token.SUB || a.objectOf(term.X) != center {
		return false
	}
	return isIntegerLiteral(term.Y, "1")
}

// Match an access immediately to the right of the given index.
func (a *analyzer) indexedSuccessor(right ast.Expr, values, center *types.Var) bool {
	index, ok := right.(*ast.IndexExpr)
	if !ok || a.objectOf(index.X) != values {
		return false
	}
	term, ok := index.Index.(*ast.BinaryExpr)
	if !ok || term.Op != token.ADD || a.objectOf(term.X) != center {
		return false
	}
	return isIntegerLiteral(term.Y, searchUnit)
}

// innerIndexedLoop requires one indexed loop as the outer loop's only body statement.
func innerIndexedLoop(body *ast.BlockStmt) (*ast.ForStmt, bool) {
	if body == nil || len(body.List) != 1 {
		return nil, false
	}
	inner, ok := body.List[0].(*ast.ForStmt)
	return inner, ok
}

// plainIntSlice requires both the []int syntax and matching type evidence.
func (a *analyzer) plainIntSlice(expr ast.Expr) bool {
	slice, ok := expr.(*ast.ArrayType)
	if !ok || slice.Len != nil || !a.isPlainInt(slice.Elt) {
		return false
	}
	resolved, ok := types.Unalias(a.evidence.typeOf(expr)).(*types.Slice)
	return ok && isInt(resolved.Elem())
}

// conditionalNested builds the inclusive Θ(1 + outer·(inner + 1)) bound of one proved
// pair, conditional on the assumptions its built-in lengths carry.
func conditionalNested(evidence, assumptions []string, outer, inner Dimension, reason string) classification {
	return classification{
		bound: Bound{
			Kind:           Theta,
			Expression:     NestedExpression(outer.Symbol, inner.Symbol),
			Growth:         GrowthNestedRanges,
			Dimension:      outer,
			InnerDimension: inner,
			Certainty:      CertaintyConditional,
			Evidence:       evidence,
			Assumptions:    assumptions,
		},
		reason:      reason,
		assumptions: assumptions,
	}
}

// conditionalLinear builds the inclusive Θ(1 + symbol) bound of one target whose cost
// the rules proved only under the assumptions listed here.
func conditionalLinear(evidence, assumptions []string, dimension Dimension, reason string) classification {
	return classification{
		bound: Bound{
			Kind:        Theta,
			Expression:  linearExpression(dimension.Symbol),
			Growth:      GrowthLinear,
			Dimension:   dimension,
			Certainty:   CertaintyConditional,
			Evidence:    evidence,
			Assumptions: assumptions,
		},
		reason:      reason,
		assumptions: assumptions,
	}
}

func indexedLoopReason(outer, inner Dimension) string {
	return "The outer loop pays for setup once and starts " + outer.Symbol +
		" inner traversals. Each checks its guard " + inner.Symbol + " + 1 times."
}

func indexedInnerTimeReason(outer, inner Dimension) string {
	return "Each of the " + outer.Symbol + " outer iterations starts a fresh traversal of " +
		inner.Symbol + " elements, including a final failed guard check."
}

func indexedDeclarationReason(outer, inner Dimension) string {
	return "The function runs the loop pair once. Initializing and returning the accumulator " +
		"add constant work to Θ(" + NestedExpression(outer.Symbol, inner.Symbol) + ")."
}

func indexedTimeEvidence(outer, inner Dimension) []string {
	product := outer.Symbol + "·" + inner.Symbol
	return []string{
		"Each guard reads the length of a distinct slice parameter in constant time.",
		"Each index starts at zero and stops at its slice length. Both reads stay in bounds and neither index overflows.",
		"Each product and addition costs Θ(1), so " + product + " executions cost Θ(" + product + ") in total.",
		"An empty inner slice still requires one guard check per outer iteration.",
	}
}

func indexedInnerTimeEvidence(outer, inner Dimension) []string {
	return []string{
		"The inner guard runs " + inner.Symbol + " + 1 times per outer iteration.",
		"Each step uses constant-time integer arithmetic and two in-bounds reads.",
		"The outer loop enters this loop " + outer.Symbol + " times.",
	}
}

func indexedCountsEvidence(outer, inner Dimension) []string {
	return []string{
		"Each loop tests its guard once per iteration and once more before exiting.",
		"Each of the " + outer.Symbol + " outer iterations runs the inner body " + inner.Symbol + " times.",
		"An empty outer slice requires one outer guard check and no inner checks.",
	}
}

func indexedDeclarationEvidence() []string {
	return []string{
		"The only work outside the pair initializes and returns a local integer.",
		"Neither slice changes and control reaches the pair exactly once.",
	}
}

// indexedSumFacts checks the entire function for both scopes. Object
// identity ties the bound and access to the same slice and index.
// The addition also needs its own established constant cost.
//
// The header decides which access pairs with it: the offset read belongs to the positive
// countdown alone, and the ascending header and the inclusive countdown each read the
// element at the index itself.
func (a *analyzer) indexedSumFacts(declaration *ast.FuncDecl) (Dimension, integerDirection, bool) {
	if declaration.Body == nil || !a.sumSignature(declaration) || a.declarationHasProblems(declaration) {
		return Dimension{}, integerCountUp, false
	}
	body := declaration.Body.List
	if len(body) != 3 {
		return Dimension{}, integerCountUp, false
	}
	loop, ok := body[1].(*ast.ForStmt)
	if !ok {
		return Dimension{}, integerCountUp, false
	}
	// sumSignature has already established one field with one name, so this is the
	// one parameter object of the declaration.
	parameter, ok := a.searchParameter(declaration.Type.Params.List[0])
	if !ok {
		return Dimension{}, integerCountUp, false
	}
	accumulator, ok := a.zeroedPrelude(body[0], declaration, loop)
	if !ok || !a.returnsAccumulator(body[2], accumulator) {
		return Dimension{}, integerCountUp, false
	}
	index, direction, ok := a.indexedSumHeader(loop, parameter)
	if !ok {
		return Dimension{}, integerCountUp, false
	}
	assign, ok := a.addendInto(loop.Body, accumulator)
	if !ok {
		return Dimension{}, direction, false
	}
	// The exact access is what the ascending header and the inclusive countdown both
	// pair with, so only the positive countdown asks for its offset read instead.
	inBounds := a.indexedTerm(assign.Rhs[0], parameter, index)
	if direction == integerCountDown {
		inBounds = a.indexedPredecessor(assign.Rhs[0], parameter, index)
	}
	if !inBounds || !constantPerExecution(a.classifyStatement(assign)) {
		return Dimension{}, direction, false
	}
	return traversal{parameter: parameter}.dimension(), direction, true
}

// indexedSumOfLoop accepts only a direct loop in a matching function.
func (a *analyzer) indexedSumOfLoop(loop *ast.ForStmt) (Dimension, integerDirection, bool) {
	declaration, ok := a.directDeclaration(loop, loop.Body)
	if !ok {
		return Dimension{}, integerCountUp, false
	}
	return a.indexedSumFacts(declaration)
}

// composeIndexedSum accounts for initialization and return as well as the loop.
func (a *analyzer) composeIndexedSum(declaration *ast.FuncDecl) (classification, bool) {
	dimension, _, ok := a.indexedSumFacts(declaration)
	if !ok {
		return classification{}, false
	}
	return conditionalLinear(indexedSumDeclarationEvidence(dimension), indexedSumAssumptions(), dimension,
		indexedSumDeclarationReason(dimension)), true
}

func indexedSumAssumptions() []string { return []string{lenShadowAssumption} }

func indexedSumLoopReason(dimension Dimension) string {
	return "each loop entry costs Θ(1 + " + dimension.Symbol + ") for setup, one addition per element " +
		"and the final guard check"
}

func indexedSumDeclarationReason(dimension Dimension) string {
	return "each call costs Θ(1 + " + dimension.Symbol + ") for a single traversal plus constant work " +
		"to initialize and return the sum"
}

// indexedSumLoopEvidence states the proved direction of the traversal: only the clauses
// describing how the index travels and where it stops are directional, and the forward
// wording stays exactly as it was for the ascending sum.
func indexedSumLoopEvidence(dimension Dimension, direction integerDirection) []string {
	switch direction {
	case integerCountDown:
		return indexedSumCountdownLoopEvidence(dimension)
	case integerCountDownInclusive:
		return indexedSumInclusiveLoopEvidence(dimension)
	}
	return []string{
		"the index advances from zero by one while below len(" + dimension.Name + "), " +
			"so every access is in bounds and the increment cannot overflow",
		"each of the " + dimension.Symbol + " additions takes constant time",
		"a nil or empty slice still requires setup and one guard check",
	}
}

// The evidence names no index: it speaks of "the index" only, so it stays accurate
// whatever the loop's own names are.
func indexedSumCountdownLoopEvidence(dimension Dimension) []string {
	return []string{
		"the index starts at len(" + dimension.Name + ") and each pass subtracts exactly one " +
			"while the guard keeps it positive, so each pass reaches the next lower index safely",
		"while positive, the index is at most len(" + dimension.Name + "), so subtracting one " +
			"selects a position from zero through len(" + dimension.Name + ") - 1 and every " +
			"read is in bounds",
		"the guard stops the index at zero before it can be decremented again, so the update " +
			"cannot wrap even when the length is the integer type's maximum",
		"a nil or empty slice starts the index at zero, the guard fails immediately and the " +
			"loop performs no reads",
		"each of the " + dimension.Symbol + " additions takes constant time",
	}
}

// The reverse evidence starts where the last valid position is rather than at the length,
// and says so in the parameter's own name and never in the index's.
func indexedSumInclusiveLoopEvidence(dimension Dimension) []string {
	return []string{
		"the index starts at len(" + dimension.Name + ") - 1, the last valid position for a nonempty " +
			"slice, and each pass subtracts exactly one while the guard keeps it nonnegative, so each " +
			"pass reaches the next lower index safely",
		"a nonnegative index selects a position from zero through len(" + dimension.Name +
			") - 1, so every read is in bounds",
		"the guard stops the index at -1 before it can be decremented again, so the update cannot " +
			"wrap even when the length is the integer type's maximum and the start is one below it",
		"a nil or empty slice starts the index at -1, the guard fails immediately and the loop " +
			"performs no reads",
		"each of the " + dimension.Symbol + " additions takes constant time",
	}
}

func indexedSumDeclarationEvidence(dimension Dimension) []string {
	return []string{
		"the loop visits all " + dimension.Symbol + " elements once with constant work per element",
		"setup, the final guard check and the return take constant time even for an empty slice",
	}
}
