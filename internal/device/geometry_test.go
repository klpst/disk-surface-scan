package device

import (
	"errors"
	"testing"
)

func TestPickGeometryPrefersIoctlOverZeroSeek(t *testing.T) {
	// The macOS failure: SeekEnd(/dev/rdiskN) == 0, while the disk ioctl
	// reports the real media size and logical block size.
	const disk int64 = 2_000_398_934_016
	g, err := pickGeometry(false, 0, Geometry{Bytes: disk, BlockSize: 512}, nil, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if g.Bytes != disk || g.BlockSize != 512 {
		t.Fatalf("%+v", g)
	}
}

func TestPickGeometrySeekFallback(t *testing.T) {
	g, err := pickGeometry(false, 0, Geometry{}, errNoGeometry, 4096, nil)
	if err != nil {
		t.Fatal(err)
	}
	if g.Bytes != 4096 || g.BlockSize != 0 {
		t.Fatalf("%+v", g)
	}
}

func TestPickGeometryZeroSeekIsNotASize(t *testing.T) {
	g, err := pickGeometry(false, 999, Geometry{}, errNoGeometry, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if g.Bytes != 0 {
		t.Fatalf("seek of 0 must stay unknown, got %d", g.Bytes)
	}
}

func TestPickGeometryKeepsBlockSizeWhenSeekIsZero(t *testing.T) {
	g, err := pickGeometry(false, 0, Geometry{BlockSize: 4096}, errors.New("short read"), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if g.Bytes != 0 || g.BlockSize != 4096 {
		t.Fatalf("%+v", g)
	}
}

func TestPickGeometryRegularFileIgnoresIoctl(t *testing.T) {
	g, err := pickGeometry(true, 8192, Geometry{Bytes: 1, BlockSize: 512}, nil, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if g.Bytes != 8192 || g.BlockSize != 0 {
		t.Fatalf("%+v", g)
	}
}

func TestPickGeometrySeekError(t *testing.T) {
	_, err := pickGeometry(false, 0, Geometry{}, errNoGeometry, 0, errors.New("seek failed"))
	if err == nil {
		t.Fatal("expected error")
	}
}
