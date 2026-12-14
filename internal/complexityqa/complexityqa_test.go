package complexityqa_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/complexityqa"
)

// constant is the bound the analyzer reports for a supported constant-time
// declaration: a tight bound of exactly "1", established, with the rule that
// produced it named. Every case that expects a pass starts from it.
func constant() analysis.Bound {
	return analysis.Bound{
		Kind:       analysis.Theta,
		Expression: "1",
		Certainty:  analysis.CertaintyEstablished,
		Evidence:   []string{"every statement in the body is a supported constant-time operation"},
	}
}

// conditional is the same bound resting on an assumption the file cannot settle.
func conditional() analysis.Bound {
	bound := constant()
	bound.Certainty = analysis.CertaintyConditional
	bound.Assumptions = []string{"the predeclared name is not shadowed"}
	return bound
}

// inconsistent is a bound that claims to be established while still carrying the
// assumption that certainty would have rested on. The analyzer never produces
// one, but the evaluator must not trust either half of it.
func inconsistent() analysis.Bound {
	bound := constant()
	bound.Assumptions = []string{"the predeclared name is not shadowed"}
	return bound
}

// unknown is the bound that asserts nothing, which is what an unsupported
// declaration carries.
func unknown() analysis.Bound {
	return analysis.Bound{}
}

// selected is the only budget this release supports. It carries no limit string:
// the budget is one typed kind, and the bound it states is the constant class.
func selected() complexityqa.Budget {
	return complexityqa.Budget{Kind: complexityqa.BudgetConstantTime}
}

func TestConstantBudgetAcceptsAnEstablishedConstant(t *testing.T) {
	fact := complexityqa.FactOf(complexityqa.Declaration{
		Name:  "Answer",
		Bound: constant(),
	})
	if !fact.Supported() || fact.Growth != complexityqa.GrowthConstant {
		t.Fatalf("a supported constant bound was not read as the constant class: %+v", fact)
	}
	if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictWithin {
		t.Errorf("verdict = %v, want %v", verdict, complexityqa.VerdictWithin)
	}
}

// TestUnsupportedBoundsAreNeverAPass covers every shape of "no bound here". Each
// of them must fail closed, because a missing, unknown, conditional, unevidenced,
// or self-contradictory bound says nothing about whether the declaration fits the
// budget.
func TestUnsupportedBoundsAreNeverAPass(t *testing.T) {
	blank := constant()
	blank.Evidence = []string{""}
	whitespace := constant()
	whitespace.Evidence = []string{"   ", "\t"}
	mixedEvidence := constant()
	mixedEvidence.Evidence = []string{"a real rule", " "}
	partialEvidence := constant()
	partialEvidence.Evidence = []string{"", "a real rule"}

	cases := map[string]analysis.Bound{
		"the zero bound":                                       unknown(),
		"a bound of unknown kind":                              {Expression: "1", Certainty: analysis.CertaintyEstablished, Evidence: []string{"a rule"}},
		"a bound with no evidence":                             {Kind: analysis.Theta, Expression: "1", Certainty: analysis.CertaintyEstablished},
		"a bound whose only evidence is blank":                 blank,
		"a bound whose evidence is whitespace":                 whitespace,
		"a bound whose evidence mixes a real rule and a blank": mixedEvidence,
		"a bound whose evidence list starts blank":             partialEvidence,
		"a conditional bound":                                  conditional(),
		"an established bound still carrying an assumption":    inconsistent(),
		"a bound outside the closed case":                      {Kind: analysis.Theta, Expression: "1", Certainty: analysis.CertaintyUnknown},
	}
	for name, bound := range cases {
		t.Run(name, func(t *testing.T) {
			fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Answer", Bound: bound})
			if fact.Supported() {
				t.Errorf("bound %+v yielded a supported fact %+v", bound, fact)
			}
			if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictInconclusive {
				t.Errorf("verdict = %v, want %v", verdict, complexityqa.VerdictInconclusive)
			}
		})
	}
}

