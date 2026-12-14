// Package smart optionally runs smartctl. It is not required: macOS usually
// cannot read SMART attributes through a USB enclosure, and the scan must
// still finish when the tool is absent.
package smart

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// Section is the text included in the report.
type Section struct {
	Available bool
	Title     string
	Text      string
}

const attemptTimeout = 20 * time.Second

// lookPath and run are replaced by tests.
var (
	lookPath = exec.LookPath
	run      = runCommand
)

// Collect tries smartctl against the block device, then the raw device, and
// for each of those tries the default driver and `-d sat` (the usual USB
// bridge). The first response that actually contains SMART data wins.
func Collect(nodes ...string) Section {
	path, err := lookPath("smartctl")
	if err != nil {
		return Section{
			Title: "SMART unavailable",
			Text: "smartctl is not installed, so SMART data was not read.\n" +
				"On macOS a USB enclosure usually cannot pass SMART even when smartctl is installed.\n" +
				"Install smartmontools if you want to try (brew install smartmontools). It is optional.",
		}
	}
	var notes []string
	seen := map[string]bool{}
	for _, node := range nodes {
		node = strings.TrimSpace(node)
		if node == "" || seen[node] {
			continue
		}
		seen[node] = true
		for _, devType := range []string{"", "sat"} {
			args := []string{"-a"}
			if devType != "" {
				args = append(args, "-d", devType)
			}
			args = append(args, node)
			ctx, cancel := context.WithTimeout(context.Background(), attemptTimeout)
			out, code, runErr := run(ctx, path, args...)
			cancel()
			cmd := "smartctl " + strings.Join(args, " ")
			if runErr != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
				notes = append(notes, cmd+" timed out")
				continue
			}
			text := string(out)
			if useful(text) {
				title := "SMART data from smartctl"
				if failing(text) {
					title = "SMART data from smartctl (the drive reports a problem)"
				}
				var b strings.Builder
				b.WriteString("$ ")
				b.WriteString(cmd)
				b.WriteString("\n")
				b.WriteString(text)
				if !strings.HasSuffix(text, "\n") {
					b.WriteByte('\n')
				}
				return Section{Available: true, Title: title, Text: b.String()}
			}
			if text != "" {
				notes = append(notes, cmd+" (exit "+fmt.Sprint(code)+")\n"+trim(text, 1200))
			} else if runErr != nil {
				notes = append(notes, cmd+": "+runErr.Error())
			}
		}
	}
	var b strings.Builder
	b.WriteString("SMART is unavailable for this device. That is the usual result for a USB enclosure on macOS.\n")
	if len(notes) > 0 {
		b.WriteString("\n")
		b.WriteString(strings.Join(notes, "\n\n"))
	}
	return Section{Title: "SMART unavailable", Text: b.String()}
}

// Skip is the section used for regular files and for scans that did not ask.
func Skip(reason string) Section {
	return Section{Title: "SMART", Text: reason}
}

func useful(out string) bool {
	return strings.Contains(out, "START OF INFORMATION SECTION") ||
		strings.Contains(out, "SMART overall-health") ||
		strings.Contains(out, "SMART Status command") ||
		strings.Contains(out, "SMART support is: Available")
}

func failing(out string) bool {
	u := strings.ToUpper(out)
	return strings.Contains(u, "FAILING") || strings.Contains(u, "FAILED") || strings.Contains(out, "SMART overall-health self-assessment test result: FAILED")
}

func trim(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "\n…"
}

func runCommand(ctx context.Context, name string, args ...string) ([]byte, int, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return out, 0, nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return out, ee.ExitCode(), nil
	}
	return out, -1, err
}
