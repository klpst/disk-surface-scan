// Package scan times one block at a time. Queue depth stays at one on purpose:
// the number in the report is how long that block took, not how long it waited
// behind other requests.
package scan

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/klpst/disk-surface-scan/internal/buckets"
	"github.com/klpst/disk-surface-scan/internal/device"
	"github.com/klpst/disk-surface-scan/internal/layout"
	"github.com/klpst/disk-surface-scan/internal/order"
	"github.com/klpst/disk-surface-scan/internal/pattern"
)

const (
	// ModeRead walks blocks from the first LBA in the region to the last.
	ModeRead = "read"
	// ModeButterfly alternates the lowest remaining block with the highest.
	ModeButterfly = "butterfly"
	// ModeErase writes a pattern that includes the LBA, then optionally reads it back.
	ModeErase = "erase"
	// ModeRandom reads a sample of blocks in random order.
	ModeRandom = "random"

	PhaseRead      = "read"
	PhaseWrite     = "write"
	PhaseVerify    = "verify"
	StatusOK       = "ok"
	StatusError    = "error"
	StatusMismatch = "mismatch"

	// Give up when the device cannot be reopened, or when this many blocks in
	// a row hit the timeout. A single bad sector is recorded and the scan
	// continues; a dead link should not run until the last LBA.
	maxConsecutiveReopen   = 8
	maxConsecutiveTimeouts = 8
	slowKeep               = 2000
)

// ErrInterrupted means the caller cancelled the scan. Blocks finished before
// the cancel are kept.
var ErrInterrupted = errors.New("scan interrupted")

// ErrDeviceLost means I/O could not continue (the descriptor could not be
// reopened, or too many blocks timed out in a row).
var ErrDeviceLost = errors.New("device failed repeatedly and the scan stopped")

// Device is the I/O the engine needs. *device.Handle implements it, and tests
// use a fake so no hardware is required.
type Device interface {
	ReadAt(p []byte, off int64) (int, error)
	WriteAt(p []byte, off int64) (int, error)
	Reopen() error
	Abort() error
}

// Pauser blocks between blocks while the user has paused the scan.
// A nil Pauser means pause is disabled. Do not pass a typed nil pointer.
type Pauser interface {
	Wait(ctx context.Context)
	Paused() bool
}

// Config is one scan.
type Config struct {
	Mode       string
	Slow       time.Duration
	Retries    int
	Timeout    time.Duration
	Verify     bool
	Scale      buckets.Scale
	Samples    int
	Seed       int64
	QueueDepth int
	OnEvent    func(string)
	OnProgress func(Snapshot)
}

// Result is one finished block. Latency is the sum of the attempts, including
// a failed try that was then retried, because that is how long the block took
// the operator.
type Result struct {
	Phase   string
	Seq     int
	Spatial int
	LBA     uint64
	Offset  int64
	Length  int
	Latency time.Duration
	MBs     float64
	Bucket  buckets.ID
	Status  string
	Retries int
	Error   string
}

// Snapshot is the live progress view.
type Snapshot struct {
	Phase   string
	Done    int
	Total   int
	LBA     uint64
	Current float64
	Average float64
	ETA     float64
	Counts  buckets.Counts
	Paused  bool
	Labels  []string
}

// Point is one sample of the speed-over-position graph.
type Point struct {
	LBA   uint64
	MBs   float64
	Worst buckets.ID
}

// Cell is one rectangle of the block map. Worst is the slowest block in it.
// Sampled is false for a cell a random run did not touch.
type Cell struct {
	Worst    buckets.ID
	StartLBA uint64
	EndLBA   uint64
	Blocks   int
	Sampled  bool
}

// ScatterPoint is one latency sample plotted against position.
type ScatterPoint struct {
	LBA uint64
	MS  float64
}

// Data is everything the report needs after a scan. Per-block rows are streamed
// to the CSV by emit; Data keeps counts, the slow list, and downsampled maps.
type Data struct {
	Primary        buckets.Counts
	Verify         buckets.Counts
	Slow           []Result
	SlowOmitted    uint64
	Points         []Point
	Cells          []Cell
	MapCols        int
	MapRows        int
	OKBytes        int64
	OKTime         time.Duration
	Min            time.Duration
	Max            time.Duration
	Samples        int
	VerifyOK       uint64
	VerifyMismatch uint64
	VerifyIOErrors uint64
	Wall           time.Duration
	IOPS           float64
	WallMBs        float64
	Pct            []time.Duration // p50, p90, p99, p99.9, max; empty if no samples
	Scatter        []ScatterPoint
	QueueDepth     int
	SampleSeed     int64
	Latencies      []time.Duration
	LatExact       bool
}

