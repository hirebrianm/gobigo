package analysis

import (
	"fmt"
	"go/ast"
	"go/token"

	"github.com/hirebrianm/gobigo/internal/syntax"
)

// classify walks the file once and records a result for every target.
//
// One traversal visits every node exactly once, so no subtree is rescanned and no
// node produces two results. The rules are pure functions of the syntax tree and
// the evidence, and their outcomes are memoized per node, so a statement that is
// also composed into its enclosing declaration's bound is evaluated once and not
// twice.
//
// The traversal descends on its own: a control structure's unknown result and the
// results of the statements inside it are produced by the same pass, because
// "what does this statement cost per execution" is a separate question from "how
// many times does the enclosing construct execute it".
//
// Results come out in discovery order because this walk and the discovery walk
// visit the same tree in the same depth-first pre-order, so no reordering is
// needed. Type expressions are not descended into: a union in a constraint is a
// binary expression and a generic instantiation is a call in the tree, but nothing
// evaluates type syntax, so recording one would report work the program never
// performs.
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

// recordFunction records the result of one function declaration or function
// literal, per invocation of it.
func (a *analyzer) recordFunction(decl ast.Node) {
	discovered := a.nodes[decl]
	if discovered == nil {
		return
	}
	switch node := decl.(type) {
	case *ast.FuncDecl:
		// Prove storage separately even when the time bound is unknown.
		classified := a.classifyDeclaration(node)
		classified.space = a.spaceFacts(node)
		a.add(discovered, TargetFunction, node.Name.Name, classified)
	case *ast.FuncLit:
		a.add(discovered, TargetClosure, "", a.classifyClosure(node))
	}
}

// recordExpression records the expression-level result of one call or binary
// operation, through the same memo the statement enclosing it composes, so the
// expression is evaluated once and reported once.
//
// One record can sit on an expression. A proved halving loop leaves the cumulative
// work of its guard comparison there, beside the statement record its body assignment
// carries, because a comparison is an expression and not a statement. The loop is
// visited first, so the record is here already and it rides along beside the
// classification and changes none of it. Only the very node the shape matched on
// carries one, never a subexpression of that guard.
func (a *analyzer) recordExpression(expr ast.Expr) {
	if discovered := a.nodes[expr]; discovered != nil {
		classified := a.classifyExpr(expr)
		classified.cumulative = a.cumulative[expr]
		a.add(discovered, TargetExpression, "", classified)
	}
}

// recordStatement records the result of one executable statement.
//
// A bare block and an empty statement are structural: they perform nothing of
// their own, so they get no record, and the statements they hold are recorded on
// their own.
func (a *analyzer) recordStatement(stmt ast.Stmt) {
	if isStructural(stmt) {
		return
	}
	if discovered := a.nodes[stmt]; discovered != nil {
		classified := a.classifyStatement(stmt)
		// The enclosing loop is visited before this statement, so a record for a
		// direct statement of a proved body is already here. It rides along beside
		// the classification and changes none of it.
		classified.cumulative = a.cumulative[stmt]
		a.add(discovered, TargetStatement, "", classified)
	}
}

// isStructural reports whether a statement is a container rather than an
// operation a function performs.
func isStructural(stmt ast.Stmt) bool {
	switch stmt.(type) {
	case *ast.BlockStmt, *ast.EmptyStmt:
		return true
	default:
		return false
	}
}

// recordPackageDeclaration records a package-level declaration.
//
// Initialization is neither a function invocation nor a statement execution, so a
// package-level declaration is reported as outside the scopes this package
// classifies rather than given a bound. The reason differs per keyword, because
// they do not run the same way: a var declaration is evaluated during
// initialization, while a const or type declaration performs no run-time work at
// all. The expressions a var declaration holds still get their own records, so no
// work disappears.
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

