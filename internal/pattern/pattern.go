// Package pattern fills and checks the erase payload.
//
// Each block starts with a small header that includes the LBA, then a
// deterministic byte stream. A later read can tell a torn or misplaced write
// from a good one without a second copy of the disk.
package pattern

import (
	"encoding/binary"
	"fmt"
)

// Magic is the ASCII bytes "DSSC" (disk surface scan).
const Magic = uint32(0x44535343)

// Version is the payload layout written into every block.
const Version = uint32(1)

const headerLen = 24

// Fill overwrites buf with the payload for lba and spatial block index.
func Fill(buf []byte, lba uint64, blockIndex uint64) {
	for i := range buf {
		buf[i] = byte(i) ^ byte(lba) ^ byte(blockIndex)
	}
	if len(buf) < headerLen {
		return
	}
	binary.LittleEndian.PutUint32(buf[0:4], Magic)
	binary.LittleEndian.PutUint32(buf[4:8], Version)
	binary.LittleEndian.PutUint64(buf[8:16], lba)
	binary.LittleEndian.PutUint64(buf[16:24], blockIndex)
	// Repeat the LBA at every sector boundary so a short or shifted sector
	// still fails the check even if the caller only inspects one sector.
	for off := 512; off+16 <= len(buf); off += 512 {
		binary.LittleEndian.PutUint64(buf[off:off+8], lba)
		binary.LittleEndian.PutUint64(buf[off+8:off+16], uint64(off))
	}
}

// Check reports the first byte that does not match Fill(buf, lba, blockIndex).
func Check(got []byte, lba uint64, blockIndex uint64) error {
	if len(got) < headerLen {
		return fmt.Errorf("block is shorter than the %d-byte header", headerLen)
	}
	exp := make([]byte, len(got))
	Fill(exp, lba, blockIndex)
	for i := range got {
		if got[i] != exp[i] {
			return fmt.Errorf("verify mismatch at byte %d of LBA %d: got %#02x want %#02x", i, lba, got[i], exp[i])
		}
	}
	return nil
}
