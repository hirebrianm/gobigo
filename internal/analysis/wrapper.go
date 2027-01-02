package analysis

import (
	"go/ast"
	"go/types"
)

// A free-function wrapper is a declaration the ordinary rules already bound whose
// body is straight-line work over callables this rule admits, over storage the
// declaration owns and to an end the body always reaches, so one call of it composes
// the callee's proved work with the evaluation of its arguments, the invocation and
// the fixed-width result the call reads back:
//
//	func Wrap(x int) int { return Twice(x) }
//
// The rule speaks for the callers of these declarations only. It proves no new fact
// about the wrapper's own body, states nothing about storage or about which
// implementation a call dispatches to, and claims no effect a callable has beyond the
// work its own bound already charges. A call of anything else keeps the refusal the
// scalar-leaf rule states.

// wrapperSummary is what the chain records for one admitted wrapper: the bound the
// ordinary rules proved for the wrapper's own declaration, and — where that bound
// grows — the wrapper's own parameter object the size belongs to.
type wrapperSummary struct {
	// bound is the whole-declaration bound the ordinary rules proved. A call reads
	// its growth class, its certainty and its assumptions off it and never its
	// evidence, which describes the declaration and not the call.
	bound classification
	// formal is the wrapper's own parameter object a growing bound is stated over,
	// and is nil for a bound that states no input size.
	formal *types.Var
	// formalPosition is the index of formal in that parameter list, which is where a
	// call's actual for the size sits. The proof that resolves formal settles both
	// together, and formalPosition states nothing while formal is nil.
	formalPosition int
}

// wrapperChain settles, by checker object, which free functions of the analyzed
// scope are wrappers whose bound a caller may compose.
//
// One chain is shared by every file of a selection, and each candidate keeps the
// analyzer of the file that declares it, so a proof reads the syntax, the discovery
// records and the diagnostics of its own declaration whichever file asks for it.
// Resolution is lazy and memoized, and a proof that is running is never entered
// again, so a chain of wrappers terminates and a self-call states no first wrapper
// to settle it.
type wrapperChain struct {
	// candidates holds every declaration the signature gate admits, with the
	// analyzer that owns its file. A missing key holds no candidate.
	candidates map[*types.Func]wrapperCandidate
	// settled holds the summary of each candidate whose proof finished. A nil entry
	// is a settled refusal, kept so no declaration is proved twice.
	settled map[*types.Func]*wrapperSummary
	// proving holds the candidates whose proof is running, so a chain that returns
	// to one is refused instead of entered.
	proving map[*types.Func]bool
}

// wrapperCandidate is one declaration the rule can consider, with the analyzer that
// owns the file it is declared in.
type wrapperCandidate struct {
	owner       *analyzer
	declaration *ast.FuncDecl
	// guarded holds the guarded admission the constant callee route settled for this
	// declaration, nil until some reader asks. The chain is shared by every file of a
	// selection, so one candidate settles once whoever asks.
	guarded *guardedAdmission
}

func newWrapperChain() *wrapperChain {
	return &wrapperChain{
		candidates: map[*types.Func]wrapperCandidate{},
		settled:    map[*types.Func]*wrapperSummary{},
		proving:    map[*types.Func]bool{},
	}
}

// register records one candidate. The signature gate is cheap and stable, so it runs
// here and the body proof waits for the first call that needs it. A method, a generic,
// a variadic and a declaration this shape does not describe are not candidates at all.
func (c *wrapperChain) register(function *types.Func, owner *analyzer, declaration *ast.FuncDecl) {
	if !wrapperSignature(function) {
		return
	}
	c.candidates[function] = wrapperCandidate{owner: owner, declaration: declaration}
}

