package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// A failed proof applies to this loop, even if other loops in the same file qualify.
const forLoopReason = "the analysis could not prove this loop's total cost from its control flow and body"

// halvingLoopReason is the reason a halving loop reports about its own cost when the
// rules established its counts but not their composition into a cost.
const halvingLoopReason = "the inclusive cost of a halving loop is not established; composing its exact " +
	"counts with the cost of its body is not performed here"

// halvingLoopCause is the root cause an enclosing operation reports in place of such
// a halving loop's whole reason.
const halvingLoopCause = "the inclusive cost of a halving loop is not composed"

// The literals the canonical shape is written with, matched as the source's own
// integer literal tokens and never as a name or as text inside a string.
//
// The guard admits the values above halvingGuard or, in the two inclusive spellings,
// from halvingInclusive up. Both admit the same values, so both give the loop the same
// counts, bound and lift; what differs is the wording the evidence names.
const (
	halvingGuard      = "1"
	halvingInclusive  = "2"
	halvingDivisor    = "2"
	halvingShiftCount = "1"
)

// halvingComparison is the comparison one halving guard performs, as the evidence names
// it: the phrase that says how the parameter relates to the threshold, and the source
// text of the threshold's own integer literal.
//
// Both are read off the one condition the shape matched, so the counts' evidence and the
// bound's evidence quote the comparison the source really carries instead of restating
// one spelling of it.
type halvingComparison struct {
	// phrase says how the guarded parameter relates to the threshold: "above" for a
	// comparison that refuses the threshold itself, "at least" for one that admits it.
	phrase string
	// literal is the source text of the threshold's integer literal.
	literal string
}

// halvingComparisonOf names the comparison one of the shape's own guard operators
// performs, and refuses every other operator.
//
// The match is on the operator's own token and nothing else, so the threshold is the
// literal each spelling is written with: `>` and `<` compare above the integer literal
// one, and `>=` and `<=` compare from the integer literal two up. Both pairs admit the
// same values, so the two counts and the bound are the same for all four.
func halvingComparisonOf(operator token.Token) (halvingComparison, bool) {
	switch operator {
	case token.GTR, token.LSS:
		return halvingComparison{phrase: "above", literal: halvingGuard}, true
	case token.GEQ, token.LEQ:
		return halvingComparison{phrase: "at least", literal: halvingInclusive}, true
	default:
		return halvingComparison{}, false
	}
}

// halvingGuardOperands reports which side of one halving guard holds the guarded
// parameter and which side holds the threshold's integer literal.
//
// A guard reads the parameter on its left for `>` and `>=`, and on its right for `<` and
// `<=`. Which side that is is settled by the operator alone, and the parameter is then
// matched by the checker's own object identity as every other reference is.
func halvingGuardOperands(condition *ast.BinaryExpr) (ast.Expr, ast.Expr, bool) {
	switch condition.Op {
	case token.GTR, token.GEQ:
		return condition.X, condition.Y, true
	case token.LSS, token.LEQ:
		return condition.Y, condition.X, true
	default:
		return nil, nil, false
	}
}

// halvingOperation is the one operation a halving loop's body performs on the parameter
// it guards: a division by two, or a right shift by one place. Both halve a value the
// guard admits, so both give the loop the same counts, bound and lift; what differs is
// the wording of the evidence, which names the operation the source really performs.
type halvingOperation struct {
	// literal is the source text of the integer literal the parameter is halved by:
	// the divisor for a division and the shift count for a right shift.
	literal string
	// shift reports whether the operation is a right shift rather than a division.
	shift bool
}

// halvingOperationOf names the halving operation one of the shape's own operators
// performs, and refuses every other operator.
//
// The match is on the operator's own token and nothing else, so a different operator,
// a left shift and a shift by a variable count are all something else and are all
// refused however they are spelled.
func halvingOperationOf(operator token.Token) (halvingOperation, bool) {
	switch operator {
	case token.QUO, token.QUO_ASSIGN:
		return halvingOperation{literal: halvingDivisor}, true
	case token.SHR, token.SHR_ASSIGN:
		return halvingOperation{literal: halvingShiftCount, shift: true}, true
	default:
		return halvingOperation{}, false
	}
}

// by names the literal the parameter is halved by, in the phrase both the counts'
// evidence and the bound's evidence use for the shape's own match.
func (operation halvingOperation) by() string {
	if operation.shift {
		return "by a right shift of " + operation.literal + " place"
	}
	return "by the integer literal " + operation.literal
}

