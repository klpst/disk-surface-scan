package report

import (
	"fmt"

	"github.com/klpst/disk-surface-scan/internal/buckets"
	"github.com/klpst/disk-surface-scan/internal/human"
	"github.com/klpst/disk-surface-scan/internal/scan"
)

// Interpret explains the bucket counts in plain language. The thresholds match
// the README: they assume a block size near the default 128 KiB, where a
// healthy USB 3 hard disk finishes a block in a few milliseconds.
func Interpret(counts buckets.Counts, blockBytes int, points []scan.Point) []string {
	total := counts.Total()
	if total == 0 {
		return []string{"No blocks were scanned."}
	}
	var out []string
	out = append(out, fmt.Sprintf(
		"Each timed block is %s. At that size, 5 ms is about %.0f MB/s and 50 ms is about %.1f MB/s. The buckets are exclusive ranges, not running totals: \"<20\" means at least 5 ms and under 20 ms.",
		human.FormatIEC(int64(blockBytes)),
		speedAt(blockBytes, 5),
		speedAt(blockBytes, 50),
	))
	if blockBytes < 64*1024 || blockBytes > 256*1024 {
		out = append(out, "This block size is not close to the default 128 KiB. A larger block takes longer even on a healthy disk, so read the MB/s figures before treating a bucket as a failure.")
	}

	pct := func(n uint64) float64 { return float64(n) / float64(total) * 100 }
	errs := counts[buckets.Error]
	ge50 := counts.AtLeast(50)
	ge150 := counts.AtLeast(150)
	gt500 := counts.AtLeast(500)

	if errs > 0 {
		out = append(out, fmt.Sprintf(
			"%s blocks (%s) could not be read or written. Any unreadable block is a bad sector or a failing path. A few isolated errors are already a reason to stop trusting the disk with the only copy of something; a rising count means the drive is failing.",
			human.FormatInt(errs), pctText(pct(errs)),
		))
	} else {
		out = append(out, "No unreadable blocks were recorded in this scan.")
	}

	switch {
	case gt500 >= 10 || pct(gt500) >= 0.01:
		out = append(out, fmt.Sprintf(
			"%s blocks (%s) took longer than 500 ms. That many stalls usually mean a dying drive, not a slow one.",
			human.FormatInt(gt500), pctText(pct(gt500)),
		))
	case ge150 >= 10 || pct(ge150) >= 0.1:
		out = append(out, fmt.Sprintf(
			"%s blocks (%s) took 150 ms or longer. That share of slow blocks is worrying on a USB 3 hard disk: a healthy 128 KiB read should finish in a few milliseconds.",
			human.FormatInt(ge150), pctText(pct(ge150)),
		))
	case pct(ge50) >= 1:
		out = append(out, fmt.Sprintf(
			"%s of blocks took 50 ms or longer. That is a high share of slow blocks for a sequential surface read and fits a disk that is wearing out.",
			pctText(pct(ge50)),
		))
	case pct(ge50) >= 0.1 || ge50 >= 20:
		out = append(out, fmt.Sprintf(
			"%s blocks (%s) took 50 ms or longer. Look at the block map: a tight cluster is more serious than the same count scattered one by one.",
			human.FormatInt(ge50), pctText(pct(ge50)),
		))
	default:
		out = append(out, fmt.Sprintf(
			"Blocks of 50 ms or more were %s of the scan. For a USB 3 hard disk at the default 128 KiB block, that is a healthy latency profile. A smooth drop in speed from the start of the disk toward the end is normal (inner tracks); spikes and bands are not.",
			pctText(pct(ge50)),
		))
	}

	if first, last, ok := trackEnds(points); ok {
		if last < first*0.4 {
			out = append(out, fmt.Sprintf(
				"Throughput falls sharply toward the end of the disk (about %.0f MB/s, against about %.0f MB/s at the start). Check the block map for a band of slow blocks rather than a gentle decline.",
				last, first,
			))
		} else if last < first*0.75 {
			out = append(out, fmt.Sprintf(
				"Throughput is lower toward the end of the disk (about %.0f MB/s, against about %.0f MB/s at the start). A smooth drop like that is normal for a hard disk: the inner tracks hold less data per revolution.",
				last, first,
			))
		}
	}
	return out
}

func speedAt(blockBytes int, ms float64) float64 {
	if blockBytes <= 0 || ms <= 0 {
		return 0
	}
	return float64(blockBytes) / (ms / 1000) / 1e6
}

func pctText(p float64) string {
	if p > 0 && p < 0.01 {
		return "under 0.01%"
	}
	return fmt.Sprintf("%.2f%%", p)
}

func trackEnds(points []scan.Point) (first, last float64, ok bool) {
	if len(points) < 20 {
		return 0, 0, false
	}
	k := len(points) / 10
	first = avgSpeed(points[:k])
	last = avgSpeed(points[len(points)-k:])
	if first < 5 || last <= 0 {
		return 0, 0, false
	}
	return first, last, true
}

func avgSpeed(points []scan.Point) float64 {
	if len(points) == 0 {
		return 0
	}
	var sum float64
	var n int
	for _, p := range points {
		if p.MBs <= 0 {
			continue
		}
		sum += p.MBs
		n++
	}
	if n == 0 {
		return 0
	}
	return sum / float64(n)
}
