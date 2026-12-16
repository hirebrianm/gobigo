// Package analysis classifies time and logical space for one discovered Go file.
// Analyze relies on the supplied syntax and single-file type evidence. It never
// loads dependencies, executes analyzed code or retains state between calls.
//
// # What "time" means
//
// Result.Time is an inclusive time bound. Its scope depends on
// the kind of target:
//
//   - For a statement or expression, the bound is the inclusive cost of that
//     statement or expression and everything it encloses, per one execution of
//     it. A statement executed k times therefore costs k times its reported
//     bound; the bound itself never counts repetitions.
//   - For a function or method declaration, and for a function literal, the
//     bound is the inclusive cost of one invocation: the cost of the body's
//     statements executed once, plus the cost of every call the body makes. It
//     does not include the cost of declaring the function, and it never includes
//     a nested closure's body unless that body is actually invoked.
//
// Result.Time describes individual executions. Two shapes carry other
// measures beside an unknown single time. The first-match scan has
// separate best and worst cases. The binary carry loop has an amortized
// time over a specified sequence. Neither assumes an input distribution.
//
// # Loop trip counts and linear time
//
// A recognized range loop carries an exact body count in Result.Trips and, when
// the rules can also bound it, an inclusive time of Θ(1 + n) in Result.Time:
// exactly n body entries per entry into that loop, where n is the length the
// ranged slice held at range entry, and zero for a nil or empty slice. The count
// is a frequency and the bound is a cost, and the bound is never inferred from
// the count alone: it additionally requires an established, unconditional,
// evidenced Θ(1) bound for every statement of the body, each counted once per
// execution and never double counted with the range control that enters it.
//
// The size both facts are stated in is the symbol n, carried on the count's
// Dimension and on the bound's. n yields when the ranged parameter is itself
// named n, so a declaration over a parameter n is stated in m: one letter never
// names two different quantities at once.
//
// A single range must directly belong to a non-generic function or method,
// traverse its own slice parameter of fixed-width scalars, and use fresh or
// omitted iteration variables. The body must pass the completion checks.
// Generic receivers, failed type checks and nested statements are excluded
// from this rule. The separate nested rule below handles an inner range.
//
// A pointer receiver is not a way past that last refusal. It is unwrapped to the
// type it points at, and that type's own type parameters are what decides it, so
// `func (b *Box[T])` states no count exactly as `func (b Box[T])` does while
// `func (p *Plain)` states one.
//
// # Cumulative work of a body statement
//
// A direct statement of the body of one such proved loop also carries Result.Cumulative:
// the work it performs in total over one entry into that loop. It is that statement's
// own Θ(1) per execution taken over the exactly known number of executions one entry
// performs, so it is Θ(n) in the same size and symbol the loop's count and bound are
// stated in, and it is zero where the size is zero — a nil or empty slice executes the
// statement not at all.
//
// It is a second quantity about the same statement and never a replacement for its
// Time, which stays the per-execution bound. Nothing is summed twice: the statement's
// bound is unchanged, the loop's Θ(1 + n) still includes its setup and its range
// control and is not recomposed from these records, and the declaration's bound is
// composed as usual. A Cumulative is deliberately not a Bound, so it can never be read
// as an inclusive time or compared with a per-invocation budget. It says nothing about
// how many times the enclosing declaration reaches the loop.
//
// Nothing else carries one: not a statement outside a proved body, not an expression
// the rules place in no proved loop, not a declaration or a closure, and not a loop
// the rules did not prove.
//
// A loop keeps its count even when its time cannot be proved, and a loop whose
// time is proved keeps its count too. A loop that the rules proved linear lifts
// its bound to the enclosing named declaration only under one narrow composition:
// exactly one direct proven loop in the body, every other direct statement a
// straight-line fixed-width scalar operation with an established unconditional
// Θ(1) bound and real evidence, at most one ordinary return and only as the
// body's last statement, and no statement outside the loop reading or writing
// the slice the loop ranges over — so nothing can skip the loop, end the
// invocation early, or change the length it counted. A second loop, an opaque
// call, a conditional, an index, a division, a variable shift, a mixed or
// unknown shape, or a declaration the checker reported a problem in all keep the
// declaration unknown even where the loop itself has a per-entry result. No rule
// anywhere sums a growing bound into a constant: a supported child that grows
// makes its parent unknown rather than Θ(1), in every context.
//
// # Exact counts of a halving loop
//
// A recognized integer-halving loop — `for n > 1 { n = n / 2 }` or its `n /= 2`
// spelling, with no init or post clause — carries Result.Halving: exactly
// ⌊log₂ N⌋ body executions and exactly ⌊log₂ N⌋ + 1 condition evaluations per entry
// into it, where n is the value the integer parameter held when that loop was entered
// and N = max(1, n) is that value clamped from below at one. N is therefore not
// literally the entry value for a nonpositive entry. The clamp is a definition and not
// a computation: nothing here calls a floating-point logarithm, evaluates the loop, or
// assumes the parameter still holds the value it had at invocation. A parameter at
// zero, one, or below therefore enters the body zero times and evaluates its guard
// once.
//
// The counts belong to the loop statement alone, over that declaration's own
// fixed-width integer parameter matched by the checker's object identity on every
// reference, in a non-generic function declaration or method whose body holds the
// loop as a direct statement. Everything else keeps the ordinary unknown. No time
// claim follows from a count on its own: the loop's inclusive time is proved
// separately, from the loop's own guard and halving step where each carries an
// established unconditional constant bound, and the enclosing declaration is lifted
// only in the narrow shape the lift rules state. Where that proof does not hold, the
// loop's time and the enclosing declaration's bound stay unknown beside the counts,
// and a budget comparison reads the bound and never these counts.
//
// Where that time is proved, the loop's two operations also carry Result.Cumulative,
// each over one entry into the loop and in the same size the counts are stated in.
// A record states two different facts, and neither stands for the other. Count is
// the exact number of times the operation runs, ⌊log₂ N⌋ for the halving assignment
// and ⌊log₂ N⌋ + 1 for the guard whose last evaluation fails and ends the loop, while
// Expression is the growth those runs add up to, Θ(log₂ N) and Θ(1 + log₂ N)
// respectively. The size is clamped at one, so a parameter value at or below one at
// loop entry gives the assignment zero runs and no work at all, and gives the guard
// the one comparison it always performs. Neither child carries the loop's setup,
// both stay Θ(1) per execution, and neither is summed back into the loop or the
// declaration. These records belong to the guard's own condition expression and to the
// body's own assignment, and to nothing else: not the loop itself, not a statement
// inside either, not a declaration, and not a sibling statement. A loop the declaration
// lift refuses keeps both records exactly as a proved one does.
//
// # One direct halving recursion
//
// A declaration of the exact shape
//
//	func Depth(n int) int {
//		if n <= 1 {
//			return 0
//		}
//		return 1 + Depth(n/2)
//	}
//
// has an established time of Θ(1 + log₂ N) per invocation, where
// N = max(1, n). The function and parameter may be renamed. The checker
// must resolve the self call and both references to the parameter.
// Each step halves a positive integer and adds constant work. The proof
// applies to this declaration alone. Calls to it retain unknown cost.
//
// The same declaration carries Result.Space with an additional bound of
// Θ(1 + log₂ N), an output bound of Θ(1) and a stack bound of
// Θ(1 + log₂ N), all established and unconditional, and no total and no
// cumulative allocation. Each invocation retains one constant-size
// logical frame, and only a non-base frame waits on a child and adds one
// after that child returns, the base case having no child, so the maximum
// number of frames outstanding at once is exactly 1 + ⌊log₂ N⌋ including
// the base case, and an input at or below one gives that single frame. Those frames are part of the
// additional space and are counted there once, so the stack bound and the
// additional bound are one storage fact stated twice. The stack bound is
// a model of logical frames and says nothing about physical stack bytes,
// allocation, or what a compiler or the runtime does with them. Nothing
// here is read from the logarithmic time bound, which describes a
// different quantity.
//
// # Inclusive time of nested slice ranges
//
// Result.NestedRanges records the independent lengths n and m at outer entry.
// The inner body runs n·m times. When each direct statement in it has a proved,
// unconditional constant cost, each inner traversal costs Θ(1 + m). The outer
// range therefore costs Θ(1 + n·(m + 1)), including setup for empty slices.
//
// The same proof gives the inner range its own result: Θ(1 + m) per outer iteration,
// with a body count of exactly m scoped to that one iteration. The size is stated in
// the pair's own symbol and measured at outer entry, so it survives a declaration the
// lift refuses and disappears where the inclusive time is unproved.
//
// A declaration may inherit the pair's bound under the same straight-line rules as
// a single range.
//
// # Indexed sums
//
// A function that sums one []int by index takes Θ(1 + n) per call,
// conditional on len being the built-in. The loop has the same cost
// per entry. A nil or empty slice still incurs the initial comparison.
// The rule checks the entire function, from the zeroed accumulator
// through the single addition total += xs[i] to the final return.
// It supplies no separate count or storage estimate.
//
// # Indexed products
//
// For the canonical product of two independent []int parameters, the loops
// and enclosing declaration have conditional bounds. A sibling declaration
// may shadow len. Under the built-in, each loop tests its guard once more
// than it enters its body. An empty outer slice never starts the inner loop.
//
// # Dependent triangular loop counts
//
// The declaration
//
//	func CountEqualPairs(values []int) int {
//		n := len(values)
//		count := 0
//		for i := 0; i < n; i++ {
//			for j := i + 1; j < n; j++ {
//				if values[i] == values[j] {
//					count++
//				}
//			}
//		}
//		return count
//	}
//
// carries Result.Triangular only on the outer loop. The inner
// length is what the outer index leaves of the same slice, so the counts
// separate a per-entry figure over the outer index from a summed figure over
// the size alone. There are n outer iterations and n + 1 outer guard
// evaluations, the inner loop entered n times, and for each i below n,
// n - i - 1 inner iterations and n - i inner guard evaluations. Summed over
// the pair the inner iterations and the guarded comparisons both total
// n·(n - 1)/2 and the inner guard evaluations total n·(n + 1)/2. An empty
// input makes no comparison and a single element makes exactly one inner
// guard evaluation.
//
// The guarded increment is the one figure the values decide, so it is carried
// as the two endpoints of a range from zero to n·(n - 1)/2 and never as a
// number, and no distribution over the values is claimed. The terminating
// guard is the one that evaluates at n and fails, so the largest index either
// body reads is below n. Every formula is in the mathematical integers and
// none is evaluated in a Go int, so nothing is claimed about the overflow of
// the returned counter.
//
// The whole declaration is verified before any count is granted, and every
// reference is matched by the checker's own object identity, so the counts are
// stated in the source's own names however it spells them. The record is
// conditional on len resolving to the predeclared built-in, which a sibling
// file could shadow.
//
// # Inclusive time of the dependent pair
//
// Under the same assumption about len, the outer loop and the function
// each cost Θ(1 + n²). Both bounds require a separate proof of the work
// per operation. If that proof fails, only the counts remain.
//
// Setup, outer guards and posts, inner initializers and failed inner
// guards together cost Θ(1 + n). Each pair adds a successful inner guard,
// one comparison, at most one increment and one inner post. All take
// constant time. There is no variable-size copy. The leading one includes
// the initial guard even when the slice is empty.
//
// The loop indices increase to n. Both i + 1 and each post value are at
// most n, so the indices cannot overflow. Counter overflow affects only
// the returned value. The inner loop has no separate time proof.
//
// Result.TriangularDerivation shows how the comparison count and fixed
// work per pair lead to the inclusive time of the outer loop. It requires
// both proofs and uses the size and index names from the source.
//
// # Advice for counting equal pairs
//
// A verified pairwise scan can carry Result.Optimization on its
// declaration. The advice describes a one-pass frequency map, its
// storage and the assumptions behind its expected time. Only explain
// and educational annotations show it. It changes neither the time
// nor the budget verdict of the original scan.
//
// # Two conditional cases of a first-match scan
//
// The declaration
//
//	func FirstIndex(values []int, target int) int {
//	    for i := 0; i < len(values); i++ {
//	        if values[i] == target { return i }
//	    }
//	    return -1
//	}
//
// carries Result.Search on the declaration alone. A match at the front
// takes one comparison. A first match at the end and a miss each take n.
// Only a miss reaches the final return. For an empty slice both cases
// require one guard and zero comparisons.
//
// The tight bounds Θ(1) and Θ(1 + n) assume built-in len. Result.Time
// remains unknown, so neither case can determine a budget verdict.
// The rule checks each reference by object identity and requires the
// exact control flow shown above.
//
// # Amortized time for binary carries
//
//	func CountCarries(n int) int {
//	    total := 0
//	    for i := 0; i < n; i++ {
//	        for x := i; x%2 == 1; x /= 2 {
//	            total++
//	        }
//	    }
//	    return total
//	}
//
// One operation is a complete execution of the inner loop. For n > 0,
// the outer index runs from 0 through n-1. The inner loop runs once for
// each trailing one of i. For k >= 1, exactly floor(n/2^k) values have
// at least k trailing ones. The sum is less than n. Setup and a final
// failed guard per operation give Θ(n) total work and Θ(1) amortized
// time. For n <= 0 there is no average.
//
// The proof checks the whole shape by object identity and verifies
// fixed-width costs. Only the inner loop carries Result.Amortized.
// Neither it nor the function gains a single-execution time bound.
//
// # Direct calls to scalar leaves
//
// A scalar leaf is a non-generic free function with one named, nonblank
// fixed-width scalar parameter and one unnamed scalar result. Its only
// statement returns a supported scalar expression. The rule excludes
// calls, external reads, indexing, dereferencing, division, remainder
// and shifts. The declaration must type-check in this file.
//
// A direct call costs Θ(1) when the checker resolves it to a leaf and
// argument evaluation has established constant cost. A wrapper can have
// a constant body, but calls to the wrapper itself remain unknown.
//
// # Fixed-count loops
//
// A direct loop such as for i := 0; i < 12; i++ { total += i } costs
// Θ(1) per entry in a non-generic function or method. Integer ranges
// such as for i := range 12 { total += i } and for range 5 { x++ }
// qualify under the same body restrictions. The limit must be an
// integer literal representable as an int. The body may read a fresh
// index but cannot write it. Each statement must complete in established
// constant time using supported local scalar operations.
// This rule supplies no iteration count or space measure.
//
// # One flat integer switch
//
// A non-generic integer parameter or value receiver can select a string
// literal in Θ(1) per call. The switch must be the entire body, with
// constant cases, a default and a literal return in every clause. The
// source fixes the maximum number of cases. Only the declaration gets
// this time bound. Individual statement results remain unchanged.
//
// # One scalar guard return
//
// A non-generic, non-variadic function can return a scalar in Θ(1) on
// both paths through a single if. Its condition and both returns must
// have constant cost. The second return may follow the if or appear in
// an else block. The declaration retains all three sets of assumptions.
//
// # Constant string returns
//
// A non-generic function with no parameters or receiver can return
// a compile-time string in Θ(1) time. It must contain only the return
// and have one unnamed string result. The expression must contain no
// calls or conversions, including apparent built-ins that a sibling
// file could shadow. This proof applies only to the declaration.
//
// # Logical storage
//
// Result.Space distinguishes working storage from output per invocation.
// Supported scalar functions and the slice sum use a fixed logical frame,
// fixed-width locals and a single scalar result. The slice sum also reports
// total space Θ(1 + n), counting the n existing input elements once. Iterating
// through them needs only one element at a time. Spare capacity is excluded.
//
// The slice allocation and copying pattern reports Θ(1) additional space and
// Θ(n) output space per invocation, and Θ(n) cumulative allocation for the one
// backing store make allocates, which copy writes into without allocating
// again. Output and cumulative allocation are two measures of that same store:
// output says the result the caller receives holds n elements, and cumulative
// allocation says n elements were allocated to hold them. Every measure is
// conditional on the built-ins and on the allocation succeeding, and the proof
// states no total space.
//
// The temporary buffer proof covers a range over a slice of length n.
// Each iteration copies m elements from the second slice into a fresh buffer.
// Only the integer result of copy survives the iteration. Peak working space
// is Θ(1 + min(1, n)·m), including a constant frame even for zero iterations.
// Output space is Θ(1) and cumulative allocation is Θ(n·m). All three assume
// built-in make, len and copy and successful allocation. The proof concerns
// logical reachability and makes no prediction about garbage collection.
//
// The frequency map pattern reports conditional storage as well. The map holds
// one fixed-size logical entry per distinct key, entries accumulate through the
// traversal with no deletion, and duplicates update an existing entry, so peak
// additional space is Θ(1 + d) and output space is Θ(1), where d is the number
// of distinct values in the input and stays between zero and the input length.
// The symbol is k when the parameter is itself named d. Every measure is
// conditional on make resolving to the built-in and on the allocation
// succeeding. The logical-entry model needs no uniform hashing assumption, and
// the proof states no time claim.
//
// Space proofs use the signature and body independently of Time. An absent
// measure is unknown. Only the recursion proof states Stack, and a record
// carrying one is validated as a single whole record, so a stack measure
// grafted onto another proof and a recursion record missing its stack both
// state nothing. These estimates do not predict runtime memory usage.
//
// # Cost model
//
// The model is the Go runtime's own arithmetic and memory-access cost for the
// operations recognized here, with these documented assumptions:
//
//   - A fixed-width scalar operation — arithmetic on integer, float, complex,
//     or rune types, a comparison of two such values, a scalar variable read or
//     write, a scalar literal — takes a constant number of machine steps
//     regardless of the value's magnitude. This is an abstract fixed-width model:
//     arbitrary-precision arithmetic, a constant folded by the compiler, and the
//     body of a library call are all outside what the model describes, and it
//     says nothing about any of them.
//   - Built-in len and cap each read a fixed-width field of the slice
//     descriptor in Θ(1) time. Evaluating the operand must also be bounded.
//   - Indexing a slice or array with a scalar index is Θ(1): bounds checking and
//     address arithmetic are both constant, and neither depends on the
//     container's length.
//   - Short-circuit && and || cost Θ(1) when both operands have constant
//     cost per evaluation. Even if the left operand decides the result,
//     the proof requires both bounds and retains their assumptions.
//   - Assigning a fixed-width scalar copies a fixed number of bytes, so it is
//     Θ(1). Copying an aggregate is a different question the model does not
//     answer, so such a copy is reported unknown rather than bounded.
//
// The model says nothing about allocation, garbage collection, caching, or
// scheduling, and this package makes no claim about any of them. It also does not
// reach every operation whose cost it could describe: a conversion, for instance,
// is reported unknown because the rules classify none yet, not because the model
// has costed one.
//
// # Single-file evidence
//
// Evidence comes from go/types run over the one file's own syntax tree, against
// a file set built from that tree's existing token positions
// (syntax.File.TokenFileSet). No other file is read and no import is resolved, so
// the checker sees the file as an isolated package.
//
// That isolation is a limitation, and it is reported rather than hidden:
//
//   - No importer is installed. Report.Limitations lists the imports
//     without reading any dependency from disk, a cache or the network.
//     Two direct wrappers can carry conditional bounds under a model for
//     math/bits.OnesCount64 and math/bits.Reverse64. All other work that
//     depends on an unloaded import remains unknown.
//   - A predeclared identifier such as len or cap can be shadowed by any declaration in
//     the same package, including in a file this analysis never sees. The
//     checker resolves a name against the file it is given, which settles
//     shadowing inside this file but never shadowing in a sibling one, so every
//     claim that rests on a built-in meaning what it usually means is conditional
//     and lists that assumption.
//   - Nothing here establishes a package-wide property. No result claims that
//     the rest of a package behaves the way this file's results describe.
//
// # Ill-typed files
//
// Report.IllTyped reports that the type checker found a problem in the file's own
// code, and Report.TypeErrors names those problems with their physical positions,
// each as this analyzer's statement of what the problem means rather than as the
// checker's prose. A diagnostic the checker reports because an import could not
// be loaded is not one of them: that is the unresolved-import limitation, and a
// valid file that merely imports something is never called ill typed for missing
// context.
//
// The flag is not a claim about the whole file, and it does not mean the file is
// wrong in the author's terms. What it licenses is the containment rule: a result
// whose node lies in a subtree the checker reported a problem for is never
// confident, because that subtree has no established cost. Sibling subtrees keep
// their results.
//
// # Determinism
//
// Results come back in discovery order, one per target, with no dependence on
// map iteration order. Repeated calls on the same file produce the same report,
// and Analyze is safe to call concurrently on distinct files.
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
	// InnerDimension describes the inner slice for GrowthNestedRanges.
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
	// Search holds the two conditional time cases of one recognized first-match
	// scan. It belongs to the declaration alone, never to a statement or an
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
	// symbol times, a halving loop's assignment its body count, its guard its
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
// The loop guards on a value above one and halves it in its one body statement, so
// the number of body entries and the number of guard evaluations are both determined
// by the value the integer parameter held when the loop was entered. They are two
// counts and not one: the guard is evaluated once before every body entry and once
// more when it fails, so the two differ by exactly one.
//
// A Halving is not a Bound and never becomes one. It says nothing about the cost of
// a body entry, so no logarithmic time claim follows from it on its own: the loop's
// time is proved separately from the loop's own guard and halving step, and the
// enclosing declaration is lifted only in the narrow shape the lift rules state.
// Where that proof does not hold, the loop's time and the enclosing declaration's
// bound stay unknown beside it.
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

