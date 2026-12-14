package scan

import (
	"context"
	"testing"
	"time"

	"github.com/klpst/disk-surface-scan/internal/buckets"
)

func TestRandomIsSeededAndCovered(t *testing.T) {
	const block = 512
	const n = 40
	f := newFake(n * block)
	plan := testPlan(t, n*block, block)
	cfg := Config{Mode: ModeRandom, Samples: 15, Seed: 7, QueueDepth: 1, Slow: time.Hour, Scale: buckets.HDD()}
	data, err := Run(context.Background(), f, plan, cfg, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if data.Primary.Total() != 15 {
		t.Fatalf("reads %d", data.Primary.Total())
	}
	if data.SampleSeed != 7 {
		t.Fatalf("seed %d", data.SampleSeed)
	}
	if len(data.Pct) != 5 {
		t.Fatalf("percentiles %d", len(data.Pct))
	}
	again := Sample(n, 15, 7)
	if len(f.reads) != len(again) {
		t.Fatalf("read offsets %d", len(f.reads))
	}
	for i, spatial := range again {
		if f.reads[i] != int64(spatial*block) {
			t.Fatalf("offset %d want spatial %d", f.reads[i], spatial)
		}
	}
}

func TestRandomQueueDepth(t *testing.T) {
	const block = 512
	const n = 20
	f := newFake(n * block)
	data, err := Run(context.Background(), f, testPlan(t, n*block, block), Config{
		Mode: ModeRandom, Samples: 20, Seed: 1, QueueDepth: 4, Slow: time.Hour,
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if data.Primary.Total() != 20 {
		t.Fatalf("total %d", data.Primary.Total())
	}
	if data.QueueDepth != 4 {
		t.Fatalf("qd %d", data.QueueDepth)
	}
	if len(f.reads) != 20 {
		t.Fatalf("reads %d", len(f.reads))
	}
}
