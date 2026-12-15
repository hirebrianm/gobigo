package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strconv"

	"github.com/hirebrianm/gobigo/internal/syntax"
)

// The literals the reference shape is written with, matched as the source's own integer
// literal tokens and never as a name or as text inside a string.
const (
	carriesZero    = "0"
	carriesParity  = "1"
	carriesDivisor = "2"
)

// Amortized records the average cost of an operation over a defined
// sequence. Each operation is a full execution of the inner loop.
type Amortized struct {
	// Operation states what one operation of the sequence is, naming the operation's
	// own physical line and what one execution of it includes, so the unit the
	// average is taken over is stated rather than assumed.
	Operation string
	// Sequence names the one sequence of operations the average is taken over: which
	// operations of which invocation, in what order, and how many of them there are.
	Sequence string
	// InnerLine is the physical start line of the operation, which is how a report
	// names the loop the sequence is made of. It is read from the syntax tree and no
	// source is rescanned to find it.
	InnerLine int
	// Parameter is the name the source gives the declaration's integer parameter,
	// which fixes how many operations the sequence holds.
	Parameter string
	// Index is the name the source gives the outer loop's index, which the sequence
	// runs over and which decides what one operation does.
	Index string
	// Kind is Theta for the tight bound on the average.
	Kind Kind
	// Growth is constant for the supported sequence.
	Growth Growth
	// Expression is the per-operation figure as a reader reads it, written in no
	// input size.
	Expression string
	// Certainty is how much evidence supports the measure. It is established: the
	// sequence, the divisor and the fixed-width operands are all settled by the
	// analyzed file itself, so no precondition is left open.
	Certainty Certainty
	// SuccessfulIterations sums all inner body entries for positive n.
	SuccessfulIterations string
	// TotalWork states the work the whole sequence performs, setup and final failed
	// guards included, as one rendered figure. It is the derivation the per-operation
	// figure rests on and not the bound of any target.
	TotalWork string
	// Evidence names the facts that establish the measure, one clause per fact.
	Evidence []string
	// Assumptions states the scope the average is taken over and the range of the
	// parameter that range holds for. It has exactly one clause, and the annotation
	// plan names it on the target the measure belongs to.
	Assumptions []string
}

// AmortizedMeasure selects a valid average on the inner loop. Checking
// its position in the declaration distinguishes loops sharing a line.
func (r Result) AmortizedMeasure() *Amortized {
	if r.Amortized == nil || r.Kind != TargetStatement || r.Time.Supported() || !r.Amortized.Valid() {
		return nil
	}
	if r.Target == nil {
		return nil
	}
	if _, ok := r.Target.Node.(*ast.ForStmt); !ok {
		return nil
	}
	if carriesOuterOf(r.Target) == nil {
		return nil
	}
	if r.Target.Range.Start.Line != r.Amortized.InnerLine {
		return nil
	}
	return r.Amortized
}

// Valid reports whether the record states one coherent answer, and is the gate
// Result.AmortizedMeasure reads before it hands a record to a consumer.
//
// Every half is checked: the names the formulas are written in, the physical line, the
// sequence and the scope clause, the relation and the growth class and the expression of
// the figure, the summed derivation, the evidence, and the certainty. A record that fails
// states nothing, so a grafted or half-filled record is never rendered as an amortized
// bound.
func (a Amortized) Valid() bool {
	if !isIdentifier(a.Parameter) || !isIdentifier(a.Index) || a.Parameter == a.Index || a.InnerLine <= 0 {
		return false
	}
	if a.Operation != amortizedOperation(a.InnerLine) || a.Sequence != amortizedSequence(a.Parameter, a.Index) {
		return false
	}
	if a.Kind != Theta || a.Growth != GrowthConstant || a.Expression != "1" {
		return false
	}
	if a.Certainty != CertaintyEstablished || a.TotalWork != amortizedTotalWork(a.Parameter) {
		return false
	}
	if a.SuccessfulIterations != amortizedSuccessfulIterations(a.Parameter) {
		return false
	}
	if !hasEvidence(a.Evidence) {
		return false
	}
	return slices.Equal(a.Assumptions, []string{amortizedScope(a.Parameter, a.Index)})
}

// amortizedOperation states what one operation of the sequence is, and is the one
// sentence that says so. The line is the operation's own physical position.
func amortizedOperation(line int) string {
	return "one operation is one execution of the entire inner loop at line " + strconv.Itoa(line) +
		", including its initialization and its final failed guard"
}

// amortizedSequence names the one sequence the average is taken over: the operations of a
// single invocation, one per outer iteration, in the order the outer index takes them.
func amortizedSequence(parameter, index string) string {
	return "the " + parameter + " operations of one invocation at " + index + " = " + carriesZero +
		", 1, ..., " + parameter + " - 1, in that order"
}

// The annotation must name the sequence and exclude empty invocations.
func amortizedScope(parameter, index string) string {
	return "average over " + amortizedSequence(parameter, index) + " for " + parameter +
		" > 0. An invocation at " + parameter + " ≤ 0 performs no operation and claims no average"
}