// summary reports the bounded summary of one function, settling the chain on first
// use. The second result is false for a function the chain considered and refused,
// and for one it never considered.
func (c *wrapperChain) summary(function *types.Func) (*wrapperSummary, bool) {
	candidate, considered := c.candidates[function]
	if !considered {
		return nil, false
	}
	if settled, known := c.settled[function]; known {
		return settled, settled != nil
	}
	if c.proving[function] {
		// The chain reached a declaration that is already being proved, so there is
		// no first wrapper below it to settle. Refuse this path and settle nothing here.
		return nil, false
	}
	c.proving[function] = true
	summary := candidate.owner.proveWrapper(function, candidate.declaration)
	delete(c.proving, function)
	c.settled[function] = summary
	return summary, summary != nil
}

// proveWrapper decides whether one candidate declaration is a wrapper a caller may
// compose, and returns the summary its own bound states.
//
// The shared semantic premise decides it here, as it decides every chain verdict. What
// remains is the body's shape, the storage the body touches, whether the body reaches
// its own end and the bound the ordinary rules proved for it, which this proof reads
// from the one whole-declaration verdict the declaration's own record states rather
// than deriving a second time.
//
// Every gate holds for a constant bound exactly as for a growing one, because a caller
// reads a bound as work every invocation pays for. A dependency is covered by the same
// gates, so no wrapper composes a call that may not complete.
func (a *analyzer) proveWrapper(function *types.Func, declaration *ast.FuncDecl) *wrapperSummary {
	if _, valid := a.semanticValidity(declaration); !valid {
		return nil
	}
	if !a.wrapperBodyIsAdmissible(declaration) {
		return nil
	}
	// The completion premise is the ordinary composition reads, over the whole body and
	// not only where a bound grows, so a division that may divide by zero refuses a
	// constant wrapper beside a growing one. A body that returns before its last
	// statement is refused for the same reason under another spelling: the work behind
	// that return is work no invocation of the declaration performs, and the bound its
	// own record states would then charge the caller for a call it never reaches.
	if !a.completes(declaration.Body) || !trailingReturn(declaration.Body.List) {
		return nil
	}
	class := a.declarationClass(declaration)
	if !class.supported() {
		return nil
	}
	bound := class.bound
	if bound.InnerDimension.Name != "" {
		// A second size is a sum or a product this rule cannot map onto one argument.
		return nil
	}
	switch bound.Growth {
	case GrowthConstant:
		if bound.Expression != "1" {
			return nil
		}
		return &wrapperSummary{bound: class}
	case GrowthLinear:
		// The wrapper states one size of its own and the identity of that size is read off
		// the actual the call maps onto it, so this gate reads the bound's own halves and
		// never asks the callee's record for an identity.
		if !linearGrowth(bound) {
			return nil
		}
		formal, position, ok := a.wrapperFormal(function, bound.Dimension)
		if !ok {
			return nil
		}
		return &wrapperSummary{bound: class, formal: formal, formalPosition: position}
	default:
		// A logarithmic, nested, sequential or triangular bound states a growth this
		// rule cannot carry across a call, so the call keeps the ordinary refusal.
		return nil
	}
}

// wrapperFormal resolves the one parameter object a growing wrapper bound is stated
// over, with the position that object holds in the parameter list. The definition ties
// the symbol to a slice length and the symbol is the one a single size is written in, so
// the size is that parameter's length and no other quantity; a parameter that name states
// it, and Go gives one signature no two parameters of one name.
func (a *analyzer) wrapperFormal(function *types.Func, dimension Dimension) (*types.Var, int, bool) {
	if dimension.Symbol != dimensionSymbolFor(dimension.Name) ||
		dimension.Definition != dimension.Symbol+" = len("+dimension.Name+")" {
		return nil, 0, false
	}
	parameters := function.Signature().Params()
	for index := 0; index < parameters.Len(); index++ {
		parameter := parameters.At(index)
		if parameter.Name() == dimension.Name {
			return parameter, index, true
		}
	}
	return nil, 0, false
}

