package annotationplan_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/annotationplan"
)

// pairDerivation is the Bound field value the educational level states on the pair's
// outer loop. It is the analysis's own two equations, one field, and it restates no
// size and no assumption the same block already carries.
const pairDerivation = "Σ(0 ≤ i < n) (n - i - 1) = n·(n - 1)/2, " +
	"and Θ(1 + n + n·(n - 1)/2) = Θ(1 + n²)"

// TestEducationalLevelStatesThePairDerivation covers the one field the derivation adds.
//
// Reasoning: the derivation connects the pair's proved counts to its proved time, so it
// belongs to the educational level alone, to the outer loop's block alone, and to that
// block's canonical position. The rendered field order is checked on the serialized
// block, because that is the order a reader of the annotated file sees.
func TestEducationalLevelStatesThePairDerivation(t *testing.T) {
	_, file := load(t, "pairs.go", triangularSource)
	lines := anchorLines(t, triangularSource, pairAnchors...)

	educational := plan(t, file, annotationplan.Educational)
	state := 0
	for _, request := range educational.Requests {
		if !hasLabel(request.Annotation.Fields, "Bound") {
			continue
		}
		state++
		if request.Target.Range.Start.Line != lines[0] || !request.Annotation.Block {
			t.Errorf("the Bound field sits on line %d, want the pair's outer loop as a block",
				request.Target.Range.Start.Line)
		}
		if got := fieldValue(t, request, "Bound"); got != pairDerivation {
			t.Errorf("the Bound field states %q, want %q", got, pairDerivation)
		}
		// The canonical order places the field after any subexpression groups and
		// before the assumption and reasoning fields that follow.
		var labels []string
		for _, fieldLine := range render(t, request) {
			rest, ok := strings.CutPrefix(strings.TrimSpace(fieldLine), "// gobigo| ")
			if !ok {
				continue
			}
			if label, _, found := strings.Cut(rest, ":"); found {
				labels = append(labels, label)
			}
		}
		count := 0
		for _, label := range labels {
			if label == "Bound" {
				count++
			}
		}
		if count != 1 {
			t.Errorf("the outer loop's block states %d Bound fields, want one: %v", count, labels)
		}
		bound := slices.Index(labels, "Bound")
		assumptions := slices.Index(labels, "Assumptions")
		reason := slices.Index(labels, "Reason")
		if assumptions < 0 || reason < 0 || bound > assumptions || bound > reason {
			t.Errorf("the outer loop's block renders %v, want Bound before Assumptions and Reason", labels)
		}
		if last := slices.IndexFunc(labels, func(l string) bool { return l == "Subexpression" }); last >= 0 && bound < last {
			t.Errorf("the outer loop's block renders %v, want Bound after every subexpression group", labels)
		}
	}
	if state != 1 {
		t.Errorf("the educational plan states %d Bound fields, want one", state)
	}

	// No narrower level carries the field, so the derivation is additive where it is.
	for _, level := range []annotationplan.Detail{
		annotationplan.Summary, annotationplan.Blocks, annotationplan.Statements, annotationplan.Expressions,
	} {
		for _, request := range plan(t, file, level).Requests {
			if hasLabel(request.Annotation.Fields, "Bound") {
				t.Errorf("the %s level states a Bound field: %s", level,
					describeFields(request.Annotation.Fields))
			}
		}
	}
}

// TestEducationalDerivationFollowsSourceNames covers the names the field renders.
//
// Reasoning: the equations are written over the fact's own size local and outer index,
// so a renamed declaration states the derivation in its own names and no expectation
// depends on a letter this package picked.
func TestEducationalDerivationFollowsSourceNames(t *testing.T) {
	const renamed = "package demo\n" +
		"\n" +
		"func CountEqualPairs(xs []int) int {\n" +
		"\ttotal := len(xs)\n" +
		"\tfound := 0\n" +
		"\tfor left := 0; left < total; left++ {\n" +
		"\t\tfor right := left + 1; right < total; right++ {\n" +
		"\t\t\tif xs[left] == xs[right] {\n" +
		"\t\t\t\tfound++\n" +
		"\t\t\t}\n" +
		"\t\t}\n" +
		"\t}\n" +
		"\treturn found\n" +
		"}\n"
	_, file := load(t, "renamed.go", renamed)
	result := plan(t, file, annotationplan.Educational)
	if result.Report.IllTyped {
		t.Fatalf("the fixture does not type-check: %v", result.Report.TypeErrors)
	}
	want := "Σ(0 ≤ left < total) (total - left - 1) = total·(total - 1)/2, " +
		"and Θ(1 + total + total·(total - 1)/2) = Θ(1 + total²)"
	found := 0
	for _, request := range result.Requests {
		if hasLabel(request.Annotation.Fields, "Bound") {
			found++
			if got := fieldValue(t, request, "Bound"); got != want {
				t.Errorf("the Bound field states %q, want %q", got, want)
			}
		}
	}
	if found != 1 {
		t.Errorf("the renamed pair states %d Bound fields, want one", found)
	}
}

// TestEducationalDerivationStaysOffEveryOtherShape keeps the field on the one shape.
//
// Reasoning: the field states the derivation of a proved pair, so a shape the rules do
// not recognize states no counts, no proved time, and no Bound field. The fixture is
// the canonical pair with exactly one construct changed.
func TestEducationalDerivationStaysOffEveryOtherShape(t *testing.T) {
	source := strings.Replace(triangularSource, "j := i + 1;", "j := i;", 1)
	if source == triangularSource {
		t.Fatal("the fixture changed nothing, so the case names no construct")
	}
	_, file := load(t, "lookalike.go", source)
	result := plan(t, file, annotationplan.Educational)
	if result.Report.IllTyped {
		t.Fatalf("the fixture does not type-check: %v", result.Report.TypeErrors)
	}
	for _, request := range result.Requests {
		if hasLabel(request.Annotation.Fields, "Bound") {
			t.Errorf("line %d states a Bound field for a shape the rules do not recognize: %s",
				request.Target.Range.Start.Line, describeFields(request.Annotation.Fields))
		}
	}
}
