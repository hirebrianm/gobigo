// Package complexityqa checks typed analysis results against a constant-time
// budget. It reads no source files and makes no decisions from diagnostic text.
//
// [Budgeted] evaluates declarations in source order. An established Θ(1)
// bound satisfies the O(1) budget. An established growing bound exceeds it.
// Missing, conditional or inconsistent evidence yields an inconclusive verdict.
//
// Whole-declaration exclusions appear in [Run.Skipped]. Statement exclusions
// limit the check to the remaining direct statements in [Run.Partial].
// A pass on those statements says nothing about the excluded work.
//
// [Aggregate] gives a proven violation precedence over incomplete coverage.
// A pass requires a selected budget, at least one assessed unit, and no
// violations, inconclusive results or coverage gaps.
package complexityqa

import (
	"go/token"
	"strings"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// Budget is the complexity budget a check evaluates declarations against. The
// zero Budget selects no budget, and a check with no budget can never pass.
type Budget struct {
	// Kind names which bound the budget is stated in.
	Kind BudgetKind
}

// BudgetKind is the bound a Budget states.
type BudgetKind int

const (
	// BudgetNone is no budget at all, and is the zero Kind.
	BudgetNone BudgetKind = iota
	// BudgetConstantTime is a constant time budget, O(1) per invocation, and is
	// the only budget this package supports.
	BudgetConstantTime
)

// BudgetTokenConstant is the ASCII token that selects the constant time budget,
// and it is the only accepted budget token.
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

// Selected reports whether the budget was selected.
func (b Budget) Selected() bool { return b.Kind == BudgetConstantTime }

// Growth classifies asymptotic costs for comparison. The vocabulary is
// broader than the bounds the analyzer currently proves. Nested ranges use
// GrowthPolynomial and sequential ranges use GrowthLinear.
type Growth int

const (
	// GrowthUnknown asserts no growth class.
	GrowthUnknown Growth = iota
	// GrowthConstant is a bound that does not grow with any input size.
	GrowthConstant
	// GrowthLogarithmic grows with the logarithm of one input size.
	GrowthLogarithmic
	// GrowthLinear includes a single traversal and sums of independent traversals.
	GrowthLinear
	// GrowthPolynomial includes powers of one input and products of independent sizes.
	GrowthPolynomial
	// GrowthExponential grows with an exponential of one input size.
	GrowthExponential
)

// String names the growth class in asymptotic notation.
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

// Fact carries a growth class, its evidence and any input dimensions.
// The zero value represents an unknown bound.
type Fact struct {
	// Growth is the growth class the bound asserts.
	Growth Growth
	// Established reports that the analysis established the bound under its cost
	// model, with every precondition it depends on settled.
	Established bool
	// Evidence names the rules that produced the bound.
	Evidence []string
	// Dimension is the input size the bound grows in, and is zero for a class that
	// grows with no input size.
	Dimension analysis.Dimension
	// InnerDimension carries the second size for nested and sequential ranges, in
	// the order the bound states them, and is zero for every other class.
	InnerDimension analysis.Dimension
}

// Supported requires an established bound, a recognized growth class and
// nonblank evidence. [FactOf] checks the original expression and dimensions.
func (f Fact) Supported() bool {
	if !f.Established || !nonblankEntries(f.Evidence) {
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
	// VerdictNone decides nothing, and is the zero Verdict.
	VerdictNone Verdict = iota
	// VerdictWithin holds that the established bound asserts a class the budget
	// accepts.
	VerdictWithin
	// VerdictOver holds that the established bound asserts a class the budget does
	// not accept.
	VerdictOver
	// VerdictInconclusive holds that neither can be said, because the bound is
	// missing, unsupported, conditional or inconsistent, or no budget was selected.
	VerdictInconclusive
)

// String names the verdict.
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
func (v Verdict) Decides() bool { return v != VerdictNone }

// Compare checks a fact against the selected budget. A supported constant
// fact is within budget and a supported growing fact is over. Without a
// supported fact or a selected budget, the result is inconclusive.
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
	// File is the display path of the file the declaration was declared in.
	File string
	// Line is where the declaration begins, zero when the tree established none.
	Line int
	// Name is the declaration's own name, and its receiver type where it has one,
	// so two methods that share a name are told apart.
	Name string
	// Bound is the analysis's bound for the declaration per invocation.
	Bound analysis.Bound
	// Reason is the analysis's own explanation of the bound, carried through to a
	// finding for a reader.
	Reason string
	// Skip is the developer directive that excludes work in this declaration from
	// budget evaluation, and the zero Skip reports no exclusion.
	Skip Skip
	// Statements holds the analysis's result for each direct statement of the
	// declaration's body, in source order, and is filled in only for a declaration
	// Skip narrows. Each excluded one is marked, so the narrowing never rests on a
	// line the statements merely share.
	Statements []Statement
}

// Skip is the exclusions one file's recognized directives state for one
// declaration.
type Skip struct {
	// Reason is the developer's stated reason for the whole-declaration exclusion,
	// empty unless Whole is true, and is never consulted for a decision.
	Reason string
	// Line is where the directive is, zero when the tree established none.
	Line int
	// Whole reports that a directive excludes the whole declaration, so nothing in
	// it is evaluated. When it is false only the statements Excluded names go.
	Whole bool
	// Excluded are the direct statements the directives exclude, in source order,
	// each with the reason its own directive states, and is empty when Whole is
	// true. The narrowing rests on the marker in Statement.Excluded.
	Excluded []Excluded
}

// Excluded is one direct statement a directive excludes from assessment.
type Excluded struct {
	// Line is where the statement begins, zero when the tree established none.
	Line int
	// Reason is the developer's stated reason for this statement's own exclusion.
	Reason string
}

// Statement is one direct statement of a declaration's body with the result the
// analysis reported for it, bound per execution of that statement.
type Statement struct {
	// Line is where the statement begins, zero when the tree established none.
	Line int
	// Bound is the analysis's bound for the statement.
	Bound analysis.Bound
	// Reason is the analysis's own explanation of that bound.
	Reason string
	// Missing reports that the analysis reported no result for the statement at
	// all, which differs from an unsupported one, so the coverage is incomplete.
	Missing bool
	// Excluded reports that a directive names this very statement, and is the only
	// thing that narrows a partially checked declaration. No line is compared.
	Excluded bool
}

// Finding is one declaration's outcome against the selected budget.
type Finding struct {
	// Declaration is the declaration the finding is about.
	Declaration Declaration
	// Verdict is the outcome of the comparison, and is never VerdictNone.
	Verdict Verdict
	// Fact is the bounded fact the comparison rested on.
	Fact Fact
	// Conditional reports a supported bound resting on assumptions this file
	// cannot settle, which is never a fit and keeps the finding Inconclusive.
	Conditional bool
	// Reason explains why the verdict is not the one the fact would reach.
	Reason string
}

// Assessed is one direct statement of a partially checked declaration and the
// outcome the check reached for it against the budget.
type Assessed struct {
	// Line is where the statement begins, zero when the tree established none.
	Line int
	// Bound is the analysis's bound for the statement per execution.
	Bound analysis.Bound
	// Verdict is the outcome for the statement against the budget.
	Verdict Verdict
	// Fact is the bounded fact the comparison rested on.
	Fact Fact
	// Conditional reports that the analysis reported a supported bound resting on
	// assumptions this file cannot settle.
	Conditional bool
	// Reason explains why the verdict is not the one the fact would reach.
	Reason string
	// Missing reports that the analysis reported no result for the statement.
	Missing bool
}

// Partial is one declaration the check assessed statement by statement because a
// directive excluded some of its direct statements. It covers the statements that
// were assessed and says nothing about the declaration as a whole.
type Partial struct {
	// Declaration is the declaration, retaining the inclusive bound the analysis
	// reported for it as context.
	Declaration Declaration
	// Excluded are the direct statements the directive excluded, in source order.
	Excluded []Excluded
	// Assessed holds one outcome per remaining direct statement, in source order.
	Assessed []Assessed
}

// Skipped is one declaration a directive excluded from budget evaluation entirely.
type Skipped struct {
	// Declaration is the excluded declaration, with its identity, location and bound.
	Declaration Declaration
	// Reason is the developer's stated reason.
	Reason string
	// Line is where the directive is, zero when the tree established none.
	Line int
}

// Run is what evaluating one set of declarations produced.
type Run struct {
	// Findings holds one finding per declaration evaluated whole, in the order
	// given.
	Findings []Finding
	// Skipped holds the declarations a directive excluded entirely.
	Skipped []Skipped
	// Partial holds the declarations a directive narrowed, in the same order.
	Partial []Partial
}

// Budgeted evaluates declarations independently, preserving input order
// within each result group. Whole and partial exclusions produce no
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
// and this narrows by that marker alone, so a verdict never rests on a line the
// statements merely share. A statement with no result is reported Missing rather
// than compared.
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

// FactOf validates the bound on a declaration for budget comparison.
// A conditional bound may retain its class and evidence, but only an
// established bound without assumptions can decide a verdict.
func FactOf(declaration Declaration) Fact { return factOf(declaration.Bound) }

// factOf checks consistency between the growth class, expression and sizes.
// A constant has the expression "1" and no dimensions.
func factOf(bound analysis.Bound) Fact {
	if !bound.Supported() || bound.Kind != analysis.Theta {
		return Fact{}
	}
	// Only the nested pair and the sequential sum state a second independent size,
	// so an inner size beside any other class is refused.
	if bound.Growth != analysis.GrowthNestedRanges && bound.Growth != analysis.GrowthSequentialRanges &&
		bound.InnerDimension != (analysis.Dimension{}) {
		return Fact{}
	}
	// An empty evidence list names nothing behind the bound, and a blank entry
	// names no rule. This is the whole of the evidence test.
	if !nonblankEntries(bound.Evidence) {
		return Fact{}
	}
	// Outstanding assumptions prevent a conclusive verdict.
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
		// Preserve the slice search class for reporting. Its len assumption prevents a verdict.
		if bound.ValidIntervalSearchTime() {
			return Fact{
				Growth:    GrowthLogarithmic,
				Evidence:  bound.Evidence,
				Dimension: bound.Dimension,
			}
		}
		if !logarithmicDimensionConsistent(bound.Dimension) && !bound.Dimension.SignedHalvingSize() {
			return Fact{}
		}
		if bound.Expression != "1 + log₂ "+bound.Dimension.Symbol {
			return Fact{}
		}
		return Fact{
			Growth:      GrowthLogarithmic,
			Established: established,
			Evidence:    bound.Evidence,
			Dimension:   bound.Dimension,
		}
	case analysis.GrowthTriangular:
		// Triangular traversals depend on the assumption about len.
		if !bound.ValidTriangularTime() {
			return Fact{}
		}
		return Fact{
			Growth:    GrowthPolynomial,
			Evidence:  bound.Evidence,
			Dimension: bound.Dimension,
		}
	case analysis.GrowthNestedRanges:
		// Nested ranges are compared as polynomial, where this comparator's order
		// puts them, while both dimensions and the expression stay as stated.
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
		// A sum of two complete traversals is compared as linear, and both sizes
		// still travel on the fact unchanged. The same sum also admits two byte
		// lengths, but only conditionally, so the assumptions that form rests on
		// keep it from ever being established and no budget decides on it.
		if sequentialDimensionConsistent(bound) {
			return Fact{
				Growth:         GrowthLinear,
				Established:    established,
				Evidence:       bound.Evidence,
				Dimension:      bound.Dimension,
				InnerDimension: bound.InnerDimension,
			}
		}
		return Fact{}
	default:
		return Fact{}
	}
}

