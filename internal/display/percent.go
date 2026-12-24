package display

import (
	"math"
	"strconv"
	"strings"
)

// PercentDecimals is the maximum number of decimal places shown for quota
// percentages. Raw provider values keep their full precision; formatting only
// rounds at the display edge.
const PercentDecimals = 2

// PercentValue formats a percentage number with up to two decimal places,
// trimming trailing zeros. A positive value that rounds to zero shows "<0.01"
// so an almost-empty window never looks exactly exhausted.
func PercentValue(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return "0"
	}
	scale := math.Pow10(PercentDecimals)
	rounded := math.Round(v*scale) / scale
	if rounded == 0 {
		return "<0.01"
	}
	s := strconv.FormatFloat(rounded, 'f', PercentDecimals, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "-0" || s == "" {
		return "0"
	}
	return s
}

// Percent formats a percentage value with a trailing percent sign.
func Percent(v float64) string {
	return PercentValue(v) + "%"
}
