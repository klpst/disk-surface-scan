//go:build linux

package term

import (
	"syscall"
	"unsafe"
)

// TIOCGWINSZ on Linux.
const tiocgwinsz = 0x5413

type winSize struct {
	Row, Col, Xpixel, Ypixel uint16
}

// Columns returns the terminal width. ok is false when fd is not a terminal.
func Columns(fd int) (int, bool) {
	var w winSize
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), uintptr(tiocgwinsz), uintptr(unsafe.Pointer(&w)))
	if errno != 0 || w.Col == 0 {
		return 0, false
	}
	return int(w.Col), true
}
