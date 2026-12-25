package main

import (
	"fmt"
	"strings"
	"testing"
)

// conversionWindowSource is one clean package holding the shape the conversion
// settlement covers: a guard over one uint64 field, three constant returns, and
// a last return that narrows the count to int.
const conversionWindowSource = `package p

// Window is one sliding window of counts.
type Window struct{ count, next uint64 }

// Span reports the covered range and the count narrowed to an int.
func (w *Window) Span() (uint64, uint64, int) {
	if w.count == 0 {
		return 0, 0, 0
	}
	return w.next - w.count, w.next - 1, int(w.count)
}
`

// TestPackageScalarConversionSettles covers the conversion key: the package run
// settles the narrowing conversion over the whole active directory and the
// constant budget passes it, the isolated run keeps its assumption, and the
// settled bound records the active set beside the predeclared type it names.
func TestPackageScalarConversionSettles(t *testing.T) {
	workspace(t, map[string]string{"window.go": conversionWindowSource})
	span := fmt.Sprintf("func (*Window) Span, line %d:", lineOf(t, conversionWindowSource, "func (w *Window) Span("))

	out, _, code := execute(t, "analyze", "--package", "window.go")
	if code != exitSuccess {
		t.Fatalf("exit %d, stdout %q", code, out)
	}
	if !strings.Contains(flatten(out), span+" Θ(1)") ||
		strings.Contains(flatten(out), span+" Θ(1) (conditional)") {
		t.Errorf("analyze --package: %q not established in %s", span, out)
	}

	out, _, code = execute(t, "check", "--package", "--json", "--max-time="+budgetToken, "window.go")
	if code != exitSuccess {
		t.Fatalf("exit %d\n%s", code, out)
	}
	doc := decodeCheckJSON(t, out)
	if len(doc.Findings) != 1 {
		t.Fatalf("findings = %+v, want one entry", doc.Findings)
	}
	finding := doc.Findings[0]
	if finding.Name != "func (*Window) Span" || finding.Verdict != "within" ||
		finding.Time.Certainty != "established" || len(finding.Time.Assumptions) != 0 {
		t.Fatalf("%s = %+v, want an established assumption-free bound", finding.Name, finding)
	}
	evidence := strings.Join(finding.Time.Evidence, " ")
	if !strings.Contains(evidence, nilSettledClause) || !strings.Contains(evidence, "predeclared type int") {
		t.Errorf("the evidence does not record the settled conversion: %v", finding.Time.Evidence)
	}

	out, _, code = execute(t, "check", "--json", "--max-time="+budgetToken, "window.go")
	if code != checkInconclusive {
		t.Fatalf("isolated exit %d, want %d", code, checkInconclusive)
	}
	if !strings.Contains(out, "no unchecked source shadows the predeclared type int") {
		t.Errorf("the isolated JSON report lost the conversion assumption:\n%s", out)
	}
}