// wrapperSignature reports whether one free function declares the shape a wrapper may
// have: no receiver, no type parameters, no variadic parameter, every parameter named
// and non-blank, and one unnamed fixed-width scalar result.
//
// The parameters carry no width restriction of their own, because the wrapper a caller
// may compose includes one over a slice the rules read a length from; what the body
// may do with them is the ordinary rules' decision.
func wrapperSignature(function *types.Func) bool {
	// The shared scalar-result gate already refuses a method, a generic, a variadic,
	// a named result and any result outside the fixed-width scalars.
	if !scalarResult(function) {
		return false
	}
	return wrapperParameters(function.Signature().Params())
}

// wrapperParameters reports whether every parameter is named and non-blank. A blank
// or unnamed one names no storage the rules read, so no argument of a call denotes
// anything the proof could tie to the declaration.
func wrapperParameters(parameters *types.Tuple) bool {
	for index := 0; index < parameters.Len(); index++ {
		parameter := parameters.At(index)
		if parameter.Name() == "" || parameter.Name() == "_" {
			return false
		}
	}
	return true
}

// wrapperBodyIsAdmissible reports whether one wrapper body is the straight-line work
// this rule admits: no branch, loop, label, goroutine or deferred call and no function
// literal, at least one call and every call of it to a callable the rule already
// admits, and every direct store landing in a local the declaration declares or in the
// blank identifier while no read names a package variable.
//
// The control-flow refusal keeps this rule off the bounds a whole-body loop or guard
// rule proves for the same declaration, and the callee gate keeps a wrapper from
// becoming a route to a callable the rest of the package refuses. A body has to make a
// call because one that calls nothing composes nothing, and the shape of such a
// declaration is the scalar-leaf rule's to decide.
//
// What the gate reads is the body's own shape and nothing else. It states no purity and
// no absence of effects: a proved scan helper a body calls may read or write the
// elements of a slice it is handed, and only the length a caller's size is stated over
// is preserved by handing one descriptor over.
//
// One walk answers all of it: the statement shapes the body may hold are settled from
// its own list, and every node below is read once for the shape, the calls and the
// storage it holds.
func (a *analyzer) wrapperBodyIsAdmissible(declaration *ast.FuncDecl) bool {
	body := declaration.Body
	if body == nil {
		return false
	}
	for _, statement := range body.List {
		switch statement.(type) {
		case *ast.BlockStmt, *ast.BranchStmt, *ast.DeferStmt, *ast.ForStmt, *ast.GoStmt, *ast.IfStmt,
			*ast.LabeledStmt, *ast.RangeStmt, *ast.SelectStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt:
			return false
		}
	}
	made := false
	admissible := true
	ast.Inspect(body, func(node ast.Node) bool {
		if !admissible {
			return false
		}
		switch typed := node.(type) {
		case *ast.FuncLit:
			admissible = false
		case *ast.AssignStmt:
			for _, target := range typed.Lhs {
				admissible = admissible && a.wrapperStoresIntoOwnStorage(target)
			}
		case *ast.Ident:
			variable, ok := a.evidence.object(typed).(*types.Var)
			admissible = !ok || !wrapperStorageIsPackageWide(variable)
		case *ast.CallExpr:
			made = true
			admissible = a.wrapperCalleeIsAdmitted(typed)
		}
		return admissible
	})
	return admissible && made
}

// wrapperStoresIntoOwnStorage reports whether one direct assignment destination is the
// enclosing declaration's own: a bare name of a parameter or a local, or the blank
// identifier, which stores into no storage at all. A selector, an index, a
// dereference and every other shape are refused, which is what keeps the gate to the
// body's own stores and leaves the effects of the calls it makes to their own rules.
func (a *analyzer) wrapperStoresIntoOwnStorage(target ast.Expr) bool {
	ident, ok := ast.Unparen(target).(*ast.Ident)
	if !ok {
		return false
	}
	if ident.Name == "_" {
		return true
	}
	variable, ok := a.evidence.object(ident).(*types.Var)
	return ok && !wrapperStorageIsPackageWide(variable)
}

// wrapperStorageIsPackageWide reports whether one variable is storage declared outside
// every function, which is shared by the whole package and so is not this declaration's
// own. The verdict reads the scope the checker holds for the object and never its name,
// so a local shadowing a package variable is not package-wide storage.
func wrapperStorageIsPackageWide(variable *types.Var) bool {
	packaged := variable.Pkg()
	return packaged != nil && variable.Parent() == packaged.Scope()
}

