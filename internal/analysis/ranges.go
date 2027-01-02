package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// An exact trip count can coexist with an unknown cost per pass.
const rangeLoopReason = "the total cost of this range loop is not established"

// Preserve the same reason when reporting the enclosing cost.
const rangeLoopCause = rangeLoopReason

// linearLoopCause is the root cause an enclosing operation reports in place of a
// range loop whose inclusive cost the rules proved linear.
const linearLoopCause = "the inclusive cost of a range loop grows with the length of the slice it ranges over"

// The symbol a body count is stated in.
//
// A count has to name the size it counts in, and that name must not collide with the
// source: `n` is the symbol used by default, and `m` takes over when the ranged
// parameter is itself named `n`, so a definition never reads as though one letter
// named two different quantities. The choice is made once, here, and carried on the
// Dimension the count reports, so the symbol in the definition and the symbol the
// count is stated in are the same fact and cannot drift apart.
const (
	// tripsSymbol is the size symbol a body count is stated in.
	tripsSymbol = "n"
	// occupiedTripsSymbol replaces it when the ranged parameter already owns it.
	occupiedTripsSymbol = "m"
)

// classifyRange checks iteration counts and costs separately. An integer
// literal can give a constant cost without a count. A slice traversal can
// have an exact count even when its cost is unknown.
func (a *analyzer) classifyRange(loop *ast.RangeStmt) classification {
	// Integer literals have a fixed iteration count independent of all inputs.
	if literal, ok := loop.X.(*ast.BasicLit); ok && literal.Kind == token.INT {
		if class, ok := a.classifyIntRange(loop); ok {
			return class
		}
		return classification{reason: rangeLoopReason, cause: rangeLoopCause}
	}
	// A named nonnegative integer constant fixes the count the same way a literal
	// does. Only names the checker resolved to a constant are tried, so a slice or
	// parameter bound never pays the enclosing declaration's health check for a
	// count it cannot name. This attempt is no interception: a bound the shared
	// count reader refuses names no count here, and the rules below still see the
	// loop, so an integer parameter is proved as the whole of its declaration and a
	// slice parameter by the general traversal rules.
	if ident, ok := loop.X.(*ast.Ident); ok {
		if _, ok := a.evidence.object(ident).(*types.Const); ok {
			if class, ok := a.classifyIntRange(loop); ok {
				return class
			}
		}
	}
	// A range over an integer parameter is proved as the whole of its declaration, so
	// the loop's own per-entry bound comes from that same proof.
	if class, ok := a.integerLoopBound(loop); ok {
		return class
	}
	// Handle a supported conditional increment before the straight-line check.
	if shape, ok := a.conditionalFacts(loop); ok {
		return a.conditionalRange(shape)
	}
	// A fixed-count loop as the whole body costs a fixed number of steps per entry, so
	// the traversal is counted even though its body is not straight-line work.
	if class, ok := a.classifyFixedBodyRange(loop); ok {
		return class
	}
	trips, state, ok := a.rangeFacts(loop)
	class := classification{reason: rangeLoopReason, cause: rangeLoopCause, trips: trips}
	if fact, inner, nested := a.nestedFacts(loop); nested {
		class.nested = &fact
		if proved, ok := a.nestedTime(loop, fact, inner); ok {
			// The same proof already wrote the inner loop's own result into the memo.
			return classification{
				bound: proved.bound, reason: proved.reason, cause: nestedCause,
				trips: trips, nested: class.nested,
			}
		}
	}
	if !ok {
		return class
	}
	bound, ok := a.rangeTime(state)
	if !ok {
		return class
	}
	class.bound = bound.bound
	class.reason = bound.reason
	class.cause = linearLoopCause
	a.recordBodyWork(loop, state)
	return class
}

