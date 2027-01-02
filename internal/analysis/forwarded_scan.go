package analysis

import (
	"go/ast"
	gobconstant "go/constant"
	"go/token"
	"go/types"
	"strconv"
)

// The pass counts a helper may be indexed with. They are the two shapes the rules
// already prove over one parameter, so nothing here recognizes a body by its syntax.
const (
	scanPassesOnce  = 1
	scanPassesTwice = 2
)

// scanHelper is what the index records about one helper: how many complete
// traversals of one of its parameters the rules proved, and which of the two shapes
// that parameter belongs to. The two shapes have disjoint arities and signatures, so
// one key never carries both.
type scanHelper struct {
	// passes counts the complete traversals: one for a single range and two for a
	// proved pair over the same parameter.
	passes int
	// seeded marks the func(uint64, []byte) uint64 shape, whose traversed parameter is
	// the second and whose first is the seed a caller hands over.
	seeded bool
}

// indexScanHelpers records only complete traversals proved in their
// defining file. Requiring a direct range excludes forwarding chains.
//
// The count is the traversals the proved body makes over the helper's own parameter.
// Each shape is tried on its own, so a third traversal, a reslice between the two, a
// helper that forwards or a body the rules cannot prove leaves the helper unindexed.
//
// The same pass over the file's own declarations records the constants a seeded forward
// may read a seed from, so neither index needs a tree walk of its own at proof time.
func (a *analyzer) indexScanHelpers(parsed *ast.File) {
	for _, declaration := range parsed.Decls {
		if general, ok := declaration.(*ast.GenDecl); ok {
			a.indexLiteralSeeds(general)
			continue
		}
		funcDecl, ok := declaration.(*ast.FuncDecl)
		if !ok || !hasDirectRange(funcDecl.Body) {
			continue
		}
		// Helper evidence is no evidence until the shared semantic premise passes: a
		// helper the premise refuses traverses no parameter a caller may charge, so
		// the index holds no entry for it, seeded or plain, whatever its body looks
		// like. The proofs below read their own callers' premise.
		if _, valid := a.semanticValidity(funcDecl); !valid {
			continue
		}
		function, parameter, ok := a.scanDeclaration(funcDecl)
		if !ok {
			a.indexSeededScanHelper(funcDecl)
			continue
		}
		passes := 0
		if class, ok := a.composeLoop(funcDecl); ok && provedScanTraversal(class, parameter) {
			passes = scanPassesOnce
		} else if class, ok := a.composeSequentialRanges(funcDecl); ok && provedScanTraversal(class, parameter) {
			passes = scanPassesTwice
		}
		if passes > 0 {
			a.scanHelpers[function] = scanHelper{passes: passes}
		}
	}
}

// indexLiteralSeeds records the package constants whose own declaration states one
// directly written integer literal, so a seeded forward can read the seed's provenance
// off that declaration.
//
// Only a package-level const spec of one name and one integer literal value enters the
// index, and an explicit type has to spell the predeclared uint64 plainly. Everything
// else states no literal of its own: a spec that repeats the value list of an earlier
// one inherits it, a computed value, a conversion, a float, a rune or a string states
// something the rules would have to evaluate, and a type spelled through an alias or a
// name states a type the source did not write. The entry is keyed by the checker's own
// constant object, so a name resolved elsewhere in the selection reads the same entry,
// and the value gate stays with the reader.
func (a *analyzer) indexLiteralSeeds(declaration *ast.GenDecl) {
	if declaration.Tok != token.CONST {
		return
	}
	for _, spec := range declaration.Specs {
		field, ok := spec.(*ast.ValueSpec)
		if !ok || len(field.Names) != 1 || len(field.Values) != 1 {
			continue
		}
		literal, ok := field.Values[0].(*ast.BasicLit)
		if !ok || literal.Kind != token.INT {
			continue
		}
		if field.Type != nil && !a.isPredeclared(field.Type, types.Typ[types.Uint64]) {
			continue
		}
		konst, ok := a.evidence.defs[field.Names[0]].(*types.Const)
		if !ok {
			continue
		}
		a.literalSeeds[konst] = true
	}
}

// indexSeededScanHelper records one byte scan whose traversed parameter is the
// helper's second. Only the single-traversal proof indexes it: the two-traversal shape
// belongs to the pair of ranges over one []int parameter, and a seed adds nothing to a
// second pass. The same proved-traversal gate holds either way, so a conditional pass
// leaves the helper unindexed here too.
func (a *analyzer) indexSeededScanHelper(funcDecl *ast.FuncDecl) {
	function, parameter, ok := a.seededScanDeclaration(funcDecl)
	if !ok {
		return
	}
	if class, ok := a.composeLoop(funcDecl); ok && provedScanTraversal(class, parameter) {
		a.scanHelpers[function] = scanHelper{passes: scanPassesOnce, seeded: true}
	}
}

