// Package cli is the disk-surface-scan command.
package cli

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/klpst/disk-surface-scan/internal/buckets"
	"github.com/klpst/disk-surface-scan/internal/device"
	"github.com/klpst/disk-surface-scan/internal/diskutil"
	"github.com/klpst/disk-surface-scan/internal/human"
	"github.com/klpst/disk-surface-scan/internal/layout"
	"github.com/klpst/disk-surface-scan/internal/media"
	"github.com/klpst/disk-surface-scan/internal/progress"
	"github.com/klpst/disk-surface-scan/internal/report"
	"github.com/klpst/disk-surface-scan/internal/scan"
	"github.com/klpst/disk-surface-scan/internal/smart"
	"github.com/klpst/disk-surface-scan/internal/term"
)

// Version is stamped by the Homebrew formula via -X. The default matches the
// release this tree is written for.
var Version = "0.2.2"

// Stdio is the process standard streams. Tests pass buffers.
type Stdio struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

type exitError struct {
	code int
	msg  string
}

func (e *exitError) Error() string { return e.msg }

// Run executes one invocation and returns the process exit code.
func Run(args []string, stdio Stdio) int {
	if stdio.In == nil {
		stdio.In = os.Stdin
	}
	if stdio.Out == nil {
		stdio.Out = os.Stdout
	}
	if stdio.Err == nil {
		stdio.Err = os.Stderr
	}
	err := dispatch(args, stdio)
	if err == nil {
		return 0
	}
	var ex *exitError
	if errors.As(err, &ex) {
		if ex.msg != "" {
			fmt.Fprintf(stdio.Err, "disk-surface-scan: %s\n", ex.msg)
		}
		return ex.code
	}
	fmt.Fprintf(stdio.Err, "disk-surface-scan: %s\n", err)
	return 1
}

func dispatch(args []string, stdio Stdio) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(stdio.Out, helpText)
		return nil
	}
	switch args[0] {
	case "version", "--version", "-V":
		fmt.Fprintf(stdio.Out, "disk-surface-scan %s\n", Version)
		return nil
	case "list":
		return cmdList(stdio)
	case "read", "butterfly", "erase", "random":
		return cmdScan(args[0], args[1:], stdio)
	case "write-file":
		return cmdWriteFile(args[1:], stdio)
	default:
		return &exitError{code: 2, msg: fmt.Sprintf("unknown command %q\n\n%s", args[0], helpText)}
	}
}

func cmdList(stdio Stdio) error {
	cat, err := diskutil.List()
	if err != nil {
		return err
	}
	diskutil.WriteList(stdio.Out, cat)
	return nil
}

