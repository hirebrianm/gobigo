package analysis_test

import (
	"math"
	"slices"
	"testing"
)

// This file is the independent check on the equivalence the advisory guidance rests on.
//
// The guidance suggests a one-pass frequency map as an alternative to the README's pairwise
// scan, and claims the two count the same unordered matching pairs. This test runs both
// README algorithms and a third count that is independent of either, over inputs chosen to
// exercise the boundaries the claim touches, and requires all three to agree. It also
// requires each algorithm to leave its input unchanged, because the guidance says the
// alternative reads the input and writes only a fresh table.
//
// Nothing here consults the analyzer. The algorithms are the README's own, restated as
// runnable functions, and the oracle is a separate sort-and-group count, so agreement
// between the three is evidence about the algorithms and not about one reading of a
// single implementation.

// equalPairsPairwise is the README's pairwise scan: every unordered pair is compared once.
func equalPairsPairwise(values []int) int {
	n := len(values)
	count := 0
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			if values[i] == values[j] {
				count++
			}
		}
	}
	return count
}

// equalPairsMap is the README's frequency-map alternative: each value contributes the
// count of values seen before it, which is every pair it closes.
func equalPairsMap(values []int) int {
	seen := make(map[int]int)
	count := 0
	for _, value := range values {
		count += seen[value]
		seen[value]++
	}
	return count
}

// equalPairsOracle counts the matching pairs by a mechanism neither algorithm above uses:
// a sorted copy is grouped into runs of equal values, and a run of k values contributes
// exactly k·(k-1)/2 pairs. It shares no control flow with the scan and no storage with
// the map.
func equalPairsOracle(values []int) int {
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	count := 0
	for start := 0; start < len(sorted); {
		end := start + 1
		for end < len(sorted) && sorted[end] == sorted[start] {
			end++
		}
		run := end - start
		count += run * (run - 1) / 2
		start = end
	}
	return count
}

// equalPairCase is one input and the count all three algorithms must return for it.
type equalPairCase struct {
	name   string
	values []int
	want   int
}

// checkEqualPair runs one algorithm over a fresh copy of the case's input, requires the
// input to be unchanged, and requires the count to match.
func checkEqualPair(t *testing.T, tc equalPairCase, algorithm string, fn func([]int) int) {
	t.Helper()
	input := slices.Clone(tc.values)
	got := fn(input)
	if !slices.Equal(input, tc.values) {
		t.Errorf("%s changed the input:\n got %v\nwant %v", algorithm, input, tc.values)
	}
	if got != tc.want {
		t.Errorf("%s counted %d, want %d", algorithm, got, tc.want)
	}
}

// TestEqualPairAlgorithmsAreEquivalent covers the equivalence over the boundaries.
//
// Reasoning: the three counts must agree on every input, and each algorithm must read its
// input without changing it. The cases span the empty and single-element inputs that
// return zero, distinct values that match nothing, duplicates and an all-equal run that
// match many, negative values, and the extreme ends of the fixed-width integer range, so
// the agreement is not an artifact of one shape of data.
func TestEqualPairAlgorithmsAreEquivalent(t *testing.T) {
	cases := []equalPairCase{
		{name: "nil returns zero", values: nil, want: 0},
		{name: "empty returns zero", values: []int{}, want: 0},
		{name: "one element matches nothing", values: []int{5}, want: 0},
		{name: "distinct values match nothing", values: []int{1, 2, 3, 4, 5}, want: 0},
		{name: "a repeated value closes three pairs", values: []int{1, 2, 2, 3, 2}, want: 3},
		{name: "an all-equal run closes six pairs", values: []int{7, 7, 7, 7}, want: 6},
		{name: "negative values pair like any others", values: []int{-1, -1, 2, -1}, want: 3},
		{
			name:   "the extreme integer ends pair",
			values: []int{math.MaxInt, math.MinInt, math.MaxInt, 0, math.MinInt},
			want:   2,
		},
		{
			name:   "two runs at once",
			values: []int{4, 1, 4, 1, 1, 9},
			want:   4,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			checkEqualPair(t, tc, "pairwise scan", equalPairsPairwise)
			checkEqualPair(t, tc, "frequency map", equalPairsMap)
			checkEqualPair(t, tc, "sort oracle", equalPairsOracle)
		})
	}
}
