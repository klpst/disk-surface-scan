package cli

import (
	"strings"
	"testing"

	"github.com/klpst/disk-surface-scan/internal/device"
	"github.com/klpst/disk-surface-scan/internal/layout"
)

func TestZeroMeasuredSizeKeepsDiskutilSize(t *testing.T) {
	// diskutil said 2 TB. The raw device seek returned 0. The plan must keep
	// the diskutil size; rebuilding with 0 is the bug.
	const reported int64 = 2_000_398_934_016
	bytes, sector, err := chooseScanGeometry(reported, 512, 0, device.Geometry{})
	if err != nil {
		t.Fatal(err)
	}
	if bytes != reported || sector != 512 {
		t.Fatalf("bytes %d sector %d", bytes, sector)
	}
	if sizeChanged(reported, 0) {
		t.Fatal("a measured size of 0 must not count as a size change")
	}
	const tenGiB int64 = 10 << 30
	plan, err := layout.Build(layout.Request{
		DeviceBytes: bytes,
		SectorSize:  sector,
		BlockBytes:  128 * 1024,
		SizeBytes:   tenGiB,
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.RegionBytes != tenGiB || plan.BlockCount != int(tenGiB/(128*1024)) {
		t.Fatalf("%+v", plan)
	}
}

func TestIoctlSizeAndBlockSizeDriveThePlan(t *testing.T) {
	const reported int64 = 2_000_000_000_000
	const measured int64 = 2_000_398_934_016
	bytes, sector, err := chooseScanGeometry(reported, 512, 0, device.Geometry{
		Bytes:     measured,
		BlockSize: 4096,
	})
	if err != nil {
		t.Fatal(err)
	}
	if bytes != measured {
		t.Fatalf("bytes %d", bytes)
	}
	if sector != 4096 {
		t.Fatalf("sector %d, want the ioctl block size", sector)
	}
	if !sizeChanged(reported, measured) {
		t.Fatal("a non-zero ioctl size that differs from diskutil is a real change")
	}
	plan, err := layout.Build(layout.Request{
		DeviceBytes: bytes,
		SectorSize:  sector,
		BlockBytes:  128 * 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.SectorSize != 4096 {
		t.Fatalf("plan sector %d", plan.SectorSize)
	}
	b, err := plan.Block(0)
	if err != nil || b.LBA != 0 || b.Length != 128*1024 {
		t.Fatalf("%+v %v", b, err)
	}
}

func TestUserSectorSizeWinsOverIoctl(t *testing.T) {
	_, sector, err := chooseScanGeometry(4096, 4096, 512, device.Geometry{Bytes: 1 << 20, BlockSize: 4096})
	if err != nil {
		t.Fatal(err)
	}
	if sector != 512 {
		t.Fatalf("sector %d", sector)
	}
}

func TestOddBlockSizeIsIgnored(t *testing.T) {
	_, sector, err := chooseScanGeometry(1<<20, 512, 0, device.Geometry{Bytes: 1 << 20, BlockSize: 520})
	if err != nil {
		t.Fatal(err)
	}
	if sector != 512 {
		t.Fatalf("sector %d", sector)
	}
}

func TestNoSizeAnywhere(t *testing.T) {
	_, _, err := chooseScanGeometry(0, 512, 0, device.Geometry{})
	if err == nil || !strings.Contains(err.Error(), "no bytes") {
		t.Fatalf("%v", err)
	}
}

func TestReadStaysAllowedWhileMounted(t *testing.T) {
	mounts := []string{"/Volumes/Backup"}
	if err := gateVolumes("read", "disk4", mounts); err != nil {
		t.Fatal(err)
	}
	if err := gateVolumes("butterfly", "disk4", mounts); err != nil {
		t.Fatal(err)
	}
	err := gateVolumes("erase", "disk4", mounts)
	if err == nil || !strings.Contains(err.Error(), "unmountDisk disk4") {
		t.Fatalf("%v", err)
	}
}
