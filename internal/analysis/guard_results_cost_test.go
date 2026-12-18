package analysis

import (
	"go/ast"
	"testing"
)

// Even a known call cost cannot turn one tuple-valued call into two explicit operands.
func TestGuardedScalarResultsRequireExplicitOperands(t *testing.T) {
	const src = `package p
func First(x int) (int, bool) {
 if x < 0 { return 0, false }
 return pair(x)
}
func pair(x int) (int, bool) { return x, true }
`
	a, fn := costFixture(t, src)
	closing := fn.Body.List[1].(*ast.ReturnStmt)
	a.statements[closing] = constant([]string{"known cost"}, "known return")
	if _, ok := a.composeGuard(fn); ok {
		t.Fatal("accepted implicit tuple despite missing explicit operands")
	}
}

func TestGuardedScalarSignatureRejectsUnsupportedResults(t *testing.T) {
	for _, src := range []string{
		"func F[T any](x int) (int, bool) {if x<0{return 0,false};return x,true}",
		"func F(x int) (int, string) {if x<0{return 0,\"\"};return x,\"ok\"}",
		"func F(x int) (int, []int) {if x<0{return 0,nil};return x,nil}",
	} {
		a, fn := costFixture(t, "package p\n"+src)
		count, _ := a.guardSignature(fn, fn.Body.List[0].(*ast.IfStmt).Cond)
		if count != 0 {
			t.Errorf("accepted unsupported signature in %s", src)
		}
	}
}
