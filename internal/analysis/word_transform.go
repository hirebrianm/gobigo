package analysis

import (
	"fmt"
	"go/ast"
	gobconstant "go/constant"
	"go/token"
	"go/types"
)

// An unsigned word transform is a free function that rearranges the bits of one
// unsigned integer it holds by value and hands one back of the same type, using
// nothing but the operations this analyzer already costs. A direct call to one
// carries that constant, so a chain of such declarations is cost from the inside
// out.
//
// The rule speaks for the callers of these declarations only. A declaration keeps
// the bound its own rules already give it, a leaf, a method leaf and a scan helper
// keep their own indexes and their own wording, no storage measure is stated, and
// no name, package or standard-library identity takes part.

// wordChain settles, by checker object, whether one free function of the analyzed
// scope is an unsigned word transform.
//
// One chain is shared by every file of a selection, and each candidate keeps the
// analyzer of the file that declares it, so a proof reads the syntax, the discovery
// records and the diagnostics of its own declaration whichever file asks for it.
// Resolution is lazy and memoized: a declaration is settled at most once, and one
// whose proof is running is never entered again, so a chain terminates. A chain
// that reaches a declaration already being proved has no first transform to settle
// it and stays unknown, which is what keeps a cycle from proving itself.
type wordChain struct {
	// candidates holds every declaration the signature gate admits, with the
	// analyzer that owns its file. A missing key holds no candidate.
	candidates map[*types.Func]wordCandidate
	// settled holds the verdict of each candidate whose proof finished.
	settled map[*types.Func]bool
	// proving holds the candidates whose proof is running, so a chain that returns
	// to one is refused instead of entered.
	proving map[*types.Func]bool
}

// wordCandidate is one declaration the rule can consider, with the analyzer that
// owns the file it is declared in.
type wordCandidate struct {
	owner       *analyzer
	declaration *ast.FuncDecl
}

func newWordChain() *wordChain {
	return &wordChain{
		candidates: map[*types.Func]wordCandidate{},
		settled:    map[*types.Func]bool{},
		proving:    map[*types.Func]bool{},
	}
}

// register records one candidate. The signature gate is cheap and stable, so it runs
// here and the body proof waits for the first call that needs it. A method and a
// declaration this shape does not describe are not candidates at all.
func (c *wordChain) register(function *types.Func, owner *analyzer, declaration *ast.FuncDecl) {
	if !wordSignature(function) {
		return
	}
	c.candidates[function] = wordCandidate{owner: owner, declaration: declaration}
}

// proved reports whether the whole declaration of one function is an unsigned word
// transform, settling the chain on first use.
func (c *wordChain) proved(function *types.Func) bool {
	if verdict, known := c.settled[function]; known {
		return verdict
	}
	candidate, considered := c.candidates[function]
	if !considered {
		return false
	}
	if c.proving[function] {
		// The chain reached a declaration that is already being proved, so there is
		// no transform below it to settle. Refuse this path and settle nothing here.
		return false
	}
	c.proving[function] = true
	verdict := candidate.owner.proveTransform(function, candidate.declaration)
	delete(c.proving, function)
	c.settled[function] = verdict
	return verdict
}

// proveTransform decides whether one candidate declaration is an unsigned word
// transform. The signature was settled when the declaration was registered, so what
// remains is the declaration's own health and its body.
//
// A name the checker rejected is refused here as well: go/types keeps a usable type
// for such a name, so the recovered signature alone cannot show the declaration was
// sound.
func (a *analyzer) proveTransform(function *types.Func, declaration *ast.FuncDecl) bool {
	// A chain settles a declaration once and every caller of the selection reads
	// the result, so the shared semantic premise decides it here.
	if _, valid := a.semanticValidity(declaration); !valid {
		return false
	}
	return a.transformBody(function, declaration)
}

