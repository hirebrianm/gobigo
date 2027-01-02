package analysis

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// indexScalarLeaves records eligibility by checker object before the
// ordinary traversal so file order cannot affect resolution. Free functions are
// checked by the leaf rule and methods by the value-receiver method leaf rule.
// The body check excludes calls before any expression classification. A free
// function the signature gate admits is recorded on the transform chain, on the
// table chain and on the wrapper chain on the same pass, so every file of a
// selection registers its candidates before any proof runs and a chain crosses a
// file boundary in either direction. None of the three chains proves anything here:
// the signature gate is the only test that runs on this pass, and all three proofs
// wait for the first call that needs one, by which time the broken-name index has
// closed over the whole selection. The established constant callee route holds no
// register of its own: it reads the wrapper chain's candidates, whose signature gate
// admits every shape it can consider.
func (a *analyzer) indexScalarLeaves(parsed *ast.File) {
	for _, declaration := range parsed.Decls {
		funcDecl, ok := declaration.(*ast.FuncDecl)
		if !ok || funcDecl.Body == nil {
			continue
		}
		function, ok := a.evidence.defs[funcDecl.Name].(*types.Func)
		if !ok {
			continue
		}
		// Helper evidence is no evidence until the shared semantic premise passes: a
		// declaration the premise refuses states no width a caller may charge, so no
		// positive leaf entry stands for it and neither candidate chain holds one.
		// The negative entry is kept, because a caller reads it for the explicit
		// reason it states, and both chain proofs read the premise themselves.
		if _, valid := a.semanticValidity(funcDecl); !valid {
			a.scalarLeaves[function] = false
			continue
		}
		if function.Signature().Recv() != nil {
			a.scalarLeaves[function] = a.methodLeaf(function, funcDecl)
			continue
		}
		a.scalarLeaves[function] = a.scalarLeaf(function, funcDecl)
		a.transforms.register(function, a, funcDecl)
		a.tables.register(function, a, funcDecl)
		// The wrapper candidates join the same pass, so a wrapper chain crosses a file
		// boundary in either direction and every proof below finds the whole selection
		// considered. Like both chains beside it, it proves nothing here.
		a.wrappers.register(function, a, funcDecl)
	}
}

// scalarLeaf checks the resolved signature, parameters and body together.
func (a *analyzer) scalarLeaf(function *types.Func, declaration *ast.FuncDecl) bool {
	if !scalarResult(function) {
		return false
	}
	if !a.scalarParameters(function.Signature().Params()) {
		return false
	}
	if a.declarationHasProblems(declaration) {
		return false
	}
	return a.leafBody(declaration)
}

// scalarParameters reports whether every parameter of one signature is a named,
// nonblank fixed-width scalar. A leaf takes exactly these parameters: an unnamed
// or blank one names no storage the rules read, and a parameter outside the
// scalar subset is not a leaf's. Free leaves and method leaves share it.
//
// A parameter the checker typed over a name it rejected is not one either: the
// leaf rule charges a call the width of the parameter it passes, so the recovered
// type alone does not show the parameter holds that width.
func (a *analyzer) scalarParameters(parameters *types.Tuple) bool {
	for i := 0; i < parameters.Len(); i++ {
		param := parameters.At(i)
		if param.Name() == "" || param.Name() == "_" {
			return false
		}
		if !a.soundScalarType(param.Type()) {
			return false
		}
	}
	return true
}

// leafBody checks the one-return body of a scalar leaf, free or method: exactly
// one statement, a return of exactly one expression. The operand walk runs
// before the classification, so no call is followed, including a cycle.
func (a *analyzer) leafBody(declaration *ast.FuncDecl) bool {
	body := declaration.Body
	if len(body.List) != 1 {
		return false
	}
	closing, ok := body.List[0].(*ast.ReturnStmt)
	if !ok {
		return false
	}
	if len(closing.Results) != 1 {
		return false
	}
	state := &traversal{declaration: declaration}
	if !a.leafOperandIsScalar(closing.Results[0], state) {
		return false
	}
	return constantPerExecution(a.classifyStatement(closing))
}

