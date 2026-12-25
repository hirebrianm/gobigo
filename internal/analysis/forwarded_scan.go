package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"strconv"
)

// indexScanHelpers records only complete traversals proved in their
// defining file. Requiring a direct range excludes forwarding chains.
func (a *analyzer) indexScanHelpers(parsed *ast.File) {
	for _, declaration := range parsed.Decls {
		funcDecl, ok := declaration.(*ast.FuncDecl)
		if !ok || !hasDirectRange(funcDecl.Body) {
			continue
		}
		function, parameter, ok := a.scanDeclaration(funcDecl)
		if !ok {
			continue
		}
		class, ok := a.composeLoop(funcDecl)
		if !ok {
			continue
		}
		if !provedScanTraversal(class, parameter) {
			continue
		}
		a.scanHelpers[function] = true
	}
}

func hasDirectRange(body *ast.BlockStmt) bool {
	if body == nil {
		return false
	}
	for _, statement := range body.List {
		if _, ok := statement.(*ast.RangeStmt); ok {
			return true
		}
	}
	return false
}

// scanDeclaration checks the source spelling and resolved objects for
// both sides of a direct call. Each must have signature func([]int) int.
func (a *analyzer) scanDeclaration(decl *ast.FuncDecl) (*types.Func, *types.Var, bool) {
	function, ok := a.evidence.defs[decl.Name].(*types.Func)
	if !ok || !scalarResult(function) || decl.Type.TypeParams != nil {
		return nil, nil, false
	}
	signature := function.Signature()
	fields, parameters := decl.Type.Params, signature.Params()
	if fields == nil || len(fields.List) != 1 || parameters.Len() != 1 || len(fields.List[0].Names) != 1 {
		return nil, nil, false
	}
	parameter, ok := a.evidence.defs[fields.List[0].Names[0]].(*types.Var)
	if !ok || parameter == nil || parameter != parameters.At(0) {
		return nil, nil, false
	}
	if name := parameter.Name(); name == "" || name == "_" {
		return nil, nil, false
	}
	if !a.plainIntSlice(fields.List[0].Type) || !a.resultIsPlainInt(decl) {
		return nil, nil, false
	}
	return function, parameter, true
}

// provedScanTraversal requires an unconditional bound over the helper's
// own parameter. A conditional traversal cannot certify its caller.
func provedScanTraversal(class classification, parameter *types.Var) bool {
	bound := class.bound
	if !bound.Supported() || bound.Kind != Theta || bound.Growth != GrowthLinear {
		return false
	}
	if bound.Certainty != CertaintyEstablished || len(bound.Assumptions) > 0 {
		return false
	}
	if !hasEvidence(bound.Evidence) {
		return false
	}
	dimension := bound.Dimension
	if dimension.Name != parameter.Name() || dimension.Symbol != dimensionSymbolFor(parameter.Name()) {
		return false
	}
	if dimension.Definition != dimension.Symbol+" = len("+dimension.Name+")" {
		return false
	}
	return bound.Expression == linearExpression(dimension.Symbol)
}

// composeForwardedScan admits a declaration whose whole body is one direct call
// that forwards the caller's slice to a proved helper, or the fixed-count
// accumulation of such calls. Bind the cost to the caller's size.
func (a *analyzer) composeForwardedScan(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil {
		return classification{}, false
	}
	if len(declaration.Body.List) == 1 {
		closing, ok := declaration.Body.List[0].(*ast.ReturnStmt)
		if !ok || len(closing.Results) != 1 {
			return classification{}, false
		}
		call, ok := closing.Results[0].(*ast.CallExpr)
		if !ok {
			return classification{}, false
		}
		callee, parameter, ok := a.forwardedScanCall(declaration, call)
		if !ok {
			return classification{}, false
		}
		class := a.forwardedScanClass(callee.Name(), parameter)
		// The walk visits the return and call after the declaration.
		a.statements[closing] = class
		a.expressions[call] = class
		return class, true
	}
	return a.composeRepeatedScan(declaration)
}

