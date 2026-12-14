package device

import (
	"errors"
	"fmt"
)

// Geometry is the media size in bytes and, when the kernel reported one, the
// logical block size. BlockSize is 0 when it is unknown.
type Geometry struct {
	Bytes     int64
	BlockSize int64
}

// errNoGeometry means this platform has no disk-size ioctl, or the call failed.
var errNoGeometry = errors.New("no disk geometry")

// pickGeometry chooses a size for a file or a device.
//
// A regular file uses the file size from stat. A device prefers the ioctl
// result. Seek is the last fallback, and a seek that reports 0 bytes is not a
// size: on macOS, seeking to the end of /dev/rdiskN returns 0.
func pickGeometry(isRegular bool, fileSize int64, ioctl Geometry, ioctlErr error, seekBytes int64, seekErr error) (Geometry, error) {
	if isRegular {
		return Geometry{Bytes: fileSize}, nil
	}
	if ioctlErr == nil && ioctl.Bytes > 0 {
		return ioctl, nil
	}
	if seekErr != nil {
		if ioctlErr != nil {
			return Geometry{}, fmt.Errorf("determine device size: ioctl: %v; seek: %w", ioctlErr, seekErr)
		}
		return Geometry{}, fmt.Errorf("determine device size: %w", seekErr)
	}
	if seekBytes < 0 {
		seekBytes = 0
	}
	g := Geometry{Bytes: seekBytes}
	// A 0-byte seek still keeps a block size the ioctl managed to return.
	if ioctl.BlockSize > 0 {
		g.BlockSize = ioctl.BlockSize
	}
	return g, nil
}
