package report

import (
	"encoding/csv"
	"io"
	"strconv"

	"github.com/klpst/disk-surface-scan/internal/scan"
)

// CSV streams one row per block. The header is written by NewCSV.
type CSV struct {
	w *csv.Writer
	n int
}

// NewCSV writes the header to w.
func NewCSV(w io.Writer) (*CSV, error) {
	cw := csv.NewWriter(w)
	err := cw.Write([]string{
		"phase", "seq", "block", "lba", "offset", "bytes",
		"latency_ms", "mb_s", "bucket", "status", "retries", "error",
	})
	if err != nil {
		return nil, err
	}
	cw.Flush()
	return &CSV{w: cw}, cw.Error()
}

// Write appends one block. The writer flushes every 32 rows so a crash or
// Ctrl+C still leaves a usable file.
func (c *CSV) Write(r scan.Result) error {
	if c == nil {
		return nil
	}
	ms := float64(r.Latency) / 1e6
	err := c.w.Write([]string{
		r.Phase,
		strconv.Itoa(r.Seq),
		strconv.Itoa(r.Spatial),
		strconv.FormatUint(r.LBA, 10),
		strconv.FormatInt(r.Offset, 10),
		strconv.Itoa(r.Length),
		strconv.FormatFloat(ms, 'f', 3, 64),
		strconv.FormatFloat(r.MBs, 'f', 3, 64),
		r.Bucket.Label(),
		r.Status,
		strconv.Itoa(r.Retries),
		sanitize(r.Error),
	})
	if err != nil {
		return err
	}
	c.n++
	if c.n%32 == 0 {
		c.w.Flush()
		return c.w.Error()
	}
	return nil
}

// Flush pushes any buffered rows.
func (c *CSV) Flush() error {
	if c == nil {
		return nil
	}
	c.w.Flush()
	return c.w.Error()
}

func sanitize(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\n', '\r', '\t':
			out = append(out, ' ')
		default:
			out = append(out, s[i])
		}
	}
	return string(out)
}
