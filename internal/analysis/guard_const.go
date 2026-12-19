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
// Each unnamed result must be a fixed-width scalar, a string, or a slice, alone
// or beside the other kinds. A string result is the built-in string or one
// locally defined type whose underlying type it is.
func (a *analyzer) composeGuard(declaration *ast.FuncDecl) (classification, bool) {
	if declaration == nil || declaration.Body == nil {
		return classification{}, false
	}
	list := declaration.Body.List
	prefix, first := guardStart(list)
	if first == nil || a.declarationHasProblems(declaration) {
		return classification{}, false
	}
	slots := a.guardSlots(declaration, first.Cond)
	if len(slots) == 0 {
		return classification{}, false
	}
	// Collect assumptions and evidence across all paths.
	var assumptions []string
	indexed := false
	views := false
	sliceViews := false
	accept := func(part classification) bool {
		if !constantPerEvaluation(part) {
			return false
		}
		assumptions = appendAssumptions(assumptions, part.assumptions...)
		return true
	}
	// Require one expression per result, even when a single call could supply
	// a tuple. The descriptor-copy proof applies only to the declaration.
	acceptReturn := func(statement *ast.ReturnStmt) bool {
		if len(statement.Results) != len(slots) {
			return false
		}
		for position, slot := range slots {
			returned := statement.Results[position]
			switch slot.kind {
			case slotSlice:
				bounds, view, ok := a.guardSliceResult(slot, returned)
				if !ok {
					return false
				}
				assumptions = appendAssumptions(assumptions, bounds...)
				sliceViews = sliceViews || view
			case slotString:
				switch node := ast.Unparen(returned).(type) {
				case *ast.IndexExpr:
					if !a.indexedStringRead(node) || !accept(a.classifyExpr(node.Index)) {
						return false
					}
					indexed = true
				case *ast.SliceExpr:
					if !a.matchesStringSlot(slot, node) {
						return false
					}
					bounds, ok := a.sliceViewLayers(node)
					if !ok {
						return false
					}
					assumptions = appendAssumptions(assumptions, bounds...)
					views = true
				default:
					if !a.stringReturnQualifies(slot, node) {
						return false
					}
				}
			case slotScalar:
				if !accept(a.classifyExpr(returned)) {
					return false
				}
			}
		}
		return true
	}
	for _, decl := range list[:prefix] {
		if !accept(a.classifyStatement(decl)) {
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
			if len(list) != 0 || !acceptReturn(ret) {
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
			if !ok || init.Tok != token.DEFINE || !accept(a.classifyStatement(init)) {
				return classification{}, false
			}
			declared = true
		}
		guarded := guardReturn(branch.Body)
		if guarded == nil || !accept(a.classifyExpr(branch.Cond)) || !acceptReturn(guarded) {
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
		if ret == nil || !acceptReturn(ret) {
			return classification{}, false
		}
		break
	}

	evidence, reason := guardExplanation(declaration.Name.Name, guards, declared, slots)
	if indexed {
		evidence = append(evidence, indexedReadClause)
	}
	if views {
		evidence = append(evidence, substringViewClause)
	}
	if sliceViews {
		evidence = append(evidence, sliceViewClause)
	}
	if len(assumptions) > 0 {
		return conditionalConstant(evidence, assumptions, reason), true
	}
	return constant(evidence, reason), true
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

// guardSlotKind names what one result position accepts on every path.
type guardSlotKind uint8

const (
	slotScalar guardSlotKind = iota
	slotString
	slotSlice
)

// A validated guard result position. A string and a slice slot retain the
// declared type so every path can be checked against the exact type after
// unaliasing.
type guardSlot struct {
	kind guardSlotKind
	typ  types.Type
}

// guardSlots validates every result position and reports the kind each one
// accepts. An unsupported signature returns nil. Check both syntax and type
// identity because a string alias has the same type but a different spelling,
// and a string or slice position keeps the declared type every expression must
// match.
func (a *analyzer) guardSlots(declaration *ast.FuncDecl, condition ast.Expr) []guardSlot {
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok {
		return nil
	}
	signature := function.Signature()
	if signature.Variadic() || signature.TypeParams().Len() != 0 {
		return nil
	}
	if !a.guardReceiverEligible(declaration, function) {
		return nil
	}
	if !a.guardParametersEligible(function, condition) {
		return nil
	}
	results := signature.Results()
	declared := declaration.Type.Results
	if results.Len() == 0 || declared == nil || len(declared.List) != results.Len() {
		return nil
	}
	slots := make([]guardSlot, results.Len())
	for index, field := range declared.List {
		if len(field.Names) != 0 {
			return nil
		}
		result := results.At(index)
		if result.Name() != "" {
			return nil
		}
		// A defined string result keeps its own identity, so both string kinds
		// retain the declared type every expression has to match.
		if a.isPredeclared(field.Type, types.Typ[types.String]) || a.definedString(field.Type, function) != nil {
			slots[index] = guardSlot{kind: slotString, typ: types.Unalias(result.Type())}
			continue
		}
		// The assertion is on the checked type, so a named or aliased slice
		// qualifies and a slice with an invalid component does not.
		if isSliceType(result.Type()) && validDescriptorType(result.Type()) {
			slots[index] = guardSlot{kind: slotSlice, typ: types.Unalias(result.Type())}
			continue
		}
		if a.resultTypeCause(field.Type) != "" {
			return nil
		}
		if !isFixedWidthScalar(result.Type()) {
			return nil
		}
		slots[index] = guardSlot{kind: slotScalar}
	}
	return slots
}

// guardSliceResult checks one slice expression against its declared type.
// Return the assumptions for nil or explicit bounds and flag views for the report.
func (a *analyzer) guardSliceResult(slot guardSlot, returned ast.Expr) (bounds []string, view bool, ok bool) {
	node := ast.Unparen(returned)
	if a.isNilLiteral(node) {
		return []string{nilShadowAssumption}, false, true
	}
	if !a.evidence.resolved(node) ||
		!types.Identical(types.Unalias(a.evidence.typeOf(node)), slot.typ) {
		return nil, false, false
	}
	if slice, isView := node.(*ast.SliceExpr); isView {
		layers, proved := a.sliceViewLayers(slice)
		if !proved {
			return nil, false, false
		}
		return layers, true, true
	}
	return nil, false, a.rootedVariable(node) != nil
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

// guardParametersEligible applies the guard's parameter rules: scalars, slices
// and strings pass in constant time, and any other reference needs a direct nil
// test in the condition.
func (a *analyzer) guardParametersEligible(function *types.Func, condition ast.Expr) bool {
	parameters := function.Signature().Params()
	var tested map[*types.Var]bool
	for index := 0; index < parameters.Len(); index++ {
		parameter := parameters.At(index)
		if name := parameter.Name(); name == "" || name == "_" {
			return false
		}
		if isFixedWidthScalar(parameter.Type()) || isSliceType(parameter.Type()) ||
			underlyingOf(parameter.Type()) == types.Typ[types.String] {
			continue
		}
		if tested == nil {
			tested = a.nilTestedParameters(condition)
		}
		if !nilComparable(parameter.Type()) || !tested[parameter] {
			return false
		}
	}
	return true
}

// indexedReadClause names the extra cost of a string result that reads one
// slice element. It claims no safety for the index.
const indexedReadClause = "each indexed string result includes the cost of computing " +
	"its index and a bounds check"

// Describe the work of forming a view without promising bounds safety.
const substringViewClause = "each substring result does constant work per explicit bound and copies " +
	"one fixed-size descriptor sharing the bytes of an existing string"

// Describe the work of forming a slice view without promising bounds safety
// or anything about what retains the shared storage afterwards.
const sliceViewClause = "each slice view result does constant work per explicit bound and copies " +
	"one fixed-size descriptor sharing the backing data of an existing slice"

// A constant, variable or field can supply a string descriptor directly. A
// variable or a field must carry the exact declared result type; a well-typed
// constant needs no identity check, because the declaration would not compile
// without one.
func (a *analyzer) stringReturnQualifies(slot guardSlot, node ast.Expr) bool {
	if a.fixedStringOperand(node) {
		return true
	}
	return a.rootedVariable(node) != nil && a.matchesStringSlot(slot, node)
}

// matchesStringSlot reports whether one string expression carries the declared
// type of its result slot. A defined string result keeps its own identity, so a
// variable, a field or a view of any other string type does not supply it.
func (a *analyzer) matchesStringSlot(slot guardSlot, node ast.Expr) bool {
	return a.evidence.resolved(node) &&
		types.Identical(types.Unalias(a.evidence.typeOf(node)), slot.typ)
}

// definedString reports the locally defined string type one declared type
// expression spells, or nil when it spells none.
//
// The spelling must be a plain identifier that is not a predeclared name, and
// the checker's own object must denote a non-generic named type of the
// declaration's package whose underlying type is the built-in string. The
// IsAlias test refuses an alias whatever representation go/types uses for it;
// a type parameter, an instantiated generic type, a qualified name and a
// composite spelling are refused as well.
func (a *analyzer) definedString(expr ast.Expr, owner *types.Func) types.Type {
	ident, ok := expr.(*ast.Ident)
	if !ok || types.Universe.Lookup(ident.Name) != nil {
		return nil
	}
	typeName, ok := a.evidence.object(ident).(*types.TypeName)
	if !ok || typeName.IsAlias() {
		return nil
	}
	named, ok := typeName.Type().(*types.Named)
	if !ok || named.Obj() == nil || named.Obj().Pkg() != owner.Pkg() ||
		named.TypeParams().Len() != 0 || named.TypeArgs().Len() != 0 {
		return nil
	}
	if underlyingOf(named) != types.Typ[types.String] {
		return nil
	}
	return named
}

// indexedStringRead reports whether a subscript reads one element of a slice
// whose element is the built-in string itself, reached through a plain variable
// or a verified field path, with a checked integer index. Nothing here says the
// index is in bounds; the caller still requires the cost of the index.
func (a *analyzer) indexedStringRead(index *ast.IndexExpr) bool {
	slice, ok := underlyingOf(a.evidence.typeOf(index.X)).(*types.Slice)
	if !ok || !isBuiltInString(slice.Elem()) || a.rootedVariable(index.X) == nil {
		return false
	}
	return isBuiltInString(a.evidence.typeOf(index)) && isInteger(a.evidence.typeOf(index.Index))
}

// Aliases preserve string identity. Defined types have their own identity.
func isBuiltInString(typ types.Type) bool {
	return typ != nil && types.Identical(types.Unalias(typ), types.Typ[types.String])
}

// Match by variable identity. A test of p.next says nothing about p itself.
func (a *analyzer) nilTestedParameters(condition ast.Expr) map[*types.Var]bool {
	tests := map[*types.Var]bool{}
	ast.Inspect(condition, func(node ast.Node) bool {
		binary, ok := node.(*ast.BinaryExpr)
		if !ok {
			return true
		}
		if operand, isTest := a.nilTestOperand(binary); isTest {
			if variable := a.objectOf(ast.Unparen(operand)); variable != nil {
				tests[variable] = true
			}
		}
		return true
	})
	return tests
}

// Preserve the existing explanations for scalar lists and single strings.
// A list holding a slice shares the mixed shape with its own clause.
func guardExplanation(name string, guards int, declared bool, slots []guardSlot) ([]string, string) {
	switch {
	case len(slots) == 1 && slots[0].kind == slotString:
		return guardStringExplanation(name, guards, declared)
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
