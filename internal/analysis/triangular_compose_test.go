package analysis

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"testing"
)

// composeFixture is the pair of dependent indexed loops, written the way the rule
// recognizes it, so the declaration under the lift is the one the counts belong to.
const composeFixture = `package demo

func CountEqualPairs(values []int) int {
	n := len(values)
	count := 0
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			if values[i] == values[j] {
				count++
			}
		}
	}
	return count
}
`

// parsePair returns the declaration of that fixture and the outer loop of its pair.
func parsePair(t *testing.T) (*ast.FuncDecl, *ast.ForStmt) {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "demo.go", composeFixture, 0)
	if err != nil {
		t.Fatalf("the fixture does not parse: %v", err)
	}
	declaration, ok := file.Decls[0].(*ast.FuncDecl)
	if !ok {
		t.Fatal("the fixture declares no function")
	}
	loop, ok := declaration.Body.List[2].(*ast.ForStmt)
	if !ok {
		t.Fatal("the third statement of the body is not the outer loop")
	}
	return declaration, loop
}

// Hold the shape fixed and vary the cached cost independently of the counts.
func TestComposeTriangularRefusesCountsAlone(t *testing.T) {
	declaration, loop := parsePair(t)
	fact := Triangular{
		Size:        Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"},
		Certainty:   CertaintyConditional,
		Assumptions: []string{triangularAssumption},
	}
	a := &analyzer{statements: map[ast.Stmt]classification{}}

	a.statements[loop] = a.triangularLoop(triangularShape{fact: fact})
	if cached := a.statements[loop]; cached.triangular == nil || cached.bound.Supported() {
		t.Fatal("a failed cost proof should preserve only the counts")
	}
	if lifted, ok := a.composeTriangular(declaration); ok {
		t.Errorf("the counts alone lifted %s", lifted.bound.Expression)
	}

	bound := triangularBound(triangularTimeEvidence("n"), triangularLoopReason("n"), fact).bound
	unproved := bound
	unproved.Evidence = nil
	a.statements[loop] = classification{bound: unproved, triangular: &fact}
	if _, ok := a.composeTriangular(declaration); ok {
		t.Error("accepted a matching size without cost evidence")
	}

	other := bound
	other.Dimension = Dimension{Name: "xs", Symbol: "m", Definition: "m = len(xs)"}
	other.Expression = TriangularExpression("m")
	a.statements[loop] = classification{bound: other, triangular: &fact}
	if _, ok := a.composeTriangular(declaration); ok {
		t.Error("accepted a bound for a different slice")
	}

	a.statements[loop] = classification{bound: bound, reason: triangularLoopReason("n"), triangular: &fact}
	lifted, ok := a.composeTriangular(declaration)
	if !ok {
		t.Fatal("the verified loop bound lifted nothing")
	}
	if lifted.bound.Kind != bound.Kind || lifted.bound.Growth != bound.Growth ||
		lifted.bound.Expression != bound.Expression || lifted.bound.Dimension != bound.Dimension ||
		lifted.bound.Certainty != bound.Certainty ||
		!slices.Equal(lifted.bound.Assumptions, bound.Assumptions) {
		t.Errorf("the declaration states %+v, want the loop's %+v", lifted.bound, bound)
	}
	if !slices.Equal(lifted.bound.Evidence, triangularDeclarationEvidence("n")) {
		t.Errorf("the declaration restates the loop's evidence %v", lifted.bound.Evidence)
	}
}

// TestComposeTriangularGatesGuidanceOnCohesiveFact covers the gate that ties the advisory
// guidance to a coherent proof.
//
// Reasoning: the guidance is built only where the triangular proof has established the
// conditional time and a coherent exact comparison count. A fact whose counts or evidence do
// not hold together withholds the guidance, while the bound and every other pre-M6 result are
// preserved untouched, so the gate never changes the time, space or count semantics of a
// declaration the rules still lift.
func TestComposeTriangularGatesGuidanceOnCohesiveFact(t *testing.T) {
	declaration, loop := parsePair(t)
	coherent := Triangular{
		Scope:           triangularScope,
		Size:            Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"},
		Outer:           "i",
		Inner:           "j",
		OuterIterations: "n",
		InnerIterations: triangularInnerCount("n", "i"),
		PairIterations:  triangularPairCount("n"),
		Certainty:       CertaintyConditional,
		Assumptions:     []string{triangularAssumption},
		Evidence:        []string{"the size is read once from len of the parameter into a local declared before both loops"},
	}
	bound := triangularBound(triangularTimeEvidence("n"), triangularLoopReason("n"), coherent).bound
	a := &analyzer{statements: map[ast.Stmt]classification{}}

	a.statements[loop] = classification{bound: bound, triangular: &coherent}
	lifted, ok := a.composeTriangular(declaration)
	if !ok {
		t.Fatal("the coherent fact lifted nothing")
	}
	if lifted.optimization == nil {
		t.Error("the coherent fact built no guidance")
	}
	if lifted.bound.Expression != bound.Expression || lifted.bound.Dimension != bound.Dimension {
		t.Error("the coherent lift changed the proved bound")
	}

	withheld := coherent
	withheld.Evidence = nil
	a.statements[loop] = classification{bound: bound, triangular: &withheld}
	lifted, ok = a.composeTriangular(declaration)
	if !ok {
		t.Fatal("the bound still lifted when the evidence was withheld")
	}
	if lifted.optimization != nil {
		t.Error("guidance was built from a fact with no evidence")
	}
	if lifted.bound.Expression != bound.Expression || lifted.bound.Dimension != bound.Dimension {
		t.Error("withholding guidance changed the proved bound")
	}
}

