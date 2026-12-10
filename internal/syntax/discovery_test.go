package syntax_test

import (
	"fmt"
	"go/ast"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/syntax"
)

// enclosing returns the first ancestor of n of syntax type T, or nil.
func enclosing[T ast.Node](n *syntax.Node) *syntax.Node {
	for p := n.Parent; p != nil; p = p.Parent {
		if _, ok := p.Node.(T); ok {
			return p
		}
	}
	return nil
}

// enclosingAll returns every ancestor of n of syntax type T, innermost first.
func enclosingAll[T ast.Node](n *syntax.Node) []*syntax.Node {
	var out []*syntax.Node
	for p := n.Parent; p != nil; p = p.Parent {
		if _, ok := p.Node.(T); ok {
			out = append(out, p)
		}
	}
	return out
}

// isDescendantOf reports whether ancestor appears in n's parent chain.
func isDescendantOf(n, ancestor *syntax.Node) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if p == ancestor {
			return true
		}
	}
	return false
}

// nodeFor returns the discovered node wrapping a given syntax node, or nil.
// It ties an AST child pointer back to the discovered node so a relationship
// can be asserted without reconstructing the walk.
func nodeFor(fx fixture, target ast.Node) *syntax.Node {
	for _, n := range fx.file.Nodes {
		if n.Node == target {
			return n
		}
	}
	return nil
}

// typeName returns the unqualified go/ast type name of a node.
func typeName(n ast.Node) string {
	return strings.TrimPrefix(fmt.Sprintf("%T", n), "*ast.")
}

// receiverText renders a method receiver's type, including a pointer star.
func receiverText(f *ast.Field) string {
	t := f.Type
	star := ""
	if starExpr, ok := t.(*ast.StarExpr); ok {
		star = "*"
		t = starExpr.X
	}
	ident, ok := t.(*ast.Ident)
	if !ok {
		return "<not an identifier>"
	}
	return star + ident.Name
}

// TestDiscoverFunctionsAndMethods verifies that named functions and methods
// with value and pointer receivers are discovered as function declarations.
func TestDiscoverFunctionsAndMethods(t *testing.T) {
	src := "package demo\n\n" +
		"func Named() {}\n\n" +
		"type counter struct{ n int }\n\n" +
		"func (c counter) Value() int { return c.n }\n\n" +
		"func (c *counter) Increment() { c.n++ }\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	funcs := all[*ast.FuncDecl](fx)
	if len(funcs) != 3 {
		t.Fatalf("FuncDecl count = %d, want 3\n%s", len(funcs), describe(fx))
	}

	want := []struct {
		name     string
		receiver string
		returns  bool
	}{
		{name: "Named", receiver: "", returns: false},
		{name: "Value", receiver: "counter", returns: true},
		{name: "Increment", receiver: "*counter", returns: false},
	}
	for i, w := range want {
		decl, ok := funcs[i].Node.(*ast.FuncDecl)
		if !ok {
			t.Fatalf("node %d is %T, want *ast.FuncDecl", i, funcs[i].Node)
		}
		if decl.Name.Name != w.name {
			t.Errorf("FuncDecl %d name = %q, want %q", i, decl.Name.Name, w.name)
		}
		got := ""
		if decl.Recv != nil && len(decl.Recv.List) > 0 {
			got = receiverText(decl.Recv.List[0])
		}
		if got != w.receiver {
			t.Errorf("%s receiver = %q, want %q", w.name, got, w.receiver)
		}
		returns := decl.Type.Results != nil && len(decl.Type.Results.List) > 0
		if returns != w.returns {
			t.Errorf("%s returns a value = %v, want %v", w.name, returns, w.returns)
		}
		// A top-level declaration is not inside any function.
		if funcs[i].Func != nil {
			t.Errorf("%s has an enclosing function %q, want none", w.name, text(fx, funcs[i].Func))
		}
	}
}

// TestDiscoverGenericDeclarations verifies generic functions, generic types,
// methods on generic receiver types, and generic instantiation syntax.
func TestDiscoverGenericDeclarations(t *testing.T) {
	src := "package demo\n\n" +
		"func Max[T int | float64](a, b T) T {\n\tif a > b {\n\t\treturn a\n\t}\n\treturn b\n}\n\n" +
		"func Pick[K comparable, V any](m map[K]V, k K) V {\n\treturn m[k]\n}\n\n" +
		"type Pair[K comparable, V any] struct {\n\tkey K\n\tvalue V\n}\n\n" +
		"func (p Pair[K, V]) Key() K { return p.key }\n\n" +
		"func Use() int {\n\treturn Max[int](1, 2) + Pick[string, int](nil, \"a\")\n}\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	typeSpec := at[*ast.TypeSpec](t, fx, "Pair[K comparable, V any] struct {\n\tkey K\n\tvalue V\n}")
	if typeSpec.Node.(*ast.TypeSpec).TypeParams == nil {
		t.Error("the generic type declares no type parameters")
	}

	maxFunc := at[*ast.FuncDecl](t, fx,
		"func Max[T int | float64](a, b T) T {\n\tif a > b {\n\t\treturn a\n\t}\n\treturn b\n}")
	if maxFunc.Node.(*ast.FuncDecl).Type.TypeParams == nil {
		t.Error("the generic function declares no type parameters")
	}

	method := at[*ast.FuncDecl](t, fx, "func (p Pair[K, V]) Key() K { return p.key }")
	if method.Node.(*ast.FuncDecl).Recv == nil {
		t.Error("the method on a generic receiver type has no receiver")
	}
	if method.Node.(*ast.FuncDecl).Type.TypeParams != nil {
		t.Error("the method declares its own type parameters; only its receiver type is generic")
	}

	// A receiver type list and a call with two type arguments are index-list
	// expressions. A call with one type argument is not; that case is covered
	// by TestDiscoverInstantiationIsNotResolved.
	for _, want := range []string{"Pair[K, V]", "Pick[string, int]"} {
		at[*ast.IndexListExpr](t, fx, want)
	}
	at[*ast.IndexExpr](t, fx, "Max[int]")
}

