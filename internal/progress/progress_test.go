package progress

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"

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

func TestRedrawClearsBothLinesInPlace(t *testing.T) {
	var buf bytes.Buffer
	p := &Printer{Out: &buf, TTY: true, Width: 195}
	first := scan.Snapshot{Phase: "read", Done: 10, Total: 10, Counts: buckets.Counts{10}}
	second := scan.Snapshot{Phase: "read", Done: 20, Total: 20, Counts: buckets.Counts{20}}
	p.Progress(first)
	p.Progress(second)
	p.Finish()
	out := buf.String()
	clear := EraseSequence(2)
	if clear != "\r\033[2K\033[1A\r\033[2K" {
		t.Fatalf("erase sequence %q", clear)
	}
	if !strings.Contains(out, clear) {
		t.Fatalf("redraw did not clear both lines from column 0:\n%q", out)
	}
	// The old sequence moved up twice from the second line and never
	// returned to column 0, so each refresh left the buckets line behind.
	if strings.Contains(out, "\033[A\033[2K\033[A") {
		t.Fatalf("redraw still uses the broken cursor sequence:\n%q", out)
	}
	if strings.Count(out, "buckets") != 2 {
		t.Fatalf("expected one buckets line per draw, got %d\n%q", strings.Count(out, "buckets"), out)
	}
	if !strings.HasSuffix(out, "\n") {
		t.Fatalf("finish must leave the cursor on a clean line, got %q", out)
	}
	_, secondBuckets := Format(second)
	if !strings.Contains(out, secondBuckets+"\r\n") && !strings.Contains(out, secondBuckets+"\n") {
		t.Fatalf("final buckets line is not followed by a clean newline:\n%q", out)
	}
}

func TestNoRedrawWhenNotATTY(t *testing.T) {
	var buf bytes.Buffer
	p := &Printer{Out: &buf, TTY: false}
	p.Progress(scan.Snapshot{Phase: "read", Done: 1, Total: 1})
	p.Finish()
	if strings.Contains(buf.String(), "\033") {
		t.Fatalf("non-TTY progress wrote cursor controls: %q", buf.String())
	}
	if !strings.HasSuffix(buf.String(), "\n") {
		t.Fatalf("log line %q", buf.String())
	}
}

func TestFitStaysInsideTheTerminal(t *testing.T) {
	long := strings.Repeat("x", 200)
	got := fit(long, 195)
	if utf8.RuneCountInString(got) != 194 {
		t.Fatalf("len %d", utf8.RuneCountInString(got))
	}
}