func cmdScan(mode string, args []string, stdio Stdio) error {
	opts, err := parseScanFlags(mode, args, stdio.Err)
	if err != nil {
		return err
	}
	if opts.verify && mode != scan.ModeErase {
		return &exitError{code: 2, msg: "--verify is only valid with erase"}
	}
	tgt, err := resolve(opts.device, opts.allowSystem)
	if err != nil {
		return err
	}
	sector := opts.sector
	if sector == 0 {
		sector = tgt.Sector
	}
	if sector == 0 {
		sector = 512
	}
	size, err := knownSize(tgt)
	if err != nil {
		return err
	}
	plan, err := layout.Build(layout.Request{
		DeviceBytes: size,
		SectorSize:  sector,
		BlockBytes:  opts.blockBytes,
		StartLBA:    opts.startLBA,
		SizeBytes:   opts.sizeBytes,
		MaxBlocks:   opts.blocks,
	})
	if err != nil {
		return &exitError{code: 2, msg: err.Error()}
	}
	if err := gateVolumes(mode, tgt.ID, tgt.Mounts); err != nil {
		return &exitError{code: 2, msg: err.Error()}
	}
	// Read and butterfly stay read-only and are allowed while volumes are
	// mounted. Only erase re-checks diskutil, because the disk can be
	// mounted while the confirmation prompt is still waiting.
	if mode == scan.ModeErase && tgt.Kind == "disk" && !opts.dryRun {
		mounts, err := diskutil.LiveMounts(tgt.ID)
		if err != nil {
			return err
		}
		if err := gateVolumes(mode, tgt.ID, mounts); err != nil {
			return &exitError{code: 2, msg: err.Error()}
		}
	}
	if opts.dryRun {
		fmt.Fprintf(stdio.Out, "dry run: %s %s\n", mode, tgt.OpenPath)
		fmt.Fprintf(stdio.Out, "  blocks: %d   LBA %d through %d   %s   block %s   sector %d\n",
			plan.BlockCount, plan.StartLBA, plan.LastLBA(), human.FormatBytes(plan.RegionBytes),
			human.FormatIEC(int64(plan.BlockBytes)), plan.SectorSize)
		if mode == scan.ModeErase {
			fmt.Fprintf(stdio.Out, "  erase would overwrite this range. Confirmation required: %s\n", tgt.Confirm)
		}
		for _, w := range tgt.Warnings {
			fmt.Fprintf(stdio.Out, "  note: %s\n", w)
		}
		fmt.Fprintln(stdio.Out, "  no data was read or written")
		return nil
	}
	if mode == scan.ModeErase {
		writeEraseWarning(stdio.Err, tgt, plan)
		if err := confirmErase(opts.confirm, tgt.Confirm, stdio); err != nil {
			return err
		}
		// The disk can be mounted while the prompt is waiting.
		if tgt.Kind == "disk" {
			mounts, err := diskutil.LiveMounts(tgt.ID)
			if err != nil {
				return err
			}
			if err := diskutil.EraseBlocked(tgt.ID, mounts); err != nil {
				return &exitError{code: 2, msg: err.Error()}
			}
		}
	}
	if err := checkRoot(tgt); err != nil {
		return err
	}

	write := mode == scan.ModeErase
	h, err := device.Open(tgt.OpenPath, write)
	if err != nil {
		return fmt.Errorf("open %s: %w", tgt.OpenPath, err)
	}
	defer h.Close()
	if note := h.FlushNote(); note != "" {
		fmt.Fprintf(stdio.Err, "warning: %s\n", note)
		tgt.Warnings = append(tgt.Warnings, note)
	}
	newSize, newSector, err := chooseScanGeometry(size, sector, opts.sector, device.Geometry{
		Bytes:     h.Size,
		BlockSize: h.BlockSize,
	})
	if err != nil {
		return &exitError{code: 2, msg: err.Error()}
	}
	if write && sizeChanged(size, h.Size) {
		return &exitError{code: 1, msg: fmt.Sprintf("size of %s changed from %d to %d bytes after confirmation; nothing further was planned", tgt.OpenPath, size, h.Size)}
	}
	if newSize != size || newSector != sector {
		plan, err = layout.Build(layout.Request{
			DeviceBytes: newSize,
			SectorSize:  newSector,
			BlockBytes:  opts.blockBytes,
			StartLBA:    opts.startLBA,
			SizeBytes:   opts.sizeBytes,
			MaxBlocks:   opts.blocks,
		})
		if err != nil {
			return &exitError{code: 2, msg: err.Error()}
		}
		size = newSize
		sector = newSector
	}

	when := time.Now()
	htmlPath, csvPath, createdDirs, err := outputPaths(opts.output, tgt.ID, mode, when)
	if err != nil {
		return err
	}
	defer releaseToInvoker(append(createdDirs, htmlPath, csvPath)...)
	csvFile, err := os.Create(csvPath)
	if err != nil {
		return err
	}
	csvW, err := report.NewCSV(csvFile, buckets.HDD())
	if err != nil {
		_ = csvFile.Close()
		return err
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sig := make(chan os.Signal, 2)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sig)
	go func() {
		select {
		case <-sig:
			cancel()
		case <-ctx.Done():
			return
		}
		select {
		case <-sig:
			os.Exit(130)
		case <-ctx.Done():
			return
		}
	}()

	pr := &progress.Printer{
		Out:   stdio.Err,
		TTY:   liveRedraw(stdio.Out, stdio.Err),
		Quiet: opts.quiet,
		Fd:    writerFd(stdio.Err),
		UseFd: true,
	}
	var pause scan.Pauser
	if !opts.quiet && isTerm(stdio.In) && isTerm(stdio.Err) {
		p := progress.NewPause()
		pause = p
		go func() {
			<-ctx.Done()
			p.Broadcast()
		}()
		go func() {
			sc := bufio.NewScanner(stdio.In)
			for sc.Scan() {
				if strings.TrimSpace(sc.Text()) == "p" {
					if p.Toggle() {
						pr.Event("paused; press p then Enter to resume")
					} else {
						pr.Event("resumed")
					}
				}
			}
		}()
		fmt.Fprintln(stdio.Err, "Press p then Enter to pause or resume. Ctrl+C stops and writes a partial report.")
	}

	det := media.ApplyFlag(opts.media, mediaFromTarget(tgt))
	if !opts.slowGiven && det.Kind == media.SSD {
		opts.slow = 5 * time.Millisecond
	}
	if mode == scan.ModeRandom && !opts.seedGiven {
		opts.seed = newSeed()
	}
	scale := buckets.HDD()
	if det.Kind == media.SSD {
		scale = buckets.SSD()
	}
	csvW.Use(scale)
	started := time.Now()
	data, scanErr := scan.Run(ctx, h, plan, scan.Config{
		Mode:       mode,
		Slow:       opts.slow,
		Retries:    opts.retries,
		Timeout:    opts.timeout,
		Verify:     opts.verify,
		Scale:      scale,
		Samples:    opts.samples,
		Seed:       opts.seed,
		QueueDepth: opts.queueDepth,
		OnEvent:    func(msg string) { pr.Event(msg) },
		OnProgress: func(s scan.Snapshot) { pr.Progress(s) },
	}, pause, func(r scan.Result) error {
		return csvW.Write(r)
	})
	pr.Finish()
	finished := time.Now()
	if err := csvW.Flush(); err != nil {
		_ = csvFile.Close()
		return err
	}
	if err := csvFile.Close(); err != nil {
		return err
	}

	if det.Kind == "" && data.LatExact {
		if measured, ok := media.FromLatency(data.Latencies); ok {
			det = measured
			data.Primary = rebucket(data.Latencies, int(data.Primary[buckets.Error]), buckets.SSD())
		}
	}
	partial := scanErr != nil
	reason := ""
	if errors.Is(scanErr, scan.ErrInterrupted) {
		reason = "The scan was interrupted. Counts and the CSV cover only the blocks that finished."
	} else if scanErr != nil {
		reason = scanErr.Error()
	}

	smartSection := smart.Skip("SMART was not requested.", "SMART: not requested.")
	switch {
	case !opts.smart:
		smartSection = smart.Skip("SMART was turned off with --smart=false.", "SMART: turned off.")
	case tgt.Kind == "file":
		smartSection = smart.Skip("SMART does not apply to a regular file. On a real disk, macOS usually cannot read SMART over USB without a third-party driver.", "SMART: does not apply to a regular file.")
	case partial && errors.Is(scanErr, scan.ErrInterrupted):
		smartSection = smart.Skip("SMART was not collected because the scan was interrupted.", "SMART: not collected.")
	default:
		smartSection = smart.Collect(tgt.Node, tgt.RawNode)
	}

	avg := 0.0
	if data.OKTime > 0 {
		avg = float64(data.OKBytes) / data.OKTime.Seconds() / 1e6
	}
	in := report.Input{
		Version:       Version,
		Generated:     finished,
		Partial:       partial,
		PartialReason: reason,
		Mode:          modeTitle(mode),
		Target:        tgt.OpenPath,
		Model:         tgt.Model,
		Size:          size,
		Where:         tgt.Where,
		Protocol:      tgt.Protocol,
		Media:         tgt.Media,
		Node:          tgt.Node,
		RawNode:       tgt.RawNode,
		CacheNote:     h.CacheNote,
		Params:        paramList(mode, plan, opts),
		Counts:        data.Primary,
		Verify:        data.Verify,
		DidVerify:     mode == scan.ModeErase && opts.verify,
		SlowMS:        float64(opts.slow) / float64(time.Millisecond),
		Slow:          data.Slow,
		SlowOmitted:   data.SlowOmitted,
		Points:        data.Points,
		Cells:         data.Cells,
		MapCols:       data.MapCols,
		MapRows:       data.MapRows,
		Warnings:      tgt.Warnings,
		SmartTitle:    smartSection.Title,
		SmartText:     smartSection.Text,
		OKBytes:       data.OKBytes,
		AvgMBs:        avg,
		Min:           data.Min,
		Max:           data.Max,
		Elapsed:       finished.Sub(started),
		BlockBytes:    plan.BlockBytes,
		BlockCount:    plan.BlockCount,
		MediaKind:     det.Kind,
		MediaLine:     mediaLine(det),
		HasPct:        len(data.Pct) == 5,
		IOPS:          data.IOPS,
		WallMBs:       data.WallMBs,
		Scatter:       data.Scatter,
	}
	if len(data.Pct) == 5 {
		in.P50, in.P90, in.P99, in.P999 = data.Pct[0], data.Pct[1], data.Pct[2], data.Pct[3]
		in.Max = data.Pct[4]
	}
	in.Params = append(in.Params, report.KV{Key: "Media", Value: mediaLine(det)})
	if mode == scan.ModeRandom {
		in.Params = append(in.Params,
			report.KV{Key: "Samples", Value: fmt.Sprintf("%d", data.Primary.Total())},
			report.KV{Key: "Seed", Value: fmt.Sprintf("%d", opts.seed)},
			report.KV{Key: "Queue depth", Value: fmt.Sprintf("%d", opts.queueDepth)},
		)
	}
	if err := report.WriteFile(htmlPath, in); err != nil {
		return err
	}
	writeSummary(stdio.Out, data, finished.Sub(started), htmlPath, csvPath, partial, smartSection.Summary, mediaLine(det))
	if errors.Is(scanErr, scan.ErrInterrupted) {
		return &exitError{code: 130, msg: "interrupted; partial report written to " + htmlPath}
	}
	if scanErr != nil {
		return &exitError{code: 1, msg: scanErr.Error() + "\npartial report written to " + htmlPath}
	}
	return nil
}

