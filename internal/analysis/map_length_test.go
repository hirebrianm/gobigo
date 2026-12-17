package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

const mapEntryCount = "the map implementation maintains an entry count readable in constant time"

func TestMapLengthRead(t *testing.T) {
	const types = "type Counts map[string]int\ntype Alias = map[string]int\ntype Box struct{ field Counts }"
	for _, operand := range []string{"m", "((m))", "named", "alias", "b.field", "(b).field"} {
		expr := "len(" + operand + ")"
		src := decl(types, "func Size(m map[string]int,named Counts,alias Alias,b *Box) int { return "+expr+" }")
		report, _ := analyzeSource(t, src)
		read := wantResult(t, report, src, analysis.TargetExpression, expr)
		evidence := strings.Join(read.Time.Evidence, " ")
		if report.IllTyped || !strings.Contains(evidence, "nil map") || !strings.Contains(evidence, "entry count") {
			t.Fatalf("%s: expected a map count:\n%s", expr, dumpResults(report))
		}
		for _, r := range []analysis.Result{read, resultAt(t, report, src, "return len"), resultAt(t, report, src, "func Size")} {
			if describeBound(r) != conditionalBound || !slices.Equal(r.Time.Assumptions, []string{lenNamedAssumption, mapEntryCount}) || r.Space != nil || carriesAForeignFact(r) {
				t.Errorf("%s: unexpected %s result:\n%s", expr, r.Kind, dumpResults(report))
			}
		}
	}
}

func TestMapLengthRefusals(t *testing.T) {
	for _, operand := range []string{"get()", "map[string]int{}", "mm[k]", "make(map[string]int)", "*p"} {
		expr := "len(" + operand + ")"
		src := decl("func get() map[string]int", "func Size(mm map[string]map[string]int,k string,p *map[string]int) int { return "+expr+" }")
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Fatalf("invalid fixture: %v", report.TypeErrors)
		}
		read := wantResult(t, report, src, analysis.TargetExpression, expr)
		wantUnknown(t, read, "requires a variable or field")
		if len(read.Time.Assumptions) != 0 {
			t.Error(dumpResults(report))
		}
	}
	for _, typ := range []string{"map[[]int]int", "map[int]Missing", "map[Missing]int"} {
		src := decl("func Size(m " + typ + ") int {return len(m)}")
		report, _ := analyzeSource(t, src)
		if !report.IllTyped || resultAt(t, report, src, "len(m)").Time.Supported() {
			t.Errorf("accepted invalid type %s", typ)
		}
	}
}

func TestMapLengthScope(t *testing.T) {
	src := decl("func Size(m map[string]int) int {return len(m)}", "func len(m map[string]int) int {return 0}")
	report, _ := analyzeSource(t, src)
	wantUnknown(t, wantResult(t, report, src, analysis.TargetExpression, "len(m)"), "shadowed here")
	src = decl("func Count(m map[string]int, s string) int {return len(m)+len(s)+len(m)}")
	report = withSibling(t, src)
	if got := resultAt(t, report, src, "func Count").Time.Assumptions; !slices.Equal(got, []string{packageLength, mapEntryCount}) {
		t.Errorf("mixed length reads: %v", got)
	}
}