// TestEvidenceMustNameARule covers the fail-closed evidence guard specifically: a
// non-empty evidence list is not evidence when its entries are empty or blank, so
// an "established" bound carrying none of them is never a fact.
func TestEvidenceMustNameARule(t *testing.T) {
	for name, evidence := range map[string][]string{
		"one empty entry":    {""},
		"one blank entry":    {"  "},
		"a blank and a real": {"", "a real rule"},
		"a real and a blank": {"a real rule", ""},
	} {
		bound := constant()
		bound.Evidence = evidence
		if fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Answer", Bound: bound}); fact.Supported() {
			t.Errorf("%s: evidence %+v yielded a supported fact %+v", name, evidence, fact)
		}
	}
	// A real rule is enough on its own, so the guard is not a blanket refusal.
	bound := constant()
	bound.Evidence = []string{"every statement in the body is supported"}
	if fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Answer", Bound: bound}); !fact.Supported() {
		t.Errorf("a bound with one real rule was not supported: %+v", fact)
	}
}

// TestFactSupportedAdmitsOnlyImplementedClasses covers Fact.Supported directly,
// which Compare only reaches through: a fact is supported only for a growth class
// this package implements, established with a real rule behind it.
//
// The class is admitted by the implemented constants rather than by excluding the
// unknown one, so a value no rule produced is not supported even when it carries
// everything else a fact needs. Before this the guard only tested that the class
// was not GrowthUnknown, and an out-of-range value with evidence read as a bound.
func TestFactSupportedAdmitsOnlyImplementedClasses(t *testing.T) {
	evidence := []string{"a rule"}
	for _, growth := range []complexityqa.Growth{
		complexityqa.GrowthConstant, complexityqa.GrowthLogarithmic, complexityqa.GrowthLinear,
		complexityqa.GrowthPolynomial, complexityqa.GrowthExponential,
	} {
		fact := complexityqa.Fact{Growth: growth, Established: true, Evidence: evidence}
		if !fact.Supported() {
			t.Errorf("%s: fact %+v is not supported", growth, fact)
		}
	}
	for name, fact := range map[string]complexityqa.Fact{
		"no class":                {Established: true, Evidence: evidence},
		"a class past the last":   {Growth: complexityqa.Growth(99), Established: true, Evidence: evidence},
		"a class below the first": {Growth: complexityqa.Growth(-1), Established: true, Evidence: evidence},
		"an implemented class but not established": {
			Growth: complexityqa.GrowthLinear, Evidence: evidence,
		},
		"an implemented class but unevidenced": {
			Growth: complexityqa.GrowthLinear, Established: true,
		},
	} {
		if fact.Supported() {
			t.Errorf("%s: fact %+v is supported, want unsupported", name, fact)
		}
	}
}

// TestNoBudgetIsNeverAPass covers the bare check: with nothing selected there is
// no policy to compare against, so the comparison decides nothing whatever the
// bound is.
func TestNoBudgetIsNeverAPass(t *testing.T) {
	fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Answer", Bound: constant()})
	if verdict := complexityqa.Compare(complexityqa.Budget{}, fact); verdict != complexityqa.VerdictInconclusive {
		t.Errorf("the zero budget: verdict = %v, want %v", verdict, complexityqa.VerdictInconclusive)
	}
	var none complexityqa.Budget
	if none.Selected() {
		t.Error("the zero budget reports itself selected")
	}
	if selected().Kind.String() != "constant time" || none.Kind.String() != "no budget" {
		t.Error("the budget kinds do not name themselves")
	}
}

// TestTheOnlyBudgetTokenIsASCII covers the CLI contract's one value: the budget is
// selected with the ASCII token, which is not a mathematical expression, so the
// package names it and never carries a limit string a caller could fill with an
// expression.
func TestTheOnlyBudgetTokenIsASCII(t *testing.T) {
	if complexityqa.BudgetTokenConstant != "constant" {
		t.Errorf("the budget token is %q, want %q", complexityqa.BudgetTokenConstant, "constant")
	}
	for _, value := range complexityqa.BudgetTokenConstant {
		if value > 0x7f {
			t.Errorf("the budget token carries the non-ASCII byte %q", value)
		}
	}
}

// TestExpressionIsNotParsed covers the one rule the comparator is not allowed to
// break: a bound's expression is compared as a closed typed case, never read as
// an input-size symbol. Only the exact "1" constant case yields a growth class,
// so a bound carrying any other expression — however it is spelled — yields no
// fact, and no violation is inferred from it.
func TestExpressionIsNotParsed(t *testing.T) {
	for _, expression := range []string{"", "n", "2n", "n^2", "1 ", " 1", "Θ(1)", "log n", "1+n"} {
		bound := constant()
		bound.Expression = expression
		fact := complexityqa.FactOf(complexityqa.Declaration{Name: "Answer", Bound: bound})
		if fact.Supported() {
			t.Errorf("expression %q yielded a supported fact %+v", expression, fact)
		}
		if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictInconclusive {
			t.Errorf("expression %q: verdict = %v, want %v", expression, verdict, complexityqa.VerdictInconclusive)
		}
	}
}