// forwardedScanCall checks one direct call that hands the declaration's own
// slice parameter, unchanged, to a proved helper of the same signature.
func (a *analyzer) forwardedScanCall(declaration *ast.FuncDecl, call *ast.CallExpr) (*types.Func, *types.Var, bool) {
	if len(call.Args) != 1 || call.Ellipsis.IsValid() {
		return nil, nil, false
	}
	ident, ok := call.Fun.(*ast.Ident)
	if !ok {
		return nil, nil, false
	}
	callee, ok := a.evidence.object(ident).(*types.Func)
	if !ok || !a.scanHelpers[callee] {
		return nil, nil, false
	}
	caller, parameter, ok := a.scanDeclaration(declaration)
	if !ok || caller == callee {
		return nil, nil, false
	}
	argument, ok := call.Args[0].(*ast.Ident)
	if !ok {
		return nil, nil, false
	}
	passed, ok := a.evidence.object(argument).(*types.Var)
	if !ok || passed != parameter {
		return nil, nil, false
	}
	// The helper was held to the same signature when it was indexed, so its one
	// parameter is the storage the caller's argument has to match.
	helper := callee.Signature().Params()
	if helper.Len() != 1 || !types.Identical(parameter.Type(), helper.At(0).Type()) {
		return nil, nil, false
	}
	if a.declarationHasProblems(declaration) {
		return nil, nil, false
	}
	return callee, parameter, true
}

// A positive, fixed number of complete scans preserves linear growth. A zero bound
// would skip the scans and cannot support the same conclusion. repeatedScanHeader
// reads the pass count of either accepted header, and everything after it is one
// shared proof: a zeroed accumulator, one addition per pass, one proved scan per pass.
func (a *analyzer) composeRepeatedScan(declaration *ast.FuncDecl) (classification, bool) {
	body := declaration.Body
	if body == nil || len(body.List) != 3 {
		return classification{}, false
	}
	header, ok := a.repeatedScanHeader(body.List[1])
	if !ok {
		return classification{}, false
	}
	accumulator, ok := a.zeroedPrelude(body.List[0], declaration, header.node)
	if !ok || !a.returnsAccumulator(body.List[2], accumulator) {
		return classification{}, false
	}
	if header.body == nil || len(header.body.List) != 1 {
		return classification{}, false
	}
	assign, ok := header.body.List[0].(*ast.AssignStmt)
	if !ok || assign.Tok != token.ADD_ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return classification{}, false
	}
	if a.objectOf(assign.Lhs[0]) != accumulator {
		return classification{}, false
	}
	call, ok := assign.Rhs[0].(*ast.CallExpr)
	if !ok {
		return classification{}, false
	}
	callee, parameter, ok := a.forwardedScanCall(declaration, call)
	if !ok {
		return classification{}, false
	}
	if header.index != nil && (header.index == accumulator || header.index == parameter) {
		return classification{}, false
	}
	if !constantPerExecution(a.classifyStatement(body.List[0])) ||
		!constantPerExecution(a.classifyStatement(body.List[2])) {
		return classification{}, false
	}
	name := callee.Name()
	callClass := a.forwardedScanClass(name, parameter)
	dimension := callClass.bound.Dimension
	iterations := strconv.FormatUint(header.count, 10)
	assignmentClass := linear([]string{
		name + " scans the entire slice " + parameter.Name() + " once",
		"adding the result to the accumulator takes constant time",
	}, dimension, "one execution includes one scan and one fixed-width addition")
	loopClass := linear(header.evidence(name, parameter.Name(), iterations), dimension,
		"the loop performs one complete scan per iteration and the iteration count is fixed")
	declarationClass := linear([]string{
		"the fixed number of full scans by " + name + " is " + iterations,
		"each scan visits every element of " + parameter.Name() + " once",
		"initialization, loop control, fixed-width additions and return add only constant work",
	}, dimension, "a fixed positive number of scans costs Θ(1 + "+dimension.Symbol+
		") per invocation where "+dimension.Definition)
	// The for and range rules would reach this loop after the declaration and find a body
	// whose scan is not constant per entry, so they would report no bound at all. Record
	// the loop's own result here, before that walk, and the walk keeps it.
	a.statements[header.node] = loopClass
	a.statements[assign] = assignmentClass
	a.expressions[call] = callClass
	return declarationClass, true
}

