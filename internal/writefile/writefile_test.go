package writefile

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/klpst/disk-surface-scan/internal/scan"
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
	if res.Bytes != 256*1024 || len(res.Points) == 0 {
		t.Fatalf("%+v", res)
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

func TestSpeedsFindDrop(t *testing.T) {
	var points []scan.Point
	for i := 0; i < 20; i++ {
		points = append(points, scan.Point{LBA: uint64((i + 1) * 1000), MBs: 400})
	}
	for i := 0; i < 20; i++ {
		points = append(points, scan.Point{LBA: uint64((21 + i) * 1000), MBs: 80})
	}
	burst, sustained, dropAt, dropped := speeds(points)
	if !dropped || burst < 300 || sustained > 120 || dropAt == 0 {
		t.Fatalf("burst %.1f sustained %.1f drop %d dropped %v", burst, sustained, dropAt, dropped)
	}
}