// TestSyntheticOverBudgetVerdict exercises the comparator's over-budget verdict
// on synthetic growth facts. The analyzer classifies constant-time operations
// only and reports no larger bound, so no run over real source reaches this
// verdict today; these facts stand in for the growth classes a future analyzer
// will report, and they are not analyzer output.
//
// Only three classes exist, and the two superconstant ones are here to prove the
// comparator: a class that grows faster than a constant is Over, and the absence
// of a class is Inconclusive rather than being read as a fit.
func TestSyntheticOverBudgetVerdict(t *testing.T) {
	cases := []struct {
		growth  complexityqa.Growth
		verdict complexityqa.Verdict
	}{
		{complexityqa.GrowthConstant, complexityqa.VerdictWithin},
		{complexityqa.GrowthLogarithmic, complexityqa.VerdictOver},
		{complexityqa.GrowthLinear, complexityqa.VerdictOver},
		{complexityqa.GrowthPolynomial, complexityqa.VerdictOver},
		{complexityqa.GrowthExponential, complexityqa.VerdictOver},
		{complexityqa.GrowthUnknown, complexityqa.VerdictInconclusive},
		{complexityqa.Growth(99), complexityqa.VerdictInconclusive},
	}
	for _, testCase := range cases {
		fact := complexityqa.Fact{
			Growth:      testCase.growth,
			Established: true,
			Evidence:    []string{"a synthetic growth fact"},
		}
		if verdict := complexityqa.Compare(selected(), fact); verdict != testCase.verdict {
			t.Errorf("%s: verdict = %v, want %v", testCase.growth, verdict, testCase.verdict)
		}
	}
	// An unsupported fact is Inconclusive whatever class it names, so a class
	// alone is never a decision.
	for _, growth := range []complexityqa.Growth{
		complexityqa.GrowthConstant, complexityqa.GrowthLinear,
	} {
		for name, fact := range map[string]complexityqa.Fact{
			"not established":                   {Growth: growth, Evidence: []string{"a rule"}},
			"no evidence":                       {Growth: growth, Established: true},
			"blank evidence":                    {Growth: growth, Established: true, Evidence: []string{" "}},
			"neither established nor evidenced": {Growth: growth},
		} {
			if verdict := complexityqa.Compare(selected(), fact); verdict != complexityqa.VerdictInconclusive {
				t.Errorf("%s for %s: verdict = %v, want %v", name, growth, verdict,
					complexityqa.VerdictInconclusive)
			}
		}
	}
}

// TestSyntheticAggregationWithAProvenViolation covers the run-level precedence:
// a proven exceedance decides the outcome whatever else the run carries, and its
// finding survives alongside the rest.
func TestSyntheticAggregationWithAProvenViolation(t *testing.T) {
	findings := []complexityqa.Finding{
		{Declaration: complexityqa.Declaration{Name: "Answer"}, Verdict: complexityqa.VerdictWithin},
		{Declaration: complexityqa.Declaration{Name: "Sort"}, Verdict: complexityqa.VerdictOver,
			Fact: complexityqa.Fact{Growth: complexityqa.GrowthLinear, Established: true, Evidence: []string{"synthetic"}}},
		{Declaration: complexityqa.Declaration{Name: "Opaque"}, Verdict: complexityqa.VerdictInconclusive},
	}
	summary := complexityqa.Aggregate(selected(), findings, 0, 0)

	if summary.Outcome != complexityqa.OutcomeNeedsImprovement {
		t.Errorf("outcome = %v, want %v", summary.Outcome, complexityqa.OutcomeNeedsImprovement)
	}
	if summary.Counts.Within != 1 || summary.Counts.Over != 1 || summary.Counts.Inconclusive != 1 {
		t.Errorf("counts = %+v, want one of each verdict", summary.Counts)
	}
	if len(summary.Findings) != 3 {
		t.Errorf("%d findings retained, want all 3", len(summary.Findings))
	}
}

