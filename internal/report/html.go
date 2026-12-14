package report

import (
	"bytes"
	"fmt"
	"html/template"
	"io"
	"os"
	"time"

	"github.com/klpst/disk-surface-scan/internal/buckets"
	"github.com/klpst/disk-surface-scan/internal/human"
	"github.com/klpst/disk-surface-scan/internal/scan"
)

// KV is one row in the parameter table.
type KV struct {
	Key   string
	Value string
}

// Input is the finished scan plus the disk description. The HTML and the SVG
// are built from this struct; nothing is fetched from the network.
type Input struct {
	Version       string
	Generated     time.Time
	Partial       bool
	PartialReason string
	Mode          string
	Target        string
	Model         string
	Size          int64
	Where         string
	Protocol      string
	Media         string
	Node          string
	RawNode       string
	CacheNote     string
	Params        []KV
	Counts        buckets.Counts
	Verify        buckets.Counts
	DidVerify     bool
	SlowMS        float64
	Slow          []scan.Result
	SlowOmitted   uint64
	Points        []scan.Point
	Cells         []scan.Cell
	MapCols       int
	MapRows       int
	Warnings      []string
	SmartTitle    string
	SmartText     string
	OKBytes       int64
	AvgMBs        float64
	Min           time.Duration
	Max           time.Duration
	Elapsed       time.Duration
	BlockBytes    int
	BlockCount    int
}

type view struct {
	Input
	Buckets    []bucketRow
	VerifyRows []bucketRow
	Notes      []string
	Graph      template.HTML
	Map        template.HTML
	HasGraph   bool
	HasMap     bool
	Generated  string
	Elapsed    string
	Avg        string
	MinMS      string
	MaxMS      string
	SizeText   string
	OKText     string
}

type bucketRow struct {
	Label   string
	Range   string
	Count   uint64
	Percent string
	Color   string
	Width   string
}

// Render writes a single self-contained HTML file.
func Render(w io.Writer, in Input) error {
	if in.Generated.IsZero() {
		in.Generated = time.Now()
	}
	if in.Version == "" {
		in.Version = "0.1.0"
	}
	if in.SmartTitle == "" {
		in.SmartTitle = "SMART"
	}
	v := view{
		Input:     in,
		Notes:     Interpret(in.Counts, in.BlockBytes, in.Points),
		Buckets:   bucketRows(in.Counts),
		Generated: in.Generated.Format(time.RFC3339),
		Elapsed:   in.Elapsed.Round(time.Millisecond).String(),
		Avg:       fmt.Sprintf("%.1f", in.AvgMBs),
		MinMS:     fmt.Sprintf("%.3f", float64(in.Min)/float64(time.Millisecond)),
		MaxMS:     fmt.Sprintf("%.3f", float64(in.Max)/float64(time.Millisecond)),
		SizeText:  human.FormatBytes(in.Size),
		OKText:    human.FormatBytes(in.OKBytes),
	}
	if in.DidVerify {
		v.VerifyRows = bucketRows(in.Verify)
	}
	if svg := speedSVG(in.Points); svg != "" {
		v.Graph = template.HTML(svg)
		v.HasGraph = true
	}
	if svg := mapSVG(in.Cells, in.MapCols, in.MapRows); svg != "" {
		v.Map = template.HTML(svg)
		v.HasMap = true
	}
	return page.Execute(w, v)
}

