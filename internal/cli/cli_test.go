package cli

import (
	"bytes"
	"encoding/csv"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/klpst/disk-surface-scan/internal/diskutil"
	"github.com/klpst/disk-surface-scan/internal/pattern"
)

func testIO(in string) (Stdio, *bytes.Buffer, *bytes.Buffer) {
	var out, err bytes.Buffer
	var reader *bytes.Reader
	if in == "" {
		reader = bytes.NewReader(nil)
	} else {
		reader = bytes.NewReader([]byte(in))
	}
	return Stdio{In: reader, Out: &out, Err: &err}, &out, &err
}

func TestHelpAndVersion(t *testing.T) {
	stdio, out, err := testIO("")
	if code := Run(nil, stdio); code != 0 {
		t.Fatalf("help %d %s", code, err.String())
	}
	if !strings.Contains(out.String(), "butterfly") || !strings.Contains(out.String(), "--allow-system-disk") {
		t.Fatalf("help:\n%s", out.String())
	}
	stdio, out, err = testIO("")
	if code := Run([]string{"version"}, stdio); code != 0 {
		t.Fatal(err.String())
	}
	if !strings.Contains(out.String(), "0.2.2") {
		t.Fatalf("version %s", out.String())
	}
	stdio, _, err = testIO("")
	if code := Run([]string{"nope"}, stdio); code != 2 {
		t.Fatalf("code %d", code)
	}
	if !strings.Contains(err.String(), "unknown command") {
		t.Fatal(err.String())
	}
}

func TestListOffMacOS(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("diskutil is available on macOS")
	}
	stdio, _, errBuf := testIO("")
	code := Run([]string{"list"}, stdio)
	if code == 0 {
		t.Fatal("list succeeded without macOS diskutil")
	}
	if !strings.Contains(errBuf.String(), "diskutil") && !strings.Contains(errBuf.String(), "macOS") {
		t.Fatalf("stderr %s", errBuf.String())
	}
}

func TestRefuseSystemDisk(t *testing.T) {
	cat := &diskutil.Catalog{
		BootDetectionComplete: true,
		BootIDs:               map[string]bool{"disk0": true, "disk3": true},
		Disks: []diskutil.Disk{
			{ID: "disk0", Model: "APPLE SSD", Internal: true, System: true, Boot: true, Where: "internal", RawNode: "/dev/rdisk0", Node: "/dev/disk0", Size: 1000, BlockSize: 4096},
			{ID: "disk2", Model: "HGST HTS725050A7E630", Where: "external", Protocol: "USB", RawNode: "/dev/rdisk2", Node: "/dev/disk2", Size: 500, BlockSize: 512, Mounts: []string{"/Volumes/OLDHDD"}},
		},
	}
	if _, err := resolveDisk("disk0", cat, false); err == nil {
		t.Fatal("internal disk was accepted")
	}
	if _, err := resolveDisk("disk0", cat, true); err != nil {
		t.Fatal(err)
	}
	ext, err := resolveDisk("disk2", cat, false)
	if err != nil {
		t.Fatal(err)
	}
	if ext.OpenPath != "/dev/rdisk2" || ext.Confirm != "disk2" {
		t.Fatalf("%+v", ext)
	}
	if err := diskutil.EraseBlocked(ext.ID, ext.Mounts); err == nil {
		t.Fatal("mounted disk should refuse erase")
	}
	if runtime.GOOS != "darwin" {
		stdio, _, errBuf := testIO("")
		if code := Run([]string{"read", "--device", "disk2", "--dry-run"}, stdio); code == 0 {
			t.Fatal("disk2 should not resolve off macOS")
		}
		if !strings.Contains(errBuf.String(), "macOS") {
			t.Fatal(errBuf.String())
		}
	}
	stdio, _, errBuf := testIO("")
	if code := Run([]string{"read", "--device", "disk2s1"}, stdio); code != 2 || !strings.Contains(errBuf.String(), "partition") {
		t.Fatalf("code %d %s", code, errBuf.String())
	}
}

func TestReadFileReport(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.img")
	payload := bytes.Repeat([]byte{0xab}, 64*1024)
	if err := os.WriteFile(path, payload, 0o600); err != nil {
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
	text := stdout.String()
	if !strings.Contains(text, "HTML:") || !strings.Contains(text, "errors 0") {
		t.Fatalf("summary:\n%s", text)
	}
	htmlPath, csvPath := reportPaths(t, outDir)
	html, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatal(err)
	}
	page := string(html)
	if strings.Contains(page, "http://") || strings.Contains(page, "https://") {
		t.Fatal("external URL in report")
	}
	for _, needle := range []string{"<svg", "Linear read", "regular file", "page cache", "SMART does not apply"} {
		if !strings.Contains(page, needle) {
			t.Fatalf("html missing %q", needle)
		}
	}
	rows := readCSV(t, csvPath)
	if len(rows) != 16 { // 64 KiB / 4 KiB
		t.Fatalf("csv rows %d", len(rows))
	}
	if rows[0][0] != "read" || rows[15][3] == rows[0][3] {
		t.Fatalf("first/last %+v %+v", rows[0], rows[15])
	}
}

