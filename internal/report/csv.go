package report

import (
	"encoding/csv"
	"io"
	"strconv"

	"github.com/klpst/disk-surface-scan/internal/buckets"
	"github.com/klpst/disk-surface-scan/internal/scan"
)

// CSV streams one row per block. The header is written by NewCSV.
type CSV struct {
	w     *csv.Writer
	n     int
	scale buckets.Scale
}

// NewCSV writes the header to w. scale labels the bucket column. A zero
// Scale uses the hard-disk names. Pass the same scale the report uses.
func NewCSV(w io.Writer, scale buckets.Scale) (*CSV, error) {
	cw := csv.NewWriter(w)
	err := cw.Write([]string{
		"phase", "seq", "block", "lba", "offset", "bytes",
		"latency_ms", "mb_s", "bucket", "status", "retries", "error",
	})
	if err != nil {
		return nil, err
	}
	cw.Flush()
	return &CSV{w: cw, scale: scale}, cw.Error()
}

// Use switches the bucket labels. Call it before the first row when the
// scale is chosen after the file is created.
func (c *CSV) Use(scale buckets.Scale) {
	if c == nil {
		return
	}
	c.scale = scale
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
		c.scale.Label(r.Bucket),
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
