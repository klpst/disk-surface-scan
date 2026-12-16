//go:build darwin

package device

import (
	"os"
	"syscall"
	"unsafe"
)

// F_BARRIERFSYNC is 85 in XNU bsd/sys/fcntl.h. It is a file-system fcntl.
// A raw character device returns ENOTTY, which the probe treats as unsupported.
const fBarrierFsync = 85

// DKIOCSYNCHRONIZE is _IOW('d', 22, dk_synchronize_t) from XNU bsd/sys/disk.h.
// The struct is 24 bytes on LP64: two uint64 fields, a uint32, and 4 reserved
// bytes. _IOW is IOC_IN (0x80000000) plus the size shifted 16, the group byte,
// and the ioctl number.
//
// DKIOCSYNCHRONIZECACHE is the older _IO('d', 22), IOC_VOID (0x20000000).
const (
	dkiocSynchronize      = 0x80186416
	dkiocSynchronizeCache = 0x20006416
)

// dkSynchronize matches dk_synchronize_t. A zero value asks for the whole
// device, not a barrier-only flush.
type dkSynchronize struct {
	Offset  uint64
	Length  uint64
	Options uint32
	Pad     uint32
}

func platformFlushCandidates() []func(*os.File) error {
	return []func(*os.File) error{
		func(f *os.File) error { return fcntl(int(f.Fd()), fFULLFSYNC, 0) },
		func(f *os.File) error { return fcntl(int(f.Fd()), fBarrierFsync, 0) },
		// os.File.Sync on Darwin is F_FULLFSYNC again. The fallback has to be
		// the plain fsync syscall.
		func(f *os.File) error { return syscall.Fsync(int(f.Fd())) },
		tryDiskSync,
		tryDiskSyncCache,
	}
}

func tryDiskSync(f *os.File) error {
	var req dkSynchronize
	return ioctl(int(f.Fd()), dkiocSynchronize, unsafe.Pointer(&req))
}

func tryDiskSyncCache(f *os.File) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(f.Fd()), uintptr(dkiocSynchronizeCache), 0)
	if errno != 0 {
		return errno
	}
	return nil
}
