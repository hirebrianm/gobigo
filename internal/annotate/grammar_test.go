package annotate_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotate"
)

// vocabulary is the section 2.8 label vocabulary in canonical order, written out
// here from the specification rather than read back from the implementation. Each
// entry carries a value valid for its label: count fields carry a scope qualifier
// and every value is non-empty.
var vocabulary = []struct{ label, value string }{
	{"Function", "F"},
	{"Input size", "n = len(values)"},
	{"Time", "Θ(n)"},
	{"Time (best)", "Ω(1)"},
	{"Time (worst)", "Θ(n)"},
	{"Time (expected)", "Θ(n)"},
	{"Time (amortized)", "Θ(1)"},
	{"Local time", "Θ(1)"},
	{"Cumulative time", "Θ(n)"},
	{"Iterations", "n (total)"},
	{"Evaluations", "n + 1 (total)"},
	{"Executions", "n (total)"},
	{"Additional space", "Θ(1)"},
	{"Output space", "Θ(1)"},
	{"Total space", "Θ(n)"},
	{"Stack space", "Θ(1)"},
	{"Peak retained", "Θ(n)"},
	{"Cumulative allocation", "Θ(n)"},
	{"Subexpression", "values[i]"},
	{"Bound", "n ≤ len(values)"},
	{"Assumptions", "values is non-nil"},
	{"Limitations", "the memory model is unstated"},
	{"Reason", "the loop visits each element once"},
	{"Improvement", "none"},
	{"Trade-off", "readability"},
	{"Prerequisites", "values is sorted"},
}

// TestEveryVocabularyLabelIsOwnedInBlockForm verifies that the whole canonical
// vocabulary is accepted, in canonical order, as one block annotation.
//
// The order and the values are written out from the specification, so a label the
// implementation rejects, reorders, or invents fails here rather than passing
// because the implementation agreed with itself.
func TestEveryVocabularyLabelIsOwnedInBlockForm(t *testing.T) {
	var src strings.Builder
	src.WriteString("package demo\n\n// gobigo:begin\n")
	for _, f := range vocabulary {
		src.WriteString("// gobigo| " + f.label + ": " + f.value + "\n")
	}
	src.WriteString("// gobigo:end\n\nfunc F() {}\n")

	const want = "package demo\n\n\nfunc F() {}\n"

	p := runPass(t, src.String())
	requireComplete(t, p)
	requireStripped(t, p, want)
	requireSameTokens(t, p)
	requireValidRemovals(t, p)
	requireOnlyAnnotationLinesRemoved(t, p)

	// One begin line, one line per vocabulary label, and one end line.
	if got := len(formsOf(p.ownership.Findings, annotate.ClassOwned)); got != len(vocabulary)+2 {
		t.Errorf("owned findings = %d, want %d", got, len(vocabulary)+2)
	}
	if got := countClass(p.ownership.Findings, annotate.ClassMalformed); got != 0 {
		t.Errorf("malformed findings = %d, want 0: %v", got, p.ownership.Findings)
	}
	if got := countClass(p.ownership.Findings, annotate.ClassNearMiss); got != 0 {
		t.Errorf("near-miss findings = %d, want 0: %v", got, p.ownership.Findings)
	}
}

// TestScopeQualifiersAreAcceptedAndClosed verifies that every scope qualifier of
// the closed vocabulary is accepted on a count field, and that a qualifier
// outside it is a near-miss.
func TestScopeQualifiersAreAcceptedAndClosed(t *testing.T) {
	accepted := []string{"total", "per execution", "per evaluation", "per outer iteration"}

	var src strings.Builder
	src.WriteString("package demo\n")
	for _, scope := range accepted {
		src.WriteString("\n// gobigo Iterations: n (" + scope + ")\n")
	}
	src.WriteString("func F() {}\n")

	p := runPass(t, src.String())
	requireComplete(t, p)

	if got := countClass(p.ownership.Findings, annotate.ClassOwned); got != len(accepted) {
		t.Errorf("owned findings = %d, want %d: %v", got, len(accepted), p.ownership.Findings)
	}
	if got := countClass(p.ownership.Findings, annotate.ClassNearMiss); got != 0 {
		t.Errorf("near-miss findings = %d, want 0: %v", got, p.ownership.Findings)
	}
	// Every accepted line is removed, and the blank lines between them are not.
	var want strings.Builder
	want.WriteString("package demo\n")
	for range accepted {
		want.WriteString("\n")
	}
	want.WriteString("func F() {}\n")
	requireStripped(t, p, want.String())

	for _, scope := range []string{"per call", "Per total", "overall", ""} {
		t.Run("a qualifier outside the vocabulary: "+scope, func(t *testing.T) {
			line := "// gobigo Iterations: n"
			if scope != "" {
				line += " (" + scope + ")"
			}
			near := runPass(t, "package demo\n\n"+line+"\nfunc F() {}\n")
			requireComplete(t, near)
			if got := countClass(near.ownership.Findings, annotate.ClassNearMiss); got != 1 {
				t.Errorf("near-miss findings = %d, want 1: %v", got, near.ownership.Findings)
			}
			requireUnchanged(t, near, annotate.OutcomeUnchanged)
		})
	}
}

