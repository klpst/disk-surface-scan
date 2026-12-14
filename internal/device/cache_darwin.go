//go:build darwin

package device

import (
	"fmt"
	"os"
	"syscall"
)

// Values from XNU bsd/sys/fcntl.h. They have been stable on Apple Silicon.
//
//	F_RDAHEAD   45  turn read-ahead off (arg 0) or on (arg 1)
//	F_NOCACHE   48  turn data caching off (arg 1) or on (arg 0)
//	F_FULLFSYNC 51  flush to the device media, not only the OS cache
const (
	fRDAHEAD   = 45
	fNOCACHE   = 48
	fFULLFSYNC = 51
)

// DisableCache turns on F_NOCACHE for an already open file. Write-file uses
// it so a sequential write is not absorbed by the page cache.
func DisableCache(f *os.File) (bool, string) {
	if f == nil {
		return false, "no file"
	}
	if err := fcntl(int(f.Fd()), fNOCACHE, 1); err != nil {
		return false, "F_NOCACHE could not be set"
	}
	_ = fcntl(int(f.Fd()), fRDAHEAD, 0)
	return true, "F_NOCACHE is on"
}

func openFile(path string, write bool, fi os.FileInfo) (*os.File, bool, string, error) {
	flag := os.O_RDONLY
	if write {
		flag = os.O_RDWR
	}
	f, err := os.OpenFile(path, flag, 0)
	if err != nil {
		return nil, false, "", err
	}
	if err := fcntl(int(f.Fd()), fNOCACHE, 1); err != nil {
		note := fmt.Sprintf("F_NOCACHE could not be set (%v). Timings may include the unified buffer cache.", err)
		_ = fcntl(int(f.Fd()), fRDAHEAD, 0)
		return f, false, note, nil
	}
	// Read-ahead would pull later blocks into RAM and make them look instant.
	if err := fcntl(int(f.Fd()), fRDAHEAD, 0); err != nil {
		return f, true, fmt.Sprintf("F_NOCACHE is on, but read-ahead could not be disabled (%v).", err), nil
	}
	kind := "file"
	if fi.Mode()&os.ModeDevice != 0 {
		kind = "device"
	}
	return f, true, "F_NOCACHE is on and read-ahead is off, so timings should reflect the " + kind + " rather than the page cache.", nil
}

func prepareRange(*os.File, int64, int) {}

func flush(f *os.File) error {
	if err := fcntl(int(f.Fd()), fFULLFSYNC, 0); err != nil {
		if err2 := f.Sync(); err2 != nil {
			return fmt.Errorf("F_FULLFSYNC: %v; fsync: %w", err, err2)
		}
	}
	return nil
}

func fcntl(fd, cmd, arg int) error {
	_, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), uintptr(cmd), uintptr(arg))
	if errno != 0 {
		return errno
	}
	return nil
}
