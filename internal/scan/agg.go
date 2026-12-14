package scan

import (
	"math/rand"
	"time"

	"github.com/klpst/disk-surface-scan/internal/buckets"
	"github.com/klpst/disk-surface-scan/internal/stats"
)

type bin struct {
	blocks   int
	bytes    int64
	time     time.Duration
	worst    buckets.ID
	startLBA uint64
	endLBA   uint64
	seen     bool
}

type cell struct {
	blocks   int
	worst    buckets.ID
	startLBA uint64
	endLBA   uint64
	seen     bool
}

type aggregator struct {
	blockCount int
	sectorSize int
	slow       time.Duration
	primary    buckets.Counts
	verify     buckets.Counts
	slowRows   []Result
	omitted    uint64
	bins       []bin
	cells      []cell
	mapCols    int
	mapRows    int
	okBytes    int64
	okTime     time.Duration
	min        time.Duration
	max        time.Duration
	have       bool
	samples    int
	vOK        uint64
	vMis       uint64
	vErr       uint64
	labels     []string
	keepEmpty  bool
	lats       []time.Duration
	scatter    []ScatterPoint
	seen       int
	rng        *rand.Rand
	wall       time.Duration
	queueDepth int
	sampleSeed int64
}

func newAggregator(blockCount, sectorSize int, slow time.Duration) *aggregator {
	binsN := blockCount
	if binsN > 800 {
		binsN = 800
	}
	if binsN < 1 {
		binsN = 1
	}
	cols := 100
	if blockCount < cols {
		cols = blockCount
	}
	if cols < 1 {
		cols = 1
	}
	rows := 1
	cellsN := cols
	if blockCount > cols {
		rows = (blockCount + cols - 1) / cols
		if rows > 60 {
			rows = 60
		}
		cellsN = cols * rows
		if cellsN > blockCount {
			cellsN = blockCount
			cols = blockCount
			rows = 1
		}
	}
	a := &aggregator{
		blockCount: blockCount,
		sectorSize: sectorSize,
		slow:       slow,
		bins:       make([]bin, binsN),
		cells:      make([]cell, cellsN),
		mapCols:    cols,
		mapRows:    rows,
		rng:        rand.New(rand.NewSource(1)),
	}
	for i := range a.bins {
		a.bins[i].worst = buckets.Under5
	}
	for i := range a.cells {
		a.cells[i].worst = buckets.Under5
	}
	return a
}

func (a *aggregator) add(res Result, primary bool) {
	if primary {
		a.primary.Add(res.Bucket)
		b := &a.bins[a.index(res.Spatial, len(a.bins))]
		a.touchBin(b, res)
		if res.Status == StatusOK {
			b.bytes += int64(res.Length)
			b.time += res.Latency
			a.okBytes += int64(res.Length)
			a.okTime += res.Latency
			a.observe(res)
			if !a.have || res.Latency < a.min {
				a.min = res.Latency
			}
			if res.Latency > a.max {
				a.max = res.Latency
			}
			a.have = true
			a.samples++
		}
		if res.Status != StatusOK || res.Latency >= a.slow {
			a.keepSlow(res)
		}
	} else {
		a.verify.Add(res.Bucket)
		switch res.Status {
		case StatusOK:
			a.vOK++
		case StatusMismatch:
			a.vMis++
		default:
			a.vErr++
		}
		if res.Status != StatusOK {
			a.keepSlow(res)
		}
	}
	c := &a.cells[a.index(res.Spatial, len(a.cells))]
	a.touchCell(c, res)
}

func (a *aggregator) touchBin(b *bin, res Result) {
	b.blocks++
	b.worst = buckets.Worse(b.worst, res.Bucket)
	end := a.endLBA(res)
	if !b.seen {
		b.startLBA = res.LBA
		b.endLBA = end
		b.seen = true
		return
	}
	if res.LBA < b.startLBA {
		b.startLBA = res.LBA
	}
	if end > b.endLBA {
		b.endLBA = end
	}
}

