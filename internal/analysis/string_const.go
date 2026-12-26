package analysis

import (
	"go/ast"
	gobconstant "go/constant"
	"go/types"

	"github.com/hirebrianm/gobigo/internal/syntax"
)

// composeStringConst proves Θ(1) for a declaration whose whole body is one return of a compile-time string.
// A method qualifies when its single receiver passes at fixed cost.
func (a *analyzer) composeStringConst(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil || len(declaration.Body.List) != 1 {
		return classification{}, false
	}
	closing, ok := declaration.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return classification{}, false
	}
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok {
		return classification{}, false
	}
	signature := function.Signature()
	if signature.Variadic() || signature.TypeParams().Len() != 0 ||
		signature.Params().Len() != 0 || signature.Results().Len() != 1 {
		return classification{}, false
	}
	method := signature.Recv() != nil
	if method && !a.fixedCostReceiver(declaration, function) {
		return classification{}, false
	}
	results := declaration.Type.Results
	if results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 ||
		!a.isPredeclared(results.List[0].Type, types.Typ[types.String]) {
		return classification{}, false
	}
	if a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	returned := closing.Results[0]
	if value := a.evidence.types[returned].Value; value == nil || value.Kind() != gobconstant.String {
		return classification{}, false
	}
	// In isolation, min("a", "b") looks constant even if another file
	// declares an ordinary min function. Exclude all call syntax.
	for node := range ast.Preorder(returned) {
		switch node.(type) {
		case *ast.CallExpr, *ast.FuncLit:
			return classification{}, false
		}
	}
	outcome := "one compile-time string constant"
	if isStringLiteralReturn(closing) {
		outcome = "one string literal"
	}
	subject := "function"
	evidence := []string{
		"the only statement returns a string with a compile-time value",
		"the expression contains no calls or conversions",
	}
	if method {
		subject = "method"
		evidence = append(evidence, receiverCopyEvidence(signature.Recv().Type()))
	}
	return constant(evidence, "the "+subject+" returns "+outcome+" with no other work, so each invocation takes Θ(1)"), true
}

// literalStringReturnProof establishes the local cost of one return of a string
// literal — double-quoted or backtick-raw —: Θ(1) per execution, in any branch.
// Returning a source-fixed literal copies one fixed-size string descriptor; there
// is no scan and no call. The proof claims nothing about how often the statement
// is reached, the cost of the enclosing declaration, or allocation, and it only
// ever lands on a return no rule has already classified. The literal's own text
// never enters the record.
func (a *analyzer) literalStringReturnProof(node *syntax.Node, stmt ast.Stmt) (classification, bool) {
	if !isStringLiteralReturn(stmt) || a.unsound(node) {
		return classification{}, false
	}
	returning := stmt.(*ast.ReturnStmt).Results[0]
	if value := a.evidence.types[returning].Value; value == nil || value.Kind() != gobconstant.String {
		return classification{}, false
	}
	fields, ok := a.enclosingResults(stmt)
	if !ok || fields == nil || len(fields.List) != 1 {
		return classification{}, false
	}
	field := fields.List[0]
	if len(field.Names) != 0 || !a.isPredeclared(field.Type, types.Typ[types.String]) {
		return classification{}, false
	}
	return constant([]string{
		"the statement is one return of one source-fixed string literal",
		"the innermost enclosing function declares one unnamed result whose type the checker " +
			"resolved to the predeclared string type",
		"returning the literal copies one fixed-size string descriptor, scanning nothing and calling nothing",
	}, "returning a string literal copies one fixed-size descriptor, so the statement takes Θ(1) per execution"), true
}

// fixedCostReceiver checks the receiver against the declared type and the method
// signature: an ordinary non-generic named type this package declares, passed as
// a pointer, a fixed-width scalar, or a struct value with a spec the checker
// accepted.
func (a *analyzer) fixedCostReceiver(declaration *ast.FuncDecl, function *types.Func) bool {
	if declaration.Recv == nil || len(declaration.Recv.List) != 1 {
		return false
	}
	field := declaration.Recv.List[0]
	resolved := types.Unalias(a.evidence.typeOf(field.Type))
	if resolved == nil || !types.Identical(resolved, function.Signature().Recv().Type()) {
		return false
	}
	if named := receiverNamedType(resolved); named == nil || named.Obj().Pkg() != function.Pkg() {
		return false
	}
	if _, ok := resolved.(*types.Pointer); ok {
		return true
	}
	return isFixedWidthScalar(resolved) || a.isFixedCostStruct(resolved)
}

// receiverCopyEvidence states what passing one receiver costs, worded for the shape
// that admitted it. A pointer, a fixed-width scalar and a struct with no fields each
// copy one fixed-size value. A struct with fields copies one value per declared
// field: the type fixes how many there are, each field is itself a fixed-size scalar
// or descriptor, and no field is followed, so the data a field refers to is not
// traversed by the copy.
func receiverCopyEvidence(receiver types.Type) string {
	if structure, ok := underlyingOf(receiver).(*types.Struct); ok && structure.NumFields() > 0 {
		return "passing this receiver copies one value for each declared field, a bounded number of " +
			"fixed-size copies, and traverses none of the data those fields refer to"
	}
	return "passing a pointer, a scalar or an empty struct takes constant time for this receiver"
}

// A failed type declaration can leave a name with an invalid underlying
// type, even when the method signature reports a pointer to that name.
func receiverNamedType(receiver types.Type) *types.Named {
	named, ok := types.Unalias(receiver).(*types.Named)
	if !ok {
		if pointer, isPointer := receiver.(*types.Pointer); isPointer {
			named, ok = types.Unalias(pointer.Elem()).(*types.Named)
		}
	}
	if !ok {
		return nil
	}
	if named.Obj() == nil || named.Obj().Pkg() == nil ||
		named.TypeParams().Len() != 0 || named.TypeArgs().Len() != 0 {
		return nil
	}
	underlying := named.Underlying()
	if underlying == nil || underlying == types.Typ[types.Invalid] {
		return nil
	}
	return named
}

// isFixedCostStruct reports whether a struct value receiver is fixed cost: the
// checker accepted the type spec, and every declared field is a fixed-width
// scalar or a fixed-size descriptor. The test never follows a field to the data
// it names; a nested struct, an array, a function and an unresolved field are
// outside the supported set. An empty struct passes.
func (a *analyzer) isFixedCostStruct(typ types.Type) bool {
	structure, ok := underlyingOf(typ).(*types.Struct)
	if !ok || a.evidence.brokenStructs[structure] {
		return false
	}
	for index := 0; index < structure.NumFields(); index++ {
		if !validDescriptorValue(structure.Field(index).Type()) {
			return false
		}
	}
	return true
}
