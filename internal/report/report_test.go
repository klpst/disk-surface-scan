package report

import (
	"strings"
	"testing"
	"time"

	"github.com/klpst/disk-surface-scan/internal/buckets"
	"github.com/klpst/disk-surface-scan/internal/scan"
)

func TestInterpretThresholds(t *testing.T) {
	var healthy buckets.Counts
	for i := 0; i < 1000; i++ {
		healthy.Add(buckets.Under5)
	}
	text := strings.Join(Interpret(healthy, 128*1024, nil, ""), " ")
	if !strings.Contains(text, "healthy") {
		t.Fatalf("healthy: %s", text)
	}
	if !strings.Contains(text, "exclusive") {
		t.Fatalf("missing exclusive-range note: %s", text)
	}

	var bad buckets.Counts
	for i := 0; i < 100; i++ {
		bad.Add(buckets.Over500)
	}
	bad.Add(buckets.Error)
	text = strings.Join(Interpret(bad, 128*1024, nil, ""), " ")
	if !strings.Contains(text, "dying") || !strings.Contains(text, "unreadable") {
		t.Fatalf("bad: %s", text)
	}

	// Exactly the <50 bucket is under the 50 ms line, so AtLeast(50) ignores it.
	var mid buckets.Counts
	for i := 0; i < 1000; i++ {
		mid.Add(buckets.Under50)
	}
	if mid.AtLeast(50) != 0 {
		t.Fatal("under 50 counted as >= 50")
	}
}

func TestHTMLOfflineAndEscaped(t *testing.T) {
	var counts buckets.Counts
	counts.Add(buckets.Under5)
	counts.Add(buckets.Under150)
	counts.Add(buckets.Error)
	in := Input{
		Version:    "0.1.0",
		Generated:  time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC),
		Mode:       "Linear read",
		Target:     "disk2",
		Model:      `HGST <script>alert(1)</script>`,
		Size:       500107862016,
		Where:      "external",
		Protocol:   "USB",
		Media:      "HDD",
		Node:       "/dev/disk2",
		RawNode:    "/dev/rdisk2",
		CacheNote:  "F_NOCACHE is on",
		BlockBytes: 128 * 1024,
		BlockCount: 3,
		Counts:     counts,
		SlowMS:     50,
		Slow: []scan.Result{{
			Phase:   "read",
			LBA:     2048,
			Offset:  1048576,
			Length:  131072,
			Latency: 80 * time.Millisecond,
			MBs:     1.6,
			Bucket:  buckets.Under150,
			Status:  "ok",
		}},
		Points: []scan.Point{
			{LBA: 0, MBs: 120, Worst: buckets.Under5},
			{LBA: 100000, MBs: 40, Worst: buckets.Under150},
		},
		Cells: []scan.Cell{
			{Worst: buckets.Under5, StartLBA: 0, EndLBA: 255, Blocks: 1},
			{Worst: buckets.Error, StartLBA: 256, EndLBA: 511, Blocks: 1},
		},
		MapCols:    2,
		MapRows:    1,
		OKBytes:    131072,
		AvgMBs:     80,
		Elapsed:    2 * time.Second,
		SmartTitle: "SMART unavailable",
		SmartText:  "smartctl is not installed",
		Warnings:   []string{"mounted at /Volumes/OLD"},
		Params:     []KV{{Key: "Block size", Value: "128 KiB"}},
	}
	var b strings.Builder
	if err := Render(&b, in); err != nil {
		t.Fatal(err)
	}
	html := b.String()
	for _, needle := range []string{
		"Linear read", "HGST", "/dev/rdisk2", "<svg", "F_NOCACHE",
		"smartctl is not installed", "mounted at /Volumes/OLD",
		"&lt;5", "&gt;500", "80.000", "2,048",
	} {
		if !strings.Contains(html, needle) {
			t.Fatalf("missing %q", needle)
		}
	}
	if strings.Contains(html, "http://") || strings.Contains(html, "https://") || strings.Contains(html, "cdn") {
		t.Fatal("report references an external resource")
	}
	if strings.Contains(html, "<script>alert") {
		t.Fatal("model was not escaped")
	}
	if !strings.Contains(html, "&lt;script&gt;") {
		t.Fatal("expected escaped script tag")
	}
}