// traversal is what one range loop's trip-count rule is allowed to refer to.
//
// It is built once per loop from the checker's own objects and from the enclosing
// declaration itself, so every decision below is about objects and sites rather than
// about names or rendered text.
type traversal struct {
	// declaration is the function declaration whose own body holds the loop as a
	// direct statement.
	declaration *ast.FuncDecl
	// loop is the range statement the traversal belongs to.
	loop *ast.RangeStmt
	// parameter is the slice parameter the loop ranges over.
	parameter *types.Var
	// ranged holds the loop's own iteration variables, which the body may read but
	// may not store into.
	ranged []*types.Var
	// key is the loop's own fresh nonblank key, activated by traversalOf for the
	// direct body check alone and cleared again before the state leaves it. Every
	// other state leaves it nil, so no other rule gains the permission.
	key *types.Var
	// keyUsed records that the checked body indexed the parameter through key, so
	// the count and the time can explain the access. It is a record, not a permission.
	keyUsed bool
	// guardedCall records that the checked body held a direct call of an established
	// constant callee, so the count and the time can explain why such a call neither
	// ends the traversal nor disturbs the count. It records presence and never how many
	// calls the body holds. Like keyUsed it is a record and not a permission, and it is
	// read only over the state this loop's own body was checked with, so a call nowhere
	// near a proved body earns no clause.
	guardedCall bool
	// Only the direct body may use scalar conversions in this allowlist, and the
	// direct body carries the constant-operand permission for a quotient, a
	// remainder or a shift that binaryCompletes reads; a traversal lift's closing
	// return carries the same constant reading through constantReturnOperands.
	inRangeBody bool
	// Set by returnedOperandsComplete on a local copy of a state holding a real
	// loop, so a traversal lift's closing return alone reads quotients, remainders
	// and shifts under the body's constant-operand decision: no key, call,
	// conversion or index, and no other statement, consumer or state.
	constantReturnOperands bool
}

// rangeFacts establishes what one range loop can state: the exact number of times
// its body is entered per entry into that loop, and the traversal state every rule
// about the loop rests on.
//
// The count is the slice's length, evaluated once at range entry. Go evaluates the
// range expression a single time, so the length the traversal runs over is the length
// the slice descriptor held when the loop was entered — not the length any other read
// of that slice in the file held, and not a value the loop itself can change, since a
// body has no way to reach the descriptor it ranges over.
//
// The count is nil when no rule supports the shape, and the state is absent exactly
// then: there is nothing to state the count or the time in.
func (a *analyzer) rangeFacts(loop *ast.RangeStmt) (*Trips, traversal, bool) {
	state, ok := a.traversalOf(loop)
	if !ok {
		return nil, traversal{}, false
	}
	symbol := state.dimension().Symbol
	evidence := traversalEvidence(symbol,
		"every statement of the body is on the allowlist of straight-line fixed-width scalar operations "+
			"that complete, so no path leaves the traversal early")
	if state.keyUsed {
		evidence = append(evidence, rangeKeyEvidence)
	}
	if state.guardedCall {
		evidence = append(evidence, guardedCallEvidence)
	}
	return &Trips{
		Scope:     "per entry into this loop",
		Dimension: state.dimension(),
		Certainty: CertaintyEstablished,
		Evidence:  evidence,
	}, state, true
}

// traversalEvidence combines the shared range facts with the reason
// this particular body completes every iteration.
func traversalEvidence(symbol, body string) []string {
	return []string{
		"the loop is a direct statement of a non-generic function declaration's own body, so every " +
			"statement of that body belongs to one invocation and none of them is shared",
		"the ranged expression is that declaration's own slice parameter of fixed-width scalar elements, " +
			"matched by the checker's own object identity and never by name",
		"Go evaluates the range expression once, so " + symbol + " is the length the slice held at range " +
			"entry, and a nil or empty slice gives zero",
		body,
		"the checker reported no problem anywhere in the enclosing declaration, so its evidence is " +
			"complete rather than partly missing",
	}
}

// The size symbol depends on the parameter name. Keep this evidence independent of it.
const rangeKeyEvidence = "the fresh range key stays in bounds because the body cannot change the key or " +
	"the slice length"

// guardedCallEvidence names why the direct calls of established constant callees inside a
// proved body neither end the traversal nor disturb the count. It states no count of its
// own: the clause says every accepted call is a fixed cost the body holds to complete,
// and the actuals are charged where they sit by the ordinary typed rules.
const guardedCallEvidence = "every direct call this body holds is of an established constant callee, a guarded " +
	"free function whose own declaration the ordinary rules already proved a whole Θ(1) with real evidence, " +
	"which the rules hold to run to its end and to store only into storage that declaration owns, and whose " +
	"one actual passes the operand checks this body applies to every other, so no such call can leave the " +
	"traversal early, reach the loop's own iteration variables or the length its count names, and each costs " +
	"a fixed number of steps at the entry that holds it"

