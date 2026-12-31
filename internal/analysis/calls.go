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
// Each argument must have an independently established constant cost, and a
// transform or table call additionally refuses actuals that rest on a name the
// checker rejected. A callee the index holds is a scalar leaf, or, when its whole
// declaration is proved, an unsigned word transform or a constant-table read;
// every other callee in the index gets an explicit reason.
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
	if refused, ok := a.leafCallRefusals(name, callee.Signature().Params().Len(), call); ok {
		return refused, true
	}
	if leaf {
		return constant(a.callEvidence(name, leafDeclarationClause, call.Args), leafCallReason(name)), true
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

// leafCallRefusals states the refusals every scalar-leaf call shares, whether the
// callee is a free function or a method: the malformed forms, the arguments that
// are not resolved fixed-width scalars, a subtree the checker reported a problem
// for, and arguments without an established constant cost. It reports the first
// refusal in the order the rules check them, and reports false, doing no further
// work, for a call it does not refuse.
func (a *analyzer) leafCallRefusals(name string, params int, call *ast.CallExpr) (classification, bool) {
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
	for i, argument := range call.Args {
		child := a.classifyExpr(argument)
		if !constantPerExecution(child) {
			if len(call.Args) == 1 {
				return unsupported(fmt.Sprintf("the call to %s cannot be classified because its argument must have "+
					"established constant time", name), leafArgumentCause(child)), true
			}
			return unsupported(fmt.Sprintf("the call to %s cannot be classified because argument %d must have "+
				"established constant time", name, i+1), leafArgumentCause(child)), true
		}
	}
	return classification{}, false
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
	resolved := "a function object the package declares as "
	if !a.packageMode {
		resolved = "the function object this file declares as "
	}
	return []string{
		"the checker resolved the callee to " + resolved + name,
		clause,
		leafArgumentCost(arguments),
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
