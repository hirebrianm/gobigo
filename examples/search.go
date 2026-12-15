package examples

// FirstIndex returns the index of the first target in values, or -1 when
// target does not appear.
func FirstIndex(values []int, target int) int {
	for i := 0; i < len(values); i++ {
		if values[i] == target {
			return i
		}
	}
	return -1
}