// wrapperCalleeIsAdmitted reports whether one call inside a wrapper body resolves to a
// scalar leaf, to a scalar value-receiver method leaf, to a plain scan helper the
// index holds a traversal for, to another wrapper this chain has proved, to a checked
// fixed-width scalar conversion, or to the predeclared len or cap over whatever
// storage they read.
//
// The callee is the checker's own object, so a name decides its route by what the
// checker resolved it to and not by what it spells: a function value and a call
// through an interface are refused rather than reasoned about, and a function that
// shadows a predeclared type name is read as the function it is, kept only where the
// ordinary rules already admit it. A conversion names a type and dispatches nothing,
// and the gate admits it by that same checker identity and the shared scalar
// conversion validation, but that validation alone is not the whole proof: the
// enclosing walk still inspects every operand the body holds, and the completion,
// broken-name and whole-declaration checks apply to the declaration as they do to
// every other candidate. A selector is read the one way the method-call rule reads
// it, so the same selection, receiver and slot gates answer here and there and no
// second copy of them exists. The predeclared len and cap are the built-ins a body
// may read: the ordinary rules already cost them from the descriptor they read the
// count from, and every claim either makes keeps the shadow assumption it carries.
// A seeded byte scan is refused with the rest of the seeded shapes, which hand over
// a second argument this rule does not map. A call of the declaration being proved
// reaches the chain while that proof is running and is refused there, so no cycle
// proves itself.
//
// Admitting a callee here decides only that the body holds nothing this rule refuses.
// What the declaration costs is the whole-declaration verdict the proof reads beside
// this gate, which has already classified every call the body holds, so a receiver form
// or an argument shape the method rule refuses leaves the candidate no summary.
func (a *analyzer) wrapperCalleeIsAdmitted(call *ast.CallExpr) bool {
	if call.Ellipsis.IsValid() {
		return false
	}
	if selector, ok := call.Fun.(*ast.SelectorExpr); ok {
		_, held, leaf := a.selectedMethodLeaf(selector)
		return held && leaf
	}
	ident, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok {
		return false
	}
	callee, ok := a.evidence.object(ident).(*types.Func)
	if !ok {
		// The name denotes a type rather than a function: a checked fixed-width scalar
		// conversion is a CallExpr even though it dispatches nothing and enters no
		// callee, and the shared conversion validation answers for this node while
		// the enclosing walk still reads every operand the body holds.
		if a.scalarConversion(call) {
			return true
		}
		return (ident.Name == "len" || ident.Name == "cap") && a.evidence.isBuiltin(ident)
	}
	if leaf, declared := a.scalarLeaves[callee]; declared && leaf {
		return true
	}
	if helper := a.scanHelpers[callee]; helper.passes > 0 && !helper.seeded {
		return true
	}
	_, proved := a.wrappers.summary(callee)
	return proved
}

// wrapperCall states the cost of one call of a wrapper the chain admitted.
//
// The invocation form and the subtree the checker reported a problem for are refused
// here as they are for every other callee, and then the bound the wrapper's own
// declaration states decides what the call costs. The call evaluates every argument, so
// an argument the rules can cost but not bound unconditionally is composed and the call
// keeps the precondition it carries; one the rules cannot cost at all refuses the sum.
func (a *analyzer) wrapperCall(callee *types.Func, summary *wrapperSummary,
	call *ast.CallExpr,
) classification {
	name := callee.Name()
	arguments, refused, ok := a.handedCallForm(name, callee, call)
	if !ok {
		return refused
	}
	if summary.formal == nil {
		// A wrapper takes what its own parameters take, so the width requirement of
		// the scalar rules is not this rule's: each argument is cost by handing it
		// over, and an unsupported one refuses the sum below rather than the call here.
		return a.provedConstantCalleeCall(name, functionObject, call, arguments,
			[]string{wrapperDeclarationClause}, calleeCallReason(wrapperKind, name), summary.bound.assumptions)
	}
	// A growing wrapper is handed the one slice its size is stated over, so that one
	// argument is a slice descriptor and not one of the fixed-width scalars the shared
	// argument gate reads. Which actual stands for that parameter, and what it denotes,
	// are the growing rule's own questions, and wrapperScanCall asks them below.
	return a.wrapperScanCall(name, callee, summary, arguments, call)
}