// WriteFile renders the report to path, replacing the file only after the
// template succeeds.
func WriteFile(path string, in Input) error {
	var buf bytes.Buffer
	if err := Render(&buf, in); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

func bucketRows(c buckets.Counts) []bucketRow {
	total := c.Total()
	out := make([]bucketRow, 0, buckets.Count)
	for _, id := range buckets.All() {
		n := c[id]
		pct := 0.0
		if total > 0 {
			pct = float64(n) / float64(total) * 100
		}
		width := pct
		if n > 0 && width < 0.8 {
			width = 0.8
		}
		out = append(out, bucketRow{
			Label:   id.Label(),
			Range:   id.Range(),
			Count:   n,
			Percent: fmt.Sprintf("%.2f%%", pct),
			Color:   id.Color(),
			Width:   fmt.Sprintf("%.2f%%", width),
		})
	}
	return out
}

var page = template.Must(template.New("report").Funcs(template.FuncMap{
	"n": func(v uint64) string { return human.FormatInt(v) },
	"ms": func(d time.Duration) string {
		return fmt.Sprintf("%.3f", float64(d)/float64(time.Millisecond))
	},
	"mbs": func(v float64) string { return fmt.Sprintf("%.3f", v) },
	"lba": func(v uint64) string { return human.FormatInt(v) },
}).Parse(pageHTML))

const pageHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Mode}} — {{.Target}}</title>
<style>
  :root { color-scheme: light; }
  body { margin: 0; font: 15px/1.45 -apple-system, BlinkMacSystemFont, "Segoe UI", Helvetica, Arial, sans-serif; color: #1c1c1c; background: #f3f3f1; }
  main { max-width: 980px; margin: 0 auto; padding: 28px 20px 64px; }
  h1 { font-size: 1.55rem; margin: 0 0 4px; }
  h2 { font-size: 1.15rem; margin: 28px 0 8px; }
  p, li { margin: 0.4em 0; }
  .sub { color: #555; margin-bottom: 18px; }
  .banner { background: #fff4d6; border: 1px solid #e0b44a; padding: 10px 12px; border-radius: 6px; margin: 12px 0; }
  .warn { background: #fdecea; border: 1px solid #e6b0aa; padding: 8px 12px; border-radius: 6px; margin: 8px 0; }
  table { border-collapse: collapse; width: 100%; background: #fff; }
  th, td { text-align: left; padding: 6px 8px; border-bottom: 1px solid #e6e6e6; vertical-align: top; }
  th { font-weight: 600; background: #fafafa; }
  .meta td:first-child { width: 220px; color: #444; }
  .num { text-align: right; font-variant-numeric: tabular-nums; }
  .bar { height: 10px; background: #eee; border-radius: 5px; overflow: hidden; min-width: 80px; }
  .bar > span { display: block; height: 100%; }
  .swatch { display: inline-block; width: 12px; height: 12px; border-radius: 2px; margin-right: 6px; vertical-align: -1px; border: 1px solid rgba(0,0,0,.15); }
  figure { margin: 8px 0 0; background: #fff; border: 1px solid #e6e6e6; border-radius: 6px; padding: 8px; overflow-x: auto; }
  figure svg { width: 100%; height: auto; display: block; }
  pre { white-space: pre-wrap; word-break: break-word; background: #fff; border: 1px solid #e6e6e6; border-radius: 6px; padding: 12px; font: 12px/1.4 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; }
  .cards { display: flex; flex-wrap: wrap; gap: 8px; margin: 8px 0 0; }
  .card { background: #fff; border: 1px solid #e6e6e6; border-radius: 6px; padding: 8px 12px; min-width: 140px; }
  .card b { display: block; font-size: 1.05rem; }
  .muted { color: #666; }
  caption { text-align: left; font-weight: 600; margin-bottom: 6px; }
</style>
</head>
<body>
<main>
  <h1>{{.Mode}}</h1>
  <p class="sub">{{.Target}}{{if .Model}} · {{.Model}}{{end}} · disk-surface-scan {{.Version}}</p>
  {{if .Partial}}<div class="banner">Partial report. {{.PartialReason}}</div>{{end}}
  {{range .Warnings}}<div class="warn">{{.}}</div>{{end}}

  <h2>How to read this</h2>
  {{range .Notes}}<p>{{.}}</p>{{end}}

  <div class="cards">
    <div class="card"><span class="muted">Blocks</span><b>{{n .Counts.Total}}</b></div>
    <div class="card"><span class="muted">Transferred</span><b>{{.OKText}}</b></div>
    <div class="card"><span class="muted">Average</span><b>{{.Avg}} MB/s</b></div>
    <div class="card"><span class="muted">Elapsed</span><b>{{.Elapsed}}</b></div>
    <div class="card"><span class="muted">Latency</span><b>{{.MinMS}}–{{.MaxMS}} ms</b></div>
  </div>

  <h2>Disk and parameters</h2>
  <table class="meta">
    <tbody>
      <tr><td>Target</td><td>{{.Target}}</td></tr>
      {{if .Model}}<tr><td>Model</td><td>{{.Model}}</td></tr>{{end}}
      {{if .SizeText}}<tr><td>Size</td><td>{{.SizeText}}</td></tr>{{end}}
      {{if .Where}}<tr><td>Where</td><td>{{.Where}}</td></tr>{{end}}
      {{if .Protocol}}<tr><td>Protocol</td><td>{{.Protocol}}</td></tr>{{end}}
      {{if .Media}}<tr><td>Media</td><td>{{.Media}}</td></tr>{{end}}
      {{if .Node}}<tr><td>Device node</td><td>{{.Node}}</td></tr>{{end}}
      {{if .RawNode}}<tr><td>Raw device</td><td>{{.RawNode}}</td></tr>{{end}}
      {{if .CacheNote}}<tr><td>Caching</td><td>{{.CacheNote}}</td></tr>{{end}}
      <tr><td>Generated</td><td>{{.Generated}}</td></tr>
      {{range .Params}}<tr><td>{{.Key}}</td><td>{{.Value}}</td></tr>{{end}}
    </tbody>
  </table>

  <h2>Latency buckets</h2>
  <table>
    <thead><tr><th>Bucket</th><th>Range</th><th class="num">Blocks</th><th class="num">Share</th><th>Share</th></tr></thead>
    <tbody>
    {{range .Buckets}}
      <tr>
        <td><span class="swatch" style="background:{{.Color}}"></span>{{.Label}}</td>
        <td>{{.Range}}</td>
        <td class="num">{{n .Count}}</td>
        <td class="num">{{.Percent}}</td>
        <td><div class="bar"><span style="width:{{.Width}};background:{{.Color}}"></span></div></td>
      </tr>
    {{end}}
    </tbody>
  </table>

  <h2>Speed across the surface</h2>
  <p class="muted">Megabytes per second (1 MB = 1,000,000 bytes) against position. Each point is the successful transfers in that slice of the disk. Average speed is total successful bytes divided by their service time, not a mean of the points.</p>
  {{if .HasGraph}}<figure>{{.Graph}}</figure>{{else}}<p>No speed samples.</p>{{end}}

  <h2>Block map</h2>
  <p class="muted">Left to right, then top to bottom, from the first LBA in the test to the last. A cell shows the worst block in that stretch. Hover a cell for its range.</p>
  {{if .HasMap}}<figure>{{.Map}}</figure>{{else}}<p>No map.</p>{{end}}

  {{if .DidVerify}}
  <h2>Verify pass</h2>
  <p class="muted">The verify pass reads the pattern back. It is not part of the speed graph above.</p>
  <table>
    <thead><tr><th>Bucket</th><th>Range</th><th class="num">Blocks</th><th class="num">Share</th></tr></thead>
    <tbody>
    {{range .VerifyRows}}
      <tr>
        <td><span class="swatch" style="background:{{.Color}}"></span>{{.Label}}</td>
        <td>{{.Range}}</td>
        <td class="num">{{n .Count}}</td>
        <td class="num">{{.Percent}}</td>
      </tr>
    {{end}}
    </tbody>
  </table>
  {{end}}

  <h2>Slow blocks and errors</h2>
  <p class="muted">Listed when latency is at least {{.SlowMS}} ms, or the block failed. The CSV has every block.{{if .SlowOmitted}} {{n .SlowOmitted}} further slow or failed blocks are only in the CSV.{{end}}</p>
  {{if .Slow}}
  <table>
    <thead><tr><th>Phase</th><th class="num">LBA</th><th class="num">Offset</th><th class="num">Bytes</th><th class="num">ms</th><th class="num">MB/s</th><th>Bucket</th><th>Status</th><th>Retries</th><th>Detail</th></tr></thead>
    <tbody>
    {{range .Slow}}
      <tr>
        <td>{{.Phase}}</td>
        <td class="num">{{lba .LBA}}</td>
        <td class="num">{{.Offset}}</td>
        <td class="num">{{.Length}}</td>
        <td class="num">{{ms .Latency}}</td>
        <td class="num">{{mbs .MBs}}</td>
        <td>{{.Bucket.Label}}</td>
        <td>{{.Status}}</td>
        <td class="num">{{.Retries}}</td>
        <td>{{.Error}}</td>
      </tr>
    {{end}}
    </tbody>
  </table>
  {{else}}<p>None.</p>{{end}}

  <h2>{{.SmartTitle}}</h2>
  <pre>{{.SmartText}}</pre>
</main>
</body>
</html>
`
