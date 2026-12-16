// Package writefile writes a temporary file on a mounted volume and deletes it.
// It never opens a raw disk. The writes do add wear on an SSD.
package writefile

import (
	"context"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/klpst/disk-surface-scan/internal/device"
	"github.com/klpst/disk-surface-scan/internal/human"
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
	OnWarn      func(string)
}

// Chunk is one sequential write, including a periodic fsync when that write
// was the one that flushed.
type Chunk struct {
	Offset  int64 // bytes written at the end of this chunk
	Bytes   int
	Latency time.Duration
	MBs     float64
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
	FlushNote    string
	Chunks       []Chunk
	Points       []scan.Point
	Elapsed      time.Duration
	Deleted      bool
}

// NoDropNote is the summary when the run stayed flat. N is the bytes written.
func NoDropNote(bytes int64) string {
	return fmt.Sprintf("No cache drop was seen within %s. The cache may be larger than the test, or the USB bridge may cap speed below the NAND's sustained rate.", human.FormatIEC(bytes))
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
	syncer := device.NewSyncer(f)
	flushNote := syncer.Note()
	if flushNote != "" && opts.OnWarn != nil {
		opts.OnWarn(flushNote)
	}
	buf := device.Aligned(opts.Block)
	for i := range buf {
		buf[i] = 0x5a
	}
	start := time.Now()
	var written int64
	var chunks []Chunk
	sinceSync := 0
	for written < opts.Size {
		if err := ctx.Err(); err != nil {
			return pack(path, written, note, flushNote, chunks, time.Since(start), true), err
		}
		n := opts.Block
		if int64(n) > opts.Size-written {
			n = int(opts.Size - written)
		}
		t0 := time.Now()
		if _, err := f.Write(buf[:n]); err != nil {
			return pack(path, written, note, flushNote, chunks, time.Since(start), false), err
		}
		written += int64(n)
		sinceSync += n
		if sinceSync >= 32<<20 || written == opts.Size {
			if err := syncer.Sync(f); err != nil {
				return pack(path, written, note, syncer.Note(), chunks, time.Since(start), false), err
			}
			if flushNote == "" && syncer.Note() != "" {
				flushNote = syncer.Note()
				if opts.OnWarn != nil {
					opts.OnWarn(flushNote)
				}
			}
			sinceSync = 0
		}
		dt := time.Since(t0)
		mbps := 0.0
		if dt > 0 {
			mbps = float64(n) / dt.Seconds() / 1e6
		}
		chunks = append(chunks, Chunk{Offset: written, Bytes: n, Latency: dt, MBs: mbps})
		if opts.OnProgress != nil {
			opts.OnProgress(written, opts.Size, mbps)
		}
	}
	remove()
	return pack(path, written, note, flushNote, chunks, time.Since(start), deleted), nil
}

func pack(path string, written int64, note, flushNote string, chunks []Chunk, elapsed time.Duration, deleted bool) Result {
	burst, sustained, dropAt, dropped := speeds(chunks)
	return Result{
		Path:         path,
		Bytes:        written,
		BurstMBs:     burst,
		SustainedMBs: sustained,
		DropAt:       dropAt,
		Dropped:      dropped,
		CacheNote:    note,
		FlushNote:    flushNote,
		Chunks:       chunks,
		Points:       downsampleChunks(chunks, 400),
		Elapsed:      elapsed,
		Deleted:      deleted,
	}
}

// speeds reports a cache drop only when the speed stays at least 25% below
// the burst median across a window of several hundred MB (scaled down on a
// short run) and the rest of the file stays that low. The first chunks are
// warm-up. One slow sample, such as a flush, is not a cliff.
func speeds(chunks []Chunk) (burst, sustained float64, dropAt int64, dropped bool) {
	if len(chunks) == 0 {
		return 0, 0, 0, false
	}
	warm := warmUpCount(len(chunks))
	if warm >= len(chunks) {
		warm = 0
	}
	rest := chunks[warm:]
	if len(rest) < 4 {
		a := rate(chunks)
		return a, a, 0, false
	}
	burstN := burstCount(len(rest))
	burst = medianMBs(rest[:burstN])
	if burst <= 0 {
		a := rate(rest)
		return a, a, 0, false
	}
	window := windowBytesOf(chunks)
	threshold := burst * 0.75
	for i := burstN; i < len(rest); i++ {
		_, mbps, ok := windowRate(rest, i, window)
		if !ok {
			break
		}
		if mbps > threshold {
			continue
		}
		tail := rate(rest[i:])
		if tail <= threshold && rest[i].Offset > 0 {
			return burst, tail, rest[i].Offset, true
		}
	}
	return burst, rate(rest), 0, false
}

func warmUpCount(n int) int {
	if n < 16 {
		return 0
	}
	w := n / 20
	if w < 1 {
		w = 1
	}
	if w > 8 {
		w = 8
	}
	return w
}

func burstCount(n int) int {
	b := n / 10
	if b < 8 {
		b = 8
	}
	if b > n/2 {
		b = n / 2
	}
	if b < 1 {
		b = 1
	}
	return b
}

func windowBytesOf(chunks []Chunk) int64 {
	var total, one int64
	for _, c := range chunks {
		total += int64(c.Bytes)
		if one == 0 {
			one = int64(c.Bytes)
		}
	}
	want := int64(512 << 20)
	if quarter := total / 4; quarter > 0 && quarter < want {
		want = quarter
	}
	if floor := one * 8; floor > want {
		want = floor
	}
	if half := total / 2; half > 0 && want > half {
		want = half
	}
	if want < one && one > 0 {
		want = one
	}
	return want
}

func windowRate(chunks []Chunk, start int, windowBytes int64) (end int, mbps float64, ok bool) {
	var bytes int64
	var dt time.Duration
	i := start
	for i < len(chunks) && bytes < windowBytes {
		bytes += int64(chunks[i].Bytes)
		dt += chunks[i].Latency
		i++
	}
	if bytes < windowBytes || dt <= 0 {
		return i, 0, false
	}
	return i, float64(bytes) / dt.Seconds() / 1e6, true
}

func rate(chunks []Chunk) float64 {
	var bytes int64
	var dt time.Duration
	for _, c := range chunks {
		if c.Latency <= 0 || c.Bytes <= 0 {
			continue
		}
		bytes += int64(c.Bytes)
		dt += c.Latency
	}
	if dt <= 0 {
		return 0
	}
	return float64(bytes) / dt.Seconds() / 1e6
}

func medianMBs(chunks []Chunk) float64 {
	xs := make([]float64, 0, len(chunks))
	for _, c := range chunks {
		if c.MBs > 0 {
			xs = append(xs, c.MBs)
		}
	}
	if len(xs) == 0 {
		return 0
	}
	sort.Float64s(xs)
	n := len(xs)
	if n%2 == 1 {
		return xs[n/2]
	}
	return (xs[n/2-1] + xs[n/2]) / 2
}

func downsampleChunks(chunks []Chunk, max int) []scan.Point {
	points := make([]scan.Point, len(chunks))
	for i, c := range chunks {
		points[i] = scan.Point{LBA: uint64(c.Offset), MBs: c.MBs}
	}
	return downsample(points, max)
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
