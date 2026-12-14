//go:build darwin

package device

import "testing"

func TestDarwinDiskIOCTLConstants(t *testing.T) {
	if dkiocGetBlockSize != 0x40046418 {
		t.Fatalf("DKIOCGETBLOCKSIZE = %#x", dkiocGetBlockSize)
	}
	if dkiocGetBlockCount != 0x40086419 {
		t.Fatalf("DKIOCGETBLOCKCOUNT = %#x", dkiocGetBlockCount)
	}
}
