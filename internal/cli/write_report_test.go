package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/klpst/disk-surface-scan/internal/diskutil"
	"github.com/klpst/disk-surface-scan/internal/media"
	"github.com/klpst/disk-surface-scan/internal/report"
	"github.com/klpst/disk-surface-scan/internal/scan"
	"github.com/klpst/disk-surface-scan/internal/writefile"
)

func TestWriteFileReportFromChunks(t *testing.T) {
	chunks := make([]writefile.Chunk, 32)
	for i := range chunks {
		chunks[i] = writefile.Chunk{
			Offset:  int64(i+1) << 20,
			Bytes:   1 << 20,
			Latency: 1700 * time.Microsecond,
			MBs:     600,
		}
	}
	res := writefile.Result{
		Bytes:        32 << 20,
		BurstMBs:     601.7,
		SustainedMBs: 609.1,
		Elapsed:      time.Second,
		Chunks:       chunks,
		Points:       []scan.Point{{LBA: 1 << 20, MBs: 600}},
	}
	disk := &diskutil.Disk{
		Model:       "300 NVMe 512",
		SolidState:  "SSD",
		MediaHow:    "model",
		MediaDetail: "model name contains nvme",
		Protocol:    "USB",
		Where:       "external",
		Node:        "/dev/disk4",
		RawNode:     "/dev/rdisk4",
	}
	det := media.ApplyFlag("auto", mediaFromDisk(*disk))
	opts := scanOpts{
		path:       "/Volumes/Backup",
		blockBytes: 1 << 20,
		slow:       50 * time.Millisecond,
	}
	in := writeReportInput(opts, res, det, disk, time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC), nil)
	if in.Counts.Total() != 32 || in.OKBytes != 32<<20 || in.AvgMBs < 30 || in.Min <= 0 || in.Max <= 0 {
		t.Fatalf("counts %d bytes %d avg %.1f min %s max %s", in.Counts.Total(), in.OKBytes, in.AvgMBs, in.Min, in.Max)
	}
	if !in.HasPct || in.P50 <= 0 || in.SlowMS != 5 || in.MediaKind != "ssd" || !in.HideMap {
		t.Fatalf("%+v", in.SlowMS)
	}
	if strings.Contains(in.MediaLine, "not identified") || strings.Contains(in.MediaLine, "hard-disk") {
		t.Fatal(in.MediaLine)
	}
	var b strings.Builder
	if err := report.Render(&b, in); err != nil {
		t.Fatal(err)
	}
	html := b.String()
	for _, needle := range []string{
		"Blocks</span><b>32</b>",
		"300 NVMe 512",
		"model name contains nvme",
		"at least 5",
		"&lt;0.5",
		"&lt;2",
		"No cache drop was seen within",
		"USB bridge",
	} {
		if !strings.Contains(html, needle) {
			t.Fatalf("missing %q", needle)
		}
	}
	for _, absent := range []string{"Block map", "No map.", "0.000–0.000", "at least 0 ms", "not identified"} {
		if strings.Contains(html, absent) {
			t.Fatalf("report still contains %q", absent)
		}
	}
	dir := t.TempDir()
	csvPath := filepath.Join(dir, "w.csv")
	if err := writeSpeedCSV(csvPath, chunks); err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(csvPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(text), "offset,mb_s,latency_ms\n") || !strings.Contains(string(text), ",1.700\n") {
		t.Fatalf("csv:\n%s", text)
	}
}

func TestWriteFileCommandPopulatesReport(t *testing.T) {
	dir := t.TempDir()
	htmlPath := filepath.Join(dir, "out.html")
	stdio, out, errb := testIO("")
	code := Run([]string{
		"write-file",
		"--path", dir,
		"--size", "1MiB",
		"--block-size", "256KiB",
		"--allow-system-disk",
		"--media", "ssd",
		"--output", htmlPath,
	}, stdio)
	if code != 0 {
		t.Fatalf("code %d\n%s\n%s", code, out.String(), errb.String())
	}
	html, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(html)
	if strings.Contains(text, "Blocks</span><b>0</b>") || strings.Contains(text, "Block map") || strings.Contains(text, "0.000–0.000") {
		t.Fatalf("empty report:\n%s", text)
	}
	if !strings.Contains(text, "at least 5") || !strings.Contains(text, "&lt;0.5") {
		t.Fatal("ssd scale or slow threshold missing")
	}
	csv, err := os.ReadFile(strings.TrimSuffix(htmlPath, ".html") + ".csv")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(csv), "offset,mb_s,latency_ms\n") {
		t.Fatalf("csv header: %s", csv)
	}
	lines := strings.Split(strings.TrimSpace(string(csv)), "\n")
	if len(lines) != 5 {
		t.Fatalf("want 4 chunks, got %d\n%s", len(lines)-1, csv)
	}
	if !strings.Contains(out.String(), "No cache drop was seen within") && !strings.Contains(out.String(), "Speed dropped at") {
		t.Fatalf("summary:\n%s", out.String())
	}
}