// leafOperandIsScalar reports whether one returned operand is straight-line
// scalar work. The short-circuit operators are transparent over pure operands:
// both sides of a && or || are checked even when one may be skipped, so every
// operand meets the leaf purity rules before the classification bounds the
// whole return.
func (a *analyzer) leafOperandIsScalar(expr ast.Expr, state *traversal) bool {
	switch node := ast.Unparen(expr).(type) {
	case *ast.BinaryExpr:
		if node.Op == token.LAND || node.Op == token.LOR {
			return a.leafOperandIsScalar(node.X, state) && a.leafOperandIsScalar(node.Y, state)
		}
	case *ast.UnaryExpr:
		if node.Op == token.NOT {
			return a.leafOperandIsScalar(node.X, state)
		}
	}
	return a.operandIsScalar(expr, state)
}

// Direct calls, recursion and storage proofs require a free function.
func scalarResult(function *types.Func) bool {
	signature := function.Signature()
	return scalarSignature(signature) && signature.Recv() == nil
}

// The scalar leaf rule accepts exactly one unnamed fixed-width scalar result.
// The guard rule validates result shapes itself, at any fixed count.
func scalarSignature(signature *types.Signature) bool {
	if signature == nil || signature.Variadic() {
		return false
	}
	if typeParams := signature.TypeParams(); typeParams != nil && typeParams.Len() > 0 {
		return false
	}
	results := signature.Results()
	if results.Len() != 1 {
		return false
	}
	result := results.At(0)
	return result.Name() == "" && isFixedWidthScalar(result.Type())
}

// classifyLeafCall handles calls to functions declared with a body in the
// analyzed scope: this file for Analyze, the selection for AnalyzePackage.
// Each argument must have an independently established cost, and a transform or
// table call additionally refuses actuals that rest on a name the checker
// rejected. A callee the index holds is a scalar leaf, or, when its whole
// declaration is proved, an unsigned word transform, a constant-table read, a
// free-function wrapper or an established constant callee; every other callee in
// the index gets an explicit reason.
//
// All five share the one composition below: the call is the invocation plus the
// straight-line sum of its arguments. Four of them hold a constant of their own and
// keep the call constant, while a wrapper's bound may itself grow with an input size,
// which the sum carries through unchanged. Either way an argument whose cost grows
// makes the whole call grow with that same size over an operation the shared sum holds
// to run to completion, and one the rules can cost but not bound unconditionally rides
// up onto the call as a precondition it carries. What each rule proved about the
// callee's own declaration is the clause the call states and nothing the argument list
// decides, so a proved read keeps the count and the assumptions of its own body while a
// proved transform keeps its own width gate.
func (a *analyzer) classifyLeafCall(ident *ast.Ident, call *ast.CallExpr) (classification, bool) {
	callee, _ := a.evidence.object(ident).(*types.Func)
	leaf, declared := a.scalarLeaves[callee]
	if !declared {
		return classification{}, false
	}
	name := callee.Name()
	// Settle both chains once, so no declaration is proved twice and every
	// verdict below reads one resolution of each.
	var table tableProof
	var transform bool
	if !leaf {
		table = a.tables.proved(callee)
		transform = a.transforms.proved(callee)
		if !table.ok && !transform {
			// The wrapper route is asked first of the two declaration-bound routes,
			// because it reads the bound the ordinary rules proved for the whole
			// declaration and the two chains above state tighter facts about their own
			// declarations. The constant callee route is the last thing a held callee
			// is asked: it reads the one whole-declaration verdict the ordinary rules
			// memoized for a guarded declaration and states a cost only.
			if summary, admitted := a.wrappers.summary(callee); admitted {
				return a.wrapperCall(callee, summary, call), true
			}
			if admission := a.guardedCallee(callee); admission.admitted {
				return a.constantCalleeCall(name, callee, call, admission.settled), true
			}
			return a.notAScalarLeafCallee(name), true
		}
	}
	if refused, ok := a.leafCallForm(name, callee.Signature().Params().Len(), call); ok {
		return refused, true
	}
	arguments := a.classifyCallArguments(call)
	if leaf {
		return a.scalarLeafCall(name, call, arguments), true
	}
	if refused, ok := a.wordActualRefusal(name, call.Args); ok {
		return refused, true
	}
	if transform {
		return a.provedConstantCalleeCall(name, functionObject, call, arguments, []string{wordDeclarationClause},
			calleeCallReason(wordTransformKind, name), nil), true
	}
	// A constant-table read keeps the assumptions its own bound carries, so the
	// call states them beside whatever its arguments add and only an intact active
	// directory can discharge the shadow ones.
	return a.provedConstantCalleeCall(name, functionObject, call, arguments,
		[]string{tableDeclarationClause(table.reads)}, tableCallReason(name, table.reads),
		table.bound.assumptions), true
}

