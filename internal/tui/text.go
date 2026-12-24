package tui

import (
	"strings"

	"github.com/mattn/go-runewidth"
)

// displayCond counts ambiguous-width glyphs as one cell. Terminals reliably
// agree on CJK wide characters, but box-drawing/blocks/ellipsis vary by
// locale; single-cell accounting keeps our column math deterministic.
var displayCond = &runewidth.Condition{EastAsianWidth: false}

// DisplayWidth returns the terminal column width of s.
func DisplayWidth(s string) int {
	return displayCond.StringWidth(s)
}

// PadRight pads s with spaces to at least width display columns.
func PadRight(s string, width int) string {
	sw := DisplayWidth(s)
	if sw >= width {
		return s
	}
	return s + strings.Repeat(" ", width-sw)
}

// PadLeft pads s with leading spaces to at least width display columns.
func PadLeft(s string, width int) string {
	sw := DisplayWidth(s)
	if sw >= width {
		return s
	}
	return strings.Repeat(" ", width-sw) + s
}

// Truncate shortens s to at most width display columns, appending ellipsis
// when truncation is needed. Wide CJK characters are never split.
func Truncate(s string, width int, ellipsis string) string {
	if width <= 0 {
		return ""
	}
	if DisplayWidth(s) <= width {
		return s
	}
	ew := DisplayWidth(ellipsis)
	if ew > width {
		return truncateRunes(ellipsis, width)
	}
	limit := width - ew
	var b strings.Builder
	b.Grow(len(s))
	w := 0
	for _, r := range s {
		rw := displayCond.RuneWidth(r)
		if w+rw > limit {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	b.WriteString(ellipsis)
	return b.String()
}

func truncateRunes(s string, width int) string {
	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := displayCond.RuneWidth(r)
		if w+rw > width {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	return b.String()
}

// padRight is kept for package-local callers and tests.
func padRight(s string, width int) string {
	return PadRight(s, width)
}
