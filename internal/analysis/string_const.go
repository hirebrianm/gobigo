package analysis

import (
	"go/ast"
	gobconstant "go/constant"
	"go/types"

	"github.com/hirebrianm/gobigo/internal/syntax"
)

// composeStringConst proves Θ(1) for a declaration whose whole body is one return of a compile-time string.
// A method qualifies when its single receiver passes at fixed cost, or — for this
// rule alone — when it is one named function value with a signature the callback
// check covers, which makes the bound conditional on copying that value.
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
	// The function-value receiver is admitted for this rule alone, and only
	// where the fixed-cost predicate has already refused: no other consumer
	// reads it. The resolved receiver is read once; callbackSignatureOf takes
	// the receiver's own signature and refuses a pointer, a variadic, a generic
	// and an unresolved signature, so the shape needs no further check.
	functionReceiver := false
	if method {
		resolved := a.localNamedReceiver(declaration, function)
		if resolved == nil {
			return classification{}, false
		}
		if !a.fixedCostResolvedReceiver(resolved) {
			functionReceiver = callbackSignatureOf(signature.Recv())
			if !functionReceiver {
				return classification{}, false
			}
		}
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
		if functionReceiver {
			return conditionalConstant(append(evidence,
				"the receiver is one named function value of a local non-generic type whose signature "+
					"the callback check covers",
				"the single return neither invokes the receiver nor traverses anything the value holds, "+
					"so a nil receiver reaches the same return"),
				[]string{functionCopyAssumption},
				"the method returns "+outcome+" with no other work, so each invocation takes Θ(1)"), true
		}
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

// localNamedReceiver reads the method's single receiver field against the
// receiver the signature reports: the checker must have resolved the declared
// type to exactly that type, one non-generic named type of the method's own
// package, read through any pointer. It returns the resolved receiver type, or
// nil when the two disagree or the name is not one the receiver rules can stand
// on.
func (a *analyzer) localNamedReceiver(declaration *ast.FuncDecl, function *types.Func) types.Type {
	if declaration.Recv == nil || len(declaration.Recv.List) != 1 {
		return nil
	}
	resolved := types.Unalias(a.evidence.typeOf(declaration.Recv.List[0].Type))
	if resolved == nil || !types.Identical(resolved, function.Signature().Recv().Type()) {
		return nil
	}
	if named := receiverNamedType(resolved); named == nil || named.Obj().Pkg() != function.Pkg() {
		return nil
	}
	return resolved
}

// fixedCostReceiver checks the receiver against the declared type and the method
// signature: an ordinary non-generic named type this package declares, passed as
// a pointer, a fixed-width scalar, or a struct value with a spec the checker
// accepted.
func (a *analyzer) fixedCostReceiver(declaration *ast.FuncDecl, function *types.Func) bool {
	resolved := a.localNamedReceiver(declaration, function)
	return resolved != nil && a.fixedCostResolvedReceiver(resolved)
}

// fixedCostResolvedReceiver reports whether one resolved receiver type passes at
// fixed cost: a pointer, a fixed-width scalar, or a struct value with a spec the
// checker accepted.
func (a *analyzer) fixedCostResolvedReceiver(resolved types.Type) bool {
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
