package order

import "testing"

func TestButterfly(t *testing.T) {
	cases := []struct {
		n    int
		want []int
	}{
		{0, nil},
		{1, []int{0}},
		{2, []int{0, 1}},
		{3, []int{0, 2, 1}},
		{4, []int{0, 3, 1, 2}},
		{5, []int{0, 4, 1, 3, 2}},
		{6, []int{0, 5, 1, 4, 2, 3}},
	}
	for _, tc := range cases {
		got := Butterfly(tc.n)
		if len(got) != len(tc.want) {
			t.Fatalf("n=%d got %v want %v", tc.n, got, tc.want)
		}
		seen := map[int]bool{}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("n=%d got %v want %v", tc.n, got, tc.want)
			}
			if got[i] < 0 || got[i] >= tc.n {
				t.Fatalf("n=%d index %d out of range", tc.n, got[i])
			}
			if seen[got[i]] {
				t.Fatalf("n=%d duplicate %d", tc.n, got[i])
			}
			seen[got[i]] = true
		}
	}
}