// Run executes the scan. emit may be nil. Data is returned even when err is
// ErrInterrupted or ErrDeviceLost, so the caller can still write a report.
func Run(ctx context.Context, dev Device, plan layout.Plan, cfg Config, pause Pauser, emit func(Result) error) (Data, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if cfg.Retries < 0 {
		cfg.Retries = 0
	}
	if plan.BlockCount <= 0 {
		return Data{}, fmt.Errorf("nothing to scan")
	}
	agg := newAggregator(plan.BlockCount, plan.SectorSize, cfg.Slow)
	agg.labels = cfg.Scale.Labels()
	if cfg.Mode == ModeRandom {
		agg.keepEmpty = true
		wall := time.Now()
		err := runRandom(ctx, dev, plan, cfg, pause, agg, emit)
		agg.wall = time.Since(wall)
		agg.queueDepth = cfg.QueueDepth
		agg.sampleSeed = cfg.Seed
		return agg.finish(), err
	}
	buf := device.Aligned(plan.BlockBytes)
	exp := device.Aligned(plan.BlockBytes)
	if buf == nil {
		return Data{}, fmt.Errorf("block size is empty")
	}

	total := plan.BlockCount
	if cfg.Mode == ModeErase && cfg.Verify {
		total += plan.BlockCount
	}
	wall := time.Now()
	done := 0

	primary := PhaseRead
	if cfg.Mode == ModeErase {
		primary = PhaseWrite
	}
	err := runPhase(ctx, dev, plan, cfg, pause, agg, buf, exp, primary, true, &done, total, wall, emit)
	agg.wall = time.Since(wall)
	if err != nil {
		return agg.finish(), err
	}
	if cfg.Mode == ModeErase && cfg.Verify {
		err = runPhase(ctx, dev, plan, cfg, pause, agg, buf, exp, PhaseVerify, false, &done, total, wall, emit)
		agg.wall = time.Since(wall)
	}
	return agg.finish(), err
}

func runPhase(ctx context.Context, dev Device, plan layout.Plan, cfg Config, pause Pauser, agg *aggregator, buf, exp []byte, phase string, butterfly bool, done *int, total int, wall time.Time, emit func(Result) error) error {
	reopenFails := 0
	timeouts := 0
	for seq := 0; seq < plan.BlockCount; seq++ {
		if pause != nil {
			pause.Wait(ctx)
		}
		if err := ctx.Err(); err != nil {
			return ErrInterrupted
		}
		spatial := seq
		if butterfly && cfg.Mode == ModeButterfly {
			spatial = order.ButterflyAt(plan.BlockCount, seq)
		}
		blk, err := plan.Block(spatial)
		if err != nil {
			return err
		}
		res, kind, err := oneBlock(ctx, dev, cfg, buf, exp, phase, seq, blk)
		if err != nil {
			return err
		}
		switch kind {
		case stopReopen:
			reopenFails++
			timeouts = 0
		case stopTimeout:
			timeouts++
			reopenFails = 0
		default:
			reopenFails = 0
			timeouts = 0
		}
		agg.add(res, phase != PhaseVerify)
		if emit != nil {
			if err := emit(res); err != nil {
				return err
			}
		}
		if res.Status != StatusOK && cfg.OnEvent != nil {
			cfg.OnEvent(fmt.Sprintf("%s LBA %d: %s", phase, res.LBA, res.Error))
		}
		*done++
		if cfg.OnProgress != nil {
			cfg.OnProgress(snapshot(phase, *done, total, res, agg, pause, wall))
		}
		if reopenFails >= maxConsecutiveReopen || timeouts >= maxConsecutiveTimeouts {
			return ErrDeviceLost
		}
	}
	return nil
}

type stopKind int

const (
	stopNone stopKind = iota
	stopReopen
	stopTimeout
)

