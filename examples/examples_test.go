package examples_test

import (
	"math"
	"math/bits"
	"slices"
	"testing"

	"github.com/hirebrianm/gobigo/examples"
)

func TestDouble(t *testing.T) {
	for _, tc := range []struct{ x, want int }{
		{0, 0}, {1, 2}, {-5, -10}, {21123, 42246}, {math.MaxInt, -2}, {math.MinInt, 0},
	} {
		if got := examples.Double(tc.x); got != tc.want {
			t.Errorf("Double(%d) = %d, want %d", tc.x, got, tc.want)
		}
	}
}

func TestCountPositive(t *testing.T) {
	for _, tc := range []struct {
		values []int
		want   int
	}{
		{nil, 0},
		{[]int{}, 0},
		{[]int{-3, -1, -2}, 0},
		{[]int{0, 0, 0}, 0},
		{[]int{1, 2, 3, 4}, 4},
		{[]int{-2, 0, 5, 7, -1}, 2},
	} {
		input := slices.Clone(tc.values)
		if got := examples.CountPositive(input); got != tc.want {
			t.Errorf("CountPositive(%v) = %d, want %d", tc.values, got, tc.want)
		}
		if !slices.Equal(input, tc.values) {
			t.Errorf("CountPositive changed its input: got %v, want %v", input, tc.values)
		}
	}
}

// depthOracle counts the halvings from the integer's binary length instead of by halving:
// a value above one takes exactly bits.Len(n) - 1 halvings to reach one, and a value at or
// below one takes none.
func depthOracle(n int) int {
	if n <= 1 {
		return 0
	}
	return bits.Len(uint(n)) - 1
}

func TestDepth(t *testing.T) {
	for _, tc := range []struct{ n, want int }{
		{0, 0}, {1, 0}, {-7, 0}, {2, 1}, {9, 3}, {16, 4}, {math.MaxInt, bits.UintSize - 2},
	} {
		if got := examples.Depth(tc.n); got != tc.want {
			t.Errorf("Depth(%d) = %d, want %d", tc.n, got, tc.want)
		}
	}
	for n := -8; n <= 256; n++ {
		if got := examples.Depth(n); got != depthOracle(n) {
			t.Errorf("Depth(%d) = %d, oracle says %d", n, got, depthOracle(n))
		}
	}
}

// floorPowerOracle returns the largest power of two at most max(n, 1) from the
// integer's binary length instead of by doubling: a value above one answers
// 2^(bits.Len(n)-1), and a value at or below one answers 1.
func floorPowerOracle(n int) int {
	size := max(n, 1)
	return 1 << uint(bits.Len(uint(size))-1)
}

func TestFloorPower(t *testing.T) {
	top := uint(bits.UintSize - 2)
	for _, tc := range []struct{ n, want int }{
		{math.MinInt, 1}, {-9, 1}, {-1, 1}, {0, 1}, {1, 1},
		{2, 2}, {3, 2}, {4, 4}, {5, 4}, {7, 4}, {8, 8}, {9, 8},
		{15, 8}, {16, 16}, {17, 16},
		{int(1)<<top>>1 - 1, int(1) << top >> 2},
		{int(1) << top >> 1, int(1) << top >> 1},
		{int(1)<<top>>1 + 1, int(1) << top >> 1},
		{int(1) << top, int(1) << top},
		{int(1)<<top + 1, int(1) << top},
		{math.MaxInt >> 1, int(1) << top >> 1},
		{math.MaxInt>>1 + 1, int(1) << top},
		{math.MaxInt, int(1) << top},
	} {
		if got := examples.FloorPower(tc.n); got != tc.want {
			t.Errorf("FloorPower(%d) = %d, want %d", tc.n, got, tc.want)
		}
		if oracle := floorPowerOracle(tc.n); tc.want != oracle {
			t.Errorf("FloorPower(%d) = %d, but the oracle says %d", tc.n, tc.want, oracle)
		}
	}
	for n := -8; n <= 256; n++ {
		if got := examples.FloorPower(n); got != floorPowerOracle(n) {
			t.Errorf("FloorPower(%d) = %d, oracle says %d", n, got, floorPowerOracle(n))
		}
	}
}

func TestFirstIndex(t *testing.T) {
	for _, tc := range []struct {
		values []int
		target int
		want   int
	}{
		{nil, 1, -1},
		{[]int{}, 1, -1},
		{[]int{4, 5, 6}, 4, 0},
		{[]int{4, 5, 6}, 6, 2},
		{[]int{4, 5, 6}, 9, -1},
		{[]int{3, 8, 3, 3}, 3, 0},
	} {
		input := slices.Clone(tc.values)
		if got := examples.FirstIndex(input, tc.target); got != tc.want {
			t.Errorf("FirstIndex(%v, %d) = %d, want %d", tc.values, tc.target, got, tc.want)
		}
		if !slices.Equal(input, tc.values) {
			t.Errorf("FirstIndex changed its input: got %v, want %v", input, tc.values)
		}
	}
}

// The independent sort-and-group check lives in internal/analysis/equivalence_test.go.
func TestCountEqualPairs(t *testing.T) {
	for _, tc := range []struct {
		values []int
		want   int
	}{
		{nil, 0},
		{[]int{}, 0},
		{[]int{5}, 0},
		{[]int{1, 2, 3, 4}, 0},
		{[]int{7, 2, 7, 7}, 3},
		{[]int{7, 7, 7, 7}, 6},
		{[]int{-1, 2, -1, -1}, 3},
		{[]int{4, 1, 4, 1, 1, 9}, 4},
		{[]int{math.MaxInt, math.MinInt, math.MaxInt, 0, math.MinInt}, 2},
	} {
		scan := slices.Clone(tc.values)
		mapped := slices.Clone(tc.values)
		if got := examples.CountEqualPairs(scan); got != tc.want {
			t.Errorf("CountEqualPairs(%v) = %d, want %d", tc.values, got, tc.want)
		}
		if got := examples.CountEqualPairsMap(mapped); got != tc.want {
			t.Errorf("CountEqualPairsMap(%v) = %d, want %d", tc.values, got, tc.want)
		}
		if !slices.Equal(scan, tc.values) {
			t.Errorf("CountEqualPairs changed its input: got %v, want %v", scan, tc.values)
		}
		if !slices.Equal(mapped, tc.values) {
			t.Errorf("CountEqualPairsMap changed its input: got %v, want %v", mapped, tc.values)
		}
	}
}

// Incrementing from i-1 to i produces at least k carries exactly when
// 2^k divides i. Sum the number of such multiples for each k from one up.
func carriesOracle(n int) int {
	total := 0
	for n > 0 {
		n /= 2
		total += n
	}
	return total
}

func TestCountCarries(t *testing.T) {
	for _, tc := range []struct{ n, want int }{
		{0, 0}, {-4, 0}, {1, 0}, {2, 1}, {8, 7}, {9, 7},
	} {
		if got := examples.CountCarries(tc.n); got != tc.want {
			t.Errorf("CountCarries(%d) = %d, want %d", tc.n, got, tc.want)
		}
	}
	for n := -8; n <= 256; n++ {
		if got := examples.CountCarries(n); got != carriesOracle(n) {
			t.Errorf("CountCarries(%d) = %d, oracle says %d", n, got, carriesOracle(n))
		}
	}
}