// seededScanDeclaration checks the source spelling and resolved objects of one byte
// scan a caller may hand a seed to: a free function of one plain uint64 seed and one
// plain []byte slice with one unnamed plain uint64 result. It returns the second
// parameter, the one the traversal has to be proved over.
func (a *analyzer) seededScanDeclaration(decl *ast.FuncDecl) (*types.Func, *types.Var, bool) {
	function, ok := a.evidence.defs[decl.Name].(*types.Func)
	if !ok || !scalarResult(function) || decl.Type.TypeParams != nil {
		return nil, nil, false
	}
	signature := function.Signature()
	fields, parameters := decl.Type.Params, signature.Params()
	if fields == nil || len(fields.List) != 2 || parameters.Len() != 2 || signature.Results().Len() != 1 ||
		len(fields.List[0].Names) != 1 || len(fields.List[1].Names) != 1 {
		return nil, nil, false
	}
	// A variadic parameter, a generic and a method are already outside scalarResult.
	if !a.isPredeclared(fields.List[0].Type, types.Typ[types.Uint64]) ||
		!a.isPlainByteSlice(fields.List[1].Type) || !a.resultIsPredeclaredUint64(decl) {
		return nil, nil, false
	}
	seed, ok := a.evidence.defs[fields.List[0].Names[0]].(*types.Var)
	if !ok || seed == nil || seed != parameters.At(0) || !types.Identical(seed.Type(), types.Typ[types.Uint64]) {
		return nil, nil, false
	}
	parameter, ok := a.evidence.defs[fields.List[1].Names[0]].(*types.Var)
	if !ok || parameter == nil || parameter != parameters.At(1) || seed == parameter {
		return nil, nil, false
	}
	for _, named := range []*types.Var{seed, parameter} {
		if name := named.Name(); name == "" || name == "_" {
			return nil, nil, false
		}
	}
	return function, parameter, true
}

