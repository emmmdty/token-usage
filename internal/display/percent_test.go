package display

import (
	"math"
	"testing"
)

func TestPercentValue(t *testing.T) {
	tests := []struct {
		in   float64
		want string
	}{
		{0, "0"},
		{35, "35"},
		{35.0, "35"},
		{99.6, "99.6"},
		{99.64, "99.64"},
		{99.646, "99.65"},
		{0.4, "0.4"},
		{0.004, "<0.01"},
		{99.996, "100"},
		{-0.004, "0"},
		{-5, "0"},
		{math.Copysign(0, -1), "0"},
		{100, "100"},
	}
	for _, tt := range tests {
		if got := PercentValue(tt.in); got != tt.want {
			t.Errorf("PercentValue(%v) = %q, want %q", tt.in, got, tt.want)
		}
	}
	if got := Percent(99.6); got != "99.6%" {
		t.Errorf("Percent(99.6) = %q, want 99.6%%", got)
	}
	for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if got := PercentValue(v); got != "0" {
			t.Errorf("PercentValue(%v) = %q, want 0", v, got)
		}
	}
}
