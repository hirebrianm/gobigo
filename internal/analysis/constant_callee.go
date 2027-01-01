package analysis

import (
	"go/ast"
	"go/types"
)

// An established constant callee is a guarded free declaration over named
// fixed-width scalar or string parameters whose whole-declaration bound the ordinary
// rules already proved as an unconditional Θ(1) with real evidence, and whose body
// holds no call but one the ordinary rules already cost: a scalar leaf, a
// constant-table read, the predeclared len or cap, or a fixed-width scalar conversion.
// A direct call of one composes the evaluation of its arguments with the bound the
// declaration already states.
//
// The route speaks for the callers of these declarations only, and it reads exactly one
// hop: the callee's own bound, never a proof of a call the callee holds. The dependency
// gate is what keeps it to that one hop and keeps it terminating — nothing below an
// admitted callee can reach another declaration this route considers — so no chain, no
// candidate index and no second registration pass exists beside the wrapper chain's own
// candidate map, whose declaring analyzer this route reuses.
//
// A call of anything else keeps the refusal the scalar-leaf rule states.

// constantCalleeFacts are what one admitted callee's own body warrants beside its cost.
// Nothing here states an effect: the route grants no absence of mutation and no effect
// either way, so a caller that needs one reads the callee's own proof.
type constantCalleeFacts struct {
	// completes reports whether the shared completion premise holds over the whole
	// body. The premise is conservative — a division, a shift, an index, a
	// dereference and an indirect selection each refuse it — so a table read and
	// an indexed callee never earn it.
	completes bool
	// keepsStoresLocal reports whether every direct store lands in storage the
	// declaration owns, which is the question the wrapper gate asks of its own
	// stores. A body that writes elsewhere may still run to its end, so this is a
	// fact beside the premise and not part of it.
	keepsStoresLocal bool
}

// constantCallee reports the bound one callee's own declaration states, the evidence
// the active directory's settlement appended to that bound, the facts that body
// warrants and whether the route admits the callee at all. The last result is false
// for a callee the route does not admit, which keeps the refusal the scalar-leaf rule
// states.
//
// The gates run in the order that keeps the route to one hop: the shared semantic
// premise, then the guarded shape, the parameter contract and the callee's own
// dependencies, and only then the whole-declaration bound. Reading the dependencies
// before the bound is what makes the route acyclic, because an admitted body reaches no
// declaration this route considers again, so no proof is ever entered while another is
// running and no second candidate index is needed to say so.
//
// The bound gate reads a copy, so where the active directory settles shadow assumptions
// the memoized verdict keeps the certainty and the assumptions it was memoized with for
// every other reader and only the settled copy answers here. The evidence that
// settlement appended is reported beside it, because the call states it with this
// route's own clause. The rest of the classification stays as the record states it,
// bound aside.
func (a *analyzer) constantCallee(callee *types.Func) (classification, []string, constantCalleeFacts, bool) {
	candidate, considered := a.wrappers.candidates[callee]
	if !considered {
		return classification{}, nil, constantCalleeFacts{}, false
	}
	owner, declaration := candidate.owner, candidate.declaration
	if _, valid := owner.semanticValidity(declaration); !valid {
		return classification{}, nil, constantCalleeFacts{}, false
	}
	if !guardedDeclaration(declaration) || !owner.constantCalleeParameters(callee) ||
		!owner.constantCalleeDependencies(declaration.Body) {
		return classification{}, nil, constantCalleeFacts{}, false
	}
	class := owner.declarationClass(declaration)
	var settled []string
	if owner.settled != nil {
		before := len(class.bound.Evidence)
		settleActiveSetAssumption(&class.bound, owner.settled)
		settled = class.bound.Evidence[before:]
	}
	if !class.supported() || !constantPerExecution(class) {
		return classification{}, nil, constantCalleeFacts{}, false
	}
	return class, settled, constantCalleeFacts{
		completes:        owner.completes(declaration.Body),
		keepsStoresLocal: owner.constantCalleeStoresLocal(declaration.Body),
	}, true
}

// constantCalleeParameters reports whether every parameter of one callee is a type the
// route may charge an argument of: a sound fixed-width scalar or a sound underlying
// string, each by the same two halves soundScalarType states.
//
// The wrapper signature gate admits wider shapes, because a wrapper a caller may
// compose includes one over a slice the rules read a length from. This route has no
// such size to tie an argument to, so an argument of any other type would be charged a
// cost the callee's own proof says nothing about.
func (owner *analyzer) constantCalleeParameters(callee *types.Func) bool {
	parameters := callee.Signature().Params()
	for index := 0; index < parameters.Len(); index++ {
		typ := parameters.At(index).Type()
		if underlyingOf(typ) != types.Typ[types.String] && !isFixedWidthScalar(typ) {
			return false
		}
		if owner.typeRestsOnBrokenName(typ) {
			return false
		}
	}
	return true
}