// shrinks states what the operation does to a value the guard admits and so how many
// times the body then runs: one clause of the two counts' evidence.
func (operation halvingOperation) shrinks(symbol string) string {
	if operation.shift {
		return "an integer right shift by " + operation.literal + " place on a value above " + halvingGuard +
			" is the floor of half of it, so it strictly decreases the value and reaches " + halvingGuard +
			", where the guard fails, so the body runs " + halvingFormula(symbol) + " times per entry into " +
			"this loop"
	}
	return "integer division by " + operation.literal + " on a value above " + halvingGuard +
		" strictly decreases it and reaches " + halvingGuard + ", where the guard fails, so the body runs " +
		halvingFormula(symbol) + " times per entry into this loop"
}

// step names the halving operation in the clause that says what one unit of the bound
// is measured against; the counter form's tally pluralizes the same word.
func (operation halvingOperation) step() string {
	if operation.shift {
		return "right shift"
	}
	return "division"
}

// halvingScope is what both of one halving loop's counts are measured against.
const halvingScope = "per entry into this loop"

// The size symbol a halving count is stated in, and the one that takes over when
// the parameter itself owns N.
const (
	halvingSymbol         = "N"
	occupiedHalvingSymbol = "M"
)

// halvingFormula writes one halving count as a formula over the size symbol.
//
// The formula is the mathematics of the loop, not a computation this analysis
// performs: no floating-point logarithm is evaluated and no target code is executed
// to obtain either count.
func halvingFormula(symbol string) string { return "⌊log₂ " + symbol + "⌋" }

// classifyFor checks each supported loop form. A halving loop can
// have exact counts even when its cost is unknown.
func (a *analyzer) classifyFor(loop *ast.ForStmt) classification {
	if shape, ok := a.indexedFacts(loop); ok {
		return a.indexedLoop(shape)
	}
	if dimension, direction, ok := a.indexedSumOfLoop(loop); ok {
		return conditionalLinear(indexedSumLoopEvidence(dimension, direction), indexedSumAssumptions(), dimension,
			indexedSumLoopReason(dimension))
	}
	if shape, ok := a.triangularFacts(loop); ok {
		return a.triangularLoop(shape)
	}
	if class, ok := a.sortLoop(loop); ok {
		return class
	}
	if fact, ok := a.amortizedFacts(loop); ok {
		return amortizedLoop(fact)
	}
	if class, ok := a.classifyFixedCount(loop); ok {
		return class
	}
	// A counted loop over an integer parameter is proved as the whole of its
	// declaration, so its own per-entry bound comes from that same proof.
	if class, ok := a.integerLoopBound(loop); ok {
		return class
	}
	// The counter form is proved as the whole of its declaration, so it is recognized
	// only where that whole shape holds and nowhere else.
	if class, ok := a.counterHalvingLoop(loop); ok {
		return class
	}
	if class, ok := a.digitLoopBound(loop); ok {
		return class
	}
	facts, ok := a.halvingFacts(loop)
	if !ok {
		return unknown(forLoopReason)
	}
	class := classification{
		reason:  halvingLoopReason,
		cause:   halvingLoopCause,
		halving: &facts.fact,
	}
	bound, ok := a.halvingTime(facts)
	if !ok {
		return class
	}
	class.bound = bound.bound
	class.reason = bound.reason
	class.cause = logarithmicCause
	// The two operations the bound was asked about each carry their own cumulative
	// work, which is the loop's proof and nothing recomposed from it.
	a.recordHalvingWork(facts)
	return class
}

// halvingFacts establishes the two exact counts of one recognized halving loop and the
// state every rule about it rests on, and refuses the loop at the first fact the rules
// cannot establish.
func (a *analyzer) halvingFacts(loop *ast.ForStmt) (halvingState, bool) {
	declaration, ok := a.directDeclaration(loop, loop.Body)
	if !ok || loop.Init != nil || loop.Post != nil {
		return halvingState{}, false
	}
	parameter, comparison, ok := a.halvingParameter(loop, declaration)
	if !ok {
		return halvingState{}, false
	}
	operation, ok := a.halvingBody(loop.Body, parameter, declaration)
	if !ok || a.declarationHasProblems(declaration) {
		return halvingState{}, false
	}
	dimension := halvingDimension(parameter)
	return newHalvingState(loop, declaration, dimension, parameter, operation, comparison,
		halvingEvidence(dimension.Symbol, parameter.Name(), operation, comparison)), true
}