// wrapperScanCall states the cost of one call of a wrapper whose own work grows in one
// input size, in the caller's own size.
//
// That size belongs to one of the wrapper's own parameters, so the call carries it over
// only through the actual that stands in the position of that parameter — never through
// the first slice in the list and never through a matching spelling — and the two sizes
// are the same storage only when that actual denotes, by the checker's own object, a
// plain []int parameter of the free declaration that lexically holds the call, that
// nothing in that declaration rewrote, and that the checker holds as the wrapper's
// parameter's own type. Every other actual is an ordinary argument of the call: each is
// cost once, where the call evaluates it, so an actual the wrapper's body never reads is
// still charged what its own rules state for it, and one that grows adds its own cost
// beside the callee's.
//
// The call is then the one straight-line sum the rest of the package shares over those
// parts, which keeps the sizes those parts state, gathers the preconditions of every part
// and refuses the whole over an operation that may not run to completion.
func (a *analyzer) wrapperScanCall(name string, callee *types.Func, summary *wrapperSummary,
	arguments []classification, call *ast.CallExpr,
) classification {
	sized := call.Args[summary.formalPosition]
	caller, parameter, field, ok := a.enclosingScanParameter(call, sized)
	if !ok || caller == callee || !a.plainIntSlice(field.Type) ||
		!types.Identical(parameter.Type(), summary.formal.Type()) {
		return unknown(wrapperScanRefusal(name))
	}
	dimension := scanDimension(parameter)
	// The shared pass already charged every actual once, so the one that stands in the
	// size parameter is replaced by the size it denotes and the rest keep their charge.
	arguments[summary.formalPosition] = wrapperSize(summary, scanSize{parameter: parameter, dimension: dimension})
	sum, cause, ok := a.combineStraightLine(call, arguments)
	if !ok {
		return unsupported(calleeCallRefusal(name, arguments), cause)
	}
	evidence := a.resolvedCallee(name, functionObject, []string{wrapperDeclarationClause},
		"the argument "+describe(sized)+" denotes "+parameter.Name()+", a plain []int parameter of the "+
			"declaration that holds this call and one nothing in it rewrites, so handing it over copies one slice "+
			"descriptor and preserves the length the wrapper counts")
	// The body may hold more than one admitted call and may read the argument more
	// than once, so the claim is the bound the declaration states rather than a count
	// of the work inside it, and the call's other arguments enter the same sum beside
	// it instead of being replaced by it.
	evidence = append(evidence,
		"the wrapper's own work is the bound its declaration states and the call charges it once, while paying "+
			"the invocation and reading back the fixed-width result each add a constant, so the call keeps that "+
			"bound and charges nothing twice")
	// Use the symbol for the mapped parameter in this sum. The single-size symbol can
	// denote a different length here.
	own := sum.renderedOver(parameter)
	sizes := sum.rendered()
	evidence = append(evidence, straightPartsClause(sizes))
	evidence = append(evidence,
		"a call pays its setup even when the slice it is handed is nil or empty, so an empty "+parameter.Name()+
			" still pays that setup and the whole body walks nothing, and the bound holds there")
	if len(sizes) == maxStraightSizes {
		// The wrapper states one size and the call's other arguments may state another,
		// so the sum names both and says where the second one came from.
		evidence = append(evidence, "another actual of this call grows in a second size of its own, and the two "+
			"are independent lengths, so the call adds them instead of charging the wrapper's size twice")
	}
	reason := "the invocation hands " + own.dimension.Name + " over to " + name + ", whose own inclusive cost is " +
		"Θ(1 + " + own.dimension.Symbol + ") over the length the descriptor carries, so the whole call costs " +
		straightBoundClause(sizes)
	return classifySizes(evidence, sum.assumptions, sizes, reason)
}

