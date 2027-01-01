package analysis

import (
	"fmt"
	"go/ast"
	"go/types"
)

// Use the checker's method selection and the leaf index built before
// traversal. No recursive inspection of callees is needed.
func (a *analyzer) classifyMethodCall(call *ast.CallExpr) (classification, bool) {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return classification{}, false
	}
	method, held, leaf := a.selectedMethodLeaf(selector)
	if !held {
		return classification{}, false
	}
	name := methodName(method)
	if !leaf {
		return a.notAScalarLeafCallee(name), true
	}
	receiver := method.Signature().Recv()
	if !a.methodReceiver(selector.X, receiver.Type()) {
		return unknown(fmt.Sprintf("the receiver of %s must be a variable or direct field path "+
			"of the declared value type", name)), true
	}
	if refused, ok := a.leafCallForm(name, method.Signature().Params().Len(), call); ok {
		return refused, true
	}
	// The callee's own work is the constant this rule proved, so the arguments are
	// composed through the same sum every other constant callee reads: the receiver
	// clause and the leaf clause say what the declaration is, and the call costs the
	// invocation plus the straight-line sum of its arguments.
	return a.provedConstantCalleeCall(name, methodObject, call, a.classifyCallArguments(call),
		[]string{a.methodReceiverClause(selector.X), leafDeclarationClause},
		calleeCallReason(scalarLeafMethodKind, name), nil), true
}

// selectedMethodLeaf resolves one checker-selected method value to the declaration the
// leaf index holds for it, and reports whether that declaration is a scalar leaf.
//
// held says the index holds the declaration at all, which is what separates a callee
// the rules refuse by name from one they never read, and leaf says what it holds. A nil
// declaration answers for both false.
//
// This is the whole of the resolution the method-call rule and the wrapper rule share,
// so neither restates a gate the other owns: the checker's own selection has to be a
// method value, the receiver has to be a scalar value the rules charge as one input,
// and the slot index has to claim this very declaration for that receiver and name.
//
// The checker keeps a usable object for a method the source declares twice over,
// whichever copy it resolves the name to, so a recovered object alone does not show
// the name stands for one method. The slot index the wrapper and the fmt rules share
// refuses that pair, and the entry has to hold this very declaration, so a duplicate
// callee is no method either rule may read.
func (a *analyzer) selectedMethodLeaf(selector *ast.SelectorExpr) (method *types.Func, held, leaf bool) {
	selection := a.evidence.selections[selector]
	if selection == nil || selection.Kind() != types.MethodVal {
		return nil, false, false
	}
	callee, ok := selection.Obj().(*types.Func)
	if !ok {
		return nil, false, false
	}
	receiver := callee.Signature().Recv()
	if !a.scalarValueReceiver(receiver) {
		return nil, false, false
	}
	if entry, unique := a.indexedMethod(receiver, callee.Name()); !unique || entry.function != callee {
		return nil, false, false
	}
	isLeaf, declared := a.scalarLeaves[callee]
	return callee, declared, declared && isLeaf
}

// Require the declared value type and an unconditional receiver cost.
func (a *analyzer) methodReceiver(receiver ast.Expr, want types.Type) bool {
	if !a.evidence.resolved(receiver) || !a.scalarReceiverReference(receiver) {
		return false
	}
	if !types.Identical(a.evidence.typeOf(receiver), want) {
		return false
	}
	return constantPerExecution(a.classifyExpr(receiver))
}

// rootedVariable verifies each field and the variable at the root.
// Also exclude promotion and implicit dereferences at every step.
func (a *analyzer) scalarReceiverReference(expr ast.Expr) bool {
	if a.rootedVariable(expr) == nil {
		return false
	}
	for {
		selector, ok := ast.Unparen(expr).(*ast.SelectorExpr)
		if !ok {
			return true
		}
		selection := a.evidence.selections[selector]
		if selection == nil || len(selection.Index()) != 1 || selection.Indirect() {
			return false
		}
		expr = selector.X
	}
}

// Only a non-generic, named scalar value qualifies. The receiver is one input the
// call charges for like a parameter, so a name the checker rejected over it is
// refused the same way.
func (a *analyzer) scalarValueReceiver(receiver *types.Var) bool {
	if receiver == nil {
		return false
	}
	named, ok := receiver.Type().(*types.Named)
	if !ok {
		return false
	}
	if named.TypeParams() != nil && named.TypeParams().Len() > 0 {
		return false
	}
	if named.TypeArgs() != nil && named.TypeArgs().Len() > 0 {
		return false
	}
	return a.soundScalarType(named)
}

// Qualify the method name to distinguish methods on different types.
func methodName(method *types.Func) string {
	receiver := method.Signature().Recv()
	if receiver == nil {
		return method.Name()
	}
	if named, ok := receiver.Type().(*types.Named); ok {
		if typeName := named.Obj(); typeName != nil {
			return typeName.Name() + "." + method.Name()
		}
	}
	return method.Name()
}

// A method leaf needs a named receiver and the same parameter, result and body
// restrictions as a free function.
func (a *analyzer) methodLeaf(function *types.Func, declaration *ast.FuncDecl) bool {
	signature := function.Signature()
	if !scalarSignature(signature) || !a.scalarValueReceiver(signature.Recv()) {
		return false
	}
	if receiver := signature.Recv(); receiver.Name() == "" || receiver.Name() == "_" {
		return false
	}
	if !a.scalarParameters(signature.Params()) {
		return false
	}
	if a.declarationHasProblems(declaration) {
		return false
	}
	return a.leafBody(declaration)
}

// methodReceiverClause states the one fact a method call holds about itself beside
// the callee's own declaration: the expression the call reads is a plain reference to
// a fixed-width scalar value of exactly the declared receiver type, so reading it is
// the constant the ordinary rules already state for it.
func (a *analyzer) methodReceiverClause(receiver ast.Expr) string {
	return "the receiver " + describe(receiver) + " is a plain reference to a fixed-width scalar value of " +
		"exactly the declared receiver type"
}
