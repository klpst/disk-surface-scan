package diskutil

import (
	"fmt"
	"io"
	"strings"

	"github.com/klpst/disk-surface-scan/internal/human"
)

// WriteList prints whole disks in a stable column layout.
func WriteList(w io.Writer, cat *Catalog) {
	if cat == nil || len(cat.Disks) == 0 {
		fmt.Fprintln(w, "No whole disks reported by diskutil.")
		return
	}
	fmt.Fprintf(w, "%-8s  %-10s  %-10s  %-12s  %-6s  %-28s  %s\n",
		"IDENT", "SIZE", "WHERE", "PROTOCOL", "MEDIA", "MODEL", "NOTES")
	for _, d := range cat.Disks {
		size := human.FormatBytes(d.Size)
		model := d.Model
		if model == "" {
			model = "-"
		}
		proto := d.Protocol
		if proto == "" {
			proto = "-"
		}
		media := d.SolidState
		if media == "" {
			media = "-"
		}
		fmt.Fprintf(w, "%-8s  %-10s  %-10s  %-12s  %-6s  %-28s  %s\n",
			d.ID, size, d.Where, proto, media, trim(model, 28), notes(d))
		fmt.Fprintf(w, "          node %s   raw %s\n", d.Node, d.RawNode)
	}
	if !cat.BootDetectionComplete {
		fmt.Fprintln(w, "\nBoot disk was not identified. Scans of raw devices will be refused unless --allow-system-disk is set.")
	}
}

func notes(d Disk) string {
	var parts []string
	if d.Container {
		parts = append(parts, fmt.Sprintf("APFS container on %s; scan %s", storeList(d), scanTarget(d)))
	} else if d.DiskImage {
		parts = append(parts, "disk image")
	}
	if d.System {
		if d.Boot {
			parts = append(parts, "system/boot")
		} else {
			parts = append(parts, "system")
		}
	}
	if len(d.Mounts) > 0 {
		parts = append(parts, "mounted: "+strings.Join(d.Mounts, ", "))
	}
	if d.MediaHow == "model" && d.SolidState != "" {
		parts = append(parts, d.SolidState+" from model name")
	}
	if d.System {
		parts = append(parts, "scan requires --allow-system-disk")
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "; ")
}

func trim(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n <= 1 {
		return s[:n]
	}
	return s[:n-1] + "…"
}