// SearchCases gives tight best and worst times for a first-match scan.
// Both depend on the same input length and built-in len assumption.
type SearchCases struct {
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
	// Name is the parameter name in the analyzed source the size is derived from,
	// which is what lets a reader find the size in the code. For a range count it
	// is the parameter whose length the size is; for a halving fact it is the
	// integer parameter whose value at loop entry the size is defined over.
	Name string
	// Symbol is the size symbol the count and the bound are stated in, which is
	// carried rather than re-derived so that every place either is rendered refers
	// to the same letter. Each rule picks it so that no letter names two
	// quantities at once: the range rule uses "n" unless the parameter is itself
	// named n, and the halving rule uses "N" unless the parameter is itself named
	// N, each yielding to "m" and "M" respectively when it is.
	Symbol string
	// Definition states the size in the specification's notation. Its left-hand
	// side is Symbol. A range count writes it as "n = len(values)", where the
	// length is the one the slice held when the loop was entered; a halving fact
	// writes it over the parameter's own value rather than a length, clamped from
	// below at one, as in "N = max(1, n)". Neither is a call the source makes.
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
	// Limitations states what this analysis could not establish about the file
	// as a whole: the single-file evidence assumption that bounds every result,
	// every import this analysis did not load, and whether the checker reported
	// problems in the file's own code. It is never empty, because the single-file
	// assumption always applies.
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
