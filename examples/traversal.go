package examples

// CountPositive returns how many values are greater than zero.
func CountPositive(values []int) int {
	count := 0
	for _, v := range values {
		if v > 0 {
			count++
		}
	}
	return count
}
