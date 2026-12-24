package examples

// FloorPower returns the largest power of two that is at most n. For n at or
// below 1, including zero and negative inputs, the guard p <= n/2 fails before
// the first pass and FloorPower returns 1.
func FloorPower(n int) int {
	p := 1
	for p <= n/2 {
		p *= 2
	}
	return p
}
