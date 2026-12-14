// Package writefile writes a temporary file on a mounted volume and deletes it.
// It never opens a raw disk. The writes do add wear on an SSD.
package writefile

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/klpst/disk-surface-scan/internal/device"
	"github.com/klpst/disk-surface-scan/internal/scan"
)

const (
	// DefaultSize is 16 GiB, enough to walk off an SLC cache on many SSDs.
	DefaultSize = 16 << 30
	// DefaultBlock is the sequential write size.
	DefaultBlock = 1 << 20
)

// Options is one write-file run.
type Options struct {
	Dir         string
	Size        int64
	Block       int
	AllowSystem bool
	OnProgress  func(done, total int64, mbps float64)
}

// Result is the burst, the sustained speed, and where the speed fell.
type Result struct {
	Path         string
	Bytes        int64
	BurstMBs     float64
	SustainedMBs float64
	DropAt       int64
	Dropped      bool
	CacheNote    string
	Points       []scan.Point
	Elapsed      time.Duration
	Deleted      bool
}

// Run writes opts.Size bytes and then deletes the file, including when ctx
// is cancelled. It refuses when free space is below size plus a 10% margin,
// and it refuses the system volume unless AllowSystem is set.
func Run(ctx context.Context, opts Options) (Result, error) {
	if opts.Size <= 0 {
		opts.Size = DefaultSize
	}
	if opts.Block <= 0 {
		opts.Block = DefaultBlock
	}
	if int64(opts.Block) > opts.Size {
		opts.Block = int(opts.Size)
	}
	info, err := os.Stat(opts.Dir)
	if err != nil {
		return Result{}, err
	}
	if !info.IsDir() {
		return Result{}, fmt.Errorf("%s is not a directory", opts.Dir)
	}
	free, err := freeBytes(opts.Dir)
	if err != nil {
		return Result{}, err
	}
	need := opts.Size + opts.Size/10
	if free < need {
		return Result{}, fmt.Errorf("need %d bytes free (%d plus a 10%% margin) but %s has %d", need, opts.Size, opts.Dir, free)
	}
	if !opts.AllowSystem {
		same, err := sameDevice(opts.Dir, "/")
		if err != nil {
			return Result{}, err
		}
		if same {
			return Result{}, fmt.Errorf("%s is on the system volume. Pass --allow-system-disk to write a test file there anyway", opts.Dir)
		}
	}
	f, err := os.CreateTemp(opts.Dir, "disk-surface-scan-write-*.dat")
	if err != nil {
		return Result{}, err
	}
	path := f.Name()
	deleted := false
	remove := func() {
		if deleted {
			return
		}
		_ = f.Close()
		if os.Remove(path) == nil {
			deleted = true
		}
	}
	defer remove()

	ok, note := device.DisableCache(f)
	_ = ok
	buf := device.Aligned(opts.Block)
	for i := range buf {
		buf[i] = 0x5a
	}
	start := time.Now()
	var written int64
	var points []scan.Point
	sinceSync := 0
	for written < opts.Size {
		if err := ctx.Err(); err != nil {
			return Result{Path: path, Bytes: written, CacheNote: note, Points: points, Deleted: true}, err
		}
		n := opts.Block
		if int64(n) > opts.Size-written {
			n = int(opts.Size - written)
		}
		t0 := time.Now()
		if _, err := f.Write(buf[:n]); err != nil {
			return Result{Path: path, Bytes: written, CacheNote: note, Points: points}, err
		}
		written += int64(n)
		sinceSync += n
		if sinceSync >= 32<<20 || written == opts.Size {
			if err := f.Sync(); err != nil {
				return Result{Path: path, Bytes: written, CacheNote: note, Points: points}, err
			}
			sinceSync = 0
		}
		dt := time.Since(t0)
		mbps := 0.0
		if dt > 0 {
			mbps = float64(n) / dt.Seconds() / 1e6
		}
		points = append(points, scan.Point{LBA: uint64(written), MBs: mbps})
		if opts.OnProgress != nil {
			opts.OnProgress(written, opts.Size, mbps)
		}
	}
	elapsed := time.Since(start)
	burst, sustained, dropAt, dropped := speeds(points)
	remove()
	return Result{
		Path:         path,
		Bytes:        written,
		BurstMBs:     burst,
		SustainedMBs: sustained,
		DropAt:       dropAt,
		Dropped:      dropped,
		CacheNote:    note,
		Points:       downsample(points, 400),
		Elapsed:      elapsed,
		Deleted:      deleted,
	}, nil
}

func speeds(points []scan.Point) (burst, sustained float64, dropAt int64, dropped bool) {
	if len(points) == 0 {
		return 0, 0, 0, false
	}
	head := len(points) / 10
	if head < 1 {
		head = 1
	}
	burst = avg(points[:head])
	if burst <= 0 {
		return avg(points), avg(points), 0, false
	}
	for i := head; i < len(points)-1; i++ {
		if points[i].MBs < burst*0.6 && points[i+1].MBs < burst*0.7 {
			return burst, avg(points[i:]), int64(points[i].LBA), true
		}
	}
	return burst, avg(points), 0, false
}

func avg(points []scan.Point) float64 {
	if len(points) == 0 {
		return 0
	}
	var s float64
	var n int
	for _, p := range points {
		if p.MBs <= 0 {
			continue
		}
		s += p.MBs
		n++
	}
	if n == 0 {
		return 0
	}
	return s / float64(n)
}

func downsample(points []scan.Point, max int) []scan.Point {
	if len(points) <= max || max < 1 {
		return points
	}
	out := make([]scan.Point, 0, max)
	step := float64(len(points)) / float64(max)
	for i := 0; i < max; i++ {
		out = append(out, points[int(float64(i)*step)])
	}
	return out
}
