package analysis

import (
	"go/ast"
	gobconstant "go/constant"
	"go/token"
	"go/types"
)

// The time bound assumes fixed-cost storage without predicting escape behavior.
const constructorStorageAssumption = "obtaining storage for this one fixed-size value succeeds and takes constant time, which this analysis cannot observe"

// An admitted empty map literal states its own precondition beside the storage
// one: the two cover different work, so the count carries both wordings and
// neither stands for the other. The evidence names this assumed cost instead of
// asserting the success the assumption covers.
const constructorEmptyMapAssumption = "initializing each empty map literal succeeds and takes constant time, which this analysis cannot observe"

// The declaration and its return carry independent wording for the same proof,
// the way the address rule words its two targets. Each shape keeps its own
// wording: a positional literal carries no key and omits no field, so its
// wording says declaration order and claims neither an explicit key nor a
// zero value.
const (
	structConstructorDeclarationReason = "the only statement returns the address of one keyed struct literal of fixed cost"
	structConstructorReturnReason      = "the return passes the address of one keyed struct literal as one pointer"

	structConstructorPositionalDeclarationReason = "the only statement returns the address of one positional struct literal of fixed cost"
	structConstructorPositionalReturnReason      = "the return passes the address of one positional struct literal as one pointer"
)

// The by-value result initializes one value in place and copies it out, and
// the proof carries no assumption.
const (
	structProjectionDeclarationReason = "the only statement returns one keyed struct literal of fixed cost"
	structProjectionReturnReason      = "the return copies one keyed struct literal as one fixed-size value"

	structProjectionPositionalDeclarationReason = "the only statement returns one positional struct literal of fixed cost"
	structProjectionPositionalReturnReason      = "the return copies one positional struct literal as one fixed-size value"
)

// The zero-value construction words its two targets the same way the address
// rule words its two. An empty literal supplies no element, so its wording
// claims no key and no position.
const (
	zeroValuePointerDeclarationReason = "the only statement returns the address of one empty struct literal of fixed cost"
	zeroValuePointerReturnReason      = "the return passes the address of one empty struct literal as one pointer"

	zeroValueDeclarationReason = "the only statement returns the zero value of one empty struct literal of fixed cost"
	zeroValueReturnReason      = "the return copies the zero value of one empty struct literal as one fixed-size value"
)

// The reason selectors keep the keyed and the positional proof of one rule
// from sharing wording the other shape does not satisfy.
func structConstructorReasons(positional bool) (declarationReason, returnReason string) {
	if positional {
		return structConstructorPositionalDeclarationReason, structConstructorPositionalReturnReason
	}
	return structConstructorDeclarationReason, structConstructorReturnReason
}

func structProjectionReasons(positional bool) (declarationReason, returnReason string) {
	if positional {
		return structProjectionPositionalDeclarationReason, structProjectionPositionalReturnReason
	}
	return structProjectionDeclarationReason, structProjectionReturnReason
}

func zeroValueReasons(pointer bool) (declarationReason, returnReason string) {
	if pointer {
		return zeroValuePointerDeclarationReason, zeroValuePointerReturnReason
	}
	return zeroValueDeclarationReason, zeroValueReturnReason
}

// structConstructorProof checks a free function or a method returning &T{...}
// after valueReturnInputs has checked the signature. The local struct must have
// fixed-size fields, whether the literal names them by key or supplies every
// one in declaration order. Match both field keys and inputs by checker object
// identity. It reports the shape the literal took, so the dispatch can word the
// proof for it.
//
// A method must store its own receiver in at least one field. Use the
// receiver object so a different pointer of the same type cannot qualify.
// The nil-guarded constructor reads this form, so it keeps the empty-map
// literal out: only the dispatch entry admits them.
func (a *analyzer) structConstructorProof(declaration *ast.FuncDecl, function *types.Func,
	closing *ast.ReturnStmt) (positional, ok bool) {
	positional, _, ok = a.structConstructorProofFor(declaration, function, closing, false)
	return positional, ok
}

