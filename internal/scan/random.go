package scan

import (
	"context"
	"sync"
	"time"

	"github.com/klpst/disk-surface-scan/internal/buckets"
	"github.com/klpst/disk-surface-scan/internal/device"
	"github.com/klpst/disk-surface-scan/internal/layout"
)

func runRandom(ctx context.Context, dev Device, plan layout.Plan, cfg Config, pause Pauser, agg *aggregator, emit func(Result) error) error {
	k := cfg.Samples
	if k <= 0 || k > plan.BlockCount {
		k = plan.BlockCount
	}
	if k > 1_000_000 {
		k = 1_000_000
	}
	idxs := Sample(plan.BlockCount, k, cfg.Seed)
	qd := cfg.QueueDepth
	if qd < 1 {
		qd = 1
	}
	if qd > 32 {
		qd = 32
	}
	if qd == 1 {
		return randomSerial(ctx, dev, plan, cfg, pause, agg, emit, idxs)
	}
	return randomParallel(ctx, dev, plan, cfg, pause, agg, emit, idxs, qd)
}

func randomSerial(ctx context.Context, dev Device, plan layout.Plan, cfg Config, pause Pauser, agg *aggregator, emit func(Result) error, idxs []int) error {
	buf := device.Aligned(plan.BlockBytes)
	exp := device.Aligned(plan.BlockBytes)
	wall := time.Now()
	for seq, spatial := range idxs {
		if pause != nil {
			pause.Wait(ctx)
		}
		if err := ctx.Err(); err != nil {
			return ErrInterrupted
		}
		blk, err := plan.Block(spatial)
		if err != nil {
			return err
		}
		res, _, err := oneBlock(ctx, dev, cfg, buf, exp, PhaseRead, seq, blk)
		if err != nil {
			return err
		}
		agg.add(res, true)
		if emit != nil {
			if err := emit(res); err != nil {
				return err
			}
		}
		if res.Status != StatusOK && cfg.OnEvent != nil {
			cfg.OnEvent(res.Error)
		}
		if cfg.OnProgress != nil {
			cfg.OnProgress(snapshot(PhaseRead, seq+1, len(idxs), res, agg, pause, wall))
		}
	}
	return nil
}

func randomParallel(ctx context.Context, dev Device, plan layout.Plan, cfg Config, pause Pauser, agg *aggregator, emit func(Result) error, idxs []int, qd int) error {
	jobs := make(chan int)
	results := make(chan Result)
	var wg sync.WaitGroup
	for i := 0; i < qd; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buf := device.Aligned(plan.BlockBytes)
			exp := device.Aligned(plan.BlockBytes)
			// No shared reopen: closing the descriptor would cancel every worker.
			local := cfg
			local.Retries = 0
			local.Timeout = 0
			for spatial := range jobs {
				if ctx.Err() != nil {
					return
				}
				blk, err := plan.Block(spatial)
				if err != nil {
					results <- Result{Phase: PhaseRead, Spatial: spatial, Status: StatusError, Error: err.Error(), Bucket: buckets.Error}
					continue
				}
				res, _, err := oneBlock(ctx, dev, local, buf, exp, PhaseRead, 0, blk)
				if err != nil {
					return
				}
				results <- res
			}
		}()
	}
	go func() {
		defer close(jobs)
		for _, spatial := range idxs {
			select {
			case <-ctx.Done():
				return
			case jobs <- spatial:
			}
		}
	}()
	go func() {
		wg.Wait()
		close(results)
	}()
	wall := time.Now()
	done := 0
	for res := range results {
		if pause != nil {
			pause.Wait(ctx)
		}
		res.Seq = done
		agg.add(res, true)
		if emit != nil {
			if err := emit(res); err != nil {
				return err
			}
		}
		done++
		if cfg.OnProgress != nil {
			cfg.OnProgress(snapshot(PhaseRead, done, len(idxs), res, agg, pause, wall))
		}
		if ctx.Err() != nil && done > 0 {
			// Drain is not required; closing jobs happens in the producer.
		}
	}
	if ctx.Err() != nil && done < len(idxs) {
		return ErrInterrupted
	}
	return nil
}
