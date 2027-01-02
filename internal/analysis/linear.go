package analysis

import (
	"go/ast"
)

// composeLoop lifts one proved range loop's bound to the inclusive bound of the named
// declaration that holds it, and reports whether the shape is narrow enough for the
// lift to be sound.
//
// The loop's own bound is per entry into that loop. It becomes a bound per invocation
// of the declaration only when nothing else in the body can change what the loop
// counts, skip the loop, end the invocation early, or add work the loop's bound does
// not already cover. So the body may hold exactly one range statement whose bound the
// rules proved, and every other direct statement must be a straight-line fixed-width
// scalar operation the rules also bound — with at most one ordinary return, and only
// as the body's last statement, handing back only the operands the same allowlist
// admits, its quotients, remainders and shifts read under the same constant-operand
// decision the body's updates use. One plain `var total int` declaration ahead of
// the traversals is the one exception: fixed-width storage the rules bound
// unconditionally constant, summed or not. A pair of nested ranges is lifted by
// the same route, over both of its sizes.
//
// Everything else refuses the lift and the declaration keeps whatever its ordinary
// composition reports, even where the loop itself has a per-entry result: a second
// loop, a loop whose time is not proved, a conditional, a call, a branch, a labeled
// or control-transferring statement, a return before the range, an index, a
// dereference, a division, a remainder or a shift the constant-operand reading does
// not vouch for, a store into or a read of a slice the loop traverses, a generic
// declaration, or a declaration the checker reported a problem anywhere in. The
// loop's own body is not re-checked here: the range rule proved it, and the one
// indexed access it admits stays inside that body.
//
// Only a named declaration is lifted. A function literal is composed by composeBody
// alone, so a loop inside one never reaches here and never lifts its closure.
func (a *analyzer) composeLoop(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	index, loop, ok := a.soleProvedLoop(declaration.Body.List)
	if !ok {
		return classification{}, false
	}
	return a.liftProvedLoop(declaration, declaration.Body.List, index, loop)
}

// liftProvedLoop lifts the bound of the one proved loop of a statement list to the
// inclusive bound of the declaration that holds those statements.
//
// The list is the segment the loop sits in and the declaration is the one whose own
// body holds it. composeLoop passes the whole body; the guarded-scan rule passes the
// segment behind its guard while keeping the original declaration, so the parameter
// resolution, the storage checks and the diagnostics every check below reads stay
// those of the declaration the loop really belongs to. Nothing here re-proves the
// loop: soleProvedLoop found it, and this only asks what surrounds it.
func (a *analyzer) liftProvedLoop(declaration *ast.FuncDecl, statements []ast.Stmt, index int,
	loop *ast.RangeStmt,
) (classification, bool) {
	// The loop's proof is already cached, so only the context the surrounding-work check
	// needs is built here and neither body is walked a second time.
	parameter, ok := a.rangeParameter(loop, declaration)
	if !ok {
		return classification{}, false
	}
	state := traversal{declaration: declaration, loop: loop, parameter: parameter}
	prelude := a.remainingRangePrelude(statements[:index], declaration, loop)
	rest := statements[index+1:]
	// A body may end in a single ordinary return, and only there: a return anywhere
	// else is a path out of the invocation that the loop's bound does not cover, and
	// the statements a return would sit among are then not all reached.
	returned := false
	if last := len(rest) - 1; last >= 0 {
		if _, ok := rest[last].(*ast.ReturnStmt); ok {
			rest, returned = rest[:last], true
		}
	}
	if !a.straightLine(prelude, &state) || !a.straightLine(rest, &state) {
		return classification{}, false
	}
	if returned {
		closing := statements[len(statements)-1]
		if !a.returnedOperandsComplete(closing, &state) || !constantPerExecution(a.classifyStatement(closing)) {
			return classification{}, false
		}
	}
	if bound := a.classifyStatement(loop).bound; bound.Growth == GrowthNestedRanges {
		outer, inner := bound.Dimension, bound.InnerDimension
		return nestedRanges(nestedDeclarationEvidence(outer.Symbol, inner.Symbol),
			outer, inner, nestedDeclarationReason(outer, inner)), true
	}
	dimension := state.dimension()
	return linear(linearDeclarationEvidence(dimension), dimension, declarationLinearReason(dimension)), true
}

// soleProvedLoop returns the index and the syntax of the one range statement of a body
// whose own bound the rules proved, and reports whether there is exactly one.
//
// A body with a second loop is refused even when both are proved: the cost of two
// traversals is a sum this composition does not perform, and reporting either one's
// bound as the declaration's would understate the other. A loop the rules proved a
// count for but not a time is refused too — an unproved loop is an unknown, and an
// unknown beside a proved one does not become a bound.
//
// Each admitted class also has to carry the typed evidence of its own class: a nested
// bound states its pair beside it and a linear bound states none. A bound whose growth
// class and record disagree is refused rather than lifted.
func (a *analyzer) soleProvedLoop(statements []ast.Stmt) (int, *ast.RangeStmt, bool) {
	index, loop := -1, (*ast.RangeStmt)(nil)
	for position, statement := range statements {
		rangeStatement, ok := statement.(*ast.RangeStmt)
		if !ok {
			continue
		}
		if index >= 0 {
			return 0, nil, false
		}
		class := a.classifyStatement(rangeStatement)
		growth := class.bound.Growth
		if !class.bound.Supported() || (growth != GrowthLinear && growth != GrowthNestedRanges) ||
			(growth == GrowthNestedRanges) != (class.nested != nil) {
			return 0, nil, false
		}
		index, loop = position, rangeStatement
	}
	if index < 0 || loop == nil {
		return 0, nil, false
	}
	return index, loop, true
}

