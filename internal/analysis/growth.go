package analysis

// Growth is the kind of growth a Bound asserts in an input size.
//
// It is the typed half of a bound, and it is the half a consumer decides on. Kind
// says what relation is asserted and Expression is how that bound is written for a
// reader, but a rendered expression is a display string: it can be fabricated, it
// can be contradictory, and reading a growth class out of it would be reading
// prose. Growth is a closed typed value, so a consumer that has to decide something
// — a budget comparison, an annotation field — reads this and never the expression,
// and cross-checks the expression only to refuse a bound whose two halves disagree.
//
// The zero value is GrowthNone, so a Bound nobody filled in asserts no growth class
// and a consumer reading it fails closed rather than defaulting to a class. A bound
// that grows must also carry the size it grows in on its Dimension, so a growth
// class and a dimension are always stated together or not at all.
type Growth int

const (
	// GrowthNone asserts no growth class. It is the zero Growth, so an unfilled
	// or unrecognized value states nothing comparable rather than reading as a
	// constant.
	GrowthNone Growth = iota
	// GrowthConstant is a bound that grows with no input size: Θ(1). The setup of
	// a target and the constant work it performs are what it covers, and nothing
	// in it scales with an input.
	GrowthConstant
	// GrowthLinear is a bound that grows with one input size: Θ(1 + symbol), where
	// the symbol is the one the bound carries on its Dimension. The bound keeps the
	// setup visible by adding it to the size instead of simplifying to Θ(symbol),
	// which also covers an empty slice or a nonpositive integer limit.
	GrowthLinear
	// GrowthLogarithmic is a bound that grows with the logarithm of one input size:
	// Θ(1 + log₂ symbol), where the symbol is the one the bound carries on its
	// Dimension. It is growth in the numeric value of that size under unit-cost
	// integer operations and not in the length of any encoding of it, so it says
	// nothing about an arbitrary-precision value, and the setup keeps the bound true
	// at a size of one.
	GrowthLogarithmic
	// GrowthNestedRanges describes two independent slice lengths. Each outer
	// iteration incurs inner setup even when the inner slice is empty.
	GrowthNestedRanges
	// GrowthLinearElements counts logical backing elements without a setup
	// term. At length zero both the output and allocation counts are zero.
	GrowthLinearElements
	// GrowthConditionalBuffer counts the working storage of a loop that binds one
	// fresh buffer per iteration and keeps no reference to it past that iteration,
	// so nothing retains one and the peak is one buffer rather than one per
	// iteration. The peak is Θ(1 + min(1, n)·m) over the two sizes the bound
	// carries: one logical buffer of the InnerDimension size when the Dimension
	// count is positive, and only the constant frame when it is not. Like
	// GrowthProductAllocation it states both sizes.
	GrowthConditionalBuffer
	// GrowthProductAllocation counts cumulative backing elements across all
	// iterations of a loop that allocates one buffer per iteration. The total is
	// the product of the two sizes the bound carries, and zero where either is
	// zero. It is a total over one invocation and not a peak, so it says nothing
	// about how much storage is in reach at any one moment.
	GrowthProductAllocation
	// GrowthTriangular describes a dependent traversal over a single
	// input of length n, including setup even when there are no pairs.
	GrowthTriangular
	// GrowthSequentialRanges sums the sizes of two full traversals
	// in execution order, plus their fixed setup.
	GrowthSequentialRanges
)

// logarithmicExpression renders the bounded function of a bound that grows with the
// logarithm of one input size: the setup, then the base-two logarithm of the symbol
// the size is written in.
func logarithmicExpression(symbol string) string { return "1 + log₂ " + symbol }

// NestedExpression gives the inclusive cost shared by the analyzer and QA.
// The leading 1 covers setup when the outer slice is empty.
func NestedExpression(outerSymbol, innerSymbol string) string {
	return "1 + " + outerSymbol + "·(" + innerSymbol + " + 1)"
}

// ConditionalBufferExpression gives the working storage expression of the
// lifetime proof: one logical buffer of innerSymbol elements when the outer
// count is positive, otherwise just the constant frame.
func ConditionalBufferExpression(outerSymbol, innerSymbol string) string {
	return "1 + min(1, " + outerSymbol + ")·" + innerSymbol
}

// ProductAllocationExpression gives the cumulative allocation expression of
// the lifetime proof: outerSymbol × innerSymbol backing elements.
func ProductAllocationExpression(outerSymbol, innerSymbol string) string {
	return outerSymbol + "·" + innerSymbol
}

// TriangularExpression includes the initial guard when the slice is empty.
func TriangularExpression(symbol string) string {
	return "1 + " + symbol + "²"
}

// SequentialExpression gives the inclusive time of two complete sequential
// traversals: the setup, then each traversal's size in the order the loops run.
func SequentialExpression(left, right string) string {
	return "1 + " + left + " + " + right
}
