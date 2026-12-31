package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// One flag decides between leaving the invocation and running one complete scan of a
// slice, so the two paths are the declaration's two cases and no single tight bound
// covers both. The declaration keeps its unknown inclusive time beside them: nothing
// here sums the two paths, states a count for either, or reads storage out of a case.
const (
	guardedScanCause  = "an independent flag skips a complete scan, so the declaration has separate best and worst cases"
	guardedScanReason = "one flag selects between a constant exit and a complete scan of the slice, " +
		"so no single tight bound covers every input"
)

// guardedScanFacts proves the two cases of one guarded full scan, over the two
// parameters read by object identity and by their resolved types:
//
//	func Direct(skip bool, values []int) int {
//	    if skip { return 0 }
//	    total := 0
//	    for _, value := range values { total += value }
//	    return total
//	}
//
//	func Forward(values []int, run bool) int {
//	    if !run { return -1 }
//	    return Sum(values)
//	}
//
// The body's first statement is the guard, and its condition is the declaration's own
// bool parameter or its negation, so nothing can alter the flag before a path is
// chosen and both paths stay reachable for some input. Behind it the scanning path is
// either one complete range over the declaration's own []int parameter with
// straight-line fixed-width work around it, or one return of one direct call handing
// that parameter to a helper whose complete traversals the scan-helper index already
// proved. Both paths have to be proved: a path the rules cannot account for leaves the
// declaration without cases, because unknown work licenses no conditional bound.
func (a *analyzer) guardedScanFacts(declaration *ast.FuncDecl) (SearchCases, bool) {
	// A blank name has no object a caller reaches, so the cases would never be read.
	if !a.searchDeclarationReady(declaration) || declaration.Name.Name == "_" ||
		!a.resultIsPlainInt(declaration) {
		return SearchCases{}, false
	}
	values, flag, ok := a.guardedScanParameters(declaration)
	if !ok {
		return SearchCases{}, false
	}
	list := declaration.Body.List
	if len(list) < 2 {
		return SearchCases{}, false
	}
	if !a.guardedScanExit(list[0], declaration, flag, values) {
		return SearchCases{}, false
	}
	rest := list[1:]
	size := searchDimension(values, searchSymbolFor(values.Name(), flag.Name()))
	scanned, ok := a.guardedScanForward(rest, declaration, values)
	if !ok {
		if scanned, ok = a.guardedScanLoop(rest, declaration, values, size.Symbol); !ok {
			return SearchCases{}, false
		}
	}
	return guardedScanCases(size, scanned), true
}

// guardedScanParameters returns the two parameters one guarded scan reads: the plain
// []int slice the scanning path traverses and the plain bool flag its guard tests.
// Each field declares exactly one nonblank name, one field carries each type, and the
// two names denote the very parameters the checker resolved for this declaration's own
// signature, so a name recovered elsewhere is not read as one of them.
func (a *analyzer) guardedScanParameters(declaration *ast.FuncDecl) (values, flag *types.Var, ok bool) {
	fields := declaration.Type.Params
	if fields == nil || len(fields.List) != 2 {
		return nil, nil, false
	}
	declared := [2]*types.Var{}
	for index, field := range fields.List {
		variable, ok := a.searchParameter(field)
		if !ok || variable == nil {
			return nil, nil, false
		}
		switch {
		case a.plainIntSlice(field.Type):
			if values != nil {
				return nil, nil, false
			}
			values = variable
		case a.isPredeclared(field.Type, types.Typ[types.Bool]):
			if flag != nil {
				return nil, nil, false
			}
			flag = variable
		default:
			return nil, nil, false
		}
		declared[index] = variable
	}
	if values == nil || flag == nil || values == flag {
		return nil, nil, false
	}
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok {
		return nil, nil, false
	}
	parameters := function.Signature().Params()
	if parameters.Len() != 2 {
		return nil, nil, false
	}
	for index, variable := range declared {
		if variable != parameters.At(index) {
			return nil, nil, false
		}
	}
	return values, flag, true
}

// guardedScanExit checks the guard that opens the body: an if with no initializer and
// no else block whose condition is the flag itself or its negation, and whose body is
// exactly one return of one result.
//
// The returned operand is held to the same allowlist a traversal body is, over a state
// that carries no active key and no range: a division, a remainder, a shift, a call, a
// dereference and a selector all stay out, because work the rules classify as constant
// can still panic and a path that panics is not the constant path this case states.
// The slice parameter is carried as the state's parameter, so the skipping path cannot
// read the slice it claims to skip either.
func (a *analyzer) guardedScanExit(statement ast.Stmt, declaration *ast.FuncDecl, flag, values *types.Var) bool {
	branch, ok := statement.(*ast.IfStmt)
	if !ok || branch.Init != nil || branch.Else != nil || branch.Body == nil ||
		len(branch.Body.List) != 1 || !a.guardFlagTest(branch.Cond, flag) {
		return false
	}
	closing, ok := branch.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return false
	}
	state := traversal{declaration: declaration, parameter: values}
	return a.operandIsScalar(closing.Results[0], &state) && constantPerExecution(a.classifyStatement(closing))
}

// guardFlagTest reports whether one guard condition is the flag itself or its
// negation. Both are read by object identity, so a local, a parameter or a field that
// shares the flag's spelling states nothing, and any other condition, including a
// parenthesised spelling and a comparison, is refused.
func (a *analyzer) guardFlagTest(condition ast.Expr, flag *types.Var) bool {
	if a.objectOf(condition) == flag {
		return true
	}
	negation, ok := condition.(*ast.UnaryExpr)
	return ok && negation.Op == token.NOT && a.objectOf(negation.X) == flag
}