// dimension states the input size this loop's count and its bound are stated in.
//
// One call produces it for both, so the symbol the count is written in and the symbol
// the bound is written in are the same letter and cannot drift apart.
func (t traversal) dimension() Dimension {
	name := t.parameter.Name()
	symbol := dimensionSymbolFor(name)
	return Dimension{Name: name, Symbol: symbol, Definition: symbol + " = len(" + name + ")"}
}

// rangeConstant checks a copy so other rules still see the original assumptions.
func (a *analyzer) rangeConstant(class classification) bool {
	if a.settled != nil {
		settleActiveSetAssumption(&class.bound, a.settled)
	}
	return constantPerExecution(class)
}

// rangeTime establishes the inclusive time of one eligible range loop: one fixed
// setup, then one range control step and one body entry per element of the slice the
// loop ranges over, each body entry costing a fixed number of machine steps.
//
// The count alone establishes nothing. It says how many times the body is entered and
// says nothing about what one entry costs, so the cost is asked of the body directly:
// every statement of the body must carry an established, unconditional Θ(1) bound
// with real evidence and no assumption, which is a typed test on each statement's own
// classification and not a reading of the allowlist that let the count stand. An
// empty body passes vacuously — control still runs, so the setup and the range
// control remain, and those are what the Θ(1) and the size in the bound are.
//
// Nothing is counted twice. Each body statement's bound is per execution of that
// statement and the loop's bound is the sum over its entries, so a statement's own
// per-execution result stays Θ(1) on its own result and is not restated inside the
// loop's.
func (a *analyzer) rangeTime(state traversal) (classification, bool) {
	for _, statement := range state.loop.Body.List {
		if !a.rangeConstant(a.classifyStatement(statement)) {
			return classification{}, false
		}
	}
	dimension := state.dimension()
	evidence := linearTimeEvidence(dimension.Symbol)
	if state.keyUsed {
		evidence = append(evidence, rangeKeyEvidence)
	}
	if state.guardedCall {
		evidence = append(evidence, guardedCallEvidence)
	}
	return linear(evidence, dimension, rangeTimeReason(dimension.Symbol)), true
}

// rangeTimeReason states why an eligible range loop's inclusive time is linear in
// the size its body count is stated in. The reason names the size and the scope, so
// a reader never has to recover either from the bound alone.
func rangeTimeReason(symbol string) string {
	return "the inclusive cost per entry into this loop is Θ(1 + " + symbol + "): one fixed setup, " +
		symbol + " range control steps, and one Θ(1) body entry per step, where " + symbol +
		" is the length the ranged slice held at range entry"
}

// linearTimeEvidence names the facts that establish one range loop's inclusive
// Θ(1 + symbol) bound, one clause per fact.
func linearTimeEvidence(symbol string) []string {
	return []string{
		"the exact body count is established for this very loop, so it enters its body exactly " + symbol +
			" times per entry into it and zero times over a nil or empty slice",
		"every statement of the body carries an established unconditional Θ(1) bound with real evidence " +
			"and no assumption, so each of those entries costs a fixed number of machine steps",
		"the loop's setup is one fixed number of steps performed once per entry into the loop, and it is " +
			"counted even when the slice is empty, which is what the 1 in the bound is",
		"range control costs one fixed number of steps per body entry in the source-level abstract model, " +
			"so the " + symbol + " control steps and the " + symbol + " body entries are the size in the bound",
	}
}

// recordBodyWork records the cumulative work of every direct statement of one proved
// range body, keyed by each statement's own node.
//
// Callers establish Θ(1) per statement and an exact count for the range.
// The cumulative cost explains the loop total and is already included in it.
func (a *analyzer) recordBodyWork(loop *ast.RangeStmt, state traversal) {
	dimension := state.dimension()
	for _, statement := range loop.Body.List {
		a.cumulative[statement] = &Cumulative{
			Loop:       a.nodes[loop].Range.Start.Line,
			Over:       CumulativeRange,
			Scope:      cumulativeScope(CumulativeRange),
			Dimension:  dimension,
			Kind:       Theta,
			Expression: dimension.Symbol,
			Count:      dimension.Symbol,
			Certainty:  CertaintyEstablished,
			Evidence:   cumulativeEvidence(dimension.Symbol),
		}
	}
}

