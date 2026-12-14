package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/klpst/disk-surface-scan/internal/diskutil"
)

// target is one file image or one whole disk.
type target struct {
	Kind        string // "file" or "disk"
	Arg         string
	ID          string
	OpenPath    string
	Confirm     string
	Model       string
	Where       string
	Protocol    string
	Media       string
	Node        string
	RawNode     string
	Size        int64
	Sector      int
	Mounts      []string
	Warnings    []string
	MediaHow    string
	MediaDetail string
}

var partitionArg = regexp.MustCompile(`^(?:/dev/)?(?:r)?(disk[0-9]+)s[0-9]+$`)

func resolve(arg string, allowSystem bool) (target, error) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return target{}, &exitError{code: 2, msg: "missing --device. Pass a whole disk such as disk2, or a regular file to try the tool safely."}
	}
	if m := partitionArg.FindStringSubmatch(arg); m != nil {
		return target{}, &exitError{code: 2, msg: fmt.Sprintf("%s is a partition. Pass the whole disk %s.", arg, m[1])}
	}
	if id, ok := diskutil.ParseDiskArg(arg); ok {
		if fi, err := os.Stat(arg); err == nil && fi.Mode().IsRegular() && !strings.HasPrefix(arg, "/dev/") {
			return fileTarget(arg, fi), nil
		}
		if runtime.GOOS != "darwin" {
			return target{}, &exitError{code: 2, msg: fmt.Sprintf("%s is a macOS disk identifier. On this system pass a regular file or a raw disk image.", arg)}
		}
		cat, err := diskutil.List()
		if err != nil {
			return target{}, err
		}
		return resolveDisk(id, cat, allowSystem)
	}
	fi, err := os.Stat(arg)
	if err != nil {
		return target{}, fmt.Errorf("%s: %w", arg, err)
	}
	if !fi.Mode().IsRegular() {
		return target{}, &exitError{code: 2, msg: fmt.Sprintf("%s is not a regular file. Pass a disk image, or on macOS a whole disk such as disk2.", arg)}
	}
	return fileTarget(arg, fi), nil
}

func resolveDisk(id string, cat *diskutil.Catalog, allowSystem bool) (target, error) {
	if cat == nil {
		return target{}, &exitError{code: 2, msg: "diskutil returned no disk list"}
	}
	d, ok := cat.Find(id)
	if !ok {
		return target{}, &exitError{code: 2, msg: fmt.Sprintf("%s was not found by diskutil. Run: disk-surface-scan list", id)}
	}
	if err := diskutil.RefuseReason(d, cat.BootDetectionComplete, allowSystem); err != nil {
		return target{}, &exitError{code: 2, msg: err.Error()}
	}
	t := target{
		Kind:        "disk",
		Arg:         id,
		ID:          d.ID,
		OpenPath:    d.RawNode,
		Confirm:     d.ID,
		Model:       d.Model,
		Where:       d.Where,
		Protocol:    d.Protocol,
		Media:       d.SolidState,
		MediaHow:    d.MediaHow,
		MediaDetail: d.MediaDetail,
		Node:        d.Node,
		RawNode:     d.RawNode,
		Size:        d.Size,
		Sector:      int(d.BlockSize),
		Mounts:      append([]string(nil), d.Mounts...),
	}
	if len(d.Mounts) > 0 {
		t.Warnings = append(t.Warnings, fmt.Sprintf("%s is mounted (%s). A read is allowed, but the filesystem may be writing at the same time. Erase is refused until the disk is unmounted.", d.ID, strings.Join(d.Mounts, ", ")))
	}
	return t, nil
}

func fileTarget(arg string, fi os.FileInfo) target {
	name := filepath.Base(arg)
	if name == "." || name == string(filepath.Separator) || name == "" {
		name = "image"
	}
	return target{
		Kind:     "file",
		Arg:      arg,
		ID:       name,
		OpenPath: arg,
		Confirm:  arg,
		Model:    "regular file",
		Where:    "file",
		Size:     fi.Size(),
		Sector:   512,
		Warnings: []string{"This target is a regular file or disk image, not a physical disk."},
	}
}