// structConstructorProofFor runs the constructor shape check. allowEmptyMaps
// additionally admits one or more keyed element values that are explicit empty
// map literals, and only for a named, non-blank, non-generic free function:
// the count it reports tells the dispatch which wording the proof carries.
func (a *analyzer) structConstructorProofFor(declaration *ast.FuncDecl, function *types.Func,
	closing *ast.ReturnStmt, allowEmptyMaps bool) (positional bool, emptyMaps int, ok bool) {
	// The shape check runs first, ahead of any map building: the one return
	// must be &T{...}; the element count belongs to the shared literal check.
	address, ok := closing.Results[0].(*ast.UnaryExpr)
	if !ok || address.Op != token.AND {
		return false, 0, false
	}
	literal, ok := address.X.(*ast.CompositeLit)
	if !ok {
		return false, 0, false
	}
	signature := function.Signature()
	parameters, ok := namedParameters(signature)
	if !ok {
		return false, 0, false
	}
	// The method copies a pointer. Fields behind it need no cost proof,
	// but the receiver type itself must be valid.
	receiver := signature.Recv()
	reads := receiver == nil
	if receiver != nil {
		if function.Name() == "" || function.Name() == "_" ||
			receiver.Name() == "" || receiver.Name() == "_" {
			return false, 0, false
		}
		if _, isPointer := types.Unalias(receiver.Type()).(*types.Pointer); !isPointer {
			return false, 0, false
		}
		named := receiverNamedType(receiver.Type())
		if named == nil {
			return false, 0, false
		}
		received, isStruct := underlyingOf(named).(*types.Struct)
		if !isStruct || a.evidence.brokenStructs[received] {
			return false, 0, false
		}
		parameters[receiver] = true
	}
	pointer, ok := types.Unalias(signature.Results().At(0).Type()).(*types.Pointer)
	if !ok {
		return false, 0, false
	}
	named, ok := types.Unalias(a.evidence.typeOf(literal)).(*types.Named)
	if !ok || !a.isLocalNamedStruct(named, function) {
		return false, 0, false
	}
	if !types.Identical(pointer.Elem(), named) {
		return false, 0, false
	}
	structure, ok := underlyingOf(named).(*types.Struct)
	if !ok {
		return false, 0, false
	}
	if !a.structNamesAreSound(declaration, structure) {
		return false, 0, false
	}
	// The empty-map extension stays inside the free function's own scope, and
	// the keyed shape alone carries it: literalElements reads the first element
	// the same way to pick its branch.
	freeFunction := receiver == nil && function.Name() != "" && function.Name() != "_" &&
		signature.TypeParams().Len() == 0
	keyed := len(literal.Elts) > 0
	if keyed {
		_, keyed = literal.Elts[0].(*ast.KeyValueExpr)
	}
	// The named return emptyMaps starts at zero and counts the admitted
	// empty map literals the charge callback accepts.
	elements, admitted := a.literalElements(literal, structure, func(field *types.Var, value ast.Expr) bool {
		if a.constructorValue(value, field, parameters) {
			if receiver != nil && a.objectOf(value) == receiver {
				reads = true
			}
			return true
		}
		if allowEmptyMaps && keyed && freeFunction && a.emptyMapLiteral(value, field) {
			emptyMaps++
			return true
		}
		return false
	})
	if !admitted || !reads {
		return false, 0, false
	}
	return elements, emptyMaps, true
}

// emptyMapLiteral admits one keyed element value that is an explicit empty map
// literal: map[K]V{} written with the map's own type syntax, no entries, and
// the field's exact map type by identity. The descriptor walk over the map
// refuses any Invalid component a recovery left behind, so two broken
// spellings never compare equal. An elided literal and a named map type stay
// outside: the literal must spell the *ast.MapType itself.
func (a *analyzer) emptyMapLiteral(value ast.Expr, field *types.Var) bool {
	literal, ok := value.(*ast.CompositeLit)
	if !ok || len(literal.Elts) != 0 {
		return false
	}
	if _, isMap := literal.Type.(*ast.MapType); !isMap {
		return false
	}
	if !a.evidence.resolved(literal) {
		return false
	}
	stored, ok := types.Unalias(a.evidence.typeOf(literal)).(*types.Map)
	if !ok || !types.Identical(stored, types.Unalias(field.Type())) {
		return false
	}
	return validDescriptorType(stored)
}

