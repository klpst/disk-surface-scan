//go:build linux

package device

import (
	"fmt"
	"os"
	"syscall"
)

// DisableCache is a no-op for the page cache on Linux files. Callers still
// fsync. O_DIRECT is not forced here because it rejects unaligned writes.
func DisableCache(f *os.File) (bool, string) {
	if f == nil {
		return false, "no file"
	}
	return false, "periodic fsync; the page cache may still absorb writes"
}

func openFile(path string, write bool, fi os.FileInfo) (*os.File, bool, string, error) {
	flag := os.O_RDONLY
	if write {
		flag = os.O_RDWR
	}
	// O_DIRECT is the Linux equivalent of "don't satisfy this from the page
	// cache". It is only attempted for block devices. Regular files, including
	// disk images used as a safe target, stay on the normal path: some
	// filesystems reject O_DIRECT, and a file scan is not a surface test.
	if fi.Mode()&os.ModeDevice != 0 {
		f, err := os.OpenFile(path, flag|syscall.O_DIRECT, 0)
		if err == nil {
			return f, true, "O_DIRECT is on, so timings should reflect the block device rather than the page cache.", nil
		}
	}
	f, err := os.OpenFile(path, flag, 0)
	if err != nil {
		return nil, false, "", err
	}
	if fi.Mode().IsRegular() {
		return f, false, "This target is a regular file. Reads are timed, but the page cache can absorb them; it is not a physical surface test.", nil
	}
	return f, false, "The device was opened without O_DIRECT. Timings may include the page cache.", nil
}

func prepareRange(f *os.File, off int64, n int) {
	if f == nil || n <= 0 {
		return
	}
	adviseDontNeed(int(f.Fd()), off, n)
}

func flush(f *os.File) error {
	if err := f.Sync(); err != nil {
		return fmt.Errorf("fsync: %w", err)
	}
	return nil
}