// TestDiscoverInstantiationIsNotResolved verifies that generic instantiation
// syntax is discovered but not resolved: a call with a single type argument is
// reported as the same node kind as ordinary indexing, because telling them
// apart needs semantic information.
func TestDiscoverInstantiationIsNotResolved(t *testing.T) {
	src := "package demo\n\nfunc G[T any](x T) T {\n\treturn x\n}\n\n" +
		"func U(s []int) int {\n\treturn G[int](s[0]) + s[1]\n}\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	instantiation := at[*ast.IndexExpr](t, fx, "G[int]")
	indexing := at[*ast.IndexExpr](t, fx, "s[0]")
	if typeName(instantiation.Node) != typeName(indexing.Node) {
		t.Errorf("the instantiation is %T and the indexing is %T, want the same kind",
			instantiation.Node, indexing.Node)
	}
	for _, n := range []*syntax.Node{instantiation, indexing} {
		if !n.Range.Valid() {
			t.Errorf("%q has no valid source range", text(fx, n))
		}
		if n.Func == nil {
			t.Errorf("%q has no enclosing function", text(fx, n))
		}
	}
}

// TestDiscoverClosuresAndNestedFunctionLiterals verifies that function
// literals are discovered, that nesting is preserved, and that a closure's
// body is attributed to the closure rather than to the enclosing function.
func TestDiscoverClosuresAndNestedFunctionLiterals(t *testing.T) {
	const declText = "func F() {\n\ttotal := 0\n\touter := func() {\n\t\tinner := func() {\n\t\t\ttotal++\n\t\t}\n\t\t_ = inner\n\t}\n\t_ = outer\n}"
	src := "package demo\n\n" + declText + "\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	lits := all[*ast.FuncLit](fx)
	if len(lits) != 2 {
		t.Fatalf("FuncLit count = %d, want 2\n%s", len(lits), describe(fx))
	}
	outer, inner := lits[0], lits[1]
	if !isDescendantOf(inner, outer) {
		t.Error("the nested function literal is not inside the outer one")
	}

	decl := at[*ast.FuncDecl](t, fx, declText)

	increment := at[*ast.IncDecStmt](t, fx, "total++")
	if increment.Func != inner {
		t.Errorf("total++ is attributed to %q, want the inner function literal %q",
			text(fx, increment.Func), text(fx, inner))
	}
	if inner.Func != outer {
		t.Errorf("the inner function literal is attributed to %q, want the outer one %q",
			text(fx, inner.Func), text(fx, outer))
	}
	if outer.Func != decl {
		t.Errorf("the outer function literal is attributed to %q, want %q",
			text(fx, outer.Func), text(fx, decl))
	}
	if decl.Func != nil {
		t.Errorf("func F has an enclosing function %q, want none", text(fx, decl.Func))
	}
	// A closure's body must not be read as sequential execution of the
	// enclosing function: the statement sits inside both literals, and the
	// innermost one is the function it is attributed to.
	if got := len(enclosingAll[*ast.FuncLit](increment)); got != 2 {
		t.Errorf("total++ has %d enclosing function literals, want 2", got)
	}
	// The statement that binds the outer closure belongs to func F, not to
	// the closure it binds.
	binds := at[*ast.AssignStmt](t, fx,
		"outer := func() {\n\t\tinner := func() {\n\t\t\ttotal++\n\t\t}\n\t\t_ = inner\n\t}")
	if binds.Func != decl {
		t.Errorf("the closure binding is attributed to %q, want func F", text(fx, binds.Func))
	}
}

// TestDiscoverPackageLevelInitializerIsOutsideFunctionBodies verifies that
// package-level initializers are discovered with no enclosing function, and
// that the file root has neither a parent nor an enclosing function.
func TestDiscoverPackageLevelInitializerIsOutsideFunctionBodies(t *testing.T) {
	src := "package demo\n\nvar table = map[string]int{\"a\": 1}\n\nconst size = len(\"abc\")\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	if got := count[*ast.GenDecl](fx); got != 2 {
		t.Errorf("GenDecl count = %d, want 2", got)
	}
	if got := count[*ast.ValueSpec](fx); got != 2 {
		t.Errorf("ValueSpec count = %d, want 2", got)
	}

	call := at[*ast.CallExpr](t, fx, "len(\"abc\")")
	if call.Func != nil {
		t.Errorf("the package-level initializer is attributed to %q, want no enclosing function",
			text(fx, call.Func))
	}
	if got := len(enclosingAll[*ast.FuncDecl](call)); got != 0 {
		t.Errorf("the package-level initializer has %d enclosing functions, want 0", got)
	}
	if got := len(enclosingAll[*ast.FuncLit](call)); got != 0 {
		t.Errorf("the package-level initializer has %d enclosing function literals, want 0", got)
	}

	root := fx.file.Nodes[0]
	if _, ok := root.Node.(*ast.File); !ok {
		t.Fatalf("first discovered node is %T, want *ast.File", root.Node)
	}
	if root.Parent != nil {
		t.Errorf("the file root has a parent %q, want none", text(fx, root.Parent))
	}
	if root.Func != nil {
		t.Errorf("the file root has an enclosing function %q, want none", text(fx, root.Func))
	}
}