// structProjectionProof handles a single keyed or positional struct returned
// by value. The input and output structs must both have fixed-size fields. It
// reports the shape the literal took and whether the literal holds an explicit
// empty slice literal, so the dispatch can word the proof for it.
func (a *analyzer) structProjectionProof(declaration *ast.FuncDecl, function *types.Func,
	closing *ast.ReturnStmt) (positional, emptySlices, ok bool) {
	literal, ok := closing.Results[0].(*ast.CompositeLit)
	if !ok {
		return false, false, false
	}
	signature := function.Signature()
	if signature.Recv() != nil || signature.Variadic() || signature.TypeParams().Len() != 0 ||
		signature.Results().Len() != 1 {
		return false, false, false
	}
	results := declaration.Type.Results
	if results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 {
		return false, false, false
	}
	named, ok := types.Unalias(signature.Results().At(0).Type()).(*types.Named)
	if !ok || !a.isLocalNamedStruct(named, function) {
		return false, false, false
	}
	structure, ok := underlyingOf(named).(*types.Struct)
	if !ok {
		return false, false, false
	}
	if !a.structNamesAreSound(declaration, structure) {
		return false, false, false
	}
	// The literal must construct the declared result itself; the identical test
	// refuses any implicit conversion between the literal's type and the result.
	if !a.evidence.resolved(literal) || !types.Identical(types.Unalias(a.evidence.typeOf(literal)), named) {
		return false, false, false
	}
	parameters, ok := a.projectionParameters(signature, function)
	if !ok {
		return false, false, false
	}
	// The charge callback admits one value beside the projection's own: an
	// explicit empty slice literal of the field's checked type. The named return
	// starts at false and records whether one was admitted, and the shape the
	// literal took is the shared check's to report.
	positional, ok = a.literalElements(literal, structure, func(field *types.Var, value ast.Expr) bool {
		if a.projectionValue(value, field, parameters) {
			return true
		}
		if a.emptySliceLiteral(value, field) {
			emptySlices = true
			return true
		}
		return false
	})
	if !ok {
		return false, false, false
	}
	return positional, emptySlices, true
}

// emptySliceLiteral admits one element value that is an explicit empty slice
// literal: no elements, and the field's exact slice type by identity. The zero
// length is what fixes the cost. The literal writes one descriptor over no
// element, so it performs no element work, reads no input and claims no storage
// of its own.
//
// The identity and descriptor checks above refuse unsupported shapes and Invalid
// components. One broken-name walk then reads both original types before either
// is unaliased, including every alias type argument, because go/types keeps a
// usable type for a rejected name. A clean check supplies an empty index and
// changes no proof.
func (a *analyzer) emptySliceLiteral(value ast.Expr, field *types.Var) bool {
	literal, ok := value.(*ast.CompositeLit)
	if !ok || len(literal.Elts) != 0 {
		return false
	}
	if !a.evidence.resolved(literal) {
		return false
	}
	stored, ok := types.Unalias(a.evidence.typeOf(literal)).(*types.Slice)
	if !ok || !types.Identical(stored, types.Unalias(field.Type())) {
		return false
	}
	if !validDescriptorType(stored) {
		return false
	}
	walk := &descriptorWalk{seen: map[types.Type]struct{}{}, broken: a.evidence.brokenTypeNames}
	return walk.valid(field.Type()) && walk.valid(a.evidence.typeOf(literal))
}

// zeroValueProof recognizes the zero-value construction: a parameterless,
// non-generic, non-blank free function whose sole return is T{} or &T{}, with
// T the exact local named struct the single unnamed result declares or points
// to. The empty literal carries no element to charge, so the shared check is
// one type identity: isLocalNamedStruct already excludes a broken spec, a
// generic instantiation and a field of unsupported shape, and it admits a
// struct with no fields. Calls, named pointer types and anonymous structs
// stay outside the rule.
func (a *analyzer) zeroValueProof(declaration *ast.FuncDecl, function *types.Func, closing *ast.ReturnStmt) (pointer, ok bool) {
	signature := function.Signature()
	if signature.Recv() != nil || signature.TypeParams().Len() != 0 || signature.Params().Len() != 0 ||
		signature.Results().Len() != 1 || function.Name() == "" || function.Name() == "_" {
		return false, false
	}
	results := declaration.Type.Results
	if results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 {
		return false, false
	}
	declared := types.Unalias(signature.Results().At(0).Type())
	returned := ast.Unparen(closing.Results[0])
	if address, isAddress := returned.(*ast.UnaryExpr); isAddress && address.Op == token.AND {
		pointer = true
		pointerType, isPointer := declared.(*types.Pointer)
		if !isPointer {
			return false, false
		}
		declared = types.Unalias(pointerType.Elem())
		returned = ast.Unparen(address.X)
	}
	literal, isLiteral := returned.(*ast.CompositeLit)
	if !isLiteral || len(literal.Elts) != 0 {
		return false, false
	}
	named, isNamed := types.Unalias(a.evidence.typeOf(literal)).(*types.Named)
	if !isNamed || !a.isLocalNamedStruct(named, function) {
		return false, false
	}
	if !a.evidence.resolved(literal) || !types.Identical(named, declared) {
		return false, false
	}
	structure, isStruct := underlyingOf(named).(*types.Struct)
	if !isStruct || !a.structNamesAreSound(declaration, structure) {
		return false, false
	}
	return pointer, true
}

