package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// For c.y.Add(1), go/types identifies the direct field c.y even when the
// unloaded import leaves its type and Add unresolved. Match the field
// definition and its import binding before assuming a signature.

// A blank name provides no callable binding. The method must do exactly one
// unit increment and nothing else.
func (a *analyzer) composeAtomicAdd(declaration *ast.FuncDecl) (classification, bool) {
	if declaration == nil || declaration.Body == nil || declaration.Name.Name == "_" ||
		!a.bindsAtomicImport || declaration.Type.TypeParams != nil || declaration.Recv == nil ||
		len(declaration.Recv.List) != 1 {
		return classification{}, false
	}
	if params := declaration.Type.Params; params != nil && len(params.List) != 0 {
		return classification{}, false
	}
	if results := declaration.Type.Results; results != nil && len(results.List) != 0 {
		return classification{}, false
	}
	receiver, structure, ok := a.atomicReceiver(declaration)
	if !ok {
		return classification{}, false
	}
	stmt, call, selector, ok := atomicAddBody(declaration.Body)
	if !ok {
		return classification{}, false
	}
	target, ok := selector.X.(*ast.SelectorExpr)
	if !ok || a.objectOf(target.X) != receiver {
		return classification{}, false
	}
	field, ok := a.directAtomicField(target, structure)
	if !ok {
		return classification{}, false
	}
	// atomic.Bool has no Add method, so the model excludes it.
	if field.result.Kind() == types.Bool {
		return classification{}, false
	}
	if a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	a.modeledOperation = true
	// Each target gets its own classification, so no evidence slice, assumption
	// slice or reason is shared between the declaration, the statement and the call.
	// The walk visits the statement and the call after the declaration, so both memos
	// are written here.
	a.expressions[call] = conditionalConstant(
		atomicAddCallEvidence(declaration.Name.Name, field),
		[]string{atomicAddAssumption},
		atomicAddCallReason(field))
	a.statements[stmt] = conditionalConstant(
		atomicAddStatementEvidence(field),
		[]string{atomicAddAssumption},
		atomicAddStatementReason)
	return conditionalConstant(
		atomicAddDeclarationEvidence(declaration.Name.Name, field),
		[]string{atomicAddAssumption},
		atomicAddDeclarationReason), true
}

// atomicAddBody requires the whole body to be one expression statement whose one
// call is an Add of the literal 1, and returns the nodes the report and the memos
// name.
func atomicAddBody(body *ast.BlockStmt) (*ast.ExprStmt, *ast.CallExpr, *ast.SelectorExpr, bool) {
	if body == nil || len(body.List) != 1 {
		return nil, nil, nil, false
	}
	stmt, ok := body.List[0].(*ast.ExprStmt)
	if !ok {
		return nil, nil, nil, false
	}
	call, ok := stmt.X.(*ast.CallExpr)
	if !ok || call.Ellipsis.IsValid() || len(call.Args) != 1 {
		return nil, nil, nil, false
	}
	// The one admitted delta is the literal 1: no computed argument and no other
	// value.
	delta, ok := call.Args[0].(*ast.BasicLit)
	if !ok || delta.Kind != token.INT || delta.Value != "1" {
		return nil, nil, nil, false
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "Add" {
		return nil, nil, nil, false
	}
	return stmt, call, selector, true
}

const atomicAddAssumption = "the import of sync/atomic was not loaded, so the model assumes the standard " +
	"one-argument Add signature of the field's atomic type, a valid receiver and fixed Θ(1) work per add, " +
	"and claims no latency and no synchronization guarantee"

func atomicAddDeclarationEvidence(caller string, field atomicLoadField) []string {
	return []string{
		"the declaration of " + caller + " is a non-generic method with one pointer receiver on a local struct " +
			"this file declares, no parameters and no results",
		"the receiver is a pointer to the local non-generic named struct, resolved by the checker to the method's " +
			"own signature receiver",
		"the entire body is this one statement incrementing the field's atomic type, on one direct named field " +
			"of that struct at the checker's own field index",
		"the field " + field.name + " is declared in this file as " + atomicPath + "." +
			field.atomic + " behind the qualifier this file imports as " + atomicPath,
		"the one argument is the literal 1, the unit increment the model admits",
	}
}

func atomicAddStatementEvidence(field atomicLoadField) []string {
	return []string{
		"the entire body is this one statement and performs no other work",
		"the call is the Add method of the receiver's direct named field " + field.name +
			", at the checker's own field index",
		"the receiver and the field are the checker's own objects, so no promoted, nested or foreign field is " +
			"incremented",
	}
}

func atomicAddCallEvidence(caller string, field atomicLoadField) []string {
	return []string{
		"the checker bound the qualifier of the field's declared type to the package this file imports as " +
			atomicPath,
		"the selection names " + field.name + " at the receiver's own field index, and its object is the field " +
			"definition this file declares as " + atomicPath + "." + field.atomic,
		"given a valid receiver, the atomic field is at a fixed offset and its Add method adds one fixed-size " +
			"scalar",
		"the call is Add with the literal argument 1 and no ellipsis, the one form the model admits",
		"the declaration of " + caller + " is one pointer receiver, no parameters and no results",
	}
}

const atomicAddDeclarationReason = "the method increments one direct atomic field of its receiver by one in a " +
	"single statement, so each invocation takes Θ(1) under the conditional atomic increment model"

const atomicAddStatementReason = "the statement performs the one fixed-size unit increment of the receiver's " +
	"own direct atomic field"

func atomicAddCallReason(field atomicLoadField) string {
	return "call of the modeled Add method of " + atomicPath + "." + field.atomic +
		" on one direct field of the receiver"
}
