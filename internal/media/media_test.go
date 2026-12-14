package media

import (
	"testing"
	"time"
)

func TestModelNVMe(t *testing.T) {
	got := Detect("", "300 NVMe 512")
	if got.Kind != SSD || got.How != "model" || got.Label != "SSD" {
		t.Fatalf("%+v", got)
	}
}

func TestDiskutilWinsOverModel(t *testing.T) {
	got := Detect("HDD", "something SSD")
	if got.Kind != HDD || got.How != "diskutil" {
		t.Fatalf("%+v", got)
	}
}

func TestPlainHDDName(t *testing.T) {
	got := Detect("", "External HDD")
	if got.Kind != HDD || got.How != "model" {
		t.Fatalf("%+v", got)
	}
}

func TestUnknownModel(t *testing.T) {
	got := Detect("", "Elements 25A2")
	if got.Kind != Unknown {
		t.Fatalf("%+v", got)
	}
}

func TestFlagOverrides(t *testing.T) {
	got := ApplyFlag("ssd", Detect("HDD", "spinning"))
	if got.Kind != SSD || got.How != "flag" {
		t.Fatalf("%+v", got)
	}
}

func TestMeasuredSSD(t *testing.T) {
	samples := make([]time.Duration, 100)
	for i := range samples {
		samples[i] = 200 * time.Microsecond
	}
	samples[0] = 3 * time.Millisecond
	got, ok := FromLatency(samples)
	if !ok || got.Label != "likely SSD (measured)" || got.How != "measured" {
		t.Fatalf("%v %+v", ok, got)
	}
}

func TestMeasuredDoesNotCallASlowDiskAnSSD(t *testing.T) {
	samples := make([]time.Duration, 100)
	for i := range samples {
		samples[i] = 8 * time.Millisecond
	}
	if _, ok := FromLatency(samples); ok {
		t.Fatal("slow profile should stay unknown")
	}
}

func TestMeasuredNeedsSamples(t *testing.T) {
	if _, ok := FromLatency([]time.Duration{time.Microsecond}); ok {
		t.Fatal("one sample is not a profile")
	}
}
