package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/klpst/disk-surface-scan/internal/human"
	"github.com/klpst/disk-surface-scan/internal/layout"
)

type scanOpts struct {
	device      string
	startLBA    uint64
	blocks      uint64
	sizeBytes   int64
	blockBytes  int
	sector      int
	slow        time.Duration
	timeout     time.Duration
	retries     int
	output      string
	allowSystem bool
	smart       bool
	verify      bool
	confirm     string
	dryRun      bool
	quiet       bool
	media       string
	samples     int
	seed        int64
	seedGiven   bool
	queueDepth  int
	path        string
	blockGiven  bool
	sizeGiven   bool
	slowGiven   bool
}

func parseScanFlags(mode string, args []string, errW io.Writer) (scanOpts, error) {
	fs := flag.NewFlagSet(mode, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	device := fs.String("device", "", "whole disk or regular file")
	start := fs.Uint64("start-lba", 0, "first LBA")
	blocks := fs.Uint64("blocks", 0, "maximum number of blocks (0 means no cap)")
	sizeStr := fs.String("size", "", "bytes to cover from the start LBA, for example 10GiB")
	blockStr := fs.String("block-size", "128KiB", "timed I/O size")
	sector := fs.Int("sector-size", 0, "logical sector size in bytes")
	slowMS := fs.Float64("slow-ms", 50, "list blocks at least this many milliseconds")
	timeout := fs.Duration("timeout", 60*time.Second, "per-block I/O timeout; 0 waits forever")
	retries := fs.Int("retries", 1, "extra attempts after a failed block")
	output := fs.String("output", ".", "directory, or a path ending in .html")
	allow := fs.Bool("allow-system-disk", false, "permit an internal or boot disk")
	smartOn := fs.Bool("smart", true, "include smartctl output when it works")
	verify := fs.Bool("verify", false, "after erase, read the pattern back")
	confirm := fs.String("confirm", "", "erase confirmation token")
	dry := fs.Bool("dry-run", false, "print the range and do not touch the target")
	quiet := fs.Bool("quiet", false, "suppress the live progress line")
	mediaFlag := fs.String("media", "auto", "hdd, ssd, or auto")
	samples := fs.Int("samples", 20000, "random-read sample count")
	seed := fs.Int64("seed", 0, "random-read seed; 0 picks one and prints it")
	queue := fs.Int("queue-depth", 1, "random-read queue depth (1 to 32)")
	volPath := fs.String("path", "", "mounted volume for write-file")
	fs.Usage = func() { fmt.Fprint(errW, helpText) }
	flagArgs, positional := splitScanArgs(args)
	if err := fs.Parse(flagArgs); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return scanOpts{}, &exitError{code: 0}
		}
		return scanOpts{}, &exitError{code: 2, msg: err.Error()}
	}
	dev := strings.TrimSpace(*device)
	positional = append(positional, fs.Args()...)
	switch {
	case dev == "" && len(positional) == 1:
		dev = positional[0]
	case len(positional) > 0:
		return scanOpts{}, &exitError{code: 2, msg: "unexpected arguments: " + strings.Join(positional, " ")}
	}
	if mode == "write-file" {
		if dev != "" {
			return scanOpts{}, &exitError{code: 2, msg: "write-file does not use --device. Pass --path and the directory of a mounted volume."}
		}
		if strings.TrimSpace(*volPath) == "" {
			return scanOpts{}, &exitError{code: 2, msg: "write-file needs --path, the directory of a mounted volume"}
		}
	} else if dev == "" {
		return scanOpts{}, &exitError{code: 2, msg: "missing --device. Pass a whole disk such as disk2, or a regular file."}
	}
	blockBytes, err := human.ParseBytes(*blockStr)
	if err != nil {
		return scanOpts{}, &exitError{code: 2, msg: "--block-size: " + err.Error()}
	}
	if blockBytes <= 0 || blockBytes > int64(layout.MaxBlockBytes) {
		return scanOpts{}, &exitError{code: 2, msg: fmt.Sprintf("--block-size must be between 1 byte and %d bytes", layout.MaxBlockBytes)}
	}
	var sizeBytes int64
	if strings.TrimSpace(*sizeStr) != "" {
		sizeBytes, err = human.ParseBytes(*sizeStr)
		if err != nil {
			return scanOpts{}, &exitError{code: 2, msg: "--size: " + err.Error()}
		}
		if sizeBytes < 0 {
			return scanOpts{}, &exitError{code: 2, msg: "--size must be positive"}
		}
	}
	if *slowMS < 0 {
		return scanOpts{}, &exitError{code: 2, msg: "--slow-ms must be zero or positive"}
	}
	if *sector < 0 {
		return scanOpts{}, &exitError{code: 2, msg: "--sector-size must be zero or positive"}
	}
	if *retries < 0 {
		return scanOpts{}, &exitError{code: 2, msg: "--retries must be zero or positive"}
	}
	switch strings.ToLower(*mediaFlag) {
	case "auto", "hdd", "ssd":
	default:
		return scanOpts{}, &exitError{code: 2, msg: "--media must be hdd, ssd, or auto"}
	}
	if *samples < 1 {
		return scanOpts{}, &exitError{code: 2, msg: "--samples must be at least 1"}
	}
	if *queue < 1 || *queue > 32 {
		return scanOpts{}, &exitError{code: 2, msg: "--queue-depth must be from 1 to 32"}
	}
	var blockGiven, sizeGiven, slowGiven, seedGiven bool
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "block-size":
			blockGiven = true
		case "size":
			sizeGiven = true
		case "slow-ms":
			slowGiven = true
		case "seed":
			seedGiven = true
		}
	})
	return scanOpts{
		device:      dev,
		startLBA:    *start,
		blocks:      *blocks,
		sizeBytes:   sizeBytesFor(mode, sizeBytes, sizeGiven),
		blockBytes:  blockBytesFor(mode, int(blockBytes), blockGiven),
		sector:      *sector,
		slow:        time.Duration(*slowMS * float64(time.Millisecond)),
		timeout:     *timeout,
		retries:     *retries,
		output:      *output,
		allowSystem: *allow,
		smart:       *smartOn,
		verify:      *verify,
		confirm:     *confirm,
		dryRun:      *dry,
		quiet:       *quiet,
		media:       strings.ToLower(*mediaFlag),
		samples:     *samples,
		seed:        *seed,
		seedGiven:   seedGiven,
		queueDepth:  *queue,
		path:        *volPath,
		blockGiven:  blockGiven,
		sizeGiven:   sizeGiven,
		slowGiven:   slowGiven,
	}, nil
}

