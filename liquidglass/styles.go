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
		// Crystal-clear Apple iOS 26 / macOS 26 floating pill & control glass:
		// linear-sRGB calibrated translucent tint (keeps crisp legibility even over
		// bright white aircraft surfaces), 1-pass silky micro-frost, proportional
		// bevel (<=0.26*minDim), subtle 0.008 dispersion, and Gaussian 1px rim.
		tint := color.NRGBA{R: 255, G: 255, B: 255, A: 120}
		spec := float32(1.00)
		if dark {
			tint = color.NRGBA{R: 16, G: 21, B: 30, A: 108}
			spec = 1.15
		}
		return Params{
			CornerRadius:     radius,
			SquircleN:        4.0,
			BevelWidth:       12.0,
			Thickness:        18.0,
			IOR:              1.42,
			Dispersion:       0.008,
			BlurPasses:       1,
			Tint:             tint,
			FresnelF0:        0.048,
			SpecularStrength: spec,
			CausticStrength:  0.14,
			Vibrancy:         1.30,
			Theme:            theme,
		}

	case StyleFrosted:
		// Smoked obsidian frosted glass in dark mode (guaranteed high-contrast
		// legibility even over pure #FFFFFF aircraft fuselages while visibly
		// refracting & blurring behind it); luminous frosted quartz in light mode.
		tint := color.NRGBA{R: 248, G: 250, B: 252, A: 165}
		spec := float32(0.90)
		if dark {
			tint = color.NRGBA{R: 12, G: 15, B: 22, A: 145}
			spec = 1.05
		}
		return Params{
			CornerRadius:     radius,
			SquircleN:        4.0,
			BevelWidth:       14.0,
			Thickness:        22.0,
			IOR:              1.46,
			Dispersion:       0.010,
			BlurPasses:       4,
			Tint:             tint,
			FresnelF0:        0.048,
			SpecularStrength: spec,
			CausticStrength:  0.14,
			Vibrancy:         1.28,
			Theme:            theme,
		}

	case StyleDarkObsidian:
		// Deep smoked obsidian glass in dark mode; adapts cleanly to bright
		// frosted quartz in light/daylight mode so light viewports never show
		// dark charcoal panels.
		tint := color.NRGBA{R: 248, G: 250, B: 252, A: 145}
		if dark {
			tint = color.NRGBA{R: 12, G: 15, B: 22, A: uint8(168 + luma*24)}
		}
		return Params{
			CornerRadius:     radius,
			SquircleN:        4.0,
			BevelWidth:       14.0,
			Thickness:        20.0,
			IOR:              1.46,
			Dispersion:       0.014,
			BlurPasses:       3,
			Tint:             tint,
			FresnelF0:        0.052,
			SpecularStrength: clamp32(0.60+0.12*(1-luma), 0.58, 0.72),
			CausticStrength:  0.08,
			Vibrancy:         1.30,
			Theme:            theme,
		}

	case StyleTinted:
		// Jewel-toned translucent colored glass infusing refracted light.
		if accent.A == 0 {
			accent = color.NRGBA{R: 0xE8, G: 0x6F, B: 0x3A, A: 0xFF}
		}
		a := uint8(78 + luma*20)
		if !dark {
			a = uint8(70 + (1-luma)*18)
		}
		return Params{
			CornerRadius:     radius,
			SquircleN:        4.0,
			BevelWidth:       16.0,
			Thickness:        20.0,
			IOR:              1.49,
			Dispersion:       0.012,
			BlurPasses:       2,
			Tint:             color.NRGBA{R: accent.R, G: accent.G, B: accent.B, A: a},
			FresnelF0:        0.048,
			SpecularStrength: 0.62,
			CausticStrength:  0.07,
			Vibrancy:         1.34,
			Theme:            theme,
		}

	case StylePrism:
		// High-dispersion optical flint prism lens for chromatic showcase demos.
		tint := color.NRGBA{R: 255, G: 255, B: 255, A: 14}
		if dark {
			tint = color.NRGBA{R: 14, G: 18, B: 26, A: 24}
		}
		return Params{
			CornerRadius:     radius,
			SquircleN:        4.0,
			BevelWidth:       28.0,
			Thickness:        42.0,
			IOR:              1.72,
			Dispersion:       0.240,
			BlurPasses:       0,
			Tint:             tint,
			FresnelF0:        0.068,
			SpecularStrength: 0.78,
			CausticStrength:  0.12,
			Vibrancy:         1.36,
			Theme:            theme,
		}

	case StyleUltraThin:
		// Gossamer spatial HUD veil: delicate 8px micro-meniscus, featherlight 1-pass frost.
		tint := color.NRGBA{R: 255, G: 255, B: 255, A: 96}
		if dark {
			tint = color.NRGBA{R: 18, G: 22, B: 30, A: 86}
		}
		return Params{
			CornerRadius:     min(radius, 14.0),
			SquircleN:        3.0,
			BevelWidth:       8.0,
			Thickness:        10.0,
			IOR:              1.46,
			Dispersion:       0.008,
			BlurPasses:       1,
			Tint:             tint,
			FresnelF0:        0.042,
			SpecularStrength: 0.54,
			CausticStrength:  0.04,
			Vibrancy:         1.18,
			Theme:            theme,
		}

	case StyleIndustrial:
		// Precision CAD machined smoked-quartz instrument panel: strict <=2px chamfer,
		// tight 6px CNC bevel, razor-crisp 1px specular hairline, effortless legibility.
		tint := color.NRGBA{R: 248, G: 250, B: 252, A: 132}
		if dark {
			tint = color.NRGBA{R: 0x14, G: 0x18, B: 0x20, A: 148}
		}
		return Params{
			CornerRadius:     clamp32(radius, 0, 2),
			SquircleN:        2.0,
			BevelWidth:       6.0,
			Thickness:        8.0,
			IOR:              1.47,
			Dispersion:       0.006,
			BlurPasses:       2,
			Tint:             tint,
			FresnelF0:        0.040,
			SpecularStrength: 0.56,
			CausticStrength:  0.04,
			Vibrancy:         1.14,
			Theme:            theme,
		}

	default:
		return AdaptiveParams(dark, luma, radius)
	}
}
