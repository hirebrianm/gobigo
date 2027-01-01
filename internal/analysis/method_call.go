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
	selection := a.evidence.selections[selector]
	if selection == nil || selection.Kind() != types.MethodVal {
		return classification{}, false
	}
	method, ok := selection.Obj().(*types.Func)
	if !ok {
		return classification{}, false
	}
	receiver := method.Signature().Recv()
	if !a.scalarValueReceiver(receiver) {
		return classification{}, false
	}
	// The checker keeps a usable object for a method the source declares twice
	// over, whichever copy it resolves the name to, so a recovered object alone
	// does not show the name stands for one method. The slot index the wrapper and
	// the fmt rules share refuses that pair, and the entry has to hold this very
	// declaration, so a duplicate callee keeps the generic unknown here too.
	if entry, unique := a.indexedMethod(receiver, method.Name()); !unique || entry.function != method {
		return classification{}, false
	}
	leaf, declared := a.scalarLeaves[method]
	if !declared {
		return classification{}, false
	}
	name := methodName(method)
	if !leaf {
		return a.notAScalarLeafCallee(name), true
	}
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