// TestDiscoverDeclarationsAndAssignments verifies package-level and local
// declarations, short variable declarations, ordinary and compound
// assignments, and increment and decrement statements.
func TestDiscoverDeclarationsAndAssignments(t *testing.T) {
	src := "package demo\n\nconst Pi = 3.14\n\nvar global = 1\n\nfunc F() {\n" +
		"\tvar local int\n\tconst held = 2\n" +
		"\tx := 3\n" +
		"\tx += 4\n\tx -= 1\n\tx *= 2\n\tx /= 2\n\tx %= 2\n" +
		"\tx &= 1\n\tx |= 2\n\tx ^= 3\n\tx &^= 1\n\tx <<= 1\n\tx >>= 1\n" +
		"\tx++\n\tx--\n" +
		"\tx, local = local, x\n" +
		"\t_ = global\n\t_ = Pi\n\t_ = held\n\t_ = local\n\t_ = x\n}\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	// Two package-level declarations plus the two local ones, each wrapped in
	// a declaration statement.
	if got := count[*ast.GenDecl](fx); got != 4 {
		t.Errorf("GenDecl count = %d, want 4", got)
	}
	if got := count[*ast.ValueSpec](fx); got != 4 {
		t.Errorf("ValueSpec count = %d, want 4", got)
	}
	if got := count[*ast.DeclStmt](fx); got != 2 {
		t.Errorf("DeclStmt count = %d, want 2", got)
	}
	if got := count[*ast.IncDecStmt](fx); got != 2 {
		t.Errorf("IncDecStmt count = %d, want 2", got)
	}

	// Every compound assignment is an assignment statement, discovered with
	// its own range.
	for _, want := range []string{
		"x := 3", "x += 4", "x -= 1", "x *= 2", "x /= 2", "x %= 2",
		"x &= 1", "x |= 2", "x ^= 3", "x &^= 1", "x <<= 1", "x >>= 1",
		"x, local = local, x",
	} {
		at[*ast.AssignStmt](t, fx, want)
	}
	at[*ast.IncDecStmt](t, fx, "x++")
	at[*ast.IncDecStmt](t, fx, "x--")

	// A short variable declaration is an assignment, not a value spec, so it
	// is not mistaken for a declaration that could carry no runtime cost.
	short := at[*ast.AssignStmt](t, fx, "x := 3")
	if short.Node.(*ast.AssignStmt).Tok.String() != ":=" {
		t.Errorf("short declaration token = %q, want :=", short.Node.(*ast.AssignStmt).Tok.String())
	}
	ordinary := at[*ast.AssignStmt](t, fx, "x, local = local, x")
	if ordinary.Node.(*ast.AssignStmt).Tok.String() != "=" {
		t.Errorf("ordinary assignment token = %q, want =", ordinary.Node.(*ast.AssignStmt).Tok.String())
	}
}

// TestDiscoverSequentialStatements verifies that the statements of a block
// are discovered in source order.
func TestDiscoverSequentialStatements(t *testing.T) {
	src := "package demo\n\nfunc F() {\n\ta := 1\n\tb := 2\n\tc := a + b\n\t_ = c\n}\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	var got []string
	for _, n := range fx.file.Nodes {
		if _, ok := n.Node.(*ast.AssignStmt); ok {
			got = append(got, text(fx, n))
		}
	}
	want := []string{"a := 1", "b := 2", "c := a + b", "_ = c"}
	if len(got) != len(want) {
		t.Fatalf("assignments = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("assignment %d = %q, want %q", i, got[i], want[i])
		}
	}

	// Each statement's parent is the shared block, so they are siblings.
	body := at[*ast.BlockStmt](t, fx, "{\n\ta := 1\n\tb := 2\n\tc := a + b\n\t_ = c\n}")
	for _, each := range want {
		stmt := at[*ast.AssignStmt](t, fx, each)
		if stmt.Parent != body {
			t.Errorf("%q has parent %q, want the function body", each, text(fx, stmt.Parent))
		}
	}
}

// TestDiscoverNestedLoops verifies loop nesting through the parent chain, and
// that an assignment inside two nested loops is distinguishable from one
// outside them.
func TestDiscoverNestedLoops(t *testing.T) {
	src := "package demo\n\nfunc F(a, b []int) int {\n\ttotal := 0\n" +
		"\tfor i := range a {\n\t\tfor j := range b {\n\t\t\ttotal += a[i] + b[j]\n\t\t}\n\t}\n" +
		"\treturn total\n}\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	loops := all[*ast.RangeStmt](fx)
	if len(loops) != 2 {
		t.Fatalf("RangeStmt count = %d, want 2\n%s", len(loops), describe(fx))
	}
	outer, inner := loops[0], loops[1]
	outerBody := nodeFor(fx, outer.Node.(*ast.RangeStmt).Body)

	if !isDescendantOf(inner, outer) {
		t.Error("the inner loop is not inside the outer loop")
	}
	if !isDescendantOf(inner, outerBody) {
		t.Error("the inner loop is not inside the outer loop's body")
	}

	nested := at[*ast.AssignStmt](t, fx, "total += a[i] + b[j]")
	if got := len(enclosingAll[*ast.RangeStmt](nested)); got != 2 {
		t.Errorf("the nested-loop assignment is inside %d range loops, want 2", got)
	}
	if !isDescendantOf(nested, inner) {
		t.Error("the nested-loop assignment is not inside the inner loop")
	}

	outside := at[*ast.AssignStmt](t, fx, "total := 0")
	if got := len(enclosingAll[*ast.RangeStmt](outside)); got != 0 {
		t.Errorf("the assignment outside the loops is inside %d range loops, want 0", got)
	}
}

