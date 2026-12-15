package examples

// CountEqualPairs counts unordered pairs of equal elements. It makes exactly
// n(n-1)/2 comparisons for n elements. The result can overflow an int.
func CountEqualPairs(values []int) int {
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

// CountEqualPairsMap counts the same pairs using one map entry per distinct
// value. Each earlier occurrence forms a pair with the current value.
// Expected linear time assumes uniform hashing and expected amortized
// constant-time map operations. The result can overflow an int.
func CountEqualPairsMap(values []int) int {
	seen := make(map[int]int)
	count := 0

	for _, value := range values {
		count += seen[value]
		seen[value]++
	}

	return count
}
