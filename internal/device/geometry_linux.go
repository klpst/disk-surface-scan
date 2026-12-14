//go:build linux && (amd64 || arm64)

package device

import (
	"math"
	"syscall"
	"unsafe"
)

// BLKGETSIZE64 is _IOR(0x12, 114, sizeof(uint64_t)) on 64-bit Linux.
// The kernel returns the block device size in bytes.
const blkGetSize64 = 0x80081272

func ioctlGeometry(fd int) (Geometry, error) {
	var sz uint64
	if err := ioctl(fd, blkGetSize64, unsafe.Pointer(&sz)); err != nil {
		return Geometry{}, err
	}
	if sz == 0 || sz > uint64(math.MaxInt64) {
		return Geometry{}, errNoGeometry
	}
	return Geometry{Bytes: int64(sz)}, nil
}

func ioctl(fd int, req uint, arg unsafe.Pointer) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), uintptr(req), uintptr(arg))
	if errno != 0 {
		return errno
	}
	return nil
}