// TestFieldGrammarRejectsMalformedPayloads verifies the shape rules a field has to
// satisfy before its label is even consulted. Each rejected line is a near-miss:
// reported, preserved, and never enough to make the file ineligible.
func TestFieldGrammarRejectsMalformedPayloads(t *testing.T) {
	tests := []struct {
		name string
		line string
	}{
		{
			name: "no colon between label and value",
			line: "// gobigo Time Θ(1)",
		},
		{
			name: "two spaces after the colon",
			line: "// gobigo Time:  Θ(1)",
		},
		{
			name: "no space after the colon",
			line: "// gobigo Time:Θ(1)",
		},
		{
			name: "an empty value",
			line: "// gobigo Time:",
		},
		{
			name: "an empty value after a space",
			line: "// gobigo Time: ",
		},
		{
			name: "a label holding a pipe",
			line: "// gobigo Time|: Θ(1)",
		},
		{
			name: "a label holding a colon",
			line: "// gobigo Ti:me: Θ(1)",
		},
		{
			name: "two spaces between the marker and the payload",
			line: "// gobigo  Time: Θ(1)",
		},
		{
			name: "a compact value holding the field separator",
			line: "// gobigo Time: Θ(a | b)",
		},
		{
			name: "a delimiter carrying trailing whitespace",
			line: "// gobigo:end ",
		},
		{
			name: "a begin delimiter carrying trailing text",
			line: "// gobigo:begin x",
		},
		{
			name: "an end:sep delimiter carrying trailing text",
			line: "// gobigo:end:sep x",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := runPass(t, "package demo\n\n"+tt.line+"\nfunc F() {}\n")
			requireComplete(t, p)

			if got := countClass(p.ownership.Findings, annotate.ClassNearMiss); got != 1 {
				t.Errorf("near-miss findings = %d, want 1: %v", got, p.ownership.Findings)
			}
			if got := countClass(p.ownership.Findings, annotate.ClassOwned); got != 0 {
				t.Errorf("owned findings = %d, want 0: %v", got, p.ownership.Findings)
			}
			if !p.ownership.Eligible {
				t.Errorf("snapshot is ineligible on a near-miss alone: %s", p.ownership.Reason)
			}
			requireUnchanged(t, p, annotate.OutcomeUnchanged)
		})
	}
}

// TestFormStringNamesTheSixLineForms verifies that every form renders a stable,
// distinct name, so a report can name what it found.
func TestFormStringNamesTheSixLineForms(t *testing.T) {
	tests := []struct {
		form annotate.Form
		want string
	}{
		{annotate.FormCompact, "compact"},
		{annotate.FormBegin, "begin"},
		{annotate.FormField, "field"},
		{annotate.FormContinuation, "continuation"},
		{annotate.FormEnd, "end"},
		{annotate.FormEndSeparator, "end:sep"},
	}

	seen := make(map[string]annotate.Form, len(tests))
	for _, tt := range tests {
		if got := tt.form.String(); got != tt.want {
			t.Errorf("Form(%d).String() = %q, want %q", int(tt.form), got, tt.want)
		}
		if other, dup := seen[tt.want]; dup {
			t.Errorf("form %q names both Form(%d) and Form(%d)", tt.want, int(other), int(tt.form))
		}
		seen[tt.want] = tt.form
	}

	// A finding that states no form reports none rather than borrowing a name.
	if got := (annotate.Form(0)).String(); got == "" {
		t.Error("Form(0).String() is empty")
	}
}

// TestClassAndOutcomeNamesAreDistinct verifies that the classifications and
// dispositions a report names are distinct and stable, so an operator can tell
// what was found and what was done about it.
func TestClassAndOutcomeNamesAreDistinct(t *testing.T) {
	classes := []struct {
		class annotate.Class
		want  string
	}{
		{annotate.ClassOwned, "owned"},
		{annotate.ClassMalformed, "malformed"},
		{annotate.ClassNearMiss, "near-miss"},
	}
	for _, tt := range classes {
		if got := tt.class.String(); got != tt.want {
			t.Errorf("Class(%d).String() = %q, want %q", int(tt.class), got, tt.want)
		}
	}
	if got := (annotate.Class(0)).String(); got == "" {
		t.Error("Class(0).String() is empty")
	}

	outcomes := []struct {
		outcome annotate.Outcome
		want    string
	}{
		{annotate.OutcomeStripped, "stripped"},
		{annotate.OutcomeUnchanged, "unchanged"},
		{annotate.OutcomeSkipped, "skipped"},
	}
	for _, tt := range outcomes {
		if got := tt.outcome.String(); got != tt.want {
			t.Errorf("Outcome(%d).String() = %q, want %q", int(tt.outcome), got, tt.want)
		}
	}
	if got := (annotate.Outcome(0)).String(); got == "" {
		t.Error("Outcome(0).String() is empty")
	}
}
