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
// A proved linear, logarithmic, nested or sequential range bound exceeds a constant
// budget. FactOf checks the typed growth class, expression and dimensions, and reads
// the dependent triangular bound only through the one shape the analysis proves for it,
// which is always conditional. Compare requires unconditional evidence, so a bound
// that is only conditional stays inconclusive whatever class it states, and a
// triangular bound is never a proven exceedance. Inconsistent facts and unsupported
// declarations remain inconclusive.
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
//
// # Exemptions exclude evaluation, not cost
//
// A developer may exclude expensive but necessary work with a directive the caller
// resolved from the source. Excluding a unit excludes it from budget evaluation
// and nothing else: an excluded declaration is reported as Skipped with its
// verified identity, its location, and the reason the developer stated, and it is
// never counted as passed or failed. A directive at statement granularity narrows
// a declaration to its remaining direct statements, which are assessed
// individually and reported as Partial: that is partial coverage, never a
// certificate about the whole declaration, and the declaration's own inclusive
// bound is carried through as context rather than discarded.
//
// Nothing in this package infers a bound from an exemption. The cost of excluded
// work is not subtracted from anything, an excluded declaration keeps the bound
// the analysis reported for it, and a run in which every unit was excluded has
// evaluated nothing and stays Inconclusive.
package complexityqa

import (
	"go/token"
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
// Nested slice ranges use GrowthPolynomial for budget comparison only.
// Reports keep the two independent sizes and the original expression.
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
	// GrowthPolynomial includes powers of one input and products of independent sizes.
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
	// Dimension is the input size the bound grows in, carried from the analysis's
	// own typed record so a report can name the size a finding is about instead of
	// restating a symbol the reader has no way to resolve. It is zero for a class
	// that grows with no input size, and a supported growing fact always carries
	// one: a fact without a size it grows in is not a fact.
	Dimension analysis.Dimension
	// InnerDimension carries the second size for the two classes that state a pair
	// of independent lengths — nested ranges and sequential ranges — in the order
	// the bound states them, and is zero for every other class.
	InnerDimension analysis.Dimension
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
	// Skip is the developer directive that excludes work in this declaration from
	// budget evaluation, and reports no exclusion when the zero Skip is left in
	// place. An exclusion changes what is evaluated and never what the analysis
	// established: the declaration keeps its identity, its location, and the bound
	// above whatever the directive says.
	Skip Skip
	// Statements holds the analysis's result for each direct statement of the
	// declaration's body, in source order. It is filled in only for a declaration
	// Skip narrows, because a declaration evaluated whole needs no statement-level
	// result and a caller never synthesizes one. Every statement is supplied, and
	// each excluded one is marked as such, so the narrowing rests on that marker and
	// never on a line the two lists happen to share.
	Statements []Statement
}

// Skip is the exclusions one file's recognized directives state for one
// declaration.
type Skip struct {
	// Reason is the developer's stated reason for excluding the whole declaration,
	// and is empty unless Whole is true. It is carried through to a report for a
	// reader, is retained even when no budget was selected, and is never consulted
	// for a decision.
	Reason string
	// Line is the physical line the whole-declaration directive is on, zero when
	// the syntax tree established none.
	Line int
	// Whole reports that a directive excludes the whole declaration, so nothing in
	// it is evaluated. When it is false the directive excludes only the direct
	// statements Excluded names, and the declaration is assessed statement by
	// statement instead.
	Whole bool
	// Excluded are the direct statements the directives exclude, in source order,
	// each with the reason its own directive states. It is empty when Whole is
	// true, and a declaration can carry more than one excluded statement, each
	// excluded by its own directive and for its own reason. It is what the report
	// states, never how the narrowing is decided: a statement is excluded because
	// the caller matched a directive to that very statement and marked it.
	Excluded []Excluded
}

// Excluded is one direct statement a directive excludes from assessment.
type Excluded struct {
	// Line is the physical line the statement begins on, zero when the syntax tree
	// established none.
	Line int
	// Reason is the developer's stated reason for this statement's own exclusion.
	Reason string
}