// TestAggregationPrecedence covers the precedence between the four ways a run can
// fail to pass: a violation outranks a knowledge gap, and a knowledge gap outranks
// a run that looks clean because it evaluated too little.
func TestAggregationPrecedence(t *testing.T) {
	over := []complexityqa.Finding{{Verdict: complexityqa.VerdictOver}}
	within := []complexityqa.Finding{{Verdict: complexityqa.VerdictWithin}}
	inconclusive := []complexityqa.Finding{{Verdict: complexityqa.VerdictInconclusive}}

	cases := []struct {
		name     string
		budget   complexityqa.Budget
		findings []complexityqa.Finding
		gaps     int
		typeGaps int
		want     complexityqa.Outcome
	}{
		{"a violation with a gap", selected(), over, 1, 0, complexityqa.OutcomeNeedsImprovement},
		{"a violation with a type gap", selected(), over, 0, 1, complexityqa.OutcomeNeedsImprovement},
		{"a violation with no budget", complexityqa.Budget{}, over, 0, 0, complexityqa.OutcomeNeedsImprovement},
		{"a gap with everything else clean", selected(), within, 1, 0, complexityqa.OutcomeInconclusive},
		{"a type gap with everything else clean", selected(), within, 0, 1, complexityqa.OutcomeInconclusive},
		{"an unevaluated declaration", selected(), inconclusive, 0, 0, complexityqa.OutcomeInconclusive},
		{"no budget, everything clean", complexityqa.Budget{}, within, 0, 0, complexityqa.OutcomeInconclusive},
		{"nothing evaluated at all", selected(), nil, 0, 0, complexityqa.OutcomeInconclusive},
		{"an empty selection with a budget", selected(), nil, 0, 0, complexityqa.OutcomeInconclusive},
		{"everything evaluated and within", selected(), within, 0, 0, complexityqa.OutcomePass},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			summary := complexityqa.Aggregate(testCase.budget, testCase.findings, testCase.gaps, testCase.typeGaps)
			if summary.Outcome != testCase.want {
				t.Errorf("outcome = %v, want %v", summary.Outcome, testCase.want)
			}
		})
	}
}

// TestBudgetedEvaluatesEveryDeclaration covers the evaluator's entry point: one
// finding per declaration, in the order they were given, each carrying its own
// verdict and the reason a reader needs. A declaration is evaluated on its own,
// so one that cannot be compared does not affect its neighbours.
func TestBudgetedEvaluatesEveryDeclaration(t *testing.T) {
	declarations := []complexityqa.Declaration{
		{File: "demo.go", Line: 4, Name: "func Answer", Bound: constant()},
		{File: "demo.go", Line: 9, Name: "func Length", Bound: conditional()},
		{File: "demo.go", Line: 15, Name: "func Width", Bound: unknown()},
	}

	t.Run("with a budget selected", func(t *testing.T) {
		findings := complexityqa.Budgeted(selected(), declarations)
		if len(findings) != len(declarations) {
			t.Fatalf("%d findings, want one per declaration", len(findings))
		}
		want := []complexityqa.Verdict{complexityqa.VerdictWithin, complexityqa.VerdictInconclusive,
			complexityqa.VerdictInconclusive}
		for index, finding := range findings {
			if finding.Verdict != want[index] {
				t.Errorf("%s: verdict = %v, want %v", declarations[index].Name, finding.Verdict, want[index])
			}
			carried := finding.Declaration
			if carried.Name != declarations[index].Name || carried.Line != declarations[index].Line ||
				carried.File != declarations[index].File || carried.Bound.Expression != declarations[index].Bound.Expression {
				t.Errorf("%d: the finding does not carry the declaration it is about", index)
			}
			if finding.Reason == "" && finding.Verdict != complexityqa.VerdictWithin {
				t.Errorf("%s: the finding carries no reason", declarations[index].Name)
			}
			if !finding.Verdict.Decides() {
				t.Errorf("%s: the verdict decides nothing", declarations[index].Name)
			}
		}
		// A declaration within the budget needs no explanation: the bound on its
		// own line already says what happened, so a reason there would repeat it.
		if findings[0].Reason != "" {
			t.Errorf("the within finding repeats itself: %q", findings[0].Reason)
		}
		// The conditional finding names the cause a reader acts on: the bound is
		// present, it is not established, and the assumption it rests on is the one
		// the analysis stated rather than a generic sentence about assumptions.
		if !strings.Contains(findings[1].Reason, "conditional") ||
			!strings.Contains(findings[1].Reason, conditional().Assumptions[0]) {
			t.Errorf("the conditional reason does not name its cause: %q", findings[1].Reason)
		}
		if findings[1].Conditional != true {
			t.Error("the conditional finding is not marked conditional")
		}
		if findings[2].Reason == "" {
			t.Error("the unknown finding carries no reason at all")
		}
	})

	t.Run("the unknown reason is the analysis's own", func(t *testing.T) {
		declarations := []complexityqa.Declaration{
			{Name: "func Length", Bound: conditional(), Reason: "len of a slice, conditional on the " +
				"predeclared built-in not being shadowed elsewhere in the package"},
			{Name: "func Total", Bound: unknown(), Reason: "the body contains a loop over a slice"},
			{Name: "func Silent", Bound: unknown()},
		}
		findings := complexityqa.Budgeted(selected(), declarations)
		// The conditional cause is named, and it is the specific assumption the
		// bound carries: len(s) is conditional on the predeclared name not being
		// shadowed, which is what a reader would have to check.
		if !strings.Contains(findings[0].Reason, "shadowed") {
			t.Errorf("the conditional reason does not name its cause: %q", findings[0].Reason)
		}
		// The specific unsupported construct the analysis named reaches the reader.
		if !strings.Contains(findings[1].Reason, "loop over a slice") {
			t.Errorf("the unknown finding does not carry the analysis's reason: %q", findings[1].Reason)
		}
		// A declaration whose analysis carried no explanation still says something
		// rather than printing nothing at all.
		if findings[2].Reason == "" {
			t.Error("a declaration with no analysis reason carries no finding reason")
		}
	})

	t.Run("with no budget selected", func(t *testing.T) {
		findings := complexityqa.Budgeted(complexityqa.Budget{}, declarations)
		for _, finding := range findings {
			if finding.Verdict != complexityqa.VerdictInconclusive {
				t.Errorf("%s: verdict = %v, want %v", finding.Declaration.Name, finding.Verdict,
					complexityqa.VerdictInconclusive)
			}
			// "No budget selected" is stated once for the run, not repeated on
			// every declaration line.
			if finding.Reason != "" {
				t.Errorf("the %s reason repeats the run-level statement: %q",
					finding.Declaration.Name, finding.Reason)
			}
		}
	})

	t.Run("with nothing to evaluate", func(t *testing.T) {
		if findings := complexityqa.Budgeted(selected(), nil); len(findings) != 0 {
			t.Errorf("%d findings, want none", len(findings))
		}
	})
}