// notAScalarLeafCallee states the refusal of a call of a callee the index holds
// but whose declaration is not a scalar leaf. Free-leaf and method-leaf calls
// share it.
func (a *analyzer) notAScalarLeafCallee(name string) classification {
	return unknown(fmt.Sprintf("the call to %s is not a supported operation; %s declares it, but "+
		"its declaration is not a scalar leaf, so no constant cost is established for it", name,
		a.calleeScope()))
}

// leafCallForm states the refusals every scalar-leaf call shares, whether the
// callee is a free function or a method: the malformed forms, the arguments that
// are not resolved fixed-width scalars, and a subtree the checker reported a
// problem for. It reports the first refusal in the order the rules check them,
// and reports false, doing no further work, for a call it does not refuse.
//
// What an argument costs is not settled here, because every scalar rule composes its
// arguments' costs through the shared sum. The one rule that still demands a tight
// constant of every argument is the struct-forwarding rule, which reads the same
// constantPerExecution gate over its own classified arguments.
//
// The width of the arguments is this rule's own requirement and no other's: the
// leaf rule charges a call the width of the parameter it passes, so an argument
// outside the scalar subset names no width the rule may charge.
func (a *analyzer) leafCallForm(name string, params int, call *ast.CallExpr) (classification, bool) {
	if refused, ok := a.malformedCallForm(name, params, call); ok {
		return refused, true
	}
	for i, argument := range call.Args {
		if !a.resolvedScalar(argument) {
			if len(call.Args) == 1 {
				return unknown(fmt.Sprintf("the argument of the call to %s is not a resolved fixed-width scalar", name)), true
			}
			return unknown(fmt.Sprintf("argument %d of the call to %s is not a resolved fixed-width scalar", i+1, name)), true
		}
	}
	if refused, ok := a.unsoundCallForm(call); ok {
		return refused, true
	}
	return classification{}, false
}

// malformedCallForm states the refusals one invocation form itself carries: an
// ellipsis and an argument count the callee's signature does not take. Both are
// questions about the call and no callee, so the wrapper rule reads them too, while
// the scalar rules add the width requirement of leafCallForm above.
func (a *analyzer) malformedCallForm(name string, params int, call *ast.CallExpr) (classification, bool) {
	if call.Ellipsis.IsValid() {
		return unknown(fmt.Sprintf("%s is called with an ellipsis, so the invocation is not the supported "+
			"call form", name)), true
	}
	if len(call.Args) != params {
		if len(call.Args) == 1 {
			if _, ok := a.evidence.typeOf(call.Args[0]).(*types.Tuple); ok {
				return unknown("a multi-value argument is outside the scalar leaf rule"), true
			}
		}
		return unknown(fmt.Sprintf("%s is called with the wrong number of arguments", name)), true
	}
	return classification{}, false
}

// unsoundCallForm refuses one call the discovery recorded inside a subtree the type
// checker reported a problem for, which no malformed form and no argument shape test
// reaches. The scalar rules state this refusal after the argument widths, so a call
// with both faults names the one the rules check first.
func (a *analyzer) unsoundCallForm(call *ast.CallExpr) (classification, bool) {
	if discovered := a.nodes[call]; discovered != nil && a.unsound(discovered) {
		return unknown("the call is inside a subtree the type checker reported a problem for, so its cost " +
			"is not classified"), true
	}
	return classification{}, false
}

