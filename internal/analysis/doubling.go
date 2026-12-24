package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// doublingProof holds what the two scopes and the evidence need from one validated safe
// doubling loop: the loop itself, the size both are stated in, and whether the update the
// proof recognized shifts the product left by the integer literal one or scales it by the
// integer literal two, so the evidence names the operation the source really carries.
type doublingProof struct {
	loop      *ast.ForStmt
	dimension Dimension
	shift     bool
}

// composeDoubling proves the safe doubling loop, which doubles a positive product only
// while twice that product is still at most the parameter, so no pass can overflow the
// fixed-width integer.
//
// The same whole-declaration shape states both scopes, so the loop's own per-entry bound
// is written into the statement memo before the walk reaches it, exactly as the
// square-and-multiply proof does. The verified shape also states the declaration's
// logical storage, proved separately from the time bound and attached to the
// declaration's own classification; the loop statement carries no storage measure.
func (a *analyzer) composeDoubling(declaration *ast.FuncDecl) (classification, bool) {
	proof, ok := a.proveDoubling(declaration)
	if !ok {
		return classification{}, false
	}
	a.statements[proof.loop] = doublingClass(proof, true)
	classified := doublingClass(proof, false)
	classified.space = doublingSpace()
	return classified, true
}

// doublingReuseFact is the clause this rule adds to the two storage facts every record
// shares: the loop's passes all update the one product local, so the passes add no
// storage to the constant working set.
const doublingReuseFact = "every doubling reuses that same fixed-width int local in place, so no pass adds storage"

// doublingSpace states the declaration's logical storage from the shape the time proof
// verified, never from the bound's growth or its rendered text: the invocation sets
// aside one fixed logical call frame, the fresh fixed-width int product is reused in
// place by every doubling, and the guard and the update evaluate only bounded scalar
// temporaries, so additional space is Θ(1). The declaration returns that one product,
// so output space is Θ(1). The record claims no total, stack, allocation or per-loop
// storage, and the shared Supported checks validate it as every other constant storage
// record is validated.
func doublingSpace() *Space {
	return &Space{
		Additional: spaceMeasure([]string{spaceAdditionalFact}),
		Output:     spaceMeasure([]string{spaceOutputFact}),
		Scope:      SpaceScope,
		Evidence:   append(spaceEvidence(), doublingReuseFact),
	}
}

// proveDoubling requires the exact three-statement body the proof accounts for: a fresh
// int product seeded at the integer literal one, the doubling loop, and a direct return
// of that product. It refuses a declaration with any type gap, a loop header carrying an
// initializer or a post statement, and a shape whose components are not each of
// constant cost per execution.
func (a *analyzer) proveDoubling(declaration *ast.FuncDecl) (doublingProof, bool) {
	if declaration.Body == nil || !a.integerSignature(declaration) || a.declarationHasProblems(declaration) {
		return doublingProof{}, false
	}
	body := declaration.Body.List
	if len(body) != 3 {
		return doublingProof{}, false
	}
	parameter, ok := a.searchParameter(declaration.Type.Params.List[0])
	if !ok || parameter == nil {
		return doublingProof{}, false
	}
	setup, isSetup := body[0].(*ast.AssignStmt)
	if !isSetup || setup.Tok != token.DEFINE || len(setup.Lhs) != 1 || len(setup.Rhs) != 1 ||
		!isIntegerLiteral(setup.Rhs[0], "1") {
		return doublingProof{}, false
	}
	// The product must be a fresh int local, so an assignment to existing storage and
	// any other object are refused.
	product, fresh := a.freshIntegerLocal(setup.Lhs[0], types.Int)
	if !fresh {
		return doublingProof{}, false
	}
	loop, isLoop := body[1].(*ast.ForStmt)
	if !isLoop || loop.Init != nil || loop.Post != nil || !a.returnsAccumulator(body[2], product) {
		return doublingProof{}, false
	}
	shift, ok := a.doublingLoop(loop, product, parameter)
	if !ok {
		return doublingProof{}, false
	}
	dimension := halvingDimension(parameter)
	// The size symbol has to name nothing the shape already names.
	if dimension.Symbol == product.Name() {
		return doublingProof{}, false
	}
	if !constantPerExecution(a.classifyStatement(body[0])) ||
		!constantPerExecution(a.classifyStatement(body[2])) {
		return doublingProof{}, false
	}
	return doublingProof{loop: loop, dimension: dimension, shift: shift}, true
}

