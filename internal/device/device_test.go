package device

import (
	"bytes"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"
	"unsafe"
)

func TestAligned(t *testing.T) {
	b := Aligned(128 * 1024)
	if len(b) != 128*1024 || cap(b) != 128*1024 {
		t.Fatalf("len %d cap %d", len(b), cap(b))
	}
	addr := uintptr(unsafe.Pointer(&b[0]))
	if addr%4096 != 0 {
		t.Fatalf("alignment %d", addr%4096)
	}
}

func TestFileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "disk.img")
	payload := bytes.Repeat([]byte{0x5a}, 8192)
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	h, err := Open(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if h.Size != 8192 {
		t.Fatalf("size %d", h.Size)
	}
	if h.IsDevice {
		t.Fatal("regular file reported as a device")
	}
	if h.CacheNote == "" {
		t.Fatal("missing cache note")
	}
	buf := Aligned(4096)
	n, err := h.ReadAt(buf, 0)
	if err != nil || n != 4096 {
		t.Fatalf("read %d %v", n, err)
	}
	if !bytes.Equal(buf, payload[:4096]) {
		t.Fatal("read data mismatch")
	}
	copy(buf, bytes.Repeat([]byte{0x11}, 4096))
	if _, err := h.WriteAt(buf, 4096); err != nil {
		t.Fatal(err)
	}
	if err := h.Reopen(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got[4096:], buf) {
		t.Fatal("write did not land")
	}
	if !bytes.Equal(got[:4096], payload[:4096]) {
		t.Fatal("write changed the first block")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != 8192 {
		t.Fatalf("size changed to %d", info.Size())
	}
}

func TestOpenMissing(t *testing.T) {
	if _, err := Open(filepath.Join(t.TempDir(), "nope"), false); err == nil {
		t.Fatal("expected error")
	}
}

func TestUnsupportedFlushIsNotAWriteError(t *testing.T) {
	for _, errno := range []error{syscall.ENOTTY, syscall.ENOTSUP, syscall.EINVAL} {
		t.Run(errno.Error(), func(t *testing.T) {
			var calls atomic.Int32
			restore := SetFlushHook(func(*os.File) error {
				calls.Add(1)
				return errno
			})
			defer restore()

			dir := t.TempDir()
			path := filepath.Join(dir, "disk.img")
			if err := os.WriteFile(path, make([]byte, 8192), 0o600); err != nil {
				t.Fatal(err)
			}
			h, err := Open(path, true)
			if err != nil {
				t.Fatal(err)
			}
			defer h.Close()
			if h.FlushNote() != flushUnsupportedNote {
				t.Fatalf("note %q", h.FlushNote())
			}
			buf := Aligned(4096)
			for i := range buf {
				buf[i] = 0xa5
			}
			for _, off := range []int64{0, 4096} {
				n, err := h.WriteAt(buf, off)
				if err != nil || n != len(buf) {
					t.Fatalf("write %d: %d %v", off, n, err)
				}
			}
			if calls.Load() != 1 {
				t.Fatalf("flush probed %d times, want 1", calls.Load())
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got[:4096], buf) || !bytes.Equal(got[4096:], buf) {
				t.Fatal("pwrite did not land")
			}
		})
	}
}

func TestFlushEIORemainsAnError(t *testing.T) {
	restore := SetFlushHook(func(*os.File) error { return syscall.EIO })
	defer restore()
	dir := t.TempDir()
	path := filepath.Join(dir, "disk.img")
	if err := os.WriteFile(path, make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	h, err := Open(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	buf := Aligned(4096)
	if _, err := h.WriteAt(buf, 0); err == nil {
		t.Fatal("EIO from flush was ignored")
	}
	if h.FlushNote() != "" {
		t.Fatalf("real flush error stored as unsupported: %s", h.FlushNote())
	}
}

func TestWriteErrorIsNotAFlushProblem(t *testing.T) {
	var calls atomic.Int32
	restore := SetFlushHook(func(*os.File) error {
		calls.Add(1)
		return syscall.ENOTTY
	})
	defer restore()
	dir := t.TempDir()
	path := filepath.Join(dir, "disk.img")
	if err := os.WriteFile(path, make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	h, err := Open(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	ro, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	old := h.file
	h.file = ro
	if old != nil {
		_ = old.Close()
	}
	buf := Aligned(4096)
	if _, err := h.WriteAt(buf, 0); err == nil {
		t.Fatal("failed pwrite was treated as success")
	}
}
