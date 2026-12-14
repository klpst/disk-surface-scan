package stats

import (
	"testing"
	"time"
)

func TestPercentilesNearestRank(t *testing.T) {
	samples := make([]time.Duration, 100)
	for i := range samples {
		samples[i] = time.Duration(i+1) * time.Millisecond
	}
	// Shuffle so the function must sort.
	samples[0], samples[50] = samples[50], samples[0]
	p := PercentilesOf(samples)
	if p.N != 100 || p.Max != 100*time.Millisecond {
		t.Fatalf("%+v", p)
	}
	if p.P50 != 50*time.Millisecond {
		t.Fatalf("p50 %s", p.P50)
	}
	if p.P90 != 90*time.Millisecond {
		t.Fatalf("p90 %s", p.P90)
	}
	if p.P99 != 99*time.Millisecond {
		t.Fatalf("p99 %s", p.P99)
	}
	if p.P999 != 100*time.Millisecond {
		t.Fatalf("p99.9 %s", p.P999)
	}
}

func TestPercentilesEmpty(t *testing.T) {
	p := PercentilesOf(nil)
	if p.N != 0 || p.Max != 0 {
		t.Fatalf("%+v", p)
	}
}