// Each proved body statement runs once per pass. The guard runs one
// extra time, and no cumulative record includes the loop's setup.
func (a *analyzer) recordHalvingWork(state halvingState) {
	fact := state.fact
	symbol := fact.Dimension.Symbol
	for _, statement := range state.loop.Body.List {
		a.cumulative[statement] = &Cumulative{
			Loop:       a.nodes[state.loop].Range.Start.Line,
			Over:       CumulativeHalving,
			Scope:      cumulativeScope(CumulativeHalving),
			Dimension:  fact.Dimension,
			Kind:       Theta,
			Expression: "log₂ " + symbol,
			Count:      fact.Body,
			Certainty:  CertaintyEstablished,
			Evidence:   halvingBodyEvidence(fact),
		}
	}
	a.cumulative[state.loop.Cond] = &Cumulative{
		Loop:       a.nodes[state.loop].Range.Start.Line,
		Over:       CumulativeHalving,
		Scope:      cumulativeScope(CumulativeHalving),
		Dimension:  fact.Dimension,
		Kind:       Theta,
		Expression: "1 + log₂ " + symbol,
		Count:      fact.Guards,
		Certainty:  CertaintyEstablished,
		Evidence:   halvingGuardEvidence(fact),
	}
}

func halvingBodyEvidence(fact Halving) []string {
	return []string{
		"the enclosing halving loop is proved, so the exact number of body entries one entry into it performs " +
			"is established for that very loop",
		"each entry executes this direct body statement once, for a total of " + fact.Body + " executions per " +
			"entry into the loop",
		"the statement's own inclusive time is an established unconditional Θ(1) bound with real evidence and " +
			"no assumption, so one execution costs a fixed number of machine steps",
		"the cumulative work is those per-execution costs taken over that count, so it grows as Θ(log₂ " +
			fact.Dimension.Symbol + ") with no setup term, which is a different fact from the exact count",
		"the size is the entry value clamped at one, so a parameter value at or below " + halvingGuard + " at loop " +
			"entry gives that count zero and this statement performs no work at all",
	}
}

// halvingGuardEvidence names the facts that establish the halving loop's condition
// expression's cumulative work over one entry into that loop, one clause per fact.
func halvingGuardEvidence(fact Halving) []string {
	return []string{
		"the enclosing halving loop is proved, so the exact number of condition evaluations one entry into it " +
			"performs is established for that very loop",
		"this comparison is evaluated once before every body entry and once more when it fails, for a total of " +
			fact.Guards + " evaluations per entry into the loop",
		"its own inclusive time is an established unconditional Θ(1) bound with real evidence and no assumption, " +
			"so one evaluation costs a fixed number of machine steps",
		"the cumulative work is those per-execution costs taken over that count, so it grows as Θ(1 + log₂ " +
			fact.Dimension.Symbol + ") and is never zero, which is a different fact from the exact count",
		"the size is the entry value clamped at one, so a parameter value at or below " + halvingGuard + " at loop " +
			"entry still evaluates this comparison once and ends the loop",
	}
}

// halvingState is what one recognized halving loop's rules are allowed to refer to.
//
// It is built once per loop from the checker's own objects, so the fact the counts are
// stated in, the declaration a lift would be a claim about, and the parameter both are
// about are one and the same evidence rather than three readings of it.
type halvingState struct {
	// fact is the pair of exact counts one entry into the loop performs.
	fact Halving
	// loop is the halving statement the facts belong to.
	loop *ast.ForStmt
	// declaration is the function declaration whose own body holds that loop as a
	// direct statement.
	declaration *ast.FuncDecl
	// parameter is the fixed-width integer parameter the loop guards and halves.
	parameter *types.Var
	// operation is the operation the loop's one halving step performs, which the
	// evidence has to name.
	operation halvingOperation
	// comparison is the comparison the loop's guard performs, which the evidence has to
	// name too: its wording and its threshold are read off that one condition, so the
	// counts' clauses and the bound's clauses quote the guard the source really carries.
	comparison halvingComparison
}

// newHalvingState builds that state for one recognized halving shape: the two counts and
// the certainty they carry are the same for every shape, and only the operation and the
// evidence naming the shape the counts were established for differ, so each rule keeps
// its own.
func newHalvingState(loop *ast.ForStmt, declaration *ast.FuncDecl, dimension Dimension,
	parameter *types.Var, operation halvingOperation, comparison halvingComparison,
	evidence []string) halvingState {
	return halvingState{
		fact: Halving{
			Scope:     halvingScope,
			Dimension: dimension,
			Body:      halvingFormula(dimension.Symbol),
			Guards:    halvingFormula(dimension.Symbol) + " + 1",
			Certainty: CertaintyEstablished,
			Evidence:  evidence,
		},
		declaration: declaration,
		loop:        loop,
		parameter:   parameter,
		operation:   operation,
		comparison:  comparison,
	}
}

// halvingTime covers the original single-statement form. It requires
// an independent cost for the guard and the assignment.
func (a *analyzer) halvingTime(state halvingState) (classification, bool) {
	if !constantPerExecution(a.classifyExpr(state.loop.Cond)) {
		return classification{}, false
	}
	if !constantPerExecution(a.classifyStatement(state.loop.Body.List[0])) {
		return classification{}, false
	}
	dimension := state.fact.Dimension
	return logarithmic(
		halvingTimeEvidence(state.fact, state.operation, state.comparison),
		dimension,
		halvingTimeReason(dimension),
	), true
}

