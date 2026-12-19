// SPDX-License-Identifier: Unlicense OR MIT

// Package liquidglass implements physically-inspired Liquid Glass rendering
// for Santokki: live Dual-Kawase backdrop blur, analytical rounded-box/squircle
// SDF 3D bevel normals, Snell's-law edge refraction, rim chromatic dispersion,
// Schlick Fresnel specular highlights, and optical absorption tinting.
package liquidglass

import (
	"image"
	"image/color"
	"math"
)

// ThemeMode selects the optical absorption and specular rim profile.
type ThemeMode uint8

const (
	// ThemePrecisionDark uses warm-charcoal (#1A1C1E) optical absorption with
	// crisp grazing specular catchlights for dark CAD viewports.
	ThemePrecisionDark ThemeMode = iota
	// ThemeTechnicalDaylight uses frosted white (#FFFFFF) optical absorption
	// with soft edge definition for daylight engineering sheets.
	ThemeTechnicalDaylight
)

// Params configures the optical physics of a Liquid Glass surface.
type Params struct {
	// CornerRadius is the rounded-corner radius in pixels (clamped to min(w,h)/2).
	CornerRadius float32
	// SquircleN controls corner continuity (2.0 = standard rounded box,
	// 3.5..4.5 = continuous superellipse/squircle). Defaults to 2.0 when <= 0.
	SquircleN float32
	// BevelWidth is the curved rim width in pixels where 3D surface curvature
	// bends refracted rays (typically 10..28 px).
	BevelWidth float32
	// Thickness is the virtual glass slab thickness in pixels governing
	// Snell refraction displacement amplitude.
	Thickness float32
	// IOR is the index of refraction (crown/borosilicate glass ~ 1.48..1.52).
	IOR float32
	// Dispersion is the chromatic dispersion delta (iorR = IOR-d, iorB = IOR+d)
	// applied strictly in proportion to rim curvature (0 in the flat center).
	Dispersion float32
	// BlurPasses is the number of Dual-Kawase blur passes (0 = clear glass,
	// 1 = light frosted, 2..3 = deep frosted).
	BlurPasses int
	// Tint is the optical absorption color and opacity (NRGBA).
	Tint color.NRGBA
	// FresnelF0 is the dielectric base reflectance at normal incidence (~0.04).
	FresnelF0 float32
	// SpecularStrength scales the top-left directional specular edge catchlight.
	SpecularStrength float32
	// CausticStrength scales the subtle inner-edge caustic darkening/brightening.
	CausticStrength float32
	// Vibrancy boosts backdrop chroma saturation slightly under the glass (1.0 = neutral).
	Vibrancy float32
	// Theme selects Precision Dark vs Technical Daylight optical defaults.
	Theme ThemeMode
}

// DefaultParams returns calibrated physically-inspired WWDC25-grade Liquid Glass
// parameters for Precision Dark or Technical Daylight themes: crystal-clear
// transmittance (~91-96% clear, gentle optical blur), 1.24-1.28x vibrancy, deep
// convex-lens meniscus edge refraction (24-32px bevel, 20-32px refractive pull),
// and backdrop-lit adaptive specular rim highlights.
func DefaultParams(dark, clear bool, tint color.NRGBA, radius float32) Params {
	theme := ThemeTechnicalDaylight
	if dark {
		theme = ThemePrecisionDark
	}
	if tint.A == 0 {
		if dark {
			if clear {
				tint = color.NRGBA{R: 12, G: 14, B: 20, A: 10} // ~96% crystal clear, pure black on black
			} else {
				tint = color.NRGBA{R: 14, G: 16, B: 22, A: 22} // ~91% crystal clear soft-blur glass
			}
		} else {
			if clear {
				tint = color.NRGBA{R: 255, G: 255, B: 255, A: 14} // ~95% crystal clear
			} else {
				tint = color.NRGBA{R: 255, G: 255, B: 255, A: 36} // ~86% soft daylight crystal
			}
		}
	}
	blurPasses := 1
	bevel := float32(28.0)
	thickness := float32(56.0)
	disp := float32(0.055)
	spec := float32(0.95)
	caustic := float32(0.06)
	vib := float32(1.35)
	if clear {
		blurPasses = 0
		bevel = 32.0
		thickness = 62.0
		disp = 0.065
		spec = 1.00
		vib = 1.30
	}
	if !dark {
		spec *= 0.94
		caustic = 0.09
	}
	return Params{
		CornerRadius:     radius,
		SquircleN:        4.0,
		BevelWidth:       bevel,
		Thickness:        thickness,
		IOR:              1.50,
		Dispersion:       disp,
		BlurPasses:       blurPasses,
		Tint:             tint,
		FresnelF0:        0.04,
		SpecularStrength: spec,
		CausticStrength:  caustic,
		Vibrancy:         vib,
		Theme:            theme,
	}
}

