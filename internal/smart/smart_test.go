package smart

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestMissingSmartctl(t *testing.T) {
	orig := lookPath
	t.Cleanup(func() { lookPath = orig })
	lookPath = func(string) (string, error) { return "", errors.New("missing") }
	s := Collect("/dev/disk2")
	if s.Available {
		t.Fatal("available")
	}
	if !strings.Contains(s.Text, "not installed") || !strings.Contains(s.Text, "USB") {
		t.Fatalf("%s", s.Text)
	}
}

func TestUsesFirstUsefulAttempt(t *testing.T) {
	origLook, origRun := lookPath, run
	t.Cleanup(func() {
		lookPath = origLook
		run = origRun
	})
	lookPath = func(string) (string, error) { return "smartctl", nil }
	var calls [][]string
	run = func(ctx context.Context, name string, args ...string) ([]byte, int, error) {
		calls = append(calls, append([]string{}, args...))
		if len(calls) == 1 {
			return []byte("Read Device Identity failed"), 2, nil
		}
		return []byte("=== START OF INFORMATION SECTION ===\nSMART overall-health self-assessment test result: PASSED\n"), 0, nil
	}
	s := Collect("/dev/disk2", "/dev/rdisk2")
	if !s.Available {
		t.Fatalf("%s", s.Text)
	}
	if !strings.Contains(s.Text, "PASSED") {
		t.Fatal(s.Text)
	}
	if len(calls) != 2 {
		t.Fatalf("calls %d, want the default attempt then -d sat", len(calls))
	}
	if strings.Join(calls[1], " ") != "-a -d sat /dev/disk2" {
		t.Fatalf("second call %v", calls[1])
	}
}

func TestNoUsefulOutput(t *testing.T) {
	origLook, origRun := lookPath, run
	t.Cleanup(func() {
		lookPath = origLook
		run = origRun
	})
	lookPath = func(string) (string, error) { return "smartctl", nil }
	run = func(ctx context.Context, name string, args ...string) ([]byte, int, error) {
		return []byte("Unknown USB bridge"), 1, nil
	}
	s := Collect("/dev/disk2")
	if s.Available || !strings.Contains(s.Text, "unavailable") || !strings.Contains(s.Text, "Unknown USB bridge") {
		t.Fatalf("%s", s.Text)
	}
}
