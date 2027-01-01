package analysis

import (
	"go/ast"
	"go/types"
)

// A direct one-hop method forward hands the caller's own receiver, and possibly
// scalar arguments, to one same-package method the rules already proved for its
// whole declaration, and returns the result it produces:
//
//	func Parsed() bool { return CommandLine.Parsed() }
//
// The callee is never re-proved here and the chain never grows: the shared method
// index holds one whole-declaration Θ(1) bound per proved method, and the wrapper
// mirrors the callee's certainty exactly, so an established callee states an
// established bound and a conditional one carries exactly the assumptions the
// callee's own bound carries. The receiver is one variable the caller holds whose
// type is identical to the callee's, the arguments are resolved scalars with
// established constant evaluation, and the result is one fixed-width scalar or one
// string the return copies back by its width or as a descriptor. Every other shape
// is refused and the caller keeps the bound the ordinary rules give it. Nothing
// here claims a traversal, a storage record or a budget certification.
func (a *analyzer) composeMethodForward(declaration *ast.FuncDecl) (classification, bool) {
	forward, ok := a.methodForward(declaration)
	if !ok {
		return classification{}, false
	}
	name := methodName(forward.callee)
	assumptions := forward.proof.assumptions
	// Each target gets its own classification, so no evidence slice, assumption
	// slice or reason is shared between the declaration, the return and the call.
	classify := func(clause, reason string) classification {
		evidence := a.methodForwardEvidence(forward, name, clause)
		if len(assumptions) == 0 {
			return constant(evidence, reason)
		}
		return conditionalConstant(evidence, appendAssumptions(nil, assumptions...), reason)
	}
	class := classify("the declaration hands the receiver and the arguments over to one proved method and "+
		"performs no other work",
		"the declaration makes one direct call to the proved method "+name+
			" and returns the result it produces, so each invocation takes Θ(1)")
	// The walk visits the return and the call after the declaration.
	a.statements[forward.closing] = classify("the return copies the one fixed-size result the forwarded call "+
		"produced and performs no other work",
		"the return hands back the fixed-size result the forwarded call produced")
	a.expressions[forward.call] = classify("the forwarded call performs exactly the proved work of the callee "+
		"and no other operation the rules do not already charge a constant to",
		"the call forwards the receiver and the arguments to "+name+", whose own inclusive cost is Θ(1) "+
			"per invocation")
	return class, true
}

// A matched forward: the callee the checker resolved and the shared index holds,
// the caller's sole return, the direct call it holds, the arguments that call
// reads, and the callee's own whole-declaration bound.
type methodForward struct {
	callee         *types.Func
	closing        *ast.ReturnStmt
	call           *ast.CallExpr
	arguments      []ast.Expr
	proof          *classification
	receiverClause string
}

