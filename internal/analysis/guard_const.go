package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// Check every condition and return, including paths skipped on some inputs.
// The body may start with short declarations and each guard may declare
// its own variables. A sequence of early returns may end with an
// else-if chain. Once an else appears, no statements may follow the chain.
// One guarded body may instead hold an inner if with no initializer and no
// else block returning once, beside the unconditional return that follows it;
// only that one level is read.
// Each unnamed result must be a fixed-width scalar, a string, a slice, an
// existing reference or a fixed-cost struct, alone or beside the other kinds.
// A string result is the built-in string or one locally defined type whose
// underlying type it is.
// Every pointer, map, channel or interface parameter must be compared
// directly with nil in one validated condition of the chain. A string result
// may also be a concatenation whose every operand is a string literal, which
// the compiler settles into one constant before the call runs.
func (a *analyzer) composeGuard(declaration *ast.FuncDecl) (classification, bool) {
	if declaration == nil || declaration.Body == nil {
		return classification{}, false
	}
	list := declaration.Body.List
	prefix, first := guardStart(list)
	if first == nil || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	// Only this rule admits a compile-time concatenation of string literals in
	// a returned expression; the direct result rule shares the result checks
	// and keeps the shapes it states for itself.
	var proof guardProof
	proof.literalJoins = true
	slots := a.guardSlots(declaration, &proof)
	if len(slots) == 0 {
		return classification{}, false
	}
	for _, decl := range list[:prefix] {
		if !proof.accept(a.classifyStatement(decl)) {
			return classification{}, false
		}
	}
	list = list[prefix:]
	guards := 0
	declared := prefix > 0
	for {
		if len(list) == 0 {
			return classification{}, false
		}
		stmt := list[0]
		list = list[1:]
		if ret, ok := stmt.(*ast.ReturnStmt); ok {
			if len(list) != 0 || !a.guardReturnResults(&proof, slots, ret) {
				return classification{}, false
			}
			break
		}
		branch, ok := stmt.(*ast.IfStmt)
		if !ok || !isBooleanType(a.evidence.typeOf(branch.Cond)) {
			return classification{}, false
		}
		// An optional short declaration as the guard initializer.
		if branch.Init != nil {
			init, ok := branch.Init.(*ast.AssignStmt)
			if !ok || init.Tok != token.DEFINE || !proof.accept(a.classifyStatement(init)) {
				return classification{}, false
			}
			declared = true
		}
		inner, innerReturn, guarded := nestedArm(branch.Body)
		if guarded == nil || !proof.accept(a.classifyExpr(branch.Cond)) {
			return classification{}, false
		}
		a.dischargeNilTests(&proof, branch.Cond)
		if inner != nil {
			guards++
			if !a.guardInnerArm(&proof, slots, inner, innerReturn) {
				return classification{}, false
			}
		}
		if !a.guardReturnResults(&proof, slots, guarded) {
			return classification{}, false
		}
		guards++
		if branch.Else == nil {
			continue
		}
		if len(list) != 0 {
			return classification{}, false
		}
		if next, ok := branch.Else.(*ast.IfStmt); ok {
			list = []ast.Stmt{next}
			continue
		}
		ret := guardReturn(branch.Else)
		if ret == nil || !a.guardReturnResults(&proof, slots, ret) {
			return classification{}, false
		}
		break
	}
	if len(proof.required) != 0 {
		return classification{}, false
	}
	// The fold rests on the types the checker recovers, and a redeclared name
	// still leaves a usable one, so a proved join beside a name the checker
	// rejected keeps the declaration unknown. Only a proved join consults the
	// index; the other shapes keep the proofs they already carry.
	if proof.foldedJoins && len(a.evidence.brokenTypeNames) != 0 && a.usesBrokenTypeName(declaration) {
		return classification{}, false
	}
	return proof.classify(declaration.Name.Name, guards, declared, slots), true
}

