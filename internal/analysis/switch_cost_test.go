package analysis

import "testing"

// The report also suppresses ill-typed declarations. Check the rule
// directly so another layer cannot hide an invalid switch proof.
func TestSwitchRejectsDuplicateLabels(t *testing.T) {
	for _, duplicate := range []bool{false, true} {
		label := "second"
		if duplicate {
			label = "first"
		}
		a, fn := costFixture(t, `package demo
func Pick(s string) int {
  switch s {
  case "first": return 1
  case "`+label+`": return 2
  default: return 0
  }
}`)
		a.problems = indexProblems(a.evidence)
		if a.declarationHasProblems(fn) != duplicate {
			t.Fatal("unexpected checker diagnostics")
		}
		if _, ok := a.composeSwitch(fn); ok == duplicate {
			t.Fatalf("duplicate=%t, accepted=%t", duplicate, ok)
		}
	}
}
