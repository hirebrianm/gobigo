// Package analysis classifies time and logical space from discovered Go syntax.
//
// [Analyze] checks one file. [AnalyzeWithUsage] also collects type dependencies
// during the same pass. [AnalyzePackage] checks files from one package together
// using the shared file set from [syntax.DiscoverTogether]. Callers select the
// files. Analysis does no file I/O, loads no imports and executes no source.
//
// Each [Report] holds a [Result] per target in discovery order. Results refer to
// the original nodes and physical source positions. Calls retain no shared state.
// [Analyze] can run concurrently on distinct files. For the supported patterns
// and examples, see docs/analysis.md.
//
// # Time and repetition
//
// [Result.Time] includes the work performed by the target. For a statement or
// expression the scope is one execution. For a function, method or closure it
// is one invocation. Defining a closure does not invoke its body.
//
// For example, a complete traversal of n slice elements with a fixed amount of
// work per element takes Θ(1 + n). The fixed work remains when n is zero.
// A constant-time increment executed on each iteration takes Θ(1) per execution
// and Θ(n) across that traversal. [Result.Cumulative] records the latter
// separately. It is never a per-invocation budget input.
//
// A frequency alone cannot prove a time bound. [Result.Trips], [Result.Halving],
// [Result.NestedRanges], [Result.Indexed] and [Result.Triangular] describe
// counts for specific loop shapes. [Result.Search] separates best and worst
// cases without assuming an input distribution. [Result.Amortized] describes
// cost per operation over a specified sequence.
//
// # Logical storage
//
// [Result.Space] describes one invocation. Additional storage excludes inputs
// and the result. Output measures the result. Total includes existing input
// elements once and excludes spare slice capacity. Stack counts outstanding
// logical frames at peak and is already included in additional storage.
// CumulativeAllocation counts newly allocated elements across the invocation.
//
// For a frequency map that retains one fixed-size entry for each of d distinct
// keys, peak additional space grows as Θ(1 + d). Repeated keys can increase
// work without growing the map. Storage and time are proved independently.
// An absent measure is unknown. The model does not predict physical memory,
// garbage collection, caching or scheduling.
//
// # Cost model
//
// Fixed-width scalar arithmetic, comparisons and assignments cost Θ(1).
// The model excludes arbitrary-precision arithmetic and compiler optimizations.
// Reading a slice length or capacity and indexing a slice or array each take
// constant time after evaluating the operands. A supported scalar conversion
// also adds constant work to its operand. Aggregate copies need separate
// evidence. Short-circuit operations require bounds for both operands and
// retain both sets of assumptions even when the first decides the result.
//
// # Evidence and limits
//
// A supported bound is established or conditional. [Bound.Assumptions] names
// unresolved conditions such as successful allocation or the absence of a
// declaration shadowing len, cap or make. Without enough evidence the cost
// stays unknown. A supported child can still have an unknown parent.
//
// [Report.Limitations] describes the type context and unloaded imports.
// Recognized wrappers for math/bits.OnesCount64 and math/bits.Reverse64 can
// carry conditional bounds. Other import-dependent work stays unknown.
//
// [Report.IllTyped] and [Report.TypeErrors] concern problems reported in the
// file's own code. Missing import context alone does not set the flag. A type
// error limits the affected subtree while independent siblings retain their
// results. This check cannot determine whether the full package builds.
package analysis