// usesBrokenTypeName reports whether the declaration spells a type name the
// broken-name index reaches, receiver, parameter, result and body included.
// The checker's own resolution keys the index, so a rejected name reads as the
// same object whatever role the declaration gives it.
func (a *analyzer) usesBrokenTypeName(declaration *ast.FuncDecl) bool {
	broken := false
	ast.Inspect(declaration, func(node ast.Node) bool {
		ident, ok := node.(*ast.Ident)
		if !ok {
			return true
		}
		typeName, ok := a.evidence.uses[ident].(*types.TypeName)
		if !ok || !a.evidence.brokenTypeNames[typeName] {
			return true
		}
		broken = true
		return false
	})
	return broken
}

// Find the first guard before classifying any leading short declarations.
func guardStart(list []ast.Stmt) (int, *ast.IfStmt) {
	declared := 0
	for declared < len(list) {
		decl, ok := list[declared].(*ast.AssignStmt)
		if !ok || decl.Tok != token.DEFINE {
			break
		}
		declared++
	}
	if declared == len(list) {
		return 0, nil
	}
	guard, ok := list[declared].(*ast.IfStmt)
	if !ok {
		return 0, nil
	}
	return declared, guard
}

// guardReturn reports the one return of one block, or nil when the block is not
// exactly that. How many results the return carries is left to the caller,
// which knows the declared count and checks every return against it.
func guardReturn(statement ast.Stmt) *ast.ReturnStmt {
	block, ok := statement.(*ast.BlockStmt)
	if !ok || block == nil || len(block.List) != 1 {
		return nil
	}
	closing, _ := block.List[0].(*ast.ReturnStmt)
	return closing
}

// nestedArm reports the returns one guarded body holds: the one return of a
// plain body, or the inner guard with its own return and the unconditional
// return that follows a nested body. A nested body that holds anything else
// reports nothing.
func nestedArm(block *ast.BlockStmt) (inner *ast.IfStmt, innerReturn, guarded *ast.ReturnStmt) {
	if block == nil {
		return nil, nil, nil
	}
	if ret := guardReturn(block); ret != nil {
		return nil, nil, ret
	}
	if len(block.List) != 2 {
		return nil, nil, nil
	}
	candidate, ok := block.List[0].(*ast.IfStmt)
	if !ok || candidate.Init != nil || candidate.Else != nil {
		return nil, nil, nil
	}
	innerReturn = guardReturn(candidate.Body)
	if innerReturn == nil {
		return nil, nil, nil
	}
	fallback, ok := block.List[1].(*ast.ReturnStmt)
	if !ok {
		return nil, nil, nil
	}
	return candidate, innerReturn, fallback
}

// guardInnerArm proves the one inner guard a guarded body may hold. Its
// condition takes the checks an outer condition takes and leaves its assumptions
// on the declaration proof.
func (a *analyzer) guardInnerArm(proof *guardProof, slots []guardSlot, inner *ast.IfStmt, innerReturn *ast.ReturnStmt) bool {
	if !isBooleanType(a.evidence.typeOf(inner.Cond)) || !proof.accept(a.classifyExpr(inner.Cond)) {
		return false
	}
	a.dischargeNilTests(proof, inner.Cond)
	return a.guardReturnResults(proof, slots, innerReturn)
}

// guardReceiverEligible checks that the declaration and the signature agree on
// the receiver and that passing the receiver takes fixed cost. A value receiver
// of one locally defined string type is a single descriptor, so it joins the
// shapes the fixed-cost rule already covers.
func (a *analyzer) guardReceiverEligible(declaration *ast.FuncDecl, function *types.Func) bool {
	if function.Signature().Recv() == nil {
		return declaration.Recv == nil
	}
	return a.fixedCostReceiver(declaration, function) || a.definedStringReceiver(declaration, function)
}

// A defined string receiver must be spelled as that type and agree with the
// receiver the signature reports, so both halves name one non-generic type of
// the declaration's own package.
func (a *analyzer) definedStringReceiver(declaration *ast.FuncDecl, function *types.Func) bool {
	if declaration.Recv == nil || len(declaration.Recv.List) != 1 {
		return false
	}
	declared := a.definedString(declaration.Recv.List[0].Type, function)
	return declared != nil && types.Identical(declared, function.Signature().Recv().Type())
}