func TestButterflyFileOrder(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bf.img")
	if err := os.WriteFile(path, bytes.Repeat([]byte{1}, 6*512), 0o600); err != nil {
		t.Fatal(err)
	}
	stdio, _, stderr := testIO("")
	code := Run([]string{"butterfly", path, "--block-size", "512", "--output", dir, "--quiet", "--smart=false"}, stdio)
	if code != 0 {
		t.Fatal(stderr.String())
	}
	_, csvPath := reportPaths(t, dir)
	rows := readCSV(t, csvPath)
	// spatial block column is index 2. Butterfly of 6 is 0,5,1,4,2,3.
	var got []string
	for _, r := range rows {
		got = append(got, r[2])
	}
	want := []string{"0", "5", "1", "4", "2", "3"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("order %v", got)
	}
}

func TestEraseRequiresConfirmAndVerify(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wipe.img")
	original := bytes.Repeat([]byte{0x11}, 16*1024)
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	stdio, _, stderr := testIO("")
	code := Run([]string{"erase", "--device", path, "--block-size", "4KiB", "--output", dir, "--quiet"}, stdio)
	if code == 0 {
		t.Fatal("erase without confirmation succeeded")
	}
	if !strings.Contains(stderr.String(), "confirmation") {
		t.Fatal(stderr.String())
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, original) {
		t.Fatal("file changed without confirmation")
	}

	stdio, _, stderr = testIO("")
	code = Run([]string{"erase", "--device", path, "--confirm", "nope", "--block-size", "4KiB", "--quiet", "--output", dir}, stdio)
	if code == 0 {
		t.Fatal("wrong confirmation succeeded")
	}
	got, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, original) {
		t.Fatal("file changed after a mismatched confirmation")
	}

	stdio, _, stderr = testIO("")
	code = Run([]string{"erase", "--device", path, "--dry-run", "--block-size", "4KiB"}, stdio)
	if code != 0 {
		t.Fatal(stderr.String())
	}
	got, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, original) {
		t.Fatal("dry run wrote the file")
	}

	stdio, stdout, stderr := testIO("")
	code = Run([]string{
		"erase", "--device", path, "--confirm", path, "--verify",
		"--block-size", "4KiB", "--output", dir, "--quiet", "--smart=false",
	}, stdio)
	if code != 0 {
		t.Fatalf("erase %d\n%s\n%s", code, stderr.String(), stdout.String())
	}
	if !strings.Contains(stdout.String(), "0 mismatches") {
		t.Fatalf("summary:\n%s", stdout.String())
	}
	got, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(original) {
		t.Fatalf("size changed %d", len(got))
	}
	if bytes.Equal(got, original) {
		t.Fatal("erase did not change the file")
	}
	const block = 4096
	for i := 0; i < len(got)/block; i++ {
		lba := uint64(i * block / 512)
		if err := pattern.Check(got[i*block:(i+1)*block], lba, uint64(i)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFileNamedLikeADisk(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "disk2"), bytes.Repeat([]byte{2}, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
	stdio, stdout, stderr := testIO("")
	// A regular file whose name is a disk id is a file, not diskutil's disk2.
	code := Run([]string{"read", "--device", "disk2", "--block-size", "512", "--blocks", "1", "--output", dir, "--quiet", "--smart=false"}, stdio)
	if code != 0 {
		t.Fatal(stderr.String())
	}
	if !strings.Contains(stdout.String(), "HTML:") {
		t.Fatal(stdout.String())
	}
}

func reportPaths(t *testing.T, dir string) (string, string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var htmlPath, csvPath string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		p := filepath.Join(dir, e.Name())
		switch {
		case strings.HasSuffix(e.Name(), ".html"):
			htmlPath = p
		case strings.HasSuffix(e.Name(), ".csv"):
			csvPath = p
		}
	}
	if htmlPath == "" || csvPath == "" {
		t.Fatalf("missing report in %s", dir)
	}
	return htmlPath, csvPath
}

func readCSV(t *testing.T, path string) [][]string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r := csv.NewReader(f)
	recs, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) < 2 {
		t.Fatalf("csv too short: %v", recs)
	}
	return recs[1:]
}
