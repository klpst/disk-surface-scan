//go:build !linux && !darwin

package writefile

import "fmt"

func freeBytes(path string) (int64, error) {
	return 0, fmt.Errorf("free space is not available on this operating system")
}

func sameDevice(a, b string) (bool, error) {
	return false, nil
}