// halvingTimeReason states why one recognized halving loop's inclusive time grows with
// the logarithm of the size its counts are stated in, and names the scope, the size,
// and what one unit of the bound is measured against.
func halvingTimeReason(dimension Dimension) string {
	return "the inclusive cost of this halving loop is Θ(1 + log₂ " + dimension.Symbol +
		"): one fixed setup, then one condition evaluation and one halving step per body entry, both at unit " +
		"cost, where " + dimension.Definition
}

// halvingTimeEvidence names the facts that establish one recognized halving loop's
// inclusive Θ(1 + log₂ symbol) bound, one clause per fact.
//
// The counts are quoted from the loop's own established fact and never restated from the
// size, so the reasoning names how many halvings and how many comparisons the loop
// really performs — the floor of the logarithm, and one comparison more than that for the
// final test that fails — and never reads as the size itself. The cost clauses say what
// one unit of the bound is measured against, and say nothing about machine time. The
// operation clause names the halving the body really performs, so a shift is never
// described as a division the source does not carry, and the comparison clause names the
// threshold the matched guard really compares against, so a guard written from the
// integer literal two up is never described as one above a literal it does not carry.
func halvingTimeEvidence(fact Halving, operation halvingOperation,
	comparison halvingComparison) []string {
	return append([]string{
		"the loop performs " + fact.Body + " halvings and " + fact.Guards +
			" comparisons per entry into it, the last comparison failing and ending the loop",
		"the condition is one comparison of that declaration's own fixed-width integer parameter against the " +
			"integer literal " + comparison.literal + ", and the one body statement is the halving of that same " +
			"parameter " + operation.by() + ", and each carries an established unconditional Θ(1) bound with " +
			"real evidence and no assumption",
		"each comparison and each " + operation.step() + " is constant time under the unit-cost integer model, " +
			"so the bound is one unit per comparison and one unit per halving summed over those two counts, " +
			"plus the loop's fixed setup",
	}, halvingTimeTailEvidence()...)
}

// halvingTimeTailEvidence names the two facts every halving loop's bound shares: what
// happens where the size is one, and what its growth is measured in.
func halvingTimeTailEvidence() []string {
	return []string{
		"at a size of one the body is never entered, the single comparison is evaluated once and fails, and " +
			"that one guard is what the 1 in the bound counts",
		"growth is measured in the numeric value the parameter held at entry, not in the length of an encoding " +
			"of it and not in the machine time of the operations, and the width of the Go type limits the " +
			"values that parameter can hold",
	}
}

// composeHalving lifts one recognized halving loop's logarithmic bound to the inclusive
// bound of the named declaration that holds it, and reports whether the shape is narrow
// enough for the lift to be sound.
//
// The loop's bound is per entry into that loop, and its size is the value the parameter
// held when the loop was entered. Both become facts about one invocation only when the
// loop is the body's FIRST statement and nothing before it can have changed that
// parameter, so the size the loop is stated in is also the size the invocation is
// measured in. No declaration-level claim is made anywhere else: a preceding statement
// — an initial reassignment included — a return before the loop, a second loop of any
// kind beside it, a mixed body, a function literal, or a declaration the checker
// reported a problem in all keep the declaration at whatever the ordinary composition
// reports.
//
// The one statement that may follow the loop is an ordinary return handing back the
// same integer parameter or a literal. An index, a call, a division, a panic, and a
// shift are refused: each performs work or reaches storage the lift's allowlist does
// not cover, so a return beside the loop is held to that allowlist exactly as the loop
// is.
//
// Only a named declaration is lifted. A function literal is composed by composeBody
// alone, so a loop inside one never reaches here.
func (a *analyzer) composeHalving(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	body := declaration.Body.List
	if len(body) == 0 {
		return classification{}, false
	}
	first, ok := body[0].(*ast.ForStmt)
	if !ok {
		return classification{}, false
	}
	// The loop's own classification is what states both facts, so asking it here is
	// what keeps the declaration from claiming a growth the loop itself does not have.
	class := a.classifyStatement(first)
	if !class.halvingSupported() {
		return classification{}, false
	}
	state, ok := a.halvingFacts(first)
	if !ok {
		return classification{}, false
	}
	// The loop is the body's first statement, so nothing precedes it that could change
	// the parameter. What may follow is nothing at all, or the one closing return.
	rest := body[1:]
	returned := false
	if last := len(rest) - 1; last >= 0 {
		if closing, ok := rest[last].(*ast.ReturnStmt); ok {
			if !a.halvingReturnIsAllowed(closing, state.parameter) ||
				!constantPerExecution(a.classifyStatement(closing)) {
				return classification{}, false
			}
			returned = true
			rest = rest[:last]
		}
	}
	if len(rest) != 0 {
		return classification{}, false
	}
	dimension := state.fact.Dimension
	classified := logarithmic(
		halvingDeclarationEvidence(),
		dimension,
		halvingDeclarationReason(dimension),
	)
	// The storage claim is narrower than the time lift: only the signature the two
	// constant measures were proved against, over the explicit closing return above.
	if returned && a.integerSignature(declaration) {
		classified.space = fixedLocalSpace(halvingReuseFact)
	}
	return classified, true
}

