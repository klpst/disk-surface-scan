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

	"github.com/klpst/disk-surface-scan/internal/human"
	"github.com/klpst/disk-surface-scan/internal/media"
	"github.com/klpst/disk-surface-scan/internal/report"
	"github.com/klpst/disk-surface-scan/internal/scan"
	"github.com/klpst/disk-surface-scan/internal/writefile"
)

func cmdWriteFile(args []string, stdio Stdio) error {
	opts, err := parseScanFlags("write-file", args, stdio.Err)
	if err != nil {
		return err
	}
	det := media.ApplyFlag(opts.media, media.Result{})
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
	kind := "write"
	if det.Kind == media.SSD {
		kind = "write"
	}
	in := report.Input{
		Version:    Version,
		Generated:  when,
		Partial:    runErr != nil,
		Mode:       "Temporary file write",
		Target:     opts.path,
		MediaKind:  kind,
		MediaLine:  mediaLine(det),
		CacheNote:  res.CacheNote,
		Points:     res.Points,
		BlockBytes: opts.blockBytes,
		Elapsed:    res.Elapsed,
		Warnings: []string{
			"This wrote a temporary file and deleted it. The data on the volume was not part of the test, but the writes add wear.",
		},
		Params: []report.KV{
			{Key: "Path", Value: opts.path},
			{Key: "Bytes written", Value: human.FormatIEC(res.Bytes)},
			{Key: "Block size", Value: human.FormatIEC(int64(opts.blockBytes))},
			{Key: "Burst", Value: fmt.Sprintf("%.1f MB/s", res.BurstMBs)},
			{Key: "Sustained", Value: fmt.Sprintf("%.1f MB/s", res.SustainedMBs)},
		},
	}
	if res.Dropped {
		in.Params = append(in.Params, report.KV{Key: "Speed drop at", Value: human.FormatIEC(res.DropAt)})
		in.PartialReason = ""
	}
	if runErr != nil {
		in.PartialReason = runErr.Error()
	}
	if err := report.WriteFile(htmlPath, in); err != nil {
		return err
	}
	if err := writeSpeedCSV(csvPath, res.Points); err != nil {
		return err
	}
	fmt.Fprintf(stdio.Out, "Wrote %s in %s. Burst %.1f MB/s, sustained %.1f MB/s.\n",
		human.FormatIEC(res.Bytes), res.Elapsed.Round(time.Millisecond), res.BurstMBs, res.SustainedMBs)
	if res.Dropped {
		fmt.Fprintf(stdio.Out, "Speed dropped at %s.\n", human.FormatIEC(res.DropAt))
	} else {
		fmt.Fprintln(stdio.Out, "No sustained drop was detected.")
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

func writeSpeedCSV(path string, points []scan.Point) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	if err := w.Write([]string{"offset", "mb_s"}); err != nil {
		return err
	}
	for _, p := range points {
		if err := w.Write([]string{
			strconv.FormatUint(p.LBA, 10),
			strconv.FormatFloat(p.MBs, 'f', 3, 64),
		}); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}
