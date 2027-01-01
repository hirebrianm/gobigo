package analysis

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
)

// indexScalarLeaves records eligibility by checker object before the
// ordinary traversal so file order cannot affect resolution. Free functions are
// checked by the leaf rule and methods by the value-receiver method leaf rule.
// The body check excludes calls before any expression classification. A free
// function the signature gate admits is recorded on the transform chain and on
// the table chain on the same pass, so every file of a selection registers its
// candidates before any proof runs and a chain crosses a file boundary in either
// direction. Neither chain proves anything here: the signature gate is the only
// test that runs on this pass, and both proofs wait for the first call that needs
// one, by which time the broken-name index has closed over the whole selection.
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
// declaration is proved, an unsigned word transform or a constant-table read;
// every other callee in the index gets an explicit reason.
//
// The leaf rule is the one that composes. A leaf performs no work of its own
// beyond the invocation, so its call costs the shared straight-line sum of its
// arguments and one argument whose cost grows with an input size makes the whole
// call grow with that size. The transform and table rules keep requiring a tight
// constant from every argument: their own proofs are about the callee's declaration
// and say nothing about an argument's cost.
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
	if refused, ok := leafArgumentRefusal(name, arguments); ok {
		return refused, true
	}
	if refused, ok := a.wordActualRefusal(name, call.Args); ok {
		return refused, true
	}
	if transform {
		return constant(a.callEvidence(name, wordDeclarationClause, call.Args), wordCallReason(name)), true
	}
	// A constant-table read keeps the assumptions its own bound carries, so the
	// call states them and only an intact active directory can discharge them.
	evidence := a.callEvidence(name, tableDeclarationClause(table.reads), call.Args)
	if len(table.bound.assumptions) == 0 {
		return constant(evidence, tableCallReason(name, table.reads)), true
	}
	return conditionalConstant(evidence, table.bound.assumptions, tableCallReason(name, table.reads)), true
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
// What an argument costs is not settled here, because the leaf rule composes its
// arguments' costs while the transform and table rules refuse anything but a tight
// constant. Both read leafArgumentRefusal for that.
func (a *analyzer) leafCallForm(name string, params int, call *ast.CallExpr) (classification, bool) {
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
	for i, argument := range call.Args {
		if !a.resolvedScalar(argument) {
			if len(call.Args) == 1 {
				return unknown(fmt.Sprintf("the argument of the call to %s is not a resolved fixed-width scalar", name)), true
			}
			return unknown(fmt.Sprintf("argument %d of the call to %s is not a resolved fixed-width scalar", i+1, name)), true
		}
	}
	if discovered := a.nodes[call]; discovered != nil && a.unsound(discovered) {
		return unknown("the call is inside a subtree the type checker reported a problem for, so its cost " +
			"is not classified"), true
	}
	return classification{}, false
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

// leafArgumentRefusal states the refusal of a call whose arguments the rules
// cannot bound as established unconditional constant-time work, which is what the
// transform and table rules require of every argument. It names the first argument
// that is not, and reports false for a call whose arguments all are.
func leafArgumentRefusal(name string, arguments []classification) (classification, bool) {
	position, found := firstUncertainArgument(arguments)
	if !found {
		return classification{}, false
	}
	return unsupported(leafCallFraming(name, arguments, position), leafArgumentCause(arguments[position])), true
}

// firstUncertainArgument returns the position of the first argument the rules cannot
// bound as an established unconditional constant, and whether the list holds one.
func firstUncertainArgument(arguments []classification) (int, bool) {
	for position, argument := range arguments {
		if !constantPerExecution(argument) {
			return position, true
		}
	}
	return 0, false
}

// leafCallFraming words the refusal of one call the rules cannot take as it stands,
// naming the argument at position, or its one argument when the list holds one.
func leafCallFraming(name string, arguments []classification, position int) string {
	if len(arguments) == 1 {
		return "the call to " + name + " cannot be classified because its argument must have established " +
			"constant time"
	}
	return fmt.Sprintf("the call to %s cannot be classified because argument %d must have established constant time",
		name, position+1)
}

// scalarLeafCall states the cost of one call of a scalar leaf. The leaf holds no
// work of its own beyond the invocation, so the call is the invocation plus the
// cost of evaluating its arguments, and the shared straight-line sum states that:
// a constant argument list keeps the constant call it always had, and one argument
// that grows with an input size makes the whole call grow with that same size.
//
// The invocation is charged once, here, where the call is. Nothing below it is
// re-costed and nothing above it inherits it early: a later read of the result is
// the constant read of a local it is.
func (a *analyzer) scalarLeafCall(name string, call *ast.CallExpr, arguments []classification) classification {
	sum, cause, ok := a.combineStraightLine(call, arguments)
	if !ok {
		// The combination names why the arguments do not add up, and two input sizes or
		// work that may not finish is the operation's refusal and not one argument's.
		// Every refused combination holds an argument the rules cannot bound as a
		// constant, so the framing always has a position to name.
		position, _ := firstUncertainArgument(arguments)
		return unsupported(leafCallFraming(name, arguments, position), cause)
	}
	if sum.dimension.Name == "" {
		// Nothing grows, so the call keeps the tight constant every argument of a
		// transform or table call has to carry: a conditional operand is a
		// precondition the file could not settle, and an unsupported one names no
		// cost at all. Neither becomes a constant here.
		if refused, ok := leafArgumentRefusal(name, arguments); ok {
			return refused
		}
		return constant(a.callEvidence(name, leafDeclarationClause, call.Args), leafCallReason(name))
	}
	evidence := a.resolvedCallee(name, leafDeclarationClause,
		"the call evaluates every argument exactly once and then performs the leaf's own constant work, so "+
			"the arguments carry the growth and the invocation adds a constant to it")
	evidence = append(evidence, straightPartsClause(sum.dimension))
	reason := grownLeafCallReason(name, sum.dimension)
	if len(sum.assumptions) > 0 {
		return conditionalLinear(evidence, sum.assumptions, sum.dimension, reason)
	}
	return linear(evidence, sum.dimension, reason)
}

// grownLeafCallReason states the cost of one leaf call whose argument grows, in
// the size that argument's own bound states.
func grownLeafCallReason(name string, dimension Dimension) string {
	return "call of the scalar leaf " + name + ", whose own inclusive cost is Θ(1) per invocation, so the " +
		"whole call costs Θ(" + linearExpression(dimension.Symbol) + ") where " + dimension.Definition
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

// leafArgumentCause names why one argument cannot carry the call. An argument the
// rules support but cannot bound as an established unconditional constant, a
// conditional read for instance, names no failed part, so the fallback says what the
// argument has to be instead.
func leafArgumentCause(child classification) string {
	var failed causeSet
	failed.add(child)
	if cause := failed.text(); cause != "" {
		return cause
	}
	return "the argument is not an established unconditional constant-time operation"
}

// callEvidence identifies the resolved callee, the declaration clause the rule holds
// the callee to, and what the argument list contributes. Free-leaf and transform
// calls share it; only the clause differs.
func (a *analyzer) callEvidence(name, clause string, arguments []ast.Expr) []string {
	return a.resolvedCallee(name, clause, leafArgumentCost(arguments))
}

// resolvedCallee assembles the evidence of one call from the resolution of its
// callee, the declaration clause the rule holds that callee to, and whatever the
// call's own argument list contributes. Every call rule reads it, so a rule that
// words its arguments differently — one whose argument may grow — still states the
// same two facts about the callee.
func (a *analyzer) resolvedCallee(name, clause, arguments string) []string {
	resolved := "a function object the package declares as "
	if !a.packageMode {
		resolved = "the function object this file declares as "
	}
	return []string{
		"the checker resolved the callee to " + resolved + name,
		clause,
		arguments,
	}
}

// leafDeclarationClause states the body restriction one scalar-leaf declaration
// is held to. Free leaves and method leaves share it: neither body holds a call,
// index, dereference, division, shift or external read.
const leafDeclarationClause = "that declaration is a scalar leaf with one return and no call, index, " +
	"dereference, division, shift or external read"

// leafArgumentCost states what one call's argument list contributes to the call's
// cost. Free-leaf and method-leaf calls share it.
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

// leafCallReason states the cost one supported scalar-leaf call carries and what it
// rests on.
func leafCallReason(name string) string {
	return "call of the scalar leaf " + name + ", whose own inclusive cost is Θ(1) per invocation"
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
