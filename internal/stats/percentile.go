// Package stats computes latency percentiles from a scan.
package stats

import (
	"math"
	"sort"
	"time"
)

// Percentiles is a small summary of one sample of durations.
type Percentiles struct {
	N    int
	P50  time.Duration
	P90  time.Duration
	P99  time.Duration
	P999 time.Duration
	Max  time.Duration
}

// PercentilesOf returns nearest-rank percentiles. p99.9 is the value at
// ceil(0.999 * n). The input is not modified.
func PercentilesOf(samples []time.Duration) Percentiles {
	if len(samples) == 0 {
		return Percentiles{}
	}
	sorted := append([]time.Duration(nil), samples...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	return Percentiles{
		N:    len(sorted),
		P50:  rank(sorted, 50),
		P90:  rank(sorted, 90),
		P99:  rank(sorted, 99),
		P999: rank(sorted, 99.9),
		Max:  sorted[len(sorted)-1],
	}
}

func rank(sorted []time.Duration, pct float64) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	if pct >= 100 {
		return sorted[len(sorted)-1]
	}
	r := int(math.Ceil(pct / 100 * float64(len(sorted))))
	if r < 1 {
		r = 1
	}
	if r > len(sorted) {
		r = len(sorted)
	}
	return sorted[r-1]
}
