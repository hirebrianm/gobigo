package examples

// CountCarries counts binary carries when incrementing from zero n times.
func CountCarries(n int) int {
	total := 0
	for i := 0; i < n; i++ {
		for x := i; x%2 == 1; x /= 2 {
			total++
		}
	}
	return total
}