func knownSize(t target) (int64, error) {
	if t.Kind == "file" {
		fi, err := os.Stat(t.OpenPath)
		if err != nil {
			return 0, err
		}
		if fi.Size() <= 0 {
			return 0, &exitError{code: 2, msg: t.OpenPath + " is empty"}
		}
		return fi.Size(), nil
	}
	if t.Size <= 0 {
		return 0, &exitError{code: 2, msg: fmt.Sprintf("diskutil did not report a size for %s", t.ID)}
	}
	return t.Size, nil
}

func checkRoot(t target) error {
	if t.Kind != "disk" {
		return nil
	}
	if os.Geteuid() == 0 {
		return nil
	}
	return &exitError{code: 1, msg: fmt.Sprintf(
		"opening %s needs root, otherwise macOS will not let the scan time the disk itself.\nRun the same command with sudo, for example:\n  sudo disk-surface-scan read --device %s",
		t.OpenPath, t.ID)}
}

func writeEraseWarning(w io.Writer, t target, plan layout.Plan) {
	what := t.OpenPath
	if t.Model != "" && t.Kind == "disk" {
		what = fmt.Sprintf("%s (%s, %s)", t.ID, t.Model, human.FormatBytes(t.Size))
	}
	fmt.Fprintf(w, "\nWARNING: erase writes every selected block. The previous contents of this range cannot be recovered.\nTarget: %s\nRange: LBA %d through %d (%d blocks, %s).\n\n",
		what, plan.StartLBA, plan.LastLBA(), plan.BlockCount, human.FormatBytes(plan.RegionBytes))
}