// guardedScanLoop proves the scanning path that inlines the scan, over the statements
// behind the guard, and refuses the shape whenever the rules cannot account for all of
// it.
//
// The lift is the one composeLoop performs over a declaration's own body, applied to
// the segment behind the guard and to the original declaration, so the loop is proved
// complete by the same range rule, the surrounding statements are the same straight-line
// fixed-width work, and the closing return is held to the same operand allowlist. What
// is added here is the two pins the case rests on: the loop ranges over this
// declaration's own slice parameter, and the loop's own bound is the established
// unconditional linear one over it, which is the same gate the scan-helper index asks
// of a helper. The lift reports no conditional traversal, so the loop is asked directly.
func (a *analyzer) guardedScanLoop(statements []ast.Stmt, declaration *ast.FuncDecl, values *types.Var,
	symbol string,
) ([]string, bool) {
	index, loop, ok := a.soleProvedLoop(statements)
	if !ok {
		return nil, false
	}
	if parameter, ok := a.rangeParameter(loop, declaration); !ok || parameter != values {
		return nil, false
	}
	if !provedScanTraversal(a.classifyStatement(loop), values) {
		return nil, false
	}
	if _, ok := a.liftProvedLoop(declaration, statements, index, loop); !ok {
		return nil, false
	}
	name := values.Name()
	return []string{
		"the statements behind the guard hold exactly one range over " + name + ", whose inclusive cost the " +
			"rules proved Θ(1 + " + symbol + ") over one complete traversal, so no path leaves it early",
		"every other direct statement of that path is a straight-line fixed-width scalar operation with an " +
			"established unconditional Θ(1) bound and real evidence, so each adds a constant",
		"no statement outside that range reads or writes " + name + ", so the length the parameter held at " +
			"entry is the length the range counted",
		"the range runs to the end of the slice, so the traversal covers the whole " + name + " and its cost " +
			"grows with that length, and the linear term is tight",
	}, true
}

// guardedScanForward proves the scanning path that forwards, over the statements behind
// the guard: exactly one return of one direct call handing the declaration's own slice
// parameter to a helper the scan-helper index already proved.
//
// The index holds a helper only when the rules proved complete traversals of one of its
// parameters unconditionally, so the traversal this path performs is proved and not
// assumed, and a helper proved over two passes keeps the same bound and differs only in
// the wording. A cycle stays out by that same gate, not by a claim that an indexed
// helper holds no call: its proved body may still carry fixed-width work such as a
// conversion. Every helper scanHelperCall accepts here is a one-parameter
// func([]int) int over a direct range the rules proved, so an unsupported recursive
// call of this two-parameter declaration never qualifies as one and nothing reached
// through the index is a cycle.
func (a *analyzer) guardedScanForward(statements []ast.Stmt, declaration *ast.FuncDecl,
	values *types.Var,
) ([]string, bool) {
	if len(statements) != 1 {
		return nil, false
	}
	closing, ok := statements[0].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return nil, false
	}
	call, ok := closing.Results[0].(*ast.CallExpr)
	if !ok {
		return nil, false
	}
	callee, passes, ok := a.scanHelperCall(declaration, call, values)
	if !ok {
		return nil, false
	}
	name := callee.Name()
	return []string{
		"the one statement behind the guard is a return of one direct call to " + name,
		forwardedScanEvidence(name, passes),
		"the argument " + values.Name() + " is the caller's own slice parameter, so passing it copies one slice " +
			"descriptor and preserves the length the helper traverses",
		"the call and the return add only constant work, and a call pays its setup even over an empty slice",
		"the helper's proved bound grows with the length it traverses, so the linear term is tight",
	}, true
}

// guardedScanCases states the two cases of one proved guarded scan: the skipping path
// is the best case and the scanning path the worst, each over the same size, and each
// with its own evidence.
func guardedScanCases(size Dimension, scanned []string) SearchCases {
	return searchCasesPair(SearchGuardedScan, size,
		SearchCase{Evidence: guardedScanBestEvidence(), Reason: guardedScanBestReason()},
		SearchCase{Growth: GrowthLinear, Expression: linearExpression(size.Symbol),
			Evidence: guardedScanWorstEvidence(scanned), Reason: guardedScanWorstReason()})
}

// guardedScanBestEvidence names the facts that make the skipping path the best case:
// one test, one fixed-width return, and a path every length really reaches.
func guardedScanBestEvidence() []string {
	return []string{
		"the flag is one plain bool parameter and the guard is the body's first statement, so the test is one " +
			"read of that bool, or of its negation, and no statement can alter the flag before a path is chosen",
		"the skipping path returns one fixed-width scalar it never computes by scanning, so it performs no work " +
			"that grows with any input",
		"the flag is independent of every other input, so both values of it are reachable at every slice " +
			"length, and the constant bound is tight rather than an artifact of an unreachable one",
	}
}

// guardedScanWorstEvidence states the scanning path over the size. The guard, the
// setup and the closing return are fixed work an empty slice still pays, each complete
// pass charges fixed work per iteration under the proof already held for the scan, and
// the passes themselves are what grows.
func guardedScanWorstEvidence(scanned []string) []string {
	evidence := append([]string{
		"the scanning path runs the same guard, which is one read of the flag or of its negation, then its " +
			"fixed setup and its closing return, and all three are constant even over an empty slice",
		"each complete pass charges fixed work per iteration under the proof the scan already carries, and " +
			"that proof is over the slice and not over its elements",
	}, scanned...)
	return append(evidence,
		"the flag decides the path before any scan starts, so no invocation pays for both paths and the "+
			"scanning path is the worst one")
}

func guardedScanBestReason() string {
	return "the flag can send the invocation straight to its one fixed-width return, and nothing before that " +
		"return grows with any input"
}

func guardedScanWorstReason() string {
	return "the flag can send the invocation to the complete scan, which traverses the whole slice"
}