// TestComposeTriangularRefusesSecondSizeInUnitCost covers the cost gate the composition
// asks of every constant operation of the pattern.
//
// Reasoning: a unit cost is a Θ(1) with no size beside it, so a bound that names a second
// size in InnerDimension is not one the composition may accept however tight it is. This
// case differs from the accepted unit cost in that one field, and the very same bound
// without the second size is accepted, which is what shows the refusal rests on the
// second size and not on the evidence, the certainty or the shape of the rest.
func TestComposeTriangularRefusesSecondSizeInUnitCost(t *testing.T) {
	accepted := classification{bound: Bound{
		Kind:       Theta,
		Growth:     GrowthConstant,
		Expression: "1",
		Certainty:  CertaintyEstablished,
		Evidence:   []string{"the rules bound this operation at Θ(1) per execution"},
	}}
	if !triangularUnitCost(accepted) {
		t.Fatal("the accepted unit cost was refused")
	}

	secondSize := accepted
	secondSize.bound.InnerDimension = Dimension{
		Name: "values", Symbol: "m", Definition: "m = len(values)",
	}
	if triangularUnitCost(secondSize) {
		t.Error("a unit cost carrying a second size was accepted as a constant")
	}
}

// TestValidTriangularTime covers the one validation both consumers of a triangular bound
// read. Each case differs from the accepted bound in exactly the field it names.
func TestValidTriangularTime(t *testing.T) {
	accepted := triangularBound(triangularTimeEvidence("n"), triangularLoopReason("n"), Triangular{
		Size:        Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"},
		Certainty:   CertaintyConditional,
		Assumptions: []string{triangularAssumption},
	}).bound
	if !accepted.ValidTriangularTime() {
		t.Fatal("the bound the rules build is not the one this accepts")
	}

	established := accepted
	established.Certainty = CertaintyEstablished
	established.Assumptions = nil
	unconditioned := accepted
	unconditioned.Assumptions = nil
	foreign := accepted
	foreign.Assumptions = []string{lenShadowAssumption}
	second := accepted
	second.Assumptions = append(second.Assumptions, lenShadowAssumption)
	shared := accepted
	shared.Dimension = Dimension{Name: "n", Symbol: "n", Definition: "n = len(n)"}
	shared.Expression = TriangularExpression("n")
	secondSize := accepted
	secondSize.InnerDimension = Dimension{Name: "ys", Symbol: "m", Definition: "m = len(ys)"}
	written := accepted
	written.Expression = "1 + n^2"
	unnamed := accepted
	unnamed.Expression = "1 + "
	unevidenced := accepted
	unevidenced.Evidence = []string{"  "}
	noClass := accepted
	noClass.Growth = GrowthNone

	for name, bound := range map[string]Bound{
		"a bound claiming to be established":  established,
		"a bound conditional on nothing":      unconditioned,
		"a bound on another precondition":     foreign,
		"a bound on two preconditions":        second,
		"a bound stating one name twice":      shared,
		"a bound carrying a second size":      secondSize,
		"a bound written in another notation": written,
		"a bound with no symbol to name":      unnamed,
		"a bound with blank evidence":         unevidenced,
		"a bound with no growth class":        noClass,
	} {
		if bound.ValidTriangularTime() {
			t.Errorf("%s was accepted as the proved triangular time: %+v", name, bound)
		}
	}
}

// The shape proof has already identified each operation. Suppress each cost
// in turn to check that a known iteration count cannot replace missing work.
func TestTriangularCostRequiresEveryOperation(t *testing.T) {
	outer := &ast.ForStmt{Init: &ast.AssignStmt{}, Cond: &ast.BinaryExpr{}, Post: &ast.IncDecStmt{}}
	match := &ast.IfStmt{Cond: &ast.BinaryExpr{}, Body: &ast.BlockStmt{List: []ast.Stmt{&ast.IncDecStmt{}}}}
	inner := &ast.ForStmt{Init: &ast.AssignStmt{}, Cond: &ast.BinaryExpr{}, Post: &ast.IncDecStmt{},
		Body: &ast.BlockStmt{List: []ast.Stmt{match}}}
	body := []ast.Stmt{&ast.AssignStmt{}, &ast.AssignStmt{}, outer, &ast.ReturnStmt{}}
	a := analyzer{statements: map[ast.Stmt]classification{}, expressions: map[ast.Expr]classification{}}
	unit := constant([]string{"fixed width"}, "scalar")
	a.statements[body[0]] = conditionalConstant([]string{"slice length"}, []string{lenShadowAssumption}, "length")
	for _, stmt := range []ast.Stmt{body[1], body[3], outer.Init, outer.Post, inner.Init, inner.Post, match.Body.List[0]} {
		a.statements[stmt] = unit
	}
	for _, expr := range []ast.Expr{outer.Cond, inner.Cond, match.Cond} {
		a.expressions[expr] = unit
	}
	if !a.triangularCost(body, outer, inner) {
		t.Fatal("complete operation costs rejected")
	}
	for stmt, prior := range a.statements {
		a.statements[stmt] = unknown("missing")
		if a.triangularCost(body, outer, inner) {
			t.Errorf("ignored missing cost of %T", stmt)
		}
		a.statements[stmt] = prior
	}
	for expr, prior := range a.expressions {
		a.expressions[expr] = unknown("missing")
		if a.triangularCost(body, outer, inner) {
			t.Errorf("ignored missing cost of %T", expr)
		}
		a.expressions[expr] = prior
	}
}
