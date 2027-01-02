// Package analysis classifies time and logical space from discovered Go syntax.
//
// [Analyze] checks one file. [AnalyzeWithUsage] also collects type dependencies
// during the same pass. [AnalyzePackage] checks files from one package together
// using the shared file set from [syntax.DiscoverTogether]. Callers select the
// files. [AnalyzeDirectory] takes the active non-test set one directory loader
// selected, verifies the caller still holds exactly that set, and settles what
// the completeness establishes for predeclared built-in shadowing: nil, len,
// cap, min, max and the fixed-width scalar type names a conversion writes.
// Analysis does no file I/O, loads no imports and executes no source.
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
// Once the operands are available, slice length and capacity reads,
// supported indexing and scalar conversions each take constant time.
// Reading a string's byte length and converting an existing string
// also take constant time under the descriptor model. A map length read
// assumes that the implementation maintains a count accessible in constant
// time. Aggregate copies need separate evidence. Short-circuit operations
// require bounds for both operands and retain both sets of assumptions
// even when the first decides the result.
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
// carry conditional bounds, as can one integer label switch whose fallback
// formats the tag through fmt.Sprintf of one fixed format literal and one
// converted integer. Other import-dependent work stays unknown.
//
// [Report.IllTyped] and [Report.TypeErrors] concern problems reported in the
// file's own code. Missing import context alone does not set the flag. A type
// error limits the affected subtree while independent siblings retain their
// results. This check cannot determine whether the full package builds.
package analysis

import (
	"go/ast"

	"github.com/hirebrianm/gobigo/internal/syntax"
)

// Kind states the asymptotic relation of a bound.
type Kind int

