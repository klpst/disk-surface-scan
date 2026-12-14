package layout

import "testing"

func TestBuildWholeAndPartial(t *testing.T) {
	p, err := Build(Request{
		DeviceBytes: 100 * 4096,
		SectorSize:  512,
		BlockBytes:  4096,
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.BlockCount != 100 {
		t.Fatalf("count %d", p.BlockCount)
	}
	if p.StartLBA != 0 || p.LastLBA() != 100*8-1 {
		t.Fatalf("lba %d..%d", p.StartLBA, p.LastLBA())
	}
	first, err := p.Block(0)
	if err != nil || first.Offset != 0 || first.Length != 4096 || first.LBA != 0 {
		t.Fatalf("first %+v %v", first, err)
	}
	last, err := p.Block(99)
	if err != nil || last.Offset != 99*4096 || last.Length != 4096 {
		t.Fatalf("last %+v %v", last, err)
	}
}

func TestBuildStartAndShortTail(t *testing.T) {
	// 10 sectors, start at LBA 3, block size 4 sectors: region is 7 sectors,
	// so one full 4-sector block and one 3-sector tail? 7*512 = 3584, block
	// is 2048, so one 2048 and one 1536 (3 sectors).
	const sector = 512
	p, err := Build(Request{
		DeviceBytes: 10 * sector,
		SectorSize:  sector,
		BlockBytes:  4 * sector,
		StartLBA:    3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.BlockCount != 2 {
		t.Fatalf("count %d region %d", p.BlockCount, p.RegionBytes)
	}
	b0, _ := p.Block(0)
	b1, _ := p.Block(1)
	if b0.LBA != 3 || b0.Length != 2048 {
		t.Fatalf("b0 %+v", b0)
	}
	if b1.LBA != 7 || b1.Length != 1536 {
		t.Fatalf("b1 %+v", b1)
	}
	if _, err := p.Block(2); err == nil {
		t.Fatal("expected out of range")
	}
}

func TestBuildLimits(t *testing.T) {
	p, err := Build(Request{
		DeviceBytes: 1024 * 1024,
		SectorSize:  512,
		BlockBytes:  4096,
		SizeBytes:   10000,
		MaxBlocks:   1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.BlockCount != 1 || p.RegionBytes != 4096 {
		t.Fatalf("plan %+v", p)
	}

	p, err = Build(Request{
		DeviceBytes: 1024 * 1024,
		SectorSize:  512,
		BlockBytes:  4096,
		SizeBytes:   3000, // rounds down to one 512-byte sector? 3000/512=5 sectors = 2560, one short block
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.BlockCount != 1 || p.RegionBytes != 2560 {
		t.Fatalf("short plan %+v", p)
	}
	b, _ := p.Block(0)
	if b.Length != 2560 {
		t.Fatalf("length %d", b.Length)
	}
}

func TestBuildErrors(t *testing.T) {
	_, err := Build(Request{DeviceBytes: 4096, SectorSize: 512, BlockBytes: 1000})
	if err == nil {
		t.Fatal("block size must be a multiple of the sector")
	}
	_, err = Build(Request{DeviceBytes: 4096, SectorSize: 520, BlockBytes: 520})
	if err == nil {
		t.Fatal("sector must be a power of two")
	}
	_, err = Build(Request{DeviceBytes: 4096, SectorSize: 512, BlockBytes: 512, StartLBA: 8})
	if err == nil {
		t.Fatal("start past end")
	}
	_, err = Build(Request{DeviceBytes: 100, SectorSize: 512, BlockBytes: 512})
	if err == nil {
		t.Fatal("smaller than a sector")
	}
	_, err = Build(Request{DeviceBytes: 0, SectorSize: 512, BlockBytes: 512})
	if err == nil {
		t.Fatal("empty device")
	}
	_, err = Build(Request{DeviceBytes: 1 << 20, SectorSize: 512, BlockBytes: MaxBlockBytes + 512})
	if err == nil {
		t.Fatal("block too large")
	}
}

func TestBuildFullDiskIsNotALoop(t *testing.T) {
	const disk int64 = 500_107_862_016
	p, err := Build(Request{DeviceBytes: disk, SectorSize: 512, BlockBytes: 128 * 1024})
	if err != nil {
		t.Fatal(err)
	}
	if p.BlockCount < 3_000_000 {
		t.Fatalf("count %d", p.BlockCount)
	}
	last, err := p.Block(p.BlockCount - 1)
	if err != nil {
		t.Fatal(err)
	}
	if last.Offset+int64(last.Length) != p.EndOffset {
		t.Fatalf("tail %+v end %d", last, p.EndOffset)
	}
	if p.EndOffset > disk || p.RegionBytes%512 != 0 {
		t.Fatalf("%+v", p)
	}
}

func TestBuildDropsPartialSectorTail(t *testing.T) {
	p, err := Build(Request{DeviceBytes: 1000, SectorSize: 512, BlockBytes: 512})
	if err != nil {
		t.Fatal(err)
	}
	if p.RegionBytes != 512 || p.BlockCount != 1 {
		t.Fatalf("%+v", p)
	}
}
