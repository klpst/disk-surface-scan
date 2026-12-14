//go:build !darwin && !linux

package device

import (
	"os"
)

// DisableCache reports that caching could not be turned off.
func DisableCache(f *os.File) (bool, string) {
	return false, "caching could not be disabled on this operating system"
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
	note := "Caching could not be disabled on this operating system."
	if fi.Mode().IsRegular() {
		note = "This target is a regular file. Reads are timed, but the page cache can absorb them; it is not a physical surface test."
	}
	return f, false, note, nil
}

func prepareRange(*os.File, int64, int) {}

func flush(f *os.File) error {
	return f.Sync()
}
