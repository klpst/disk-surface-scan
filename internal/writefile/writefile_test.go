package writefile

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/klpst/disk-surface-scan/internal/device"
)

func TestWriteFileDeletes(t *testing.T) {
	dir := t.TempDir()
	res, err := Run(context.Background(), Options{
		Dir:         dir,
		Size:        256 * 1024,
		Block:       64 * 1024,
		AllowSystem: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Deleted {
		t.Fatal("file was not deleted")
	}
	if _, err := os.Stat(res.Path); !os.IsNotExist(err) {
		t.Fatalf("temp file still present: %v", err)
	}
	if res.Bytes != 256*1024 || len(res.Points) == 0 || len(res.Chunks) != 4 {
		t.Fatalf("%+v", res)
	}
	for _, c := range res.Chunks {
		if c.Latency <= 0 || c.Bytes <= 0 {
			t.Fatalf("chunk missing latency: %+v", c)
		}
	}
}

func TestWriteFileCancelDeletes(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res, err := Run(ctx, Options{
		Dir:         dir,
		Size:        1 << 20,
		Block:       64 * 1024,
		AllowSystem: true,
	})
	if err == nil {
		t.Fatal("expected cancel")
	}
	if res.Path != "" {
		if _, statErr := os.Stat(res.Path); !os.IsNotExist(statErr) {
			t.Fatalf("left %s: %v", res.Path, statErr)
		}
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "disk-surface-scan-write-*"))
	if len(matches) != 0 {
		t.Fatalf("leftover %v", matches)
	}
}

func TestWriteFileUnsupportedFlushContinues(t *testing.T) {
	restore := device.SetFlushHook(func(*os.File) error { return syscall.ENOTTY })
	defer restore()
	dir := t.TempDir()
	var warned string
	res, err := Run(context.Background(), Options{
		Dir:         dir,
		Size:        256 * 1024,
		Block:       64 * 1024,
		AllowSystem: true,
		OnWarn: func(msg string) {
			warned = msg
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Deleted || res.Bytes != 256*1024 {
		t.Fatalf("%+v", res)
	}
	if res.FlushNote == "" || warned != res.FlushNote {
		t.Fatalf("note %q warned %q", res.FlushNote, warned)
	}
}

func TestWriteFileRefusesTightSpace(t *testing.T) {
	dir := t.TempDir()
	_, err := Run(context.Background(), Options{
		Dir:         dir,
		Size:        1 << 62,
		Block:       4096,
		AllowSystem: true,
	})
	if err == nil {
		t.Fatal("expected free-space refusal")
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "disk-surface-scan-write-*"))
	if len(matches) != 0 {
		t.Fatalf("created a file anyway: %v", matches)
	}
}

func TestSpeedsFlatCurveIsNotADrop(t *testing.T) {
	// First chunk is warm-up. The rest stays inside a few percent of 610 MB/s,
	// which is what a USB bridge looks like when it never leaves its cache.
	chunks := []Chunk{chunkMB(1<<20, 281)}
	for i := 1; i < 64; i++ {
		mbps := 595.0
		if i%2 == 0 {
			mbps = 635
		}
		chunks = append(chunks, chunkMB(int64(i+1)<<20, mbps))
	}
	burst, sustained, dropAt, dropped := speeds(chunks)
	if dropped || dropAt != 0 {
		t.Fatalf("flat curve reported a drop at %d (burst %.1f sustained %.1f)", dropAt, burst, sustained)
	}
	if burst < 590 || burst > 640 || sustained < 580 || sustained > 650 {
		t.Fatalf("burst %.1f sustained %.1f", burst, sustained)
	}
}

func TestSpeedsIsolatedDipIsNotADrop(t *testing.T) {
	chunks := make([]Chunk, 256)
	for i := range chunks {
		mbps := 610.0
		if i == 120 {
			mbps = 80
		}
		chunks[i] = chunkMB(int64(i+1)<<20, mbps)
	}
	_, _, dropAt, dropped := speeds(chunks)
	if dropped || dropAt != 0 {
		t.Fatalf("one slow chunk was treated as a cache cliff at %d", dropAt)
	}
}

func TestSpeedsFindDrop(t *testing.T) {
	var chunks []Chunk
	for i := 0; i < 80; i++ {
		chunks = append(chunks, chunkMB(int64(i+1)<<20, 1000))
	}
	for i := 80; i < 160; i++ {
		chunks = append(chunks, chunkMB(int64(i+1)<<20, 200))
	}
	burst, sustained, dropAt, dropped := speeds(chunks)
	if !dropped || burst < 800 || sustained > burst*0.75 || dropAt == 0 {
		t.Fatalf("burst %.1f sustained %.1f drop %d dropped %v", burst, sustained, dropAt, dropped)
	}
	// The cliff starts at 80 MiB. The window may notice it a little earlier.
	if dropAt < 40<<20 || dropAt > 100<<20 {
		t.Fatalf("drop offset %d is not near the cliff", dropAt)
	}
}

func chunkMB(offset int64, mbps float64) Chunk {
	const bytes = 1 << 20
	sec := float64(bytes) / (mbps * 1e6)
	return Chunk{
		Offset:  offset,
		Bytes:   bytes,
		MBs:     mbps,
		Latency: time.Duration(sec * float64(time.Second)),
	}
}
