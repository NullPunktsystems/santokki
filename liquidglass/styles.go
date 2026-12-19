// SPDX-License-Identifier: Unlicense OR MIT

package liquidglass

import "image/color"

// StylePreset identifies one of Santokki's 7 built-in optical Liquid Glass styles.
type StylePreset uint8

const (
	// StyleClear is WWDC25 crystal-clear floating pill/control glass (~95-96% clear,
	// zero blur, deep convex meniscus refraction, adaptive specular rim).
	StyleClear StylePreset = iota
	// StyleFrosted is warm satin translucent card glass (2-pass wide optical blur,
	// gentle velvety absorption, soft specular rim).
	StyleFrosted
	// StyleDarkObsidian is smoked dark obsidian glass with deep meniscus and
	// fiber-optic bright rim bleed on colorful backdrops.
	StyleDarkObsidian
	// StyleTinted is vibrant color-tinted adaptive glass with a custom accent RGBA.
	StyleTinted
	// StylePrism is a high-dispersion chromatic refraction lens for hero overlays.
	StylePrism
	// StyleUltraThin is micro-bevel HUD / tooltip / toolbar glass for dense CAD overlays.
	StyleUltraThin
	// StyleIndustrial is Nullpunkt Precision Dark / Technical Daylight CAD chrome
	// with sharp corners and a crisp 1px specular hairline.
	StyleIndustrial
)

// AllStyles returns all 7 built-in optical Liquid Glass styles in canonical order.
func AllStyles() []StylePreset {
	return []StylePreset{
		StyleClear,
		StyleFrosted,
		StyleDarkObsidian,
		StyleTinted,
		StylePrism,
		StyleUltraThin,
		StyleIndustrial,
	}
}

// String returns the human-readable name of the style preset.
func (s StylePreset) String() string {
	switch s {
	case StyleClear:
		return "Clear"
	case StyleFrosted:
		return "Frosted"
	case StyleDarkObsidian:
		return "DarkObsidian"
	case StyleTinted:
		return "Tinted"
	case StylePrism:
		return "Prism"
	case StyleUltraThin:
		return "UltraThin"
	case StyleIndustrial:
		return "Industrial"
	default:
		return "Unknown"
	}
}

// ParamsForStyle returns calibrated optical Liquid Glass parameters for style,
// adapting to dark vs. daylight theme and measured backdrop luminance [0..1].
func ParamsForStyle(style StylePreset, dark bool, backdropLuma, radius float32) Params {
	accent := color.NRGBA{R: 0xE8, G: 0x6F, B: 0x3A, A: 0xFF} // Signal Orange default
	if !dark {
		accent = color.NRGBA{R: 0xB8, G: 0x43, B: 0x16, A: 0xFF}
	}
	return ParamsForTintedStyle(style, accent, dark, backdropLuma, radius)
}