// resultIsPredeclaredUint64 reports whether a declaration hands back exactly one
// unnamed result written as the predeclared uint64.
func (a *analyzer) resultIsPredeclaredUint64(declaration *ast.FuncDecl) bool {
	results := declaration.Type.Results
	if results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 {
		return false
	}
	return a.isPredeclared(results.List[0].Type, types.Typ[types.Uint64])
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
// own parameter. A conditional traversal cannot certify its caller. Either proved
// shape has to pass this same gate.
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

// scanHelperForward settles one direct call of a proved scan helper as a forward of
// one of the caller's own parameters, and reports the helper, that parameter and the
// complete traversals the helper proved over it.
//
// This is the one derivation of that question. The composition, the whole-body
// forwarded-scan rule and the repeated scan's addend all read it here, so those routes
// never state two bounds for one call. The helper was indexed with the signature
// func([]int) int, so its one parameter is the storage the argument has to match by
// identity and by type; the argument has to denote, by the checker's own object, a
// plain []int parameter of the free declaration that lexically holds the call; that
// declaration has to pass the shared semantic premise; and nothing in it may rewrite
// that parameter, so the length the bound states is the length the call sees. A
// method, a generic, a closure, a reslice, a different slice and a self-call each
// refuse.
//
// The rules that read their parameter off the shape of their own body — the sum, the
// scan loop and the guard — name it themselves and read scanHelperCall instead.
func (a *analyzer) scanHelperForward(call *ast.CallExpr) (*types.Func, *types.Var, int, bool) {
	if len(call.Args) != 1 {
		return nil, nil, 0, false
	}
	ident, ok := call.Fun.(*ast.Ident)
	if !ok {
		return nil, nil, 0, false
	}
	callee, ok := a.evidence.object(ident).(*types.Func)
	if !ok {
		return nil, nil, 0, false
	}
	caller, parameter, field, ok := a.enclosingScanParameter(call, call.Args[0])
	if !ok || caller == callee {
		return nil, nil, 0, false
	}
	passes := a.scanHelperTraversals(callee, call, parameter)
	if passes == 0 || !a.plainIntSlice(field.Type) {
		return nil, nil, 0, false
	}
	return callee, parameter, passes, true
}

// classifyScanHelperCall composes one direct call of a proved scan helper into the
// cost of the expression that holds it, wherever the call sits, in the caller's own
// size.
//
// The call carries the identity of that size too, so an enclosing straight-line
// operation reads which object the length belongs to off the classification and never
// off the symbol the single size happens to be rendered in.
func (a *analyzer) classifyScanHelperCall(call *ast.CallExpr) (classification, bool) {
	callee, parameter, passes, ok := a.scanHelperForward(call)
	if !ok {
		return classification{}, false
	}
	return a.forwardedScanClass(callee.Name(), a.scanSizeOf(parameter), passes), true
}

// scanSizeOf states one proved scan's input size over a slice parameter, beside the
// typed identity of the object whose length that size counts.
func (a *analyzer) scanSizeOf(parameter *types.Var) scanSize {
	return scanSize{parameter: parameter, dimension: scanDimension(parameter)}
}

// enclosingScanParameter resolves the argument of one call to a plain []int
// parameter of the free declaration that lexically holds it, and reports that
// declaration, the parameter object and the source field that spells it.
//
// The parameter is read off the checker's own definitions of the declaration's
// parameter names, so a local that hides the name, a field, a package variable and a
// reslice all state no parameter. A closure is refused rather than read through: the
// composition charges a call once, where it runs, and the declaration that holds the
// call is what states the size. The shared semantic premise is read here too, so a
// declaration it refuses publishes no bound for anything inside it.
func (a *analyzer) enclosingScanParameter(call *ast.CallExpr,
	argument ast.Expr,
) (*types.Func, *types.Var, *ast.Field, bool) {
	passed := a.objectOf(argument)
	if passed == nil {
		return nil, nil, nil, false
	}
	discovered := a.nodes[call]
	if discovered == nil || discovered.Func == nil {
		return nil, nil, nil, false
	}
	declaration, ok := discovered.Func.Node.(*ast.FuncDecl)
	if !ok || declaration.Type.TypeParams != nil || declaration.Body == nil {
		return nil, nil, nil, false
	}
	caller, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || caller.Signature().Recv() != nil {
		return nil, nil, nil, false
	}
	if _, valid := a.semanticValidity(declaration); !valid {
		return nil, nil, nil, false
	}
	if !a.parameterUntouched(declaration, passed) {
		return nil, nil, nil, false
	}
	fields := declaration.Type.Params
	if fields == nil {
		return nil, nil, nil, false
	}
	for _, field := range fields.List {
		for _, name := range field.Names {
			if a.evidence.defs[name] == passed {
				return caller, passed, field, true
			}
		}
	}
	return nil, nil, nil, false
}

// parameterUntouched reports whether a declaration never stores into one of its own
// parameters and never takes the address of one, anywhere in its body, nested function
// literals included.
//
// A scan bound is stated in the length the parameter held at function entry, and that
// is the length the call sees only while nothing rewrote that descriptor. A store, a
// swap, a `range` header in the assignment form or an address of the parameter can
// change what a later read of it hands over, so the composition refuses rather than
// claim a length it cannot hold.
//
// Every target is read through unparen, so `(x) = y` and `&(x)` are the stores they
// spell, and every object is compared by the checker's own identity, so a short
// variable declaration in an inner scope and a `range` value header state a different
// object and cost the parameter nothing. Element stores are not read here: they leave
// the descriptor alone, and the scan states the length and never the elements.
func (a *analyzer) parameterUntouched(declaration *ast.FuncDecl, parameter *types.Var) bool {
	return !a.rewrittenParameters(declaration)[parameter]
}

// rewrittenParameters settles, once per declaration, which objects its body stores
// into or takes the address of.
func (a *analyzer) rewrittenParameters(declaration *ast.FuncDecl) map[*types.Var]bool {
	if rewritten, settled := a.rewritten[declaration]; settled {
		return rewritten
	}
	rewritten := map[*types.Var]bool{}
	record := func(target ast.Expr) {
		if variable := a.objectOf(ast.Unparen(target)); variable != nil {
			rewritten[variable] = true
		}
	}
	ast.Inspect(declaration.Body, func(node ast.Node) bool {
		switch stmt := node.(type) {
		case *ast.AssignStmt:
			for _, lhs := range stmt.Lhs {
				record(lhs)
			}
		case *ast.RangeStmt:
			// Only the assignment form of a header stores into an existing object;
			// the define form declares fresh ones the identity test separates.
			record(stmt.Key)
			record(stmt.Value)
		case *ast.UnaryExpr:
			if stmt.Op == token.AND {
				record(stmt.X)
			}
		}
		return true
	})
	a.rewritten[declaration] = rewritten
	return rewritten
}

// composeForwardedScan admits a declaration whose whole body is one direct call
// that forwards the caller's slice to a proved helper, the sum of two such calls,
// or the fixed-count accumulation of such calls. Bind the cost to the caller's
// size. A helper proved over two passes keeps the same bound and differs only in
// wording.
func (a *analyzer) composeForwardedScan(declaration *ast.FuncDecl) (classification, bool) {
	if declaration.Body == nil {
		return classification{}, false
	}
	if len(declaration.Body.List) == 1 {
		closing, ok := declaration.Body.List[0].(*ast.ReturnStmt)
		if !ok || len(closing.Results) != 1 {
			return classification{}, false
		}
		// The sum reads this body as one forwarded call with a second call added to it,
		// so it is tried first and the single call below never sees an addition.
		if sum, ok := a.composeScanSum(declaration, closing); ok {
			return sum, true
		}
		call, ok := closing.Results[0].(*ast.CallExpr)
		if !ok {
			return classification{}, false
		}
		// Only the one shape the index reads publishes a forward, so the call takes the
		// composition's own derivation and the declaration, the return and the call
		// state that one bound in the caller's size.
		if _, _, shaped := a.scanDeclaration(declaration); shaped {
			if class, ok := a.classifyScanHelperCall(call); ok {
				// The walk visits the return and call after the declaration.
				a.statements[closing] = class
				a.expressions[call] = class
				return class, true
			}
		}
		// The seeded shape carries its own gates on both sides and its own arity,
		// so it is tried only where the one-parameter rule has refused this call.
		if class, ok := a.composeSeededScanForward(declaration, closing, call); ok {
			return class, true
		}
		return classification{}, false
	}
	return a.composeRepeatedScan(declaration)
}

// composeSeededScanForward admits one return of one direct call that hands a constant
// seed and the caller's own byte slice, unchanged, to a proved byte scan. The seed is
// one fixed-width value the helper would read anyway, so the caller states the same
// Θ(1 + symbol) the one-parameter rule states, over the caller's own parameter and
// never over the helper's seed. Nothing here claims anything about the elements the
// scan traverses, about the value the seed holds or about the numeric result.
func (a *analyzer) composeSeededScanForward(declaration *ast.FuncDecl, closing *ast.ReturnStmt,
	call *ast.CallExpr,
) (classification, bool) {
	callee, parameter, ok := a.seededScanCall(declaration, call)
	if !ok {
		return classification{}, false
	}
	class := a.seededScanClass(callee.Name(), call.Args[0], a.scanSizeOf(parameter))
	// The walk visits the return and call after the declaration.
	a.statements[closing] = class
	a.expressions[call] = class
	return class, true
}

// seededScanCaller checks one declaration that may forward its own slice to a proved
// byte scan: a free function of one named plain []byte parameter and one unnamed plain
// uint64 result. A method, a generic, a variadic and a blank name each name no slice
// the rules read here.
func (a *analyzer) seededScanCaller(declaration *ast.FuncDecl) (*types.Func, *types.Var, bool) {
	function, ok := a.evidence.defs[declaration.Name].(*types.Func)
	if !ok || !scalarResult(function) || declaration.Type.TypeParams != nil {
		return nil, nil, false
	}
	fields, parameters := declaration.Type.Params, function.Signature().Params()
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
	if !a.isPlainByteSlice(fields.List[0].Type) || !a.resultIsPredeclaredUint64(declaration) {
		return nil, nil, false
	}
	return function, parameter, true
}

// seededScanCall checks one direct call that hands a constant seed and the
// declaration's own slice parameter, unchanged, to a proved byte scan, and reports the
// helper and the parameter it traverses. The helper was held to the signature
// func(uint64, []byte) uint64 when it was indexed, so its second parameter is the
// storage the argument has to match by identity and type, and its first is the seed
// the argument has to be a constant for. An ellipsis is refused outright, as it is for
// the one-parameter rule, because that signature is not variadic: Go spreads a slice
// only into a variadic parameter's own rest, so `helper(seed, line...)` against this
// signature is source the compiler rejects rather than one valid call this proof could
// read differently.
func (a *analyzer) seededScanCall(declaration *ast.FuncDecl,
	call *ast.CallExpr,
) (*types.Func, *types.Var, bool) {
	caller, parameter, ok := a.seededScanCaller(declaration)
	if !ok || len(call.Args) != 2 || call.Ellipsis.IsValid() {
		return nil, nil, false
	}
	ident, ok := call.Fun.(*ast.Ident)
	if !ok {
		return nil, nil, false
	}
	callee, ok := a.evidence.object(ident).(*types.Func)
	if !ok {
		return nil, nil, false
	}
	helper := a.scanHelpers[callee]
	if !helper.seeded || helper.passes != scanPassesOnce || caller == callee {
		return nil, nil, false
	}
	argument, ok := call.Args[1].(*ast.Ident)
	if !ok {
		return nil, nil, false
	}
	passed, ok := a.evidence.object(argument).(*types.Var)
	if !ok || passed != parameter {
		return nil, nil, false
	}
	signature := callee.Signature().Params()
	if signature.Len() != 2 || !types.Identical(parameter.Type(), signature.At(1).Type()) {
		return nil, nil, false
	}
	if !a.seedConstant(call.Args[0]) {
		return nil, nil, false
	}
	// The declaration's own record is withheld at its entry. This keeps the local
	// records the proof writes from inheriting a bound the premise refuses.
	if _, valid := a.semanticValidity(declaration); !valid {
		return nil, nil, false
	}
	return callee, parameter, true
}

// seedConstant reports whether one argument is a seed the rules can charge as constant
// work: an integer literal, or one package constant whose own declaration writes an
// integer literal directly, optionally behind a plainly spelled predeclared uint64, and
// whose value the checker resolved to an exact value that fits uint64.
//
// The provenance is read off the constant's declaration and not off the value the
// checker recovered for it. A recovered value says nothing about what produced it: a
// constant spelled `const seed uint64 = other`, `const seed = uint64(other)` or
// `const seed = other + 1` holds the very same usable uint64 value as one written from
// a literal, so the checker's own record cannot tell a seed the source states from one
// it inherited, converted, computed or derived from a declaration the checker rejected.
// Only the declaration's own spelling separates them, so the index that records it is
// what admits an identifier here.
//
// The value is then read by identity and by its own exactness, never by its spelling or
// by any diagnostic prose, so a clean constant that shares a name with a faulty one
// still states its seed. A variable, a call, a computed expression, a constant the
// checker reached a diagnostic through and a value too large for uint64 all name no
// fixed-width seed the rules can charge. So does a constant whose declaration states no
// literal of its own, however sound every name it reads happens to be.
func (a *analyzer) seedConstant(seed ast.Expr) bool {
	if !types.Identical(a.evidence.typeOf(seed), types.Typ[types.Uint64]) {
		return false
	}
	switch expr := seed.(type) {
	case *ast.BasicLit:
		if expr.Kind != token.INT {
			return false
		}
	case *ast.Ident:
		konst, ok := a.evidence.object(expr).(*types.Const)
		if !ok || a.evidence.brokenConstants[konst] || !a.literalSeeds[konst] {
			return false
		}
		// The checker records the argument's own type and value after the conversion
		// to the parameter, so a float constant that happens to hold a whole number
		// reads as an integer there. The declaration states which one it is, and the
		// index read it before any unaliasing, so this stays the backstop that keeps a
		// non-integer constant out however its value was recovered.
		basic, ok := konst.Type().(*types.Basic)
		if !ok || basic.Info()&types.IsInteger == 0 {
			return false
		}
	default:
		return false
	}
	value := a.evidence.types[seed].Value
	if value == nil || value.Kind() != gobconstant.Int {
		return false
	}
	_, exact := gobconstant.Uint64Val(value)
	return exact
}

// seededScanClass states the cost of one seeded forward in the caller's own size.
func (a *analyzer) seededScanClass(name string, seed ast.Expr, size scanSize) classification {
	dimension := size.dimension
	evidence := []string{
		"the call resolves to " + name + " in " + a.calleeScope(),
		"the second argument " + dimension.Name + " is the caller's own slice parameter, and passing it copies " +
			"one slice descriptor and preserves its length",
		"the first argument " + describe(seed) + " is a constant the checker resolved to one uint64 value, and " +
			"handed over by value it is an established unconditional Θ(1) operation",
		forwardedScanEvidence(name, scanPassesOnce),
		"a call pays its setup even when the slice it is handed is nil or empty, so an empty " +
			dimension.Name + " still pays that setup and one traversal of nothing",
	}
	reason := "the invocation hands " + describe(seed) + " over by value and forwards " + dimension.Name +
		" to " + name + ", which " + forwardedScanPasses(scanPassesOnce) + ", so the whole call costs Θ(1 + " +
		dimension.Symbol + ") where " + dimension.Definition
	class := linear(evidence, dimension, reason)
	class.sizes = []scanSize{size}
	return class
}

// scanHelperCall checks one direct call to a proved scan helper whose one
// argument denotes the given parameter of the caller, unchanged, and reports the
// helper and how many complete traversals it proved.
func (a *analyzer) scanHelperCall(declaration *ast.FuncDecl,
	call *ast.CallExpr, parameter *types.Var,
) (*types.Func, int, bool) {
	ident, ok := call.Fun.(*ast.Ident)
	if !ok {
		return nil, 0, false
	}
	callee, ok := a.evidence.object(ident).(*types.Func)
	if !ok {
		return nil, 0, false
	}
	passes := a.scanHelperTraversals(callee, call, parameter)
	if passes == 0 {
		return nil, 0, false
	}
	// The caller's own record is withheld at its entry. This keeps the local records
	// the proof writes from inheriting a bound the premise refuses.
	if _, valid := a.semanticValidity(declaration); !valid {
		return nil, 0, false
	}
	return callee, passes, true
}

// scanHelperTraversals reports the complete traversals the index holds for one direct
// call whose single argument denotes the given parameter of the caller, and zero for
// anything else: an ellipsis, a helper the index holds no traversal for, an argument
// that does not denote that parameter by the checker's own object, and a helper whose
// indexed signature does not match the parameter's type.
//
// The helper was held to the signature func([]int) int when it was indexed, so its one
// parameter is the storage the argument has to match by identity and by type. Both the
// specialized forwarded-scan rule and the composition's read of the same index ask
// this one question, so the two never disagree about what a call proves.
func (a *analyzer) scanHelperTraversals(callee *types.Func, call *ast.CallExpr, parameter *types.Var) int {
	if len(call.Args) != 1 || call.Ellipsis.IsValid() {
		return 0
	}
	argument, ok := call.Args[0].(*ast.Ident)
	if !ok {
		return 0
	}
	if a.objectOf(argument) != parameter {
		return 0
	}
	helper := callee.Signature().Params()
	if helper.Len() != 1 || !types.Identical(parameter.Type(), helper.At(0).Type()) {
		return 0
	}
	return a.scanHelpers[callee].passes
}

// scanAddend is the one statement a scan rule adds into, the written-out addition it
// holds when it spells that sum, and the call whose proof the rules then check.
type scanAddend struct {
	assign   *ast.AssignStmt
	addition *ast.BinaryExpr
	call     *ast.CallExpr
}

// scanAddendInto reads the single statement the two scan rules accumulate into: the
// bare `total += call`, or that same addition written out as `total = total + call` or
// `total = call + total`. Both spellings assign once to the accumulator's own object
// and add one int to it, so each rule reads the same addend from either. In the
// written-out form exactly one operand may denote the accumulator and the other has to
// be the one call, so a sum of two calls, a nested addition and an operand that is
// neither are refused rather than read as a second store. The call's own gates stay
// with the caller, and addendInto keeps the one strict form the other rules require.
func (a *analyzer) scanAddendInto(body *ast.BlockStmt, accumulator *types.Var) (scanAddend, bool) {
	if body == nil || len(body.List) != 1 {
		return scanAddend{}, false
	}
	assign, ok := body.List[0].(*ast.AssignStmt)
	if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 ||
		a.objectOf(assign.Lhs[0]) != accumulator {
		return scanAddend{}, false
	}
	if assign.Tok == token.ADD_ASSIGN {
		call, ok := assign.Rhs[0].(*ast.CallExpr)
		if !ok {
			return scanAddend{}, false
		}
		return scanAddend{assign: assign, call: call}, true
	}
	if assign.Tok != token.ASSIGN {
		return scanAddend{}, false
	}
	addition, ok := assign.Rhs[0].(*ast.BinaryExpr)
	if !ok || addition.Op != token.ADD {
		return scanAddend{}, false
	}
	// One swap puts the accumulator on the left, so both operand orders read alike and
	// the far side has to be the one call.
	first, second := addition.X, addition.Y
	if a.objectOf(second) == accumulator {
		first, second = second, first
	}
	if a.objectOf(first) != accumulator {
		return scanAddend{}, false
	}
	call, ok := second.(*ast.CallExpr)
	if !ok {
		return scanAddend{}, false
	}
	return scanAddend{assign: assign, addition: addition, call: call}, true
}

// recordScanAddend publishes the one proved addend both scan rules read: the statement
// carries the addition's cost, the call keeps the forwarded scan's class, and a
// written-out sum states that same cost, being the addition and nothing further.
func (a *analyzer) recordScanAddend(addend scanAddend, assignment, call classification) {
	a.statements[addend.assign] = assignment
	a.expressions[addend.call] = call
	if addend.addition != nil {
		a.expressions[addend.addition] = assignment
	}
}

// A positive, fixed number of complete scans preserves linear growth. A zero bound
// would skip the scans and cannot support the same conclusion. repeatedScanHeader
// reads the pass count of either accepted header, and everything after it is one
// shared proof: a zeroed accumulator, one addition per pass, one forwarded call per
// pass.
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
	addend, ok := a.scanAddendInto(header.body, accumulator)
	if !ok {
		return classification{}, false
	}
	// The declaration has to carry the one shape the index reads, and the call takes
	// the composition's own derivation, so only the repetition is new here.
	if _, _, ok := a.scanDeclaration(declaration); !ok {
		return classification{}, false
	}
	callee, parameter, passes, ok := a.scanHelperForward(addend.call)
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
	callClass := a.forwardedScanClass(name, a.scanSizeOf(parameter), passes)
	dimension := callClass.bound.Dimension
	iterations := strconv.FormatUint(header.count, 10)
	scanned := name + " scans the entire slice " + parameter.Name() + " once"
	addition := "one execution includes one scan and one fixed-width addition"
	loops := "the loop performs one complete scan per iteration and the iteration count is fixed"
	calls := "the fixed number of full scans by " + name + " is " + iterations
	unit, summary := "scan", "a fixed positive number of scans costs"
	if passes == scanPassesTwice {
		// Each level keeps the calls it makes apart from the traversals of one call.
		counted := scanCallCount(header.count)
		scanned = name + " makes two full traversals of the entire slice " + parameter.Name() + " in one call"
		addition = "one execution includes one call, its two full traversals and one fixed-width addition"
		loops = "the loop performs two full traversals per iteration and the iteration count is fixed"
		calls = "the loop makes " + counted + " to " + name + ", and each call makes two full traversals"
		unit, summary = "traversal", counted+" with two full traversals"
		if header.count == 1 {
			summary += " costs"
		} else {
			summary += " each cost"
		}
	}
	assignmentClass := linear([]string{
		scanned,
		"adding the result to the accumulator takes constant time",
	}, dimension, addition)
	loopClass := linear(header.evidence(name, parameter.Name(), iterations, passes), dimension, loops)
	declarationClass := linear([]string{
		calls,
		"each " + unit + " visits every element of " + parameter.Name() + " once",
		"initialization, loop control, fixed-width additions and return add only constant work",
	}, dimension, summary+" Θ(1 + "+dimension.Symbol+") per invocation where "+dimension.Definition)
	// The for and range rules would reach this loop after the declaration and find a body
	// whose scan is not constant per entry, so they would report no bound at all. Record
	// the loop's own result here, before that walk, and the walk keeps it.
	a.statements[header.node] = loopClass
	a.recordScanAddend(addend, assignmentClass, callClass)
	return declarationClass, true
}

