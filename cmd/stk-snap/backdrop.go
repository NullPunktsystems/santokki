// SPDX-License-Identifier: Apache-2.0

package main

import (
	"image"
	"math"
)

// BackdropMode identifies whether to render on a dark CAD studio backdrop,
// a light architectural vellum backdrop, or both.
type BackdropMode string

const (
	BackdropDark  BackdropMode = "dark"
	BackdropLight BackdropMode = "light"
	BackdropBoth  BackdropMode = "both"
)

// RenderBackdrop generates a rich, high-contrast procedural CAD drafting grid
// and vivid 3D hero geometry backdrop so glass refraction, Dual-Kawase blur,
// specular rim contrast, and text legibility are unmistakably tested.
// phase in [0, 1) smoothly orbits a bright moving specular highlight behind
// the glass surfaces during 60 FPS animation capture.
func RenderBackdrop(dst *image.RGBA, dark bool, phase float64) {
	if dst == nil {
		return
	}
	b := dst.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return
	}

	fw := float64(w)
	fh := float64(h)
	if fw <= 0 || fh <= 0 {
		return
	}

	// Orbiting bright highlight center for live glass refraction visibility.
	angle := phase * 2.0 * math.Pi
	orbX := fw * (0.50 + 0.34*math.Cos(angle))
	orbY := fh * (0.48 + 0.28*math.Sin(angle*1.5))

	// Secondary counter-orbiting accent glow.
	orb2X := fw * (0.50 - 0.30*math.Cos(angle+1.1))
	orb2Y := fh * (0.52 - 0.24*math.Sin(angle))

	// Swept delta wing / aerospace hero geometry vertices in normalized coords.
	cx := fw * 0.50
	cy := fh * 0.52
	scale := math.Min(fw, fh)
	if scale <= 0 {
		return
	}
	invScale := 1.0 / scale
	invOrb1Denom := 1.0 / (scale * scale * 0.048)
	invOrb2Denom := 1.0 / (scale * scale * 0.055)
	invW := 1.0 / fw
	invH := 1.0 / fh

	for y := range h {
		fy := float64(y)
		yn := fy * invH
		rowOff := y * dst.Stride

		for x := range w {
			fx := float64(x)
			xn := fx * invW

			var r, g, bl float64
			if dark {
				// Deep obsidian studio gradient (#090C12 -> #131A28).
				r = 9.0 + 10.0*yn + 4.0*(1.0-math.Abs(xn-0.5)*2.0)
				g = 12.0 + 14.0*yn + 6.0*(1.0-math.Abs(xn-0.5)*2.0)
				bl = 18.0 + 22.0*yn + 10.0*(1.0-math.Abs(xn-0.5)*2.0)
			} else {
				// Crisp architectural vellum drafting paper (#F4F6FA -> #E5EBF4).
				r = 246.0 - 14.0*yn
				g = 248.0 - 11.0*yn
				bl = 252.0 - 6.0*yn
			}

			// Precision CAD drafting grid: minor 16px hairline + major 64px axis lines.
			minorX := x%16 == 0
			minorY := y%16 == 0
			majorX := x%64 == 0
			majorY := y%64 == 0

			if minorX || minorY {
				if dark {
					r += 5.0
					g += 8.0
					bl += 13.0
				} else {
					r -= 8.0
					g -= 7.0
					bl -= 4.0
				}
			}
			if majorX || majorY {
				if dark {
					r += 14.0
					g += 20.0
					bl += 30.0
				} else {
					r -= 24.0
					g -= 20.0
					bl -= 12.0
				}
			}
			// Major grid intersection crosshair ticks.
			if majorX && majorY {
				if dark {
					r += 32.0
					g += 46.0
					bl += 64.0
				} else {
					r -= 42.0
					g -= 36.0
					bl -= 24.0
				}
			}

			// Vivid 3D aerodynamic hero curves & Mach shock contours.
			dx := (fx - cx) * invScale
			dy := (fy - cy) * invScale
			rad := math.Hypot(dx, dy)

			// Swept delta wing silhouette SDF.
			wingDist := sweptWingField(dx, dy)
			if wingDist < 0.0 {
				// Shaded 3D surface inside wing silhouette with metallic ridge highlight.
				ridge := math.Exp(-math.Abs(dx)*14.0) * 0.65
				panel := 0.5 + 0.5*math.Sin((dx*28.0+dy*14.0))
				if dark {
					r += 26.0 + 95.0*ridge + 14.0*panel
					g += 38.0 + 62.0*ridge + 22.0*panel
					bl += 56.0 + 44.0*ridge + 34.0*panel
				} else {
					r -= 38.0 - 25.0*ridge
					g -= 22.0 - 12.0*ridge
					bl += 8.0 - 6.0*panel
				}
			}
			// Glowing rim around the swept wing silhouette.
			rimGlow := math.Exp(-math.Abs(wingDist) * 140.0)
			if rimGlow > 0.01 {
				if dark {
					r += 245.0 * rimGlow
					g += 118.0 * rimGlow
					bl += 48.0 * rimGlow
				} else {
					r += (234.0 - r) * rimGlow * 0.90
					g += (88.0 - g) * rimGlow * 0.90
					bl += (12.0 - bl) * rimGlow * 0.90
				}
			}

			// Concentric radar / telemetry contour rings.
			ring := math.Abs(math.Sin(rad * 26.0))
			if ring > 0.985 && rad > 0.08 && rad < 0.62 {
				k := (ring - 0.985) / 0.015
				if dark {
					r += 24.0 * k
					g += 170.0 * k
					bl += 210.0 * k
				} else {
					r += (37.0 - r) * k * 0.55
					g += (99.0 - g) * k * 0.55
					bl += (235.0 - bl) * k * 0.55
				}
			}

			// Diagonal high-contrast drafting stripes in corners to make glass
			// refraction and Dual-Kawase blur immediately obvious.
			diag := math.Sin((fx*0.032 + fy*0.024) + phase*2.0*math.Pi)
			if diag > 0.92 {
				k := (diag - 0.92) / 0.08
				if dark {
					r += 18.0 * k
					g += 46.0 * k
					bl += 74.0 * k
				} else {
					r += (5.0 - r) * k * 0.16
					g += (150.0 - g) * k * 0.16
					bl += (105.0 - bl) * k * 0.16
				}
			}

			// Primary moving bright highlight orb (terracotta / amber-white glow).
			odx := fx - orbX
			ody := fy - orbY
			od2 := (odx*odx + ody*ody) * invOrb1Denom
			if od2 < 12.0 {
				glow := math.Exp(-od2)
				if dark {
					r += 255.0 * glow * 0.95
					g += 140.0 * glow * 0.85
					bl += 72.0 * glow * 0.72
				} else {
					r += (249.0 - r) * glow * 0.75
					g += (115.0 - g) * glow * 0.75
					bl += (22.0 - bl) * glow * 0.75
				}
			}

			// Secondary counter-orbiting vivid cyan / cobalt orb.
			o2x := fx - orb2X
			o2y := fy - orb2Y
			o2d2 := (o2x*o2x + o2y*o2y) * invOrb2Denom
			if o2d2 < 12.0 {
				glow2 := math.Exp(-o2d2)
				if dark {
					r += 42.0 * glow2 * 0.85
					g += 205.0 * glow2 * 0.90
					bl += 245.0 * glow2 * 0.98
				} else {
					r += (37.0 - r) * glow2 * 0.65
					g += (99.0 - g) * glow2 * 0.65
					bl += (235.0 - bl) * glow2 * 0.65
				}
			}

			off := rowOff + x*4
			dst.Pix[off+0] = clampU8(r)
			dst.Pix[off+1] = clampU8(g)
			dst.Pix[off+2] = clampU8(bl)
			dst.Pix[off+3] = 0xff
		}
	}
}

// sweptWingField returns a signed distance-like field for a symmetric swept
// delta aerospace planform centered at (0, 0). Negative values are inside.
func sweptWingField(dx, dy float64) float64 {
	if math.IsNaN(dx) || math.IsNaN(dy) {
		return 1.0
	}
	ax := math.Abs(dx)
	// Leading edge sweeps back from (0, -0.34) to (0.44, +0.16).
	leY := -0.34 + ax*1.12
	// Trailing edge notches slightly forward near the centerline.
	teY := 0.24 - math.Abs(ax-0.16)*0.22
	if ax > 0.44 {
		return math.Hypot(ax-0.44, math.Max(0, math.Max(leY-dy, dy-teY)))
	}
	if dy < leY {
		return leY - dy
	}
	if dy > teY {
		return dy - teY
	}
	return -math.Min(dy-leY, math.Min(teY-dy, 0.44-ax))
}

func clampU8(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v + 0.5)
}