func oneBlock(ctx context.Context, dev Device, cfg Config, buf, exp []byte, phase string, seq int, blk layout.Block) (Result, stopKind, error) {
	length := blk.Length
	if length > len(buf) {
		return Result{}, stopNone, fmt.Errorf("block length %d exceeds the buffer", length)
	}
	view := buf[:length]
	if phase == PhaseWrite {
		pattern.Fill(view, blk.LBA, uint64(blk.Index))
	}

	var (
		total      time.Duration
		usedRetry  int
		lastErr    error
		n          int
		reopenFail bool
		timedOut   bool
	)
	for attempt := 0; ; attempt++ {
		var dt time.Duration
		var err error
		if phase == PhaseWrite {
			n, dt, err = ioOnce(ctx, cfg.Timeout, dev, func() (int, error) {
				return dev.WriteAt(view, blk.Offset)
			})
		} else {
			n, dt, err = ioOnce(ctx, cfg.Timeout, dev, func() (int, error) {
				return dev.ReadAt(view, blk.Offset)
			})
		}
		total += dt
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return Result{}, stopNone, ErrInterrupted
		}
		if err == nil && n == length {
			lastErr = nil
			break
		}
		if err == nil {
			err = fmt.Errorf("short transfer: %d of %d bytes", n, length)
		}
		var te *timeoutError
		if errors.As(err, &te) {
			timedOut = true
		}
		lastErr = err
		if attempt >= cfg.Retries {
			break
		}
		usedRetry++
		if rerr := dev.Reopen(); rerr != nil {
			lastErr = fmt.Errorf("%v; reopen: %v", lastErr, rerr)
			reopenFail = true
			break
		}
	}
	if lastErr != nil && !reopenFail {
		if rerr := dev.Reopen(); rerr != nil {
			lastErr = fmt.Errorf("%v; reopen: %v", lastErr, rerr)
			reopenFail = true
		}
	}

	res := Result{
		Phase:   phase,
		Seq:     seq,
		Spatial: blk.Index,
		LBA:     blk.LBA,
		Offset:  blk.Offset,
		Length:  length,
		Latency: total,
		Retries: usedRetry,
		Status:  StatusOK,
	}
	if lastErr != nil {
		res.Status = StatusError
		res.Error = lastErr.Error()
		res.Bucket = buckets.Error
		kind := stopNone
		if reopenFail {
			kind = stopReopen
		} else if timedOut {
			kind = stopTimeout
		}
		return res, kind, nil
	}
	if phase == PhaseVerify {
		pattern.Fill(exp[:length], blk.LBA, uint64(blk.Index))
		if !bytes.Equal(view, exp[:length]) {
			at := 0
			for i := range view {
				if view[i] != exp[i] {
					at = i
					break
				}
			}
			res.Status = StatusMismatch
			res.Bucket = buckets.Error
			res.Error = fmt.Sprintf("verify mismatch at byte %d of LBA %d", at, blk.LBA)
			return res, stopNone, nil
		}
	}
	res.MBs = megabytesPerSecond(length, total)
	res.Bucket = classify(cfg, total)
	return res, stopNone, nil
}

func classify(cfg Config, d time.Duration) buckets.ID {
	if cfg.Scale.Name == "" {
		return buckets.Classify(d)
	}
	return cfg.Scale.Classify(d)
}

func snapshot(phase string, done, total int, res Result, agg *aggregator, pause Pauser, wall time.Time) Snapshot {
	elapsed := time.Since(wall).Seconds()
	eta := 0.0
	if done > 0 && elapsed > 0 && done < total {
		eta = elapsed / float64(done) * float64(total-done)
	}
	avg := 0.0
	if agg.okTime > 0 {
		avg = float64(agg.okBytes) / agg.okTime.Seconds() / 1e6
	}
	s := Snapshot{
		Phase:   phase,
		Done:    done,
		Total:   total,
		LBA:     res.LBA,
		Current: res.MBs,
		Average: avg,
		ETA:     eta,
		Counts:  agg.primary,
	}
	if phase == PhaseVerify {
		s.Counts = agg.verify
	}
	if pause != nil {
		s.Paused = pause.Paused()
	}
	s.Labels = agg.labels
	return s
}

func megabytesPerSecond(n int, d time.Duration) float64 {
	if n <= 0 || d <= 0 {
		return 0
	}
	return float64(n) / d.Seconds() / 1e6
}

type timeoutError struct{ d time.Duration }

func (e *timeoutError) Error() string {
	return fmt.Sprintf("timed out after %s", e.d)
}

type ioOutcome struct {
	n   int
	err error
	dt  time.Duration
}

func ioOnce(ctx context.Context, timeout time.Duration, dev Device, fn func() (int, error)) (int, time.Duration, error) {
	ch := make(chan ioOutcome, 1)
	go func() {
		t0 := time.Now()
		n, err := fn()
		ch <- ioOutcome{n: n, err: err, dt: time.Since(t0)}
	}()
	abort := func() { _ = dev.Abort() }
	if timeout <= 0 {
		select {
		case r := <-ch:
			return r.n, r.dt, r.err
		case <-ctx.Done():
			return finishCancel(ctx, ch, abort)
		}
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case r := <-ch:
		return r.n, r.dt, r.err
	case <-timer.C:
		select {
		case r := <-ch:
			return r.n, r.dt, r.err
		default:
			abort()
			r := <-ch
			if r.err == nil && r.n > 0 {
				return r.n, r.dt, nil
			}
			return 0, timeout, &timeoutError{d: timeout}
		}
	case <-ctx.Done():
		return finishCancel(ctx, ch, abort)
	}
}

func finishCancel(ctx context.Context, ch <-chan ioOutcome, abort func()) (int, time.Duration, error) {
	select {
	case r := <-ch:
		return r.n, r.dt, r.err
	default:
		abort()
		r := <-ch
		if r.err == nil && r.n > 0 {
			return r.n, r.dt, nil
		}
		return 0, r.dt, ctx.Err()
	}
}