// handedCallForm states the invocation refusals the two declaration-bound routes share
// and, when the call stands, what each argument of it costs handed over, in source
// order.
//
// Both refusals are questions about the call and no callee, so both routes read them
// before either reads an argument: the growing wrapper route reads the actual that
// stands in the wrapper's size parameter, which is an index this gate sizes. An
// unsupported argument is not refused here — it refuses the shared sum below.
//
// The second result is the refusal and counts only while the third is false.
func (a *analyzer) handedCallForm(name string, callee *types.Func, call *ast.CallExpr) (
	[]classification, classification, bool,
) {
	if refused, ok := a.unsoundCallForm(call); ok {
		return nil, refused, false
	}
	if refused, ok := a.malformedCallForm(name, callee.Signature().Params().Len(), call); ok {
		return nil, refused, false
	}
	arguments := make([]classification, 0, len(call.Args))
	for _, argument := range call.Args {
		arguments = append(arguments, a.handedArgument(argument))
	}
	return arguments, classification{}, true
}

// classifyCallArguments classifies every argument of one call, in source order,
// once each. The memo keeps a repeated read of the same node free.
func (a *analyzer) classifyCallArguments(call *ast.CallExpr) []classification {
	arguments := make([]classification, 0, len(call.Args))
	for _, argument := range call.Args {
		arguments = append(arguments, a.classifyExpr(argument))
	}
	return arguments
}

// firstFailedArgument returns the position of the first argument the straight-line
// sum could not compose into the call, and whether the list holds one. A supported
// constant composes, conditional or not, and so does one supported growth the sum
// can state, so the combination fails on an unsupported argument or on a growth it
// cannot carry, and not on a supported constant ahead of one. The combination can
// also refuse over a pair of growing parts or an operation that may not finish, and
// then no single argument failed and the false result says so.
func firstFailedArgument(arguments []classification) (int, bool) {
	for position, argument := range arguments {
		if argument.failed() {
			return position, true
		}
		if argument.growing() {
			if _, stated := additiveSizes(argument); !stated {
				return position, true
			}
		}
	}
	return 0, false
}

// calleeCallRefusal words the refusal of one call of a constant callee whose arguments
// the sum could not add up. It names an argument only where the sum failed on that
// argument, and then only as an argument the sum could not compose, because the rule
// composes an argument that grows rather than demanding a constant of it. A refusal
// over a pair of growing parts, or over an operation that may not run to completion,
// belongs to the operation and not to any one argument, so it names no argument and
// states no requirement of one the call could have carried.
func calleeCallRefusal(name string, arguments []classification) string {
	position, found := firstFailedArgument(arguments)
	if !found {
		return "the call to " + name + " cannot be classified because its arguments do not add up to one " +
			"bound the rules state"
	}
	if len(arguments) == 1 {
		return "the call to " + name + " cannot be classified because its argument has no composable bound"
	}
	return fmt.Sprintf("the call to %s cannot be classified because argument %d has no composable bound",
		name, position+1)
}

// The kinds one supported call of a constant callee names in its reason. Every rule
// that holds a constant callee of its own reads calleeCallReason with the kind that
// names it, so the four word the same fact the same way.
const (
	// scalarLeafKind names a scalar leaf.
	scalarLeafKind = "scalar leaf"
	// scalarLeafMethodKind names a scalar value-receiver method leaf.
	scalarLeafMethodKind = "scalar leaf method"
	// wordTransformKind names an unsigned word transform.
	wordTransformKind = "unsigned word transform"
)

// scalarLeafCall states the cost of one call of a scalar leaf, which holds no work
// of its own beyond the invocation.
func (a *analyzer) scalarLeafCall(name string, call *ast.CallExpr, arguments []classification) classification {
	return a.provedConstantCalleeCall(name, functionObject, call, arguments, []string{leafDeclarationClause},
		calleeCallReason(scalarLeafKind, name), nil)
}

