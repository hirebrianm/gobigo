package complexityqa_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/complexityqa"
)

const lowerBoundPrecondition = "the predeclared len is not shadowed by a declaration in another file of the " +
	"same package, which this analysis cannot read"

func lowerBound() analysis.Bound {
	return analysis.Bound{
		Kind:        analysis.Theta,
		Expression:  "1 + log₂(1 + n)",
		Growth:      analysis.GrowthLogarithmic,
		Dimension:   analysis.Dimension{Name: "xs", Symbol: "n", Definition: "n = len(xs)"},
		Certainty:   analysis.CertaintyConditional,
		Assumptions: []string{lowerBoundPrecondition},
		Evidence:    []string{"both branches halve the interval"},
	}
}

func TestLowerBoundFactIsConditionalNotProven(t *testing.T) {
	declaration := complexityqa.Declaration{
		File: "demo.go", Line: 3, Name: "func Position", Bound: lowerBound(),
	}
	fact := complexityqa.FactOf(declaration)
	if fact.Growth != complexityqa.GrowthLogarithmic || fact.Established ||
		fact.Dimension != lowerBound().Dimension || len(fact.Evidence) == 0 {
		t.Fatalf("fact = %+v, want the logarithmic class over the bound's own size and no establishment", fact)
	}
	if fact.Supported() {
		t.Error("a conditional bound was read as supported, so a verdict could rest on it")
	}
	if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictInconclusive {
		t.Errorf("verdict = %v, want %v", verdict, complexityqa.VerdictInconclusive)
	}

	run := complexityqa.Budgeted(selected(), []complexityqa.Declaration{declaration})
	if len(run.Findings) != 1 {
		t.Fatalf("findings = %d, want 1", len(run.Findings))
	}
	finding := run.Findings[0]
	if finding.Verdict != complexityqa.VerdictInconclusive || !finding.Conditional {
		t.Errorf("verdict = %v, conditional = %v, want an inconclusive conditional finding",
			finding.Verdict, finding.Conditional)
	}
	if !strings.Contains(finding.Reason, "conditional") ||
		!strings.Contains(finding.Reason, lowerBoundPrecondition) {
		t.Errorf("the finding does not name its cause: %q", finding.Reason)
	}

	summary := complexityqa.Aggregate(selected(), run, 0, 0)
	if summary.Outcome != complexityqa.OutcomeInconclusive || summary.Counts.Within != 0 ||
		summary.Counts.Over != 0 || summary.Counts.Conditional != 1 || summary.Counts.Established != 0 {
		t.Errorf("summary = %v %+v, want an inconclusive run that assesses one conditional declaration",
			summary.Outcome, summary.Counts)
	}
}

// TestLowerBoundLeavesTheIntegerFormAlone guards the form the logarithmic branch already
// admitted: an established logarithmic bound over a clamped integer size is still read as
// established and still decides a violation.
func TestLowerBoundLeavesTheIntegerFormAlone(t *testing.T) {
	established := lowerBound()
	established.Certainty = analysis.CertaintyEstablished
	established.Assumptions = nil
	established.Dimension = analysis.Dimension{Name: "n", Symbol: "N", Definition: "N = max(1, n)"}
	established.Expression = "1 + log₂ N"

	fact := complexityqa.FactOf(complexityqa.Declaration{Bound: established})
	if !fact.Established || fact.Growth != complexityqa.GrowthLogarithmic ||
		fact.Dimension != established.Dimension {
		t.Fatalf("fact = %+v, want the established integer form unchanged", fact)
	}
	if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictOver {
		t.Errorf("verdict = %v, want %v", verdict, complexityqa.VerdictOver)
	}
}

func TestLowerBoundFactFailsClosed(t *testing.T) {
	for name, change := range map[string]func(*analysis.Bound){
		"wrong growth":    func(b *analysis.Bound) { b.Growth = analysis.GrowthLinear },
		"no growth":       func(b *analysis.Bound) { b.Growth = analysis.GrowthNone },
		"upper only":      func(b *analysis.Bound) { b.Kind = analysis.BigO },
		"wrong certainty": func(b *analysis.Bound) { b.Certainty = analysis.CertaintyEstablished },
		"forged violation": func(b *analysis.Bound) {
			b.Certainty = analysis.CertaintyEstablished
			b.Assumptions = nil
		},
		"no assumptions":     func(b *analysis.Bound) { b.Assumptions = nil },
		"extra assumption":   func(b *analysis.Bound) { b.Assumptions = append(b.Assumptions, "ordered") },
		"wrong assumption":   func(b *analysis.Bound) { b.Assumptions[0] = "ordered" },
		"missing evidence":   func(b *analysis.Bound) { b.Evidence = nil },
		"blank evidence":     func(b *analysis.Bound) { b.Evidence[0] = " " },
		"linear":             func(b *analysis.Bound) { b.Expression = "1 + n" },
		"undefined at zero":  func(b *analysis.Bound) { b.Expression = "1 + log₂ n" },
		"no size":            func(b *analysis.Bound) { b.Dimension = analysis.Dimension{} },
		"second size":        func(b *analysis.Bound) { b.InnerDimension = b.Dimension },
		"wrong input":        func(b *analysis.Bound) { b.Dimension.Name = "ys" },
		"invalid identifier": func(b *analysis.Bound) { b.Dimension.Name = "_"; b.Dimension.Definition = "n = len(_)" },
		"foreign symbol": func(b *analysis.Bound) {
			b.Dimension.Symbol = "Y"
			b.Dimension.Definition = "Y = len(xs)"
			b.Expression = "1 + log₂(1 + Y)"
		},
		"numeric size": func(b *analysis.Bound) {
			b.Dimension = analysis.Dimension{Name: "n", Symbol: "N", Definition: "N = max(1, n)"}
			b.Expression = "1 + log₂(1 + N)"
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := lowerBound()
			change(&b)
			fact := complexityqa.FactOf(complexityqa.Declaration{Bound: b})
			if b.ValidIntervalSearchTime() || fact.Growth != complexityqa.GrowthUnknown || fact.Established ||
				len(fact.Evidence) != 0 || fact.Dimension != (analysis.Dimension{}) ||
				fact.InnerDimension != (analysis.Dimension{}) || complexityqa.Compare(selected(), fact) != complexityqa.VerdictInconclusive {
				t.Errorf("invalid search accepted: %+v", fact)
			}
		})
	}
}