// guardedDeclaration reports whether one declaration opens with a guard, which is the
// shape the guard rule proves a bound for. The read is the one the guard rule itself
// makes, so a leading short declaration is admitted and nothing else decides.
//
// The wrapper route reads the opposite shape — a body with no branch at all — so no
// declaration is a candidate for both and the order the classification asks them in
// decides no verdict.
func guardedDeclaration(declaration *ast.FuncDecl) bool {
	if declaration.Body == nil {
		return false
	}
	_, first := guardStart(declaration.Body.List)
	return first != nil
}

// constantCalleeDependencies reports whether one callee body holds no call this route
// does not already have a proof for. A method call, a call through a function value, a
// variadic expansion and every other callee — a wrapper, a transform, a general user
// call and a recursive one included — refuse, which is what keeps the route to one hop.
func (a *analyzer) constantCalleeDependencies(body *ast.BlockStmt) bool {
	if body == nil {
		return false
	}
	admissible := true
	ast.Inspect(body, func(node ast.Node) bool {
		if !admissible {
			return false
		}
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		admissible = a.constantCalleeDependency(call)
		return admissible
	})
	return admissible
}

// constantCalleeDependency reports whether one call inside an admitted callee body is
// one the ordinary rules already cost without entering a declaration of their own: the
// fixed-width scalar conversion the table rule already reads, a scalar leaf the index
// holds, a constant-table read the table chain proved, or the predeclared len or cap.
//
// The callee is the checker's own object, so a shadowing name, a function value, a
// method and a callback are refused rather than reasoned about.
func (a *analyzer) constantCalleeDependency(call *ast.CallExpr) bool {
	if call.Ellipsis.IsValid() {
		return false
	}
	if a.scalarConversion(call) {
		return true
	}
	ident, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok {
		return false
	}
	callee, ok := a.evidence.object(ident).(*types.Func)
	if !ok {
		return (ident.Name == "len" || ident.Name == "cap") && a.evidence.isBuiltin(ident)
	}
	if leaf, declared := a.scalarLeaves[callee]; declared && leaf {
		return true
	}
	return a.tables.proved(callee).ok
}

// constantCalleeStoresLocal reports whether every direct store in one body lands in
// storage the declaration owns, increment statements included, which is the same
// question the wrapper gate asks of its own stores.
func (a *analyzer) constantCalleeStoresLocal(body *ast.BlockStmt) bool {
	owned := true
	ast.Inspect(body, func(node ast.Node) bool {
		if !owned {
			return false
		}
		switch store := node.(type) {
		case *ast.AssignStmt:
			for _, target := range store.Lhs {
				owned = owned && a.wrapperStoresIntoOwnStorage(target)
			}
		case *ast.IncDecStmt:
			owned = a.wrapperStoresIntoOwnStorage(store.X)
		}
		return owned
	})
	return owned
}

// constantCalleeCall states the cost of one call of an established constant callee.
//
// The invocation refusals and the argument costs come from the one shared pass the
// constant wrapper reads, because the callee's signature admits string parameters beside
// scalars. The arguments then enter the one shared combination: a constant argument list
// keeps the constant call, and an argument that grows with an input size makes the whole
// call grow with that same size, over an operation the completion premise holds to run
// to completion.
//
// The route admits an established bound only, so the call reads the assumptions the
// settled record states and never the ones the memoized verdict carries, and the
// evidence the settlement appended rides onto the call beside this route's clause.
//
// The call states a cost only. Nothing here states a completion, an absence of
// mutation or an effect, and the callee's own bound states none either.
func (a *analyzer) constantCalleeCall(name string, callee *types.Func, call *ast.CallExpr,
	bound classification, settled []string,
) classification {
	arguments, refused, ok := a.handedCallForm(name, callee, call)
	if !ok {
		return refused
	}
	return a.provedConstantCalleeCall(name, functionObject, call, arguments,
		append([]string{constantCalleeClause}, settled...), calleeCallReason(constantCalleeKind, name),
		bound.bound.Assumptions)
}

// constantCalleeCallHalts reports whether one call is of an admitted callee whose own
// body the completion premise refuses or that stores outside the storage the
// declaration owns. Either fact refuses a growing claim, and neither is read off the
// cost: the trap the caller's own syntax cannot show is inside the callee.
func (a *analyzer) constantCalleeCallHalts(call *ast.CallExpr) bool {
	ident, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok {
		return false
	}
	callee, ok := a.evidence.object(ident).(*types.Func)
	if !ok {
		return false
	}
	_, _, facts, admitted := a.constantCallee(callee)
	return admitted && (!facts.completes || !facts.keepsStoresLocal)
}

// constantCalleeClause states what the route proved about the callee's own
// declaration, which is the whole of what a call of it rests on. It states a cost
// only: no clause here promises a completion, an absence of mutation or an effect.
const constantCalleeClause = "that declaration is a guarded free function whose whole-declaration " +
	"bound the ordinary rules already established as an unconditional Θ(1) with real evidence, over " +
	"named fixed-width scalar or string parameters and one unnamed fixed-width scalar result, and " +
	"whose body holds no call but one the ordinary rules already cost, so this call reads that bound, " +
	"charges each argument once and adds the invocation and the fixed-width result the call reads " +
	"back, and states no completion, no absence of mutation and no effect"

// constantCalleeKind names the callee in the reason of one supported call of it.
const constantCalleeKind = "established constant callee"