// cumulativeScope states what the work of one cumulative record is measured over, in
// the kind of loop that holds the statement.
//
// One sentence serves both loops whose bodies the rules count exactly, because what is
// measured is the same in each — a single entry into the enclosing loop — and only the
// kind of that loop differs, which the record's own Over field names.
func cumulativeScope(over CumulativeLoop) string {
	return "one entry into the enclosing " + over.String() + " loop"
}

// cumulativeEvidence names the facts that establish one statement's cumulative work
// over one entry into its loop, one clause per fact.
func cumulativeEvidence(symbol string) []string {
	return []string{
		"the enclosing range loop is proved linear, so the exact number of times it enters its body per entry " +
			"into it is established for that very loop",
		"each iteration executes this direct body statement once, for a total of " + symbol +
			" executions per entry into the loop, and none for an empty or nil slice",
		"the statement's own inclusive time is an established unconditional Θ(1) bound with real evidence and " +
			"no assumption, so one execution costs a fixed number of machine steps",
		"the cumulative work is those per-execution costs taken over the count one entry performs, so it is " +
			"Θ(" + symbol + ") and zero where the size is zero",
	}
}

// dimensionSymbolFor returns the size symbol a body count over a parameter of the
// given name is stated in.
//
// The default symbol is the one a body count is written in, and it yields when the
// source already uses that name for the parameter itself: `func F(n []int)` would
// otherwise define n as the length of n while the loop's own body reads n as the
// slice. The definition is built from the returned symbol and the parameter's own
// name, so the two halves of the sentence always name the same quantity.
func dimensionSymbolFor(parameterName string) string {
	if parameterName == tripsSymbol {
		return occupiedTripsSymbol
	}
	return tripsSymbol
}

// traversalOf gathers everything the trip-count rule needs for one loop, and refuses
// the loop at the first fact the rules cannot establish.
//
// The loop's own key is activated for this body check alone and cleared again before
// the state is returned, so the one indexed access it admits never leaks into the
// work a caller checks around the loop.
func (a *analyzer) traversalOf(loop *ast.RangeStmt) (traversal, bool) {
	state, ok := a.traversalHeader(loop)
	if !ok {
		return traversal{}, false
	}
	state.key = a.freshRangeKey(loop)
	state.inRangeBody = true
	if !a.bodyCompletes(state.loop.Body, &state) {
		return traversal{}, false
	}
	if a.declarationHasProblems(state.declaration) {
		return traversal{}, false
	}
	state.key = nil
	state.inRangeBody = false
	return state, true
}

// traversalHeader gathers the shape facts every rule about one range loop rests on:
// the enclosing declaration, a header that declares its own iteration variables, the
// slice parameter the loop ranges over, and the objects the header binds.
//
// It stops before asking what the body does, so a rule that accounts for a body the
// straight-line allowlist refuses can rest on the same facts the trip count does and
// add only its own question about the body.
func (a *analyzer) traversalHeader(loop *ast.RangeStmt) (traversal, bool) {
	declaration, ok := a.directDeclaration(loop, loop.Body)
	if !ok || !declaresFreshVariables(loop) {
		return traversal{}, false
	}
	parameter, ok := a.rangeParameter(loop, declaration)
	if !ok {
		return traversal{}, false
	}
	state := traversal{declaration: declaration, loop: loop, parameter: parameter}
	if !a.collectRangedVariables(loop, &state) {
		return traversal{}, false
	}
	return state, true
}

// directDeclaration returns the function declaration whose own body holds one
// statement as a direct statement, and whether that declaration states a count at
// all.
//
// The statement belongs to the declaration when discovery's own record says both
// that the innermost function enclosing it is a function declaration and that the
// node immediately enclosing it is that declaration's own body. Those two
// identities are what refuse everything else: a statement inside a function literal
// is enclosed by the literal and not by the declaration, and a statement inside a
// conditional, a nested block, another loop, or a label is a statement of that inner
// construct rather than of the body. No enclosing file is rescanned to reach the
// answer.
//
// A generic declaration is refused for both of its forms. Its own type parameters
// make its cost depend on type arguments this analysis does not see, and a receiver
// that mentions a type parameter makes a method generic in the same way even when
// its signature lists none.
func (a *analyzer) directDeclaration(statement ast.Node, body *ast.BlockStmt) (*ast.FuncDecl, bool) {
	if body == nil {
		return nil, false
	}
	discovered := a.nodes[statement]
	if discovered == nil || discovered.Func == nil || discovered.Parent == nil {
		return nil, false
	}
	declaration, ok := discovered.Func.Node.(*ast.FuncDecl)
	if !ok || discovered.Parent.Node != declaration.Body {
		return nil, false
	}
	if declaration.Type.TypeParams != nil || a.isGenericReceiver(declaration.Recv) {
		return nil, false
	}
	return declaration, true
}

