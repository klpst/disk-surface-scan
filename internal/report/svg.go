package report

import (
	"encoding/xml"
	"fmt"
	"strings"

	"github.com/klpst/disk-surface-scan/internal/human"
	"github.com/klpst/disk-surface-scan/internal/scan"
)

func speedSVG(points []scan.Point) string {
	if len(points) == 0 {
		return ""
	}
	const (
		width  = 920.0
		height = 260.0
		left   = 58.0
		right  = 16.0
		top    = 16.0
		bottom = 36.0
	)
	maxY := 1.0
	for _, p := range points {
		if p.MBs > maxY {
			maxY = p.MBs
		}
	}
	maxY *= 1.08
	plotW := width - left - right
	plotH := height - top - bottom
	xAt := func(i int) float64 {
		if len(points) == 1 {
			return left + plotW/2
		}
		return left + plotW*float64(i)/float64(len(points)-1)
	}
	yAt := func(mbs float64) float64 {
		if mbs < 0 {
			mbs = 0
		}
		if mbs > maxY {
			mbs = maxY
		}
		return top + plotH*(1-mbs/maxY)
	}
	var poly strings.Builder
	for i, p := range points {
		if i > 0 {
			poly.WriteByte(' ')
		}
		fmt.Fprintf(&poly, "%.1f,%.1f", xAt(i), yAt(p.MBs))
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<svg viewBox="0 0 %.0f %.0f" role="img" aria-label="Speed across the disk">`, width, height)
	b.WriteString(`<rect width="100%" height="100%" fill="#fbfbfb"/>`)
	// Horizontal grid and Y labels.
	for i := 0; i <= 4; i++ {
		val := maxY * float64(i) / 4
		y := yAt(val)
		fmt.Fprintf(&b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="#e0e0e0"/>`, left, y, width-right, y)
		fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" text-anchor="end" font-size="11" fill="#555">%.0f</text>`, left-6, y+4, val)
	}
	fmt.Fprintf(&b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="#222"/>`, left, top, left, top+plotH)
	fmt.Fprintf(&b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="#222"/>`, left, top+plotH, width-right, top+plotH)
	fmt.Fprintf(&b, `<polyline fill="none" stroke="#1565c0" stroke-width="1.6" points="%s"/>`, poly.String())
	fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" font-size="11" fill="#333">LBA %s</text>`, left, height-8, human.FormatInt(points[0].LBA))
	fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" text-anchor="end" font-size="11" fill="#333">LBA %s</text>`, width-right, height-8, human.FormatInt(points[len(points)-1].LBA))
	fmt.Fprintf(&b, `<text x="14" y="%.1f" font-size="11" fill="#333" transform="rotate(-90 14,%.1f)">MB/s</text>`, top+plotH/2, top+plotH/2)
	b.WriteString(`</svg>`)
	return b.String()
}

func mapSVG(cells []scan.Cell, cols, rows int) string {
	if len(cells) == 0 || cols <= 0 || rows <= 0 {
		return ""
	}
	const cell = 8.0
	const gap = 1.0
	width := float64(cols)*(cell+gap) + gap
	height := float64(rows)*(cell+gap) + gap
	var b strings.Builder
	fmt.Fprintf(&b, `<svg viewBox="0 0 %.1f %.1f" role="img" aria-label="Block map coloured by latency">`, width, height)
	b.WriteString(`<rect width="100%" height="100%" fill="#f5f5f5"/>`)
	for i, c := range cells {
		if i >= cols*rows {
			break
		}
		col := i % cols
		row := i / cols
		x := gap + float64(col)*(cell+gap)
		y := gap + float64(row)*(cell+gap)
		color := "#e0e0e0"
		title := "not sampled"
		if c.Blocks > 0 {
			color = c.Worst.Color()
			title = fmt.Sprintf("LBA %s–%s, %d blocks, %s",
				human.FormatInt(c.StartLBA), human.FormatInt(c.EndLBA), c.Blocks, c.Worst.Range())
		}
		fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="%s"><title>%s</title></rect>`,
			x, y, cell, cell, color, xmlText(title))
	}
	b.WriteString(`</svg>`)
	return b.String()
}

func scatterSVG(points []scan.ScatterPoint) string {
	if len(points) == 0 {
		return ""
	}
	const (
		width  = 920.0
		height = 260.0
		left   = 58.0
		right  = 16.0
		top    = 16.0
		bottom = 36.0
	)
	maxY := 1.0
	maxLBA := points[0].LBA
	minLBA := points[0].LBA
	for _, p := range points {
		if p.MS > maxY {
			maxY = p.MS
		}
		if p.LBA > maxLBA {
			maxLBA = p.LBA
		}
		if p.LBA < minLBA {
			minLBA = p.LBA
		}
	}
	maxY *= 1.08
	plotW := width - left - right
	plotH := height - top - bottom
	span := float64(maxLBA - minLBA)
	if span <= 0 {
		span = 1
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<svg viewBox="0 0 %.0f %.0f" role="img" aria-label="Latency against position">`, width, height)
	b.WriteString(`<rect width="100%" height="100%" fill="#fbfbfb"/>`)
	for i := 0; i <= 4; i++ {
		val := maxY * float64(i) / 4
		y := top + plotH*(1-val/maxY)
		fmt.Fprintf(&b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="#e0e0e0"/>`, left, y, width-right, y)
		fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" text-anchor="end" font-size="11" fill="#555">%.1f</text>`, left-6, y+4, val)
	}
	step := 1
	if len(points) > 2000 {
		step = len(points) / 2000
	}
	for i := 0; i < len(points); i += step {
		p := points[i]
		x := left + plotW*float64(p.LBA-minLBA)/span
		y := top + plotH*(1-p.MS/maxY)
		if y < top {
			y = top
		}
		fmt.Fprintf(&b, `<circle cx="%.1f" cy="%.1f" r="1.4" fill="#1565c0" opacity="0.7"/>`, x, y)
	}
	fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" font-size="11" fill="#333">LBA %s</text>`, left, height-8, human.FormatInt(minLBA))
	fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" text-anchor="end" font-size="11" fill="#333">LBA %s</text>`, width-right, height-8, human.FormatInt(maxLBA))
	fmt.Fprintf(&b, `<text x="14" y="%.1f" font-size="11" fill="#333" transform="rotate(-90 14,%.1f)">ms</text>`, top+plotH/2, top+plotH/2)
	b.WriteString(`</svg>`)
	return b.String()
}

func xmlText(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}