// Record which reference parameters need a direct nil comparison.
// Scalars, strings and slices need no test. A parameter whose type is one
// locally defined fixed-cost struct is copied by value and needs no test
// either; the proof records that so the explanation can state the copy.
// Function values fall outside the supported comparisons even though Go
// allows testing them against nil.
func (a *analyzer) guardParametersEligible(function *types.Func, proof *guardProof) bool {
	parameters := function.Signature().Params()
	for index := 0; index < parameters.Len(); index++ {
		parameter := parameters.At(index)
		if name := parameter.Name(); name == "" || name == "_" {
			return false
		}
		if isFixedWidthScalar(parameter.Type()) || isSliceType(parameter.Type()) ||
			underlyingOf(parameter.Type()) == types.Typ[types.String] {
			continue
		}
		if a.fixedCostStructParameter(parameter.Type(), function) {
			proof.structParams = true
			continue
		}
		if !nilComparable(parameter.Type()) {
			return false
		}
		if proof.required == nil {
			proof.required = map[*types.Var]bool{}
		}
		proof.required[parameter] = true
	}
	return true
}

// fixedCostStructParameter reports whether one parameter is a fixed-cost
// struct value: after unaliasing, the type is one non-generic named struct
// this function's own package declares, and the struct passes the fixed-cost
// field check. An alias to such a type resolves to it and qualifies. A
// pointer is deliberately not a struct value here — receiverNamedType would
// unwrap one, and a pointer parameter still owes its direct nil comparison.
func (a *analyzer) fixedCostStructParameter(typ types.Type, owner *types.Func) bool {
	named, ok := types.Unalias(typ).(*types.Named)
	if !ok || named.Obj() == nil || named.Obj().Pkg() == nil ||
		named.Obj().Pkg() != owner.Pkg() || named.TypeParams().Len() != 0 ||
		named.TypeArgs().Len() != 0 {
		return false
	}
	return a.isFixedCostStruct(named)
}

// dischargeNilTests removes from the required set every parameter one validated
// condition nil-tests directly. Match by variable identity: a test of p.next
// says nothing about p itself, and a local or a short declaration that reuses
// a parameter's spelling resolves to another object.
func (a *analyzer) dischargeNilTests(proof *guardProof, condition ast.Expr) {
	if proof.required == nil {
		return
	}
	ast.Inspect(condition, func(node ast.Node) bool {
		binary, ok := node.(*ast.BinaryExpr)
		if !ok {
			return true
		}
		if operand, isTest := a.nilTestOperand(binary); isTest {
			if variable := a.objectOf(ast.Unparen(operand)); variable != nil {
				delete(proof.required, variable)
			}
		}
		return true
	})
}

// Preserve the existing explanations for scalar lists and single strings.
// A list holding a slice shares the mixed shape with its own clause.
func guardExplanation(name string, guards int, declared bool, slots []guardSlot) ([]string, string) {
	switch {
	case len(slots) == 1 && slots[0].kind == slotString:
		return guardStringExplanation(name, guards, declared)
	case hasSlotKind(slots, slotStruct):
		return guardMixedExplanation(name, guards, declared, structReturnClause)
	case hasSlotKind(slots, slotReference):
		return guardMixedExplanation(name, guards, declared, referenceReturnClause)
	case hasSlotKind(slots, slotSlice):
		return guardMixedExplanation(name, guards, declared, sliceReturnClause)
	case hasSlotKind(slots, slotString):
		return guardMixedExplanation(name, guards, declared, mixedReturnClause)
	default:
		return guardScalarExplanation(name, guards, declared)
	}
}

func hasSlotKind(slots []guardSlot, kind guardSlotKind) bool {
	for _, slot := range slots {
		if slot.kind == kind {
			return true
		}
	}
	return false
}

func guardScalarExplanation(name string, guards int, declared bool) ([]string, string) {
	switch {
	case declared:
		return []string{
			"the source bounds how many short declarations and conditions can run",
			"each short declaration, condition and possible return takes constant time",
		}, name + " takes Θ(1) time because the short declarations, tests and return have bounded cost"
	case guards == 1:
		return guardEvidence(), guardReason(name)
	default:
		return []string{
			"the source fixes the maximum number of conditions tested",
			"each condition and every possible return takes constant time",
		}, name + " tests a bounded number of conditions and executes one return, so the call takes Θ(1)"
	}
}

