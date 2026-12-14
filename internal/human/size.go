// Package human parses and prints byte sizes the way disks are usually described.
package human

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
)

// ParseBytes parses a size such as 128KiB, 10GiB, 1.5MB, or a bare byte count.
// SI prefixes (KB, MB, GB, TB) are powers of 1000. Binary prefixes (KiB, MiB,
// GiB, TiB) are powers of 1024. A trailing B is optional, and K/M/G/T alone
// mean the SI unit.
func ParseBytes(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty size")
	}
	i := 0
	for i < len(s) {
		r := rune(s[i])
		if unicode.IsDigit(r) || s[i] == '.' {
			i++
			continue
		}
		break
	}
	numPart := s[:i]
	unit := strings.TrimSpace(s[i:])
	if numPart == "" || numPart == "." {
		return 0, fmt.Errorf("invalid size %q", s)
	}
	val, err := strconv.ParseFloat(numPart, 64)
	if err != nil || val < 0 || math.IsNaN(val) || math.IsInf(val, 0) {
		return 0, fmt.Errorf("invalid size %q", s)
	}
	mult, err := unitMultiplier(unit)
	if err != nil {
		return 0, fmt.Errorf("invalid size %q: %w", s, err)
	}
	bytes := val * mult
	if bytes > float64(math.MaxInt64) {
		return 0, fmt.Errorf("size %q is too large", s)
	}
	return int64(math.Round(bytes)), nil
}

func unitMultiplier(unit string) (float64, error) {
	switch strings.ToLower(strings.TrimSpace(unit)) {
	case "", "b":
		return 1, nil
	case "k", "kb":
		return 1e3, nil
	case "ki", "kib":
		return 1024, nil
	case "m", "mb":
		return 1e6, nil
	case "mi", "mib":
		return 1024 * 1024, nil
	case "g", "gb":
		return 1e9, nil
	case "gi", "gib":
		return 1024 * 1024 * 1024, nil
	case "t", "tb":
		return 1e12, nil
	case "ti", "tib":
		return 1024 * 1024 * 1024 * 1024, nil
	default:
		return 0, fmt.Errorf("unknown unit %q", unit)
	}
}

// FormatIEC prints n in binary units (powers of 1024). Block sizes are chosen
// that way (128 KiB), so the report should not relabel them as 131.1 KB.
func FormatIEC(n int64) string {
	if n < 0 {
		return fmt.Sprintf("%d B", n)
	}
	f := float64(n)
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	i := 0
	for f >= 1024 && i < len(units)-1 {
		f /= 1024
		i++
	}
	if i == 0 || f == math.Trunc(f) {
		if i == 0 {
			return fmt.Sprintf("%d B", n)
		}
		return fmt.Sprintf("%.0f %s", f, units[i])
	}
	return fmt.Sprintf("%.1f %s", f, units[i])
}

// FormatBytes prints n in decimal units (powers of 1000), matching how drive
// makers label capacity.
func FormatBytes(n int64) string {
	if n < 0 {
		return fmt.Sprintf("%d B", n)
	}
	f := float64(n)
	units := []string{"B", "KB", "MB", "GB", "TB", "PB"}
	i := 0
	for f >= 1000 && i < len(units)-1 {
		f /= 1000
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", f, units[i])
}

// FormatInt prints n with thousands separators.
func FormatInt(n uint64) string {
	s := strconv.FormatUint(n, 10)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	pre := len(s) % 3
	if pre == 0 {
		pre = 3
	}
	b.WriteString(s[:pre])
	for i := pre; i < len(s); i += 3 {
		b.WriteByte(',')
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

// FormatETA prints a remaining duration as a short clock, rounded to a second.
func FormatETA(seconds float64) string {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 {
		return "unknown"
	}
	if seconds > 3600*1000 {
		return "unknown"
	}
	total := int64(seconds + 0.5)
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	if h > 0 {
		return fmt.Sprintf("%dh%02dm", h, m)
	}
	if m > 0 {
		return fmt.Sprintf("%dm%02ds", m, s)
	}
	return fmt.Sprintf("%ds", s)
}