// twoLengthsConsistent checks the two sizes both two-size classes state and never
// the formula. Each parameter is a real identifier, the symbols are the ones the
// shared selection picks for that pair, and each definition is the slice length of
// its own parameter. The caller checks the expression.
func twoLengthsConsistent(bound analysis.Bound) bool {
	if !twoLengthNamesConsistent(bound) {
		return false
	}
	outer, inner := bound.Dimension, bound.InnerDimension
	return sliceLengthConsistent(outer) && sliceLengthConsistent(inner)
}

// twoLengthNamesConsistent checks the name and symbol half that every two-size
// form shares: two distinct parameters, each a real non-blank Go identifier,
// carrying the first two symbols the shared selection picks for the pair. The
// caller checks each definition.
func twoLengthNamesConsistent(bound analysis.Bound) bool {
	outer, inner := bound.Dimension, bound.InnerDimension
	if !namedSize(outer.Name) || !namedSize(inner.Name) || outer.Name == inner.Name {
		return false
	}
	chosen := analysis.NestedSymbols(outer.Name, inner.Name)
	return outer.Symbol == chosen[0] && inner.Symbol == chosen[1]
}

// nestedDimensionConsistent checks both lengths, their order and the full product
// formula, so a sum stated over the same two sizes is refused here.
func nestedDimensionConsistent(bound analysis.Bound) bool {
	outer, inner := bound.Dimension, bound.InnerDimension
	if !twoLengthsConsistent(bound) {
		return false
	}
	return bound.Expression == analysis.NestedExpression(outer.Symbol, inner.Symbol)
}