// wrapperSize states the part of one call of a growing wrapper that the wrapper's own
// bound contributes: the bound its declaration proved, read in the size the mapped
// actual carries, and keeping the preconditions that bound carries so a call of a
// wrapper that rests on one stays conditional. The call states the composed bound and
// never this part's own reason.
func wrapperSize(summary *wrapperSummary, size scanSize) classification {
	reason := "the wrapper's own work is the bound its declaration states, over the length the mapped argument " +
		"hands it"
	var class classification
	if len(summary.bound.assumptions) > 0 {
		class = conditionalLinear(nil, summary.bound.assumptions, size.dimension, reason)
	} else {
		class = linear(nil, size.dimension, reason)
	}
	class.sizes = []scanSize{size}
	return class
}

// handedArgument states the per-execution cost of one argument a call rule hands over.
// The wrapper rule reads it for every argument but the one carrying the wrapper's own
// size, and the constant callee rule reads it for every argument it charges.
//
// A scalar argument is cost by the ordinary expression rules, and that is what carries
// the growth of an argument whose own cost grows with an input size. An argument the
// rules cannot cost as an expression is charged the one fixed-size descriptor it is
// handed over by, and only when the checker holds it as one variable or constant of a
// type that copies as a single descriptor; every other shape keeps the refusal the
// expression rules state, because what it costs is a claim about the type.
func (a *analyzer) handedArgument(argument ast.Expr) classification {
	class := a.classifyExpr(argument)
	if !class.supported() && a.handsOverOneDescriptor(argument) {
		return constant([]string{descriptorCopyClause}, "handing one fixed-size value or descriptor over by value")
	}
	return class
}

// handsOverOneDescriptor reports whether one argument is a bare read of one object the
// checker holds — a variable or a constant, never a field reached through a pointer
// and never a computed expression — of a type that copies as one fixed-size descriptor,
// and that rests on no name the checker rejected.
func (a *analyzer) handsOverOneDescriptor(argument ast.Expr) bool {
	ident, ok := ast.Unparen(argument).(*ast.Ident)
	if !ok || !a.evidence.resolved(ident) {
		return false
	}
	switch stored := a.evidence.object(ident).(type) {
	case *types.Var:
		if a.evidence.brokenVariables[stored] {
			return false
		}
	case *types.Const:
		if a.evidence.brokenConstants[stored] {
			return false
		}
	default:
		return false
	}
	handed := a.evidence.typeOf(ident)
	return validDescriptorValue(handed) && !a.typeRestsOnBrokenName(handed)
}

// descriptorCopyClause states what handing one fixed-size value or descriptor over
// costs, which is the claim the forwarded scan and the value-return rules already make
// for the same copy.
const descriptorCopyClause = "copying the fixed-size value or descriptor does not traverse its contents"

// wrapperScanRefusal states why one call of a growing wrapper states no bound.
func wrapperScanRefusal(name string) string {
	return "the call to " + name + " is not a supported operation: the length its own work counts belongs to one " +
		"of its parameters, and the argument of this call that stands in that parameter's position does not denote " +
		"an unchanged plain []int parameter of the declaration that holds the call"
}

// wrapperDeclarationClause states what the chain proved about the callee's own
// declaration, which is the whole of what a call of it rests on.
const wrapperDeclarationClause = "that declaration is a free-function wrapper: its body runs straight-line to " +
	"its own end over calls this rule already proved, assigns only to its parameters, its own locals or the " +
	"blank identifier and references no package variable directly, so the ordinary rules bound that whole " +
	"declaration and this call reads that bound, and a scan it holds may change the elements a slice argument " +
	"shares without changing the length of that slice"

// wrapperKind names the callee in the reason of one supported call of it.
const wrapperKind = "free-function wrapper"
