// Package buckets classifies per-block service time.
//
// The labels match the usual surface-scan scale (<5, <20, <50, <150, <500,
// >500). They are exclusive ranges, not cumulative totals: a block is counted
// in exactly one bucket. "<20" means at least 5 ms and under 20 ms.
package buckets

import "time"

// ID is one latency bucket, or the error bucket for a block that did not
// return its data.
type ID int

const (
	Under5   ID = iota // [0, 5) ms
	Under20            // [5, 20)
	Under50            // [20, 50)
	Under150           // [50, 150)
	Under500           // [150, 500)
	Over500            // [500, +inf)
	Error
	Count
)

// Label is the short token used in the live progress line and the CSV.
func (id ID) Label() string {
	switch id {
	case Under5:
		return "<5"
	case Under20:
		return "<20"
	case Under50:
		return "<50"
	case Under150:
		return "<150"
	case Under500:
		return "<500"
	case Over500:
		return ">500"
	case Error:
		return "error"
	default:
		return "?"
	}
}

// Range is the human description of the exclusive interval.
func (id ID) Range() string {
	switch id {
	case Under5:
		return "< 5 ms"
	case Under20:
		return "5–20 ms"
	case Under50:
		return "20–50 ms"
	case Under150:
		return "50–150 ms"
	case Under500:
		return "150–500 ms"
	case Over500:
		return "> 500 ms"
	case Error:
		return "error"
	default:
		return "?"
	}
}

// Color is a fixed sRGB colour for reports. The report also prints the range
// in words, so the map is not the only encoding.
func (id ID) Color() string {
	switch id {
	case Under5:
		return "#1b7f4e"
	case Under20:
		return "#7cb342"
	case Under50:
		return "#f9a825"
	case Under150:
		return "#ef6c00"
	case Under500:
		return "#e53935"
	case Over500:
		return "#6a1b9a"
	case Error:
		return "#212121"
	default:
		return "#9e9e9e"
	}
}

// Severity orders buckets from healthy to failed. The block map paints the
// worst block that falls in a cell.
func (id ID) Severity() int {
	switch id {
	case Under5:
		return 0
	case Under20:
		return 1
	case Under50:
		return 2
	case Under150:
		return 3
	case Under500:
		return 4
	case Over500:
		return 5
	case Error:
		return 6
	default:
		return 0
	}
}

// Worse returns the more severe of the two buckets.
func Worse(a, b ID) ID {
	if a.Severity() >= b.Severity() {
		return a
	}
	return b
}

// Classify assigns a successful I/O of the given duration to a bucket.
// Negative durations (a clock step) are treated as immediate.
// The boundaries are half-open: exactly 5 ms is <20, exactly 500 ms is >500.
func Classify(d time.Duration) ID {
	if d < 0 {
		d = 0
	}
	ms := float64(d) / float64(time.Millisecond)
	switch {
	case ms < 5:
		return Under5
	case ms < 20:
		return Under20
	case ms < 50:
		return Under50
	case ms < 150:
		return Under150
	case ms < 500:
		return Under500
	default:
		return Over500
	}
}

// Counts is an array indexed by ID.
type Counts [Count]uint64

// Add increments one bucket.
func (c *Counts) Add(id ID) {
	if id < 0 || id >= Count {
		return
	}
	c[id]++
}

// Total is the number of blocks counted.
func (c Counts) Total() uint64 {
	var n uint64
	for _, v := range c {
		n += v
	}
	return n
}

// AtLeast returns blocks whose latency is at least the named boundary.
// Error blocks are not included; they are not a latency.
func (c Counts) AtLeast(ms int) uint64 {
	switch {
	case ms <= 5:
		return c[Under20] + c[Under50] + c[Under150] + c[Under500] + c[Over500]
	case ms <= 20:
		return c[Under50] + c[Under150] + c[Under500] + c[Over500]
	case ms <= 50:
		return c[Under150] + c[Under500] + c[Over500]
	case ms <= 150:
		return c[Under500] + c[Over500]
	default:
		return c[Over500]
	}
}

// All returns the buckets that represent a finished block, including errors.
func All() []ID {
	return []ID{Under5, Under20, Under50, Under150, Under500, Over500, Error}
}
