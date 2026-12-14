//go:build !linux && !darwin

package term

// IsTerminal reports whether fd is a terminal.
func IsTerminal(fd int) bool { return false }
