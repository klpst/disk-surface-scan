package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseSudoOwner(t *testing.T) {
	uid, gid, ok := parseSudoOwner(0, "501", "20")
	if !ok || uid != 501 || gid != 20 {
		t.Fatalf("%d %d %v", uid, gid, ok)
	}
	if _, _, ok := parseSudoOwner(501, "501", "20"); ok {
		t.Fatal("a non-root run must not chown")
	}
	if _, _, ok := parseSudoOwner(0, "", "20"); ok {
		t.Fatal("missing SUDO_UID")
	}
	if _, _, ok := parseSudoOwner(0, "nope", "20"); ok {
		t.Fatal("bad uid")
	}
}

func TestSummaryUsesAbsoluteReportPaths(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.img")
	if err := os.WriteFile(path, bytesRepeat(64*1024), 0o600); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(dir, "reports")
	stdio, stdout, stderr := testIO("")
	code := Run([]string{
		"read", "--device", path, "--block-size", "4KiB", "--output", outDir,
		"--quiet", "--slow-ms", "100000",
	}, stdio)
	if code != 0 {
		t.Fatalf("code %d\n%s", code, stderr.String())
	}
	absDir, err := filepath.Abs(outDir)
	if err != nil {
		t.Fatal(err)
	}
	text := stdout.String()
	if !strings.Contains(text, "HTML: "+absDir+string(os.PathSeparator)) {
		t.Fatalf("HTML path is not absolute:\n%s", text)
	}
	if !strings.Contains(text, "CSV:  "+absDir+string(os.PathSeparator)) {
		t.Fatalf("CSV path is not absolute:\n%s", text)
	}
	if !strings.Contains(text, "SMART: does not apply") {
		t.Fatalf("missing SMART summary:\n%s", text)
	}
}

func TestLiveRedrawNeedsBothTerminals(t *testing.T) {
	if liveRedraw(&strings.Builder{}, os.Stderr) {
		t.Fatal("a non-file stdout must not enable the live redraw")
	}
	if liveRedraw(os.Stdout, &strings.Builder{}) {
		t.Fatal("a non-file stderr must not enable the live redraw")
	}
}

func bytesRepeat(n int) []byte {
	return make([]byte, n)
}
