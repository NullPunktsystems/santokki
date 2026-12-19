// SPDX-License-Identifier: Unlicense OR MIT

package unit

import "math"

// SnapPx converts v dp into an exact integer physical pixel distance at
// fractional HiDPI scales (125%, 150%, 175%, 200%). Non-finite values return 0.
// Non-zero values whose scaled magnitude is < 1px clamp to +/-1px so thin
// borders and indicators never vanish at fractional DPI scales.
func (c Metric) SnapPx(v Dp) int {
	if v == 0 {
		return 0
	}
	f := float64(nonZero(c.PxPerDp)) * float64(v)
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	r := int(math.Round(f))
	if r == 0 {
		if f > 0 {
			return 1
		}
		return -1
	}
	return r
}

// SnapF32 converts v dp into an integer-snapped float32 pixel coordinate.
// Non-finite values return 0.
func (c Metric) SnapF32(v Dp) float32 {
	f := float64(nonZero(c.PxPerDp)) * float64(v)
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return float32(math.Round(f))
}

// SnapStrokeCenter returns a pixel-aligned stroke centerline coordinate so
// odd-width strokes (such as 1px hairlines) land on pixel centers (+0.5px)
// and even-width strokes land on pixel boundaries (+0.0px).
func (c Metric) SnapStrokeCenter(v Dp, strokePx int) float32 {
	base := c.SnapF32(v)
	if strokePx&1 != 0 {
		return base + 0.5
	}
	return base
}

// HairlinePx returns the crisp 1-physical-pixel divider width (always 1)
// regardless of fractional HiDPI scaling (125%, 150%, 175%, 200%).
func (c Metric) HairlinePx() int {
	return 1
}

// HairlineDp returns the exact Dp value corresponding to 1 physical pixel at
// the current Metric scale.
func (c Metric) HairlineDp() Dp {
	s := nonZero(c.PxPerDp)
	if math.IsNaN(float64(s)) || math.IsInf(float64(s), 0) || s <= 0 {
		return 1
	}
	return Dp(1.0 / s)
}
