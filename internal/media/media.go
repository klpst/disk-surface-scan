// Package media decides whether a target behaves like a hard disk or an SSD.
// The decision drives the latency scale and the wording of the report.
package media

import (
	"strings"
	"time"

	"github.com/klpst/disk-surface-scan/internal/stats"
)

const (
	// Unknown means neither diskutil nor the model name said.
	Unknown = ""
	// HDD is a spinning disk.
	HDD = "hdd"
	// SSD is solid-state, including NVMe behind a USB bridge.
	SSD = "ssd"
)

// Result is one detection. How is "flag", "diskutil", "model", or "measured".
type Result struct {
	Kind   string
	How    string
	Label  string // "SSD", "HDD", or "likely SSD (measured)"
	Detail string
}

// Detect uses diskutil's SolidState value when it is set, then the model
// string. It does not look at timings. List uses this, because a listing
// should not read the disk.
func Detect(diskutilKind, model string) Result {
	switch strings.ToUpper(strings.TrimSpace(diskutilKind)) {
	case "SSD":
		return Result{Kind: SSD, How: "diskutil", Label: "SSD", Detail: "diskutil SolidState"}
	case "HDD":
		return Result{Kind: HDD, How: "diskutil", Label: "HDD", Detail: "diskutil SolidState"}
	}
	if kind, why := fromModel(model); kind != Unknown {
		label := "HDD"
		if kind == SSD {
			label = "SSD"
		}
		return Result{Kind: kind, How: "model", Label: label, Detail: why}
	}
	return Result{}
}

// ApplyFlag replaces the detection when the user passed --media.
func ApplyFlag(flag string, det Result) Result {
	switch strings.ToLower(strings.TrimSpace(flag)) {
	case "ssd":
		return Result{Kind: SSD, How: "flag", Label: "SSD", Detail: "--media ssd"}
	case "hdd":
		return Result{Kind: HDD, How: "flag", Label: "HDD", Detail: "--media hdd"}
	default:
		return det
	}
}

// FromLatency is the last resort, used only when nothing else decided.
// A flat sub-millisecond profile is labelled "likely SSD (measured)". A slow
// profile is left unknown: a hard disk is not inferred from latency alone.
func FromLatency(samples []time.Duration) (Result, bool) {
	if len(samples) < 32 {
		return Result{}, false
	}
	p := stats.PercentilesOf(samples)
	if p.P50 < time.Millisecond && p.P99 < 5*time.Millisecond && p.Max < 20*time.Millisecond {
		return Result{
			Kind:   SSD,
			How:    "measured",
			Label:  "likely SSD (measured)",
			Detail: "median under 1 ms and no long tail",
		}, true
	}
	return Result{}, false
}

func fromModel(model string) (string, string) {
	m := strings.ToLower(model)
	if m == "" {
		return Unknown, ""
	}
	if strings.Contains(m, "hdd") || strings.Contains(m, "hard disk") || strings.Contains(m, "harddisk") {
		return HDD, "model name"
	}
	for _, needle := range []string{
		"nvme", "ssd", "m.2", "sn850", "sn770", "sn580", "sn570",
		"firecuda", "kc3000", "solidigm", "kioxia", "wd_black", "wd black",
	} {
		if strings.Contains(m, needle) {
			return SSD, "model name contains " + needle
		}
	}
	return Unknown, ""
}
