package analysis

import (
	"go/ast"
	"go/types"

	"github.com/hirebrianm/gobigo/internal/syntax"
)

// variableReturnProof establishes the local cost of one `return IDENT`, where the
// identifier names one existing variable and the innermost enclosing function,
// method or closure declares one unnamed result of that variable's own type: Θ(1)
// per execution, in any branch. Handing a variable to a result of the identical
// type copies one fixed-size value of that type — one descriptor, one pointer or
// one interface value — and the return performs nothing else.
//
// The proof reads the variable itself and no more. The copy takes the variable's own
// fixed-size descriptor, pointer or interface value: it scans none of the contents a
// descriptor refers to, re-evaluates no initializer, and claims nothing about the
// dynamic value inside an interface. It says nothing about how often the statement is
// reached, the cost of the enclosing declaration, any deferred work, storage or
// allocation, and it only ever lands on a return no rule has already classified.
func (a *analyzer) variableReturnProof(node *syntax.Node, stmt ast.Stmt) (classification, bool) {
	closing, ok := stmt.(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 || a.unsound(node) {
		return classification{}, false
	}
	// One plain identifier only, and never `nil`: a nil return has its own rule,
	// and a declaration binding that name is that rule's business, not this one's.
	returning, ok := closing.Results[0].(*ast.Ident)
	if !ok || returning.Name == "nil" || !a.evidence.resolved(returning) {
		return classification{}, false
	}
	// The checker's own object decides what the identifier names, so a field, a
	// method, a constant and a type parameter are none of them one: each denotes
	// another kind of object, and an unresolved name denotes nothing at all.
	variable := a.objectOf(returning)
	if variable == nil || variable.IsField() {
		return classification{}, false
	}
	// The proof reads the variable itself, so the broken-variable index decides it
	// exactly as every read does.
	if a.evidence.brokenVariables[variable] {
		return classification{}, false
	}
	fields, ok := a.enclosingResults(stmt)
	if !ok || fields == nil || len(fields.List) != 1 {
		return classification{}, false
	}
	field := fields.List[0]
	declared := a.evidence.typeOf(field.Type)
	// One unnamed result of a supported descriptor shape. A scalar result already
	// has the general return rule, and a named result, several results and a type
	// this file cannot resolve give the proof no type to check.
	if len(field.Names) != 0 || declared == nil || !validDescriptorType(declared) {
		return classification{}, false
	}
	returned := a.evidence.typeOf(returning)
	// Identity is what keeps the copy a copy. A conversion, a boxing into another
	// interface, a widening and a channel direction change all produce a value of
	// a different type, and unaliasing both sides lets a transparent alias of the
	// same sound type through as the type it names.
	if !types.Identical(types.Unalias(returned), types.Unalias(declared)) {
		return classification{}, false
	}
	// A redeclared name still leaves the checker a usable type, so both sides owe
	// the walk that refuses any type reading a name a diagnostic reached, aliases
	// and type arguments included.
	walk := &descriptorWalk{seen: map[types.Type]struct{}{}, broken: a.evidence.brokenTypeNames}
	if !walk.valid(declared) || !walk.valid(returned) {
		return classification{}, false
	}
	return constant([]string{
		"the statement is one return of one plain identifier naming an existing variable the checker resolved",
		"the innermost enclosing function declares one unnamed result of the identical type, so the return " +
			"copies the variable with no conversion, boxing or widening",
		"copying one fixed-size descriptor, pointer or interface value reads the variable itself and " +
			"scans none of the data it refers to",
	}, "return of an existing variable copies one fixed-size value, so the statement takes Θ(1) per execution"), true
}