func confirmErase(flag, expect string, stdio Stdio) error {
	got := strings.TrimSpace(flag)
	if got == "" {
		if !isTerm(stdio.In) {
			return &exitError{code: 2, msg: fmt.Sprintf("erase needs an explicit confirmation and this is not a terminal. Nothing was written.\nRe-run with --confirm %s only if you intend to overwrite that target.", expect)}
		}
		fmt.Fprintf(stdio.Err, "Type %s to erase this range: ", expect)
		sc := bufio.NewScanner(stdio.In)
		if !sc.Scan() {
			return &exitError{code: 2, msg: "confirmation was not read. Nothing was written."}
		}
		got = strings.TrimSpace(sc.Text())
	}
	if got != expect {
		return &exitError{code: 2, msg: fmt.Sprintf("confirmation %q did not match %q. Nothing was written.", got, expect)}
	}
	return nil
}

func outputPaths(output, name, mode string, when time.Time) (string, string, []string, error) {
	if strings.TrimSpace(output) == "" {
		output = "."
	}
	var dir string
	var htmlPath, csvPath string
	lower := strings.ToLower(output)
	if strings.HasSuffix(lower, ".html") {
		htmlPath = output
		csvPath = strings.TrimSuffix(output, filepath.Ext(output)) + ".csv"
		dir = filepath.Dir(htmlPath)
	} else {
		dir = output
		base := fmt.Sprintf("%s-%s-%s", safeName(name), mode, when.UTC().Format("20060102T150405Z"))
		htmlPath = filepath.Join(dir, base+".html")
		csvPath = filepath.Join(dir, base+".csv")
	}
	created := missingDirs(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", nil, err
	}
	htmlPath = absPath(htmlPath)
	csvPath = absPath(csvPath)
	for i, d := range created {
		created[i] = absPath(d)
	}
	return htmlPath, csvPath, created, nil
}

