//go:build !darwin

package diskutil

import "fmt"

// List is only available on macOS, where diskutil exists.
func List() (*Catalog, error) {
	return nil, fmt.Errorf("listing disks uses diskutil and is only available on macOS")
}

// LiveMounts is only available on macOS.
func LiveMounts(id string) ([]string, error) {
	return nil, fmt.Errorf("checking mount points uses diskutil and is only available on macOS")
}

// DiskForMount is only available on macOS.
func DiskForMount(path string) (Disk, error) {
	return Disk{}, fmt.Errorf("resolving a volume uses diskutil and is only available on macOS")
}
