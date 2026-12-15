package examples

// Depth returns the number of integer halvings until n is at most one.
func Depth(n int) int {
	if n <= 1 {
		return 0
	}
	return 1 + Depth(n/2)
}