// returnedOperandsComplete reports whether one body statement hands its results back
// as straight-line non-panicking work over storage the rules recognize.
//
// The closing return is held to the same allowlist as every other statement of the
// body, and for the same reasons. A result the rules classify as constant per
// execution can still panic — a division, a remainder, or a variable shift by a value
// the traversal produced is the ordinary case — so the classification alone does not
// say the invocation ends cleanly. On the constant-operand premise, though, a
// quotient, a remainder or a shift by a checked constant divisor or count is admitted
// exactly as it is inside a proved body: the operation completes only where its own
// operands complete, and the recursive operand checks still run, so a traversal lift
// checks its closing return's operands under that same decision. The permission
// rides on a local copy of the state and only where the state holds a real loop, so
// it reaches the terminal return's constant reading alone: no range key, call,
// conversion or index enters a return through it, a statement around the loop earns
// nothing, and a consumer that holds no loop — the scalar-space check — keeps
// refusing every quotient, remainder and shift there.
//
// And a result that reads the slice the loop ranges over, or reaches it through an
// index, contradicts the fact the lift rests on: the claim that nothing outside the
// loop touches that slice would be false, and the one index the allowlist admits
// stays inside the proved body, never in a return.
//
// A statement that is not a return is refused, so this is never reached for a shape
// the caller did not already establish as the body's last statement.
func (a *analyzer) returnedOperandsComplete(statement ast.Stmt, state *traversal) bool {
	returnStatement, ok := statement.(*ast.ReturnStmt)
	if !ok {
		return false
	}
	// The copy carries the permission to the constant reading alone; the caller's
	// own state keeps none, so nothing else the state serves changes.
	scope := *state
	scope.constantReturnOperands = state.loop != nil
	for _, result := range returnStatement.Results {
		if !a.operandIsScalar(result, &scope) {
			return false
		}
	}
	return true
}

// straightLine reports whether every direct statement of a slice is a straight-line
// fixed-width scalar operation the rules also bound.
//
// The shape is asked twice and both answers are required. The allowlist is what
// refuses the constructs that end a traversal early, block, panic, or reach storage
// the rules do not cover — including every read of and write to the slice parameter
// the loop ranges over, which is what keeps the length at function entry the length
// the loop counted. Straight-line checks every statement against a state carrying no
// key, so the one indexed access the range rule admits inside its own body never
// reaches these checks. The classification refuses what the allowlist admits but the
// rules cannot bound: an unsupported index is not constant, and an assumption is a
// precondition, not evidence.
//
// A return is not on the allowlist, so a return before the loop is refused here.
func (a *analyzer) straightLine(statements []ast.Stmt, state *traversal) bool {
	for _, statement := range statements {
		if !a.statementCompletes(statement, state) {
			return false
		}
		if !constantPerExecution(a.classifyStatement(statement)) {
			return false
		}
	}
	return true
}

// remainingRangePrelude returns the leading segment with at most one plain `var total
// int` taken off it for the ordinary straight-line check; a group, an initializer,
// another spelling of the type or a second statement keeps the plain allowlist.
func (a *analyzer) remainingRangePrelude(statements []ast.Stmt, declaration *ast.FuncDecl, loop *ast.RangeStmt) []ast.Stmt {
	if len(statements) != 1 {
		return statements
	}
	if _, ok := a.varZeroedLocal(statements[0], declaration, loop); !ok {
		return statements
	}
	if !constantPerExecution(a.classifyStatement(statements[0])) {
		return statements
	}
	return nil
}

// declarationLinearReason states why one declaration's inclusive time is linear in
// the size its one loop is stated in, naming both the size and the scope.
func declarationLinearReason(dimension Dimension) string {
	return "the body holds exactly one range loop, whose inclusive cost is Θ(1 + " + dimension.Symbol +
		") per entry into it; every other direct statement is a constant-time straight-line operation, " +
		"nothing in the body can skip the loop or change the length it counts, so the inclusive cost per " +
		"invocation is Θ(1 + " + dimension.Symbol + ") where " + dimension.Definition
}

// linearDeclarationEvidence names the facts that establish one declaration's
// inclusive Θ(1 + symbol) bound, one clause per fact.
func linearDeclarationEvidence(dimension Dimension) []string {
	name := dimension.Name
	return []string{
		"the body holds exactly one range loop and the rules proved that loop's inclusive cost linear, " +
			"so it accounts for the whole of the growth in the bound",
		"every other direct statement of the body is a straight-line fixed-width scalar operation with an " +
			"established unconditional Θ(1) bound and real evidence, so each adds a constant per invocation",
		"the loop is a direct statement of the body reached without any branch, return, call, or control " +
			"transfer, so no invocation skips it and no invocation enters it twice",
		"no statement outside the loop reads or writes the slice parameter the loop ranges over, so the " +
			"length that parameter held at function entry is the length " + dimension.Symbol + " counted at " +
			"range entry, and " + name + " is that same parameter",
		"the checker reported no problem anywhere in the declaration, so its evidence is complete rather " +
			"than partly missing",
	}
}
