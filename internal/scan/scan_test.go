package scan

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/klpst/disk-surface-scan/internal/buckets"
	"github.com/klpst/disk-surface-scan/internal/layout"
	"github.com/klpst/disk-surface-scan/internal/order"
	"github.com/klpst/disk-surface-scan/internal/pattern"
)

type fake struct {
	mu         sync.Mutex
	data       []byte
	fail       map[int64]int
	reads      []int64
	writes     []int64
	reopenFail int
	block      bool
	blockOff   int64
	aborted    chan struct{}
	abortOnce  sync.Once
}

func newFake(n int) *fake {
	return &fake{
		data:    bytes.Repeat([]byte{0x11}, n),
		fail:    map[int64]int{},
		aborted: make(chan struct{}),
	}
}

func (f *fake) ReadAt(p []byte, off int64) (int, error) {
	if f.block && off == f.blockOff {
		select {
		case <-f.aborted:
			return 0, errors.New("aborted")
		case <-time.After(2 * time.Second):
			return len(p), nil
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail[off] > 0 {
		f.fail[off]--
		return 0, errors.New("input/output error")
	}
	if off < 0 || off+int64(len(p)) > int64(len(f.data)) {
		return 0, errors.New("out of range")
	}
	copy(p, f.data[off:off+int64(len(p))])
	f.reads = append(f.reads, off)
	return len(p), nil
}

func (f *fake) WriteAt(p []byte, off int64) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if off < 0 || off+int64(len(p)) > int64(len(f.data)) {
		return 0, errors.New("out of range")
	}
	copy(f.data[off:off+int64(len(p))], p)
	f.writes = append(f.writes, off)
	return len(p), nil
}

func (f *fake) Reopen() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.reopenFail > 0 {
		f.reopenFail--
		return errors.New("reopen failed")
	}
	f.aborted = make(chan struct{})
	f.abortOnce = sync.Once{}
	f.block = false
	return nil
}

func (f *fake) Abort() error {
	f.abortOnce.Do(func() {
		close(f.aborted)
	})
	return nil
}

