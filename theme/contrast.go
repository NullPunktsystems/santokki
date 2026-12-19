// SPDX-License-Identifier: Apache-2.0

package theme

import (
	"image/color"
	"math"
)

const (
	// ContrastMinAA is the WCAG 2.1 Level AA minimum contrast ratio for normal body text (4.5:1).
	ContrastMinAA = 4.5
	// ContrastMinAALarge is the WCAG 2.1 Level AA minimum contrast ratio for large text / UI components (3.0:1).
	ContrastMinAALarge = 3.0
	// ContrastMinAAA is the WCAG 2.1 Level AAA minimum contrast ratio for normal body text (7.0:1).
	ContrastMinAAA = 7.0
	// ContrastMinAAALarge is the WCAG 2.1 Level AAA minimum contrast ratio for large text (4.5:1).
	ContrastMinAAALarge = 4.5
)

var srgbLinearLUT [256]float64

func init() {
	for i := 0; i < 256; i++ {
		v := float64(i) / 255.0
		if v <= 0.04045 {
			srgbLinearLUT[i] = v / 12.92
		} else {
			srgbLinearLUT[i] = math.Pow((v+0.055)/1.055, 2.4)
		}
	}
}

// CompositeOver alpha-composites non-premultiplied foreground fg over opaque
// background bg in sRGB space at 0 allocs/op.
func CompositeOver(fg, bg color.NRGBA) color.NRGBA {
	if fg.A == 255 {
		return fg
	}
	if fg.A == 0 {
		return color.NRGBA{R: bg.R, G: bg.G, B: bg.B, A: 255}
	}
	a := uint32(fg.A)
	inv := 255 - a
	return color.NRGBA{
		R: uint8((uint32(fg.R)*a + uint32(bg.R)*inv + 127) / 255),
		G: uint8((uint32(fg.G)*a + uint32(bg.G)*inv + 127) / 255),
		B: uint8((uint32(fg.B)*a + uint32(bg.B)*inv + 127) / 255),
		A: 255,
	}
}

// RelativeLuminance computes exact WCAG 2.1 sRGB relative luminance in [0, 1]
// using a precomputed 256-entry linearization table at 0 allocs/op.
//
//syubil:no_nan
func RelativeLuminance(c color.NRGBA) float64 {
	return 0.2126*srgbLinearLUT[c.R] + 0.7152*srgbLinearLUT[c.G] + 0.0722*srgbLinearLUT[c.B]
}

// ContrastRatio computes the WCAG 2.1 contrast ratio between fg and bg in [1, 21].
// If fg is translucent (fg.A < 255), fg is alpha-composited over bg first.
//
//syubil:no_nan
func ContrastRatio(fg, bg color.NRGBA) float64 {
	if fg.A < 255 {
		fg = CompositeOver(fg, bg)
	}
	l1 := RelativeLuminance(fg)
	l2 := RelativeLuminance(bg)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

// MeetsAA reports whether fg over bg meets WCAG 2.1 Level AA for normal text (>= 4.5:1).
func MeetsAA(fg, bg color.NRGBA) bool {
	return ContrastRatio(fg, bg) >= ContrastMinAA
}

// MeetsAALarge reports whether fg over bg meets WCAG 2.1 Level AA for large text / UI (>= 3.0:1).
func MeetsAALarge(fg, bg color.NRGBA) bool {
	return ContrastRatio(fg, bg) >= ContrastMinAALarge
}

// MeetsAAA reports whether fg over bg meets WCAG 2.1 Level AAA for normal text (>= 7.0:1).
func MeetsAAA(fg, bg color.NRGBA) bool {
	return ContrastRatio(fg, bg) >= ContrastMinAAA
}

// MeetsAAALarge reports whether fg over bg meets WCAG 2.1 Level AAA for large text (>= 4.5:1).
func MeetsAAALarge(fg, bg color.NRGBA) bool {
	return ContrastRatio(fg, bg) >= ContrastMinAAALarge
}

// BestForeground picks whichever of darkCandidate or lightCandidate achieves
// the higher WCAG 2.1 contrast ratio against bg.
func BestForeground(bg, darkCandidate, lightCandidate color.NRGBA) color.NRGBA {
	if ContrastRatio(darkCandidate, bg) >= ContrastRatio(lightCandidate, bg) {
		return darkCandidate
	}
	return lightCandidate
}

// ContrastViolation describes a token pair that failed a WCAG contrast threshold.
type ContrastViolation struct {
	Pair     string
	Ratio    float64
	Required float64
}

// AuditPreset verifies that all core text and interactive foreground/background
// pairs in dt meet WCAG 2.1 AA (>= 4.5:1 for body text, >= 3.0:1 for borders/accents).
func AuditPreset(dt DesignTokens) []ContrastViolation {
	type check struct {
		name string
		fg   color.NRGBA
		bg   color.NRGBA
		min  float64
	}
	checks := []check{
		{"Text/Surface", dt.Text, dt.Surface, ContrastMinAA},
		{"Text/Elevated", dt.Text, dt.Elevated, ContrastMinAA},
		{"Muted/Surface", dt.Muted, dt.Surface, ContrastMinAA},
		{"Palette.TextPrimary/BgCanvas", dt.Palette.TextPrimary, dt.Palette.BgCanvas, ContrastMinAA},
		{"Palette.TextPrimary/BgPanel", dt.Palette.TextPrimary, dt.Palette.BgPanel, ContrastMinAA},
		{"Palette.TextSecondary/BgPanel", dt.Palette.TextSecondary, dt.Palette.BgPanel, ContrastMinAA},
		{"Palette.AccentPrimary/ContrastFg", dt.Palette.AccentPrimary, dt.Palette.ContrastFg, ContrastMinAA},
		{"Danger/Surface", dt.Danger, dt.Surface, ContrastMinAA},
		{"Success/Surface", dt.Success, dt.Surface, ContrastMinAA},
	}
	var out []ContrastViolation
	for _, c := range checks {
		if r := ContrastRatio(c.fg, c.bg); r < c.min {
			out = append(out, ContrastViolation{
				Pair:     c.name,
				Ratio:    r,
				Required: c.min,
			})
		}
	}
	return out
}