// composeScanLoop admits a declaration that zeroes a local, ranges bare over one of
// its two distinct slice parameters, adds one proved scan of the other parameter into
// that local once per iteration, and returns that local. Each iteration makes one
// direct call, so the invocation costs the fixed setup plus one call plus one addition
// per iteration the range counts. The addition may be the bare `count += total(values)`
// or that same sum written out in either operand order, and the two spellings cost the
// same per iteration.
//
// Which parameter plays which role comes from the syntax that uses them, so the
// declaration may spell the two in either order. The two sizes travel in the
// collision-safe symbols NestedSymbols assigns to the pair, so a parameter named n or
// m never borrows the other size's letter, and every scope states a size with the
// letter the pair assigned it. The scanned length is stable across iterations, since
// each call copies one slice descriptor and nothing in the body rewrites either
// parameter. The loop carries the exact count of its own body entries too: the outer
// size it entered with, which the scanned length and the helper's pass count never
// change, and which is zero over a nil or empty ranged slice.
func (a *analyzer) composeScanLoop(declaration *ast.FuncDecl) (classification, bool) {
	body := declaration.Body
	if body == nil || declaration.Recv != nil || len(body.List) != 3 {
		return classification{}, false
	}
	if !a.resultIsPlainInt(declaration) {
		return classification{}, false
	}
	// The declaration's own record is withheld at its entry. This keeps the local
	// records the proof writes from inheriting a bound the premise refuses.
	if _, valid := a.semanticValidity(declaration); !valid {
		return classification{}, false
	}
	loop, ok := body.List[1].(*ast.RangeStmt)
	if !ok {
		return classification{}, false
	}
	// The shared role check keeps the range bare and reads the two roles off its
	// operand, so the declaration may spell the pair in either order.
	rounds, values, ok := a.loopRoleParameters(declaration, loop)
	if !ok {
		return classification{}, false
	}
	accumulator, ok := a.zeroedPrelude(body.List[0], declaration, body.List[1])
	if !ok || !a.returnsAccumulator(body.List[2], accumulator) {
		return classification{}, false
	}
	addend, ok := a.scanAddendInto(loop.Body, accumulator)
	if !ok {
		return classification{}, false
	}
	// The one argument and its object are the helper's own arity and identity checks.
	callee, passes, ok := a.scanHelperCall(declaration, addend.call, values)
	if !ok {
		return classification{}, false
	}
	if !constantPerExecution(a.classifyStatement(body.List[0])) ||
		!constantPerExecution(a.classifyStatement(body.List[2])) {
		return classification{}, false
	}
	symbols := NestedSymbols(rounds.Name(), values.Name())
	outer := nestedDimension(rounds, symbols[0])
	inner := nestedDimension(values, symbols[1])
	name := callee.Name()
	callClass := a.forwardedScanClass(name, scanSize{parameter: values, dimension: inner}, passes)
	iteration := scanLoopIteration(name, passes)
	additionClass := linear([]string{
		forwardedScanEvidence(name, passes),
		"adding the result to the accumulator takes constant time",
	}, inner, "one execution includes "+iteration)
	loopClass := nestedRanges(scanLoopEvidence(values.Name(), outer, inner, iteration),
		outer, inner, scanLoopReason(outer, inner, iteration))
	// The traversal's own count is a fact about the range alone, stated in the outer
	// size the pair assigned it and carried separately from the loop's bound.
	loopClass.trips = &Trips{
		Scope:     "per entry into this loop",
		Dimension: outer,
		Certainty: CertaintyEstablished,
		Evidence:  traversalEvidence(outer.Symbol, scanLoopCompletion),
	}
	declarationClass := nestedRanges(scanLoopDeclarationEvidence(outer, inner, iteration),
		outer, inner, scanLoopDeclarationReason(outer, inner, iteration))
	// The walk reaches the loop and its body after this rule has run, and the range
	// rule would find a body whose scan is not constant per iteration, so it would
	// report no bound at all. Record the loop and the addition here, before that
	// walk; the walk keeps them, and the call keeps the forwarded scan's own class.
	a.statements[loop] = loopClass
	a.recordScanAddend(addend, additionClass, callClass)
	return declarationClass, true
}

