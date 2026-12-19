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
		// WWDC25 / iOS 26 convex water-droplet crystal lens: 0 blur, continuous C2
		// radial lens magnification across a 44px meniscus dome, luminous internal
		// caustic focus, Schlick Fresnel sheen, and dual opposing rim catchlights.
		tint := color.NRGBA{R: 255, G: 255, B: 255, A: 12}
		if dark {
			tint = color.NRGBA{R: 16, G: 20, B: 28, A: 8}
		}
		return Params{
			CornerRadius:     radius,
			SquircleN:        4.0,
			BevelWidth:       44.0,
			Thickness:        74.0,
			IOR:              1.56,
			Dispersion:       0.068,
			BlurPasses:       0,
			Tint:             tint,
			FresnelF0:        0.058,
			SpecularStrength: clamp32(1.26+0.18*(1-luma), 1.08, 1.46),
			CausticStrength:  0.17,
			Vibrancy:         1.40,
			Theme:            theme,
		}

	case StyleFrosted:
		// Silky subsurface satin frost (5-pass Dual-Kawase cloud diffusion like the
		// Biological Age card): luminous warm-ivory pearlescent scatter that blooms
		// underlying golden/sky hues (1.44x vibrancy) instead of grey muddiness.
		tint := color.NRGBA{R: 255, G: 251, B: 245, A: uint8(46 + (1-luma)*20)}
		if dark {
			tint = color.NRGBA{R: 244, G: 236, B: 226, A: uint8(22 + luma*14)}
		}
		return Params{
			CornerRadius:     radius,
			SquircleN:        4.0,
			BevelWidth:       36.0,
			Thickness:        46.0,
			IOR:              1.49,
			Dispersion:       0.024,
			BlurPasses:       5,
			Tint:             tint,
			FresnelF0:        0.068,
			SpecularStrength: 1.06,
			CausticStrength:  0.13,
			Vibrancy:         1.44,
			Theme:            theme,
		}

	case StyleDarkObsidian:
		// Deep volcanic smoked black crystal (~70% obsidian interior) with blazing
		// fiber-optic neon/ribbon meniscus bleed + razor-crisp metallic catchlight
		// (Credit Card & Hoy for Mac reference).
		return Params{
			CornerRadius:     radius,
			SquircleN:        4.0,
			BevelWidth:       40.0,
			Thickness:        56.0,
			IOR:              1.56,
			Dispersion:       0.075,
			BlurPasses:       2,
			Tint:             color.NRGBA{R: 7, G: 8, B: 12, A: uint8(166 + luma*28)},
			FresnelF0:        0.065,
			SpecularStrength: clamp32(1.34+0.20*(1-luma), 1.16, 1.56),
			CausticStrength:  0.18,
			Vibrancy:         1.62,
			Theme:            ThemePrecisionDark,
		}

	case StyleTinted:
		// Jewel-toned translucent dichroic colored crystal infusing refracted light.
		if accent.A == 0 {
			accent = color.NRGBA{R: 0xE8, G: 0x6F, B: 0x3A, A: 0xFF}
		}
		a := uint8(70 + luma*20)
		if !dark {
			a = uint8(64 + (1-luma)*18)
		}
		return Params{
			CornerRadius:     radius,
			SquircleN:        4.0,
			BevelWidth:       36.0,
			Thickness:        50.0,
			IOR:              1.52,
			Dispersion:       0.058,
			BlurPasses:       2,
			Tint:             color.NRGBA{R: accent.R, G: accent.G, B: accent.B, A: a},
			FresnelF0:        0.055,
			SpecularStrength: 1.18,
			CausticStrength:  0.15,
			Vibrancy:         1.56,
			Theme:            theme,
		}

	case StylePrism:
		// High-dispersion optical flint prism lens (IOR 1.78, continuous RGB spectrum).
		tint := color.NRGBA{R: 255, G: 255, B: 255, A: 10}
		if dark {
			tint = color.NRGBA{R: 12, G: 15, B: 24, A: 10}
		}
		return Params{
			CornerRadius:     radius,
			SquircleN:        4.0,
			BevelWidth:       46.0,
			Thickness:        68.0,
			IOR:              1.78,
			Dispersion:       0.280,
			BlurPasses:       0,
			Tint:             tint,
			FresnelF0:        0.080,
			SpecularStrength: 1.40,
			CausticStrength:  0.20,
			Vibrancy:         1.48,
			Theme:            theme,
		}

	case StyleUltraThin:
		// Gossamer spatial HUD veil: delicate 11px micro-meniscus, featherlight 1-pass mist.
		tint := color.NRGBA{R: 255, G: 255, B: 255, A: 22}
		if dark {
			tint = color.NRGBA{R: 20, G: 24, B: 32, A: 24}
		}
		return Params{
			CornerRadius:     min(radius, 14.0),
			SquircleN:        3.0,
			BevelWidth:       11.0,
			Thickness:        15.0,
			IOR:              1.46,
			Dispersion:       0.022,
			BlurPasses:       1,
			Tint:             tint,
			FresnelF0:        0.045,
			SpecularStrength: 0.96,
			CausticStrength:  0.06,
			Vibrancy:         1.24,
			Theme:            theme,
		}

	case StyleIndustrial:
		// Precision CAD machined smoked-quartz instrument panel: strict <=2px chamfer,
		// tight 7px CNC bevel, laser-crisp 1px specular hairline, effortless legibility.
		tint := color.NRGBA{R: 248, G: 250, B: 252, A: 118}
		if dark {
			tint = color.NRGBA{R: 0x16, G: 0x19, B: 0x1F, A: 134}
		}
		return Params{
			CornerRadius:     clamp32(radius, 0, 2),
			SquircleN:        2.0,
			BevelWidth:       7.0,
			Thickness:        10.0,
			IOR:              1.47,
			Dispersion:       0.014,
			BlurPasses:       2,
			Tint:             tint,
			FresnelF0:        0.042,
			SpecularStrength: 0.94,
			CausticStrength:  0.05,
			Vibrancy:         1.16,
			Theme:            theme,
		}

	default:
		return AdaptiveParams(dark, luma, radius)
	}
}