// repeatedScanHeader is one fixed, positive pass count read from a repeated scan's
// loop header, together with the loop's own node and body. The index is the counted
// spelling's fresh counter and stays nil for a bare integer range, which declares none.
type repeatedScanHeader struct {
	node  ast.Stmt
	body  *ast.BlockStmt
	count uint64
	index *types.Var
}

// repeatedScanHeader reads the pass count of one repeated scan from either accepted
// spelling of the header. The counted form has to declare a fresh index that starts at
// zero, advances by one and is compared strictly against its limit, and the limit has
// to convert to that index's type. The bare form ranges over a literal spelled as an
// integer, with no key and no value, and the checker resolves such a literal to plain
// int only when it fits, so an overflowing constant stays untyped and is refused here.
// A named constant, a negative, a dynamic bound, a rune or float spelling and zero
// admit nothing.
func (a *analyzer) repeatedScanHeader(statement ast.Stmt) (repeatedScanHeader, bool) {
	switch loop := statement.(type) {
	case *ast.ForStmt:
		index, bound, ok := a.strictLoopHeader(loop)
		if !ok || !a.fixedCountBound(bound, index) {
			return repeatedScanHeader{}, false
		}
		literal, ok := bound.(*ast.BasicLit)
		if !ok {
			return repeatedScanHeader{}, false
		}
		count, ok := repeatedScanCount(literal)
		if !ok {
			return repeatedScanHeader{}, false
		}
		return repeatedScanHeader{node: loop, body: loop.Body, count: count, index: index}, true
	case *ast.RangeStmt:
		literal, ok := loop.X.(*ast.BasicLit)
		if !ok || literal.Kind != token.INT || loop.Key != nil || loop.Value != nil ||
			!isInt(a.evidence.typeOf(literal)) {
			return repeatedScanHeader{}, false
		}
		count, ok := repeatedScanCount(literal)
		if !ok {
			return repeatedScanHeader{}, false
		}
		return repeatedScanHeader{node: loop, body: loop.Body, count: count}, true
	}
	return repeatedScanHeader{}, false
}

// repeatedScanCount reads one positive count out of an integer literal in any of Go's
// integer spellings, bases and separators included. A literal that does not parse names
// no count at all, and a zero count would skip the scans, so neither admits anything.
func repeatedScanCount(literal *ast.BasicLit) (uint64, bool) {
	count, err := strconv.ParseUint(literal.Value, 0, 64)
	if err != nil || count == 0 {
		return 0, false
	}
	return count, true
}

// evidence states the header's own fact, the only part of the proof that differs
// between the two spellings: a counted loop declares an index that advances by one, and
// a bare integer range declares none. The remaining clauses are shared, because both
// headers hand the same slice to the same helper. That hand-off fixes the length and
// nothing about the elements, which an eligible helper may still store into, so neither
// header may claim the contents stay as they were.
func (header repeatedScanHeader) evidence(name, parameter, iterations string) []string {
	fact := "the index starts at zero and advances by one up to the exclusive limit " + iterations
	if header.index == nil {
		fact = "the header states a fixed count of " + iterations + " iterations and declares no index"
	}
	return []string{
		fact,
		"each iteration hands the caller's slice " + parameter + " to " + name +
			", which fixes its length while a helper may still store into its elements",
		"the loop control and addition take constant time per iteration",
	}
}

// forwardedScanClass states one forwarded scan's cost in the caller's own size:
// the slice parameter as one fresh size symbol.
func (a *analyzer) forwardedScanClass(name string, parameter *types.Var) classification {
	symbol := dimensionSymbolFor(parameter.Name())
	dimension := Dimension{
		Name:       parameter.Name(),
		Symbol:     symbol,
		Definition: symbol + " = len(" + parameter.Name() + ")",
	}
	evidence := []string{
		"the call resolves to " + name + " in " + a.calleeScope(),
		"the argument " + parameter.Name() + " is the caller's own slice parameter, and passing it copies " +
			"one slice descriptor and preserves its length",
		name + " completes one linear traversal, and its cost includes that traversal once",
	}
	reason := "the invocation forwards " + parameter.Name() + " to " + name + ", which completes one linear " +
		"traversal, so the whole call costs Θ(1 + " + dimension.Symbol + ") where " + dimension.Definition
	return linear(evidence, dimension, reason)
}
