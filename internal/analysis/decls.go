package analysis

import (
	"fmt"
	"go/ast"
	"go/token"

	"github.com/hirebrianm/gobigo/internal/syntax"
)

// classify reports targets in the same depth-first order as discovery.
// Whole-body rules can inspect a subtree before the walk reaches it.
// The analyzer caches statement and expression results for reuse.
//
// Keep reporting children when a parent is unknown. Skip type syntax
// so a constraint union cannot count as a runtime binary operation.
func (a *analyzer) classify(parsed *ast.File) {
	ast.Inspect(parsed, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.FuncDecl, *ast.FuncLit:
			a.recordFunction(node)
		case *ast.FuncType, *ast.StructType, *ast.InterfaceType, *ast.ArrayType,
			*ast.MapType, *ast.ChanType:
			return false
		case *ast.GenDecl:
			a.recordPackageDeclaration(node)
		case ast.Stmt:
			a.recordStatement(node)
		case *ast.CallExpr:
			a.recordExpression(node)
		case *ast.BinaryExpr:
			a.recordExpression(node)
		}
		return true
	})
}

// Functions and closures have a cost per invocation.
func (a *analyzer) recordFunction(decl ast.Node) {
	discovered := a.nodes[decl]
	if discovered == nil {
		return
	}
	switch node := decl.(type) {
	case *ast.FuncDecl:
		// The shared premise decides the declaration before any rule reads its body,
		// so a declaration it refuses earns no measure at all. The identity half
		// comes first: a name the source declares over one receiver's type more than
		// once answers to no one method.
		if reason, contested := a.contestedMethodSlot(node); contested {
			a.add(discovered, TargetFunction, node.Name.Name, unknown(reason))
			return
		}
		if fact := a.declarationValidity(node); fact.reason != "" {
			a.add(discovered, TargetFunction, node.Name.Name, a.refusedDeclaration(node, fact))
			return
		}
		// A whole-declaration proof may carry its own storage record; otherwise
		// prove storage separately even when the time bound is unknown.
		classified := a.declarationClass(node)
		if classified.space == nil {
			classified.space = a.spaceFacts(node)
		}
		a.add(discovered, TargetFunction, node.Name.Name, classified)
	case *ast.FuncLit:
		a.add(discovered, TargetClosure, "", a.classifyClosure(node))
	}
}

// Report calls and binary expressions at their cost per evaluation.
// A matched halving guard can also carry cumulative work. Its operands
// retain their own costs.
func (a *analyzer) recordExpression(expr ast.Expr) {
	if discovered := a.nodes[expr]; discovered != nil {
		classified := a.classifyExpr(expr)
		classified.cumulative = a.cumulative[expr]
		a.add(discovered, TargetExpression, "", classified)
	}
}

// Skip structural nodes while continuing into their children.
func (a *analyzer) recordStatement(stmt ast.Stmt) {
	if isStructural(stmt) {
		return
	}
	if discovered := a.nodes[stmt]; discovered != nil {
		classified := a.classifyStatement(stmt)
		if classified.failed() {
			// One return of a string literal, one bare return of the
			// predeclared nil into an error result, one return of an existing
			// variable, one return of an empty struct literal with the
			// predeclared false and one direct unlabeled control transfer are
			// Θ(1) per execution on their own, even when no rule bounds the
			// enclosing function. The memo stays untouched: only this record
			// changes, never the composition.
			if proved, ok := a.literalStringReturnProof(discovered, stmt); ok {
				classified = proved
			} else if proved, ok := a.nilErrorReturnProof(discovered, stmt); ok {
				classified = proved
			} else if proved, ok := a.variableReturnProof(discovered, stmt); ok {
				classified = proved
			} else if proved, ok := a.zeroStructBoolReturnProof(discovered, stmt); ok {
				classified = proved
			} else if proved, ok := a.branchTransferProof(discovered, stmt); ok {
				classified = proved
			}
		}
		// An enclosing loop can supply a separate cumulative cost
		// before the walk reaches this statement.
		classified.cumulative = a.cumulative[stmt]
		a.add(discovered, TargetStatement, "", classified)
	}
}

func isStructural(stmt ast.Stmt) bool {
	switch stmt.(type) {
	case *ast.BlockStmt, *ast.EmptyStmt:
		return true
	default:
		return false
	}
}

// Package initialization falls outside the per-invocation model.
// Explain each declaration by keyword and still visit its initializers.
func (a *analyzer) recordPackageDeclaration(decl *ast.GenDecl) {
	if parent := a.parentOf(decl); parent != nil {
		// Inside a function body this is a DeclStmt, which has its own record.
		if _, ok := parent.Node.(*ast.DeclStmt); ok {
			return
		}
	}
	discovered := a.nodes[decl]
	if discovered == nil {
		return
	}
	a.add(discovered, TargetStatement, "", unknown(declarationReason(decl.Tok)))
}