// For k >= 1, i has at least k trailing ones exactly when 2^k divides
// i+1. This happens floor(n/2^k) times across the positive sequence.
func amortizedSuccessfulIterations(parameter string) string {
	return "⌊" + parameter + "/2⌋ + ⌊" + parameter + "/4⌋ + ⌊" + parameter + "/8⌋ + ... < " + parameter
}

// Each of the n operations has fixed overhead, and there are fewer
// than n successful inner iterations in total when n is positive.
func amortizedTotalWork(parameter string) string { return "Θ(" + parameter + ")" }

func amortizedUnknownReason(symbol string) string {
	return "no per-execution bound for the varying number of trailing ones in " + symbol
}

// amortizedFacts verifies the entire declaration before attaching an
// average to the inner loop. Each iteration halves a copy of the index.
func (a *analyzer) amortizedFacts(loop *ast.ForStmt) (Amortized, bool) {
	if loop == nil {
		return Amortized{}, false
	}
	outer, ok := a.carriesOuter(loop)
	if !ok {
		return Amortized{}, false
	}
	declaration, ok := a.directDeclaration(outer, outer.Body)
	if !ok || a.declarationHasProblems(declaration) {
		return Amortized{}, false
	}
	parameter, _, ok := a.recursionSignature(declaration)
	if !ok {
		return Amortized{}, false
	}
	body := declaration.Body.List
	// The body holds exactly the accumulator, the pair of loops and the closing return,
	// in that order, so no statement can skip the loops, end the invocation early, or
	// rebind anything the measure is stated over.
	if len(body) != 3 || body[1] != ast.Stmt(outer) {
		return Amortized{}, false
	}
	accumulator, ok := a.zeroedAccumulator(body[0], declaration, outer)
	if !ok || !a.returnsAccumulator(body[2], accumulator) {
		return Amortized{}, false
	}
	index, ok := a.carriesOuterHeader(outer, parameter)
	if !ok {
		return Amortized{}, false
	}
	if !a.carriesInnerHeader(loop, index) {
		return Amortized{}, false
	}
	if !a.carriesBody(loop.Body, accumulator) {
		return Amortized{}, false
	}
	discovered := a.nodes[loop]
	if discovered == nil || !discovered.Range.Valid() {
		return Amortized{}, false
	}
	if !a.amortizedCost(body, outer, loop) {
		return Amortized{}, false
	}
	return amortizedFact(discovered.Range.Start.Line, parameter, index), true
}

// carriesOuter returns the outer loop of the pair one inner loop belongs to, decided by
// carriesOuterOf over the loop's own discovered node.
func (a *analyzer) carriesOuter(inner *ast.ForStmt) (*ast.ForStmt, bool) {
	outer := carriesOuterOf(a.nodes[inner])
	return outer, outer != nil
}

// carriesOuterOf uses the fixed position of the outer loop to avoid
// scanning the same declaration for each loop it contains.
func carriesOuterOf(discovered *syntax.Node) *ast.ForStmt {
	if discovered == nil || discovered.Func == nil {
		return nil
	}
	declaration, ok := discovered.Func.Node.(*ast.FuncDecl)
	if !ok || declaration.Body == nil || len(declaration.Body.List) != 3 {
		return nil
	}
	outer, ok := declaration.Body.List[1].(*ast.ForStmt)
	if !ok {
		return nil
	}
	sole, ok := innerIndexedLoop(outer.Body)
	if !ok || sole != discovered.Node {
		return nil
	}
	return outer
}

// carriesOuterHeader checks the outer header i := 0; i < parameter; i++ and returns the
// fresh index.
//
// The guard is the less-than operator with the index on the left and the declaration's
// own parameter on the right, and the post statement increments that very index. A
// reversed operand, a different operator, a different bound and a different stride are
// each a different loop, and none of them is the sequence this measure is taken over.
func (a *analyzer) carriesOuterHeader(loop *ast.ForStmt, parameter *types.Var) (*types.Var, bool) {
	init, condition, post, ok := carriesParts(loop)
	if !ok {
		return nil, false
	}
	index, ok := a.carriesIndex(init)
	if !ok || !zeroLiteral(init.Rhs[0]) {
		return nil, false
	}
	if condition.Op != token.LSS || a.objectOf(condition.X) != index || a.objectOf(condition.Y) != parameter {
		return nil, false
	}
	increment, ok := post.(*ast.IncDecStmt)
	if !ok || increment.Tok != token.INC || a.objectOf(increment.X) != index {
		return nil, false
	}
	return index, true
}

