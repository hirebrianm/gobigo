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
// settles the narrowing conversion over the whole active directory. The settled
// JSON evidence and the isolated run are covered by TestPackageJSONEvidence.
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
}