// Statement is one direct statement of a declaration's body with the result the
// analysis reported for it, bound per execution of that statement.
type Statement struct {
	// Line is the physical line the statement begins on, zero when the syntax tree
	// established none.
	Line int
	// Bound is the analysis's bound for the statement. The zero Bound asserts
	// nothing.
	Bound analysis.Bound
	// Reason is the analysis's own explanation of that bound.
	Reason string
	// Missing reports that the analysis reported no result for the statement at
	// all. A missing result is not an unsupported one: nothing was established, so
	// the coverage is incomplete rather than unknown, and it must never be read as
	// a statement that is fine.
	Missing bool
	// Excluded reports that a directive names this very statement, matched by the
	// caller against the syntax the analysis reported. It is the only thing that
	// narrows a partially checked declaration: no line is compared, so two direct
	// statements that open on one line, or an excluded statement whose line matches
	// another's, are told apart exactly.
	Excluded bool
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

// Assessed is one direct statement of a partially checked declaration and the
// outcome the check reached for it against the budget.
type Assessed struct {
	// Line is the physical line the statement begins on, zero when the syntax tree
	// established none.
	Line int
	// Bound is the analysis's bound for the statement per execution, carried
	// through so a report renders what the analysis reported rather than a
	// restatement of the verdict. The zero Bound asserts nothing.
	Bound analysis.Bound
	// Verdict is the outcome for the statement against the budget.
	Verdict Verdict
	// Fact is the bounded fact the comparison rested on. It asserts nothing when
	// the bound was unsupported, so an assessment can never claim a bound that was
	// not there.
	Fact Fact
	// Conditional reports that the analysis reported a supported bound resting on
	// assumptions this file cannot settle.
	Conditional bool
	// Reason explains why the verdict is not the one a supported bound would
	// reach, and is empty when the fact alone decides it.
	Reason string
	// Missing reports that the analysis reported no result for the statement, so
	// the coverage of the declaration is incomplete.
	Missing bool
}

// Partial is one declaration the check assessed statement by statement because a
// directive excluded one or more of its direct statements.
//
// A Partial is a coverage statement, not a certificate. It says which direct
// statements were excluded, which were assessed, and what each assessment reached;
// it says nothing about the cost of the declaration as a whole, and nothing about
// the excluded statements is inferred from the rest.
type Partial struct {
	// Declaration is the declaration, with the inclusive bound the analysis
	// reported for it retained as context.
	Declaration Declaration
	// Excluded are the direct statements the directive excluded, in source order.
	Excluded []Excluded
	// Assessed holds one outcome per remaining direct statement, in source order.
	Assessed []Assessed
}

// Skipped is one declaration a directive excluded from budget evaluation entirely.
type Skipped struct {
	// Declaration is the declaration, with its verified identity, its location, and
	// the bound the analysis reported for it, so an exclusion stays visible instead
	// of disappearing from the report.
	Declaration Declaration
	// Reason is the developer's stated reason.
	Reason string
	// Line is the physical line the directive is on, zero when the syntax tree
	// established none.
	Line int
}

// Run is what evaluating one set of declarations produced.
type Run struct {
	// Findings holds one finding per declaration evaluated whole, in the order the
	// declarations were given.
	Findings []Finding
	// Skipped holds the declarations a directive excluded entirely, in the same
	// order.
	Skipped []Skipped
	// Partial holds the declarations a directive narrowed to their remaining direct
	// statements, in the same order.
	Partial []Partial
}

// Budgeted evaluates every declaration against one budget, in the order they were
// given.
//
// Each declaration is evaluated independently: a declaration that cannot be
// compared is reported Inconclusive with its own reason, and no other declaration's
// result is affected. The comparison itself is Compare, which fails closed on
// anything but a selected budget and a supported fact.
//
// A declaration a directive excludes wholly becomes a Skipped entry and reaches no
// verdict. A declaration a directive narrows becomes a Partial entry, assessed from
// the analysis results of its remaining direct statements, and likewise reaches no
// whole-declaration verdict.
func Budgeted(budget Budget, declarations []Declaration) Run {
	var run Run
	for _, declaration := range declarations {
		switch {
		case declaration.Skip.Whole:
			run.Skipped = append(run.Skipped, Skipped{
				Declaration: declaration,
				Reason:      declaration.Skip.Reason,
				Line:        declaration.Skip.Line,
			})
		case len(declaration.Skip.Excluded) > 0:
			run.Partial = append(run.Partial, assess(budget, declaration))
		default:
			fact := FactOf(declaration)
			verdict := Compare(budget, fact)
			run.Findings = append(run.Findings, Finding{
				Declaration: declaration,
				Verdict:     verdict,
				Fact:        fact,
				Conditional: declaration.Bound.Certainty == analysis.CertaintyConditional,
				Reason:      reason(budget, declaration, verdict),
			})
		}
	}
	return run
}

// assess evaluates one declaration's remaining direct statements individually.
//
// The caller supplies every direct statement and marks the ones a directive names,
// and this narrows by that marker alone, so a verdict can never rest on a line the
// statements merely share. Every remaining statement is assessed from the analysis
// result it carried. A statement with no result is reported Missing rather than
// compared: nothing was established for it, so the coverage of the declaration is
// incomplete and must not be read as a statement that is fine.
func assess(budget Budget, declaration Declaration) Partial {
	partial := Partial{Declaration: declaration, Excluded: declaration.Skip.Excluded}
	for _, statement := range declaration.Statements {
		if statement.Excluded {
			continue
		}
		outcome := Assessed{
			Line:    statement.Line,
			Bound:   statement.Bound,
			Missing: statement.Missing,
			Reason:  statement.Reason,
		}
		if !statement.Missing {
			fact := factOf(statement.Bound)
			outcome.Verdict = Compare(budget, fact)
			outcome.Fact = fact
			outcome.Conditional = statement.Bound.Certainty == analysis.CertaintyConditional
			outcome.Reason = reason(budget,
				Declaration{Bound: statement.Bound, Reason: statement.Reason}, outcome.Verdict)
		}
		partial.Assessed = append(partial.Assessed, outcome)
	}
	return partial
}

// constantExpression is the expression a bound of the constant growth class states.
const constantExpression = "1"

// FactOf states the bounded fact one declaration carries, from the bound the
// analysis reported for it.
//
// A bound is read as a supported fact only from its own typed fields: the tight
// relation Θ, a growth class the analysis states, a dimension whenever the class
// grows, an expression consistent with both, real evidence, and a certainty that is
// established while listing no assumption. The expression is never the evidence and
// no wording is read, so a fabricated string, a class that disagrees with the
// expression or the dimension beside it, an absent dimension, or absent evidence
// yields no growth class rather than a guess, and is never an exceedance or a pass.
func FactOf(declaration Declaration) Fact { return factOf(declaration.Bound) }

// factOf states the bounded fact one bound carries.
//
// The class decides the consistency the bound has to satisfy. The constant class
// states no input size, so its expression is exactly "1" and it carries no dimension
// at all: a size beside a Θ(1) is a claim the two halves cannot both be right about.
// A growing class must state a size a reader can resolve — a real parameter, a symbol
// that class approves for it, and a definition built from exactly those two — and must
// write that same symbol into its expression, because a bound that grows in a size a
// reader cannot find is a claim nobody can check. Anything else — no class, a class
// outside the ones read here, or a set of fields that disagrees with itself — yields no
// fact.
func factOf(bound analysis.Bound) Fact {
	if !bound.Supported() || bound.Kind != analysis.Theta {
		return Fact{}
	}
	// Only the two two-size classes state a second independent size: the nested pair
	// and the sequential sum. An inner size beside any other class is a field that
	// class has no meaning for, and it is refused rather than carried, because a
	// report would render a size the bound does not grow in.
	if bound.Growth != analysis.GrowthNestedRanges && bound.Growth != analysis.GrowthSequentialRanges &&
		bound.InnerDimension != (analysis.Dimension{}) {
		return Fact{}
	}
	// The evidence is what supports the bound, and it has to be real: a bound
	// whose evidence list is empty names nothing behind it, so every entry must
	// name a rule and a blank one is not. This is the whole of the evidence test;
	// no wording is read.
	if !hasEvidence(bound.Evidence) {
		return Fact{}
	}
	// A bound that claims to be established while still listing assumptions it
	// rests on is inconsistent with itself, and the assumption is the part that
	// would have to be believed. It carries no fact rather than one of its two
	// halves being trusted: an established bound lists no assumption, and a
	// conditional one is not established.
	established := bound.Certainty == analysis.CertaintyEstablished && len(bound.Assumptions) == 0
	switch bound.Growth {
	case analysis.GrowthConstant:
		if bound.Expression != constantExpression || bound.Dimension != (analysis.Dimension{}) {
			return Fact{}
		}
		return Fact{
			Growth:      GrowthConstant,
			Established: established,
			Evidence:    bound.Evidence,
		}
	case analysis.GrowthLinear:
		if !growingDimensionConsistent(bound.Dimension) || bound.Expression != "1 + "+bound.Dimension.Symbol {
			return Fact{}
		}
		return Fact{
			Growth:      GrowthLinear,
			Established: established,
			Evidence:    bound.Evidence,
			Dimension:   bound.Dimension,
		}
	case analysis.GrowthLogarithmic:
		if !logarithmicDimensionConsistent(bound.Dimension) ||
			bound.Expression != "1 + log₂ "+bound.Dimension.Symbol {
			return Fact{}
		}
		return Fact{
			Growth:      GrowthLogarithmic,
			Established: established,
			Evidence:    bound.Evidence,
			Dimension:   bound.Dimension,
		}
	case analysis.GrowthTriangular:
		// This single-size polynomial always depends on built-in len.
		if !bound.ValidTriangularTime() {
			return Fact{}
		}
		return Fact{
			Growth:    GrowthPolynomial,
			Evidence:  bound.Evidence,
			Dimension: bound.Dimension,
		}
	case analysis.GrowthNestedRanges:
		// The class is compared as polynomial because that is the class this
		// comparator's order puts it in. Nothing here reads it back out of the bound:
		// both dimensions and the whole expression are still checked as the bound
		// states them, so a comparison against a budget never invents a shape.
		if !nestedDimensionConsistent(bound) {
			return Fact{}
		}
		return Fact{
			Growth:         GrowthPolynomial,
			Established:    established,
			Evidence:       bound.Evidence,
			Dimension:      bound.Dimension,
			InnerDimension: bound.InnerDimension,
		}
	case analysis.GrowthSequentialRanges:
		// The sum of two complete traversals is compared as the class this
		// comparator's order puts a bound that grows in the sum of two lengths in:
		// Linear. Both sizes still travel on the fact unchanged, so a report renders
		// the two lengths the bound states and not one of them, and nothing here
		// reads the class back out of the expression.
		if !sequentialDimensionConsistent(bound) {
			return Fact{}
		}
		return Fact{
			Growth:         GrowthLinear,
			Established:    established,
			Evidence:       bound.Evidence,
			Dimension:      bound.Dimension,
			InnerDimension: bound.InnerDimension,
		}
	default:
		return Fact{}
	}
}

// twoLengthsConsistent checks the two sizes both two-size classes state, and never
// the formula: two different parameter identifiers, the two symbols the shared
// selection picks for that pair of names in the order the bound states them, and a
// length definition for each built from its own parameter and symbol alone. The
// caller checks the expression, because a product and a sum of the same two sizes
// are different claims.
func twoLengthsConsistent(bound analysis.Bound) bool {
	outer, inner := bound.Dimension, bound.InnerDimension
	if outer.Name == inner.Name {
		return false
	}
	chosen := analysis.NestedSymbols(outer.Name, inner.Name)
	if outer.Symbol != chosen[0] || inner.Symbol != chosen[1] {
		return false
	}
	return lengthDimensionConsistent(outer) && lengthDimensionConsistent(inner)
}

// nestedDimensionConsistent checks both lengths, their order and the full product
// formula. The formula is the nested one exactly, so a sum stated over the same two
// sizes is refused here rather than read as a pair.
func nestedDimensionConsistent(bound analysis.Bound) bool {
	outer, inner := bound.Dimension, bound.InnerDimension
	if !twoLengthsConsistent(bound) {
		return false
	}
	return bound.Expression == analysis.NestedExpression(outer.Symbol, inner.Symbol)
}

// sequentialDimensionConsistent checks both lengths, their order — the order the
// two traversals run in — and the full sum formula, which is the sequential one
// exactly, so a product or a single size stated over the same two parameters is
// refused here.
func sequentialDimensionConsistent(bound analysis.Bound) bool {
	if !twoLengthsConsistent(bound) {
		return false
	}
	return bound.Expression == analysis.SequentialExpression(bound.Dimension.Symbol, bound.InnerDimension.Symbol)
}

// lengthDimensionConsistent checks the name and definition. The caller
// checks the symbol because a nested pair reserves both parameter names.
func lengthDimensionConsistent(dimension analysis.Dimension) bool {
	if dimension.Name == "" || dimension.Name == "_" || !token.IsIdentifier(dimension.Name) {
		return false
	}
	return dimension.Definition == dimension.Symbol+" = len("+dimension.Name+")"
}

// Single linear bounds use a slice length, a nonnegative integer size, or the one
// byte-length form the string-range rule states.
func growingDimensionConsistent(dimension analysis.Dimension) bool {
	if byteLengthConsistent(dimension) {
		return true
	}
	if dimension.Symbol == approvedSymbol(dimension.Name) {
		return lengthDimensionConsistent(dimension)
	}
	if dimension.Symbol != integerSymbol(dimension.Name) {
		return false
	}
	if !namedSize(dimension.Name) {
		return false
	}
	return dimension.Definition == dimension.Symbol+" = max(0, "+dimension.Name+")"
}

// The string counter may occupy the first available symbol. Both
// permitted symbols still require an explicit byte-length definition.
func byteLengthConsistent(dimension analysis.Dimension) bool {
	if !namedSize(dimension.Name) {
		return false
	}
	if dimension.Definition != dimension.Symbol+" = len("+dimension.Name+") in bytes" {
		return false
	}
	first, alternate := analysis.StringByteSymbols(dimension.Name)
	return dimension.Symbol == first || dimension.Symbol == alternate
}

// namedSize reports whether a dimension name is a real, non-blank Go identifier
// rather than the blank identifier or a malformed name.
func namedSize(name string) bool {
	return name != "" && name != "_" && token.IsIdentifier(name)
}

// Linear and logarithmic integer sizes use N unless the parameter owns it.
func integerSymbol(parameterName string) string {
	if parameterName == "N" {
		return "M"
	}
	return "N"
}

// approvedSymbol returns the one size symbol a length over a parameter of the given
// name may carry.
//
// n is the symbol a length is stated in, and it yields when the parameter owns that
// name, so a parameter named n is stated in m. This is the same choice the analysis
// makes for its own dimension, restated here as the closed set of symbols a consumer
// accepts rather than as a rule read from the analysis's text.
func approvedSymbol(parameterName string) string {
	if parameterName == "n" {
		return "m"
	}
	return "n"
}

// Halving uses a lower limit of one because the logarithm needs a positive size.
func logarithmicDimensionConsistent(dimension analysis.Dimension) bool {
	if dimension.Name == "" || dimension.Name == "_" || !token.IsIdentifier(dimension.Name) {
		return false
	}
	if dimension.Symbol != integerSymbol(dimension.Name) {
		return false
	}
	return dimension.Definition == dimension.Symbol+" = max(1, "+dimension.Name+")"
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
	// Skipped holds the declarations a directive excluded from evaluation entirely,
	// in the order the declarations were given.
	Skipped []Skipped
	// Partial holds the declarations a directive narrowed to their remaining direct
	// statements, in the same order.
	Partial []Partial
	// Statements holds the tally of the direct statements those declarations had
	// assessed.
	Statements StatementCounts
}

// Counts holds how many evaluated declarations reached each verdict, and the
// breakdown of the inconclusive ones by cause.
//
// The four classes are distinct and none of them is inferred from another: a
// declaration can be assessed without being established, and an unknown bound is
// a different thing from a budget that was never selected.
//
// A declaration a directive excluded is counted nowhere here. An exclusion removes
// a unit from evaluation, so counting it as evaluated, within, or unknown would
// state something the run did not establish; Summary.Skipped and Summary.Partial
// carry it instead.
type Counts struct {
	// Evaluated is how many declarations were compared whole.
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

// StatementCounts holds how many direct statements a run's partially checked
// declarations had assessed, split by what each assessment reached.
//
// These are statements, not declarations: a partially checked declaration is never
// counted in Counts, because it was not compared whole.
type StatementCounts struct {
	// Total is how many direct statements were assessed at all.
	Total int
	// Within is how many were proven within the budget.
	Within int
	// Over is how many were proven to exceed the budget.
	Over int
	// Inconclusive is how many could not be compared.
	Inconclusive int
	// Missing is how many had no analysis result at all, so the coverage of their
	// declarations is incomplete.
	Missing int
	// Excluded is how many direct statements a directive excluded, and so were not
	// assessed.
	Excluded int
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
// exceedance outranks a knowledge gap — and an excluded statement's bound is never
// consulted, so a violation can only come from what was actually assessed;
// otherwise anything that could not be evaluated — no budget, nothing assessed at
// all, an unevaluated declaration, a conditional or unknown one, a statement with
// no result, an unevaluated file, or a type-checking gap — decides
// OutcomeInconclusive; and only a selected budget with every assessed unit proven
// within it and nothing left unresolved decides OutcomePass.
//
// An exclusion never licenses a pass on its own. A run in which every unit was
// excluded assessed nothing and stays OutcomeInconclusive, and a run that passes
// over a partially checked declaration passes for the statements it assessed and
// not for the declaration as a whole.
//
// A gap never erases a proven finding: the violations are still in Summary
// .Findings, and a file that could not be read does not turn a violation into a
// pass or a pass into anything else than the truth about the files that were
// read.
func Aggregate(budget Budget, run Run, gaps int, typeGaps int) Summary {
	summary := Summary{
		Budget:   budget,
		Findings: run.Findings,
		Skipped:  run.Skipped,
		Partial:  run.Partial,
		Gaps:     gaps,
		TypeGaps: typeGaps,
		Outcome:  OutcomeInconclusive,
	}
	for _, finding := range run.Findings {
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
	for _, partial := range run.Partial {
		summary.Statements.Excluded += len(partial.Excluded)
		for _, assessed := range partial.Assessed {
			summary.Statements.Total++
			switch {
			case assessed.Missing:
				summary.Statements.Missing++
			case assessed.Verdict == VerdictWithin:
				summary.Statements.Within++
			case assessed.Verdict == VerdictOver:
				summary.Statements.Over++
			default:
				summary.Statements.Inconclusive++
			}
		}
	}
	switch {
	case summary.Counts.Over > 0, summary.Statements.Over > 0:
		summary.Outcome = OutcomeNeedsImprovement
	case !budget.Selected(), summary.Counts.Evaluated+summary.Statements.Total == 0, gaps > 0, typeGaps > 0,
		summary.Counts.Inconclusive > 0, summary.Statements.Inconclusive > 0, summary.Statements.Missing > 0:
		summary.Outcome = OutcomeInconclusive
	default:
		summary.Outcome = OutcomePass
	}
	return summary
}