func absPath(p string) string {
	a, err := filepath.Abs(p)
	if err != nil || a == "" {
		return p
	}
	return a
}

// missingDirs lists path and its missing parents, leaf last, so a sudo run
// can hand the directories it created back to the invoking user.
func missingDirs(path string) []string {
	if path == "" || path == "." {
		return nil
	}
	var missing []string
	cur := path
	for {
		if cur == "" || cur == "." || cur == string(filepath.Separator) {
			break
		}
		if _, err := os.Stat(cur); err == nil {
			break
		}
		missing = append(missing, cur)
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	for i, j := 0, len(missing)-1; i < j; i, j = i+1, j-1 {
		missing[i], missing[j] = missing[j], missing[i]
	}
	return missing
}

func safeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-.")
	if out == "" {
		return "target"
	}
	return out
}

func paramList(mode string, plan layout.Plan, opts scanOpts) []report.KV {
	return []report.KV{
		{Key: "Mode", Value: mode},
		{Key: "Start LBA", Value: fmt.Sprintf("%d", plan.StartLBA)},
		{Key: "Last LBA", Value: fmt.Sprintf("%d", plan.LastLBA())},
		{Key: "Blocks", Value: human.FormatInt(uint64(plan.BlockCount))},
		{Key: "Block size", Value: human.FormatIEC(int64(plan.BlockBytes))},
		{Key: "Sector size", Value: fmt.Sprintf("%d bytes", plan.SectorSize)},
		{Key: "Region", Value: human.FormatBytes(plan.RegionBytes)},
		{Key: "Slow threshold", Value: opts.slow.String()},
		{Key: "Retries", Value: fmt.Sprintf("%d extra attempt(s) after a failed block", opts.retries)},
		{Key: "Per-block timeout", Value: timeoutText(opts.timeout)},
		{Key: "Verify", Value: yesNo(mode == scan.ModeErase && opts.verify)},
	}
}

