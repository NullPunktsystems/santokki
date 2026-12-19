// SPDX-License-Identifier: Unlicense OR MIT

package unit_test

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/santokki/unit"
)

func TestMetricNaNAndInfSafe(t *testing.T) {
	nan := float32(math.NaN())
	inf := float32(math.Inf(1))
	ninf := float32(math.Inf(-1))

	m := unit.Metric{PxPerDp: 2, PxPerSp: 2}
	for _, v := range []unit.Dp{unit.Dp(nan), unit.Dp(inf), unit.Dp(ninf)} {
		if got := m.Dp(v); got != 0 {
			t.Errorf("Metric.Dp(%v) = %d, want 0", v, got)
		}
	}
	for _, v := range []unit.Sp{unit.Sp(nan), unit.Sp(inf), unit.Sp(ninf)} {
		if got := m.Sp(v); got != 0 {
			t.Errorf("Metric.Sp(%v) = %d, want 0", v, got)
		}
	}

	badMetric := unit.Metric{PxPerDp: nan, PxPerSp: inf}
	if got := badMetric.Dp(12); got != 12 {
		t.Errorf("NaN-scale Metric.Dp(12) = %d, want 12 (fallback scale 1)", got)
	}
	if got := badMetric.Sp(12); got != 12 {
		t.Errorf("Inf-scale Metric.Sp(12) = %d, want 12 (fallback scale 1)", got)
	}
}