// transformBody proves the body of one candidate: local constant declarations, at
// least one plain store into the declaration's own parameter, and one final return.
//
// The shape, the storage the body reads and the shift counts are settled before any
// statement is classified, so a declaration the rule refuses leaves no classification
// of its statements behind. Every statement that remains is then cost by the ordinary
// rules, which is what keeps this rule from admitting an operation the rest of the
// analyzer refuses, and what carries the shared argument gate of a nested call.
func (a *analyzer) transformBody(function *types.Func, declaration *ast.FuncDecl) bool {
	body := declaration.Body
	if body == nil || len(body.List) == 0 {
		return false
	}
	closing, ok := body.List[len(body.List)-1].(*ast.ReturnStmt)
	if !ok || len(closing.Results) != 1 {
		return false
	}
	// The signature gate fixed the parameter count, so the one parameter is the
	// object the body's stores and expressions are measured against.
	parameter := function.Signature().Params().At(0)
	stored := false
	var executable []ast.Stmt
	for _, statement := range body.List[:len(body.List)-1] {
		if local, ok := statement.(*ast.DeclStmt); ok {
			if group, isGen := local.Decl.(*ast.GenDecl); isGen && group.Tok == token.CONST {
				// A local constant declaration executes no work, so it carries no
				// per-execution cost to prove. This rule states its bound for local
				// constants alone, so a local type declaration does not qualify.
				continue
			}
		}
		assign, ok := statement.(*ast.AssignStmt)
		if !ok || assign.Tok != token.ASSIGN || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 ||
			a.objectOf(assign.Lhs[0]) != parameter {
			return false
		}
		if !a.wordExpression(assign.Rhs[0], parameter) {
			return false
		}
		stored = true
		executable = append(executable, statement)
	}
	if !stored || !a.wordExpression(closing.Results[0], parameter) {
		return false
	}
	for _, statement := range executable {
		if !constantPerExecution(a.classifyStatement(statement)) {
			return false
		}
	}
	return constantPerExecution(a.classifyStatement(closing))
}

// wordSignature reports whether one free function declares the shape of an unsigned
// word transform: no receiver, no type parameters and no variadic parameter, exactly
// one named parameter of unsigned integer type, and one unnamed result of that same
// type.
//
// The result has to be the parameter's own type, so a call hands back exactly what
// it was given and the chain stays one width from end to end.
func wordSignature(function *types.Func) bool {
	signature := function.Signature()
	if signature == nil || signature.Recv() != nil || signature.Variadic() {
		return false
	}
	if signature.TypeParams().Len() > 0 {
		return false
	}
	parameters := signature.Params()
	if parameters.Len() != 1 {
		return false
	}
	parameter := parameters.At(0)
	if parameter.Name() == "" || parameter.Name() == "_" || !isUnsignedInteger(parameter.Type()) {
		return false
	}
	results := signature.Results()
	return results.Len() == 1 && results.At(0).Name() == "" &&
		types.Identical(results.At(0).Type(), parameter.Type())
}

// isUnsignedInteger reports whether a type is an unsigned integer, aliases and named
// types resolved down to the basic type. A signed word can hold a negative value,
// and a shift or a mask over one is a different claim.
func isUnsignedInteger(typ types.Type) bool {
	info, ok := integerInfo(typ)
	return ok && info&types.IsUnsigned != 0
}

// wordExpression reports whether one expression is word work: the declaration's own
// parameter, a checked integer constant, a bitwise operation, a shift by a constant
// count, arithmetic between constants, which is how a mask is spelled, and a direct
// call of a transform this chain proved whose every argument is itself word work,
// measured by this same gate.
//
// The shape gate is what makes the rule's claim precise, and every expression it
// admits is still cost by the ordinary rules before the declaration is proved. A
// conversion, a selector, a method call, a variable shift, an index, a dereference, a
// division, a comparison, a unary operation and any read of storage the declaration
// does not hold stay out.
func (a *analyzer) wordExpression(expr ast.Expr, parameter *types.Var) bool {
	switch node := ast.Unparen(expr).(type) {
	case *ast.Ident:
		if a.objectOf(node) == parameter {
			return true
		}
		return a.wordConstant(node)
	case *ast.CallExpr:
		return a.wordCall(node, parameter)
	case *ast.BinaryExpr:
		switch node.Op {
		case token.SHL, token.SHR:
			return a.wordConstant(node.Y) && a.wordExpression(node.X, parameter)
		case token.AND, token.OR, token.XOR:
			return a.wordExpression(node.X, parameter) && a.wordExpression(node.Y, parameter)
		case token.ADD, token.SUB, token.MUL:
			return a.wordConstant(node.X) && a.wordConstant(node.Y)
		default:
			return false
		}
	default:
		// A literal is the one operand shape that is neither the parameter nor a
		// named constant, and every other shape wordConstant refuses.
		return a.wordConstant(expr)
	}
}

