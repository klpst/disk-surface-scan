// Package order builds the sequence of block indexes for a surface pass.
package order

// ButterflyAt returns the spatial block index visited at step.
//
// Step 0 reads the first block, step 1 the last, step 2 the second, step 3
// the second-to-last, and so on, until the two ends meet. n is the number of
// blocks and step is in [0, n).
func ButterflyAt(n, step int) int {
	if n <= 0 || step < 0 || step >= n {
		return 0
	}
	pair := step / 2
	if step%2 == 0 {
		return pair
	}
	return n - 1 - pair
}

// Butterfly returns the full visit order. Tests use it to check that every
// index appears once. The scanner itself calls ButterflyAt so it does not
// allocate an order slice for a multi-million-block disk.
func Butterfly(n int) []int {
	if n <= 0 {
		return nil
	}
	out := make([]int, n)
	for step := 0; step < n; step++ {
		out[step] = ButterflyAt(n, step)
	}
	return out
}