// loopRoleParameters returns the two parameters one bare range loop admits, ordered
// as the roles the syntax assigns them: the first is the parameter the range operand
// counts and the second the one the body works on, so the declaration may spell the
// pair in either order. The scan loop and the allocation lifetime rule share this one
// header. The ranged parameter may be a slice of numeric or boolean elements, written
// plainly, by a named type or through an alias; the worked-on one must be written and
// resolved as the plain []int both rules work with. A variadic parameter plays
// neither role, and one field listing both names spells one type for both.
func (a *analyzer) loopRoleParameters(declaration *ast.FuncDecl, loop *ast.RangeStmt) (*types.Var, *types.Var, bool) {
	params := declaration.Type.Params
	if params == nil {
		return nil, nil, false
	}
	// for range rounds has Tok = ILLEGAL (0) because there is no assignment, and any
	// key or value, including an explicit blank, states more than the count.
	if loop.Key != nil || loop.Value != nil {
		return nil, nil, false
	}
	operand := a.objectOf(loop.X)
	var rounds, values *types.Var
	var roundsField, valuesField *ast.Field
	switch len(params.List) {
	case 1:
		// One grouped field spells one plain type for both names, so both roles
		// carry the same field.
		var ok bool
		rounds, values, ok = a.indexedSlices(declaration)
		if !ok {
			return nil, nil, false
		}
		roundsField, valuesField = params.List[0], params.List[0]
	case 2:
		roundsField, valuesField = params.List[0], params.List[1]
		var ok bool
		rounds, ok = a.searchParameter(roundsField)
		if !ok {
			return nil, nil, false
		}
		values, ok = a.searchParameter(valuesField)
		if !ok {
			return nil, nil, false
		}
	default:
		return nil, nil, false
	}
	// The declaration may spell the worked-on pair first, so the operand decides
	// which variable and which field carry each role.
	if operand == values {
		rounds, values = values, rounds
		roundsField, valuesField = valuesField, roundsField
	}
	// The operand must denote one of the two parameters exactly, and the two roles
	// must be distinct objects, so a declaration that ranges over and works on one
	// slice states nothing about a pair.
	if operand != rounds || rounds == values {
		return nil, nil, false
	}
	if _, variadic := roundsField.Type.(*ast.Ellipsis); variadic {
		return nil, nil, false
	}
	slice, ok := underlyingOf(rounds.Type()).(*types.Slice)
	if !ok || !isFixedWidthScalar(slice.Elem()) || !a.plainIntSlice(valuesField.Type) {
		return nil, nil, false
	}
	return rounds, values, true
}