// ParamsForTintedStyle returns calibrated optical Liquid Glass parameters for
// style using accent for StyleTinted (and adaptive rim/absorption for all styles).
func ParamsForTintedStyle(style StylePreset, accent color.NRGBA, dark bool, backdropLuma, radius float32) Params {
	luma := clamp32(finite32(backdropLuma, 0.5), 0, 1)
	theme := ThemeTechnicalDaylight
	if dark {
		theme = ThemePrecisionDark
	}
	switch style {
	case StyleClear:
		// iOS 26 crystal water-droplet lens: 0 blur, deep 44px convex meniscus refraction,
		// bright glossy 3D dual-angle rim, vivid 1.45x color lift.
		tint := color.NRGBA{R: 255, G: 255, B: 255, A: 14}
		if dark {
			tint = color.NRGBA{R: 16, G: 20, B: 28, A: 10}
		}
		return Params{
			CornerRadius:     radius,
			SquircleN:        4.0,
			BevelWidth:       44.0,
			Thickness:        115.0,
			IOR:              1.56,
			Dispersion:       0.085,
			BlurPasses:       0,
			Tint:             tint,
			FresnelF0:        0.05,
			SpecularStrength: clamp32(1.22+0.18*(1-luma), 1.05, 1.45),
			CausticStrength:  0.14,
			Vibrancy:         1.45,
			Theme:            theme,
		}

	case StyleFrosted:
		// Heavy creamy satin cloud diffusion (5-pass optical Kawase blur like
		// iOS Biological Age card), soft warm sheen, velvety legibility.
		tint := color.NRGBA{R: 255, G: 248, B: 240, A: uint8(62 + (1-luma)*22)}
		if dark {
			tint = color.NRGBA{R: 34, G: 32, B: 38, A: uint8(58 + luma*24)}
		}
		return Params{
			CornerRadius:     radius,
			SquircleN:        4.0,
			BevelWidth:       34.0,
			Thickness:        68.0,
			IOR:              1.48,
			Dispersion:       0.030,
			BlurPasses:       5,
			Tint:             tint,
			FresnelF0:        0.04,
			SpecularStrength: 1.05,
			CausticStrength:  0.10,
			Vibrancy:         1.32,
			Theme:            theme,
		}

	case StyleDarkObsidian:
		// Deep smoked black crystal (65% obsidian interior) with blazing
		// fiber-optic neon rim bleed + razor-bright specular edge (Hoy / Card ref).
		return Params{
			CornerRadius:     radius,
			SquircleN:        4.0,
			BevelWidth:       42.0,
			Thickness:        98.0,
			IOR:              1.56,
			Dispersion:       0.090,
			BlurPasses:       2,
			Tint:             color.NRGBA{R: 8, G: 9, B: 13, A: uint8(148 + luma*32)},
			FresnelF0:        0.06,
			SpecularStrength: clamp32(1.32+0.20*(1-luma), 1.15, 1.55),
			CausticStrength:  0.16,
			Vibrancy:         1.55,
			Theme:            ThemePrecisionDark,
		}

	case StyleTinted:
		// Rich jewel-toned translucent colored glass infusing refracted light.
		if accent.A == 0 {
			accent = color.NRGBA{R: 0xE8, G: 0x6F, B: 0x3A, A: 0xFF}
		}
		a := uint8(92 + luma*24)
		if !dark {
			a = uint8(82 + (1-luma)*22)
		}
		return Params{
			CornerRadius:     radius,
			SquircleN:        4.0,
			BevelWidth:       38.0,
			Thickness:        86.0,
			IOR:              1.52,
			Dispersion:       0.065,
			BlurPasses:       2,
			Tint:             color.NRGBA{R: accent.R, G: accent.G, B: accent.B, A: a},
			FresnelF0:        0.05,
			SpecularStrength: 1.18,
			CausticStrength:  0.12,
			Vibrancy:         1.60,
			Theme:            theme,
		}

	case StylePrism:
		// Dramatic chromatic rainbow dispersion hero lens (IOR 1.82, wide RGB split).
		tint := color.NRGBA{R: 255, G: 255, B: 255, A: 12}
		if dark {
			tint = color.NRGBA{R: 12, G: 14, B: 22, A: 12}
		}
		return Params{
			CornerRadius:     radius,
			SquircleN:        4.0,
			BevelWidth:       50.0,
			Thickness:        145.0,
			IOR:              1.82,
			Dispersion:       0.320,
			BlurPasses:       0,
			Tint:             tint,
			FresnelF0:        0.08,
			SpecularStrength: 1.42,
			CausticStrength:  0.18,
			Vibrancy:         1.50,
			Theme:            theme,
		}

	case StyleUltraThin:
		// Gossamer VisionOS HUD veil: delicate 10px micro-bevel, crisp 1px ring.
		tint := color.NRGBA{R: 255, G: 255, B: 255, A: 20}
		if dark {
			tint = color.NRGBA{R: 18, G: 20, B: 24, A: 26}
		}
		return Params{
			CornerRadius:     min(radius, 12.0),
			SquircleN:        2.0,
			BevelWidth:       10.0,
			Thickness:        22.0,
			IOR:              1.45,
			Dispersion:       0.025,
			BlurPasses:       1,
			Tint:             tint,
			FresnelF0:        0.04,
			SpecularStrength: 0.92,
			CausticStrength:  0.04,
			Vibrancy:         1.20,
			Theme:            theme,
		}

	case StyleIndustrial:
		// Nullpunkt Precision CAD smoked-quartz glass: strict 2-3px sharp corner
		// ceiling, laser-crisp 1px specular hairline, clean high-contrast legibility.
		tint := color.NRGBA{R: 255, G: 255, B: 255, A: 108}
		if dark {
			tint = color.NRGBA{R: 0x1A, G: 0x1C, B: 0x1E, A: 124}
		}
		return Params{
			CornerRadius:     clamp32(radius, 0, 2),
			SquircleN:        2.0,
			BevelWidth:       8.0,
			Thickness:        14.0,
			IOR:              1.46,
			Dispersion:       0.015,
			BlurPasses:       1,
			Tint:             tint,
			FresnelF0:        0.04,
			SpecularStrength: 0.88,
			CausticStrength:  0.03,
			Vibrancy:         1.12,
			Theme:            theme,
		}

	default:
		return AdaptiveParams(dark, luma, radius)
	}
}