// structNamesAreSound reports whether a declaration and the struct beside it
// may rest on the types the checker recovered: the declaration spells no name
// the broken-name index reaches, and no name behind the struct's own fields
// does either. A redeclared name still leaves go/types holding a usable one,
// so a field may name a faulty declaration without the struct spec itself
// being broken, and the recovered layout does not show its own names were
// sound. The shared walk reads every name before unaliasing erases it.
func (a *analyzer) structNamesAreSound(declaration *ast.FuncDecl, structure *types.Struct) bool {
	if len(a.evidence.brokenTypeNames) == 0 {
		return true
	}
	if a.usesBrokenTypeName(declaration) {
		return false
	}
	walk := &descriptorWalk{seen: map[types.Type]struct{}{}, broken: a.evidence.brokenTypeNames}
	return walk.valid(structure)
}

// namedParameters collects the function's parameters for identity matching,
// refusing the proof when any parameter is unnamed or blank: the literal's
// values can only come from parameters the rule can name.
func namedParameters(signature *types.Signature) (map[*types.Var]bool, bool) {
	params := signature.Params()
	parameters := make(map[*types.Var]bool, params.Len())
	for index := 0; index < params.Len(); index++ {
		param := params.At(index)
		if param.Name() == "" || param.Name() == "_" {
			return nil, false
		}
		parameters[param] = true
	}
	return parameters, true
}

// projectionParameters adds the by-value rule's type restriction to the shared
// name check: every parameter must carry fixed descriptor cost or be a local
// fixed-cost named struct passed by value.
func (a *analyzer) projectionParameters(signature *types.Signature, function *types.Func) (map[*types.Var]bool, bool) {
	parameters, ok := namedParameters(signature)
	if !ok {
		return nil, false
	}
	params := signature.Params()
	for index := 0; index < params.Len(); index++ {
		param := params.At(index)
		if validDescriptorValue(param.Type()) {
			continue
		}
		named, isNamed := types.Unalias(param.Type()).(*types.Named)
		if !isNamed || !a.isLocalNamedStruct(named, function) {
			return nil, false
		}
	}
	return parameters, true
}

// literalElements checks one nonempty struct literal against structure and
// reports the shape its elements take: keyed elements name direct fields by
// explicit key and may omit fields, and positional elements supply every
// field exactly once, in declaration order. The charge callback decides
// whether each element's value is admitted. A list that mixes the two shapes,
// a wrong positional count, a blank positional destination, or a refused
// value all reject the proof.
func (a *analyzer) literalElements(literal *ast.CompositeLit, structure *types.Struct,
	charge func(field *types.Var, value ast.Expr) bool) (positional, ok bool) {
	if len(literal.Elts) == 0 {
		return false, false
	}
	if _, isKeyed := literal.Elts[0].(*ast.KeyValueExpr); isKeyed {
		fields := make(map[*types.Var]bool, structure.NumFields())
		for index := 0; index < structure.NumFields(); index++ {
			fields[structure.Field(index)] = true
		}
		for _, element := range literal.Elts {
			keyedElement, isKeyed := element.(*ast.KeyValueExpr)
			if !isKeyed {
				return false, false
			}
			key, ok := keyedElement.Key.(*ast.Ident)
			if !ok {
				return false, false
			}
			variable, ok := a.evidence.uses[key].(*types.Var)
			if !ok || !variable.IsField() || !fields[variable] {
				return false, false
			}
			if !charge(variable, keyedElement.Value) {
				return false, false
			}
		}
		return false, true
	}
	// Positional: one element per field, in declaration order, none omitted
	// and none aimed at a blank field.
	if len(literal.Elts) != structure.NumFields() {
		return false, false
	}
	for index, element := range literal.Elts {
		if _, isKeyed := element.(*ast.KeyValueExpr); isKeyed {
			return false, false
		}
		field := structure.Field(index)
		if field.Name() == "_" || !charge(field, element) {
			return false, false
		}
	}
	return true, true
}