// methodForward matches one direct one-hop forward: a declaration whose entire
// body is one return of one direct call of a method the shared slot index holds
// under one canonical entry with a proved whole-declaration Θ(1) bound, over a
// receiver that is exactly one variable the caller holds. Every other shape is
// refused, including a caller or a callee the source declares twice over, a
// receiver the checker does not hold as one variable, an argument without an
// established constant cost and a declaration the checker reported a problem in.
func (a *analyzer) methodForward(declaration *ast.FuncDecl) (methodForward, bool) {
	if declaration.Body == nil || len(declaration.Body.List) != 1 {
		return methodForward{}, false
	}
	closing, ok := declaration.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return methodForward{}, false
	}
	call, ok := closing.Results[0].(*ast.CallExpr)
	if !ok || call.Ellipsis.IsValid() {
		return methodForward{}, false
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return methodForward{}, false
	}
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || function == nil {
		return methodForward{}, false
	}
	// The declaration's own record is withheld at its entry, and the memo this
	// proof writes for the return and the call is no other place's to withhold.
	if _, valid := a.semanticValidity(declaration); !valid {
		return methodForward{}, false
	}
	signature := function.Signature()
	if signature.TypeParams().Len() != 0 || signature.Variadic() {
		return methodForward{}, false
	}
	results := signature.Results()
	if results.Len() != 1 || results.At(0).Name() != "" {
		return methodForward{}, false
	}
	// Every parameter of the caller is one it holds by value at fixed cost, and a
	// value parameter is copied field by field, so every field the copy carries has
	// to be one the checker accepted.
	for index := 0; index < signature.Params().Len(); index++ {
		parameter := signature.Params().At(index)
		if parameter.Name() == "" || parameter.Name() == "_" {
			return methodForward{}, false
		}
		if !validDescriptorValue(parameter.Type()) && !a.fixedCostStructParameter(parameter.Type(), function) {
			return methodForward{}, false
		}
		if !a.copiedFieldsSound(parameter.Type()) {
			return methodForward{}, false
		}
	}
	// A method caller hands over its own receiver as well. The shared premise holds
	// its slot for exactly this declaration by the time it admits the caller, so a
	// name the source states twice over never reaches this rule. A blank name states
	// no method a call selects, so the premise withholds no blank pair: the blank
	// caller's own slot owes the one claim the premise does not settle for it.
	receiver := signature.Recv()
	if receiver != nil && !a.fixedCostReceiver(declaration, function) {
		return methodForward{}, false
	}
	if receiver != nil && declaration.Name.Name == "_" {
		if entry, unique := a.indexedMethod(receiver, function.Name()); !unique || entry.function != function {
			return methodForward{}, false
		}
	}
	// A value receiver is copied field by field as well.
	if receiver != nil && !a.copiedFieldsSound(receiver.Type()) {
		return methodForward{}, false
	}
	selection := a.evidence.selections[selector]
	if selection == nil || selection.Kind() != types.MethodVal {
		return methodForward{}, false
	}
	callee, ok := selection.Obj().(*types.Func)
	if !ok || callee == function {
		return methodForward{}, false
	}
	calleeSignature := callee.Signature()
	calleeReceiver := calleeSignature.Recv()
	if calleeReceiver == nil || calleeSignature.Variadic() || calleeSignature.TypeParams().Len() != 0 {
		return methodForward{}, false
	}
	// The slot has to hold exactly this declaration with a proved forward bound,
	// whatever copy the checker resolved the name to and whichever file holds the
	// other.
	entry, unique := a.indexedMethod(calleeReceiver, callee.Name())
	if !unique || entry.function != callee || entry.forward == nil {
		return methodForward{}, false
	}
	calleeResults := calleeSignature.Results()
	if calleeResults.Len() != 1 ||
		!types.Identical(types.Unalias(results.At(0).Type()), types.Unalias(calleeResults.At(0).Type())) {
		return methodForward{}, false
	}
	// The receiver is exactly one variable, and the checker has to hold it and the
	// callee's receiver as one type, so no promotion, automatic indirection, alias
	// erasure across types or interface dispatch is in play. A variable the checker
	// reached a diagnostic through states no storage this proof may read.
	variable := a.objectOf(ast.Unparen(selector.X))
	if variable == nil || a.evidence.brokenVariables[variable] {
		return methodForward{}, false
	}
	if !a.evidence.resolved(selector.X) ||
		!types.Identical(types.Unalias(a.evidence.typeOf(selector.X)), types.Unalias(calleeReceiver.Type())) {
		return methodForward{}, false
	}
	// The receiver and the callee's are one type, so the field walk the index pass
	// already ran over the callee covers this side as well.
	receiverClause, ok := a.forwardReceiverClause(variable, selector.X, signature)
	if !ok {
		return methodForward{}, false
	}
	// The arguments meet the same gate every scalar-leaf call meets, so the only
	// assumptions the wrapper can carry are the callee's own. The wrapper forwards a
	// constant-cost call, so it keeps the tight constant the leaf rule's argument
	// gate demands rather than the sum the leaf rule composes.
	calleeName := methodName(callee)
	if _, refused := a.leafCallForm(calleeName, calleeSignature.Params().Len(), call); refused {
		return methodForward{}, false
	}
	for _, argument := range a.classifyCallArguments(call) {
		if !constantPerExecution(argument) {
			return methodForward{}, false
		}
	}
	// An argument reads storage of its own, which need not be anything the callee
	// reaches through the receiver, so it owes the field and dependency walk in its
	// own right.
	gate := a.newForwardGate()
	for _, argument := range call.Args {
		if !gate.expr(argument) {
			return methodForward{}, false
		}
	}
	return methodForward{callee: callee, closing: closing, call: call,
		arguments: call.Args, proof: entry.forward, receiverClause: receiverClause}, true
}