func timeoutText(d time.Duration) string {
	if d <= 0 {
		return "none (a stuck block waits until the drive responds)"
	}
	return d.String()
}

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

func modeTitle(mode string) string {
	switch mode {
	case scan.ModeButterfly:
		return "Butterfly read"
	case scan.ModeErase:
		return "Erase (write)"
	case scan.ModeRandom:
		return "Random read"
	default:
		return "Linear read"
	}
}

func mediaFromTarget(t target) media.Result {
	kind := ""
	label := t.Media
	switch t.Media {
	case "SSD":
		kind = media.SSD
	case "HDD":
		kind = media.HDD
	}
	if kind != "" && label == "" {
		if kind == media.SSD {
			label = "SSD"
		} else {
			label = "HDD"
		}
	}
	return media.Result{Kind: kind, How: t.MediaHow, Label: label, Detail: t.MediaDetail}
}

func mediaLine(det media.Result) string {
	if det.Kind == "" {
		return "Media: not identified. The hard-disk latency scale is used."
	}
	how := det.Detail
	if how == "" {
		how = det.How
	}
	return "Media: " + det.Label + " (" + how + ")."
}

func rebucket(lats []time.Duration, errs int, scale buckets.Scale) buckets.Counts {
	var c buckets.Counts
	for _, d := range lats {
		c.Add(scale.Classify(d))
	}
	for i := 0; i < errs; i++ {
		c.Add(buckets.Error)
	}
	return c
}

func newSeed() int64 {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return time.Now().UnixNano()
	}
	return int64(binary.LittleEndian.Uint64(b[:]) & 0x7fffffffffffffff)
}

func writeSummary(w io.Writer, data scan.Data, elapsed time.Duration, htmlPath, csvPath string, partial bool, smartLine, mediaLine string) {
	word := "Finished"
	if partial {
		word = "Stopped"
	}
	avg := 0.0
	if data.OKTime > 0 {
		avg = float64(data.OKBytes) / data.OKTime.Seconds() / 1e6
	}
	c := data.Primary
	fmt.Fprintf(w, "%s %s blocks in %s. Average %.1f MB/s.\n",
		word, human.FormatInt(c.Total()), elapsed.Round(time.Second), avg)
	fmt.Fprintf(w, "Buckets: <5 %s, <20 %s, <50 %s, <150 %s, <500 %s, >500 %s, errors %s.\n",
		human.FormatInt(c[0]), human.FormatInt(c[1]), human.FormatInt(c[2]),
		human.FormatInt(c[3]), human.FormatInt(c[4]), human.FormatInt(c[5]), human.FormatInt(c[6]))
	if data.VerifyOK+data.VerifyMismatch+data.VerifyIOErrors > 0 {
		fmt.Fprintf(w, "Verify: %s ok, %s mismatches, %s read errors.\n",
			human.FormatInt(data.VerifyOK), human.FormatInt(data.VerifyMismatch), human.FormatInt(data.VerifyIOErrors))
	}
	listed := uint64(len(data.Slow))
	fmt.Fprintf(w, "Slow or failed blocks listed in the report: %s", human.FormatInt(listed))
	if data.SlowOmitted > 0 {
		fmt.Fprintf(w, " (%s further ones are only in the CSV)", human.FormatInt(data.SlowOmitted))
	}
	fmt.Fprintf(w, ".\n")
	if mediaLine != "" {
		fmt.Fprintln(w, mediaLine)
	}
	if len(data.Pct) == 5 {
		fmt.Fprintf(w, "Latency: p50 %s, p90 %s, p99 %s, p99.9 %s, max %s.\n",
			data.Pct[0].Round(time.Microsecond), data.Pct[1].Round(time.Microsecond),
			data.Pct[2].Round(time.Microsecond), data.Pct[3].Round(time.Microsecond),
			data.Pct[4].Round(time.Microsecond))
	}
	if data.IOPS > 0 {
		fmt.Fprintf(w, "Throughput: %.1f MB/s, %.0f IOPS", data.WallMBs, data.IOPS)
		if data.QueueDepth > 1 {
			fmt.Fprintf(w, ", queue depth %d", data.QueueDepth)
		}
		fmt.Fprintln(w, ".")
	}
	if smartLine != "" {
		fmt.Fprintln(w, smartLine)
	}
	fmt.Fprintf(w, "HTML: %s\nCSV:  %s\n", htmlPath, csvPath)
}

