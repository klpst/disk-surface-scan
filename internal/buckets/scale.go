package buckets

import "time"

// Scale is a set of exclusive latency buckets. HDD is the surface-scan scale.
// SSD uses tighter bounds because a millisecond is already a stall.
type Scale struct {
	Name   string
	bounds [5]float64
	labels [6]string
	ranges [6]string
}

// HDD is the scale used for spinning disks: <5, <20, <50, <150, <500, >500 ms.
func HDD() Scale {
	return Scale{
		Name:   "hdd",
		bounds: [5]float64{5, 20, 50, 150, 500},
		labels: [6]string{"<5", "<20", "<50", "<150", "<500", ">500"},
		ranges: [6]string{"< 5 ms", "5–20 ms", "20–50 ms", "50–150 ms", "150–500 ms", "> 500 ms"},
	}
}

// SSD is the scale used for solid-state disks: <0.5, <1, <2, <5, <20, >20 ms.
func SSD() Scale {
	return Scale{
		Name:   "ssd",
		bounds: [5]float64{0.5, 1, 2, 5, 20},
		labels: [6]string{"<0.5", "<1", "<2", "<5", "<20", ">20"},
		ranges: [6]string{"< 0.5 ms", "0.5–1 ms", "1–2 ms", "2–5 ms", "5–20 ms", "> 20 ms"},
	}
}

// Classify maps a successful I/O onto this scale. A zero Scale uses the HDD
// boundaries, matching Classify.
func (s Scale) Classify(d time.Duration) ID {
	if s.Name == "" {
		return Classify(d)
	}
	if d < 0 {
		d = 0
	}
	ms := float64(d) / float64(time.Millisecond)
	for i, bound := range s.bounds {
		if ms < bound {
			return ID(i)
		}
	}
	return Over500
}

// Label is the short token for a latency bucket. Error is always "error".
func (s Scale) Label(id ID) string {
	if id == Error {
		return "error"
	}
	if s.Name == "" || id < 0 || int(id) >= len(s.labels) {
		return id.Label()
	}
	return s.labels[id]
}

// Range is the human description of a latency bucket.
func (s Scale) Range(id ID) string {
	if id == Error {
		return "error"
	}
	if s.Name == "" || id < 0 || int(id) >= len(s.ranges) {
		return id.Range()
	}
	return s.ranges[id]
}

// Labels returns the six latency labels, without the error bucket.
func (s Scale) Labels() []string {
	if s.Name == "" {
		s = HDD()
	}
	out := make([]string, len(s.labels))
	copy(out, s.labels[:])
	return out
}
