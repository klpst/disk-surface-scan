//go:build darwin

package term

import (
	"syscall"
	"unsafe"
)

// TIOCGETA is _IOR('t', 19, struct termios) on LP64 Darwin (Intel and Apple
// Silicon). sizeof(struct termios) is 72, which encodes as 0x40487413.
const tiocgeta = 0x40487413

// IsTerminal reports whether fd is a terminal.
func IsTerminal(fd int) bool {
	var t syscall.Termios
	_, _, errno := syscall.Syscall6(syscall.SYS_IOCTL, uintptr(fd), uintptr(tiocgeta), uintptr(unsafe.Pointer(&t)), 0, 0, 0)
	return errno == 0
}