// TestDiscoverIndependentNestedLoops verifies that two independent nested
// traversals keep their own nesting rather than collapsing into one.
func TestDiscoverIndependentNestedLoops(t *testing.T) {
	src := "package demo\n\nfunc F(a, b []int) {\n" +
		"\tfor _, x := range a {\n\t\tfor _, y := range b {\n\t\t\t_ = x\n\t\t\t_ = y\n\t\t}\n\t}\n}\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	loops := all[*ast.RangeStmt](fx)
	if len(loops) != 2 {
		t.Fatalf("RangeStmt count = %d, want 2", len(loops))
	}
	if !isDescendantOf(loops[1], loops[0]) {
		t.Error("the second loop is not nested inside the first")
	}
	for _, want := range []string{"_ = x", "_ = y"} {
		stmt := at[*ast.AssignStmt](t, fx, want)
		if got := len(enclosingAll[*ast.RangeStmt](stmt)); got != 2 {
			t.Errorf("%q is inside %d range loops, want 2", want, got)
		}
		if stmt.Func != loops[1].Func {
			t.Errorf("%q has a different enclosing function than the inner loop", want)
		}
	}
}

// TestDiscoverConditionalBranches verifies conditional nesting, and that an
// expression inside a loop condition is distinguishable from one in the body.
func TestDiscoverConditionalBranches(t *testing.T) {
	src := "package demo\n\nfunc F(a []int) int {\n\ttotal := 0\n" +
		"\tfor i := 0; i < len(a); i++ {\n\t\tif a[i] > 0 {\n\t\t\ttotal += a[i]\n\t\t} else {\n\t\t\ttotal--\n\t\t}\n\t}\n" +
		"\treturn total\n}\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	condition := at[*ast.BinaryExpr](t, fx, "i < len(a)")
	loop := enclosing[*ast.ForStmt](condition)
	if loop == nil {
		t.Fatal("the loop condition is not inside a for statement")
	}
	loopBody := nodeFor(fx, loop.Node.(*ast.ForStmt).Body)

	condCall := at[*ast.CallExpr](t, fx, "len(a)")
	if isDescendantOf(condCall, loopBody) {
		t.Error("the loop condition is reported as being inside the loop body")
	}
	bodyIndex := at[*ast.IndexExpr](t, fx, "a[i]")
	if !isDescendantOf(bodyIndex, loopBody) {
		t.Error("the body's index expression is not inside the loop body")
	}
	if isDescendantOf(bodyIndex, condition) {
		t.Error("a body expression is reported inside the loop condition")
	}

	if got := count[*ast.IfStmt](fx); got != 1 {
		t.Errorf("IfStmt count = %d, want 1", got)
	}
	const ifText = "if a[i] > 0 {\n\t\t\ttotal += a[i]\n\t\t} else {\n\t\t\ttotal--\n\t\t}"
	branch := at[*ast.IfStmt](t, fx, ifText)
	if got := len(enclosingAll[*ast.IfStmt](branch)); got != 0 {
		t.Errorf("the if statement is inside %d if statements, want 0", got)
	}
	if got := len(enclosingAll[*ast.ForStmt](branch)); got != 1 {
		t.Errorf("the if statement is inside %d for loops, want 1", got)
	}

	thenBody := nodeFor(fx, branch.Node.(*ast.IfStmt).Body)
	elseBody := nodeFor(fx, branch.Node.(*ast.IfStmt).Else)
	addition := at[*ast.AssignStmt](t, fx, "total += a[i]")
	if !isDescendantOf(addition, thenBody) {
		t.Error("the then-branch assignment is not inside the then body")
	}
	if isDescendantOf(addition, elseBody) {
		t.Error("the then-branch assignment is reported inside the else body")
	}
	decrement := at[*ast.IncDecStmt](t, fx, "total--")
	if !isDescendantOf(decrement, elseBody) {
		t.Error("the else-branch statement is not inside the else body")
	}
}

// TestDiscoverSwitchAndSelectCases verifies switch, type-switch, and select
// statements together with their case and communication clauses.
func TestDiscoverSwitchAndSelectCases(t *testing.T) {
	src := "package demo\n\nfunc F(v any, ch chan int) {\n" +
		"\tswitch x := v.(type) {\n\tcase int:\n\t\t_ = x\n\tcase string:\n\t\t_ = x\n\tdefault:\n\t\t_ = x\n\t}\n" +
		"\tselect {\n\tcase <-ch:\n\t\t_ = 1\n\tdefault:\n\t\t_ = 2\n\t}\n}\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	for _, tt := range []struct {
		kind string
		want int
	}{
		{kind: "TypeSwitchStmt", want: 1},
		{kind: "CaseClause", want: 3},
		{kind: "CommClause", want: 2},
		{kind: "SelectStmt", want: 1},
	} {
		if got := countByName(fx, tt.kind); got != tt.want {
			t.Errorf("%s count = %d, want %d", tt.kind, got, tt.want)
		}
	}

	// Every clause belongs to its own control structure, and no clause is
	// attributed to the enclosing block.
	for _, n := range fx.file.Nodes {
		switch n.Node.(type) {
		case *ast.CaseClause:
			if enclosing[*ast.TypeSwitchStmt](n) == nil {
				t.Errorf("case clause %q has no enclosing type switch", text(fx, n))
			}
		case *ast.CommClause:
			if enclosing[*ast.SelectStmt](n) == nil {
				t.Errorf("communication clause %q has no enclosing select", text(fx, n))
			}
		}
	}
}

