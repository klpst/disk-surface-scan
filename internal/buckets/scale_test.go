package buckets

import (
	"testing"
	"time"
)

func TestHDDScaleMatchesClassify(t *testing.T) {
	s := HDD()
	for _, d := range []time.Duration{0, time.Millisecond, 5 * time.Millisecond, 20 * time.Millisecond, 50 * time.Millisecond, 150 * time.Millisecond, 500 * time.Millisecond, time.Second} {
		if s.Classify(d) != Classify(d) {
			t.Fatalf("%s: scale %s classify %s", d, s.Label(s.Classify(d)), Classify(d).Label())
		}
	}
}

func TestSSDScaleBounds(t *testing.T) {
	s := SSD()
	cases := []struct {
		d    time.Duration
		want string
	}{
		{0, "<0.5"},
		{400 * time.Microsecond, "<0.5"},
		{500 * time.Microsecond, "<1"},
		{time.Millisecond, "<2"},
		{2 * time.Millisecond, "<5"},
		{5 * time.Millisecond, "<20"},
		{20 * time.Millisecond, ">20"},
		{3 * time.Second, ">20"},
	}
	for _, tc := range cases {
		if got := s.Label(s.Classify(tc.d)); got != tc.want {
			t.Fatalf("%s -> %s, want %s", tc.d, got, tc.want)
		}
	}
}
