// Package smart optionally runs smartctl. It is not required. On macOS, SMART
// over USB is usually blocked by the USB bridge, whether the drive is a
// retail external disk or sits in a separate enclosure. The scan still finishes
// when smartctl is missing or the bridge refuses the command.
package smart

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// Section is the text included in the report. Summary is one line for the
// terminal, after the scan.
type Section struct {
	Available bool
	Title     string
	Text      string
	Summary   string
}

// usbSMART explains why a USB-attached disk often has no SMART data on macOS.
// The bridge is the limit for both a retail external drive and a drive in a
// separate enclosure.
const usbSMART = "On macOS, SMART over USB is usually unavailable without a third-party driver. " +
	"That applies to external USB drives and to drives in a separate enclosure: the USB bridge is what blocks it. " +
	"To read SMART anyway, use another operating system, for example CrystalDiskInfo on Windows or `smartctl -d sat` on Linux."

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
			Title:   "SMART unavailable",
			Summary: "SMART: smartctl is not installed (optional).",
			Text: "smartctl is not installed, so SMART data was not read.\n" +
				usbSMART + "\n" +
				"Install smartmontools if you want this machine to try (brew install smartmontools). It is optional.",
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
				summary := "SMART: smartctl read the disk (" + cmd + ")."
				if failing(text) {
					title = "SMART data from smartctl (the drive reports a problem)"
					summary = "SMART: the drive reports a problem (" + cmd + ")."
				}
				var b strings.Builder
				b.WriteString("$ ")
				b.WriteString(cmd)
				b.WriteString("\n")
				b.WriteString(text)
				if !strings.HasSuffix(text, "\n") {
					b.WriteByte('\n')
				}
				return Section{Available: true, Title: title, Summary: summary, Text: b.String()}
			}
			if text != "" {
				notes = append(notes, cmd+" (exit "+fmt.Sprint(code)+")\n"+trim(text, 1200))
			} else if runErr != nil {
				notes = append(notes, cmd+": "+runErr.Error())
			}
		}
	}
	var b strings.Builder
	b.WriteString("SMART is unavailable for this device.\n")
	b.WriteString(usbSMART)
	b.WriteString("\n")
	if len(notes) > 0 {
		b.WriteString("\nsmartctl was tried. The failure was:\n\n")
		b.WriteString(strings.Join(notes, "\n\n"))
		b.WriteString("\n")
	} else {
		b.WriteString("\nsmartctl was installed but returned no SMART data.\n")
	}
	return Section{
		Title:   "SMART unavailable",
		Summary: "SMART: unavailable (smartctl -a, then smartctl -a -d sat, did not return SMART data).",
		Text:    b.String(),
	}
}

// Skip is the section used for regular files and for scans that did not ask.
func Skip(text, summary string) Section {
	return Section{Title: "SMART", Text: text, Summary: summary}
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