// TestDiscoverSwitchStatementAndFallthrough verifies an expression switch and
// a fallthrough clause.
func TestDiscoverSwitchStatementAndFallthrough(t *testing.T) {
	src := "package demo\n\nfunc F(n int) {\n\tswitch n {\n\tcase 0:\n\t\tfallthrough\n\tcase 1:\n\t\t_ = n\n\t}\n}\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	if got := countByName(fx, "SwitchStmt"); got != 1 {
		t.Errorf("SwitchStmt count = %d, want 1", got)
	}
	if got := countByName(fx, "CaseClause"); got != 2 {
		t.Errorf("CaseClause count = %d, want 2", got)
	}

	branch := at[*ast.BranchStmt](t, fx, "fallthrough")
	if branch.Node.(*ast.BranchStmt).Tok.String() != "fallthrough" {
		t.Errorf("branch token = %q, want fallthrough", branch.Node.(*ast.BranchStmt).Tok.String())
	}
	clause := enclosing[*ast.CaseClause](branch)
	if clause == nil {
		t.Fatal("fallthrough has no enclosing case clause")
	}
	if enclosing[*ast.SwitchStmt](clause) == nil {
		t.Error("the case clause has no enclosing switch")
	}
}

// TestDiscoverLabelsAndBranchStatements verifies labeled statements and the
// break, continue, and goto branch statements.
func TestDiscoverLabelsAndBranchStatements(t *testing.T) {
	src := "package demo\n\nfunc F(a []int) {\nloop:\n\tfor i := range a {\n" +
		"\t\tif i == 0 {\n\t\t\tcontinue\n\t\t}\n\t\tif i == 1 {\n\t\t\tbreak loop\n\t\t}\n" +
		"\t\tgoto done\n\t}\ndone:\n\t_ = 0\n}\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	labels := all[*ast.LabeledStmt](fx)
	if len(labels) != 2 {
		t.Fatalf("LabeledStmt count = %d, want 2\n%s", len(labels), describe(fx))
	}
	gotLabels := []string{
		labels[0].Node.(*ast.LabeledStmt).Label.Name,
		labels[1].Node.(*ast.LabeledStmt).Label.Name,
	}
	if gotLabels[0] != "loop" || gotLabels[1] != "done" {
		t.Errorf("labels = %q, want [loop done]", gotLabels)
	}

	// A label and the statement it labels are one unit: the labeled statement
	// belongs to the enclosing block and the loop is its child.
	if enclosing[*ast.BlockStmt](labels[0]) == nil {
		t.Error("the labeled loop has no enclosing block")
	}
	if _, ok := labels[0].Node.(*ast.LabeledStmt).Stmt.(*ast.RangeStmt); !ok {
		t.Errorf("the labeled statement is %T, want *ast.RangeStmt",
			labels[0].Node.(*ast.LabeledStmt).Stmt)
	}

	branches := all[*ast.BranchStmt](fx)
	if len(branches) != 3 {
		t.Fatalf("BranchStmt count = %d, want 3\n%s", len(branches), describe(fx))
	}
	got := make([]string, 0, len(branches))
	for _, b := range branches {
		got = append(got, b.Node.(*ast.BranchStmt).Tok.String())
	}
	want := []string{"continue", "break", "goto"}
	if len(got) != len(want) {
		t.Fatalf("branch tokens = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("branch %d = %q, want %q", i, got[i], want[i])
		}
	}
	breakStmt := branches[1].Node.(*ast.BranchStmt)
	if breakStmt.Label == nil || breakStmt.Label.Name != "loop" {
		t.Errorf("the break does not name its label: %+v", breakStmt.Label)
	}
}

// TestDiscoverGoAndDeferStatements verifies go and defer statements and the
// channel send inside a goroutine body.
func TestDiscoverGoAndDeferStatements(t *testing.T) {
	src := "package demo\n\nfunc F(ch chan int, done chan struct{}) {\n" +
		"\tdefer close(done)\n\tgo func() {\n\t\tch <- 1\n\t}()\n}\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	for _, tt := range []struct {
		kind string
		want int
	}{
		{kind: "DeferStmt", want: 1},
		{kind: "GoStmt", want: 1},
		{kind: "SendStmt", want: 1},
		{kind: "FuncLit", want: 1},
	} {
		if got := countByName(fx, tt.kind); got != tt.want {
			t.Errorf("%s count = %d, want %d", tt.kind, got, tt.want)
		}
	}

	send := at[*ast.SendStmt](t, fx, "ch <- 1")
	if got := len(enclosingAll[*ast.GoStmt](send)); got != 1 {
		t.Errorf("the channel send is inside %d go statements, want 1", got)
	}
	deferred := at[*ast.CallExpr](t, fx, "close(done)")
	if enclosing[*ast.DeferStmt](deferred) == nil {
		t.Error("close(done) is not inside a defer statement")
	}
	if enclosing[*ast.GoStmt](deferred) != nil {
		t.Error("close(done) is reported inside a go statement")
	}
}