// isLocalNamedStruct reports whether named is a local non-generic named type
// that is a struct the checker accepted, with every field of fixed-cost shape.
// The locality test follows the receiver rule: the type belongs to the package
// the function is checked in.
func (a *analyzer) isLocalNamedStruct(named *types.Named, function *types.Func) bool {
	if named == nil || named.Obj() == nil || named.Obj().Pkg() == nil ||
		named.Obj().Pkg() != function.Pkg() ||
		named.TypeParams().Len() != 0 || named.TypeArgs().Len() != 0 {
		return false
	}
	return a.isFixedCostStruct(named)
}

// An exact-type parameter already holds the value the field needs. A
// literal assigned to an interface would introduce implicit boxing.
func (a *analyzer) constructorValue(expr ast.Expr, field *types.Var, parameters map[*types.Var]bool) bool {
	_, isInterface := underlyingOf(field.Type()).(*types.Interface)
	switch node := expr.(type) {
	case *ast.Ident:
		if !isInterface &&
			(a.objectIs(node, types.Universe.Lookup("true")) || a.objectIs(node, types.Universe.Lookup("false"))) {
			return true
		}
		variable := a.objectOf(expr)
		if variable == nil || !parameters[variable] || !a.evidence.resolved(expr) {
			return false
		}
		return types.Identical(variable.Type(), field.Type())
	case *ast.BasicLit:
		return !isInterface && a.evidence.resolved(expr)
	case *ast.UnaryExpr:
		return !isInterface && a.signedIntegerLiteral(node)
	default:
		return false
	}
}

// signedIntegerLiteral admits one unary + or - applied directly to an integer
// literal, as in -1: the operand must be a token.INT BasicLit, and the checker
// must have established the signed expression's type and recorded it as an
// integer constant. A signed expression over anything else — a parameter, a
// call, a conversion — is computed work the rule does not read.
func (a *analyzer) signedIntegerLiteral(unary *ast.UnaryExpr) bool {
	literal, ok := unary.X.(*ast.BasicLit)
	if (unary.Op != token.SUB && unary.Op != token.ADD) || !ok || literal.Kind != token.INT {
		return false
	}
	value := a.evidence.types[unary].Value
	return a.evidence.resolved(unary) && value != nil && value.Kind() == gobconstant.Int
}

// projectionValue charges one element value of a by-value literal. It admits
// everything constructorValue admits — a parameter of the field's exact type, a
// basic literal or a signed integer literal of a non-interface field, the
// predeclared true or false — and additionally one direct field read of a
// checked struct value parameter.
func (a *analyzer) projectionValue(value ast.Expr, field *types.Var, parameters map[*types.Var]bool) bool {
	if a.projectionFieldRead(value, field, parameters) {
		return true
	}
	return a.constructorValue(value, field, parameters)
}

// projectionFieldRead admits one selector reading a direct field of one of the
// function's struct value parameters. The selection must resolve, as the
// checker recorded it, to one field of the parameter's own struct type by
// object identity: no promotion, no pointer indirection, no nested step, and
// the field read must have the target field's exact type.
func (a *analyzer) projectionFieldRead(value ast.Expr, field *types.Var, parameters map[*types.Var]bool) bool {
	selector, ok := value.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	selection := a.evidence.selections[selector]
	if selection == nil || selection.Kind() != types.FieldVal || selection.Indirect() ||
		len(selection.Index()) != 1 {
		return false
	}
	read, ok := selection.Obj().(*types.Var)
	if !ok || !read.IsField() || !a.evidence.resolved(selector) {
		return false
	}
	base := a.objectOf(selector.X)
	if base == nil || !parameters[base] {
		return false
	}
	// projectionParameters already checked every parameter, so the base is
	// either a local fixed-cost named struct or a fixed descriptor. Only the
	// former yields a struct here, which keeps a pointer parameter out.
	structure, ok := underlyingOf(base.Type()).(*types.Struct)
	if !ok {
		return false
	}
	pos := selection.Index()[0]
	if pos < 0 || pos >= structure.NumFields() || structure.Field(pos) != read ||
		!types.Identical(read.Type(), field.Type()) {
		return false
	}
	return true
}

