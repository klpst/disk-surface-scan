package scan

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/klpst/disk-surface-scan/internal/buckets"
	"github.com/klpst/disk-surface-scan/internal/device"
	"github.com/klpst/disk-surface-scan/internal/pattern"
)

func TestEraseVerifyWhenFlushReturnsENOTTY(t *testing.T) {
	var calls atomic.Int32
	restore := device.SetFlushHook(func(*os.File) error {
		calls.Add(1)
		return syscall.ENOTTY
	})
	defer restore()

	const block = 4096
	const n = 2
	dir := t.TempDir()
	path := filepath.Join(dir, "disk.img")
	if err := os.WriteFile(path, make([]byte, n*block), 0o600); err != nil {
		t.Fatal(err)
	}
	h, err := device.Open(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if h.FlushNote() == "" {
		t.Fatal("missing flush note")
	}

	data, err := Run(context.Background(), h, testPlan(t, n*block, block), Config{
		Mode:    ModeErase,
		Verify:  true,
		Slow:    time.Hour,
		Timeout: time.Second,
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if data.Primary[buckets.Error] != 0 {
		t.Fatalf("errors %d, want 0", data.Primary[buckets.Error])
	}
	if data.Primary.Total() != uint64(n) || data.VerifyOK != uint64(n) || data.VerifyMismatch != 0 || data.VerifyIOErrors != 0 {
		t.Fatalf("primary %d verify ok %d mismatch %d io %d", data.Primary.Total(), data.VerifyOK, data.VerifyMismatch, data.VerifyIOErrors)
	}
	if calls.Load() != 1 {
		t.Fatalf("flush attempts %d, want 1", calls.Load())
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		lba := uint64(i * block / 512)
		if err := pattern.Check(got[i*block:(i+1)*block], lba, uint64(i)); err != nil {
			t.Fatal(err)
		}
	}
}
