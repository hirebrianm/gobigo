package analysis

import (
	"go/ast"

	"github.com/hirebrianm/gobigo/internal/syntax"
)

// nilErrorReturnProof establishes the local cost of one bare `return nil` handed
// to the single unnamed predeclared error result of the innermost enclosing
// function, method or closure: Θ(1) per execution, in any branch. Storing the
// predeclared nil in an interface writes one nil interface value, a fixed number of
// fixed-size words. The proof claims nothing about how often the statement is
// reached, the cost of the enclosing declaration, the storage the result may later
// name, any deferred work, allocation, or the enclosing proof; it only ever lands
// on a return no rule has already classified.
func (a *analyzer) nilErrorReturnProof(node *syntax.Node, stmt ast.Stmt) (classification, bool) {
	closing, ok := stmt.(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return classification{}, false
	}
	// One direct identifier only: a parenthesized or converted nil is not this
	// shape, whatever the checker makes of it.
	returning, ok := closing.Results[0].(*ast.Ident)
	if !ok || a.unsound(node) || !a.isNilLiteral(returning) || !a.predeclaredErrorResult(stmt) {
		return classification{}, false
	}
	return conditionalConstant([]string{
		"the checker resolved the returned identifier to the predeclared nil",
		"the innermost enclosing function declares one unnamed result whose type the checker " +
			"resolved to the predeclared error interface",
		"storing nil in an interface writes one nil interface value, a fixed number of fixed-size " +
			"words",
	}, []string{nilShadowAssumption}, "return of the predeclared nil into a predeclared error result"), true
}

// predeclaredErrorResult checks the results of the innermost function that
// lexically holds a statement: exactly one unnamed field, spelled `error` and
// bound by the checker to the predeclared error type name itself. A defined error
// type is a different type. An alias of `error` keeps that type's identity but
// carries the alias's own type name object, so it is not the predeclared name. A
// shadowed `error` and a name this file cannot resolve denote something else, and
// an unresolved name denotes nothing at all.
func (a *analyzer) predeclaredErrorResult(stmt ast.Stmt) bool {
	fields, ok := a.enclosingResults(stmt)
	if !ok || fields == nil || len(fields.List) != 1 {
		return false
	}
	field := fields.List[0]
	return len(field.Names) == 0 && a.isPredeclaredError(field.Type)
}
