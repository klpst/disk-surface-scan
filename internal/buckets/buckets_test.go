package buckets

import (
	"testing"
	"time"
)

func TestClassifyBoundaries(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want ID
	}{
		{0, Under5},
		{-time.Millisecond, Under5},
		{4999 * time.Microsecond, Under5},
		{5 * time.Millisecond, Under20},
		{19999 * time.Microsecond, Under20},
		{20 * time.Millisecond, Under50},
		{50*time.Millisecond - time.Microsecond, Under50},
		{50 * time.Millisecond, Under150},
		{150 * time.Millisecond, Under500},
		{500*time.Millisecond - time.Microsecond, Under500},
		{500 * time.Millisecond, Over500},
		{30 * time.Second, Over500},
	}
	for _, tc := range cases {
		got := Classify(tc.d)
		if got != tc.want {
			t.Fatalf("Classify(%s) = %s, want %s", tc.d, got.Label(), tc.want.Label())
		}
	}
}

func TestCountsAtLeast(t *testing.T) {
	var c Counts
	c.Add(Under5)
	c.Add(Under5)
	c.Add(Under20)
	c.Add(Under50)
	c.Add(Under150)
	c.Add(Under500)
	c.Add(Over500)
	c.Add(Error)
	if c.Total() != 8 {
		t.Fatalf("total %d", c.Total())
	}
	// Errors are not a latency. >= 50 ms is Under150 + Under500 + Over500.
	if got := c.AtLeast(50); got != 3 {
		t.Fatalf("AtLeast(50) = %d, want 3", got)
	}
	if got := c.AtLeast(150); got != 2 {
		t.Fatalf("AtLeast(150) = %d, want 2", got)
	}
	if got := c.AtLeast(500); got != 1 {
		t.Fatalf("AtLeast(500) = %d, want 1", got)
	}
}

func TestWorse(t *testing.T) {
	if Worse(Under5, Error) != Error {
		t.Fatal("error should win")
	}
	if Worse(Over500, Under150) != Over500 {
		t.Fatal("over 500 should win")
	}
	if Worse(Under20, Under20) != Under20 {
		t.Fatal("tie")
	}
}

func TestLabels(t *testing.T) {
	want := []string{"<5", "<20", "<50", "<150", "<500", ">500", "error"}
	for i, id := range All() {
		if id.Label() != want[i] {
			t.Fatalf("label %d = %s", i, id.Label())
		}
		if id.Color() == "" || id.Range() == "" {
			t.Fatalf("missing presentation for %s", id.Label())
		}
	}
}