// TestDiscoverExpressions verifies that the expression forms relevant to
// later complexity analysis are discovered with their own source ranges.
func TestDiscoverExpressions(t *testing.T) {
	src := "package demo\n\n" +
		"type point struct{ x int }\n\n" +
		"func F(a []int, ch chan int, v any) int {\n" +
		"\tvar p point\n" +
		"\tx := len(a)\n" +
		"\ty := a[0]\n" +
		"\tz := a[1:2]\n" +
		"\tq := a[1:2:3]\n" +
		"\ts := p.x\n" +
		"\tr := &x\n" +
		"\tn := -x\n" +
		"\tb := x + y * z\n" +
		"\tc := F(a, ch)\n" +
		"\tconv := int(x)\n" +
		"\tvv := []int{1, 2}\n" +
		"\tm := map[string]int{\"k\": 1}\n" +
		"\tarr := [2]int{}\n" +
		"\t_ = <-ch\n" +
		"\t_ = v.(int)\n" +
		"\t_ = y\n\t_ = z\n\t_ = q\n\t_ = s\n\t_ = r\n\t_ = n\n\t_ = b\n" +
		"\t_ = c\n\t_ = conv\n\t_ = vv\n\t_ = m\n\t_ = arr\n" +
		"\treturn x\n}\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	tests := []struct {
		kind   string
		want   string
		locate func(string) *syntax.Node
	}{
		{kind: "Ident", want: "p", locate: func(w string) *syntax.Node { return at[*ast.Ident](t, fx, w) }},
		{kind: "BasicLit", want: "1", locate: func(w string) *syntax.Node { return at[*ast.BasicLit](t, fx, w) }},
		{kind: "CallExpr", want: "len(a)", locate: func(w string) *syntax.Node { return at[*ast.CallExpr](t, fx, w) }},
		{kind: "IndexExpr", want: "a[0]", locate: func(w string) *syntax.Node { return at[*ast.IndexExpr](t, fx, w) }},
		{kind: "SliceExpr", want: "a[1:2]", locate: func(w string) *syntax.Node { return at[*ast.SliceExpr](t, fx, w) }},
		{kind: "SliceExpr", want: "a[1:2:3]", locate: func(w string) *syntax.Node { return at[*ast.SliceExpr](t, fx, w) }},
		{kind: "SelectorExpr", want: "p.x", locate: func(w string) *syntax.Node { return at[*ast.SelectorExpr](t, fx, w) }},
		{kind: "UnaryExpr", want: "&x", locate: func(w string) *syntax.Node { return at[*ast.UnaryExpr](t, fx, w) }},
		{kind: "UnaryExpr", want: "-x", locate: func(w string) *syntax.Node { return at[*ast.UnaryExpr](t, fx, w) }},
		{kind: "BinaryExpr", want: "x + y * z", locate: func(w string) *syntax.Node { return at[*ast.BinaryExpr](t, fx, w) }},
		{kind: "BinaryExpr", want: "y * z", locate: func(w string) *syntax.Node { return at[*ast.BinaryExpr](t, fx, w) }},
		{kind: "CallExpr", want: "F(a, ch)", locate: func(w string) *syntax.Node { return at[*ast.CallExpr](t, fx, w) }},
		{kind: "CallExpr", want: "int(x)", locate: func(w string) *syntax.Node { return at[*ast.CallExpr](t, fx, w) }},
		{kind: "CompositeLit", want: "[]int{1, 2}", locate: func(w string) *syntax.Node { return at[*ast.CompositeLit](t, fx, w) }},
		{kind: "CompositeLit", want: "map[string]int{\"k\": 1}", locate: func(w string) *syntax.Node { return at[*ast.CompositeLit](t, fx, w) }},
		{kind: "CompositeLit", want: "[2]int{}", locate: func(w string) *syntax.Node { return at[*ast.CompositeLit](t, fx, w) }},
		{kind: "KeyValueExpr", want: "\"k\": 1", locate: func(w string) *syntax.Node { return at[*ast.KeyValueExpr](t, fx, w) }},
		// A channel receive is a unary expression whose operator is <-; the
		// go/ast package has no separate channel-receive node.
		{kind: "UnaryExpr", want: "<-ch", locate: func(w string) *syntax.Node { return at[*ast.UnaryExpr](t, fx, w) }},
		{kind: "TypeAssertExpr", want: "v.(int)", locate: func(w string) *syntax.Node { return at[*ast.TypeAssertExpr](t, fx, w) }},
	}
	for _, tt := range tests {
		t.Run(tt.kind+" "+tt.want, func(t *testing.T) {
			node := tt.locate(tt.want)
			if node == nil {
				t.Fatalf("no %s with source text %q", tt.kind, tt.want)
			}
			if got := typeName(node.Node); got != tt.kind {
				t.Errorf("node kind = %q, want %q", got, tt.kind)
			}
			if !node.Range.Valid() {
				t.Error("the expression has no valid source range")
			}
		})
	}

	// The channel receive is identified by its operator rather than by a
	// distinct node kind.
	receive := at[*ast.UnaryExpr](t, fx, "<-ch")
	if op := receive.Node.(*ast.UnaryExpr).Op.String(); op != "<-" {
		t.Errorf("receive operator = %q, want <-", op)
	}

	// Nested expressions belong to the expression that contains them.
	outer := at[*ast.BinaryExpr](t, fx, "x + y * z")
	inner := at[*ast.BinaryExpr](t, fx, "y * z")
	if !isDescendantOf(inner, outer) {
		t.Error("the nested binary expression is not inside its parent")
	}
	call := at[*ast.CallExpr](t, fx, "F(a, ch)")
	args := call.Node.(*ast.CallExpr).Args
	if len(args) != 2 {
		t.Fatalf("the call has %d arguments, want 2", len(args))
	}
	for i, arg := range args {
		node := nodeFor(fx, arg)
		if node == nil {
			t.Errorf("call argument %d was not discovered", i)
			continue
		}
		if !isDescendantOf(node, call) {
			t.Errorf("call argument %q is not inside the call expression", text(fx, node))
		}
	}
}

// countByName counts discovered nodes whose unqualified go/ast type name
// matches, for table assertions over several kinds.
func countByName(fx fixture, name string) int {
	n := 0
	for _, node := range fx.file.Nodes {
		if typeName(node.Node) == name {
			n++
		}
	}
	return n
}

