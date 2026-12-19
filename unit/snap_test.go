// SPDX-License-Identifier: Unlicense OR MIT

package unit

import (
	"math"
	"testing"
)

func TestFractionalHiDPISnapAndHairline(t *testing.T) {
	t.Parallel()

	scales := []float32{1.0, 1.25, 1.5, 1.75, 2.0}
	for _, s := range scales {
		m := Metric{PxPerDp: s, PxPerSp: s}
		if got := m.HairlinePx(); got != 1 {
			t.Fatalf("scale %.2f HairlinePx = %d, want 1", s, got)
		}
		if got := m.SnapPx(m.HairlineDp()); got != 1 {
			t.Fatalf("scale %.2f SnapPx(HairlineDp) = %d, want 1", s, got)
		}
		// Small positive dp must never vanish to 0px.
		if got := m.SnapPx(0.2); got != 1 {
			t.Fatalf("scale %.2f SnapPx(0.2) = %d, want 1", s, got)
		}
		if got := m.SnapPx(-0.2); got != -1 {
			t.Fatalf("scale %.2f SnapPx(-0.2) = %d, want -1", s, got)
		}
		// Odd stroke centers land on +0.5px; even stroke centers land on integers.
		c1 := m.SnapStrokeCenter(10, 1)
		if math.Abs(float64(c1-float32(math.Round(float64(10*s)))-0.5)) > 1e-5 {
			t.Fatalf("scale %.2f SnapStrokeCenter(10,1) = %v", s, c1)
		}
		c2 := m.SnapStrokeCenter(10, 2)
		if c2 != float32(math.Round(float64(10*s))) {
			t.Fatalf("scale %.2f SnapStrokeCenter(10,2) = %v", s, c2)
		}
	}

	// NaN / Inf safety.
	m := Metric{PxPerDp: 1.5, PxPerSp: 1.5}
	nan := Dp(math.NaN())
	inf := Dp(math.Inf(1))
	if m.SnapPx(nan) != 0 || m.SnapPx(inf) != 0 || m.SnapF32(nan) != 0 || m.SnapF32(inf) != 0 {
		t.Fatalf("expected non-finite values to snap safely to 0")
	}
}
