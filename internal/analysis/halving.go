package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// forLoopReason is the reason a loop the rules do not recognize reports about its
// own cost.
const forLoopReason = "loops are not supported; the number of iterations depends on a bound this analysis " +
	"does not evaluate"

// halvingLoopReason is the reason a recognized halving loop reports about its own
// cost. It names the loop construct only, as a range loop's reason does: the exact
// counts are reported separately on the result, and how many times a body runs is a
// different fact from what the loop costs.
const halvingLoopReason = "the inclusive cost of a halving loop is not established; composing its exact " +
	"counts with the cost of its body is not performed here"

// halvingLoopCause is the root cause an enclosing operation reports in place of a
// halving loop's whole reason.
const halvingLoopCause = "the inclusive cost of a halving loop is not composed"

// The literals the canonical shape is written with, matched as the source's own
// integer literal tokens and never as a name or as text inside a string.
const (
	halvingGuard   = "1"
	halvingDivisor = "2"
)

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

// classifyFor classifies one loop as the construct it is, and reports the exact
// number of body executions and condition evaluations one entry into it performs
// when the rules recognize the shape.
//
// The counts and the bound are separate facts and neither is inferred from the other.
// Nothing here composes a cost, so a recognized loop stays unknown exactly as an
// unrecognized one is, and only its reason says which of the two it is.
func (a *analyzer) classifyFor(loop *ast.ForStmt) classification {
	halving, ok := a.halvingFacts(loop)
	if !ok {
		return unknown(forLoopReason)
	}
	return classification{reason: halvingLoopReason, cause: halvingLoopCause, halving: halving}
}

// halvingFacts establishes the two exact counts of one recognized halving loop, and
// refuses the loop at the first fact the rules cannot establish.
func (a *analyzer) halvingFacts(loop *ast.ForStmt) (*Halving, bool) {
	declaration, ok := a.directDeclaration(loop, loop.Body)
	if !ok || loop.Init != nil || loop.Post != nil {
		return nil, false
	}
	parameter, ok := a.halvingParameter(loop, declaration)
	if !ok || !a.halvingBody(loop.Body, parameter, declaration) {
		return nil, false
	}
	if a.declarationHasProblems(declaration) {
		return nil, false
	}
	dimension := halvingDimension(parameter)
	return &Halving{
		Scope:     halvingScope,
		Dimension: dimension,
		Body:      halvingFormula(dimension.Symbol),
		Guards:    halvingFormula(dimension.Symbol) + " + 1",
		Certainty: CertaintyEstablished,
		Evidence:  halvingEvidence(dimension.Symbol, parameter.Name()),
	}, true
}

// halvingParameter returns the fixed-width integer parameter the loop's guard tests,
// and the checker's own object for it.
//
// The guard must be that parameter compared above the integer literal one, and the
// parameter must be one the declaration's own parameter list declares: a local, a
// field, a package-level variable, a receiver, a call result, a selector, a type
// parameter, and a shadowed name are all different objects and are all refused. The
// width matters because the counts follow from what integer division does to a
// fixed-width integer, and an unresolved or non-integer type states none.
func (a *analyzer) halvingParameter(loop *ast.ForStmt, declaration *ast.FuncDecl) (*types.Var, bool) {
	condition, ok := loop.Cond.(*ast.BinaryExpr)
	if !ok || condition.Op != token.GTR || !isIntegerLiteral(condition.Y, halvingGuard) {
		return nil, false
	}
	return a.halvingVariable(condition.X, declaration)
}

// halvingBody reports whether the loop's body is the one halving assignment and
// nothing else.
//
// A second statement, or any statement that is not that assignment, is refused: the
// counts follow from the guard and the one halving step, so a body that also does
// work, returns, branches, or transfers control describes a different loop. Both
// spellings are accepted — `n = n / 2` and `n /= 2` — and a short declaration is
// not, because `n := n / 2` declares fresh storage instead of halving the parameter
// the guard tests.
func (a *analyzer) halvingBody(body *ast.BlockStmt, parameter *types.Var, declaration *ast.FuncDecl) bool {
	if len(body.List) != 1 {
		return false
	}
	assign, ok := body.List[0].(*ast.AssignStmt)
	if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return false
	}
	target, ok := a.halvingVariable(assign.Lhs[0], declaration)
	if !ok || target != parameter {
		return false
	}
	switch assign.Tok {
	case token.ASSIGN:
		division, ok := assign.Rhs[0].(*ast.BinaryExpr)
		if !ok || division.Op != token.QUO || !isIntegerLiteral(division.Y, halvingDivisor) {
			return false
		}
		source, ok := a.halvingVariable(division.X, declaration)
		return ok && source == parameter
	case token.QUO_ASSIGN:
		return isIntegerLiteral(assign.Rhs[0], halvingDivisor)
	default:
		return false
	}
}

// halvingVariable returns the checker's own object for one direct reference to the
// declaration's integer parameter, or refuses the reference.
//
// Only a plain identifier is a reference here, and it is matched by identity with a
// parameter the declaration declares: a field, a selector, an index, a dereference,
// a call, a local, and a global are all different objects. Every reference the shape
// contains — the guard's operand, the assignment's destination, and the division's
// dividend — is asked this question, so the three cannot name three different
// quantities.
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
	if parameter == nil || !isIntegerType(parameter.Type()) {
		return nil, false
	}
	return parameter, true
}

// isIntegerType reports whether a checked type is an integer of a fixed width.
//
// The assertion is on the type the runtime actually stores, so a named integer type
// is admitted exactly as its base type is, and every signed and unsigned width is
// admitted alike. A float, a complex, a boolean, a string, a pointer, a container,
// a type parameter, and anything the checker typed nothing for are refused.
func isIntegerType(typ types.Type) bool {
	basic, ok := underlyingOf(typ).(*types.Basic)
	if !ok {
		return false
	}
	return basic.Info()&types.IsInteger != 0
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
	symbol := halvingSymbol
	if name == halvingSymbol {
		symbol = occupiedHalvingSymbol
	}
	return Dimension{
		Name:       name,
		Symbol:     symbol,
		Definition: symbol + " = max(1, " + name + ")",
	}
}

// halvingEvidence names the facts that establish one halving loop's two counts, one
// clause per fact.
func halvingEvidence(symbol, name string) []string {
	return []string{
		"the loop is a direct statement of a non-generic function declaration's own body, so every statement " +
			"of that body belongs to one invocation and none of them is shared",
		"the loop tests that declaration's own fixed-width integer parameter above the integer literal " +
			halvingGuard + " and its one body statement halves the very same parameter by the integer literal " +
			halvingDivisor + ", matched by the checker's own object identity on every reference and never by " +
			"name",
		"integer division by " + halvingDivisor + " on a value above " + halvingGuard + " strictly decreases " +
			"it and reaches " + halvingGuard + ", where the guard fails, so the body runs " + halvingFormula(symbol) +
			" times per entry into this loop",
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
