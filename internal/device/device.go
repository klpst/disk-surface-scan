// Package device opens a file or a raw disk and turns caching off where the
// operating system allows it. Timings are only meaningful when a read is not
// satisfied from RAM.
package device

import (
	"fmt"
	"io"
	"os"
	"sync"
	"unsafe"
)

// Handle is one open target. It is safe to Abort from another goroutine while
// ReadAt or WriteAt is blocked; that is how a timeout or Ctrl+C unsticks a
// command that the kernel will not interrupt on its own.
type Handle struct {
	mu        sync.Mutex
	file      *os.File
	Path      string
	Size      int64
	BlockSize int64 // logical block size from the disk ioctl, or 0 if unknown
	NoCache   bool
	CacheNote string
	IsDevice  bool
	write     bool
	syncer    *Syncer
}

// Open opens path for reading, or for reading and writing when write is set.
// It never creates or truncates the file. Writing a disk image and writing a
// raw disk use the same call, and O_TRUNC on a raw disk would be catastrophic.
func Open(path string, write bool) (*Handle, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	f, nocache, note, err := openFile(path, write, fi)
	if err != nil {
		return nil, err
	}
	geo, err := sizeOf(f, fi)
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	h := &Handle{
		file:      f,
		Path:      path,
		Size:      geo.Bytes,
		BlockSize: geo.BlockSize,
		NoCache:   nocache,
		CacheNote: note,
		IsDevice:  fi.Mode()&os.ModeDevice != 0,
		write:     write,
	}
	// Probe once. A raw USB disk often rejects F_FULLFSYNC and fsync with
	// ENOTTY; that is not a reason to fail every block.
	if write {
		h.syncer = NewSyncer(f)
	}
	return h, nil
}

// FlushNote is set when this device cannot flush to media. It is empty when
// a flush command worked, or when the handle was opened read-only.
func (h *Handle) FlushNote() string {
	if h == nil || h.syncer == nil {
		return ""
	}
	return h.syncer.Note()
}

// ReadAt reads len(p) bytes at off. On Linux it asks the kernel to drop any
// cached pages for that range first. On macOS the descriptor was opened with
// F_NOCACHE, so the read should reach the device.
func (h *Handle) ReadAt(p []byte, off int64) (int, error) {
	f := h.snapshot()
	if f == nil {
		return 0, fmt.Errorf("device is not open")
	}
	prepareRange(f, off, len(p))
	return f.ReadAt(p, off)
}

// WriteAt writes p at off and asks the kernel to flush it to the media before
// returning, so the timed interval includes the disk and not only a write-back
// cache. The erase path fills the pattern before calling WriteAt.
func (h *Handle) WriteAt(p []byte, off int64) (int, error) {
	if h == nil || !h.write {
		return 0, fmt.Errorf("device is open read-only")
	}
	f := h.snapshot()
	if f == nil {
		return 0, fmt.Errorf("device is not open")
	}
	n, err := f.WriteAt(p, off)
	if err != nil {
		return n, err
	}
	if n != len(p) {
		return n, io.ErrShortWrite
	}
	if h.syncer != nil {
		if err := h.syncer.Sync(f); err != nil {
			return n, err
		}
	}
	return n, nil
}

// Reopen replaces the descriptor after a failed I/O. Some USB bridges leave
// the file descriptor unusable once a sector returns an error.
func (h *Handle) Reopen() error {
	if h == nil {
		return fmt.Errorf("device is not open")
	}
	h.mu.Lock()
	old := h.file
	h.file = nil
	h.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	fi, err := os.Stat(h.Path)
	if err != nil {
		return err
	}
	f, nocache, note, err := openFile(h.Path, h.write, fi)
	if err != nil {
		return err
	}
	h.mu.Lock()
	h.file = f
	h.NoCache = nocache
	h.CacheNote = note
	h.mu.Unlock()
	return nil
}

// Abort closes the descriptor so a stuck ReadAt or WriteAt returns.
// The caller must Reopen before the next I/O.
func (h *Handle) Abort() error {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	f := h.file
	h.file = nil
	h.mu.Unlock()
	if f == nil {
		return nil
	}
	return f.Close()
}

// Close closes the descriptor.
func (h *Handle) Close() error {
	return h.Abort()
}

func (h *Handle) snapshot() *os.File {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.file
}

func sizeOf(f *os.File, fi os.FileInfo) (Geometry, error) {
	if fi.Mode().IsRegular() {
		return pickGeometry(true, fi.Size(), Geometry{}, errNoGeometry, 0, nil)
	}
	ioctlGeo, ioctlErr := ioctlGeometry(int(f.Fd()))
	var seekN int64
	var seekErr error
	// Seek is only the fallback. On macOS, SeekEnd on /dev/rdiskN returns 0,
	// which is not a size, so a successful ioctl must win before we look.
	if ioctlErr != nil || ioctlGeo.Bytes <= 0 {
		seekN, seekErr = seekSize(f)
	}
	return pickGeometry(false, 0, ioctlGeo, ioctlErr, seekN, seekErr)
}

func seekSize(f *os.File) (int64, error) {
	n, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return 0, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}
	return n, nil
}

// Aligned returns a size-byte slice whose address is a multiple of 4096.
// Raw disk I/O and O_DIRECT reject buffers that are not aligned.
func Aligned(size int) []byte {
	if size <= 0 {
		return nil
	}
	const align = 4096
	raw := make([]byte, size+align)
	addr := uintptr(unsafe.Pointer(&raw[0]))
	off := int((align - (addr % align)) % align)
	return raw[off : off+size : off+size]
}
