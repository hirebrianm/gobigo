package analysis

import (
	"fmt"
	"go/ast"
	"go/token"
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
	if !scalarValueReceiver(receiver) {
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
	if refused, ok := a.leafCallRefusals(name, method.Signature().Params().Len(), call); ok {
		return refused, true
	}
	return constant(a.methodCallEvidence(selector.X, name, call.Args), methodCallReason(name)), true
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

// Only a non-generic, named scalar value qualifies.
func scalarValueReceiver(receiver *types.Var) bool {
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
	return isFixedWidthScalar(named)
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

// A method leaf needs a named receiver and the same parameter and result
// restrictions as a free function.
func (a *analyzer) methodLeaf(function *types.Func, declaration *ast.FuncDecl) bool {
	signature := function.Signature()
	if !scalarSignature(signature) || !scalarValueReceiver(signature.Recv()) {
		return false
	}
	if receiver := signature.Recv(); receiver.Name() == "" || receiver.Name() == "_" {
		return false
	}
	if !scalarParameters(signature.Params()) {
		return false
	}
	if a.declarationHasProblems(declaration) {
		return false
	}
	return a.methodLeafBody(declaration)
}

// methodLeafBody checks the one-return body of a method leaf. The operand walk
// runs before the classification, so no call is followed, including a cycle.
func (a *analyzer) methodLeafBody(declaration *ast.FuncDecl) bool {
	body := declaration.Body
	if len(body.List) != 1 {
		return false
	}
	closing, ok := body.List[0].(*ast.ReturnStmt)
	if !ok {
		return false
	}
	state := &traversal{declaration: declaration}
	for _, result := range closing.Results {
		if !a.methodOperandIsScalar(result, state) {
			return false
		}
	}
	return constantPerExecution(a.classifyStatement(closing))
}

// Check both sides of a short-circuit operation even when one may be
// skipped. Keep this extension local to method leaves.
func (a *analyzer) methodOperandIsScalar(expr ast.Expr, state *traversal) bool {
	switch node := ast.Unparen(expr).(type) {
	case *ast.BinaryExpr:
		if node.Op == token.LAND || node.Op == token.LOR {
			return a.methodOperandIsScalar(node.X, state) && a.methodOperandIsScalar(node.Y, state)
		}
	case *ast.UnaryExpr:
		if node.Op == token.NOT {
			return a.methodOperandIsScalar(node.X, state)
		}
	}
	return a.operandIsScalar(expr, state)
}

// methodCallEvidence identifies the method the checker resolved, the receiver the
// call reads, the leaf declaration and what the arguments contribute.
func (a *analyzer) methodCallEvidence(receiver ast.Expr, name string, arguments []ast.Expr) []string {
	resolved := "a method object the package declares as "
	if !a.packageMode {
		resolved = "the method object this file declares as "
	}
	return []string{
		"the checker resolved the callee to " + resolved + name,
		"the receiver " + describe(receiver) + " is a plain reference to a fixed-width scalar value of " +
			"exactly the declared receiver type",
		leafDeclarationClause,
		leafArgumentCost(arguments),
	}
}

// methodCallReason states the cost one supported scalar-leaf method call carries
// and what it rests on.
func methodCallReason(name string) string {
	return "call of the scalar leaf method " + name + ", whose own inclusive cost is Θ(1) per invocation"
}