// classifyDeclaration classifies one function or method declaration per
// invocation.
//
// Compose the inclusive costs of the statements, including supported
// calls. An unresolved call leaves the declaration's bound unknown.
//
// A body whose only growing part is one proved loop is lifted first, under the narrow
// composition that loop's own rule states, because the ordinary composition sums
// every statement's per-execution bound and would either drop the loop's growth or
// refuse the body outright. A range loop, a pair of nested ranges, a halving loop and a
// pair of indexed loops and the dependent pair whose inner index runs over what the
// outer one leaves are the five, and a body holding one is not composed the ordinary
// way. One direct halving recursion is lifted beside them, from its own two statements
// and without walking its callee.
func (a *analyzer) classifyDeclaration(funcDecl *ast.FuncDecl) classification {
	if funcDecl.Body == nil {
		return unknown(fmt.Sprintf("%s is declared without a body; its cost is not established by this file",
			funcDecl.Name.Name))
	}
	if funcDecl.Type.TypeParams != nil {
		return unknown(fmt.Sprintf("%s is generic; its cost depends on type arguments this analysis does not see",
			funcDecl.Name.Name))
	}
	lifts := []func(*ast.FuncDecl) (classification, bool){a.composeLoop, a.composeHalving, a.composeRecursion,
		a.composeIndexed, a.composeTriangular}
	for _, lift := range lifts {
		if lifted, ok := lift(funcDecl); ok {
			return lifted
		}
	}
	// A recognized scan is not lifted. Its two cases are two conditional bounds of
	// two different inputs, and neither is the cost of the declaration, so the
	// declaration keeps an unknown single time and the cases ride beside it.
	if cases, ok := a.searchCase(funcDecl); ok {
		return cases
	}
	composed := a.composeBody(funcDecl.Body.List)
	if composed.supported() {
		return composed
	}
	return unsupported(funcDecl.Name.Name+" is not a supported constant-time function", composed.cause)
}

// classifyClosure classifies one function literal per invocation of the literal.
//
// The literal's own classification composes its body exactly as for a
// declaration. Whether and when it is invoked is a question for the enclosing
// code, and this result says nothing about it.
func (a *analyzer) classifyClosure(literal *ast.FuncLit) classification {
	if literal.Body == nil {
		return unknown("the function literal has no body; its cost is not established")
	}
	if literal.Type.TypeParams != nil {
		return unknown("the function literal is generic; its cost depends on type arguments this analysis " +
			"does not see")
	}
	composed := a.composeBody(literal.Body.List)
	if composed.supported() {
		return composed
	}
	return unsupported("the function literal is not a supported constant-time closure", composed.cause)
}

// composeBody composes the inclusive classification of a body's statements
// executed once.
//
// A body is constant only when every statement in it is constant: the cost of a
// body is the sum of the costs of what it performs, so one unsupported statement
// makes the whole unknown rather than being skipped. The unsupported statements
// are named by their root causes, so the reason points at them without repeating
// every explanation below them. The assumptions of the supported statements are
// carried up, so a body whose only weakness is an assumption stays conditional
// rather than collapsing to unknown.
//
// A statement whose bound grows with an input size is not a constant, so it is
// never summed into one here. This is the composition a function literal and every
// declaration that is not lifted use, and it is the reason a supported linear child
// cannot be collapsed into a Θ(1) in any context: the sum is over per-execution
// bounds and a growing bound is not one of them.
func (a *analyzer) composeBody(statements []ast.Stmt) classification {
	var failed causeSet
	var assumptions []string
	for _, stmt := range statements {
		child := a.classifyStatement(stmt)
		failed.add(child)
		if child.growing() {
			// The statement's assumptions are not carried up with it: the body
			// asserts nothing at all, so there is no bound for an assumption to
			// qualify.
			continue
		}
		assumptions = appendAssumptions(assumptions, child.assumptions...)
	}
	if cause := failed.text(); cause != "" {
		return classification{
			reason: "the body is not a supported constant-time body: " + cause,
			cause:  cause,
		}
	}
	if len(assumptions) > 0 {
		return conditionalConstant(
			[]string{"every statement in the body is a supported constant-time operation"},
			assumptions,
			"the body performs only supported constant-time operations, conditional on its assumptions",
		)
	}
	return constant(
		[]string{"every statement in the body is a supported constant-time operation"},
		"the body performs only supported constant-time operations",
	)
}
