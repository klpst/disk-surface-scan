package progress

import (
	"bytes"
	"strings"
	"testing"

	"github.com/klpst/disk-surface-scan/internal/buckets"
	"github.com/klpst/disk-surface-scan/internal/scan"
)

func TestFormatBuckets(t *testing.T) {
	var c buckets.Counts
	c[buckets.Under5] = 10
	c[buckets.Under20] = 2
	c[buckets.Error] = 1
	a, b := Format(scan.Snapshot{
		Phase: "read", Done: 13, Total: 100, LBA: 4096,
		Current: 80, Average: 90, ETA: 12,
		Counts: c,
	})
	if !strings.Contains(a, "13.0%") || !strings.Contains(a, "READ") || !strings.Contains(a, "80.0") {
		t.Fatalf("line1 %s", a)
	}
	for _, needle := range []string{"<5:10", "<20:2", "<50:0", "<150:0", "<500:0", ">500:0", "err:1"} {
		if !strings.Contains(b, needle) {
			t.Fatalf("line2 %s missing %s", b, needle)
		}
	}
}

func TestPrinterQuiet(t *testing.T) {
	var buf bytes.Buffer
	p := &Printer{Out: &buf, Quiet: true}
	p.Progress(scan.Snapshot{Done: 1, Total: 1})
	p.Event("error: boom")
	if buf.Len() != 0 {
		t.Fatalf("quiet printer wrote %q", buf.String())
	}
}