// isGenericReceiver reports whether a method's receiver is generic, and therefore
// whether the declaration states a trip count at all.
//
// The question is asked of the resolved type, not of the source spelling: only a
// receiver that resolves to an ordinary named type — one that declares no type
// parameters of its own — is admitted. Everything else is generic or unknown, which
// is how `func (b *Box[T])` and `func (b Box[T])` are refused for what `func (b box)`
// and `func (b *box)` are not, however each is spelled. A receiver the checker typed
// nothing for is refused with the rest of the unresolved evidence, because the
// declaration's genericity is then unknown and a count is a claim.
func (a *analyzer) isGenericReceiver(receiver *ast.FieldList) bool {
	if receiver == nil {
		return false
	}
	for _, field := range receiver.List {
		if !a.receiverIsOrdinary(field.Type) {
			return true
		}
	}
	return false
}

// receiverIsOrdinary reports whether a receiver type expression resolves to an
// ordinary named type: one that declares no type parameters of its own.
//
// A pointer is unwrapped once, which is how the pointer form of a receiver is put on
// the same footing as the value form rather than skipped past: `func (b *Box[T])`
// resolves to a pointer to a named type that declares one type parameter, and that is
// a generic receiver exactly as `func (b Box[T])` is.
//
// Admitting the shape is a positive test, not the absence of a known generic. A type
// parameter, a doubly indirect pointer, an array, a struct, and an interface are not
// receivers a method may have, so they resolve to something this test does not admit
// and are refused along with everything the checker typed nothing for.
func (a *analyzer) receiverIsOrdinary(expr ast.Expr) bool {
	if expr == nil {
		return false
	}
	resolved := types.Unalias(a.evidence.typeOf(expr))
	pointer, ok := resolved.(*types.Pointer)
	if ok {
		resolved = types.Unalias(pointer.Elem())
	}
	named, ok := resolved.(*types.Named)
	return ok && named.Obj().Pkg() != nil && named.TypeParams().Len() == 0
}

// declaresFreshVariables reports whether a loop's header declares its own iteration
// variables rather than assigning to storage that already exists.
//
// A bare `for range` header names no variable at all, and an ordinary `:=` header
// declares fresh ones per entry. An `=` header writes into storage the enclosing
// declaration owns, so the body can reach and change what the traversal reads, and it
// names no variable this rule could name either.
func declaresFreshVariables(loop *ast.RangeStmt) bool {
	if loop.Key == nil && loop.Value == nil {
		return true
	}
	return loop.Tok == token.DEFINE
}

// rangeParameter returns the slice parameter a loop ranges over, and the checker's own
// object for it.
//
// The match is by identity, in both directions. The expression the loop ranges over
// must denote a variable, and that variable must be the very object the declaration's
// parameter list declares for one of its names: a local, a field, a package-level
// variable, a call result, a selector, and a shadowed name are all different objects
// and are all refused.
//
// The parameter must also be a slice whose elements are fixed-width scalars. The
// element's width is part of the shape the rule describes whether or not the body ever
// reads an element, and an unresolved or invalid element type states no width, so it
// is refused with everything else.
func (a *analyzer) rangeParameter(loop *ast.RangeStmt, declaration *ast.FuncDecl) (*types.Var, bool) {
	ident, ok := loop.X.(*ast.Ident)
	if !ok {
		return nil, false
	}
	variable, ok := a.evidence.object(ident).(*types.Var)
	if !ok {
		return nil, false
	}
	parameter := a.declaredParameter(declaration, variable)
	if parameter == nil {
		return nil, false
	}
	slice, ok := underlyingOf(parameter.Type()).(*types.Slice)
	if !ok || !isFixedWidthScalar(slice.Elem()) {
		return nil, false
	}
	return parameter, true
}

