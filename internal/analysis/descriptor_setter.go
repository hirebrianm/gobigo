package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
)

// A descriptor setter stores one descriptor parameter into one direct field of
// its receiver. The store copies a fixed-size value — a pointer, a string, a
// slice header, a map handle, a channel or an interface — and traverses none of
// the data behind it, so the body is constant whatever the stored value holds.
// Record the proof on the declaration and on the assignment it covers.
func (a *analyzer) composeDescriptorSetter(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil || declaration.Recv == nil {
		return classification{}, false
	}
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	param, receiver, structure, ok := a.descriptorSetterInputs(declaration, function)
	if !ok {
		return classification{}, false
	}
	list := declaration.Body.List
	switch len(list) {
	case 1:
		if assign, ok := list[0].(*ast.AssignStmt); ok {
			if a.descriptorSetterStore(receiver, structure, param, assign) {
				return a.recordDescriptorSetter(assign, false), true
			}
			return classification{}, false
		}
		return a.descriptorSetterGuard(list, receiver, structure, param)
	case 2:
		return a.descriptorSetterGuard(list, receiver, structure, param)
	}
	return classification{}, false
}

// descriptorSetterInputs proves the signature the setter rule covers: a method
// with one named, non-blank pointer receiver of a non-generic struct this
// package declares, exactly one named, non-blank, non-variadic descriptor
// parameter, and no results. The struct spec must be one the checker accepted;
// because the receiver is a pointer, the struct's other fields need no fixed
// cost. The receiver is validated against the checker's own receiver object,
// never against a name.
func (a *analyzer) descriptorSetterInputs(declaration *ast.FuncDecl, function *types.Func) (param, receiver *types.Var, structure *types.Struct, ok bool) {
	signature := function.Signature()
	if signature.TypeParams().Len() != 0 || signature.Variadic() ||
		signature.Params().Len() != 1 || signature.Results().Len() != 0 ||
		signature.Recv() == nil {
		return nil, nil, nil, false
	}
	receiver = signature.Recv()
	if receiver.Name() == "" || receiver.Name() == "_" {
		return nil, nil, nil, false
	}
	if !a.fixedCostReceiver(declaration, function) {
		return nil, nil, nil, false
	}
	if _, isPointer := types.Unalias(receiver.Type()).(*types.Pointer); !isPointer {
		return nil, nil, nil, false
	}
	named := receiverNamedType(receiver.Type())
	if named == nil {
		return nil, nil, nil, false
	}
	structure, isStruct := underlyingOf(named).(*types.Struct)
	if !isStruct || a.evidence.brokenStructs[structure] {
		return nil, nil, nil, false
	}
	param = signature.Params().At(0)
	if param.Name() == "" || param.Name() == "_" || !validDescriptorType(param.Type()) {
		return nil, nil, nil, false
	}
	return param, receiver, structure, true
}

// descriptorSetterGuard proves one of the two nil-guarded shapes: the
// assignment guarded by a positive test, "if c != nil { assign }", or the
// assignment that follows an early exit, "if c == nil { bare return }". Both
// test the exact parameter against the predeclared nil, with nil on either
// side, and the checker's own nil comparison must accept the test. The proof is
// conditional: it rests on nil retaining its predeclared meaning, which this
// file alone cannot state. A guard with an initializer, an else arm, a wrong
// comparison direction, or any other statement in the body is refused.
func (a *analyzer) descriptorSetterGuard(list []ast.Stmt, receiver *types.Var, structure *types.Struct, param *types.Var) (classification, bool) {
	branch, ok := list[0].(*ast.IfStmt)
	if !ok || branch.Init != nil || branch.Else != nil ||
		branch.Body == nil || len(branch.Body.List) != 1 {
		return classification{}, false
	}
	binary, ok := branch.Cond.(*ast.BinaryExpr)
	if !ok {
		return classification{}, false
	}
	tested, ok := a.nilTestOperand(binary)
	if !ok || a.objectOf(ast.Unparen(tested)) != param || !nilComparable(param.Type()) {
		return classification{}, false
	}
	if _, ok := a.classifyNilCompare(binary); !ok {
		return classification{}, false
	}
	if binary.Op == token.NEQ {
		// The assignment is the guarded statement, and nothing may follow it.
		if len(list) != 1 {
			return classification{}, false
		}
		if assign, ok := branch.Body.List[0].(*ast.AssignStmt); ok &&
			a.descriptorSetterStore(receiver, structure, param, assign) {
			return a.recordDescriptorSetter(assign, true), true
		}
		return classification{}, false
	}
	// An equal-to-nil test must exit bare; the assignment runs on the
	// fall-through path.
	exit, _ := branch.Body.List[0].(*ast.ReturnStmt)
	if exit == nil || len(exit.Results) != 0 {
		return classification{}, false
	}
	if len(list) != 2 {
		return classification{}, false
	}
	assign, ok := list[1].(*ast.AssignStmt)
	if !ok || !a.descriptorSetterStore(receiver, structure, param, assign) {
		return classification{}, false
	}
	return a.recordDescriptorSetter(assign, true), true
}

