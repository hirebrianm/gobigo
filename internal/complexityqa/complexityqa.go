// Package complexityqa evaluates the complexity facts an analysis established
// for a file against one explicitly selected budget.
//
// It decides nothing about source. It never reads or writes the file system,
// never selects a target, never resolves a dependency, never runs the Go
// command, and retains no state between calls: Evaluate is a pure function of
// the budget and the declarations it is given, and Aggregate is a pure function
// of the findings it is given. Presentation lives in the caller, so the outcome
// a run reports is decided here and rendered there.
//
// # Typed facts, not text
//
// A Budget and a Declaration are closed typed values, and Evaluate compares the
// facts they carry by value. Nothing here reads the prose of a bound, a reason,
// or a diagnostic: a reason is carried through to the report for a reader, never
// consulted for a decision. A Declaration with no evidence is therefore not a
// constant because its Reason sounded like one.
//
// # The supported budget
//
// This release supports one budget: a constant time bound, selected as the ASCII
// token constant. Θ(1) is a measured tight bound and O(1) is the selected upper
// limit: a declaration passes the budget when its established tight bound is
// exactly Θ(1) with real evidence and no assumption. Neither expression is a
// flag value. Every other shape — missing, unknown, conditional, or
// inconsistent — is Inconclusive, because "could not establish" is not "within
// budget" and must never certify a declaration.
//
// # The supported verdict
//
// Over is the verdict that a declaration is proven to exceed its budget. It is
// reachable only from a growth class that grows faster than a constant, and this
// version of the analyzer classifies constant-time operations only, so no run
// over real source can produce it today. A loop, an opaque call, an arbitrary
// bound expression, or missing evidence is not a violation: it is unknown, and
// unknown is Inconclusive. The contract is exercised on synthetic growth facts
// in the package tests, and those facts are not analyzer output.
//
// # Coverage is not a pass
//
// Aggregate refuses a pass unless a budget was selected, at least one declaration
// was evaluated, every evaluated declaration is within budget, no declaration
// rests on an assumption, no file could not be evaluated at all, and no file
// carried a type-checking gap. A file that failed to load, did not parse
// completely, failed to analyze, or was reported ill typed is a Gap, and one Gap
// keeps the whole run Inconclusive: an unevaluated file may hold a declaration
// that exceeds the budget, and saying "pass" would hide it. Gaps never erase the
// findings already proven — a declaration proven over keeps its finding, and a
// violation outranks a gap.
package complexityqa