func TestCSV(t *testing.T) {
	var b strings.Builder
	w, err := NewCSV(&b, buckets.Scale{})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Write(scan.Result{
		Phase: "read", Seq: 1, Spatial: 4, LBA: 99, Offset: 512, Length: 4096,
		Latency: 1500 * time.Microsecond, MBs: 2.5, Bucket: buckets.Under5,
		Status: "ok", Retries: 0,
	}); err != nil {
		t.Fatal(err)
	}
	if err := w.Write(scan.Result{
		Phase: "read", LBA: 100, Bucket: buckets.Error, Status: "error",
		Error: "input/output error\nnext",
	}); err != nil {
		t.Fatal(err)
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	text := b.String()
	if !strings.HasPrefix(text, "phase,seq,block,lba,offset,bytes,latency_ms,mb_s,bucket,status,retries,error\n") {
		t.Fatalf("header: %s", text)
	}
	if !strings.Contains(text, "100,0,0,0.000,0.000,error,error") || !strings.Contains(text, "input/output error next") {
		t.Fatalf("rows:\n%s", text)
	}
	if strings.Contains(text, "error\nnext") {
		t.Fatal("newline leaked into the CSV")
	}
	if !strings.Contains(text, "<5") {
		t.Fatalf("hdd scale missing: %s", text)
	}
}

func TestCSVUsesReportScale(t *testing.T) {
	var b strings.Builder
	w, err := NewCSV(&b, buckets.SSD())
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Write(scan.Result{Bucket: buckets.Under5, Status: "ok"}); err != nil {
		t.Fatal(err)
	}
	if err := w.Write(scan.Result{Bucket: buckets.Under20, Status: "ok"}); err != nil {
		t.Fatal(err)
	}
	if err := w.Write(scan.Result{Bucket: buckets.Under50, Status: "ok"}); err != nil {
		t.Fatal(err)
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	text := b.String()
	for _, label := range []string{"<0.5", "<1", "<2"} {
		if !strings.Contains(text, label) {
			t.Fatalf("missing SSD label %q in %s", label, text)
		}
	}
	for _, hdd := range []string{",<5,", ",<20,", ",<50,"} {
		if strings.Contains(text, hdd) {
			t.Fatalf("HDD label %q in SSD csv: %s", hdd, text)
		}
	}
}

func TestHTMLHidesMapAndUsesSSDSlowLabel(t *testing.T) {
	var b strings.Builder
	err := Render(&b, Input{
		Mode:      "Temporary file write",
		Target:    "/Volumes/Backup",
		MediaKind: "ssd",
		HideMap:   true,
		UseNotes:  true,
		Notes:     []string{"No cache drop was seen within 16 GiB."},
		SlowMS:    5,
		Size:      16 << 30,
		OKBytes:   16 << 30,
		AvgMBs:    609,
		Min:       1500 * time.Microsecond,
		Max:       4 * time.Millisecond,
		Counts:    buckets.Counts{buckets.Under5: 4},
		Slow: []scan.Result{{
			Phase:   "write",
			LBA:     9999,
			Offset:  4096,
			Length:  1 << 20,
			Latency: 2 * time.Millisecond,
			MBs:     500,
			Bucket:  buckets.Under5,
			Status:  "ok",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	html := b.String()
	if strings.Contains(html, "Block map") || strings.Contains(html, "No map") {
		t.Fatal("write-file report still has a block map section")
	}
	if !strings.Contains(html, "at least 5") {
		t.Fatal("slow threshold missing")
	}
	idx := strings.Index(html, "9,999")
	if idx < 0 {
		t.Fatal("slow row missing")
	}
	rest := html[idx:]
	if len(rest) > 500 {
		rest = rest[:500]
	}
	if !strings.Contains(rest, "&lt;0.5") {
		t.Fatalf("slow row used the wrong scale: %s", rest)
	}
}

func TestInterpretSSDDoesNotTalkAboutInnerTracks(t *testing.T) {
	var c buckets.Counts
	for i := 0; i < 100; i++ {
		c.Add(buckets.Under5)
	}
	text := strings.Join(Interpret(c, 128*1024, nil, "ssd"), " ")
	if strings.Contains(text, "inner tracks") || strings.Contains(text, "hard disk at the default") {
		t.Fatalf("ssd text mentions a hard disk: %s", text)
	}
	if !strings.Contains(text, "flat") || !strings.Contains(text, "CrystalDiskInfo") {
		t.Fatalf("%s", text)
	}
}

func TestTrackEnds(t *testing.T) {
	points := make([]scan.Point, 30)
	for i := range points {
		points[i].MBs = 100
		points[i].LBA = uint64(i)
	}
	for i := 27; i < 30; i++ {
		points[i].MBs = 40
	}
	text := strings.Join(Interpret(buckets.Counts{}, 128*1024, points, ""), " ")
	// zero blocks short-circuits before the track note
	if !strings.Contains(text, "No blocks") {
		t.Fatal(text)
	}
	var c buckets.Counts
	for i := 0; i < 100; i++ {
		c.Add(buckets.Under5)
	}
	text = strings.Join(Interpret(c, 128*1024, points, ""), " ")
	if !strings.Contains(text, "inner tracks") && !strings.Contains(text, "falls") {
		t.Fatalf("expected an end-of-disk note: %s", text)
	}
}