// provedConstantCalleeCall states the cost of one call of a callee whose own
// inclusive work is a constant, which is what a scalar leaf and a wrapper of one
// constant bound both state.
//
// The leaf performs no work of its own beyond the invocation, and a constant wrapper
// adds only the work its own declaration states, so the call is the invocation plus
// the cost of evaluating its arguments, and the shared straight-line sum states
// that: a constant argument list keeps the constant call it always had, an argument
// that grows with an input size makes the whole call grow with that same size, and
// two arguments that grow in two independent sizes make it grow in the sum of the two.
// The callee still performs no scan of its own, so it never adds a size of its own.
//
// The call evaluates every argument, so an argument the rules can cost but not bound
// unconditionally is composed like any other and the call keeps the precondition it
// carries, whether the callee is a leaf or a wrapper. An argument the rules left
// unsupported still refuses the sum.
//
// The invocation is charged once, here, where the call is. Nothing below it is
// re-costed and nothing above it inherits it early: a later read of the result is
// the constant read of a local it is.
//
// object is the kind of object the checker resolved the callee to, clauses are the
// facts the rule proved about the callee's own declaration, stated in the order the
// rule states them and placed after that resolution and before what the argument list
// contributes, reason is the cost one supported call of that callee carries, which the
// caller words with whatever its own rule states, and assumptions are the preconditions
// the callee's own bound keeps, which ride onto the call instead of being settled here.
// A scalar leaf and a proved transform carry none.
func (a *analyzer) provedConstantCalleeCall(name, object string, call *ast.CallExpr,
	arguments []classification, clauses []string, reason string, assumptions []string,
) classification {
	sum, cause, ok := a.combineStraightLine(call, arguments)
	if !ok {
		return unsupported(calleeCallRefusal(name, arguments), cause)
	}
	// The assumptions a callee's own bound carries are a settled record this call only
	// reads, so the sum starts from a copy of its own and never writes into the slice
	// the chain memoized.
	assumptions = appendAssumptions(slices.Clone(assumptions), sum.assumptions...)
	if len(sum.sizes) == 0 {
		// Nothing grows, so the call is the constant its arguments made it: a
		// conditional argument is a precondition the file could not settle and rides up
		// onto the call, which then states it, and an unsupported one refused the sum
		// above. Neither becomes an established constant here.
		evidence := a.resolvedCallee(name, object, clauses, calleeArgumentCost(call.Args, arguments))
		if len(assumptions) > 0 {
			return conditionalConstant(evidence, assumptions, reason)
		}
		return constant(evidence, reason)
	}
	sizes := sum.rendered()
	evidence := a.resolvedCallee(name, object, clauses,
		"the call evaluates every argument exactly once and then performs the callee's own constant work, so "+
			"the arguments carry the growth and the invocation adds a constant to it")
	evidence = append(evidence, straightPartsClause(sizes))
	grown := grownCalleeCallReason(reason, sizes)
	return classifySizes(evidence, assumptions, sizes, grown)
}

// grownCalleeCallReason states the cost of one call of a constant callee whose
// argument grows, in the sizes that argument's own bound states, by adding them to the
// reason the call already carries for its own constant work.
func grownCalleeCallReason(reason string, sizes []scanSize) string {
	return reason + ", so the whole call costs " + straightBoundClause(sizes)
}

// calleeCallReason states the cost one supported call of a constant callee carries
// and what it rests on.
func calleeCallReason(kind, name string) string {
	return "call of the " + kind + " " + name + ", whose own inclusive cost is Θ(1) per invocation"
}

// calleeScope words a statement about where a callee's declaration is. An
// isolated analysis has only the file it was given, and a selection says
// neither "this file" nor a path for a sibling.
func (a *analyzer) calleeScope() string {
	if a.packageMode {
		return "the package"
	}
	return "this file"
}

// The kind of object one call's resolution clause names. The checker holds a free
// function and a method both as *types.Func, so the two are different declarations
// rather than different kinds of object, and the evidence names the kind it resolved:
// a call of a method never states that it resolved a function.
const (
	functionObject = "function object"
	methodObject   = "method object"
)