func (a *aggregator) touchCell(c *cell, res Result) {
	c.blocks++
	c.worst = buckets.Worse(c.worst, res.Bucket)
	end := a.endLBA(res)
	if !c.seen {
		c.startLBA = res.LBA
		c.endLBA = end
		c.seen = true
		return
	}
	if res.LBA < c.startLBA {
		c.startLBA = res.LBA
	}
	if end > c.endLBA {
		c.endLBA = end
	}
}

func (a *aggregator) endLBA(res Result) uint64 {
	if a.sectorSize <= 0 || res.Length < a.sectorSize {
		return res.LBA
	}
	return res.LBA + uint64(res.Length/a.sectorSize) - 1
}

func (a *aggregator) keepSlow(res Result) {
	if len(a.slowRows) >= slowKeep {
		a.omitted++
		return
	}
	a.slowRows = append(a.slowRows, res)
}

func (a *aggregator) index(spatial, n int) int {
	if n <= 1 || a.blockCount <= 1 {
		return 0
	}
	i := spatial * n / a.blockCount
	if i >= n {
		return n - 1
	}
	if i < 0 {
		return 0
	}
	return i
}

func (a *aggregator) observe(res Result) {
	const maxLats = 2_000_000
	const maxScatter = 3000
	a.seen++
	if len(a.lats) < maxLats {
		a.lats = append(a.lats, res.Latency)
	} else if a.rng.Intn(a.seen) < maxLats {
		a.lats[a.rng.Intn(maxLats)] = res.Latency
	}
	pt := ScatterPoint{LBA: res.LBA, MS: float64(res.Latency) / float64(time.Millisecond)}
	if len(a.scatter) < maxScatter {
		a.scatter = append(a.scatter, pt)
		return
	}
	if a.rng.Intn(a.seen) < maxScatter {
		a.scatter[a.rng.Intn(maxScatter)] = pt
	}
}

func (a *aggregator) finish() Data {
	d := Data{
		Primary:        a.primary,
		Verify:         a.verify,
		Slow:           a.slowRows,
		SlowOmitted:    a.omitted,
		MapCols:        a.mapCols,
		MapRows:        a.mapRows,
		OKBytes:        a.okBytes,
		OKTime:         a.okTime,
		Min:            a.min,
		Max:            a.max,
		Samples:        a.samples,
		VerifyOK:       a.vOK,
		VerifyMismatch: a.vMis,
		VerifyIOErrors: a.vErr,
		Wall:           a.wall,
		Scatter:        a.scatter,
		QueueDepth:     a.queueDepth,
		SampleSeed:     a.sampleSeed,
		Latencies:      a.lats,
		LatExact:       a.seen > 0 && len(a.lats) == a.seen,
	}
	if len(a.lats) > 0 {
		p := stats.PercentilesOf(a.lats)
		d.Pct = []time.Duration{p.P50, p.P90, p.P99, p.P999, p.Max}
	}
	if a.wall > 0 {
		d.IOPS = float64(a.primary.Total()) / a.wall.Seconds()
		d.WallMBs = float64(a.okBytes) / a.wall.Seconds() / 1e6
	}
	for _, b := range a.bins {
		if b.blocks == 0 {
			continue
		}
		p := Point{LBA: b.startLBA, Worst: b.worst}
		if b.bytes > 0 && b.time > 0 {
			p.MBs = float64(b.bytes) / b.time.Seconds() / 1e6
		}
		d.Points = append(d.Points, p)
	}
	for _, c := range a.cells {
		if c.blocks == 0 && !a.keepEmpty {
			continue
		}
		d.Cells = append(d.Cells, Cell{
			Worst:    c.worst,
			StartLBA: c.startLBA,
			EndLBA:   c.endLBA,
			Blocks:   c.blocks,
			Sampled:  c.blocks > 0,
		})
	}
	return d
}