// The two clauses this rule adds to the shared storage facts, worded apart so each form
// names only the locals its own shape holds.
const (
	halvingReuseFact = "every halving reuses that same fixed-width int parameter in place, and the closing " +
		"return hands back that parameter or an integer literal, so no pass adds storage"
	halvingCounterReuseFact = "every pass reuses that same fixed-width int parameter and counter in place, " +
		"so no pass adds storage"
)

// halvingReturnIsAllowed reports whether one closing return hands back the loop's own
// integer parameter or an integer literal, and nothing else.
//
// The two admissible shapes are what the lift can account for: a read of the parameter
// it counted and a constant. An index, a call, a division, a shift, a conversion, and a
// panic all perform work or reach storage the loop's bound does not cover, and the
// classification is asked separately, so a shape that is admissible here and not
// constant is still refused.
func (a *analyzer) halvingReturnIsAllowed(statement ast.Stmt, parameter *types.Var) bool {
	returnStatement, ok := statement.(*ast.ReturnStmt)
	if !ok {
		return false
	}
	if len(returnStatement.Results) != 1 {
		return false
	}
	switch node := returnStatement.Results[0].(type) {
	case *ast.BasicLit:
		return node.Kind == token.INT
	case *ast.Ident:
		variable, ok := a.evidence.object(node).(*types.Var)
		return ok && variable == parameter
	default:
		return false
	}
}

// halvingDeclarationEvidence names the facts that establish one declaration's inclusive
// Θ(1 + log₂ symbol) bound, one clause per fact.
func halvingDeclarationEvidence() []string {
	return []string{
		"the body holds exactly one loop and the rules proved that loop's inclusive cost logarithmic, so it " +
			"accounts for the whole of the growth in the bound",
		"the loop is the body's first statement, so nothing before it can have changed the parameter the " +
			"size is the value of, and the value at function entry is the value at loop entry",
		"every direct statement after the loop is the optional closing return over the same parameter or a " +
			"literal, so no other statement performs work the loop's bound does not already cover and no " +
			"invocation ends before the loop or enters it twice",
		"the checker reported no problem anywhere in the declaration, so its evidence is complete rather " +
			"than partly missing",
		"unit cost is assumed for fixed-width integer operations, so the growth is in the numeric value " +
			"the parameter holds and not in the length of an encoding of it, and a particular fixed-width " +
			"Go type's range is finite",
	}
}

// halvingDeclarationReason states why one declaration's inclusive time is logarithmic
// in the size its one loop is stated in, naming both the size and the scope.
func halvingDeclarationReason(dimension Dimension) string {
	return "the body holds one halving loop, which is its first statement, whose inclusive cost is " +
		"Θ(1 + log₂ " + dimension.Symbol + ") per entry into it; the optional closing return hands back the " +
		"same parameter or an integer literal, nothing can change the input before the loop is reached, so " +
		"the inclusive cost per invocation is Θ(1 + log₂ " + dimension.Symbol + ") where " + dimension.Definition
}

// halvingParameter returns the fixed-width integer parameter the loop's guard tests, the
// comparison that guard performs, and the checker's own object for the parameter.
//
// The guard must be that parameter compared above the integer literal one — `n > 1` or
// `1 < n` — or from the integer literal two up — `n >= 2` or `2 <= n`. Each pair admits
// the same values, so the counts, the bound and the lift are the same for all four, and
// the wording the evidence names is read off the matched operator once. The parameter
// must be one the declaration's own parameter list declares: a local, a field, a
// package-level variable, a receiver, a call result, a selector, a type parameter, and a
// shadowed name are all different objects and are all refused. The threshold has to be
// the literal each spelling is written with and nothing else, so a guard over a name, a
// constant, or a different integer is something else and is refused. The width matters
// because the counts follow from what halving a fixed-width integer does to it, and an
// unresolved or non-integer type states none.
func (a *analyzer) halvingParameter(loop *ast.ForStmt,
	declaration *ast.FuncDecl) (*types.Var, halvingComparison, bool) {
	condition, ok := loop.Cond.(*ast.BinaryExpr)
	if !ok {
		return nil, halvingComparison{}, false
	}
	comparison, ok := halvingComparisonOf(condition.Op)
	if !ok {
		return nil, halvingComparison{}, false
	}
	parameter, threshold, ok := halvingGuardOperands(condition)
	if !ok || !isIntegerLiteral(threshold, comparison.literal) {
		return nil, halvingComparison{}, false
	}
	variable, ok := a.halvingVariable(parameter, declaration)
	return variable, comparison, ok
}