// sequentialDimensionConsistent checks the pair's names and symbols once and the
// full sum formula once, so a product over the same two parameters is refused
// here. Both sizes then state either their slice length or their byte length, and
// a slice length beside a byte length fails both definitions, so the two sizes
// never mix. The byte form is admitted only under the conditional certainty and
// the stated assumptions that keep it from ever being established.
func sequentialDimensionConsistent(bound analysis.Bound) bool {
	outer, inner := bound.Dimension, bound.InnerDimension
	if !twoLengthNamesConsistent(bound) {
		return false
	}
	if bound.Expression != analysis.SequentialExpression(outer.Symbol, inner.Symbol) {
		return false
	}
	sliceOuter, sliceInner := lengthDefinition(outer), lengthDefinition(inner)
	if outer.Definition == sliceOuter && inner.Definition == sliceInner {
		return true
	}
	return bound.Certainty == analysis.CertaintyConditional && nonblankEntries(bound.Assumptions) &&
		outer.Definition == sliceOuter+byteDefinitionSuffix && inner.Definition == sliceInner+byteDefinitionSuffix
}

// sliceLengthConsistent reports the exact slice-length definition a dimension
// states for its own parameter. The caller has already verified the name, so this
// checks the definition alone and the byte form is that same definition plus its
// suffix rather than a second spelling of it.
func sliceLengthConsistent(dimension analysis.Dimension) bool {
	return dimension.Definition == lengthDefinition(dimension)
}