// forwardReceiverClause reports whether the receiver variable is one the caller
// holds itself and words what handing it over costs for that form. A package
// variable is charged for its read alone: its initialization happens during package
// initialization, outside the per-invocation scope.
func (a *analyzer) forwardReceiverClause(variable *types.Var, receiver ast.Expr,
	signature *types.Signature,
) (string, bool) {
	shared := "the receiver " + describe(receiver) + " is "
	own := " by the checker's own object, so no shadowing local, field, promotion, " +
		"ambiguous name or interface dispatch is involved; "
	cost := receiverCopyEvidence(variable.Type())
	switch {
	case variable.Pkg() != nil && variable.Parent() == variable.Pkg().Scope():
		return shared + "the package variable itself by the checker's own object, so the call reads one " +
			"fixed-size value the variable holds, its initialization happens during package initialization, " +
			"outside the per-invocation scope, and nothing traverses the value the variable refers to; " + cost, true
	case holdsParameter(signature, variable):
		return shared + "one of this declaration's own parameters" + own + cost, true
	case signature.Recv() == variable:
		return shared + "this method's own receiver" + own + cost, true
	}
	return "", false
}

// holdsParameter reports whether one variable is one of the signature's own
// parameters, by object identity.
func holdsParameter(signature *types.Signature, variable *types.Var) bool {
	parameters := signature.Params()
	for index := 0; index < parameters.Len(); index++ {
		if parameters.At(index) == variable {
			return true
		}
	}
	return false
}

// forwardGate is the one walk a forward runs over the callee body and over the
// caller's own argument expressions: it refuses a call that is not a built-in the
// checker resolved, a field selection that is not one direct field of the value the
// call reads, and any identifier whose object or type the checker rejected. A
// rejection sticks for the rest of the walk, so a healthy read after a faulty one
// does not restore it, and only the one forward is dropped.
//
// A promoted field path is refused whatever the source looks like. Passing the
// receiver copies the pointer or the value alone and never copies what it points
// at, so the intermediate embedded type is not part of that copy; it is refused
// because a promoted selection reaches the field through embedded types of its
// own, and a walk that judges the selected field alone can hide an invalid
// intermediate embedded type behind a sound final field.
type forwardGate struct {
	analyzer *analyzer
	walk     *descriptorWalk
	sound    bool
}

// newForwardGate opens one walk. It always walks, because a promoted field path is
// refused even where the checker rejected nothing.
func (a *analyzer) newForwardGate() *forwardGate {
	return &forwardGate{
		analyzer: a,
		walk:     &descriptorWalk{seen: map[types.Type]struct{}{}, broken: a.evidence.brokenTypeNames},
		sound:    true,
	}
}

// body walks one declaration body, which has to hold no call but a built-in.
func (g *forwardGate) body(declaration *ast.FuncDecl) bool {
	if declaration.Body == nil {
		return false
	}
	ast.Inspect(declaration.Body, g.visit)
	return g.sound
}

// expr walks one argument expression.
func (g *forwardGate) expr(expression ast.Expr) bool {
	ast.Inspect(expression, g.visit)
	return g.sound
}

