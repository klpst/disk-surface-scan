package cli

import (
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/klpst/disk-surface-scan/internal/buckets"
	"github.com/klpst/disk-surface-scan/internal/diskutil"
	"github.com/klpst/disk-surface-scan/internal/human"
	"github.com/klpst/disk-surface-scan/internal/media"
	"github.com/klpst/disk-surface-scan/internal/report"
	"github.com/klpst/disk-surface-scan/internal/scan"
	"github.com/klpst/disk-surface-scan/internal/stats"
	"github.com/klpst/disk-surface-scan/internal/writefile"
)

func cmdWriteFile(args []string, stdio Stdio) error {
	opts, err := parseScanFlags("write-file", args, stdio.Err)
	if err != nil {
		return err
	}
	var backing *diskutil.Disk
	base := media.Result{}
	if d, err := diskutil.DiskForMount(opts.path); err == nil {
		backing = &d
		base = mediaFromDisk(d)
	}
	det := media.ApplyFlag(opts.media, base)
	fmt.Fprintf(stdio.Err, "write-file will write %s to a temporary file in %s and then delete it.\n", human.FormatIEC(opts.sizeBytes), opts.path)
	fmt.Fprintln(stdio.Err, "The writes are real and add wear if this volume is an SSD. The raw disk is not opened.")
	if opts.dryRun {
		fmt.Fprintln(stdio.Out, "dry run: no file was written")
		return nil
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
		}
	}()
	res, runErr := writefile.Run(ctx, writefile.Options{
		Dir:         opts.path,
		Size:        opts.sizeBytes,
		Block:       opts.blockBytes,
		AllowSystem: opts.allowSystem,
		OnWarn: func(msg string) {
			fmt.Fprintf(stdio.Err, "warning: %s\n", msg)
		},
	})
	if res.Bytes == 0 && runErr != nil {
		return runErr
	}
	when := time.Now()
	htmlPath, csvPath, created, err := outputPaths(opts.output, "write-file", "write-file", when)
	if err != nil {
		return err
	}
	defer releaseToInvoker(append(created, htmlPath, csvPath)...)
	in := writeReportInput(opts, res, det, backing, when, runErr)
	if err := report.WriteFile(htmlPath, in); err != nil {
		return err
	}
	if err := writeSpeedCSV(csvPath, res.Chunks); err != nil {
		return err
	}
	fmt.Fprintf(stdio.Out, "Wrote %s in %s. Burst %.1f MB/s, sustained %.1f MB/s.\n",
		human.FormatIEC(res.Bytes), res.Elapsed.Round(time.Millisecond), res.BurstMBs, res.SustainedMBs)
	fmt.Fprintln(stdio.Out, in.MediaLine)
	if in.HasPct {
		fmt.Fprintf(stdio.Out, "Latency p50 %s, p90 %s, p99 %s, p99.9 %s, max %s.\n",
			in.P50.Round(time.Microsecond), in.P90.Round(time.Microsecond), in.P99.Round(time.Microsecond),
			in.P999.Round(time.Microsecond), in.Max.Round(time.Microsecond))
	}
	if res.Dropped {
		fmt.Fprintf(stdio.Out, "Speed dropped at %s.\n", human.FormatIEC(res.DropAt))
	} else {
		fmt.Fprintln(stdio.Out, writefile.NoDropNote(res.Bytes))
	}
	if res.Deleted {
		fmt.Fprintln(stdio.Out, "Temporary file deleted.")
	}
	fmt.Fprintf(stdio.Out, "HTML: %s\nCSV:  %s\n", htmlPath, csvPath)
	if runErr != nil {
		return runErr
	}
	return nil
}

func mediaFromDisk(d diskutil.Disk) media.Result {
	return mediaFromTarget(target{
		Media:       d.SolidState,
		MediaHow:    d.MediaHow,
		MediaDetail: d.MediaDetail,
	})
}