// halvingBody reports whether the loop's body is the one halving assignment and
// nothing else, and names the operation that assignment performs.
//
// A second statement, or any statement that is not that assignment, is refused: the
// counts follow from the guard and the one halving step, so a body that also does
// work, returns, branches, or transfers control describes a different loop. Four
// spellings are accepted — `n = n / 2`, `n /= 2`, `n = n >> 1` and `n >>= 1` — and a
// short declaration is not, because `n := n / 2` declares fresh storage instead of
// halving the parameter the guard tests.
func (a *analyzer) halvingBody(body *ast.BlockStmt, parameter *types.Var,
	declaration *ast.FuncDecl) (halvingOperation, bool) {
	if len(body.List) != 1 {
		return halvingOperation{}, false
	}
	return a.halvingAssign(body.List[0], parameter, declaration)
}

// halvingAssign reports whether one statement is the halving assignment, and which of
// the two operations it performs: an assignment whose destination and whose source are
// both the loop's own parameter, and whose divisor is the integer literal two or whose
// shift count is the integer literal one.
func (a *analyzer) halvingAssign(statement ast.Stmt, parameter *types.Var,
	declaration *ast.FuncDecl) (halvingOperation, bool) {
	assign, ok := statement.(*ast.AssignStmt)
	if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return halvingOperation{}, false
	}
	target, ok := a.halvingVariable(assign.Lhs[0], declaration)
	if !ok || target != parameter {
		return halvingOperation{}, false
	}
	// The source is verified first; the operator and its literal are then matched
	// once for all four forms.
	operator, operand := assign.Tok, assign.Rhs[0]
	if operator == token.ASSIGN {
		halving, ok := assign.Rhs[0].(*ast.BinaryExpr)
		if !ok {
			return halvingOperation{}, false
		}
		source, ok := a.halvingVariable(halving.X, declaration)
		if !ok || source != parameter {
			return halvingOperation{}, false
		}
		operator, operand = halving.Op, halving.Y
	}
	operation, ok := halvingOperationOf(operator)
	if !ok || !isIntegerLiteral(operand, operation.literal) {
		return halvingOperation{}, false
	}
	return operation, true
}

// halvingVariable returns the checker's own object for one direct reference to the
// declaration's integer parameter, or refuses the reference.
//
// Only a plain identifier is a reference here, and it is matched by identity with a
// parameter the declaration declares: a field, a selector, an index, a dereference,
// a call, a local, and a global are all different objects. Every reference the shape
// contains — the guard's operand, the assignment's destination, and the halving's
// source, whether it is a dividend or a shifted value — is asked this question, so the
// three cannot name three different quantities.
func (a *analyzer) halvingVariable(expr ast.Expr, declaration *ast.FuncDecl) (*types.Var, bool) {
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return nil, false
	}
	variable, ok := a.evidence.object(ident).(*types.Var)
	if !ok {
		return nil, false
	}
	parameter := a.declaredParameter(declaration, variable)
	if parameter == nil || !isInteger(parameter.Type()) {
		return nil, false
	}
	return parameter, true
}

// isIntegerLiteral reports whether an expression is the integer literal the shape is
// written with.
//
// The literal's own token is what is matched: its kind and its text. A name that
// denotes the same value, a constant declared elsewhere, and the same characters
// inside a string are all something else and are all refused.
func isIntegerLiteral(expr ast.Expr, text string) bool {
	literal, ok := expr.(*ast.BasicLit)
	return ok && literal.Kind == token.INT && literal.Value == text
}

// halvingDimension states the input size the two counts are stated in: the entry
// value the parameter held when the loop was entered, clamped from below at one.
//
// The clamp is what makes the formula honest at the two ends. Without it a negative
// or zero entry would ask for the logarithm of a value the loop never divides.
// N equals the entry value when it is at least one. For zero or negative inputs, N
// is one. Every input at or below one gives zero iterations and one guard evaluation.
// It is a mathematical definition and not a call: no
// Go expression is evaluated to obtain it.
//
// The symbol follows the same rule a range count's does, so a parameter already
// named N is stated in M and one letter never names two quantities at once.
func halvingDimension(parameter *types.Var) Dimension {
	name := parameter.Name()
	symbol := halvingSymbolFor(name)
	return Dimension{
		Name:       name,
		Symbol:     symbol,
		Definition: halvingDefinition(name, symbol),
	}
}

