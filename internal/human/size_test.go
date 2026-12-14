package human

import "testing"

func TestParseBytes(t *testing.T) {
	cases := []struct {
		in   string
		want int64
	}{
		{"0", 0},
		{"512", 512},
		{"128KiB", 128 * 1024},
		{"128kib", 128 * 1024},
		{"128Ki", 128 * 1024},
		{"1MiB", 1024 * 1024},
		{"1.5KB", 1500},
		{"10GiB", 10 * 1024 * 1024 * 1024},
		{"1GB", 1_000_000_000},
		{"  64KiB  ", 64 * 1024},
	}
	for _, tc := range cases {
		got, err := ParseBytes(tc.in)
		if err != nil {
			t.Fatalf("ParseBytes(%q): %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("ParseBytes(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
	bad := []string{"", "abc", "-1", "12XB", "1.2.3KiB", "KiB"}
	for _, in := range bad {
		if _, err := ParseBytes(in); err == nil {
			t.Fatalf("ParseBytes(%q) succeeded", in)
		}
	}
}

func TestFormatBytes(t *testing.T) {
	if got := FormatBytes(500107862016); got != "500.1 GB" {
		t.Fatalf("FormatBytes = %s", got)
	}
	if got := FormatBytes(512); got != "512 B" {
		t.Fatalf("FormatBytes = %s", got)
	}
	if got := FormatIEC(128 * 1024); got != "128 KiB" {
		t.Fatalf("FormatIEC = %s", got)
	}
	if got := FormatIEC(512); got != "512 B" {
		t.Fatalf("FormatIEC = %s", got)
	}
}

func TestFormatInt(t *testing.T) {
	if got := FormatInt(3906250); got != "3,906,250" {
		t.Fatalf("FormatInt = %s", got)
	}
	if got := FormatInt(12); got != "12" {
		t.Fatalf("FormatInt = %s", got)
	}
}

func TestFormatETA(t *testing.T) {
	if got := FormatETA(45); got != "45s" {
		t.Fatalf(got)
	}
	if got := FormatETA(192); got != "3m12s" {
		t.Fatalf(got)
	}
	if got := FormatETA(4332); got != "1h12m" {
		t.Fatalf(got)
	}
	if got := FormatETA(-1); got != "unknown" {
		t.Fatalf(got)
	}
}
