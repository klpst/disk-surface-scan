package device

import (
	"bytes"
	"os"
	"path/filepath"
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
