//go:build darwin

package diskutil

import (
	"fmt"
	"os/exec"
)

// execCommand is replaced by tests on darwin. Production uses exec.Command.
var execCommand = exec.Command

// List runs diskutil and returns whole disks. It is macOS-only.
func List() (*Catalog, error) {
	listXML, err := run("list", "-plist")
	if err != nil {
		return nil, err
	}
	parsed, err := Parse(listXML)
	if err != nil {
		return nil, fmt.Errorf("parse diskutil list: %w", err)
	}
	ids := parsed.StringList("WholeDisks")
	if len(ids) == 0 {
		ids = parsed.StringList("AllDisks")
	}
	infos := make(map[string][]byte, len(ids))
	for _, id := range ids {
		info, err := run("info", "-plist", id)
		if err != nil {
			continue
		}
		infos[id] = info
	}
	root, err := run("info", "-plist", "/")
	if err != nil {
		// Fail closed later: BootDetectionComplete stays false.
		root = nil
	}
	return BuildCatalog(listXML, infos, root)
}

// LiveMounts re-reads mount points immediately before an erase.
func LiveMounts(id string) ([]string, error) {
	listXML, err := run("list", "-plist")
	if err != nil {
		return nil, err
	}
	return MountsFromList(listXML, id)
}

// DiskForMount resolves a mounted directory to the whole disk behind it.
func DiskForMount(path string) (Disk, error) {
	vol, err := run("info", "-plist", path)
	if err != nil {
		return Disk{}, err
	}
	return DiskFromVolume(vol, func(id string) ([]byte, error) {
		return run("info", "-plist", id)
	})
}

func run(args ...string) ([]byte, error) {
	cmd := execCommand("diskutil", args...)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("diskutil %s: %w", joinArgs(args), err)
	}
	return out, nil
}

func joinArgs(args []string) string {
	if len(args) == 0 {
		return ""
	}
	s := args[0]
	for _, a := range args[1:] {
		s += " " + a
	}
	return s
}
