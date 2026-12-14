//go:build !linux && !darwin

package term

// Columns returns the terminal width. ok is false when fd is not a terminal.
func Columns(fd int) (int, bool) { return 0, false }