func writeReportInput(opts scanOpts, res writefile.Result, det media.Result, disk *diskutil.Disk, when time.Time, runErr error) report.Input {
	slow := opts.slow
	if !opts.slowGiven && det.Kind == media.SSD {
		slow = 5 * time.Millisecond
	}
	scale := buckets.HDD()
	if det.Kind == media.SSD {
		scale = buckets.SSD()
	}
	var counts buckets.Counts
	var lats []time.Duration
	var minL, maxL time.Duration
	var slowRows []scan.Result
	var omitted uint64
	for i, c := range res.Chunks {
		id := scale.Classify(c.Latency)
		counts.Add(id)
		lats = append(lats, c.Latency)
		if i == 0 || c.Latency < minL {
			minL = c.Latency
		}
		if c.Latency > maxL {
			maxL = c.Latency
		}
		if c.Latency < slow {
			continue
		}
		if len(slowRows) >= 2000 {
			omitted++
			continue
		}
		slowRows = append(slowRows, scan.Result{
			Phase:   "write",
			Offset:  c.Offset,
			Length:  c.Bytes,
			Latency: c.Latency,
			MBs:     c.MBs,
			Bucket:  id,
			Status:  "ok",
		})
	}
	avg := 0.0
	if res.Elapsed > 0 && res.Bytes > 0 {
		avg = float64(res.Bytes) / res.Elapsed.Seconds() / 1e6
	}
	notes := []string{
		"This run wrote a temporary file on a mounted volume and then deleted it. It did not open the raw disk. The writes are real: they add wear on an SSD.",
	}
	if res.Dropped {
		notes = append(notes, fmt.Sprintf("Speed dropped at %s. Burst was %.1f MB/s and the sustained speed after that point was %.1f MB/s.", human.FormatIEC(res.DropAt), res.BurstMBs, res.SustainedMBs))
	} else {
		notes = append(notes, writefile.NoDropNote(res.Bytes))
	}
	if det.Kind == media.SSD {
		notes = append(notes,
			"Latency on an SSD should be flat. Spikes matter; there are no inner tracks to get slower. The SSD latency scale is used.",
			"Wear, terabytes written, and temperature are usually not readable over USB on macOS. Check them with CrystalDiskInfo on Windows or smartctl on Linux.",
		)
	}
	in := report.Input{
		Version:     Version,
		Generated:   when,
		Partial:     runErr != nil,
		Mode:        "Temporary file write",
		Target:      opts.path,
		Size:        res.Bytes,
		MediaKind:   det.Kind,
		MediaLine:   mediaLine(det),
		CacheNote:   res.CacheNote,
		Points:      res.Points,
		Counts:      counts,
		OKBytes:     res.Bytes,
		AvgMBs:      avg,
		Min:         minL,
		Max:         maxL,
		SlowMS:      float64(slow) / float64(time.Millisecond),
		Slow:        slowRows,
		SlowOmitted: omitted,
		BlockBytes:  opts.blockBytes,
		BlockCount:  len(res.Chunks),
		Elapsed:     res.Elapsed,
		HideMap:     true,
		UseNotes:    true,
		Notes:       notes,
		SmartTitle:  "SMART",
		SmartText:   "write-file does not query SMART. Wear and temperature over USB are usually unreadable on macOS anyway.",
		Warnings:    writeWarnings(res.FlushNote),
		Params: []report.KV{
			{Key: "Path", Value: opts.path},
			{Key: "Bytes written", Value: human.FormatIEC(res.Bytes)},
			{Key: "Block size", Value: human.FormatIEC(int64(opts.blockBytes))},
			{Key: "Burst", Value: fmt.Sprintf("%.1f MB/s", res.BurstMBs)},
			{Key: "Sustained", Value: fmt.Sprintf("%.1f MB/s", res.SustainedMBs)},
		},
	}
	if disk != nil {
		in.Model = disk.Model
		in.Where = disk.Where
		in.Protocol = disk.Protocol
		in.Media = disk.SolidState
		in.Node = disk.Node
		in.RawNode = disk.RawNode
	}
	if len(lats) > 0 {
		p := stats.PercentilesOf(lats)
		in.HasPct = true
		in.P50, in.P90, in.P99, in.P999 = p.P50, p.P90, p.P99, p.P999
		in.Max = p.Max
	}
	if res.Dropped {
		in.Params = append(in.Params, report.KV{Key: "Speed drop at", Value: human.FormatIEC(res.DropAt)})
	} else {
		in.Params = append(in.Params, report.KV{Key: "Cache drop", Value: writefile.NoDropNote(res.Bytes)})
	}
	if runErr != nil {
		in.PartialReason = runErr.Error()
	}
	return in
}

func writeWarnings(flushNote string) []string {
	out := []string{
		"This wrote a temporary file and deleted it. The data on the volume was not part of the test, but the writes add wear.",
	}
	if flushNote != "" {
		out = append(out, flushNote)
	}
	return out
}

func writeSpeedCSV(path string, chunks []writefile.Chunk) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	if err := w.Write([]string{"offset", "mb_s", "latency_ms"}); err != nil {
		return err
	}
	for _, c := range chunks {
		ms := float64(c.Latency) / float64(time.Millisecond)
		if err := w.Write([]string{
			strconv.FormatInt(c.Offset, 10),
			strconv.FormatFloat(c.MBs, 'f', 3, 64),
			strconv.FormatFloat(ms, 'f', 3, 64),
		}); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}