// scanLoopCompletion states why the traversal reaches every entry. The body is the one
// addition scanAddendInto requires, so nothing in it can transfer control out of the
// range, the call it makes is one the rules proved complete over its own argument,
// and neither the call nor the addition rewrites either parameter's length however
// the elements change.
const scanLoopCompletion = "the body's only statement is one fixed-width addition of the result of a call to " +
	"a helper that the rules proved complete over its own argument, so no path leaves the traversal early and " +
	"neither the call nor the addition rewrites the length the range counts"

// scanLoopIteration states what one iteration of the range performs: one call to the
// helper, whose traversals the shared clause names, and one fixed-width addition.
func scanLoopIteration(name string, passes int) string {
	return "one call to " + name + " that " + forwardedScanPasses(passes) +
		" and one fixed-width addition"
}

// scanLoopEvidence states what the range performs per iteration and why the product
// of the two sizes bounds the whole loop.
func scanLoopEvidence(values string, outer, inner Dimension, iteration string) []string {
	return []string{
		"the header is a bare range over the caller's own slice parameter, which copies one slice " +
			"descriptor and fixes the count " + outer.Symbol + " of iterations it runs at range entry",
		"each iteration makes " + iteration,
		"each iteration passes the caller's slice " + values + " on as a copy of one slice descriptor, " +
			"which fixes the length " + inner.Symbol + " it traverses; a helper may still store into its " +
			"elements, and overlapping backing storage and element writes leave both lengths unchanged",
		"the loop control and the addition take constant time per iteration, and a call pays its setup " +
			"even when " + inner.Symbol + " is zero, so an empty " + values + " still pays one call per iteration",
	}
}

