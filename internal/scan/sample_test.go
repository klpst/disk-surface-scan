package scan

import "testing"

func TestSampleDeterministic(t *testing.T) {
	a := Sample(1000, 50, 42)
	b := Sample(1000, 50, 42)
	if len(a) != 50 || len(b) != 50 {
		t.Fatalf("%d %d", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("seed mismatch at %d: %d vs %d", i, a[i], b[i])
		}
	}
	c := Sample(1000, 50, 43)
	same := true
	for i := range a {
		if a[i] != c[i] {
			same = false
			break
		}
	}
	if same {
		t.Fatal("different seeds produced the same sample")
	}
	seen := map[int]bool{}
	for _, v := range a {
		if v < 0 || v >= 1000 || seen[v] {
			t.Fatalf("bad index %d", v)
		}
		seen[v] = true
	}
}

func TestSampleCapsAtBlockCount(t *testing.T) {
	got := Sample(10, 100, 1)
	if len(got) != 10 {
		t.Fatalf("%d", len(got))
	}
}