// declaredParameter returns the parameter of a declaration that denotes one object,
// or nil when no parameter of it does.
//
// Every name in the parameter list is resolved through the checker's own definitions
// and compared by object identity with the object the loop's expression denotes, so a
// parameter that shares a name with something else is not thereby mistaken for it.
func (a *analyzer) declaredParameter(declaration *ast.FuncDecl, variable *types.Var) *types.Var {
	for _, field := range declaration.Type.Params.List {
		for _, name := range field.Names {
			if declared, ok := a.evidence.defs[name].(*types.Var); ok && declared == variable {
				return declared
			}
		}
	}
	return nil
}

// collectRangedVariables records the loop's own iteration variables, which the body
// may read but may not store into.
//
// A blank identifier declares no storage and is skipped. A header shape this rule
// accepts always names its variables plainly, so anything else is refused rather than
// reasoned about.
func (a *analyzer) collectRangedVariables(loop *ast.RangeStmt, state *traversal) bool {
	for _, expr := range []ast.Expr{loop.Key, loop.Value} {
		if expr == nil {
			// No iteration variable is declared for this half of the header.
			continue
		}
		ident, ok := expr.(*ast.Ident)
		if !ok {
			return false
		}
		if ident.Name == "_" {
			continue
		}
		variable, ok := a.evidence.object(ident).(*types.Var)
		if !ok {
			return false
		}
		state.ranged = append(state.ranged, variable)
	}
	return true
}

// freshRangeKey identifies the nonblank key declared by this range header.
func (a *analyzer) freshRangeKey(loop *ast.RangeStmt) *types.Var {
	if loop.Key == nil || loop.Tok != token.DEFINE {
		return nil
	}
	ident, ok := loop.Key.(*ast.Ident)
	if !ok || ident.Name == "_" {
		return nil
	}
	variable, ok := a.evidence.defs[ident].(*types.Var)
	if !ok {
		return nil
	}
	return variable
}

// bodyCompletes reports whether every statement of a loop body runs to completion.
//
// An empty body completes trivially: nothing in it can end the traversal early, and
// the count is a statement about the traversal, not about the work it does. Every
// other shape is refused by omission.
func (a *analyzer) bodyCompletes(body *ast.BlockStmt, state *traversal) bool {
	if body == nil {
		return false
	}
	for _, statement := range body.List {
		if !a.statementCompletes(statement, state) {
			return false
		}
	}
	return true
}

// statementCompletes reports whether one body statement is on the allowlist of
// straight-line operations that cannot end a traversal early.
//
// Everything else is refused by omission rather than by check: a conditional, a
// return, a break, a continue, a goto, a label, a call, a defer, a go statement, a
// channel operation, a send, a select, a switch, a type assertion, a nested loop, and
// a declaration all fall to the default, because each either ends the traversal on
// some path or performs work the rules do not cover.
func (a *analyzer) statementCompletes(statement ast.Stmt, state *traversal) bool {
	switch node := statement.(type) {
	case *ast.AssignStmt:
		return a.assignmentCompletes(node, state)
	case *ast.IncDecStmt:
		return a.incrementDestination(node.X, state)
	case *ast.ExprStmt:
		return a.operandIsScalar(node.X, state)
	default:
		return false
	}
}

// isAccumulatingAssign reports whether an assignment token stores a computed value
// into existing or fresh scalar storage.
//
// Simple assignments and compound operations are allowed on completing scalar paths.
// A divisor can be zero and a shift count can be negative, so /=, %=, <<= and >>=
// stay out. Destination and operand checks are separate.
func isAccumulatingAssign(tok token.Token) bool {
	switch tok {
	case token.DEFINE, token.ASSIGN,
		token.ADD_ASSIGN, token.SUB_ASSIGN, token.MUL_ASSIGN,
		token.AND_ASSIGN, token.OR_ASSIGN, token.XOR_ASSIGN, token.AND_NOT_ASSIGN:
		return true
	default:
		return false
	}
}

// assignmentCompletes reports whether a simple assignment or short declaration keeps
// the traversal running.
func (a *analyzer) assignmentCompletes(assign *ast.AssignStmt, state *traversal) bool {
	if !isAccumulatingAssign(assign.Tok) {
		return false
	}
	for _, target := range assign.Lhs {
		if !a.storeIsAllowed(target, state) {
			return false
		}
	}
	for _, value := range assign.Rhs {
		if !a.operandIsScalar(value, state) {
			return false
		}
	}
	return true
}