// splitScanArgs lets a device path sit before or after flags.
// The standard flag parser stops at the first non-flag, which would swallow
// later options.
func blockBytesFor(mode string, parsed int, given bool) int {
	if mode == "random" && !given {
		return 4096
	}
	if mode == "write-file" && !given {
		return 1 << 20
	}
	return parsed
}

func sizeBytesFor(mode string, parsed int64, given bool) int64 {
	if mode == "write-file" && !given {
		return 16 << 30
	}
	return parsed
}

func splitScanArgs(args []string) (flags, positional []string) {
	takesValue := map[string]bool{
		"device": true, "start-lba": true, "blocks": true, "size": true,
		"block-size": true, "sector-size": true, "slow-ms": true,
		"timeout": true, "retries": true, "output": true, "confirm": true,
		"media": true, "samples": true, "seed": true, "queue-depth": true, "path": true,
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if !isFlagToken(a) {
			positional = append(positional, a)
			continue
		}
		flags = append(flags, a)
		name := strings.TrimLeft(a, "-")
		if eq := strings.IndexByte(name, '='); eq >= 0 {
			continue
		}
		if takesValue[name] && i+1 < len(args) && !isFlagToken(args[i+1]) {
			i++
			flags = append(flags, args[i])
		}
	}
	return flags, positional
}

func isFlagToken(s string) bool {
	if s == "-" || !strings.HasPrefix(s, "-") {
		return false
	}
	body := strings.TrimLeft(s, "-")
	if body == "" {
		return true
	}
	if _, err := strconv.ParseFloat(body, 64); err == nil {
		return false
	}
	return true
}