// TestGrowthClassesAreNamed covers the words the comparator's report renders:
// every class names itself, and an unknown class says so rather than reaching a
// reader as a placeholder.
func TestGrowthClassesAreNamed(t *testing.T) {
	classes := map[complexityqa.Growth]string{
		complexityqa.GrowthConstant:    "Θ(1)",
		complexityqa.GrowthLogarithmic: "Θ(log n)",
		complexityqa.GrowthLinear:      "Θ(n)",
		complexityqa.GrowthPolynomial:  "Θ(n^k), k > 1",
		complexityqa.GrowthExponential: "Θ(c^n)",
		complexityqa.GrowthUnknown:     "unknown growth",
	}
	for growth, want := range classes {
		if growth.String() != want {
			t.Errorf("%d renders %q, want %q", growth, growth.String(), want)
		}
	}
	// A reason names the class it rests on, so a class must reach a decision
	// rather than fall through to an undecided one.
	for growth := range classes {
		fact := complexityqa.Fact{Growth: growth, Established: true, Evidence: []string{"a synthetic fact"}}
		verdict := complexityqa.Compare(selected(), fact)
		if growth == complexityqa.GrowthUnknown {
			if verdict != complexityqa.VerdictInconclusive {
				t.Errorf("an unknown class: verdict = %v, want %v", verdict, complexityqa.VerdictInconclusive)
			}
			continue
		}
		if !verdict.Decides() {
			t.Errorf("%s: verdict = %v, want a decision", growth, verdict)
		}
	}
}

// TestVerdictsAndBudgetsAreNamed covers the words a report renders, so no outcome
// reaches a reader as an unnamed value.
func TestVerdictsAndBudgetsAreNamed(t *testing.T) {
	named := map[complexityqa.Verdict]string{
		complexityqa.VerdictWithin:       "within budget",
		complexityqa.VerdictOver:         "over budget",
		complexityqa.VerdictInconclusive: "inconclusive",
	}
	for verdict, want := range named {
		if verdict.String() != want {
			t.Errorf("verdict %d renders %q, want %q", verdict, verdict.String(), want)
		}
	}
	outcomes := map[complexityqa.Outcome]string{
		complexityqa.OutcomePass:             "pass",
		complexityqa.OutcomeNeedsImprovement: "needs improvement",
		complexityqa.OutcomeInconclusive:     "inconclusive",
	}
	for outcome, want := range outcomes {
		if outcome.String() != want {
			t.Errorf("outcome %d renders %q, want %q", outcome, outcome.String(), want)
		}
	}
	if selected().Kind.String() != "constant time" {
		t.Errorf("the constant budget kind renders %q, want %q", selected().Kind.String(), "constant time")
	}
}