// TestDiscoverControlStructureHeaders verifies that initializers, conditions,
// and post statements belong to the control structure rather than to its body.
func TestDiscoverControlStructureHeaders(t *testing.T) {
	src := "package demo\n\nfunc F(a []int) int {\n" +
		"\tif v := len(a); v > 0 {\n\t\tfor i := 0; i < v; i++ {\n\t\t\t_ = a[i]\n\t\t}\n\t}\n\treturn 0\n}\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	const ifText = "if v := len(a); v > 0 {\n\t\tfor i := 0; i < v; i++ {\n\t\t\t_ = a[i]\n\t\t}\n\t}"
	ifStmt := at[*ast.IfStmt](t, fx, ifText)
	init := nodeFor(fx, ifStmt.Node.(*ast.IfStmt).Init)
	if init == nil {
		t.Fatal("the if statement has no initializer")
	}
	if !isDescendantOf(at[*ast.CallExpr](t, fx, "len(a)"), init) {
		t.Error("the if initializer does not contain len(a)")
	}
	if !isDescendantOf(init, ifStmt) {
		t.Error("the if initializer is not inside the if statement")
	}
	ifBody := nodeFor(fx, ifStmt.Node.(*ast.IfStmt).Body)
	if isDescendantOf(init, ifBody) {
		t.Error("the if initializer is reported inside the if body")
	}

	forStmt := at[*ast.ForStmt](t, fx, "for i := 0; i < v; i++ {\n\t\t\t_ = a[i]\n\t\t}")
	if !isDescendantOf(forStmt, ifStmt) {
		t.Error("the for statement is not inside the if statement")
	}
	forNode := forStmt.Node.(*ast.ForStmt)
	cond := nodeFor(fx, forNode.Cond)
	post := nodeFor(fx, forNode.Post)
	body := nodeFor(fx, forNode.Body)
	if cond == nil || post == nil || body == nil {
		t.Fatal("the for statement is missing a condition, post statement, or body")
	}

	if _, ok := post.Node.(*ast.IncDecStmt); !ok {
		t.Errorf("the for post statement is %T, want *ast.IncDecStmt", post.Node)
	}
	if isDescendantOf(post, cond) {
		t.Error("the post statement is reported inside the condition")
	}
	if isDescendantOf(cond, body) {
		t.Error("the condition is reported inside the loop body")
	}
	if !isDescendantOf(at[*ast.IndexExpr](t, fx, "a[i]"), body) {
		t.Error("the loop body statement is not inside the loop body")
	}
	// The loop's own header statements belong to the loop. The if
	// initializer belongs to the if statement, not to the nested loop.
	for _, header := range []*syntax.Node{cond, post} {
		if !isDescendantOf(header, forStmt) {
			t.Errorf("%q is not inside the for statement", text(fx, header))
		}
	}
	if isDescendantOf(init, forStmt) {
		t.Error("the if initializer is reported inside the nested for statement")
	}
}

// TestDiscoverNestedBlocks verifies that nested statement blocks are
// discovered and nested through the parent chain.
func TestDiscoverNestedBlocks(t *testing.T) {
	src := "package demo\n\nfunc F() {\n\tif true {\n\t\tfor {\n\t\t\t{\n\t\t\t\t_ = 1\n\t\t\t}\n\t\t}\n\t}\n}\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	blocks := all[*ast.BlockStmt](fx)
	if len(blocks) != 4 {
		t.Fatalf("BlockStmt count = %d, want 4\n%s", len(blocks), describe(fx))
	}
	innermost := blocks[len(blocks)-1]
	for _, b := range blocks[:len(blocks)-1] {
		if !isDescendantOf(innermost, b) {
			t.Errorf("the innermost block is not inside %q", text(fx, b))
		}
	}
}

// TestDiscoverShadowedBuiltinIdentifiers verifies that discovery makes no
// built-in determination: a shadowed name is reported exactly as a genuine
// one, because resolving it needs semantic information GoBigO does not have.
func TestDiscoverShadowedBuiltinIdentifiers(t *testing.T) {
	const shadowed = "package demo\n\nfunc F(a []int) int {\n" +
		"\tlen := func([]int) int { return 0 }\n" +
		"\tappend := func(s []int, v int) []int { return s }\n" +
		"\tmake := func(int) int { return 0 }\n" +
		"\tnew := func() int { return 0 }\n" +
		"\treturn len(a) + append(nil, 1)[0] + make(1) + new()\n}\n"
	const genuine = "package demo\n\nfunc F(a []int) int {\n" +
		"\treturn len(a) + append(a, 1)[0] + make([]int, 1)[0] + new(int)\n}\n"

	names := []string{"len", "append", "make", "new"}
	for _, tt := range []struct {
		name string
		src  string
	}{
		{name: "shadowed built-in names", src: shadowed},
		{name: "genuine built-in names", src: genuine},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fx := discoverSource(t, tt.src)
			requireComplete(t, fx)

			for _, name := range names {
				found := false
				for _, c := range all[*ast.CallExpr](fx) {
					call := c.Node.(*ast.CallExpr)
					ident, ok := call.Fun.(*ast.Ident)
					if !ok || ident.Name != name {
						continue
					}
					found = true
					// Reported as a call on an identifier. Whether that
					// identifier is a built-in, a variable, or a type is not
					// determined here.
					if c.Func == nil {
						t.Errorf("%s(...) has no enclosing function", name)
					}
					if !c.Range.Valid() {
						t.Errorf("%s(...) has no valid source range", name)
					}
				}
				if !found {
					t.Errorf("no call to %q discovered", name)
				}
			}
		})
	}

	// The shadowing declarations are ordinary short variable declarations,
	// discovered like any other name.
	fx := discoverSource(t, shadowed)
	requireComplete(t, fx)
	for _, name := range names {
		declared := false
		for _, a := range all[*ast.AssignStmt](fx) {
			for _, lhs := range a.Node.(*ast.AssignStmt).Lhs {
				if ident, ok := lhs.(*ast.Ident); ok && ident.Name == name {
					declared = true
				}
			}
		}
		if !declared {
			t.Errorf("the shadowing declaration of %q was not discovered", name)
		}
	}
}