// Each target receives its own evidence and reason for the same conditional
// cost. The positional literal carries no key and omits no field, so its
// evidence says declaration order and claims neither an explicit key nor a
// zero value. A method copies its receiver pointer without following it.
// An empty map literal joins the value enumeration as one initialization of
// zero entries, and a count above zero adds a second assumption beside the
// storage one for the constant work each such initialization is charged.
func structConstructorCost(positional, method bool, emptyMaps int, reason string) classification {
	elements := "every element names one direct field of the type by an explicit key"
	shape := "one struct literal"
	if positional {
		elements = "every element supplies one direct field of the type in declaration order"
		shape = "one positional struct literal"
	}
	sources := "one of the parameters of the field's exact type"
	if method {
		sources = "one of the parameters, or the receiver, of the field's exact type"
	}
	values := sources + ", a basic literal or a signed integer literal of a non-interface field, or the predeclared true or false"
	if emptyMaps > 0 {
		values = sources + ", a basic literal or a signed integer literal of a non-interface field, " +
			"the predeclared true or false, or one explicit empty map literal of the field's own type"
	}
	evidence := []string{
		"the entire body is one return of the address of " + shape + " and performs no other work",
		elements + ", and every value is " + values,
	}
	if emptyMaps > 0 {
		evidence = append(evidence, "the source fixes the number of empty map literals, each one "+
			"initializes zero entries and performs no insertion, and each initialization is charged "+
			"the constant cost this proof assumes")
	}
	if method {
		evidence = append(evidence, "the literal stores the receiver as one value of the field's own type, "+
			"a copy that follows none of the data that value names")
	}
	if !positional {
		evidence = append(evidence, "a field the literal does not name keeps its zero value, which the same fixed initialization writes")
	}
	// The storage assumption is the constructor's alone. An admitted empty map
	// literal adds one of its own, so the two wordings stay independent.
	assumptions := []string{constructorStorageAssumption}
	if emptyMaps > 0 {
		assumptions = append(assumptions, constructorEmptyMapAssumption)
	}
	return conditionalConstant(append(evidence,
		"the type fixes how many fields there are, and every field is a fixed-size scalar or descriptor, so the literal performs a fixed number of copies and traverses none of the data a field refers to",
		"the result is one fixed-size pointer, so the return copies one pointer and does not copy the pointed-to value",
	), assumptions, reason)
}

// The time bound covers the by-value result and all its inputs. The positional
// literal claims no omitted field, so the zero-value clause is the keyed
// proof's alone. An admitted empty slice literal adds the clause that words its
// fixed cost and extends the enumeration of value sources, and a proof whose
// literal holds none keeps the evidence it already carried.
func structProjectionCost(positional, emptySlices bool, reason string) classification {
	sources := "a parameter, a direct field of a struct parameter, a basic literal, a signed integer literal or a boolean constant"
	if emptySlices {
		sources = "a parameter, a direct field of a struct parameter, a basic literal, a signed integer " +
			"literal, a boolean constant or one explicit empty slice literal of the field's own type"
	}
	elements := "each explicit key selects one direct field initialized from " + sources
	shape := "keyed"
	if positional {
		elements = "each element supplies one direct field in declaration order, initialized from " + sources
		shape = "positional"
	}
	evidence := []string{
		"the function returns a single " + shape + " literal and performs no other work",
		"passing the parameters by value copies a fixed number of scalars and descriptors",
		elements,
	}
	if emptySlices {
		evidence = append(evidence, "each explicit empty slice literal initializes zero elements, writes "+
			"one fixed-size descriptor and performs no element work, so its cost is fixed and independent "+
			"of every input")
	}
	if !positional {
		evidence = append(evidence, "each omitted field takes its zero value")
	}
	return constant(append(evidence,
		"initializing and returning this fixed-size struct value makes a fixed number of copies and traverses none of the referenced data",
	), reason)
}

// The pointer form depends on obtaining storage for one value.
// Both forms initialize a fixed number of fields, possibly zero.
func zeroValueCost(pointer bool, reason string) classification {
	evidence := []string{
		"the entire body is one return and performs no other work",
		"the literal supplies no elements, so each field takes its zero value. A fieldless struct needs no field initialization",
		"the type fixes how many fields there are, and every field is a fixed-size scalar or descriptor, " +
			"so the initialization performs a fixed number of zero writes and traverses none of the data a field refers to",
	}
	if pointer {
		return conditionalConstant(append(evidence,
			"the result is one fixed-size pointer, so the return copies one pointer and does not copy the pointed-to value",
		), []string{constructorStorageAssumption}, reason)
	}
	return constant(append(evidence,
		"the return copies the one fixed-size struct value and traverses none of the data it refers to",
	), reason)
}