// doublingLoop accepts the guard and the single update of the safe doubling shape and
// names the operation that update performs.
func (a *analyzer) doublingLoop(loop *ast.ForStmt, product, parameter *types.Var) (shift, ok bool) {
	condition, isCondition := loop.Cond.(*ast.BinaryExpr)
	if !isCondition || !a.doublingGuard(condition, product, parameter) || loop.Body == nil ||
		len(loop.Body.List) != 1 {
		return false, false
	}
	shift, ok = a.doublingStep(loop.Body.List[0], product)
	if !ok || !constantPerExecution(a.classifyExpr(condition)) ||
		!constantPerExecution(a.classifyStatement(loop.Body.List[0])) {
		return false, false
	}
	return shift, true
}

// doublingGuard accepts the guard `p <= n/2` written either way round, with the product
// on the admitted side and the parameter divided by the integer literal two on the other.
//
// The operator decides which side holds what, and both spellings mean the same
// comparison: the product is at most the parameter halved. The other arrangement of the
// same two operands, `n/2 <= p`, states the reversed comparison; it does not imply that
// twice the product stays within the parameter, so it cannot rule out an overflowing
// doubling, and it is refused however it is written.
func (a *analyzer) doublingGuard(condition *ast.BinaryExpr, product, parameter *types.Var) bool {
	var admitted, threshold ast.Expr
	switch condition.Op {
	case token.LEQ:
		admitted, threshold = condition.X, condition.Y
	case token.GEQ:
		admitted, threshold = condition.Y, condition.X
	default:
		return false
	}
	if a.objectOf(admitted) != product {
		return false
	}
	divisor, ok := threshold.(*ast.BinaryExpr)
	return ok && divisor.Op == token.QUO && a.objectOf(divisor.X) == parameter &&
		isIntegerLiteral(divisor.Y, "2")
}

// doublingStep accepts the product's own doubling written as the compound `p *= 2`, the
// plain assignment `p = p * 2`, the compound `p <<= 1` or the plain assignment
// `p = p << 1`, and says whether the source multiplies or shifts.
//
// Both forms double a value the guard admits, so both give the loop the same bound; what
// differs is the wording of the evidence. The target and, for a plain assignment, the
// value being doubled are matched by object identity, and the literal is the bare integer
// each form is written with, so a named constant, another variable and any other factor
// or shift count are all refused.
func (a *analyzer) doublingStep(statement ast.Stmt, product *types.Var) (shift, ok bool) {
	assign, isAssign := statement.(*ast.AssignStmt)
	if !isAssign || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 || a.objectOf(assign.Lhs[0]) != product {
		return false, false
	}
	if assign.Tok == token.MUL_ASSIGN {
		return false, isIntegerLiteral(assign.Rhs[0], "2")
	}
	if assign.Tok == token.SHL_ASSIGN {
		return true, isIntegerLiteral(assign.Rhs[0], "1")
	}
	if assign.Tok != token.ASSIGN {
		return false, false
	}
	// A plain assignment states the same doubling explicitly, so the value being
	// doubled has to be the product itself.
	operation, isOperation := assign.Rhs[0].(*ast.BinaryExpr)
	if !isOperation || a.objectOf(operation.X) != product {
		return false, false
	}
	if operation.Op == token.MUL {
		return false, isIntegerLiteral(operation.Y, "2")
	}
	if operation.Op == token.SHL {
		return true, isIntegerLiteral(operation.Y, "1")
	}
	return false, false
}

// doublingClass states the bound for one of the two scopes the proof covers. Only the
// declaration adds the setup and the return to the evidence; the size is the same one.
func doublingClass(proof doublingProof, loopEntry bool) classification {
	size := proof.dimension
	evidence, scope := proof.evidence(), "per loop entry"
	if !loopEntry {
		scope = "per invocation"
		evidence = append(evidence, "seeding the product and returning it each take constant time and leave "+
			"the parameter unchanged, so the size at loop entry is the size at function entry")
	}
	return logarithmic(evidence, size, "the doubling loop takes Θ("+logarithmicExpression(size.Symbol)+
		") "+scope+" where "+size.Definition)
}

// evidence names the facts that establish the bound, one clause per fact, and names the
// update the source really performs. The fixed setup and the return belong to the
// declaration's evidence alone, so the loop's own clauses count only its passes and its
// final guard.
//
// The overflow clause is the reason the guard is halved rather than the parameter itself:
// a guard admitting the product up to n would let the last doubling reach past the
// largest value the type holds, and a bound that wrapped would prove nothing.
func (proof doublingProof) evidence() []string {
	update := "multiplying by 2"
	if proof.shift {
		update = "a left shift by 1"
	}
	return []string{
		"the fresh local starts at the integer literal 1, so the product is positive",
		"the guard requires twice the positive product to fit within the parameter, so " + update +
			" cannot overflow",
		"doubling takes floor(log₂ " + proof.dimension.Name + ") passes for inputs above one and zero " +
			"otherwise",
		"each pass costs constant time, plus one final guard check",
	}
}