// incrementDestination reports whether an increment or decrement writes to storage the
// traversal is independent of.
//
// The target is classified as the destination it is and not as an operand: a shape the
// rules justify no store for is refused here as well, whatever it reads like when it is
// evaluated. On top of that the target must be storage the store allowlist admits —
// local fixed-width scalar storage, or one element of the ranged parameter at the
// loop's own activated key — and never one of the loop's own iteration variables.
func (a *analyzer) incrementDestination(target ast.Expr, state *traversal) bool {
	if !a.destination(target).supported() {
		return false
	}
	return a.storeIsAllowed(target, state)
}

// storeIsAllowed reports whether a statement's target is fixed-width storage the body
// owns, one element of the ranged parameter at the loop's own activated key, or
// neither: it is never one of the loop's own iteration variables.
func (a *analyzer) storeIsAllowed(target ast.Expr, state *traversal) bool {
	if a.isRangedVariable(target, state) {
		return false
	}
	if a.rangeKeyAccess(target, state) {
		return true
	}
	return a.isKnownVariable(target, state)
}

// rangeKeyAccess checks both operand identities and the cost of the access.
// Only the direct body of the range loop has an active key.
func (a *analyzer) rangeKeyAccess(expr ast.Expr, state *traversal) bool {
	if state.parameter == nil || state.key == nil {
		return false
	}
	if !a.indexedTerm(expr, state.parameter, state.key) {
		return false
	}
	if !constantPerExecution(a.classifyExpr(expr)) {
		return false
	}
	state.keyUsed = true
	return true
}

// isRangedVariable reports whether an expression refers to one of the loop's own
// iteration variables.
//
// The comparison is between the objects the checker resolved, not between names, so a
// distinct variable that happens to share an iteration variable's name is a different
// object and is accepted.
func (a *analyzer) isRangedVariable(expr ast.Expr, state *traversal) bool {
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return false
	}
	variable, _ := a.evidence.object(ident).(*types.Var)
	if variable == nil {
		return false
	}
	for _, ranged := range state.ranged {
		if variable == ranged {
			return true
		}
	}
	return false
}

// isKnownVariable reports whether an expression refers only to fixed-width storage the
// rules recognize: declared inside the enclosing declaration, and never the slice
// parameter the loop ranges over.
//
// Only an identifier is a reference here. A selector, an index, a dereference, a call,
// and every other shape are refused, because each performs work or reaches storage the
// allowlist does not cover.
func (a *analyzer) isKnownVariable(expr ast.Expr, state *traversal) bool {
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return false
	}
	variable, ok := a.evidence.object(ident).(*types.Var)
	if !ok || variable == state.parameter || !isFixedWidthScalar(variable.Type()) {
		return false
	}
	return a.isDeclaredInside(variable, state)
}

// isDeclaredInside reports whether an object is declared inside the enclosing
// declaration's own span.
//
// The test compares the object's own declaration position with the declaration's own
// first and last position. Both are token positions from the one file set this analysis
// built, and positions inside a file set are ordered and disjoint per file, so a
// position between those two bounds belongs to that declaration and to nothing in any
// other file. No offset is computed from rendered source and no file is rescanned.
//
// A package-level variable is refused: it is declared outside every function and may be
// shared, so nothing an increment does to it is established here.
func (a *analyzer) isDeclaredInside(variable *types.Var, state *traversal) bool {
	position := variable.Pos()
	declaration := state.declaration
	if position == token.NoPos || !position.IsValid() || declaration == nil {
		return false
	}
	return position >= declaration.Pos() && position < declaration.End()
}

// declarationHasProblems reports whether the checker reported a problem anywhere
// inside one declaration, so a claim resting on the whole declaration is refused.
func (a *analyzer) declarationHasProblems(declaration *ast.FuncDecl) bool {
	return a.unsound(a.nodes[declaration])
}