// lengthDefinition is the exact definition a slice length over the dimension's own
// parameter states.
func lengthDefinition(dimension analysis.Dimension) string {
	return dimension.Symbol + " = len(" + dimension.Name + ")"
}

// byteDefinitionSuffix is what a byte-length definition adds to the slice-length
// definition of the same parameter.
const byteDefinitionSuffix = " in bytes"

// SliceLengthConsistent reports the exact slice-length definition a dimension
// states over its own parameter: the "<symbol> = len(<parameter>)" form over a
// real, non-blank Go identifier. The caller checks the symbol because a nested
// pair reserves both parameter names. The internal growth trial reuses this
// predicate to pair a slice parameter with a slice length, so the two readers
// cannot drift apart.
func SliceLengthConsistent(dimension analysis.Dimension) bool {
	return namedSize(dimension.Name) && sliceLengthConsistent(dimension)
}

// Single linear bounds use a slice length, a nonnegative integer size, or the one
// byte-length form the string-range rule states.
func growingDimensionConsistent(dimension analysis.Dimension) bool {
	if ByteLengthConsistent(dimension) {
		return true
	}
	if dimension.Symbol == approvedSymbol(dimension.Name) {
		return SliceLengthConsistent(dimension)
	}
	return linearIntegerSizeConsistent(dimension)
}

// IntegerUnitConsistent reports the plain integer units a dimension may state over
// its own parameter: the nonnegative linear size and the clamped logarithmic size,
// each with the one symbol the shared selection picks for that name and a real,
// non-blank Go identifier. The internal growth trial reuses this predicate to pair
// an integer parameter with a size of its type, so the two readers cannot drift
// apart.
func IntegerUnitConsistent(dimension analysis.Dimension) bool {
	return linearIntegerSizeConsistent(dimension) || logarithmicDimensionConsistent(dimension)
}

// linearIntegerSizeConsistent is the nonnegative integer size a linear bound
// states over its own parameter.
func linearIntegerSizeConsistent(dimension analysis.Dimension) bool {
	if dimension.Symbol != integerSymbol(dimension.Name) || !namedSize(dimension.Name) {
		return false
	}
	return dimension.Definition == dimension.Symbol+" = max(0, "+dimension.Name+")"
}

// ByteLengthConsistent reports the exact byte-length definition a dimension
// states over its own parameter: the one "<symbol> = len(<parameter>) in bytes"
// form the analyzer's string rules state, with the symbol drawn from the two
// StringByteSymbols permits for that parameter name. The string counter may
// occupy the first available symbol; both permitted symbols still require an
// explicit byte-length definition. The internal growth trial reuses this
// predicate to pair a byte dimension with a string parameter, so the two
// readers cannot drift apart.
func ByteLengthConsistent(dimension analysis.Dimension) bool {
	if !namedSize(dimension.Name) {
		return false
	}
	if dimension.Definition != dimension.Symbol+" = len("+dimension.Name+") in bytes" {
		return false
	}
	first, alternate := analysis.StringByteSymbols(dimension.Name)
	return dimension.Symbol == first || dimension.Symbol == alternate
}

// namedSize reports whether a name is a real, non-blank Go identifier.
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

