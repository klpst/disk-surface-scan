//go:build darwin

package device

import (
	"math"
	"syscall"
	"unsafe"
)

// DKIOCGETBLOCKSIZE and DKIOCGETBLOCKCOUNT from XNU bsd/sys/disk.h.
//
//	#define DKIOCGETBLOCKSIZE  _IOR('d', 24, uint32_t)
//	#define DKIOCGETBLOCKCOUNT _IOR('d', 25, uint64_t)
//
// _IOR is IOC_OUT (0x40000000) plus the argument size shifted 16, the group
// byte, and the ioctl number. sizeof(uint32_t) is 4 and sizeof(uint64_t) is 8,
// so the values are stable on Intel and Apple Silicon.
const (
	dkiocGetBlockSize  = 0x40046418
	dkiocGetBlockCount = 0x40086419
)

func ioctlGeometry(fd int) (Geometry, error) {
	var blockSize uint32
	var blockCount uint64
	if err := ioctl(fd, dkiocGetBlockSize, unsafe.Pointer(&blockSize)); err != nil {
		return Geometry{}, err
	}
	if err := ioctl(fd, dkiocGetBlockCount, unsafe.Pointer(&blockCount)); err != nil {
		return Geometry{}, err
	}
	if blockSize == 0 || blockCount == 0 {
		return Geometry{}, errNoGeometry
	}
	if blockCount > uint64(math.MaxInt64)/uint64(blockSize) {
		return Geometry{}, errNoGeometry
	}
	bytes := blockCount * uint64(blockSize)
	return Geometry{Bytes: int64(bytes), BlockSize: int64(blockSize)}, nil
}

func ioctl(fd int, req uint, arg unsafe.Pointer) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), uintptr(req), uintptr(arg))
	if errno != 0 {
		return errno
	}
	return nil
}
