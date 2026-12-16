//go:build darwin

package device

import (
	"testing"
	"unsafe"
)

func TestDKSynchronizeSize(t *testing.T) {
	if unsafe.Sizeof(dkSynchronize{}) != 24 {
		t.Fatalf("dk_synchronize_t size %d, ioctl constant assumes 24", unsafe.Sizeof(dkSynchronize{}))
	}
}