// stringReturnClause states what every guard return of a string result does.
const stringReturnClause = "every possible return copies one fixed-size string descriptor without traversing its contents"

func guardStringExplanation(name string, guards int, declared bool) ([]string, string) {
	switch {
	case declared:
		return []string{
			"the source bounds how many short declarations and conditions can run",
			"each short declaration and condition takes constant time, and " + stringReturnClause,
		}, name + " takes Θ(1) time because the short declarations and tests have bounded cost and every return copies one fixed-size string descriptor"
	case guards == 1:
		return []string{
			"the function tests one boolean condition without an initializer",
			"the second return follows the if or appears in its else block",
			"the condition has constant cost and " + stringReturnClause,
		}, name + " tests one condition and takes one of two paths. Each return copies one fixed-size string descriptor, so the call takes Θ(1)"
	default:
		return []string{
			"the source fixes the maximum number of conditions tested",
			stringReturnClause,
		}, name + " tests a bounded number of conditions and copies one fixed-size string descriptor, so the call takes Θ(1)"
	}
}

// A result list can contain several strings.
const mixedReturnClause = "every returned value is a fixed-width scalar or a string copied as a " +
	"fixed-size descriptor without traversing its contents"

// A result list can hold a slice, alone or beside scalars and strings. The
// copy covers the descriptor only; a view result adds its checked bounds
// through its own clause, and no clause promises safety or retention.
const sliceReturnClause = "every returned value is a fixed-width scalar, a string, or a slice copied " +
	"as a fixed-size descriptor without traversing its contents"

// A result list can hold an existing reference — a pointer, a map, a channel or
// an interface — alone or beside the other kinds. The clause names every kind the
// rule accepts, so it stays accurate for a list holding references only and for
// one mixing them with scalars, strings and slices. The copy covers the reference
// itself or the predeclared nil; nothing is claimed about the value a reference
// refers to or what retains it.
const referenceReturnClause = "every returned value is a fixed-width scalar, a string, a slice, or an " +
	"existing reference or nil copied as a fixed-size descriptor without traversing its contents"

// A result list can hold a fixed-cost struct value alone or beside the other
// kinds. The clause names every kind the rule accepts, so it stays accurate
// for every combination a list can hold. An empty literal zero-initializes one
// value in place and a plain variable of the declared type is copied; the copy
// covers a source-fixed number of declared fields and traverses none of the
// data those fields refer to.
const structReturnClause = "every returned value is a fixed-width scalar, a string, a slice, an " +
	"existing reference or nil, or a fixed-cost struct copied or zero-initialized as one fixed-size " +
	"value covering a source-fixed number of declared fields, traversing none of the data those fields refer to"

func guardMixedExplanation(name string, guards int, declared bool, returnClause string) ([]string, string) {
	switch {
	case declared:
		return []string{
			"the source bounds how many short declarations and conditions can run",
			"each short declaration and condition takes constant time, and " + returnClause,
		}, name + " takes Θ(1) time because the short declarations and tests have bounded cost and every returned value has constant cost"
	case guards == 1:
		return []string{
			"the function tests one boolean condition without an initializer",
			"the second return follows the if or appears in its else block",
			"the condition has constant cost and " + returnClause,
		}, name + " tests one condition and takes one of two paths. Each returned value costs Θ(1), so the call takes Θ(1)"
	default:
		return []string{
			"the source fixes the maximum number of conditions tested",
			returnClause,
		}, name + " tests a bounded number of conditions and returns values of fixed cost, so the call takes Θ(1)"
	}
}

func guardEvidence() []string {
	return []string{
		"the function tests one boolean condition without an initializer",
		"the second return follows the if or appears in its else block",
		"the condition and both scalar returns each have constant cost",
	}
}

func guardReason(caller string) string {
	return caller + " tests one condition and takes one of two paths. " +
		"The test and either return cost Θ(1), so the call takes Θ(1)"
}