import (
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// Kind is the asymptotic relation a Bound asserts.
//
// The zero value is Unknown, so a Bound nobody filled in asserts nothing rather
// than implying a successful classification.
type Kind int

const (
	// Unknown asserts no relation. It is the zero Kind, so an unfilled Bound is
	// an explicit "no result" and never a default that reads as success.
	Unknown Kind = iota
	// Theta is a tight bound: the target's cost is bounded above and below by
	// constant multiples of Expression.
	Theta
	// BigO is an upper bound alone: the target's cost is bounded above by a constant
	// multiple of Expression and possibly below by less. It is the relation a figure
	// whose count the data decides adds up to, where claiming a tight bound would
	// claim a fact the file cannot establish.
	//
	// Only a Cumulative ever carries it. A Bound stays Θ or unknown, so an upper
	// bound can never be read as a time classification, composed into an inclusive
	// time, or compared in a budget verdict.
	BigO
)

// String renders the kind as its asymptotic notation, so a message can name a
// bound. Unknown renders as "unknown", keeping an absent bound visibly absent.
func (k Kind) String() string {
	switch k {
	case Theta:
		return "Θ"
	case BigO:
		return "O"
	default:
		return "unknown"
	}
}

// Certainty is how much evidence supports a Bound.
//
// The zero value is CertaintyUnknown, matching Bound.Kind's zero value, so a
// Bound that was never filled in is unknown in both respects and the pair cannot
// accidentally read as an established result.
type Certainty int

const (
	// CertaintyUnknown means the analysis lacks sufficient evidence.
	CertaintyUnknown Certainty = iota
	// CertaintyEstablished means the implemented rules support the bound under
	// the documented cost model, with every precondition it depends on settled
	// by the analyzed file itself.
	CertaintyEstablished
	// CertaintyConditional means the bound follows from rules that are sound
	// provided the assumptions the result lists hold. A result carrying this
	// certainty always lists what it is conditional on.
	CertaintyConditional
)

// String renders the certainty as the specification's vocabulary word.
func (c Certainty) String() string {
	switch c {
	case CertaintyEstablished:
		return "established"
	case CertaintyConditional:
		return "conditional"
	default:
		return "unknown"
	}
}

// Bound is one asymptotic classification.
//
// The zero Bound asserts nothing: Kind is Unknown, Growth is GrowthNone, and
// Expression is empty. A supported bound carries Kind Theta, one of the growth
// classes this package implements, the matching Expression, and a certainty of
// CertaintyEstablished or CertaintyConditional.
//
// The containing field identifies the quantity. Only Result.Time feeds time budgets.
type Bound struct {
	// Kind is the asymptotic relation asserted. Unknown asserts nothing.
	Kind Kind
	// Expression is the bounded function of the input sizes, in the
	// specification's notation: "1" for a bound that grows with no input size,
	// "1 + n" or "1 + log₂ N" for one that grows in the input size its Dimension
	// names, and empty when Kind is Unknown. It is what a reader reads and never
	// what a consumer decides on: Growth carries the class and Dimension carries
	// the size, and Expression is cross-checked against them only to refuse a
	// bound whose own halves disagree.
	Expression string
	// Growth is the kind of growth the bound asserts in an input size. It is the
	// typed class a consumer decides on, and its zero value asserts nothing, so a
	// bound carrying no growth class carries no fact.
	Growth Growth
	// Dimension is the input size a growing bound is stated in: the parameter its
	// size is, the symbol the bound is written in, and the definition tying the
	// two together. It is zero for a bound that grows with no input size, and a
	// bound asserting a growing class without one carries no fact, because a size
	// named nowhere is a size no reader can find.
	Dimension Dimension
	// InnerDimension describes the second slice for GrowthNestedRanges and
	// GrowthSequentialRanges, both in the order their constructs run.
	// It is zero for every other growth class.
	InnerDimension Dimension
	// Certainty is how much evidence supports the bound.
	Certainty Certainty
	// Evidence names the rules that produced the bound, one clause per rule
	// that contributed. It is empty only when the bound asserts nothing.
	Evidence []string
	// Assumptions lists the preconditions the bound depends on that the analyzed
	// file could not settle. It is non-empty exactly when Certainty is
	// CertaintyConditional.
	Assumptions []string
}

// Supported reports whether the bound asserts a relation. A bound whose
// Certainty is CertaintyUnknown is not supported even when its other fields are
// filled in, so a caller cannot mistake an unfilled or unsupported Bound for a
// result.
func (b Bound) Supported() bool {
	return b.Kind != Unknown && b.Expression != "" && b.Certainty != CertaintyUnknown
}

// TargetKind is the kind of construct a Result classifies.
type TargetKind int

const (
	// TargetUnknown is not a valid kind. Every reported target has one of the
	// others, so a zero TargetKind identifies a Result this package did not
	// produce.
	TargetUnknown TargetKind = iota
	// TargetFunction is a named function or method declaration, bound per
	// invocation. A declaration with no body is a target and is unknown.
	TargetFunction
	// TargetClosure is a function literal, bound per invocation of the literal.
	// Its body is never counted as executed code of the function or statement
	// that encloses it.
	TargetClosure
	// TargetStatement is an executable statement, bound per execution.
	TargetStatement
	// TargetExpression is an expression carrying its own result — a call or a
	// binary operation — so a supported part stays visible inside an
	// unsupported whole.
	TargetExpression
)

// String renders the target kind, so a message can name a result.
func (k TargetKind) String() string {
	switch k {
	case TargetFunction:
		return "function"
	case TargetClosure:
		return "closure"
	case TargetStatement:
		return "statement"
	case TargetExpression:
		return "expression"
	default:
		return "unknown"
	}
}

// Result is the classification of one operation in one analyzed file.
//
// The zero Result describes nothing: Target is nil and Time asserts no relation.
type Result struct {
	// Target is the discovered construct this result classifies. It is the
	// exact *syntax.Node from the analyzed file's discovery result — never a copy
	// and never a reparse — so a caller can compare it by identity against the
	// nodes the discovery result holds.
	Target *syntax.Node
	// Kind says what the target is: a declaration, a closure, a statement, or an
	// expression. It is never TargetUnknown.
	Kind TargetKind
	// Name is the declared name of a function or method target, and empty for
	// every other target.
	Name string
	// Time is the inclusive time bound, with the scope documented on this
	// package: per execution of a statement or expression, or per invocation of
	// a declaration or function literal.
	Time Bound
	// Reason explains the result in one sentence — why the bound holds, or
	// exactly which construct is unsupported and why. It is never empty, so no
	// result can be read without its justification.
	Reason string
	// Trips is the exact number of times a recognized range statement's body is
	// entered per entry into it, or nil for every target the rules do not count.
	// It is a frequency and not a cost: no bound is multiplied by it, and no bound
	// in this package is derived from it.
	Trips *Trips
	// Cumulative is the work this statement performs in total over one entry into
	// the loop that holds it, or nil for every statement the rules do not place
	// inside a loop whose exact count they established. It is a second quantity
	// about the same statement and never a replacement for Time, which stays the
	// statement's own per execution bound: nothing here is summed into the
	// enclosing loop's or declaration's bound, and nothing in a Cumulative is a
	// budget input.
	Cumulative *Cumulative
	// Halving is the exact number of body executions and of condition
	// evaluations one recognized halving loop performs per entry into it, or nil
	// for every statement the rules do not recognize as one. It belongs to the
	// loop statement alone and is nil everywhere else.
	Halving *Halving
	// NestedRanges holds the exact counts on the outer statement.
	// Time separately records the inclusive cost when the body work is proved.
	NestedRanges *NestedRanges
	// Indexed holds conditional counts on the outer loop of an indexed product.
	Indexed *IndexedPair
	// Triangular holds conditional dependent counts on the outer loop of a pair
	// whose inner length is what the outer index leaves of the same slice.
	Triangular *Triangular
	// Search holds the conditional best and worst times of a linear or binary
	// search. It belongs to the declaration alone, never to a statement or an
	// expression inside it, and Result.Time stays unknown beside it. Consumers
	// read it through Result.Cases, which refuses a record that is absent,
	// unsound, or contradicted by a supported bound.
	Search *SearchCases
	// Amortized holds one justified amortized time bound over one named sequence of
	// operations. It belongs to the inner loop statement of the carry-counting shape
	// alone, and Result.Time stays the per-execution bound beside it, unknown.
	// Consumers read it through Result.AmortizedMeasure, which refuses a record
	// that is absent, malformed, off a target kind it cannot describe, or
	// contradicted by a supported bound.
	Amortized *Amortized
	// Optimization describes an alternative for the pairwise scan.
	// Consumers use OptimizationAdvice to verify its scope.
	Optimization *Optimization
	// Space holds per-invocation logical storage. Nil means unknown.
	Space *Space
}

// IndexedPair records frequencies separately from the proof of inclusive time.
// Counts assume len denotes the built-in, which a sibling file could shadow.
type IndexedPair struct {
	// Scope covers one entry into the outer loop. Both lengths are measured there.
	Scope string
	Outer Dimension
	Inner Dimension
	// InnerLine is the physical start line of the inner loop.
	InnerLine        int
	OuterIterations  string
	OuterEvaluations string
	// InnerIterations and InnerEvaluations are per outer iteration.
	InnerIterations  string
	InnerEvaluations string
	// BodyExecutions counts the product accumulation across all inner traversals.
	BodyExecutions string
	Certainty      Certainty
	Assumptions    []string
	Evidence       []string
}

// CumulativeLoop is the kind of enclosing loop one Cumulative is counted over.
//
// The bodies the rules count exactly are a proved range loop, the inner body of a proved
// pair of nested slice ranges, and a proved integer-halving loop. The kind is a typed
// distinction and not a name or a rendered bound, so every consumer reads what the count
// is over without comparing text, and a further loop the rules ever came to count would
// need its own constant rather than a new reading of an existing sentence.
type CumulativeLoop int

const (
	// CumulativeRange is a range loop the rules proved linear, whose body count is
	// the length the ranged slice held at range entry.
	CumulativeRange CumulativeLoop = iota
	// CumulativeHalving is an integer-halving loop whose inclusive time the rules
	// proved logarithmic, whose body and guard counts the same proof established.
	CumulativeHalving
	// CumulativeNested is a direct statement of the inner body of a proved pair of
	// nested slice ranges, counted over one entry into the outer range.
	CumulativeNested
	// CumulativeConditional is the one conditional block that is the whole body of a
	// proved range loop. Its count is not the number of times the block ran but the
	// number of times it was evaluated, which the loop's own proved body count fixes,
	// so the record is told apart from an ordinary range body statement rather than
	// inferred from its figure.
	CumulativeConditional
)

// String names the kind of loop the work is counted over, so a message can name it
// without restating its count.
func (k CumulativeLoop) String() string {
	switch k {
	case CumulativeRange:
		return "range"
	case CumulativeHalving:
		return "halving"
	case CumulativeNested:
		return "outer range"
	case CumulativeConditional:
		return "conditional block"
	default:
		return "unknown"
	}
}

// Cumulative records work over one entry into a proved loop. For a nested
// pair the scope is the outer range. The total excludes loop setup and never
// adds to the inclusive bound or participates in a per-invocation budget.
//
// A nil Cumulative on a Result states no cumulative work, which is the case for
// every operation the rules place in no proved loop body.
type Cumulative struct {
	// Loop is the physical line the enclosing loop statement starts at, which is
	// how a report names the loop this work is counted over. It is the loop's own
	// position, read from the syntax tree, and no source is rescanned to find it.
	Loop int
	// Over is the kind of loop that holds the statement, which is what decides the
	// scope, the size, and the moment the size was taken.
	Over CumulativeLoop
	// Scope states what the cumulative work is measured over: always one entry
	// into the enclosing loop.
	Scope string
	// Dimension is the input size the work is stated in, and it is the very record
	// the enclosing loop's count and bound carry, so one letter names one size
	// everywhere it is rendered.
	Dimension Dimension
	// InnerDimension is the second size a nested pair's work is stated in. It is
	// the zero Dimension for every other kind, which states its work in the one
	// size Dimension carries, so a consumer that reads it fails closed to a single
	// size rather than defaulting to a second one.
	InnerDimension Dimension
	// Kind is the asymptotic relation the cumulative work asserts. It is Theta
	// wherever the count is exact, and BigO for the one record whose count the data
	// decides, which states an upper bound and never a tight one.
	Kind Kind
	// Expression is the asymptotic growth the cumulative work adds up to, stated in
	// the input size, with no setup term of the loop's own. It is not the count:
	// the two are different facts and a record carries both.
	Expression string
	// Count is the number of times the operation runs over one entry into that loop.
	// It is a proved frequency and not a growth, so it is either one figure or the
	// span a data-dependent count covers. A range body statement runs the dimension's
	// symbol times, each halving body statement its body count, its guard its
	// evaluation count, and a conditional block's increment its span from zero to
	// that symbol.
	Count string
	// Certainty is how much evidence supports the record. It is never conditional:
	// a rule that leaves a precondition unsettled states nothing.
	Certainty Certainty
	// Evidence names the facts that establish the record, one clause per fact.
	Evidence []string
}

// NestedInnerScope scopes the inner body count to one outer iteration.
const NestedInnerScope = "per outer iteration"

// Trips is one established body count of one range statement.
//
// A count is a statement about how many times one loop's body is entered per entry
// into that loop, or per one outer iteration for the inner range of a proved pair.
// Scope says which. It is not a bound: it carries no asymptotic kind, and it is no
// claim about the cost of the loop, of the function around it, or of the work its
// body performs.
type Trips struct {
	// Scope states what the count is measured against: the single entry into the
	// loop this result belongs to, or, for the inner range of a proved pair, one
	// outer iteration. Either way the scope is what keeps a count from reading as a
	// total, and NestedInnerScope is the one value a consumer compares against.
	Scope string
	// Dimension is the input size the count is stated in terms of.
	Dimension Dimension
	// Certainty is how much evidence supports the count. It is never conditional:
	// a rule that leaves a precondition unsettled states no count at all.
	Certainty Certainty
	// Evidence names the facts that establish the count, one clause per fact.
	Evidence []string
}

// Halving is the pair of exact counts one recognized integer-halving loop performs
// per entry into it.
//
// The entry value determines both counts. The guard runs once per body
// entry and once more when it fails. An optional step counter changes
// neither count. Establishing the time bound also requires the cost of
// each operation.
//
// A nil Halving on a Result states no counts, which is the case for every statement
// the rules do not recognize as a halving loop.
type Halving struct {
	// Scope states what both counts are measured against: always one entry into
	// the loop this result belongs to.
	Scope string
	// Dimension is the input size both counts are stated in: the value the
	// integer parameter held at loop entry, clamped from below at one.
	Dimension Dimension
	// Body is the exact number of body executions per entry into the loop, written
	// as a formula over the dimension's symbol.
	Body string
	// Guards is the exact number of condition evaluations per entry into the
	// loop, written as a formula over the same symbol. It is one more than Body,
	// for the evaluation that fails and ends the loop.
	Guards string
	// Certainty is how much evidence supports the counts. It is never conditional:
	// a rule that leaves a precondition unsettled states no counts at all.
	Certainty Certainty
	// Evidence names the facts that establish the counts, one clause per fact.
	Evidence []string
}

// NestedRanges describes one entry into a proved pair of slice ranges.
// Only the outer statement carries this record. The inner body's total count
// is the product of the two lengths, so it needs no separate field.
type NestedRanges struct {
	// Scope states what the counts are measured against: always one entry into the
	// outer loop this result belongs to.
	Scope string
	// Outer is the input size the outer loop's own count is stated in, which is the
	// length the outer slice held at entry into the outer loop.
	Outer Dimension
	// Inner is the input size the inner loop's per-entry count is stated in, which
	// is the length the inner slice held at the same entry.
	Inner Dimension
	// InnerLine is the physical line the inner range statement starts at, which is
	// how a report names the inner loop of the pair. It is the statement's own
	// position, read from the syntax tree, and no source is rescanned to find it.
	InnerLine int
	// Certainty is how much evidence supports the counts. It is never conditional:
	// a rule that leaves a precondition unsettled states no counts at all.
	Certainty Certainty
	// Evidence names the facts that establish the counts, one clause per fact.
	Evidence []string
}

// Triangular is the set of exact loop counts one recognized pair of dependent indexed
// loops states.
//
// The pair runs the outer index over the whole input and the inner index over what is
// left of it, so the inner count depends on the outer one and neither is an independent
// length. The counts therefore separate a per-entry figure, which names the outer index,
// from the two figures summed over the whole pair, which name only the size. The
// guarded increment is the one figure the values decide, so it is carried as the two
// endpoints of a range and never as a number.
//
// The counts assume that len is the predeclared built-in. The proof of
// inclusive time is separate and may fail even when the counts are known.
//
// A nil Triangular on a Result states no counts, which is the case for every statement
// the rules do not recognize as the outer loop of this pair.
type Triangular struct {
	// Scope states what every count is measured against, which is one entry into the
	// outer loop this result belongs to.
	Scope string
	// Size is the input size every count is stated in, read once from the length of
	// the declaration's slice parameter into the local both loops guard on.
	Size Dimension
	// Outer and Inner are the names the source gives the outer and the inner index,
	// so a per-entry formula names the very identifier the loops use.
	Outer string
	Inner string
	// InnerLine is the physical line the inner loop statement starts at, which is
	// how a report tells the two loops of the pair apart. It is the statement's own
	// position, read from the syntax tree, and no source is rescanned to find it.
	InnerLine int
	// OuterIterations and OuterEvaluations count the outer loop's body entries and
	// its guard evaluations over the whole pair.
	OuterIterations  string
	OuterEvaluations string
	// InnerEntries counts how often the inner loop is entered over the whole pair.
	InnerEntries string
	// InnerIterations and InnerEvaluations are the two per-entry figures, each
	// written over the size and the outer index name.
	InnerIterations  string
	InnerEvaluations string
	// PairIterations and PairEvaluations are the two figures summed over the whole
	// pair. The first counts the inner body entries and the guarded comparisons both,
	// and the second counts the inner guard evaluations.
	PairIterations  string
	PairEvaluations string
	// IncrementLower and IncrementUpper are the two endpoints of the range the
	// guarded increment covers. It depends on which values are equal, so no exact
	// figure and no distribution over the values is claimed.
	IncrementLower string
	IncrementUpper string
	// Certainty is how much evidence supports the counts. It is conditional, because
	// the size comes from a built-in this analysis cannot settle for the whole
	// package.
	Certainty Certainty
	// Assumptions lists the preconditions the counts depend on that the analyzed
	// file could not settle.
	Assumptions []string
	// Evidence names the facts that establish the counts, one clause per fact.
	Evidence []string
}

// SearchStrategy identifies which recognized search shape a SearchCases record was
// proved for. The two shapes state different worst bounds over the same size, so the
// gate reads the strategy to decide which growth class and expression a record may
// state, and a record pairing one shape's strategy with the other's bound is refused.
type SearchStrategy int

const (
	// SearchScan is the first-match linear scan, whose worst case is one comparison
	// per element. It is the zero value, the shape the record first stated cases for.
	SearchScan SearchStrategy = iota
	// SearchBisect is the bounded iterative binary search, whose worst case is the
	// longest halving path.
	SearchBisect
)

// SearchCases gives tight best and worst times for one recognized search shape.
// Both depend on the same input length and built-in len assumption.
type SearchCases struct {
	// Strategy identifies which recognized search shape the pair was proved for,
	// and which growth class and expression the worst case must state.
	Strategy SearchStrategy
	// Scope states what both bounds are measured against, which is one invocation
	// of the declaration they belong to.
	Scope string
	// Size is the one input size both cases are stated in, the length the slice
	// parameter held when the declaration was entered.
	Size Dimension
	// Best and Worst are the two cases, each a tight bound over the same size.
	Best  SearchCase
	Worst SearchCase
	// Certainty is how much evidence supports the pair. It is conditional, because
	// the size comes from a built-in this analysis cannot settle for the whole
	// package.
	Certainty Certainty
	// Assumptions lists the one precondition both cases share, which is the only
	// precondition either depends on.
	Assumptions []string
}

// SearchCase describes one extreme over all inputs of a given size.
type SearchCase struct {
	// Case names the case in the analysis's own vocabulary, "best" or "worst", so
	// a consumer reads which case it holds without comparing rendered text.
	Case string
	// Kind is the asymptotic relation the case asserts. It is Theta for both,
	// because each is a tight bound of the case it names.
	Kind Kind
	// Growth is the growth class the case asserts, which is what decides the size
	// its expression is written in.
	Growth Growth
	// Expression is the bounded function of the input size, written in the symbol
	// the pair's Dimension carries.
	Expression string
	// Evidence names the facts that establish the case, one clause per fact.
	Evidence []string
	// Reason states briefly what the case covers and what it costs.
	Reason string
}

// Dimension is one input size: the parameter it is derived from, the symbol it is
// stated in, and the definition tying the two together.
//
// A count and a growing bound are both stated in a size, and both carry this record
// so every place either is rendered names the same quantity. The zero Dimension
// names no size, which is what a bound that grows with no input size carries.
type Dimension struct {
	// Name is the parameter the input size is derived from.
	Name string
	// Symbol refers to this size in expressions. A single slice normally
	// uses n and an integer uses N. A collision with the parameter name
	// changes these to m and M respectively. For rune counts the symbol
	// also avoids the counter name, using the first free one of n, m and k.
	Symbol string
	// Definition ties Symbol to Name, for example "n = len(values)".
	// String range counters use "n = len(s) in bytes". Integer loops use
	// "N = max(0, n)" and halving uses "N = max(1, n)".
	// These definitions are mathematical notation.
	Definition string
}

// Supported reports whether the result carries a supported bound.
func (r Result) Supported() bool { return r.Time.Supported() }

// Report is the outcome of analyzing one file.
type Report struct {
	// Path is the absolute physical path of the analyzed file, carried from the
	// discovery result.
	Path string
	// Results holds one entry per classified target, in discovery order.
	Results []Result
	// Limitations lists the scope of the type evidence, unloaded imports
	// and any gaps the checker reported in this file.
	Limitations []string
	// IllTyped reports that the type checker found a problem in the file's own
	// code. A file whose only problem is an import this analysis does not load is
	// not ill typed: that is an unresolved-import limitation. Operations in an
	// affected subtree are not classified, so a file can carry supported results
	// and still be ill typed.
	IllTyped bool
	// TypeErrors names the problems the checker reported in the file's own code,
	// in source order, each with the physical position it was reported at where
	// one is known. They are this analyzer's own statements of consequence, never
	// the raw type checker's prose, and a diagnostic about an import that was not
	// loaded is not among them.
	TypeErrors []string
	// ModeledOperation signals a conditional bound for an imported call.
	ModeledOperation bool
}