// descriptorSetterStore proves one assignment writes the parameter itself into
// one direct field of the receiver's struct. The destination is the receiver
// object's own field at the selector's single index, the source is the
// parameter object itself, and the two agree on one type: no promotion, no
// nested field, no dereference, no call, no conversion, no boxing, no channel
// narrowing, and no compound or extra operation is admitted. A direct selection
// through a pointer receiver is validated by the receiver object, the pointer
// element type and the direct field, not by a blanket !Indirect.
func (a *analyzer) descriptorSetterStore(receiver *types.Var, structure *types.Struct, param *types.Var, assign *ast.AssignStmt) bool {
	if assign.Tok != token.ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return false
	}
	selector, ok := assign.Lhs[0].(*ast.SelectorExpr)
	if !ok {
		return false
	}
	base, ok := selector.X.(*ast.Ident)
	if !ok || a.objectOf(base) != receiver {
		return false
	}
	selection := a.evidence.selections[selector]
	if selection == nil || selection.Kind() != types.FieldVal || len(selection.Index()) != 1 {
		return false
	}
	index := selection.Index()[0]
	field, ok := selection.Obj().(*types.Var)
	if !ok || field == nil || !field.IsField() ||
		index < 0 || index >= structure.NumFields() ||
		structure.Field(index) != field {
		return false
	}
	if !types.Identical(types.Unalias(field.Type()), types.Unalias(param.Type())) {
		return false
	}
	return a.objectOf(ast.Unparen(assign.Rhs[0])) == param
}

// recordDescriptorSetter memoizes the assignment's own proof on the statement
// and returns the declaration's proof separately. The assignment states only
// the one store it performs, whatever guard the body may carry: no nil
// assumption and no claim about the whole body. The declaration states the
// cost per invocation: conditional on nil for a guarded shape, unconditional
// otherwise.
func (a *analyzer) recordDescriptorSetter(assign *ast.AssignStmt, guarded bool) classification {
	a.statements[assign] = constant([]string{
		"on a valid receiver, locating the field uses one pointer to a local struct",
		"the destination is one direct field of that struct at a fixed offset",
		"the store writes one fixed-size descriptor without traversing its contents",
	}, "one fixed-size descriptor write to one direct field of the receiver")
	return descriptorSetterCost(guarded)
}

// descriptorSetterCost states the bound and its evidence for one setter shape.
// The bound covers time on valid inputs.
func descriptorSetterCost(guarded bool) classification {
	evidence := descriptorSetterEvidence(guarded)
	if guarded {
		return conditionalConstant(evidence, []string{nilShadowAssumption},
			"nil-guarded store of one descriptor into a direct field of the receiver")
	}
	return constant(evidence, "store of one descriptor into a direct field of the receiver")
}

func descriptorSetterEvidence(guarded bool) []string {
	shape := "the entire body is one assignment and performs no other work"
	if guarded {
		shape = "the entire body is one nil test and at most one assignment, and performs no other work"
	}
	return []string{
		shape,
		"the receiver is a pointer to a non-generic struct this package declares, " +
			"so the method works through one fixed-size pointer",
		"the destination is one direct field of that struct at a fixed offset",
		"the source is the method's own descriptor parameter",
		"the store copies one fixed-size descriptor without traversing its contents",
	}
}