// halvingSymbolFor returns the size symbol one parameter's halving count is stated in.
func halvingSymbolFor(name string) string {
	if name == halvingSymbol {
		return occupiedHalvingSymbol
	}
	return halvingSymbol
}

// halvingDefinition writes the definition tying one parameter to its size symbol.
func halvingDefinition(name, symbol string) string {
	return symbol + " = max(1, " + name + ")"
}

// provedHalvingSize reports whether a dimension is the clamped entry size a halving
// count or a recursion is stated in: a valid identifier naming the parameter, the symbol
// that parameter takes, and the definition tying the two together.
//
// The name is held to the checker's own identifier rule. A blank — which Go spells `_` —
// and any name that is not an identifier refuse the size even when the symbol and the
// definition agree, because the definition of a size named by nothing cannot be read off
// the source, and a forged record whose every field matches can otherwise pass the symbol
// and definition checks alone.
func provedHalvingSize(dimension Dimension) bool {
	if !isIdentifier(dimension.Name) || dimension.Symbol != halvingSymbolFor(dimension.Name) {
		return false
	}
	return dimension.Definition == halvingDefinition(dimension.Name, dimension.Symbol)
}

// isIdentifier reports whether name is a Go identifier that can name a declaration's
// own parameter: the checker's own token rule, with the blank `_` refused as well, since
// a blank is not a name a size can be read off of.
func isIdentifier(name string) bool { return name != "" && name != "_" && token.IsIdentifier(name) }

// halvingEvidence names the facts that establish one halving loop's two counts, one
// clause per fact.
func halvingEvidence(symbol, name string, operation halvingOperation,
	comparison halvingComparison) []string {
	return halvingCountEvidence(symbol, name, "its one body statement halves the very same parameter "+
		operation.by(), operation, comparison)
}

// halvingCounterEvidence names the same two counts of the counter form, whose body
// halves the parameter and increments the declaration's own counter, once each per
// pass in either order.
func halvingCounterEvidence(symbol, name string, operation halvingOperation,
	comparison halvingComparison) []string {
	return halvingCountEvidence(symbol, name, "its body halves that very same parameter "+operation.by()+
		" and increments the declaration's own counter zeroed before the loop, either statement first, each "+
		"exactly once per pass", operation, comparison)
}

// halvingCountEvidence names the facts that establish one halving loop's two counts,
// with the loop's body stated by the caller, the operation the body performs named by
// the discriminator, and the guard's own comparison named from the condition that was
// matched, one clause per fact.
func halvingCountEvidence(symbol, name, body string, operation halvingOperation,
	comparison halvingComparison) []string {
	return []string{
		"the loop is a direct statement of a non-generic function declaration's own body, so every statement " +
			"of that body belongs to one invocation and none of them is shared",
		"the loop tests that declaration's own fixed-width integer parameter " + comparison.phrase +
			" the integer literal " + comparison.literal + " and " + body +
			", matched by the checker's own object identity on every reference and never by name",
		operation.shrinks(symbol),
		"the guard is evaluated once before every body entry and once more when it fails, so its evaluation " +
			"count is exactly " + halvingFormula(symbol) + " + 1, one more than the body count",
		symbol + " = max(1, " + name + ") is a mathematical definition taking the value that parameter held " +
			"when the loop was entered — which a statement before the loop may already have changed — clamped " +
			"from below at " + halvingGuard + ", so " + symbol + " is that entry value only where it was " +
			"already at least " + halvingGuard + "; it is not a call this analysis or the loop performs, and a " +
			"value at or below " + halvingGuard + " gives zero body entries and one guard evaluation",
		"the checker reported no problem anywhere in the enclosing declaration, so its evidence is complete " +
			"rather than partly missing",
	}
}

// The counter form requires a healthy function that initializes,
// increments and returns the same local counter. The input is unchanged
// before the loop, so both scopes use the same size.
func (a *analyzer) counterFacts(declaration *ast.FuncDecl) (halvingState, bool) {
	if declaration.Body == nil || !a.integerSignature(declaration) || a.declarationHasProblems(declaration) {
		return halvingState{}, false
	}
	// The body is exactly three statements: the zeroing, the loop, and the return.
	body := declaration.Body.List
	if len(body) != 3 {
		return halvingState{}, false
	}
	parameter, ok := a.searchParameter(declaration.Type.Params.List[0])
	if !ok {
		return halvingState{}, false
	}
	counter, ok := a.zeroedAccumulator(body[0], declaration, body[1])
	if !ok || !a.returnsAccumulator(body[2], counter) {
		return halvingState{}, false
	}
	loop, ok := body[1].(*ast.ForStmt)
	if !ok || loop.Init != nil || loop.Post != nil {
		return halvingState{}, false
	}
	// The guard is matched by the rule the plain halving form uses, and the parameter
	// it guards has to be the very one the declaration declares.
	guarded, comparison, ok := a.halvingParameter(loop, declaration)
	if !ok || guarded != parameter {
		return halvingState{}, false
	}
	operation, ok := a.counterBody(loop.Body, parameter, counter, declaration)
	if !ok {
		return halvingState{}, false
	}
	dimension := halvingDimension(parameter)
	return newHalvingState(loop, declaration, dimension, parameter, operation, comparison,
		halvingCounterEvidence(dimension.Symbol, parameter.Name(), operation, comparison)), true
}