// declarationReason states why a package-level declaration is not classified.
func declarationReason(tok token.Token) string {
	switch tok {
	case token.VAR:
		return "a package-level var declaration is evaluated during initialization, outside the " +
			"per-invocation and per-execution scopes this package reports"
	case token.CONST:
		return "a package-level const declaration states a compile-time constant; no run-time execution " +
			"is reported for it"
	case token.TYPE:
		return "a package-level type declaration introduces a type; no run-time execution is reported " +
			"for it"
	case token.IMPORT:
		return "an import declaration is resolved by the compiler; no run-time execution is reported for it"
	default:
		return "a package-level declaration is not an operation the rules classify"
	}
}

// parentOf returns the discovered node enclosing a syntax node.
func (a *analyzer) parentOf(n ast.Node) *syntax.Node {
	discovered, ok := a.nodes[n]
	if !ok || discovered == nil {
		return nil
	}
	return discovered.Parent
}

// Try whole-body proofs first. A loop can contribute growing work,
// and a recursive call may have a known cost only in its enclosing
// declaration.
//
// The verdict is memoized per declaration, so the wrapper chain and the constant
// callee route read the bound a declaration's own record states whether they settle
// the candidate before or after the walk reaches it, and no declaration runs the
// lifts twice. A proof that is running is never re-entered: the wrapper chain refuses
// a candidate whose proof is already in flight, and the constant callee route admits
// no body that holds a call of another declaration of its own, so neither reads a
// half-written entry.
func (a *analyzer) declarationClass(funcDecl *ast.FuncDecl) classification {
	if cached, ok := a.declarations[funcDecl]; ok {
		return cached
	}
	classified := a.classifyDeclaration(funcDecl)
	a.declarations[funcDecl] = classified
	return classified
}

func (a *analyzer) classifyDeclaration(funcDecl *ast.FuncDecl) classification {
	if funcDecl.Body == nil {
		return unknown(fmt.Sprintf("%s is declared without a body; its cost is not established by this file",
			funcDecl.Name.Name))
	}
	if funcDecl.Type.TypeParams != nil {
		return unknown(fmt.Sprintf("%s is generic; its cost depends on type arguments this analysis does not see",
			funcDecl.Name.Name))
	}
	lifts := []func(*ast.FuncDecl) (classification, bool){a.composeDescriptorSetter,
		a.composeStructReset, a.composePointerScalarInit, a.composeAtomicAdd,
		a.composeAtomicStore, a.composeLockedGetter, a.composeLockedSetter, a.composeLoop,
		a.composeSequentialRanges,
		a.composeHalving, a.composeCounterHalving, a.composeDigitLoop, a.composeDoubling, a.composePower,
		a.composeRecursion, a.composeIndexed, a.composeIndexedSum, a.composeIntegerTraversal,
		a.composeTriangular, a.composeSort, a.composeSwitch, a.composeGuard, a.composeGuardAccumulation,
		a.composeBoundedBytes, a.composeStringConst, a.composeStringAffixLogic,
		a.composeSliceLiteral, a.composeValueReturn, a.composeMethodWrapper, a.composeMethodForward,
		a.composeStringConversion, a.composeHexFormat, a.composeStrconvFormat, a.composeFmtScalar, a.composeForwardedScan,
		a.composeScanLoop,
		a.composeStringRange, a.composeStringValidation,
		a.composeIntervalSearch, a.composeStringConcat, a.composeStringTrim,
		a.composeStringNormalize, a.composeStringSplit, a.composeAtomicLoad,
		a.composeAppendClone, a.composeClone}
	for _, lift := range lifts {
		if lifted, ok := lift(funcDecl); ok {
			return lifted
		}
	}
	// Separate best and worst cases leave the overall invocation time unknown.
	if cases, ok := a.searchCase(funcDecl); ok {
		return cases
	}
	composed := a.composeBody(funcDecl.Body)
	if composed.supported() {
		return composed
	}
	return unsupported(funcDecl.Name.Name+" is not a supported constant-time function", composed.cause)
}

// refusedDeclaration states the record of a declaration the shared premise
// refuses. Nothing the declaration measures is published and no storage record is
// proved for it, so the record is unknown whatever its body holds; only the cause
// differs, and the whole-body proofs settle it. One they would have proved carries
// the premise's refusal, which is the only statement of why the measure is
// withheld, and one they refuse keeps the cause that refusal names, because the
// shape it states is what the reader acts on and says more than the premise can.
func (a *analyzer) refusedDeclaration(declaration *ast.FuncDecl, fact validityFact) classification {
	classified := a.declarationClass(declaration)
	if classified.supported() {
		return unknown(fact.reason)
	}
	return unknown(classified.reason)
}

// A closure uses constant-time composition per invocation. Whole-body
// rules for named declarations do not apply here.
func (a *analyzer) classifyClosure(literal *ast.FuncLit) classification {
	if literal.Body == nil {
		return unknown("the function literal has no body; its cost is not established")
	}
	if literal.Type.TypeParams != nil {
		return unknown("the function literal is generic; its cost depends on type arguments this analysis " +
			"does not see")
	}
	composed := a.composeBody(literal.Body)
	if composed.supported() {
		return composed
	}
	return unsupported("the function literal is not a supported constant-time closure", composed.cause)
}

