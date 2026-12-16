//go:build !darwin

package device

import "os"

func platformFlushCandidates() []func(*os.File) error {
	return []func(*os.File) error{
		func(f *os.File) error { return f.Sync() },
	}
}