const (
	// Unknown is the zero value. It makes no cost claim.
	Unknown Kind = iota
	// Theta is a tight bound, where the cost is bounded above and below by constant
	// multiples of Expression.
	Theta
	// BigO gives an upper bound. A conditional increment can run anywhere
	// from zero to n times. Its cumulative work is O(n), even though each
	// execution takes Θ(1). The upper bound never decides a time budget.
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

// Certainty records how strongly the analysis supports a bound.
type Certainty int

const (
	// CertaintyUnknown means the analysis lacks sufficient evidence.
	CertaintyUnknown Certainty = iota
	// CertaintyEstablished means the checked inputs settle all preconditions
	// under the documented cost model.
	CertaintyEstablished
	// CertaintyConditional means the bound follows from sound rules provided the
	// assumptions the result lists hold, and such a result always lists them.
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

// Bound is one asymptotic classification. The zero Bound asserts nothing, with Kind
// Unknown, Growth GrowthNone and an empty Expression. A supported bound carries Kind
// Theta, a growth class this package implements, the matching Expression, and a
// certainty of CertaintyEstablished or CertaintyConditional. The containing field
// identifies the quantity, and only Result.Time feeds time budgets.
type Bound struct {
	// Kind is the asymptotic relation asserted. Unknown asserts nothing.
	Kind Kind
	// Expression is the bounded function of the input sizes in the specification's
	// notation, "1" for a bound that grows with no input size, "1 + n" or "1 + log₂ N"
	// for one that grows in the size its Dimension names, and empty when Kind is Unknown.
	Expression string
	// Growth identifies the cost class independently of the displayed expression.
	Growth Growth
	// Dimension identifies the input size of a growing bound. A constant has none.
	Dimension Dimension
	// InnerDimension is the second size of a nested product or a sequential
	// sum. It is zero for every other growth class.
	InnerDimension Dimension
	// Certainty is how much evidence supports the bound.
	Certainty Certainty
	// Evidence names the rules that produced the bound, one clause per rule that
	// contributed. It is empty only when the bound asserts nothing.
	Evidence []string
	// Assumptions lists the preconditions the bound depends on that the analyzed file
	// could not settle. It is non-empty exactly when Certainty is CertaintyConditional.
	Assumptions []string
}

// Supported reports whether the bound asserts a relation. A bound whose Certainty is
// CertaintyUnknown is not supported even when its other fields are filled in.
func (b Bound) Supported() bool {
	return b.Kind != Unknown && b.Expression != "" && b.Certainty != CertaintyUnknown
}

// TargetKind is the kind of construct a Result classifies.
type TargetKind int

const (
	// TargetUnknown is not a valid kind. Every reported target has one of the others,
	// so a zero TargetKind identifies a Result this package did not produce.
	TargetUnknown TargetKind = iota
	// TargetFunction is a named function or method declaration, bound per invocation.
	// A declaration with no body is a target and is unknown.
	TargetFunction
	// TargetClosure is a function literal, bound per invocation of the literal. Its
	// body is never counted as executed code of the function or statement enclosing it.
	TargetClosure
	// TargetStatement is an executable statement, bound per execution.
	TargetStatement
	// TargetExpression is an expression carrying its own result, such as a call or a
	// binary operation, so a supported part stays visible inside an unsupported whole.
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

// Result is the classification of one operation in one analyzed file. The zero Result
// describes nothing, with a nil Target and a Time that asserts no relation.
type Result struct {
	// Target is the discovered construct this result classifies, the exact *syntax.Node
	// from the analyzed file's discovery result, never a copy and never a reparse.
	Target *syntax.Node
	// Kind says what the target is, a declaration, a closure, a statement or an
	// expression. It is never TargetUnknown.
	Kind TargetKind
	// Name is the declared name of a function or method target, empty for other targets.
	Name string
	// Time is the inclusive time bound, whose scope is per execution of a statement or
	// expression and per invocation of a declaration or function literal.
	Time Bound
	// Reason explains the result in one sentence, why the bound holds or exactly which
	// construct is unsupported and why. It is never empty.
	Reason string
	// Trips is the exact number of times a recognized range statement's body is entered
	// per entry into it, or nil for every target the rules do not count.
	Trips *Trips
	// Cumulative records work across one loop entry, including guard evaluations
	// where supported. It is separate from the cost of executing the target once.
	Cumulative *Cumulative
	// Halving is the exact body executions and condition evaluations one recognized
	// halving loop performs per entry into it, or nil for every other statement.
	Halving *Halving
	// NestedRanges holds the exact counts on the outer statement.
	// Time separately records the inclusive cost when the body work is proved.
	NestedRanges *NestedRanges
	// Indexed holds conditional counts on the outer loop of an indexed product.
	Indexed *IndexedPair
	// Triangular holds the counts for an equal-pair scan. Sorting passes
	// share the growth class but carry no equality counts or map advice.
	Triangular *Triangular
	// Search holds the best and worst times of a recognized search. It belongs to the
	// declaration alone and Result.Time stays unknown beside it.
	// Result.Cases reads it and refuses a record that is absent, unsound, or contradicted
	// by a supported bound.
	Search *SearchCases
	// Amortized holds one justified amortized time bound over one named sequence of
	// operations, and it belongs to the inner loop statement of the carry-counting shape
	// alone, with Result.Time unknown beside it. Result.AmortizedMeasure reads it and
	// refuses a record that is absent, malformed, off a target kind, or contradicted.
	Amortized *Amortized
	// Optimization describes an alternative for the pairwise scan.
	// Consumers use OptimizationAdvice to verify its scope.
	Optimization *Optimization
	// Space holds per-invocation logical storage. Nil means unknown.
	Space *Space
	// firstMatch carries the conditional statement counts of one proved first-match
	// indexed scan for its statement nodes. It is unexported and filled only
	// by the analyzer, so a Result assembled elsewhere holds none. FirstMatchWork
	// reads it and refuses anything it cannot revalidate.
	firstMatch *FirstMatchWork
}

// IndexedPair records frequencies separately from the proof of inclusive time.
// Counts assume len denotes the built-in, which a sibling file could shadow.
type IndexedPair struct {
	// Scope covers one entry into the outer loop. Both lengths are measured there.
	Scope string
	// Outer and Inner are the two slice lengths at outer loop entry.
	Outer Dimension
	Inner Dimension
	// InnerLine is the physical start line of the inner loop.
	InnerLine int
	// OuterIterations and OuterEvaluations count body entries and guard tests.
	OuterIterations  string
	OuterEvaluations string
	// InnerIterations and InnerEvaluations are per outer iteration.
	InnerIterations  string
	InnerEvaluations string
	// BodyExecutions counts the product accumulation across all inner traversals.
	BodyExecutions string
	// Certainty, Assumptions and Evidence qualify the entire set of counts.
	Certainty   Certainty
	Assumptions []string
	Evidence    []string
}

// CumulativeLoop identifies the loop or conditional context used to count repetitions.
type CumulativeLoop int

const (
	// CumulativeRange is a range loop the rules proved linear, whose body count is
	// the length the ranged slice held at range entry.
	CumulativeRange CumulativeLoop = iota
	// CumulativeHalving is an integer-halving loop whose inclusive time the rules proved
	// logarithmic, and whose body and guard counts that proof established.
	CumulativeHalving
	// CumulativeNested is a direct statement of the inner body of a proved pair of
	// nested slice ranges, counted over one entry into the outer range.
	CumulativeNested
	// CumulativeConditional counts tests of the condition. The increment
	// inside it may run fewer times.
	CumulativeConditional
	// CumulativeInteger is the one direct statement of a proved integer traversal's
	// loop body, and the condition expression of such a traversal written as a for
	// statement, each counted over one entry into that loop.
	CumulativeInteger
)

// String names the kind of loop the work is counted over, without restating its count.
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
	case CumulativeInteger:
		return "integer traversal"
	default:
		return "unknown"
	}
}

// Cumulative measures work over one entry into a loop or an outer range.
// The enclosing bound already includes this work. Time budgets never add it again.
type Cumulative struct {
	// Loop is the physical line the enclosing loop statement starts at, which is how a
	// report names the loop this work is counted over. It is read from the syntax tree.
	Loop int
	// Over is the kind of loop that holds the statement, which decides the scope, the
	// size and the moment the size was taken.
	Over CumulativeLoop
	// Scope states what the work is measured over, one entry into the enclosing loop.
	Scope string
	// Dimension is the input size the work is stated in, and it is the very record the
	// enclosing loop's count and bound carry, so one letter names one size everywhere.
	Dimension Dimension
	// InnerDimension is the second size a nested pair's work is stated in, and the zero
	// Dimension for every other kind, so a consumer fails closed to the one size carried.
	InnerDimension Dimension
	// Kind is the relation the cumulative work asserts. It is Theta wherever the count
	// is exact, and BigO for the record whose count the data decides.
	Kind Kind
	// Expression is the growth the cumulative work adds up to in the input size, with no
	// setup term of the loop's own. It is not the count, and a record carries both.
	Expression string
	// Count is the number of executions or evaluations. A data-dependent
	// increment reports a range such as "0 to n".
	Count string
	// Certainty is how much evidence supports the record, and it is never conditional.
	Certainty Certainty
	// Evidence names the facts that establish the record, one clause per fact.
	Evidence []string
}

// NestedInnerScope scopes the inner body count to one outer iteration.
const NestedInnerScope = "per outer iteration"

// Trips is one established body count of one range statement, which says how many times
// that body is entered per entry into the loop or, for the inner range of a proved pair,
// per one outer iteration. Scope says which. It is not a bound and claims no cost.
type Trips struct {
	// Scope states what the count is measured against, either the single entry into the
	// loop this result belongs to or one outer iteration. It is what keeps a count from
	// reading as a total, and NestedInnerScope is the value a consumer compares against.
	Scope string
	// Dimension is the input size the count is stated in terms of.
	Dimension Dimension
	// Certainty is how much evidence supports the count, and it is never conditional.
	Certainty Certainty
	// Evidence names the facts that establish the count, one clause per fact.
	Evidence []string
}

// Halving is the pair of exact counts one recognized integer-halving loop performs per
// entry into it. The entry value determines both, the guard runs once per body entry and
// once more when it fails, and an optional step counter changes neither. The time bound
// also needs the cost of each operation. A nil Halving states no counts.
type Halving struct {
	// Scope states what both counts are measured against, one entry into the loop.
	Scope string
	// Dimension is the input size both counts are stated in: the value the
	// integer parameter held at loop entry, clamped from below at one.
	Dimension Dimension
	// Body is the exact number of body executions per entry into the loop, written
	// as a formula over the dimension's symbol.
	Body string
	// Guards is the exact number of condition evaluations per entry into the loop,
	// written as a formula over the same symbol. It is one more than Body, for the
	// evaluation that fails.
	Guards string
	// Certainty is how much evidence supports the counts, and it is never conditional.
	Certainty Certainty
	// Evidence names the facts that establish the counts, one clause per fact.
	Evidence []string
}

// NestedRanges describes one entry into a proved pair of slice ranges, and only the
// outer statement carries it. The inner body's total count is the product of the lengths.
type NestedRanges struct {
	// Scope states what the counts are measured against, one entry into the outer loop.
	Scope string
	// Outer is the size the outer loop's own count is stated in, the length the outer
	// slice held at entry into the outer loop.
	Outer Dimension
	// Inner is the size the inner loop's per-entry count is stated in, the length the
	// inner slice held at the same entry.
	Inner Dimension
	// InnerLine is the physical line the inner range statement starts at, which is how a
	// report names the inner loop of the pair. It is read from the syntax tree.
	InnerLine int
	// Certainty is how much evidence supports the counts, and it is never conditional.
	Certainty Certainty
	// Evidence names the facts that establish the counts, one clause per fact.
	Evidence []string
}

// Triangular is the set of exact loop counts one recognized pair of dependent indexed
// loops states. The pair runs the outer index over the whole input and the inner index
// over what is left of it, so the inner count depends on the outer one and neither is an
// independent length. The counts therefore separate a per-entry figure, which names the
// outer index, from the figures summed over the whole pair, which name only the size.
// The guarded increment is the one figure the values decide, so it is carried as the two
// endpoints of a range and never as a number.
//
// The counts assume that len is the predeclared built-in, and the proof of inclusive
// time is separate and may fail even when the counts are known. A nil Triangular states
// no counts outside the outer loop of this pair.
type Triangular struct {
	// Scope states what every count is measured against, one entry into the outer loop.
	Scope string
	// Size is the input size every count is stated in, read once from the length of
	// the declaration's slice parameter into the local both loops guard on.
	Size Dimension
	// Outer and Inner are the names the source gives the outer and the inner index,
	// so a per-entry formula names the very identifier the loops use.
	Outer string
	Inner string
	// InnerLine is the physical line the inner loop statement starts at, which is how a
	// report tells the two loops of the pair apart. It is read from the syntax tree.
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
	// PairIterations and PairEvaluations are the two figures summed over the whole pair.
	// The first counts the inner body entries and the guarded comparisons both, and the
	// second counts the inner guard evaluations.
	PairIterations  string
	PairEvaluations string
	// IncrementLower and IncrementUpper are the endpoints of the range the guarded
	// increment covers. It depends on which values are equal, so no exact figure and no
	// distribution over the values is claimed.
	IncrementLower string
	IncrementUpper string
	// Certainty is how much evidence supports the counts, and it is conditional because
	// the size comes from a built-in this analysis cannot settle for the whole package.
	Certainty Certainty
	// Assumptions lists the preconditions the counts depend on that the file could not settle.
	Assumptions []string
	// Evidence names the facts that establish the counts, one clause per fact.
	Evidence []string
}

// SearchStrategy determines worst-case growth and the required assumptions.
type SearchStrategy int

const (
	// SearchScan is the first-match linear scan, whose worst case is one comparison per
	// element. It is the zero value.
	SearchScan SearchStrategy = iota
	// SearchBisect is the bounded iterative binary search, whose worst case is the
	// longest halving path.
	SearchBisect
	// SearchRange compares each range value with a fixed operand until the first
	// match. The operand is a key parameter of the scan or a string literal.
	SearchRange
	// SearchRuneRange compares each rune from a string range with the key until the
	// first match. The index gives the byte offset of that rune.
	SearchRuneRange
	// SearchPalindrome compares bytes from both ends of a string toward the center,
	// stopping at the first mismatch.
	SearchPalindrome
	// SearchByteScan compares each byte of a []byte or a string with the key until
	// the first match. The index gives the byte offset of that position.
	SearchByteScan
	// SearchByteRange compares each byte of a []byte range with the key until the
	// first match. The index gives the byte offset of that position.
	SearchByteRange
	// SearchByteSetRange ranges over a []byte and skips every byte one membership
	// guard names, returning the index of the first byte the guard does not name.
	// The guard is built from literals over the element alone, so its two reachable
	// byte sets are what make the front hit and the exhaustion the two cases. The
	// scan reads no key parameter and claims no comparison count.
	SearchByteSetRange
	// SearchTrim shrinks a string or a byte slice by one matching byte at one
	// fixed end until the guard fails, then returns the shared descriptor.
	SearchTrim
	// SearchGuardedScan is one complete scan behind a guard over an independent
	// flag: the skipping path is a constant and the scanning path traverses the
	// whole slice, so the two paths are the two cases. That scan is either one
	// range in the declaration's own body or one call to a helper the rules
	// proved over one traversal or a pair of them, and the evidence says which.
	SearchGuardedScan
	// SearchByteSetReverse indexes one plain []byte downward from the built-in len
	// minus one and skips every byte one membership guard names, handing back the
	// index of the rightmost byte the guard does not name. The guard is built from
	// literals over the freshly read byte alone, so its two reachable byte sets are
	// what make the last position hit and the exhaustion the two cases. The scan
	// reads no key parameter, claims no comparison count and reads the built-in len
	// in its own header, so both cases are conditional.
	SearchByteSetReverse
)

// SearchCases gives tight best and worst times for one input size.
type SearchCases struct {
	// Strategy identifies which recognized search shape the pair was proved for,
	// and which growth class and expression the worst case must state.
	Strategy SearchStrategy
	// Scope states what both bounds are measured against, which is one invocation
	// of the declaration they belong to.
	Scope string
	// Size counts slice elements or string bytes at entry.
	Size Dimension
	// Best and Worst are the two cases, each a tight bound over the same size.
	Best  SearchCase
	Worst SearchCase
	// Every range strategy and a guarded scan state established cases. The others
	// depend on len.
	Certainty Certainty
	// Assumptions lists the preconditions both cases share. It is empty exactly when
	// Certainty is CertaintyEstablished.
	Assumptions []string
	// LengthRead states that the worst path reads the predeclared len over the
	// searched input, which is the only reason a byte set range is conditional
	// while its own range reads the descriptor directly. No other strategy sets
	// it, so the gate reads it to keep the one len precondition and the pair's
	// certainty tied to the read that motivates them.
	LengthRead bool
	// NilReturn states that a trimming loop is followed by a constant check of the
	// built-in len of the same parameter against zero, which returns the predeclared
	// nil on an empty remainder. Only a trim over a plain []byte sets it, so the gate
	// reads it to tie the second precondition, the unshadowed predeclared nil, to
	// exactly that read and to refuse it on every other strategy.
	NilReturn bool
}

// SearchCase describes one extreme over all inputs of a given size.
type SearchCase struct {
	// Case names the case in the analysis's own vocabulary, "best" or "worst", so a
	// consumer reads which case it holds without comparing rendered text.
	Case string
	// Kind is the asymptotic relation the case asserts, and it is Theta for both.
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

// FirstMatchWork states the conditional statement counts of one proved first-match
// indexed scan: the loop, its single guard test, the match return, and for the skip
// form the bare continue between them. Every count is measured over one entry into
// the scan's loop, which for this shape is one invocation of the declaration. The
// counts qualify the two cases the declaration's Search record states; they state no
// cost, add no work to any bound and are never read by a budget. Only the statement
// nodes of the proved scan carry them, and only for the canonical shape: the int pair
// or a byte pair handing back its index over a loop body that is exactly the one if, or
// the skip form's if-over-continue with the match return following it.
type FirstMatchWork struct {
	// Size counts the elements of the searched slice or the bytes of the searched
	// input at entry, the very record the declaration's pair carries, so one letter
	// names one size everywhere.
	Size Dimension
	// Assumptions lists the preconditions the counts depend on, restated from the
	// linked pair on every read: the built-in len, which a sibling file could
	// shadow.
	Assumptions []string
	// Certainty is how much evidence supports the counts, and it is conditional for
	// the same reason the pair is.
	Certainty Certainty
	// Iterations counts the loop body entries per entry into the loop, which the
	// data decides: zero for an empty slice and one to the size otherwise. Only the
	// loop's record states it.
	Iterations string
	// Evaluations counts condition evaluations per entry into the loop. The loop's
	// record states its guard, which also runs once when it fails, and the guard
	// test's record states the comparisons themselves. Only those two records state
	// it.
	Evaluations string
	// Executions counts a statement's executions per entry into the loop, which the
	// data decides. The match return's record states its executions, zero or one,
	// and for the skip form the bare continue's record states its own, zero to the
	// size. Only those records state it.
	Executions string
	// CumulativeTime bounds the statement's work over one entry into the loop in the
	// pair's size symbol: O(1) for the match return, which runs at most once, and the
	// pair's linear bound for the guard test and, in the skip form, the continue. It
	// is an upper bound for presentation and never a budget input.
	CumulativeTime string
	// cases links the pair the counts were derived from, so a read refuses a record
	// whose proof was retargeted or corrupted, and the package scoping of the
	// pair's assumption wording reaches the counts with it.
	cases *SearchCases
	// statement is the statement this record counts, the very node the proof
	// recorded. A read checks the result's target against it, so the counts never
	// render from a copy or a reparse of the source.
	statement ast.Node
	// shape is the proved shape the counts describe: the scan's loop, its single
	// guard, the match return, the operator the guard compares with and — for the
	// skip form only — the bare continue. It is comparable, so a read re-extracts
	// the shape from the live tree and compares it field by field to revalidate the
	// counts, and a typed-nil continue never enters the comparison.
	shape firstMatchShape
}

// Dimension is one input size, the parameter it is derived from, the symbol it is stated
// in and the definition tying the two together. A count and a growing bound both carry
// this record, so every place either is rendered names the same quantity. The zero
// Dimension names no size, which is what a bound that grows with no input size carries.
type Dimension struct {
	// Name is the parameter the input size is derived from.
	Name string
	// Symbol refers to this size in expressions. A single slice normally uses n and an
	// integer uses N, and a collision with the parameter name changes these to m and M.
	// A rune count also avoids the counter name, using the first free one of n, m and k.
	Symbol string
	// Definition ties Symbol to Name, for example "n = len(values)". A string range
	// counter uses "n = len(s) in bytes". An integer traversal loop and a recursion
	// decreasing by one use "N = max(0, n)", while a halving loop, a digit loop and a
	// halving recursion use "N = max(1, n)". A recursion that stops at zero uses
	// "N = 1 + abs(n)", the magnitude of the halved parameter at entry plus one. These
	// are mathematical notation.
	Definition string
}

// Supported reports whether the result carries a supported bound.
func (r Result) Supported() bool { return r.Time.Supported() }

// Report is the outcome of analyzing one file.
type Report struct {
	// Path is the absolute physical path of the analyzed file, from discovery.
	Path string
	// Results holds one entry per classified target, in discovery order.
	Results []Result
	// Limitations lists the scope of the type evidence, unloaded imports and any gaps
	// the checker reported in this file.
	Limitations []string
	// IllTyped signals a type error in the file's own code. An unloaded
	// import alone does not set it. Unaffected targets can still carry bounds.
	IllTyped bool
	// TypeErrors lists diagnostics in source order with physical positions
	// where available. Unloaded imports appear in Limitations instead.
	TypeErrors []string
	// ModeledOperation signals that an operation of an unloaded import contributed
	// to a conditional bound, which is what narrows this report's statement about
	// import-dependent work.
	ModeledOperation bool
}
