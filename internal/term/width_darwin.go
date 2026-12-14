//go:build darwin

package term

import (
	"syscall"
	"unsafe"
)

// TIOCGWINSZ is _IOR('t', 104, struct winsize). struct winsize is 8 bytes on
// LP64 Darwin, so the value is stable on Intel and Apple Silicon.
const tiocgwinsz = 0x40087468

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