// approvedSymbol returns the one size symbol a length over a parameter of the
// given name may carry, which is the choice the analysis makes for its own
// dimension.
func approvedSymbol(parameterName string) string {
	if parameterName == "n" {
		return "m"
	}
	return "n"
}

// Integer logarithmic bounds clamp the input at one because the logarithm needs a positive size.
func logarithmicDimensionConsistent(dimension analysis.Dimension) bool {
	if dimension.Name == "" || dimension.Name == "_" || !token.IsIdentifier(dimension.Name) {
		return false
	}
	if dimension.Symbol != integerSymbol(dimension.Name) {
		return false
	}
	return dimension.Definition == dimension.Symbol+" = max(1, "+dimension.Name+")"
}

// nonblankEntries reports whether a list is non-empty and no entry is blank, the
// one test both the evidence list and the assumption list are held to.
func nonblankEntries(entries []string) bool {
	if len(entries) == 0 {
		return false
	}
	for _, entry := range entries {
		if strings.TrimSpace(entry) == "" {
			return false
		}
	}
	return true
}

// reason explains why one finding's verdict is not what its fact would have
// reached, and stays empty when a Within or an Over verdict follows from the fact
// itself. With a budget selected the explanation names the specific cause the
// analysis reported.
func reason(budget Budget, declaration Declaration, verdict Verdict) string {
	if verdict == VerdictWithin || verdict == VerdictOver {
		return ""
	}
	if !budget.Selected() {
		// A missing budget is stated once for the run, not per declaration.
		return ""
	}
	if declaration.Bound.Certainty == analysis.CertaintyConditional {
		// The listed assumptions are the actionable part of the cause.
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
	// OutcomeNone decides nothing, and is the zero Outcome.
	OutcomeNone Outcome = iota
	// OutcomePass holds that every evaluated declaration is within the budget,
	// with a budget selected, something evaluated, and nothing unresolved.
	OutcomePass
	// OutcomeNeedsImprovement holds that at least one declaration is proven to
	// exceed the budget.
	OutcomeNeedsImprovement
	// OutcomeInconclusive holds that the run evaluated nothing, could not compare
	// every declaration, or could not evaluate every file completely.
	OutcomeInconclusive
)

// String names the outcome for the whole run.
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
	// Findings holds one finding per evaluated declaration, in the order given.
	Findings []Finding
	// Counts holds the per-verdict counts of those findings and their causes.
	Counts Counts
	// Gaps counts the files that could not be evaluated at all.
	Gaps int
	// TypeGaps counts the files that were analyzed completely but whose own code
	// the type checker reported a problem in. The file is not certified, so the
	// run cannot pass.
	TypeGaps int
	// Skipped holds the declarations a directive excluded from evaluation.
	Skipped []Skipped
	// Partial holds the declarations a directive narrowed to remaining statements.
	Partial []Partial
	// Statements summarizes direct statements in Partial.
	Statements StatementCounts
}

// Counts groups whole declarations by verdict and separately by certainty.
// Skipped and partially assessed declarations are counted elsewhere.
type Counts struct {
	// Evaluated is how many declarations were compared whole.
	Evaluated int
	// Within is how many were proven within the budget.
	Within int
	// Over is how many were proven to exceed the budget.
	Over int
	// Inconclusive is how many could not be compared.
	Inconclusive int
	// Assessed is the sum of Established and Conditional.
	Assessed int
	// Established is how many carried an established bound with real evidence.
	Established int
	// Conditional is how many carried a bound resting on assumptions, a subset of
	// Assessed and of Inconclusive, and never a pass.
	Conditional int
	// Unknown is how many carried no supported bound at all.
	Unknown int
}

// StatementCounts summarizes the direct statements of partially checked
// declarations. Total includes missing results and excludes skipped statements.
type StatementCounts struct {
	// Total is how many direct statements were assessed at all.
	Total int
	// Within is how many were proven within the budget.
	Within int
	// Over is how many were proven to exceed the budget.
	Over int
	// Inconclusive is how many could not be compared.
	Inconclusive int
	// Missing is how many had no analysis result at all.
	Missing int
	// Excluded is how many direct statements a directive excluded.
	Excluded int
}

// Aggregate combines declaration and statement verdicts. A proven overage
// takes precedence, even when some work could not be checked. gaps counts
// unevaluated files and typeGaps counts evaluated files with type errors.
// Either prevents a pass. A partial declaration contributes only the
// statements that remain after exclusions.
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
		// Certainty and the verdict are separate. Without a budget even an established bound is inconclusive.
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