// scanLoopReason states the loop's inclusive bound in the two sizes the pair assigns.
func scanLoopReason(outer, inner Dimension, iteration string) string {
	return "the loop pays its setup once and, in each of the " + outer.Symbol + " iterations the range " +
		"counts, performs " + iteration + ", so the inclusive cost is Θ(" +
		NestedExpression(outer.Symbol, inner.Symbol) + ") where " + outer.Definition +
		" and " + inner.Definition
}

// scanLoopDeclarationEvidence states why the loop's bound covers the whole invocation.
func scanLoopDeclarationEvidence(outer, inner Dimension, iteration string) []string {
	return []string{
		"the declaration carries no reported problem, reaches the loop exactly once, and the zeroed " +
			"accumulator and the return of it are established constant-time work",
		"the loop's own bound accounts for the whole of the growth: " + iteration + " per iteration",
		outer.Definition + " and " + inner.Definition + " belong to two distinct slice parameters, so the " +
			"two lengths are independent even where the parameters share backing storage",
		"an empty " + outer.Name + " runs no iterations and the declaration still pays its constant setup",
	}
}

// scanLoopDeclarationReason states the invocation bound in the two sizes.
func scanLoopDeclarationReason(outer, inner Dimension, iteration string) string {
	return "each invocation reaches the loop once with " + outer.Definition + " and " + inner.Definition +
		" unchanged, performs " + iteration + " per iteration the range counts, and adds only " +
		"constant work to Θ(" + NestedExpression(outer.Symbol, inner.Symbol) + ")"
}

// repeatedScanHeader is one fixed, positive pass count read from a repeated scan's
// loop header, together with the loop's own node and body. The index is the counted
// spelling's fresh counter and stays nil for a bare integer range, which declares none;
// the direction records which way a counted header drives that index.
type repeatedScanHeader struct {
	node      ast.Stmt
	body      *ast.BlockStmt
	count     uint64
	index     *types.Var
	direction integerDirection
}

