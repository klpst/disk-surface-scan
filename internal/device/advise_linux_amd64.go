//go:build linux && amd64

package device

import "syscall"

// POSIX_FADV_DONTNEED is 4. On amd64 the syscall arguments are
// fd, offset, len, advice. Other architectures differ, and this tool's
// Linux path exists so the scanner can be tested without a Mac; the
// supported surface test is macOS.
func adviseDontNeed(fd int, off int64, n int) {
	_, _, _ = syscall.Syscall6(syscall.SYS_FADVISE64, uintptr(fd), uintptr(off), uintptr(n), 4, 0, 0)
}