// liveRedraw is the in-place status. It stays off unless both the summary
// stream and the progress stream are terminals, so a redirected run never
// writes cursor controls.
func liveRedraw(out, err io.Writer) bool {
	return isTerm(out) && isTerm(err)
}

func writerFd(w io.Writer) int {
	f, ok := w.(*os.File)
	if !ok {
		return -1
	}
	return int(f.Fd())
}

func isTerm(r interface{}) bool {
	switch v := r.(type) {
	case *os.File:
		return term.IsTerminal(int(v.Fd()))
	default:
		return false
	}
}

const helpText = `disk-surface-scan — per-block disk surface test

A clean-room surface scanner for macOS. It times one block at a time so you
can see slow sectors, not only unreadable ones. It does not use, include, or
derive from HDDScan.

Usage:
  disk-surface-scan list
  disk-surface-scan read       --device disk2 [flags]
  disk-surface-scan butterfly  --device disk2 [flags]
  disk-surface-scan erase      --device disk2 [flags]
  disk-surface-scan random     --device disk2 [flags]
  disk-surface-scan write-file --path /Volumes/DISK [flags]
  disk-surface-scan version

The device may be a whole disk (disk2, /dev/disk2, /dev/rdisk2) or a regular
file / raw disk image, which is the safe way to try the tool. Partitions
(disk2s1) are refused. A synthesized APFS container is refused; scan the
physical disk named in list. The boot disk and internal disks are refused
unless you pass --allow-system-disk.

Flags:
  --device string       whole disk or regular file
  --start-lba uint      first LBA (default 0)
  --blocks uint         stop after this many blocks (0 means no block cap)
  --size string         stop after this many bytes (for example 10GiB)
  --block-size string   timed I/O size (default 128KiB, 256 sectors of 512)
  --sector-size int     logical sector size (default: diskutil, else 512)
  --slow-ms float       list blocks at least this slow (default 50, or 5 for an SSD)
  --media string        hdd, ssd, or auto (default auto)
  --samples int         random reads to issue (default 20000)
  --seed int            random-read seed (default: a new seed, printed in the report)
  --queue-depth int     random-read queue depth, 1 to 32 (default 1)
  --path string         mounted volume for write-file
  --timeout duration    per-block I/O timeout (default 60s, 0 waits forever)
  --retries int         extra attempts after a failed block (default 1)
  --output path         directory, or a file path ending in .html
  --allow-system-disk   permit an internal or boot disk
  --smart               include smartctl output when it works (default true)
  --verify              after erase, read the pattern back
  --confirm string      for erase, the disk id or the file path, instead of a prompt
  --dry-run             print the range and write nothing
  --quiet               no live progress line

Erase overwrites the selected range. The disk must be unmounted, and you must
type its identifier (disk2) or pass --confirm disk2. That cannot be undone.

Raw disks are opened as /dev/rdiskN with caching disabled and need sudo.
Ctrl+C stops the scan and still writes the report for the blocks that finished.
On a terminal, p then Enter pauses or resumes.

Exit status: 0 scan finished (bad blocks are in the report, not the status),
1 the scan could not finish, 2 bad usage or a safety refusal, 130 interrupted.
`