func (g *forwardGate) visit(node ast.Node) bool {
	if !g.sound {
		return false
	}
	switch node := node.(type) {
	case *ast.CallExpr:
		callee, ok := ast.Unparen(node.Fun).(*ast.Ident)
		if !ok || !g.analyzer.evidence.resolved(callee) || !g.analyzer.evidence.isBuiltin(callee) {
			g.sound = false
		}
	case *ast.SelectorExpr:
		selection := g.analyzer.evidence.selections[node]
		if selection == nil || selection.Kind() != types.FieldVal {
			return true
		}
		if len(selection.Index()) != 1 || !g.analyzer.forwardFieldSound(g.walk, selection.Obj()) {
			g.sound = false
		}
	case *ast.Ident:
		if !g.analyzer.evidence.resolved(node) {
			return true
		}
		switch stored := g.analyzer.evidence.object(node).(type) {
		case *types.Var:
			g.sound = !g.analyzer.evidence.brokenVariables[stored] && g.typeSound(stored.Type())
		case *types.Const:
			g.sound = !g.analyzer.evidence.brokenConstants[stored] && g.typeSound(stored.Type())
		case *types.TypeName:
			g.sound = len(g.analyzer.evidence.brokenTypeNames) == 0 ||
				!g.analyzer.evidence.brokenTypeNames[stored]
		}
	}
	return g.sound
}

// typeSound reports whether one type reads no name the broken index reaches, and
// owes no walk at all while no name is broken.
func (g *forwardGate) typeSound(typ types.Type) bool {
	return len(g.analyzer.evidence.brokenTypeNames) == 0 || g.walk.valid(typ)
}

// copiedFieldsSound reports whether a by-value copy of one type carries only
// storage the checker accepted. A pointer copies its pointer alone and a type
// outside the struct shapes copies no declared field, so neither owes a walk; a
// struct copies one value per declared field, so every field owes a sound one.
func (a *analyzer) copiedFieldsSound(typ types.Type) bool {
	if len(a.evidence.brokenTypeNames) == 0 && len(a.evidence.brokenVariables) == 0 {
		return true
	}
	stored := types.Unalias(typ)
	if _, isPointer := stored.(*types.Pointer); isPointer {
		return true
	}
	structure, ok := underlyingOf(stored).(*types.Struct)
	if !ok {
		return true
	}
	walk := &descriptorWalk{seen: map[types.Type]struct{}{}, broken: a.evidence.brokenTypeNames}
	for index := 0; index < structure.NumFields(); index++ {
		if !a.forwardFieldSound(walk, structure.Field(index)) {
			return false
		}
	}
	return true
}

// forwardFieldSound reports whether one field is storage the checker accepted. A
// field is refused when the checker reached a diagnostic through it or through a
// name its type spells: the name is read before unaliasing, because unaliasing
// erases the name the source wrote and the underlying type can be sound while the
// name is faulty.
func (a *analyzer) forwardFieldSound(walk *descriptorWalk, object types.Object) bool {
	field, ok := object.(*types.Var)
	if !ok || field == nil || a.evidence.brokenVariables[field] {
		return false
	}
	return len(a.evidence.brokenTypeNames) == 0 || walk.valid(field.Type())
}

// methodForwardEvidence names what one forward's bound rests on: the shape, the
// checker's own resolution, the receiver the call reads, the whole-declaration
// proof the shared index holds for the callee, the arguments and the result the
// call copies back. The closing clause words what this particular target does, and
// each call builds a fresh slice, so the declaration, its return and the call never
// share one.
func (a *analyzer) methodForwardEvidence(forward methodForward, name, clause string) []string {
	resolved := "a method object the package declares as "
	if !a.packageMode {
		resolved = "the method object this file declares as "
	}
	return []string{
		"the entire body is one return and performs no other work",
		"the checker resolved the callee to " + resolved + name + " through the selector's own method selection",
		forward.receiverClause,
		"the callee's own declaration is one bounded guard or one direct field getter the rules already prove " +
			"whole-declaration Θ(1), held in the shared method index under one canonical slot, so this hop " +
			"mirrors that proof and follows no call of its own",
		leafArgumentCost(forward.arguments),
		"the result is one fixed-width scalar or one string, and the return copies that single fixed-size " +
			"value back — a scalar by its width, a string as its descriptor — traversing nothing it names",
		clause,
	}
}