// composeBody adds up the cost of each executable statement of one body.
//
// Every statement is a straight-line operation the rules proved, and the body is the
// straight line of them, so the shared combination states the whole: constant statements
// add a constant, and a statement whose own cost grows with an input size states that
// bound for the body instead of losing it. Two statements over two independent sizes
// state the sum of the two lengths, and an unknown statement, and a body whose statements
// grow in more sizes than one bound carries, leave the whole body unproved.
//
// A growing bound also has to describe work one invocation performs. A body that
// returns before its last statement never runs the statements behind that return, so
// the composition refuses that beside a growing statement; a body that holds a loop is
// the loop lifts' decision, because a loop's bound is the cost of one entry into it.
// A body of constants keeps the wording it has always had.
func (a *analyzer) composeBody(body *ast.BlockStmt) classification {
	var children []classification
	skippedDecl := false
	loops := false
	for _, stmt := range body.List {
		if d, ok := stmt.(*ast.DeclStmt); ok && compileTimeDecl(d) && !a.unsound(a.nodes[d]) {
			// A checked local type or const declaration executes no work.
			skippedDecl = true
			continue
		}
		switch stmt.(type) {
		case *ast.RangeStmt, *ast.ForStmt:
			loops = true
		}
		children = append(children, a.classifyStatement(stmt))
	}
	sum, cause, ok := a.combineStraightLine(body, children)
	if ok && len(sum.sizes) > 0 && loops {
		ok, cause = false, straightLoopCause
	}
	if !ok {
		return classification{
			reason: "the body is not a supported constant-time body: " + cause,
			cause:  cause,
		}
	}
	if len(sum.sizes) == 0 {
		evidence := "every statement in the body is a supported constant-time operation"
		if skippedDecl {
			evidence = "local types and constants add no runtime work. Every executable statement takes constant time"
		}
		// The reason states the proof, not the condition: assumptions are listed
		// separately, and settlement never reads reason text, so an established
		// bound keeps this same neutral wording.
		const reason = "the body performs only supported constant-time operations"
		if len(sum.assumptions) > 0 {
			return conditionalConstant([]string{evidence}, sum.assumptions, reason)
		}
		return constant([]string{evidence}, reason)
	}
	if !trailingReturn(body.List) {
		return classification{
			reason: "the body is not proved: a statement returns before the last one, so the body never " +
				"reaches every statement its bound charges",
			cause: "a statement returns before the body's last statement, so the statements behind it never run",
		}
	}
	return a.composeGrowingBody(sum)
}

// straightLoopCause is the root cause the composition reports for a body that
// holds a loop and would otherwise grow.
//
// A loop's bound is the cost of one entry into it, so what the body around it costs
// is exactly what the loop lifts decide: they read the statements before, between
// and after the loop, and refuse the ones they cannot vouch for. Adding the loop's
// per-entry bound to its neighbours here would state a whole-invocation bound the
// loop's own proof never made.
const straightLoopCause = "the body holds a loop and part of it grows with an input size, so what a body " +
	"holding a loop costs is the decision of the loop lifts, which read the statements around the loop and " +
	"settle what the growing part is worth beside it; this composition sums straight-line statements only"

// trailingReturn reports whether a body's only return statement is its last one,
// so every statement of the body is reached by an invocation that runs to the end.
func trailingReturn(statements []ast.Stmt) bool {
	for i, stmt := range statements {
		if _, ok := stmt.(*ast.ReturnStmt); ok && i != len(statements)-1 {
			return false
		}
	}
	return true
}

// composeGrowingBody states one body whose statements add up to a bound that grows.
//
// The evidence states only what this composition settled: the shape it read, the class
// its parts fall in, and the derivation from those parts to the sum. It says nothing
// about how many parts grow or what the others cost, because the combination never
// counted them and the bound does not need it — a part that grows in a size the sum
// already carries adds to that same size, a part that is constant adds a constant, and
// two parts over two independent sizes add the two lengths.
func (a *analyzer) composeGrowingBody(sum straightLineSum) classification {
	sizes := sum.rendered()
	evidence := []string{
		"the body holds no branch, loop, control transfer or call the rules did not prove, so every invocation " +
			"reaches each statement in order and reaches none of them twice",
	}
	// What the parts add up to and what the boundary costs are the facts every growing
	// composition states, so the body states them once from there and adds only what its
	// own shape settled.
	evidence = append(evidence, straightGrowthEvidence(sizes)...)
	evidence = append(evidence, "no statement returns before the body's end, so the statements behind one "+
		"another are reached by every invocation")
	reason := "the body is a straight line of supported operations, so its parts are charged once each where " +
		"they run and add up to " + straightBoundClause(sizes)
	return classifySizes(evidence, sum.assumptions, sizes, reason)
}

// compileTimeDecl reports whether stmt is a local type or constant
// declaration (including an empty group, which does no runtime work).
func compileTimeDecl(stmt *ast.DeclStmt) bool {
	g, ok := stmt.Decl.(*ast.GenDecl)
	return ok && (g.Tok == token.CONST || g.Tok == token.TYPE)
}