// AdaptiveParams returns optical Liquid Glass parameters tuned for a measured
// backdrop luminance in [0..1] (0 = pure black, 1 = bright daylight), adapting
// specular catchlights, rim chromatic dispersion, and smoked/clear absorption
// cleanly for both Precision Dark and Technical Daylight themes.
func AdaptiveParams(dark bool, backdropLuma, radius float32) Params {
	luma := clamp32(finite32(backdropLuma, 0.5), 0, 1)
	p := DefaultParams(dark, false, color.NRGBA{}, radius)
	if dark {
		// On darker backdrops keep absorption minimal and sharpen rim specular;
		// on bright colorful backdrops slightly deepen smoked contrast for legibility.
		p.Tint.A = uint8(12 + luma*20)
		p.SpecularStrength = clamp32(0.88+0.24*(1-luma), 0.7, 1.2)
		p.Dispersion = clamp32(0.052+0.018*luma, 0.04, 0.08)
	} else {
		p.Tint.A = uint8(18 + (1-luma)*22)
		p.SpecularStrength = clamp32(0.84+0.22*luma, 0.7, 1.15)
		p.Dispersion = clamp32(0.048+0.016*(1-luma), 0.04, 0.075)
	}
	return p
}

func finite32(v, fallback float32) float32 {
	if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
		return fallback
	}
	return v
}

func clamp32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Sanitize clamps all fields to physically valid, finite ranges for size sz.
func (p Params) Sanitize(sz image.Point) Params {
	minDim := float32(min(max(sz.X, 1), max(sz.Y, 1)))
	maxR := minDim * 0.5
	p.CornerRadius = clamp32(finite32(p.CornerRadius, 0), 0, maxR)
	p.SquircleN = clamp32(finite32(p.SquircleN, 2.0), 2.0, 6.0)
	p.BevelWidth = clamp32(finite32(p.BevelWidth, 16.0), 1.0, max(1.0, minDim*0.28))
	p.Thickness = clamp32(finite32(p.Thickness, 18.0), 0.0, 128.0)
	p.IOR = clamp32(finite32(p.IOR, 1.48), 1.0, 2.5)
	p.Dispersion = clamp32(finite32(p.Dispersion, 0.0), 0.0, 0.25)
	if p.BlurPasses < 0 {
		p.BlurPasses = 0
	} else if p.BlurPasses > 4 {
		p.BlurPasses = 4
	}
	p.FresnelF0 = clamp32(finite32(p.FresnelF0, 0.04), 0.0, 0.5)
	p.SpecularStrength = clamp32(finite32(p.SpecularStrength, 0.65), 0.0, 2.0)
	p.CausticStrength = clamp32(finite32(p.CausticStrength, 0.14), 0.0, 1.0)
	p.Vibrancy = clamp32(finite32(p.Vibrancy, 1.0), 0.5, 1.6)
	return p
}

// Uniforms is the 16-byte-aligned std140/MSL/HLSL constant buffer layout
// shared identically across Vulkan GLSL 450, GLSL 300 es, Metal MSL, and D3D11 HLSL.
// Total size: 80 bytes (5 x vec4).
type Uniforms struct {
	// RectOriginAndSize: (originX, originY, width, height) in physical pixels.
	RectOriginAndSize [4]float32
	// BackdropAndShape: (backdropW, backdropH, cornerRadius, squircleN).
	BackdropAndShape [4]float32
	// Optics: (bevelWidth, thickness, ior, dispersion).
	Optics [4]float32
	// TintRGBA: (r, g, b, a) in normalized [0..1].
	TintRGBA [4]float32
	// Lighting: (fresnelF0, specularStrength, causticStrength, vibrancy).
	Lighting [4]float32
}

// PackUniforms builds the 16-byte-aligned GPU uniform struct for a glass region.
func PackUniforms(origin, size, backdropSize image.Point, p Params) Uniforms {
	sp := p.Sanitize(size)
	bw := float32(max(backdropSize.X, 1))
	bh := float32(max(backdropSize.Y, 1))
	return Uniforms{
		RectOriginAndSize: [4]float32{
			float32(origin.X), float32(origin.Y),
			float32(max(size.X, 1)), float32(max(size.Y, 1)),
		},
		BackdropAndShape: [4]float32{
			bw, bh, sp.CornerRadius, sp.SquircleN,
		},
		Optics: [4]float32{
			sp.BevelWidth, sp.Thickness, sp.IOR, sp.Dispersion,
		},
		TintRGBA: [4]float32{
			float32(sp.Tint.R) / 255.0,
			float32(sp.Tint.G) / 255.0,
			float32(sp.Tint.B) / 255.0,
			float32(sp.Tint.A) / 255.0,
		},
		Lighting: [4]float32{
			sp.FresnelF0, sp.SpecularStrength, sp.CausticStrength, sp.Vibrancy,
		},
	}
}