// counterBody reports whether the loop's body is the halving step and the increment of
// the declaration's own counter, one of each and nothing else, and names the halving
// step's operation.
//
// The increment is the shared counter step in any of its spellings, matched by object
// identity, and the halving step is the parameter's own: the two writes are exact and
// independent, one halving the guarded parameter and the other advancing a distinct
// object that never feeds the halving or the guard, and each runs once every successful
// pass. Either statement may come first, because the AST is only read, never reordered,
// so neither order changes the counts.
func (a *analyzer) counterBody(body *ast.BlockStmt, parameter, counter *types.Var,
	declaration *ast.FuncDecl) (halvingOperation, bool) {
	if len(body.List) != 2 {
		return halvingOperation{}, false
	}
	var operation halvingOperation
	var halving, increment bool
	for _, statement := range body.List {
		if a.counterStep(statement, counter) {
			if increment {
				return halvingOperation{}, false
			}
			increment = true
			continue
		}
		if halving {
			return halvingOperation{}, false
		}
		step, ok := a.halvingAssign(statement, parameter, declaration)
		if !ok {
			return halvingOperation{}, false
		}
		operation, halving = step, true
	}
	return operation, increment && halving
}

// Verify all operation costs before publishing either cumulative record
// for the body or the cumulative record for the guard.
func (a *analyzer) counterHalvingLoop(loop *ast.ForStmt) (classification, bool) {
	declaration, ok := a.directDeclaration(loop, loop.Body)
	if !ok {
		return classification{}, false
	}
	state, ok := a.counterFacts(declaration)
	if !ok || state.loop != loop {
		return classification{}, false
	}
	if !a.counterCostsEstablished(state) {
		return classification{}, false
	}
	fact := state.fact
	reason := counterLoopReason(fact.Dimension)
	a.recordHalvingWork(state)
	return classification{
		bound:   logarithmic(counterTimeEvidence(fact, state.operation), fact.Dimension, reason).bound,
		reason:  reason,
		cause:   logarithmicCause,
		halving: &fact,
	}, true
}

func (a *analyzer) composeCounterHalving(declaration *ast.FuncDecl) (classification, bool) {
	state, ok := a.counterFacts(declaration)
	if !ok || !a.classifyStatement(state.loop).halvingSupported() {
		return classification{}, false
	}
	dimension := state.fact.Dimension
	// The counter facts already require that plain int signature with its explicit
	// counter return, so both constant measures are proved for it.
	classified := logarithmic(counterDeclarationEvidence(), dimension, counterDeclarationReason(dimension))
	classified.space = fixedLocalSpace(halvingCounterReuseFact)
	return classified, true
}

func (a *analyzer) counterCostsEstablished(state halvingState) bool {
	body := state.declaration.Body
	if !constantPerExecution(a.classifyStatement(body.List[0])) ||
		!constantPerExecution(a.classifyStatement(body.List[2])) {
		return false
	}
	if !constantPerExecution(a.classifyExpr(state.loop.Cond)) {
		return false
	}
	for _, statement := range state.loop.Body.List {
		if !constantPerExecution(a.classifyStatement(statement)) {
			return false
		}
	}
	return true
}

func counterLoopReason(dimension Dimension) string {
	return "the halving loop takes Θ(1 + log₂ " + dimension.Symbol +
		") per entry, including one counter increment per halving and a final comparison"
}

func counterTimeEvidence(fact Halving, operation halvingOperation) []string {
	return append([]string{
		"each entry performs " + fact.Body + " " + operation.step() + "s, " + fact.Body + " increments and " +
			fact.Guards + " comparisons",
		"each operation has established constant cost under the fixed-width integer model",
	}, halvingTimeTailEvidence()...)
}

func counterDeclarationReason(dimension Dimension) string {
	return "initializing and returning the counter add constant work to the halving loop, " +
		"so each call takes Θ(1 + log₂ " + dimension.Symbol + ")"
}

func counterDeclarationEvidence() []string {
	return []string{
		"the loop runs once with the original parameter value",
		"the counter starts at zero, advances once each pass alongside the halving and is returned directly",
		"the loop accounts for all growing work under the fixed-width integer model",
	}
}
