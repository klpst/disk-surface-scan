package cli

import (
	"errors"

	"github.com/klpst/disk-surface-scan/internal/device"
	"github.com/klpst/disk-surface-scan/internal/diskutil"
	"github.com/klpst/disk-surface-scan/internal/scan"
)

// errNoBytes is returned when neither diskutil nor the device ioctl knows a size.
var errNoBytes = errors.New("device has no bytes to scan")

// chooseScanGeometry picks the byte count and sector size for a plan.
//
// reportedBytes and reportedSector come from diskutil (or from stat, for a
// file). userSector is non-zero only when --sector-size was set. measured
// comes from the open device: the disk ioctl, or seek as a last resort.
//
// A measured size of 0 is not a size. macOS lseek on /dev/rdiskN returns 0,
// and that must not replace the diskutil size or be passed to layout.Build.
func chooseScanGeometry(reportedBytes int64, reportedSector, userSector int, measured device.Geometry) (bytes int64, sector int, err error) {
	sector = userSector
	if sector == 0 {
		sector = usableSector(measured.BlockSize)
	}
	if sector == 0 {
		sector = reportedSector
	}
	if sector == 0 {
		sector = 512
	}
	if measured.Bytes > 0 {
		bytes = measured.Bytes
	} else {
		bytes = reportedBytes
	}
	if bytes <= 0 {
		return 0, 0, errNoBytes
	}
	return bytes, sector, nil
}

// sizeChanged reports a real disagreement between the size known before open
// and the size measured from the device. Zero is never a change.
func sizeChanged(reported, measured int64) bool {
	return measured > 0 && measured != reported
}

// gateVolumes blocks erase while a volume is mounted. Read and butterfly do
// not write, so a mounted volume (including a backup volume on the same disk)
// is not a reason to refuse them.
func gateVolumes(mode, id string, mounts []string) error {
	if mode != scan.ModeErase {
		return nil
	}
	return diskutil.EraseBlocked(id, mounts)
}

func usableSector(n int64) int {
	if n < 512 || n > int64(^uint(0)>>1) {
		return 0
	}
	s := int(n)
	if s&(s-1) != 0 {
		return 0
	}
	return s
}
