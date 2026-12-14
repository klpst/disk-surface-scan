// Package progress paints the live status line.
package progress

import (
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/klpst/disk-surface-scan/internal/buckets"
	"github.com/klpst/disk-surface-scan/internal/human"
	"github.com/klpst/disk-surface-scan/internal/scan"
	"github.com/klpst/disk-surface-scan/internal/term"
)

// Format returns the two status lines. The second line is the running bucket
// counts for the phase in the snapshot.
func Format(s scan.Snapshot) (string, string) {
	pct := 0.0
	if s.Total > 0 {
		pct = float64(s.Done) / float64(s.Total) * 100
	}
	phase := strings.ToUpper(s.Phase)
	if phase == "" {
		phase = "SCAN"
	}
	line1 := fmt.Sprintf("%-7s [%s] %5.1f%%  LBA %-12s  cur %7.1f MB/s  avg %7.1f MB/s  ETA %s",
		phase, bar(pct), pct, human.FormatInt(s.LBA), s.Current, s.Average, human.FormatETA(s.ETA))
	c := s.Counts
	labels := s.Labels
	if len(labels) != 6 {
		labels = []string{"<5", "<20", "<50", "<150", "<500", ">500"}
	}
	line2 := fmt.Sprintf("buckets  %s:%s  %s:%s  %s:%s  %s:%s  %s:%s  %s:%s  err:%s",
		labels[0], human.FormatInt(c[0]),
		labels[1], human.FormatInt(c[1]),
		labels[2], human.FormatInt(c[2]),
		labels[3], human.FormatInt(c[3]),
		labels[4], human.FormatInt(c[4]),
		labels[5], human.FormatInt(c[5]),
		human.FormatInt(c[buckets.Error]),
	)
	if s.Paused {
		line2 += "  PAUSED (p then Enter resumes)"
	}
	return line1, line2
}

func bar(pct float64) string {
	const n = 20
	filled := int(pct / 100 * float64(n))
	if filled < 0 {
		filled = 0
	}
	if filled > n {
		filled = n
	}
	return strings.Repeat("#", filled) + strings.Repeat("-", n-filled)
}

// Printer writes progress to out. On a terminal it redraws two lines in place.
// When TTY is false it prints a single log line at most once a second and
// never writes cursor-control sequences.
type Printer struct {
	Out   io.Writer
	TTY   bool
	Quiet bool
	// Width is the terminal width in columns. Tests set it. Zero means ask
	// the kernel via Fd when UseFd is set.
	Width int
	Fd    int
	UseFd bool

	last     time.Time
	drawn    bool
	rows     int
	errLines int
}

// EraseSequence returns the bytes that clear a block of rows, leaving the
// cursor at column 0 of the first row. The cursor must already be on the
// last row of that block. A bare "up, clear, up, clear" without a carriage
// return leaves the cursor mid-line, which is why stale bucket text was
// sticking to the next line in Terminal.
func EraseSequence(rows int) string {
	if rows < 1 {
		rows = 1
	}
	var b strings.Builder
	b.WriteString("\r\033[2K")
	for i := 1; i < rows; i++ {
		b.WriteString("\033[1A\r\033[2K")
	}
	return b.String()
}

// Progress draws a snapshot.
func (p *Printer) Progress(s scan.Snapshot) {
	if p == nil || p.Quiet || p.Out == nil {
		return
	}
	if !p.TTY {
		if s.Done != s.Total && time.Since(p.last) < time.Second {
			return
		}
		p.last = time.Now()
		a, b := Format(s)
		fmt.Fprintf(p.Out, "%s  %s\n", a, b)
		return
	}
	if s.Done != s.Total && time.Since(p.last) < 100*time.Millisecond {
		return
	}
	p.last = time.Now()
	p.draw(s)
}

// Event prints a one-line notice above the status, for example a bad block.
// After 100 notices, further ones are dropped; the CSV still has every row.
func (p *Printer) Event(msg string) {
	if p == nil || p.Out == nil || p.Quiet {
		return
	}
	if p.errLines >= 100 {
		if p.errLines == 100 {
			p.errLines++
			p.erase()
			fmt.Fprintln(p.Out, "further block errors are recorded only in the CSV")
		}
		return
	}
	p.errLines++
	p.erase()
	fmt.Fprintln(p.Out, msg)
}

// Finish leaves the cursor at column 0 of the line after the status, so the
// summary that follows is not glued to a leftover buckets line.
func (p *Printer) Finish() {
	if p == nil || !p.TTY || !p.drawn || p.Out == nil {
		return
	}
	fmt.Fprint(p.Out, "\r\n")
	p.drawn = false
	p.rows = 0
}

func (p *Printer) draw(s scan.Snapshot) {
	a, b := Format(s)
	width := p.columns()
	a = fit(a, width)
	b = fit(b, width)
	if p.drawn {
		fmt.Fprint(p.Out, EraseSequence(p.rows))
	}
	fmt.Fprintf(p.Out, "%s\n%s", a, b)
	p.rows = 2
	p.drawn = true
}

func (p *Printer) erase() {
	if p.TTY && p.drawn {
		fmt.Fprint(p.Out, EraseSequence(p.rows))
		p.drawn = false
		p.rows = 0
	}
}

func (p *Printer) columns() int {
	if p.Width > 0 {
		return p.Width
	}
	if p.UseFd {
		if w, ok := term.Columns(p.Fd); ok {
			return w
		}
	}
	return 0
}

// fit keeps a status line on one terminal row. A line that exactly fills the
// width leaves the cursor on the next row in macOS Terminal, so the limit is
// width-1. width <= 1 means the width is unknown and the line is left as is.
func fit(line string, width int) string {
	if width <= 1 {
		return line
	}
	max := width - 1
	if utf8.RuneCountInString(line) <= max {
		return line
	}
	r := []rune(line)
	return string(r[:max])
}