// carriesInnerHeader checks the inner header x := index; x % 2 == 1; x /= 2 and reports
// whether that loop is the operation this measure is about.
//
// The initialization copies the outer loop's own index object, which is what makes one
// operation's work the trailing ones of that index. The guard takes the remainder of that
// same index against the integer literal two and compares it with the integer literal
// one, and the update divides the very same index by the integer literal two. A different
// operator, a different divisor, an operand of another loop's index and a different
// initialization are each refused, because the sum counts carries of exactly this halving.
func (a *analyzer) carriesInnerHeader(loop *ast.ForStmt, index *types.Var) bool {
	init, condition, post, ok := carriesParts(loop)
	if !ok || condition.Op != token.EQL {
		return false
	}
	if a.objectOf(init.Rhs[0]) != index {
		return false
	}
	fresh, ok := a.carriesIndex(init)
	if !ok || fresh == index {
		return false
	}
	remainder, ok := condition.X.(*ast.BinaryExpr)
	if !ok || remainder.Op != token.REM || !isIntegerLiteral(remainder.Y, carriesDivisor) {
		return false
	}
	if a.objectOf(remainder.X) != fresh || !isIntegerLiteral(condition.Y, carriesParity) {
		return false
	}
	update, ok := post.(*ast.AssignStmt)
	if !ok || update.Tok != token.QUO_ASSIGN || len(update.Lhs) != 1 || len(update.Rhs) != 1 {
		return false
	}
	return a.objectOf(update.Lhs[0]) == fresh && isIntegerLiteral(update.Rhs[0], carriesDivisor)
}

// carriesBody checks the inner loop's one body statement, which has to be a single
// increment of the declaration's own accumulator.
func (a *analyzer) carriesBody(body *ast.BlockStmt, accumulator *types.Var) bool {
	if body == nil || len(body.List) != 1 {
		return false
	}
	increment, ok := body.List[0].(*ast.IncDecStmt)
	return ok && increment.Tok == token.INC && a.objectOf(increment.X) == accumulator
}

// carriesParts splits one loop into its initialiser, its guard and its post statement,
// each present, with the initialiser a short declaration of one name from one expression
// and the guard a binary operation.
//
// What each of the three is written with differs between the two headers — the outer one
// counts up and the inner one halves — so the operator and the post's own kind are left to
// each caller and stated there.
func carriesParts(loop *ast.ForStmt) (*ast.AssignStmt, *ast.BinaryExpr, ast.Stmt, bool) {
	if loop.Init == nil || loop.Cond == nil || loop.Post == nil {
		return nil, nil, nil, false
	}
	init, ok := loop.Init.(*ast.AssignStmt)
	if !ok || init.Tok != token.DEFINE || len(init.Lhs) != 1 || len(init.Rhs) != 1 {
		return nil, nil, nil, false
	}
	condition, ok := loop.Cond.(*ast.BinaryExpr)
	if !ok {
		return nil, nil, nil, false
	}
	return init, condition, loop.Post, true
}

// carriesIndex checks that an initialiser declares one fresh integer index and returns
// its object.
func (a *analyzer) carriesIndex(init *ast.AssignStmt) (*types.Var, bool) {
	index := a.objectOf(init.Lhs[0])
	if index == nil || !isInteger(index.Type()) {
		return nil, false
	}
	return index, true
}

// amortizedCost requires unconditional constant work for each primitive.
// The shape check already verified both divisors are the literal 2.
func (a *analyzer) amortizedCost(body []ast.Stmt, outer, inner *ast.ForStmt) bool {
	for _, statement := range []ast.Stmt{body[0], body[2], outer.Init, outer.Post, inner.Init, inner.Post} {
		if !triangularUnitCost(a.classifyStatement(statement)) {
			return false
		}
	}
	for _, expression := range []ast.Expr{outer.Cond, inner.Cond} {
		if !triangularUnitCost(a.classifyExpr(expression)) {
			return false
		}
	}
	return triangularUnitCost(a.classifyStatement(inner.Body.List[0]))
}

// Use the parameter and index names from the verified objects.
func amortizedFact(innerLine int, parameter, index *types.Var) Amortized {
	name, variable := parameter.Name(), index.Name()
	return Amortized{
		Operation:            amortizedOperation(innerLine),
		Sequence:             amortizedSequence(name, variable),
		InnerLine:            innerLine,
		Parameter:            name,
		Index:                variable,
		Kind:                 Theta,
		Growth:               GrowthConstant,
		Expression:           "1",
		Certainty:            CertaintyEstablished,
		SuccessfulIterations: amortizedSuccessfulIterations(name),
		TotalWork:            amortizedTotalWork(name),
		Evidence:             amortizedEvidence(name, variable),
		Assumptions:          []string{amortizedScope(name, variable)},
	}
}

// amortizedEvidence explains the aggregate count and its cost.
func amortizedEvidence(parameter, index string) []string {
	return []string{
		"each iteration removes one trailing one using fixed-width remainder and division by 2",
		"successive terms count how often " + index + " + 1 is divisible by 2, 4, 8 and higher powers of two",
		"each operation pays for setup and a final failed guard, even with zero successful iterations",
		"the outer index stops at " + parameter + " and the total number of increments stays below it",
		"individual traversals can take longer than the average",
	}
}

// amortizedLoop builds the classification of one recognized operation: an unknown
// inclusive time beside the amortized measure, and nothing composed.
//
// No root cause is recorded, because no parent composes this loop. The declaration it
// sits in reports the ordinary reason for a loop it cannot bound, and the average is
// never part of that reason.
func amortizedLoop(fact Amortized) classification {
	return classification{
		reason:    amortizedUnknownReason(fact.Index),
		amortized: &fact,
	}
}