// TestDiscoverTraversalOrder verifies the documented depth-first pre-order: a
// node is reported before its children, and siblings in source order.
func TestDiscoverTraversalOrder(t *testing.T) {
	src := "package demo\n\nfunc F() {\n\tx := 1\n}\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	got := make([]string, 0, len(fx.file.Nodes))
	for _, n := range fx.file.Nodes {
		got = append(got, typeName(n.Node))
	}
	want := []string{
		"File",
		"Ident", // package name
		"FuncDecl",
		"Ident", // function name
		"FuncType",
		"FieldList", // parameter list
		"BlockStmt",
		"AssignStmt",
		"Ident", // x
		"BasicLit",
	}
	if len(got) != len(want) {
		t.Fatalf("discovered %d nodes %q, want %d %q", len(got), got, len(want), want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("node %d = %q, want %q; full order: %q", i, got[i], want[i], got)
		}
	}
}

// TestDiscoverReportsEachNodeOnce verifies that no node is reported twice,
// that every relationship points at a discovered node, and that parents are
// reported before their children.
func TestDiscoverReportsEachNodeOnce(t *testing.T) {
	src := "package demo\n\n// Doc comment.\nfunc F(a []int) int {\n\ttotal := 0\n" +
		"\tfor _, v := range a {\n\t\tif v > 0 {\n\t\t\ttotal += v\n\t\t}\n\t}\n\treturn total\n}\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	seen := make(map[ast.Node]bool, len(fx.file.Nodes))
	discovered := make(map[*syntax.Node]bool, len(fx.file.Nodes))
	for _, n := range fx.file.Nodes {
		if seen[n.Node] {
			t.Errorf("%T reported more than once", n.Node)
		}
		seen[n.Node] = true
		discovered[n] = true
	}
	for _, n := range fx.file.Nodes {
		if n.Parent != nil && !discovered[n.Parent] {
			t.Errorf("%T has a parent that was not discovered", n.Node)
		}
		if n.Func != nil && !discovered[n.Func] {
			t.Errorf("%T has an enclosing function that was not discovered", n.Node)
		}
		if n.Parent == nil {
			continue
		}
		// Pre-order means a parent is reported no later than its children and
		// starts no further into the source than they do.
		if n.Range.Valid() && n.Parent.Range.Valid() &&
			n.Parent.Range.Start.Offset > n.Range.Start.Offset {
			t.Errorf("%T at offset %d has a parent starting at %d",
				n.Node, n.Range.Start.Offset, n.Parent.Range.Start.Offset)
		}
	}

	roots := 0
	for i, n := range fx.file.Nodes {
		if _, ok := n.Node.(*ast.File); ok {
			if i != 0 {
				t.Errorf("the file root is reported at index %d, want 0", i)
			}
			roots++
		}
	}
	if roots != 1 {
		t.Errorf("the file root is reported %d times, want 1", roots)
	}
}

// TestDiscoverSharedSourcePositions verifies that nodes occupying the exact
// same source range are each reported once, in a stable order that puts the
// enclosing node first, and that repeated discovery reproduces that order.
func TestDiscoverSharedSourcePositions(t *testing.T) {
	src := "package demo\n\nfunc F(a []int) int { return len(a) }\n"
	fx := discoverSource(t, src)
	requireComplete(t, fx)

	// A result list carrying a single result occupies exactly the same range as
	// that result, so two nodes share a position without ambiguity. A parameter
	// list does not: it spans its parentheses as well.
	results := at[*ast.FieldList](t, fx, "int")
	result := at[*ast.Field](t, fx, "int")
	if results.Range != result.Range {
		t.Fatalf("the result list range %v differs from its result %v; "+
			"the fixture must produce a shared position", results.Range, result.Range)
	}

	shared := 0
	for i := range fx.file.Nodes {
		for j := i + 1; j < len(fx.file.Nodes); j++ {
			a, b := fx.file.Nodes[i], fx.file.Nodes[j]
			if !a.Range.Valid() || a.Range != b.Range {
				continue
			}
			shared++
			// Pre-order reports the enclosing node first, never after it.
			if a.Parent == b {
				t.Errorf("%T at index %d follows its parent %T at index %d", b.Node, j, a.Node, i)
			}
		}
	}
	if shared == 0 {
		t.Fatal("no two nodes share a source range; the fixture must produce one")
	}

	// Repeated discovery reproduces the whole sequence, shared positions
	// included, so the order never depends on anything but the syntax tree.
	again := discoverSource(t, src)
	if len(again.file.Nodes) != len(fx.file.Nodes) {
		t.Fatalf("repeated discovery reported %d nodes, want %d",
			len(again.file.Nodes), len(fx.file.Nodes))
	}
	for i := range fx.file.Nodes {
		want, got := fx.file.Nodes[i], again.file.Nodes[i]
		if typeName(got.Node) != typeName(want.Node) || got.Range != want.Range {
			t.Errorf("node %d = %T %v, want %T %v",
				i, got.Node, got.Range, want.Node, want.Range)
		}
	}
}