// wordCall reports whether one call inside a transform is a direct call of another
// transform the chain has proved, and whether every argument it passes is word work
// the same rule admits.
//
// The callee is the checker's own object, so a shadowing name, a function value, a
// method and a conversion are each refused rather than reasoned about. Each argument
// is measured by the same wordExpression gate against the same parameter the
// enclosing expression is measured against, so a nested call admits nothing its
// operands are not and a chain is proved from the inside out. The arity and the
// argument cost stay with the one gate every supported call shares, which runs when
// the body is cost.
func (a *analyzer) wordCall(call *ast.CallExpr, parameter *types.Var) bool {
	ident, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok {
		return false
	}
	callee, ok := a.evidence.object(ident).(*types.Func)
	if !ok || !wordSignature(callee) || !a.transforms.proved(callee) {
		return false
	}
	for _, argument := range call.Args {
		if !a.wordExpression(argument, parameter) {
			return false
		}
	}
	return true
}

// wordConstant reports whether one expression is an integer constant whose value the
// checker resolved, that the broken-constant index does not reach, and that is not
// below zero. A constant whose value depends on an import this analysis does not
// load resolves to no value at all, and a variable states no value.
func (a *analyzer) wordConstant(expr ast.Expr) bool {
	plain := ast.Unparen(expr)
	switch node := plain.(type) {
	case *ast.BasicLit:
		if node.Kind != token.INT {
			return false
		}
	case *ast.Ident:
		konst, ok := a.evidence.object(node).(*types.Const)
		if !ok || a.evidence.brokenConstants[konst] {
			return false
		}
	default:
		return false
	}
	if !a.evidence.resolved(plain) {
		return false
	}
	value := a.evidence.types[plain].Value
	return value != nil && value.Kind() == gobconstant.Int && gobconstant.Sign(value) >= 0
}

// wordActualRefusal refuses one transform call whose actuals rest on a name the
// checker rejected, which the shared argument gate does not reach: go/types keeps a
// usable type and value for a name the source declares twice, so the recovered
// shape alone cannot show the declaration was sound, and the argument cost gate
// costs a faulty read just as it costs a sound one.
func (a *analyzer) wordActualRefusal(name string, arguments []ast.Expr) (classification, bool) {
	for _, argument := range arguments {
		if a.wordActualIsBroken(argument) {
			return unknown(fmt.Sprintf("the argument of the call to %s rests on a name the type "+
				"checker rejected, so its cost is not classified", name)), true
		}
	}
	return classification{}, false
}

// wordActualIsBroken reports whether one actual argument rests on a name the
// checker rejected: a constant the broken-constant index reaches, a type name the
// broken-name index reaches, or a type whose own name that index reaches, compound
// argument included. The indexes are keyed by the checker's own objects, so a clean
// constant that shares a name with a faulty one, a sound alias and a diagnostic the
// indexes do not reach all keep the call. Both indexes empty leaves nothing to
// refuse, and the walk is skipped rather than visiting a deeply nested argument.
func (a *analyzer) wordActualIsBroken(argument ast.Expr) bool {
	if len(a.evidence.brokenConstants) == 0 && len(a.evidence.brokenTypeNames) == 0 {
		return false
	}
	broken := false
	ast.Inspect(argument, func(node ast.Node) bool {
		if broken {
			return false
		}
		if ident, ok := node.(*ast.Ident); ok {
			switch object := a.evidence.object(ident).(type) {
			case *types.Const:
				broken = a.evidence.brokenConstants[object]
			case *types.TypeName:
				broken = a.evidence.brokenTypeNames[object]
			}
		}
		if !broken {
			if expr, ok := node.(ast.Expr); ok {
				broken = wordTypeIsBroken(&a.evidence, a.evidence.typeOf(expr))
			}
		}
		return !broken
	})
	return broken
}

// wordTypeIsBroken reports whether one type is an alias or a named type whose own
// name the broken-name index reaches. The name is the type's object, read before
// unaliasing: unaliasing erases the name the source wrote, and the underlying type
// may be sound while the name is faulty.
func wordTypeIsBroken(ev *evidence, typ types.Type) bool {
	switch named := typ.(type) {
	case *types.Alias:
		return ev.brokenTypeNames[named.Obj()]
	case *types.Named:
		return ev.brokenTypeNames[named.Obj()]
	default:
		return false
	}
}

// wordDeclarationClause states what the chain proved about the callee's own
// declaration, which is the whole of what the call rests on.
const wordDeclarationClause = "that declaration is an unsigned word transform over one unsigned integer argument: " +
	"each invocation writes only its own parameter and makes a fixed number of calls to transforms this rule " +
	"already proved, so one invocation is an established unconditional Θ(1)"

// wordCallReason states the cost one supported transform call carries.
func wordCallReason(name string) string {
	return "call of the unsigned word transform " + name + ", whose own inclusive cost is Θ(1) per invocation"
}
