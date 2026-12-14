// Package layout turns a device size and the user's range flags into the
// blocks a scan will time. Blocks are computed on demand so a full-disk plan
// does not allocate one struct per block.
package layout

import (
	"fmt"
	"math"
)

const (
	// MinSectorSize is the smallest logical sector this tool will time.
	// macOS USB disks are 512 or 4096 bytes per logical block.
	MinSectorSize = 512
	// MaxBlockBytes caps a single timed I/O so a typo cannot allocate a
	// gigantic buffer. 16 MiB is far above the default 128 KiB block.
	MaxBlockBytes = 16 << 20
)

// Request is the inputs to a plan. Zero SizeBytes and zero MaxBlocks both
// mean "no extra limit". When both are set, the scan stops at whichever
// limit is reached first.
type Request struct {
	DeviceBytes int64
	SectorSize  int
	BlockBytes  int
	StartLBA    uint64
	SizeBytes   int64
	MaxBlocks   uint64
}

// Plan is a contiguous run of sector-aligned blocks.
type Plan struct {
	SectorSize  int
	BlockBytes  int
	StartLBA    uint64
	StartOffset int64
	EndOffset   int64 // exclusive
	RegionBytes int64
	BlockCount  int
}

// Block is one timed I/O.
type Block struct {
	Index  int // spatial index from the start of the region, 0-based
	LBA    uint64
	Offset int64
	Length int
}

// Build checks the range and returns a plan. The device tail is dropped when
// it is not a whole sector. The last block is shorter than BlockBytes when
// the region is not a whole number of blocks.
func Build(r Request) (Plan, error) {
	if r.DeviceBytes <= 0 {
		return Plan{}, fmt.Errorf("device has no bytes to scan")
	}
	if r.SectorSize < MinSectorSize || !isPow2(r.SectorSize) {
		return Plan{}, fmt.Errorf("sector size %d is not a power of two >= %d", r.SectorSize, MinSectorSize)
	}
	if r.BlockBytes < r.SectorSize || r.BlockBytes > MaxBlockBytes || r.BlockBytes%r.SectorSize != 0 {
		return Plan{}, fmt.Errorf("block size %d must be a multiple of the %d-byte sector and at most %d bytes", r.BlockBytes, r.SectorSize, MaxBlockBytes)
	}
	startOff, err := mul(int64(r.StartLBA), int64(r.SectorSize))
	if err != nil {
		return Plan{}, fmt.Errorf("start LBA is too large")
	}
	if uint64(startOff/int64(r.SectorSize)) != r.StartLBA {
		return Plan{}, fmt.Errorf("start LBA is too large")
	}
	if startOff >= r.DeviceBytes {
		return Plan{}, fmt.Errorf("start LBA %d is past the end of the device (%d bytes)", r.StartLBA, r.DeviceBytes)
	}
	end := r.DeviceBytes
	if r.SizeBytes > 0 {
		span, err := add(startOff, r.SizeBytes)
		if err != nil {
			return Plan{}, fmt.Errorf("size is too large")
		}
		if span < end {
			end = span
		}
	}
	usable := end - startOff
	usable -= usable % int64(r.SectorSize)
	if usable <= 0 {
		return Plan{}, fmt.Errorf("range is smaller than one %d-byte sector", r.SectorSize)
	}
	// usable and the block size are both multiples of the sector size, so the
	// remainder is too. Counting is arithmetic: a full-disk plan must not loop
	// once per block.
	full := usable / int64(r.BlockBytes)
	rem := usable % int64(r.BlockBytes)
	count64 := full
	if rem > 0 {
		count64++
	}
	covered := usable
	if r.MaxBlocks > 0 && uint64(count64) > r.MaxBlocks {
		count64 = int64(r.MaxBlocks)
		capped, err := mul(count64, int64(r.BlockBytes))
		if err != nil {
			return Plan{}, fmt.Errorf("range is too large")
		}
		if capped < covered {
			covered = capped
		}
	}
	if count64 <= 0 || count64 > math.MaxInt32 {
		return Plan{}, fmt.Errorf("block count %d is too large", count64)
	}
	count := int(count64)
	return Plan{
		SectorSize:  r.SectorSize,
		BlockBytes:  r.BlockBytes,
		StartLBA:    r.StartLBA,
		StartOffset: startOff,
		EndOffset:   startOff + covered,
		RegionBytes: covered,
		BlockCount:  count,
	}, nil
}

// Block returns spatial block i. The last block may be shorter than
// BlockBytes but is always a whole number of sectors.
func (p Plan) Block(spatial int) (Block, error) {
	if spatial < 0 || spatial >= p.BlockCount {
		return Block{}, fmt.Errorf("block %d is outside 0..%d", spatial, p.BlockCount)
	}
	off := p.StartOffset + int64(spatial)*int64(p.BlockBytes)
	if off < p.StartOffset || off >= p.EndOffset {
		return Block{}, fmt.Errorf("block %d offset overflows the region", spatial)
	}
	length := p.BlockBytes
	if off+int64(length) > p.EndOffset {
		length = int(p.EndOffset - off)
	}
	if length <= 0 || length%p.SectorSize != 0 {
		return Block{}, fmt.Errorf("block %d length %d is not a whole number of sectors", spatial, length)
	}
	return Block{
		Index:  spatial,
		LBA:    uint64(off) / uint64(p.SectorSize),
		Offset: off,
		Length: length,
	}, nil
}

// LastLBA is the inclusive last sector covered by the plan.
func (p Plan) LastLBA() uint64 {
	if p.BlockCount == 0 || p.EndOffset <= p.StartOffset {
		return p.StartLBA
	}
	return uint64(p.EndOffset/int64(p.SectorSize)) - 1
}

func isPow2(n int) bool {
	return n > 0 && n&(n-1) == 0
}

func mul(a, b int64) (int64, error) {
	if a < 0 || b < 0 {
		return 0, fmt.Errorf("negative")
	}
	if a != 0 && b > math.MaxInt64/a {
		return 0, fmt.Errorf("overflow")
	}
	return a * b, nil
}

func add(a, b int64) (int64, error) {
	if a < 0 || b < 0 {
		return 0, fmt.Errorf("negative")
	}
	if a > math.MaxInt64-b {
		return 0, fmt.Errorf("overflow")
	}
	return a + b, nil
}