// resolvedCallee assembles the evidence of one call from the resolution of its
// callee, the clauses the rule holds that callee to, and whatever the call's own
// argument list contributes. Every call rule reads it, so a rule that words its
// arguments differently — one whose argument may grow — still states the same facts
// about the callee, and a rule that holds a second fact about the call, a receiver for
// instance, states it among those clauses in the order it wants it read.
func (a *analyzer) resolvedCallee(name, object string, clauses []string, arguments string) []string {
	declares := "a " + object + " the package declares as "
	if !a.packageMode {
		declares = "the " + object + " this file declares as "
	}
	evidence := make([]string, 0, len(clauses)+2)
	evidence = append(evidence, "the checker resolved the callee to "+declares+name)
	evidence = append(evidence, clauses...)
	return append(evidence, arguments)
}

// leafDeclarationClause states the body restriction one scalar-leaf declaration
// is held to. Free leaves and method leaves share it: neither body holds a call,
// index, dereference, division, shift or external read.
const leafDeclarationClause = "that declaration is a scalar leaf with one return and no call, index, " +
	"dereference, division, shift or external read"

// leafArgumentCost states what one argument list contributes when every argument of
// it is an established unconditional constant, which is the claim calleeArgumentCost
// earns before it falls through to this wording.
func leafArgumentCost(arguments []ast.Expr) string {
	switch len(arguments) {
	case 0:
		return "the call passes no arguments"
	case 1:
		return "the argument " + describe(arguments[0]) + " is an established unconditional Θ(1) operation with real " +
			"evidence, so evaluating it adds a constant"
	default:
		return fmt.Sprintf("the source fixes the argument count at %d and each argument has established Θ(1) cost", len(arguments))
	}
}

// calleeArgumentCost states what one call's argument list contributes to the cost of
// a call whose own work is a constant, worded from the classifications the call has
// already made and never from the arity or the callee's bound alone.
//
// The sum this call reads holds every argument as a supported constant bound, so each
// one costs a constant per invocation and the list adds a constant. Whether an argument
// is an established unconditional constant is a separate fact about that argument, and
// only a list whose arguments are all of them earns that claim. One that holds a
// supported constant the rules could not bound unconditionally states the cost and
// nothing more, and leaves the preconditions to the list the call itself states. The
// wording never names a premise the enclosing selection did or did not settle, so it
// holds before a directory settles one and after.
func calleeArgumentCost(arguments []ast.Expr, classifications []classification) string {
	for _, argument := range classifications {
		if !constantPerExecution(argument) {
			if len(arguments) == 1 {
				return "the argument " + describe(arguments[0]) + " is a supported Θ(1) operation, so evaluating " +
					"it adds a constant"
			}
			return fmt.Sprintf("the source fixes the argument count at %d and each argument is a supported Θ(1) "+
				"operation, so evaluating the list adds a constant", len(arguments))
		}
	}
	return leafArgumentCost(arguments)
}

// tableDeclarationClause states what the rule proved about the callee's own
// declaration, which is the whole of what the call rests on. The count is the
// source's own: the number of index expressions the declaration's body writes,
// which bounds how many table elements one invocation reads at most.
func tableDeclarationClause(reads int) string {
	return "that declaration is a constant-table read over one fixed-width scalar " +
		"argument: its body holds no loop and no call but the conversions the checker verified, and either one " +
		"return or a guard chain that stores only into its own parameter and its own result, so one invocation " +
		"reads at most " + tableReadCount(reads) +
		" and performs no other operation the ordinary rules do not already charge a constant to"
}

// tableReadCount words what one invocation reads at most, which the source's own
// body fixes: one element of one constant string, or that many elements spread
// across the constant string tables the body reads.
func tableReadCount(reads int) string {
	if reads == 1 {
		return "one element of a table the source fixes as a constant string"
	}
	return fmt.Sprintf("%d elements from constant string tables the source fixes", reads)
}

// tableCallReason states the cost one supported constant-table call carries.
func tableCallReason(name string, reads int) string {
	return "call of the constant-table read " + name + ", which reads at most " + tableReadCount(reads) +
		", so its own inclusive cost is Θ(1) per invocation"
}