import (
	"strings"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// Budget is the complexity budget a check evaluates declarations against.
//
// The zero Budget selects no budget, because its Kind is BudgetNone. A check with
// no budget evaluates nothing and can never pass, because certifying a declaration
// against no policy would certify nothing.
type Budget struct {
	// Kind names which bound the budget is stated in.
	Kind BudgetKind
}

// BudgetKind is the bound a Budget states.
type BudgetKind int

const (
	// BudgetNone is no budget at all: the zero Kind, so a Budget nobody filled
	// in selects nothing rather than defaulting to a policy.
	BudgetNone BudgetKind = iota
	// BudgetConstantTime is a constant time budget, O(1) per invocation. It is
	// the only budget this package supports, and the token a caller selects it
	// with is BudgetTokenConstant.
	BudgetConstantTime
)

// BudgetTokenConstant is the ASCII token that selects the constant time budget,
// as a caller spells it. It is the only accepted budget token, and it is not a
// mathematical expression: Θ(1) is the measured tight bound the analysis reports
// and O(1) is the upper limit the token selects, so neither is ever a flag value.
const BudgetTokenConstant = "constant"

// String names the budget kind for a report.
func (k BudgetKind) String() string {
	switch k {
	case BudgetConstantTime:
		return "constant time"
	default:
		return "no budget"
	}
}

// Selected reports whether the budget was selected: a budget with no Kind
// selects nothing, whatever else a caller attached to it.
func (b Budget) Selected() bool { return b.Kind == BudgetConstantTime }

// Growth is an asymptotic growth class a bound asserts.
//
// Only the three classes this package needs exist: the absence of a class, a
// class that does not grow, and the classes a proven exceedance can rest on.
// The named superconstant classes are what the synthetic over-budget comparator
// test uses; the analyzer reports no larger bound today, so no run over real
// source reaches them.
type Growth int

const (
	// GrowthUnknown asserts no growth class.
	GrowthUnknown Growth = iota
	// GrowthConstant is a bound that does not grow with any input size: Θ(1).
	GrowthConstant
	// GrowthLogarithmic grows with the logarithm of an input size: Θ(log n).
	GrowthLogarithmic
	// GrowthLinear grows with one input size: Θ(n).
	GrowthLinear
	// GrowthPolynomial grows with a power of an input size: Θ(n²), Θ(n³), and
	// so on.
	GrowthPolynomial
	// GrowthExponential grows with an exponential of an input size.
	GrowthExponential
)

// String names the growth class in asymptotic notation, so a report can name a
// class without inventing an expression for it.
func (g Growth) String() string {
	switch g {
	case GrowthConstant:
		return "Θ(1)"
	case GrowthLogarithmic:
		return "Θ(log n)"
	case GrowthLinear:
		return "Θ(n)"
	case GrowthPolynomial:
		return "Θ(n^k), k > 1"
	case GrowthExponential:
		return "Θ(c^n)"
	default:
		return "unknown growth"
	}
}

// Fact is one bounded fact a declaration carries: an asymptotic growth class and
// how much evidence supports it.
//
// The zero Fact asserts nothing, so a Fact nobody filled in cannot be read as a
// supported bound.
type Fact struct {
	// Growth is the growth class the bound asserts.
	Growth Growth
	// Established reports that the analysis established the bound under its
	// documented cost model, with every precondition it depends on settled.
	// A conditional bound is not established: it rests on an assumption, and a
	// budget check does not accept an assumption in place of evidence.
	Established bool
	// Evidence names the rules that produced the bound. A fact with no evidence
	// names nothing that supports it and fails closed, so an "established"
	// bound carrying no evidence is never a fact.
	Evidence []string
}

// Supported reports whether the fact is a supported bound: a growth class this
// package implements, established under the model, with at least one rule behind
// it.
//
// The class is admitted by an exhaustive switch over the declared classes rather
// than by excluding the unknown one, so a value outside those constants is not
// supported: an out-of-range Growth is a value no rule produced, and reading it as
// a bound would let an unfilled or corrupt value certify a declaration. An evidence
// list whose entries are all blank names no rule behind it either.
func (f Fact) Supported() bool {
	if !f.Established || !hasEvidence(f.Evidence) {
		return false
	}
	switch f.Growth {
	case GrowthConstant, GrowthLogarithmic, GrowthLinear, GrowthPolynomial, GrowthExponential:
		return true
	default:
		return false
	}
}

// Verdict is the outcome of comparing one declaration against one budget.
type Verdict int

const (
	// VerdictNone decides nothing. It is the zero Verdict, so a Verdict nobody
	// filled in decides nothing rather than reading as a pass.
	VerdictNone Verdict = iota
	// VerdictWithin holds that the declaration's bound is within the budget:
	// its established bound asserts a growth class the budget accepts.
	VerdictWithin
	// VerdictOver holds that the declaration is proven to exceed the budget:
	// its established bound asserts a growth class that grows faster than the
	// budget's.
	VerdictOver
	// VerdictInconclusive holds that neither can be said: the bound is missing,
	// unsupported, conditional, inconsistent, or there is no budget to compare
	// it against.
	VerdictInconclusive
)

// String names the verdict, so a report can state an outcome in one word.
func (v Verdict) String() string {
	switch v {
	case VerdictWithin:
		return "within budget"
	case VerdictOver:
		return "over budget"
	case VerdictInconclusive:
		return "inconclusive"
	default:
		return "not evaluated"
	}
}

// Decides reports whether the verdict is a decision about the declaration.
// VerdictNone is the verdict of a comparison that never happened.
func (v Verdict) Decides() bool { return v != VerdictNone }

// Compare returns the verdict one bounded fact reaches against one budget.
//
// The budget must be selected and the fact must be supported; anything else is
// Inconclusive rather than a pass, because a comparison that could not be made
// has decided nothing. A supported constant fact is Within, which is what a
// measured tight Θ(1) is against a selected upper limit of O(1). Every class that
// grows faster than a constant is Over. A class that is not one of those asserts
// nothing comparable and is Inconclusive, so no unfilled or out-of-range value is
// ever read as a fit.
func Compare(budget Budget, fact Fact) Verdict {
	if !budget.Selected() || !fact.Supported() {
		return VerdictInconclusive
	}
	switch fact.Growth {
	case GrowthConstant:
		return VerdictWithin
	case GrowthLogarithmic, GrowthLinear, GrowthPolynomial, GrowthExponential:
		return VerdictOver
	default:
		return VerdictInconclusive
	}
}

// Declaration is one named declaration a check evaluates, with the bound and the
// explanation the analysis reported for it.
type Declaration struct {
	// File is the display path of the file the declaration was declared in, as
	// the report names it.
	File string
	// Line is the physical line the declaration begins on, zero when the syntax
	// tree established none.
	Line int
	// Name is the declaration's own name, and its receiver type where it has
	// one, so two methods that share a name are told apart.
	Name string
	// Bound is the analysis's bound for the declaration per invocation. The zero
	// Bound asserts nothing.
	Bound analysis.Bound
	// Reason is the analysis's own explanation of the bound: why it holds, or
	// exactly which construct is unsupported and why, or what a conditional bound
	// rests on. It is the specific cause a reader needs, so it is what a finding
	// carries; no decision depends on its wording.
	Reason string
}

// Finding is one declaration's outcome against the selected budget.
type Finding struct {
	// Declaration is the declaration the finding is about, carrying the
	// analysis's own explanation of its bound.
	Declaration Declaration
	// Verdict is the outcome of the comparison. It is never VerdictNone: every
	// evaluated declaration is decided one way or the other.
	Verdict Verdict
	// Fact is the bounded fact the comparison rested on. It asserts nothing when
	// the bound was unsupported, so a finding can never claim a bound that was
	// not there.
	Fact Fact
	// Conditional reports that the analysis reported a supported bound resting on
	// assumptions this file cannot settle. Such a bound is never a fit, so the
	// finding is Inconclusive even though a bound is present, and this is the
	// distinction that keeps a conditional out of a pass count.
	Conditional bool
	// Reason explains why the verdict is not the one a supported bound would
	// reach. It is empty when the verdict follows from the fact itself, so the
	// explanation is never stated twice for one finding.
	Reason string
}

// Budgeted evaluates every declaration against one budget and returns one
// finding per declaration, in the order they were given.
//
// Each declaration is evaluated independently: a declaration that cannot be
// compared is reported Inconclusive with its own reason, and no other
// declaration's result is affected. The comparison itself is Compare, which
// fails closed on anything but a selected budget and a supported fact.
func Budgeted(budget Budget, declarations []Declaration) []Finding {
	findings := make([]Finding, 0, len(declarations))
	for _, declaration := range declarations {
		fact := FactOf(declaration)
		verdict := Compare(budget, fact)
		findings = append(findings, Finding{
			Declaration: declaration,
			Verdict:     verdict,
			Fact:        fact,
			Conditional: declaration.Bound.Certainty == analysis.CertaintyConditional,
			Reason:      reason(budget, declaration, verdict),
		})
	}
	return findings
}

// FactOf states the bounded fact one declaration carries, from the bound the
// analysis reported for it.
//
// A bound is read as a supported fact only when it is exactly the closed constant
// case: the tight relation Θ, the expression exactly "1", real evidence, and a
// certainty that is established while listing no assumption. That is a typed test
// on the bound's own fields. A larger bound the analyzer reports today does not
// exist — this version classifies constant-time operations only — so no other
// expression is interpreted, and an expression this function does not recognize
// yields no growth class rather than a guess read out of its text.
func FactOf(declaration Declaration) Fact {
	bound := declaration.Bound
	if !bound.Supported() || bound.Kind != analysis.Theta || bound.Expression != "1" {
		return Fact{}
	}
	// A bound that claims to be established while still listing assumptions it
	// rests on is inconsistent with itself, and the assumption is the part that
	// would have to be believed. It carries no fact rather than one of its two
	// halves being trusted: an established bound lists no assumption, and a
	// conditional one is not established.
	established := bound.Certainty == analysis.CertaintyEstablished && len(bound.Assumptions) == 0
	// The evidence is what supports the bound, and it has to be real: a bound
	// whose evidence list is empty names nothing behind it, so every entry must
	// name a rule and a blank one is not. This is the whole of the evidence test;
	// no wording is read.
	if !hasEvidence(bound.Evidence) {
		return Fact{}
	}
	return Fact{
		Growth:      GrowthConstant,
		Established: established,
		Evidence:    bound.Evidence,
	}
}

// hasEvidence reports whether every entry of an evidence list names a rule: the
// list is non-empty and no entry is empty or blank whitespace.
func hasEvidence(evidence []string) bool {
	if len(evidence) == 0 {
		return false
	}
	for _, entry := range evidence {
		if strings.TrimSpace(entry) == "" {
			return false
		}
	}
	return true
}

// reason explains why one finding's verdict is not what its fact would have
// reached, and stays empty when no explanation is owed: a Within or an Over
// verdict follows from the fact itself, so stating it again would only repeat the
// finding's own line.
//
// With a budget selected the explanation names the specific cause the analysis
// reported — the shadowing assumption a conditional bound rests on, or the
// unsupported construct behind an unknown one — because a generic sentence that
// says only "no supported bound" is the same for every declaration and tells the
// reader nothing they can act on.
func reason(budget Budget, declaration Declaration, verdict Verdict) string {
	if verdict == VerdictWithin || verdict == VerdictOver {
		return ""
	}
	if !budget.Selected() {
		// Stated once for the run rather than per declaration: no declaration is
		// compared without a budget, and repeating it on every line would say the
		// same thing as often as there are declarations.
		return ""
	}
	if declaration.Bound.Certainty == analysis.CertaintyConditional {
		// The conditional bound is the specific cause: it is present, and it rests
		// on assumptions the file cannot settle, which is what keeps it out of a
		// pass. Naming which ones the bound lists is what makes the line actionable
		// — "len(s)" needs the predeclared name not to be shadowed — so the
		// assumption the analysis stated is carried through rather than replaced by
		// a generic sentence about assumptions.
		if len(declaration.Bound.Assumptions) > 0 {
			return "conditional bound, not established: it rests on " +
				strings.Join(declaration.Bound.Assumptions, "; ")
		}
		return "conditional bound, not established: it rests on an assumption this file cannot settle"
	}
	if specific := strings.TrimSpace(declaration.Reason); specific != "" {
		return specific
	}
	return "no supported bound"
}

// Outcome is the result of one check run.
type Outcome int

const (
	// OutcomeNone decides nothing. It is the zero Outcome, so a run that
	// produced no report at all decides nothing rather than reading as a pass.
	OutcomeNone Outcome = iota
	// OutcomePass holds that every evaluated declaration is within the budget.
	// It requires a selected budget, at least one evaluated declaration, no
	// violation, no conditional or unknown declaration, no unevaluated file, and
	// no file with a type-checking gap.
	OutcomePass
	// OutcomeNeedsImprovement holds that at least one declaration is proven to
	// exceed the budget.
	OutcomeNeedsImprovement
	// OutcomeInconclusive holds that the run evaluated nothing, could not
	// compare every declaration, or could not evaluate every file completely.
	OutcomeInconclusive
)

// String names the outcome, so a report can state it once for the run.
func (o Outcome) String() string {
	switch o {
	case OutcomePass:
		return "pass"
	case OutcomeNeedsImprovement:
		return "needs improvement"
	case OutcomeInconclusive:
		return "inconclusive"
	default:
		return "not evaluated"
	}
}

// Summary is the whole run's decision, with the counts a report needs.
type Summary struct {
	// Outcome is the run's outcome.
	Outcome Outcome
	// Budget is the budget the run evaluated against.
	Budget Budget
	// Findings holds one finding per evaluated declaration, in the order the
	// declarations were given.
	Findings []Finding
	// Counts holds the per-verdict counts of those findings and the split of the
	// inconclusive ones into the causes that produced them.
	Counts Counts
	// Gaps counts the files that could not be evaluated at all, so a declaration
	// in one of them was not compared with the budget.
	Gaps int
	// TypeGaps counts the files that were analyzed completely but whose own code
	// the type checker reported a problem in. Their declarations were compared and
	// keep their findings, but the file is not certified, so the run cannot pass.
	TypeGaps int
}

// Counts holds how many evaluated declarations reached each verdict, and the
// breakdown of the inconclusive ones by cause.
//
// The four classes are distinct and none of them is inferred from another: a
// declaration can be assessed without being established, and an unknown bound is
// a different thing from a budget that was never selected.
type Counts struct {
	// Evaluated is how many declarations were compared at all.
	Evaluated int
	// Within is how many were proven within the budget.
	Within int
	// Over is how many were proven to exceed the budget.
	Over int
	// Inconclusive is how many could not be compared: unknown, conditional,
	// inconsistent, or unevidenced evidence.
	Inconclusive int
	// Assessed is how many carried a supported bound at all, established or
	// otherwise. It is the number of declarations the analysis said something
	// definite about.
	Assessed int
	// Established is how many carried a bound the analysis established with real
	// evidence and no assumption.
	Established int
	// Conditional is how many carried a bound resting on assumptions. It is a
	// subset of Assessed and of Inconclusive, never a pass.
	Conditional int
	// Unknown is how many carried no supported bound at all.
	Unknown int
}

// Aggregate decides one run's outcome from what its files produced.
//
// gaps counts the files whose declarations were not evaluated at all, and
// typeGaps counts the files that were analyzed completely but whose own code the
// type checker reported a problem in. The two are counted apart because they mean
// different things — one left its declarations unevaluated, the other had them
// evaluated without certifying them — and both keep the run from passing, because
// either way part of the evidence is not established.
//
// The precedence is fixed and fails closed: a proven violation decides
// OutcomeNeedsImprovement whatever else the run carries, because a known
// exceedance outranks a knowledge gap; otherwise anything that could not be
// evaluated — no budget, no declaration, an unevaluated declaration, a
// conditional or unknown one, an unevaluated file, or a type-checking gap —
// decides OutcomeInconclusive; and only a selected budget with every evaluated
// declaration proven within it and nothing left unresolved decides OutcomePass.
//
// A gap never erases a proven finding: the violations are still in Summary
// .Findings, and a file that could not be read does not turn a violation into a
// pass or a pass into anything else than the truth about the files that were
// read.
func Aggregate(budget Budget, findings []Finding, gaps int, typeGaps int) Summary {
	summary := Summary{
		Budget:   budget,
		Findings: findings,
		Gaps:     gaps,
		TypeGaps: typeGaps,
		Outcome:  OutcomeInconclusive,
	}
	for _, finding := range findings {
		summary.Counts.Evaluated++
		switch finding.Verdict {
		case VerdictWithin:
			summary.Counts.Within++
		case VerdictOver:
			summary.Counts.Over++
		default:
			summary.Counts.Inconclusive++
		}
		// The split of the declarations is counted by what the analysis reported
		// for them, which is a different question from the verdict: a bound can be
		// present and still not a fit, and a declaration with no bound at all is
		// unknown rather than conditional. Established, conditional, and unknown
		// are disjoint and together are the assessed declarations.
		switch {
		case finding.Fact.Supported() && finding.Fact.Established:
			summary.Counts.Assessed++
			summary.Counts.Established++
		case finding.Conditional:
			summary.Counts.Assessed++
			summary.Counts.Conditional++
		default:
			summary.Counts.Unknown++
		}
	}
	switch {
	case summary.Counts.Over > 0:
		summary.Outcome = OutcomeNeedsImprovement
	case !budget.Selected(), summary.Counts.Evaluated == 0, gaps > 0, typeGaps > 0,
		summary.Counts.Inconclusive > 0:
		summary.Outcome = OutcomeInconclusive
	default:
		summary.Outcome = OutcomePass
	}
	return summary
}