// repeatedScanHeader reads the pass count of one repeated scan from either accepted
// spelling of the header. A counted for loop states its count and the direction its
// fresh index travels through the shared fixedCountHeader, which both rules admit;
// this rule adds one stricter demand of its own, because a zero count skips every
// scan and supports no conclusion. The bare form ranges over an integer bound, with
// no key and no value, and reads its count through repeatedScanCount. The checker
// resolves a bound to plain int only when the count fits, so an overflowing bound
// stays untyped and is refused there. A negative, a dynamic bound, a rune or float
// spelling, a variable, an unresolved name and zero admit nothing.
func (a *analyzer) repeatedScanHeader(statement ast.Stmt) (repeatedScanHeader, bool) {
	switch loop := statement.(type) {
	case *ast.ForStmt:
		header, ok := a.fixedCountHeader(loop)
		if !ok || header.count == 0 {
			return repeatedScanHeader{}, false
		}
		return repeatedScanHeader{node: loop, body: loop.Body, count: header.count,
			index: header.index, direction: header.direction}, true
	case *ast.RangeStmt:
		if loop.Key != nil || loop.Value != nil {
			return repeatedScanHeader{}, false
		}
		count, ok := a.repeatedScanCount(loop.X)
		if !ok {
			return repeatedScanHeader{}, false
		}
		// A bare range declares no index, so no direction is read for it.
		return repeatedScanHeader{node: loop, body: loop.Body, count: count}, true
	}
	return repeatedScanHeader{}, false
}

// scanCallCount spells the fixed iteration count as a count of calls, which reads
// grammatically at one as well as at many.
func scanCallCount(count uint64) string {
	if count == 1 {
		return "one call"
	}
	return strconv.FormatUint(count, 10) + " calls"
}

// repeatedScanCount reads the fixed, positive pass count of one repeated scan's header
// bound through the shared nonnegative count reader. That reader also reads zero, but
// a zero count would skip the scans and cannot support the same conclusion, so zero
// is refused here and nowhere else: the fixed-count loops admit it, because their empty
// loop still pays its setup.
func (a *analyzer) repeatedScanCount(bound ast.Expr) (uint64, bool) {
	count, ok := a.nonnegativeCount(bound)
	if !ok || count == 0 {
		return 0, false
	}
	return count, true
}

// evidence states the header's own fact, the only part of the proof that differs
// between the spellings: an ascending counted loop declares an index that advances by
// one, a descending counted loop declares an index that counts down by one, and a bare
// integer range declares none. The remaining clauses are shared, because every header
// hands the same slice to the same helper. That hand-off fixes the length and nothing
// about the elements, which an eligible helper may still store into, so no header may
// claim the contents stay as they were. The helper's own pass count is stated inside
// one iteration, never as a product with the iteration count.
func (header repeatedScanHeader) evidence(name, parameter, iterations string, passes int) []string {
	fact := "the index starts at zero and advances by one up to the exclusive limit " + iterations
	if header.index == nil {
		unit := "iterations"
		if header.count == 1 {
			unit = "iteration"
		}
		fact = "the header states a fixed count of " + iterations + " " + unit + " and declares no index"
	} else if header.direction == integerCountDown {
		figures := iterations + " passes, " + iterations + " decrements"
		if header.count == 1 {
			figures = "one pass, one decrement"
		}
		fact = "the index starts at " + iterations + " and counts down by one while the guard admits " +
			"exactly the positive integers, so the loop makes " + figures +
			" and " + iterations + " + 1 guard checks, counted mathematically"
	}
	handoff := "each iteration hands the caller's slice " + parameter + " to " + name +
		", which fixes its length while a helper may still store into its elements"
	if passes == scanPassesTwice {
		handoff = "each iteration makes one call to " + name + ", which completes two full traversals of " +
			"the caller's slice " + parameter + " and fixes its length while it may still store into its elements"
	}
	return []string{
		fact,
		handoff,
		"the loop control and addition take constant time per iteration",
	}
}

// forwardedScanClass states one forwarded scan's cost in the caller's own size:
// the dimension the scanned slice parameter's size is stated in, carried with the
// identity of the parameter it belongs to. A helper proved over two passes keeps that
// bound and differs only in the clauses naming its traversals.
func (a *analyzer) forwardedScanClass(name string, size scanSize, passes int) classification {
	dimension := size.dimension
	evidence := []string{
		"the call resolves to " + name + " in " + a.calleeScope(),
		"the argument " + dimension.Name + " is the caller's own slice parameter, and passing it copies " +
			"one slice descriptor and preserves its length",
		forwardedScanEvidence(name, passes),
	}
	reason := "the invocation forwards " + dimension.Name + " to " + name + ", which " +
		forwardedScanPasses(passes) + ", so the whole call costs Θ(1 + " + dimension.Symbol +
		") where " + dimension.Definition
	class := linear(evidence, dimension, reason)
	class.sizes = []scanSize{size}
	return class
}

// scanDimension states the size one scan of a slice parameter grows in: the
// parameter's length, in the symbol a single size is written in, which yields when
// the source already uses that symbol for the parameter itself.
func scanDimension(parameter *types.Var) Dimension {
	return nestedDimension(parameter, dimensionSymbolFor(parameter.Name()))
}

// forwardedScanEvidence and forwardedScanPasses name the traversals one call to the
// helper makes. Both state that call's own work only, never a product with the
// caller's repetition count and never a claim about the elements.
func forwardedScanEvidence(name string, passes int) string {
	if passes == scanPassesTwice {
		return name + " completes two full traversals of the slice in sequence, and its cost includes both"
	}
	return name + " completes one linear traversal, and its cost includes that traversal once"
}

func forwardedScanPasses(passes int) string {
	if passes == scanPassesTwice {
		return "completes two full linear traversals of the slice in sequence"
	}
	return "completes one linear traversal"
}
