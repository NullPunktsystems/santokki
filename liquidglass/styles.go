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
		p := DefaultParams(dark, true, color.NRGBA{}, radius)
		p.SpecularStrength = clamp32(0.92+0.18*(1-luma), 0.8, 1.2)
		return p

	case StyleFrosted:
		tint := color.NRGBA{R: 255, G: 250, B: 244, A: uint8(46 + (1-luma)*18)}
		if dark {
			tint = color.NRGBA{R: 28, G: 30, B: 36, A: uint8(44 + luma*22)}
		}
		return Params{
			CornerRadius:     radius,
			SquircleN:        4.0,
			BevelWidth:       26.0,
			Thickness:        46.0,
			IOR:              1.48,
			Dispersion:       0.035,
			BlurPasses:       2,
			Tint:             tint,
			FresnelF0:        0.04,
			SpecularStrength: 0.82,
			CausticStrength:  0.07,
			Vibrancy:         1.28,
			Theme:            theme,
		}

	case StyleDarkObsidian:
		return Params{
			CornerRadius:     radius,
			SquircleN:        4.0,
			BevelWidth:       32.0,
			Thickness:        62.0,
			IOR:              1.52,
			Dispersion:       0.068,
			BlurPasses:       1,
			Tint:             color.NRGBA{R: 10, G: 11, B: 15, A: uint8(56 + luma*34)},
			FresnelF0:        0.05,
			SpecularStrength: clamp32(1.02+0.20*(1-luma), 0.9, 1.25),
			CausticStrength:  0.09,
			Vibrancy:         1.42,
			Theme:            ThemePrecisionDark,
		}

	case StyleTinted:
		if accent.A == 0 {
			accent = color.NRGBA{R: 0xE8, G: 0x6F, B: 0x3A, A: 0xFF}
		}
		a := uint8(42 + luma*20)
		if !dark {
			a = uint8(34 + (1-luma)*18)
		}
		return Params{
			CornerRadius:     radius,
			SquircleN:        4.0,
			BevelWidth:       28.0,
			Thickness:        54.0,
			IOR:              1.50,
			Dispersion:       0.055,
			BlurPasses:       1,
			Tint:             color.NRGBA{R: accent.R, G: accent.G, B: accent.B, A: a},
			FresnelF0:        0.04,
			SpecularStrength: 0.96,
			CausticStrength:  0.06,
			Vibrancy:         1.45,
			Theme:            theme,
		}

	case StylePrism:
		tint := color.NRGBA{R: 255, G: 255, B: 255, A: 14}
		if dark {
			tint = color.NRGBA{R: 14, G: 16, B: 24, A: 14}
		}
		return Params{
			CornerRadius:     radius,
			SquircleN:        4.0,
			BevelWidth:       36.0,
			Thickness:        78.0,
			IOR:              1.62,
			Dispersion:       0.145,
			BlurPasses:       0,
			Tint:             tint,
			FresnelF0:        0.06,
			SpecularStrength: 1.18,
			CausticStrength:  0.12,
			Vibrancy:         1.38,
			Theme:            theme,
		}

	case StyleUltraThin:
		tint := color.NRGBA{R: 255, G: 255, B: 255, A: 18}
		if dark {
			tint = color.NRGBA{R: 19, G: 20, B: 21, A: 24}
		}
		return Params{
			CornerRadius:     min(radius, 8.0),
			SquircleN:        2.0,
			BevelWidth:       10.0,
			Thickness:        22.0,
			IOR:              1.45,
			Dispersion:       0.025,
			BlurPasses:       1,
			Tint:             tint,
			FresnelF0:        0.035,
			SpecularStrength: 0.78,
			CausticStrength:  0.04,
			Vibrancy:         1.18,
			Theme:            theme,
		}

	case StyleIndustrial:
		// Nullpunkt Precision Dark (#1A1C1E) / Technical Daylight (#FFFFFF) CAD chrome:
		// strict 0-2px sharp radius ceiling, crisp 1px specular hairline.
		tint := color.NRGBA{R: 255, G: 255, B: 255, A: 68}
		if dark {
			tint = color.NRGBA{R: 0x1A, G: 0x1C, B: 0x1E, A: 72}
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
