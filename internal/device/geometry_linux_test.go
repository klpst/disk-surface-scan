//go:build linux && (amd64 || arm64)

package device

import "testing"

func TestLinuxBLKGETSIZE64Constant(t *testing.T) {
	if blkGetSize64 != 0x80081272 {
		t.Fatalf("BLKGETSIZE64 = %#x", blkGetSize64)
	}
}
