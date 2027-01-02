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

// guardedAdmission is what the constant callee route settled about one declaration the
// wrapper chain considers: whether the route admits it, the evidence the active
// directory's settlement appended to its bound, and the two facts its own body warrants
// beside that bound. A cost alone states neither of those two facts and no effect at all:
// the route grants no absence of mutation and no effect either way, so a caller that needs
// one reads the callee's own proof.
//
// The record holds no classification. An admitted bound is an unconditional Θ(1) with
// real evidence and no assumption — the whole of what constantPerExecution accepts — so
// there is nothing for a caller to carry off a copy of it, and the ordinary
// whole-declaration record stays the one that answers every question about the bound.
type guardedAdmission struct {
	admitted bool
	// settled is the evidence the active directory's settlement appended to the
	// callee's own bound, which a call of it states beside this route's clause.
	settled []string
	// completes reports whether the shared completion premise holds over the whole
	// body. The premise is conservative — a division or remainder by anything but
	// a strictly positive constant divisor, a shift by anything but a nonnegative
	// constant count, an index, a dereference and an indirect selection each
	// refuse it — so a table read and an indexed callee never earn it, and a body
	// earns it only when nothing else in it refuses the premise.
	completes bool
	// keepsStoresLocal reports whether every direct store lands in storage the
	// declaration owns, which is the question the wrapper gate asks of its own
	// stores. A body that writes elsewhere may still run to its end, so this is a
	// fact beside the premise and not part of it.
	keepsStoresLocal bool
}

// guardedCallee settles the route's admission of one callee, once per declaration, on
// the wrapper chain's own candidate — which is keyed by the checker's object and shared
// by every file of a selection, so a direct call and one range body read one admission
// instead of walking that declaration's body again. The zero record is a refusal, which
// keeps the refusal the scalar-leaf rule states.
//
// The gates run in the order that keeps the route acyclic: the shared semantic premise,
// then the guarded shape, the parameter contract and the callee's own dependencies, and
// only then the whole-declaration bound. Reading the dependencies before the bound is
// what makes it acyclic, because an admitted body reaches no declaration this route
// considers again, so no proof is ever entered while another is running.
func (a *analyzer) guardedCallee(callee *types.Func) guardedAdmission {
	candidate, considered := a.wrappers.candidates[callee]
	if !considered {
		return guardedAdmission{}
	}
	if candidate.guarded != nil {
		return *candidate.guarded
	}
	admission := candidate.owner.guardedAdmissionFor(callee, candidate.declaration)
	candidate.guarded = &admission
	a.wrappers.candidates[callee] = candidate
	return admission
}

// guardedAdmissionFor runs the route's gates over one candidate declaration, which is
// the analyzer of the file that declares it, and reports what that declaration admits.
func (a *analyzer) guardedAdmissionFor(callee *types.Func, declaration *ast.FuncDecl) guardedAdmission {
	if _, valid := a.semanticValidity(declaration); !valid {
		return guardedAdmission{}
	}
	if !guardedDeclaration(declaration) || !a.constantCalleeParameters(callee) ||
		!a.constantCalleeDependencies(declaration.Body) {
		return guardedAdmission{}
	}
	class := a.declarationClass(declaration)
	var settled []string
	if a.settled != nil {
		before := len(class.bound.Evidence)
		settleActiveSetAssumption(&class.bound, a.settled)
		settled = class.bound.Evidence[before:]
	}
	if !class.supported() || !constantPerExecution(class) {
		return guardedAdmission{}
	}
	return guardedAdmission{
		admitted: true, settled: settled,
		completes:        a.completes(declaration.Body),
		keepsStoresLocal: a.constantCalleeStoresLocal(declaration.Body),
	}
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
// The route admits an unconditional Θ(1) with no assumption, so the call carries none
// of the callee's own and only the ones its arguments state, and the evidence the
// settlement appended rides onto the call beside this route's clause.
//
// The call states a cost only. Nothing here states a completion, an absence of
// mutation or an effect, and the callee's own bound states none either.
func (a *analyzer) constantCalleeCall(name string, callee *types.Func, call *ast.CallExpr,
	settled []string,
) classification {
	arguments, refused, ok := a.handedCallForm(name, callee, call)
	if !ok {
		return refused
	}
	return a.provedConstantCalleeCall(name, functionObject, call, arguments,
		append([]string{constantCalleeClause}, settled...), calleeCallReason(constantCalleeKind, name), nil)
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
	admission := a.guardedCallee(callee)
	return admission.admitted && (!admission.completes || !admission.keepsStoresLocal)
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
