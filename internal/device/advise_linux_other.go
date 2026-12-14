//go:build linux && !amd64

package device

func adviseDontNeed(fd int, off int64, n int) {}