func testPlan(t *testing.T, bytesN, block int) layout.Plan {
	t.Helper()
	p, err := layout.Build(layout.Request{
		DeviceBytes: int64(bytesN),
		SectorSize:  512,
		BlockBytes:  block,
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReadContinuesAfterBadBlock(t *testing.T) {
	const block = 4096
	f := newFake(8 * block)
	f.fail[2*block] = 5 // more failures than the single retry
	var rows []Result
	data, err := Run(context.Background(), f, testPlan(t, 8*block, block), Config{
		Mode:    ModeRead,
		Slow:    50 * time.Millisecond,
		Retries: 1,
	}, nil, func(r Result) error {
		rows = append(rows, r)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 8 {
		t.Fatalf("rows %d", len(rows))
	}
	if data.Primary[buckets.Error] != 1 {
		t.Fatalf("errors %d", data.Primary[buckets.Error])
	}
	if rows[2].Status != StatusError || rows[2].LBA != uint64(2*block/512) {
		t.Fatalf("bad row %+v", rows[2])
	}
	if rows[3].Status != StatusOK {
		t.Fatal("scan stopped after the bad block")
	}
	if len(data.Slow) != 1 || data.Slow[0].Error == "" {
		t.Fatalf("slow list %+v", data.Slow)
	}
}

func TestRetryThenSuccess(t *testing.T) {
	const block = 4096
	f := newFake(2 * block)
	f.fail[0] = 1
	var rows []Result
	_, err := Run(context.Background(), f, testPlan(t, 2*block, block), Config{
		Mode:    ModeRead,
		Retries: 1,
		Slow:    time.Hour,
	}, nil, func(r Result) error {
		rows = append(rows, r)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].Status != StatusOK || rows[0].Retries != 1 {
		t.Fatalf("%+v", rows[0])
	}
	if rows[0].Bucket == buckets.Error {
		t.Fatal("retried success counted as an error")
	}
}

func TestButterflyOrder(t *testing.T) {
	const block = 512
	const n = 6
	f := newFake(n * block)
	_, err := Run(context.Background(), f, testPlan(t, n*block, block), Config{
		Mode: ModeButterfly,
		Slow: time.Hour,
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := order.Butterfly(n)
	if len(f.reads) != n {
		t.Fatalf("reads %v", f.reads)
	}
	for i, spatial := range want {
		if f.reads[i] != int64(spatial*block) {
			t.Fatalf("step %d offset %d want spatial %d", i, f.reads[i], spatial)
		}
	}
}

func TestEraseVerify(t *testing.T) {
	const block = 4096
	const n = 4
	f := newFake(n * block)
	data, err := Run(context.Background(), f, testPlan(t, n*block, block), Config{
		Mode:   ModeErase,
		Verify: true,
		Slow:   time.Hour,
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.writes) != n {
		t.Fatalf("writes %d", len(f.writes))
	}
	for i := 0; i < n; i++ {
		lba := uint64(i * block / 512)
		if err := pattern.Check(f.data[i*block:(i+1)*block], lba, uint64(i)); err != nil {
			t.Fatal(err)
		}
	}
	if data.VerifyOK != uint64(n) || data.VerifyMismatch != 0 {
		t.Fatalf("verify %+v", data)
	}
	if data.Primary.Total() != uint64(n) {
		t.Fatalf("primary %d", data.Primary.Total())
	}
}

func TestEraseDetectsMismatch(t *testing.T) {
	const block = 4096
	f := newFake(2 * block)
	// After the write of block 1, corrupt it before verify by hooking ReadAt:
	// the engine writes all blocks, then reads. Corrupt between by wrapping.
	w := &corruptAfterWrite{fake: f, after: 2}
	data, err := Run(context.Background(), w, testPlan(t, 2*block, block), Config{
		Mode:   ModeErase,
		Verify: true,
		Slow:   time.Hour,
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if data.VerifyMismatch != 1 || data.VerifyOK != 1 {
		t.Fatalf("mismatch %d ok %d", data.VerifyMismatch, data.VerifyOK)
	}
}

type corruptAfterWrite struct {
	*fake
	after int
}

func (c *corruptAfterWrite) WriteAt(p []byte, off int64) (int, error) {
	n, err := c.fake.WriteAt(p, off)
	c.fake.mu.Lock()
	done := len(c.fake.writes)
	c.fake.mu.Unlock()
	if done == c.after {
		c.fake.data[off] ^= 0xff
	}
	return n, err
}

func TestCancelKeepsPartial(t *testing.T) {
	const block = 512
	f := newFake(10 * block)
	ctx, cancel := context.WithCancel(context.Background())
	var rows []Result
	_, err := Run(ctx, f, testPlan(t, 10*block, block), Config{
		Mode: ModeRead,
		Slow: time.Hour,
		OnProgress: func(s Snapshot) {
			if s.Done == 2 {
				cancel()
			}
		},
	}, nil, func(r Result) error {
		rows = append(rows, r)
		return nil
	})
	if !errors.Is(err, ErrInterrupted) {
		t.Fatalf("err %v", err)
	}
	if len(rows) < 2 || len(rows) > 3 {
		t.Fatalf("rows %d", len(rows))
	}
}

func TestTimeoutContinues(t *testing.T) {
	const block = 512
	f := newFake(3 * block)
	f.block = true
	f.blockOff = block
	data, err := Run(context.Background(), f, testPlan(t, 3*block, block), Config{
		Mode:    ModeRead,
		Timeout: 30 * time.Millisecond,
		Retries: 0,
		Slow:    time.Hour,
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if data.Primary[buckets.Error] != 1 {
		t.Fatalf("errors %d counts %v", data.Primary[buckets.Error], data.Primary)
	}
	if data.Primary.Total() != 3 {
		t.Fatalf("total %d", data.Primary.Total())
	}
}

func TestDeviceLostOnReopen(t *testing.T) {
	const block = 512
	f := newFake(20 * block)
	f.fail[0] = 1
	// Every offset fails once, and reopen always fails.
	for off := 0; off < 20*block; off += block {
		f.fail[int64(off)] = 1
	}
	f.reopenFail = 100
	data, err := Run(context.Background(), f, testPlan(t, 20*block, block), Config{
		Mode:    ModeRead,
		Retries: 0,
		Slow:    time.Hour,
	}, nil, nil)
	if !errors.Is(err, ErrDeviceLost) {
		t.Fatalf("err %v", err)
	}
	if data.Primary.Total() != uint64(maxConsecutiveReopen) {
		t.Fatalf("stopped after %d", data.Primary.Total())
	}
}

func TestSlowListThreshold(t *testing.T) {
	// A delay under the threshold must not be listed. The margin is wide so a
	// busy test machine does not push the sleep over the cutoff.
	const block = 512
	f := &slowFake{fake: newFake(2 * block), delay: 15 * time.Millisecond, off: 0}
	data, err := Run(context.Background(), f, testPlan(t, 2*block, block), Config{
		Mode:    ModeRead,
		Slow:    200 * time.Millisecond,
		Timeout: 2 * time.Second,
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if data.Primary.Total() != 2 {
		t.Fatalf("counts %v", data.Primary)
	}
	if data.Primary[buckets.Under5] == 2 {
		t.Fatal("the delayed block was counted as immediate; the sleep did not run")
	}
	if len(data.Slow) != 0 {
		t.Fatalf("delay should be under a 200 ms threshold, got %+v", data.Slow)
	}
}

type slowFake struct {
	*fake
	delay time.Duration
	off   int64
}

func (s *slowFake) ReadAt(p []byte, off int64) (int, error) {
	if off == s.off {
		time.Sleep(s.delay)
	}
	return s.fake.ReadAt(p, off)
}
