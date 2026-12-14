// Package progress paints the live status line.
package progress

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/klpst/disk-surface-scan/internal/buckets"
	"github.com/klpst/disk-surface-scan/internal/human"
	"github.com/klpst/disk-surface-scan/internal/scan"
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
	line2 := fmt.Sprintf("buckets  <5:%s  <20:%s  <50:%s  <150:%s  <500:%s  >500:%s  err:%s",
		human.FormatInt(c[buckets.Under5]),
		human.FormatInt(c[buckets.Under20]),
		human.FormatInt(c[buckets.Under50]),
		human.FormatInt(c[buckets.Under150]),
		human.FormatInt(c[buckets.Under500]),
		human.FormatInt(c[buckets.Over500]),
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

// Printer writes progress to out. On a terminal it redraws two lines. When the
// output is not a terminal it prints at most once a second so a log stays readable.
type Printer struct {
	Out      io.Writer
	TTY      bool
	Quiet    bool
	last     time.Time
	drawn    bool
	errLines int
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
			p.clear()
			fmt.Fprintln(p.Out, "further block errors are recorded only in the CSV")
		}
		return
	}
	p.errLines++
	p.clear()
	fmt.Fprintln(p.Out, msg)
}

// Finish moves the cursor past the status lines.
func (p *Printer) Finish() {
	if p == nil || !p.TTY || !p.drawn || p.Out == nil {
		return
	}
	fmt.Fprintln(p.Out)
	p.drawn = false
}

func (p *Printer) draw(s scan.Snapshot) {
	if p.drawn {
		fmt.Fprint(p.Out, "\033[A\033[2K\033[A\033[2K")
	}
	a, b := Format(s)
	fmt.Fprintf(p.Out, "%s\n%s", a, b)
	p.drawn = true
}

func (p *Printer) clear() {
	if p.TTY && p.drawn {
		fmt.Fprint(p.Out, "\033[A\033[2K\033[A\033[2K\r")
		p.drawn = false
	}
}