// forwardedCallee settles the one whole-declaration Θ(1) bound a direct one-hop
// forward may mirror for one method. It runs on the declaring file's own analyzer
// from the shared method index pass, after the broken-name index has closed and the
// scalar leaves are indexed. The gate runs before any classification, so this pass
// proves nothing that reads another file's index and memoizes no result the
// ordinary walk would reach differently.
func (a *analyzer) forwardedCallee(declaration *ast.FuncDecl, function *types.Func) *classification {
	// A declaration with no body states one signature and an unknown cost, so it
	// is no callee. Its slot is still claimed, which is what keeps a name the
	// source declares twice over from answering to any method.
	if declaration.Body == nil || a.declarationHasProblems(declaration) {
		return nil
	}
	signature := function.Signature()
	if signature.TypeParams().Len() != 0 || signature.Variadic() || !a.fixedCostReceiver(declaration, function) {
		return nil
	}
	receiver := signature.Recv()
	// One walk over the body settles the storage and the calls together, and it runs
	// before any classification: the receiver's own copy is judged field by field,
	// and the walk then refuses a call that is not a built-in, a promoted field path
	// and any name the checker rejected.
	if !a.copiedFieldsSound(receiver.Type()) || !a.newForwardGate().body(declaration) {
		return nil
	}
	// Both shapes prove a method over a struct receiver with scalar parameters and
	// nothing else: a scalar receiver states the width of a value the call already
	// copies, and a parameter outside the scalar subset admits an implicit
	// conversion the hop never performs.
	named := receiverNamedType(receiver.Type())
	if named == nil {
		return nil
	}
	if _, ok := named.Underlying().(*types.Struct); !ok || !a.scalarParameters(signature.Params()) {
		return nil
	}
	results := signature.Results()
	if results.Len() != 1 || results.At(0).Name() != "" || !cheapResult(results.At(0).Type()) {
		return nil
	}
	// A bounded guard whose condition calls another method states no one-hop bound of
	// its own, and the walk above has already refused that body.
	if class, ok := a.composeGuard(declaration); ok && constantPerEvaluation(class) {
		return &class
	}
	if closing, ok := a.forwardReceiverRead(declaration, receiver); ok {
		if class := a.classifyStatement(closing); constantPerEvaluation(class) {
			return &class
		}
	}
	return nil
}

// forwardReceiverRead reports the one return of one direct read of the callee's own
// receiver field. A read of any other variable — a package variable, a local, a
// parameter — is a getter of something other than the receiver this rule hands
// over, so it states nothing about the value the forward copies.
func (a *analyzer) forwardReceiverRead(declaration *ast.FuncDecl, receiver *types.Var) (*ast.ReturnStmt, bool) {
	if declaration.Body == nil || len(declaration.Body.List) != 1 {
		return nil, false
	}
	closing, ok := declaration.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return nil, false
	}
	named := receiverNamedType(receiver.Type())
	if named == nil {
		return nil, false
	}
	structure, ok := named.Underlying().(*types.Struct)
	if !ok {
		return nil, false
	}
	if _, ok := a.directReceiverField(closing.Results[0], receiver, structure); !ok {
		return nil, false
	}
	return closing, true
}

// cheapResult reports whether one result type is the fixed-width scalar or the one
// string a forward copies back.
func cheapResult(typ types.Type) bool {
	return isFixedWidthScalar(typ) || underlyingOf(typ) == types.Typ[types.String]
}