// TestTheZeroValuesDecideNothing covers the fail-closed default: every typed
// value this package produces decides nothing until it is filled in, so a value
// a caller forgot to set cannot read as a pass or a budget.
func TestTheZeroValuesDecideNothing(t *testing.T) {
	var verdict complexityqa.Verdict
	var outcome complexityqa.Outcome
	var fact complexityqa.Fact
	var kind complexityqa.BudgetKind
	if verdict.Decides() {
		t.Error("the zero verdict reports itself as a decision")
	}
	if verdict.String() != "not evaluated" {
		t.Errorf("the zero verdict renders %q, want %q", verdict.String(), "not evaluated")
	}
	if outcome.String() != "not evaluated" {
		t.Errorf("the zero outcome renders %q, want %q", outcome.String(), "not evaluated")
	}
	if fact.Supported() {
		t.Error("the zero fact reports itself supported")
	}
	if kind.String() != "no budget" {
		t.Errorf("the zero budget kind renders %q, want %q", kind.String(), "no budget")
	}
	if (complexityqa.GrowthUnknown).String() != "unknown growth" {
		t.Errorf("the zero growth renders %q, want %q", complexityqa.GrowthUnknown.String(), "unknown growth")
	}
	summary := complexityqa.Aggregate(complexityqa.Budget{}, nil, 0, 0)
	if summary.Outcome != complexityqa.OutcomeInconclusive || summary.Counts.Evaluated != 0 {
		t.Errorf("an empty aggregate = %+v, want inconclusive with no evaluation", summary)
	}
}

// TestCountsSeparateEstablishedConditionalAndUnknown covers the tally a report
// states: established, conditional, and unknown are three different things and
// are counted as three different things, on a bare check as much as on one with a
// budget. A declaration with no bound is unknown, which is not the same statement
// as no budget having been selected.
func TestCountsSeparateEstablishedConditionalAndUnknown(t *testing.T) {
	established := constant()
	conditionalBound := conditional()
	findings := complexityqa.Budgeted(selected(), []complexityqa.Declaration{
		{Name: "func Answer", Bound: established},
		{Name: "func Length", Bound: conditionalBound},
		{Name: "func Total", Bound: unknown(), Reason: "the body contains a loop"},
		{Name: "func Width", Bound: unknown(), Reason: "a call to an unresolved import"},
	})
	summary := complexityqa.Aggregate(selected(), findings, 0, 0)

	counts := summary.Counts
	if counts.Evaluated != 4 || counts.Within != 1 || counts.Over != 0 || counts.Inconclusive != 3 {
		t.Errorf("verdict counts = %+v, want 4 evaluated, 1 within, 3 inconclusive", counts)
	}
	if counts.Established != 1 {
		t.Errorf("established = %d, want 1", counts.Established)
	}
	if counts.Conditional != 1 {
		t.Errorf("conditional = %d, want 1", counts.Conditional)
	}
	if counts.Unknown != 2 {
		t.Errorf("unknown = %d, want 2", counts.Unknown)
	}
	// The three are disjoint and together account for every evaluated
	// declaration, so a reader can add them up and get the tally back.
	if counts.Established+counts.Conditional+counts.Unknown != counts.Evaluated {
		t.Errorf("the split does not account for every declaration: %+v", counts)
	}
	if counts.Assessed != counts.Established+counts.Conditional {
		t.Errorf("assessed = %d, want established plus conditional: %+v", counts.Assessed, counts)
	}
	// An unknown declaration is not a pass, and it is a different statement from
	// a run with no budget at all.
	if summary.Outcome != complexityqa.OutcomeInconclusive {
		t.Errorf("outcome = %v, want %v", summary.Outcome, complexityqa.OutcomeInconclusive)
	}
	unbudgeted := complexityqa.Aggregate(complexityqa.Budget{}, findings, 0, 0)
	if unbudgeted.Counts.Unknown != 2 || unbudgeted.Counts.Conditional != 1 {
		t.Errorf("the bare check lost the split: %+v", unbudgeted.Counts)
	}
}