// operandIsScalar reports whether an expression is straight-line fixed-width scalar
// work over storage the rules recognize.
//
// A division, a remainder and a shift complete only on the shared constant-operand
// premise binaryCompletes states: a checked integer literal or named constant divisor
// or count, strictly positive for `/` and `%` and nonnegative for a shift, with a
// runtime count refused even where unsigned. An operation the rules classify as
// constant per execution can still panic, so it may not complete the iteration on
// its own. A call, a dereference, a selector, a composite literal, and a function
// value are refused by the same test — none of them is on the allowlist. A call carries two
// exceptions, both confined to the direct body being checked: the scalar conversion the
// conversion gate reads, and a direct call of an established constant callee whose own
// body the route already holds to run to its end. An index is refused
// too, with the single exception the activated range key carries: one element of the
// ranged parameter read at the loop's own key, which only a state carrying that key
// admits, and only while its own direct body is being checked.
func (a *analyzer) operandIsScalar(expr ast.Expr, state *traversal) bool {
	switch node := expr.(type) {
	case *ast.Ident:
		// A constant contributes a value without reading mutable storage.
		return a.isKnownVariable(node, state) || a.knownScalarConstant(node)
	case *ast.BasicLit:
		return isNumericLiteral(node)
	case *ast.CallExpr:
		// A constant cost alone cannot exclude a panic in the argument.
		name, ok := node.Fun.(*ast.Ident)
		if !state.inRangeBody || !ok || len(node.Args) != 1 {
			return false
		}
		if target, ok := a.evidence.object(name).(*types.TypeName); ok {
			return !a.evidence.brokenTypeNames[target] && a.operandIsScalar(node.Args[0], state) &&
				a.rangeConstant(a.classifyExpr(node))
		}
		return a.guardedCalleeOperand(node, name, state)
	case *ast.IndexExpr:
		return a.rangeKeyAccess(node, state)
	case *ast.BinaryExpr:
		return a.binaryCompletes(node, state)
	case *ast.UnaryExpr:
		return isScalarUnary(node.Op) && a.operandIsScalar(node.X, state)
	case *ast.ParenExpr:
		return a.operandIsScalar(node.X, state)
	default:
		return false
	}
}

// guardedCalleeOperand reports whether one direct call of an established constant callee
// is straight-line work inside this range body.
//
// The gate asks only that the callee is admitted, that its own body runs to its end and
// that every store it makes lands in storage that declaration owns, that its one actual
// passes the same operand checks as any other, and that the call's own typed cost is an
// established unconditional Θ(1) with no assumption. The first three are safety facts a
// cost does not state, so a callee that may not complete, a callee that writes elsewhere
// and a callee the route does not admit all refuse here even where a bound exists.
//
// Only state.inRangeBody carries the permission: the direct body alone holds it, and a
// value range needs no activated key. A body may hold as many such calls as it likes,
// independent or nested, each asked here on its own; the gate records that one happened
// and never how many.
func (a *analyzer) guardedCalleeOperand(call *ast.CallExpr, name *ast.Ident, state *traversal) bool {
	callee, ok := a.evidence.object(name).(*types.Func)
	if !ok {
		return false
	}
	admission := a.guardedCallee(callee)
	if !admission.admitted || !admission.completes || !admission.keepsStoresLocal {
		return false
	}
	if !a.operandIsScalar(call.Args[0], state) || !a.rangeConstant(a.classifyExpr(call)) {
		return false
	}
	state.guardedCall = true
	return true
}

// isNumericLiteral accepts numeric and rune constants for scalar range bodies.
func isNumericLiteral(literal *ast.BasicLit) bool {
	switch literal.Kind {
	case token.INT, token.FLOAT, token.IMAG, token.CHAR:
		return true
	default:
		return false
	}
}

// binaryCompletes reports whether a binary expression is fixed-width scalar arithmetic
// or comparison over storage the rules recognize.
//
// A quotient, a remainder and a shift complete only where the rules carry the
// constant-operand permission — inside the direct range body (state.inRangeBody) or
// in the operands of a traversal lift's closing return (state.constantReturnOperands)
// — and only on the constant-operand premise operandIsScalar states; the recursive
// operand checks, the width class and every other gate below still run, so the
// permission reaches the constant reading alone and never a trap inside an operand.
func (a *analyzer) binaryCompletes(binary *ast.BinaryExpr, state *traversal) bool {
	if !isComparison(binary.Op) && !isArithmetic(binary.Op) {
		return false
	}
	switch binary.Op {
	case token.QUO, token.REM, token.SHL, token.SHR:
		if (!state.inRangeBody && !state.constantReturnOperands) || a.haltedBy(binary) {
			return false
		}
	}
	if !a.operandIsScalar(binary.X, state) || !a.operandIsScalar(binary.Y, state) {
		return false
	}
	return a.resolvedScalar(binary) && a.sameWidthClass(binary.X, binary.Y)
}
