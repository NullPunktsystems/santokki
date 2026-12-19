// SPDX-License-Identifier: Apache-2.0

package theme

import (
	"image/color"
	"math"
	"strings"
)

// GlassTokens configures Liquid Glass optical refraction, tint, specular rim,
// and absorption parameters paired with a semantic theme preset.
type GlassTokens struct {
	Tint            color.NRGBA
	RimHighlight    color.NRGBA
	Specular        color.NRGBA
	Shadow          color.NRGBA
	RefractionIOR   float32
	BlurRadius      float32
	CornerSquircleN float32
	Opacity         float32
}

// DesignTokens is a complete, value-type semantic design token bundle combining
// the industrial CAD Palette, semantic UI roles, and Liquid Glass optical tokens.
// Because DesignTokens is a pure value struct, Lerp and theme crossfades run at
// 0 B/op and 0 allocs/op.
type DesignTokens struct {
	Name    string
	Dark    bool
	Palette Palette

	Surface  color.NRGBA
	Elevated color.NRGBA
	Text     color.NRGBA
	Muted    color.NRGBA
	Accent   color.NRGBA
	Danger   color.NRGBA
	Success  color.NRGBA
	Warning  color.NRGBA
	Border   color.NRGBA

	Glass GlassTokens
}

// HighContrast returns a WCAG AAA high-contrast industrial palette
// (#000000 canvas, #0A0B0D panels, #FFFFFF text, #FF9E44 accent).
func HighContrast() Palette {
	return Palette{
		BgCanvas:       hex(0x000000),
		BgHeader:       hex(0x060708),
		BgPanel:        hex(0x0A0B0D),
		BgRowAlt:       hex(0x111317),
		BgElevated:     hex(0x16191F),
		BgHover:        hex(0x20252E),
		BgSelection:    hex(0x262C36),
		BorderSubtle:   hex(0x6E7785),
		BorderStrong:   hex(0xC2CAD6),
		TextPrimary:    hex(0xFFFFFF),
		TextSecondary:  hex(0xE2E7EF),
		TextMuted:      hex(0xC6CEDB),
		AccentPrimary:  hex(0xFF9E44),
		ContrastFg:     hex(0x000000),
		SelectionCAD:   hex(0xFFB366),
		StatusCaution:  hex(0xFFC84A),
		StatusCritical: hex(0xFF6B6B),
	}
}

// CarbonGlass returns the smoked carbon-fiber & Liquid Glass palette
// (#0C0E11 canvas, #13161B panels, #F07842 accent, #0C0E11 ContrastFg).
func CarbonGlass() Palette {
	return Palette{
		BgCanvas:       hex(0x0C0E11),
		BgHeader:       hex(0x101318),
		BgPanel:        hex(0x13161B),
		BgRowAlt:       hex(0x171B22),
		BgElevated:     hex(0x1C2129),
		BgHover:        hex(0x242A35),
		BgSelection:    hex(0x202630),
		BorderSubtle:   hex(0x2C3340),
		BorderStrong:   hex(0x4E586B),
		TextPrimary:    hex(0xF4F6FA),
		TextSecondary:  hex(0xC4CCD8),
		TextMuted:      hex(0x98A2B3),
		AccentPrimary:  hex(0xF07842),
		ContrastFg:     hex(0x0C0E11),
		SelectionCAD:   hex(0xF59669),
		StatusCaution:  hex(0xE5A93B),
		StatusCritical: hex(0xEF6B6B),
	}
}

// PrecisionDarkTokens returns the full semantic + Liquid Glass token set for Precision Dark.
func PrecisionDarkTokens() DesignTokens {
	p := PrecisionDark()
	return DesignTokens{
		Name:     "precision-dark",
		Dark:     true,
		Palette:  p,
		Surface:  p.BgPanel,
		Elevated: p.BgElevated,
		Text:     p.TextPrimary,
		Muted:    p.TextMuted,
		Accent:   p.AccentPrimary,
		Danger:   hex(0xE86464),
		Success:  hex(0x49C47E),
		Warning:  p.StatusCaution,
		Border:   p.BorderSubtle,
		Glass: GlassTokens{
			Tint:            color.NRGBA{R: 22, G: 24, B: 28, A: 176},
			RimHighlight:    color.NRGBA{R: 255, G: 255, B: 255, A: 42},
			Specular:        color.NRGBA{R: 255, G: 244, B: 236, A: 68},
			Shadow:          color.NRGBA{R: 0, G: 0, B: 0, A: 148},
			RefractionIOR:   1.48,
			BlurRadius:      18,
			CornerSquircleN: 4.0,
			Opacity:         0.86,
		},
	}
}

// TechnicalDaylightTokens returns the full semantic + Liquid Glass token set for Technical Daylight.
func TechnicalDaylightTokens() DesignTokens {
	p := TechnicalDaylight()
	return DesignTokens{
		Name:     "technical-daylight",
		Dark:     false,
		Palette:  p,
		Surface:  p.BgPanel,
		Elevated: p.BgElevated,
		Text:     p.TextPrimary,
		Muted:    p.TextMuted,
		Accent:   p.AccentPrimary,
		Danger:   p.StatusCritical,
		Success:  hex(0x16794B),
		Warning:  p.StatusCaution,
		Border:   p.BorderSubtle,
		Glass: GlassTokens{
			Tint:            color.NRGBA{R: 248, G: 247, B: 243, A: 184},
			RimHighlight:    color.NRGBA{R: 255, G: 255, B: 255, A: 196},
			Specular:        color.NRGBA{R: 255, G: 255, B: 255, A: 220},
			Shadow:          color.NRGBA{R: 24, G: 26, B: 30, A: 46},
			RefractionIOR:   1.45,
			BlurRadius:      16,
			CornerSquircleN: 4.0,
			Opacity:         0.90,
		},
	}
}

// HighContrastTokens returns the WCAG AAA High Contrast semantic + glass token set.
func HighContrastTokens() DesignTokens {
	p := HighContrast()
	return DesignTokens{
		Name:     "high-contrast",
		Dark:     true,
		Palette:  p,
		Surface:  p.BgPanel,
		Elevated: p.BgElevated,
		Text:     p.TextPrimary,
		Muted:    p.TextMuted,
		Accent:   p.AccentPrimary,
		Danger:   p.StatusCritical,
		Success:  hex(0x5CE08B),
		Warning:  p.StatusCaution,
		Border:   p.BorderStrong,
		Glass: GlassTokens{
			Tint:            color.NRGBA{R: 8, G: 9, B: 11, A: 240},
			RimHighlight:    color.NRGBA{R: 255, G: 255, B: 255, A: 160},
			Specular:        color.NRGBA{R: 255, G: 255, B: 255, A: 110},
			Shadow:          color.NRGBA{R: 0, G: 0, B: 0, A: 220},
			RefractionIOR:   1.10,
			BlurRadius:      6,
			CornerSquircleN: 3.0,
			Opacity:         0.96,
		},
	}
}

// CarbonGlassTokens returns the smoked Carbon Glass semantic + optical token set.
func CarbonGlassTokens() DesignTokens {
	p := CarbonGlass()
	return DesignTokens{
		Name:     "carbon-glass",
		Dark:     true,
		Palette:  p,
		Surface:  p.BgPanel,
		Elevated: p.BgElevated,
		Text:     p.TextPrimary,
		Muted:    p.TextMuted,
		Accent:   p.AccentPrimary,
		Danger:   p.StatusCritical,
		Success:  hex(0x4CD48A),
		Warning:  p.StatusCaution,
		Border:   p.BorderSubtle,
		Glass: GlassTokens{
			Tint:            color.NRGBA{R: 16, G: 19, B: 25, A: 164},
			RimHighlight:    color.NRGBA{R: 235, G: 242, B: 255, A: 58},
			Specular:        color.NRGBA{R: 255, G: 238, B: 224, A: 92},
			Shadow:          color.NRGBA{R: 0, G: 0, B: 0, A: 172},
			RefractionIOR:   1.54,
			BlurRadius:      22,
			CornerSquircleN: 4.5,
			Opacity:         0.82,
		},
	}
}

// NewHighContrast constructs a Theme configured with the WCAG AAA High Contrast palette.
func NewHighContrast() *Theme {
	t := New()
	t.Pal = HighContrast()
	t.Dark = true
	return t
}

// NewCarbonGlass constructs a Theme configured with the Carbon Glass palette.
func NewCarbonGlass() *Theme {
	t := New()
	t.Pal = CarbonGlass()
	t.Dark = true
	return t
}

// AllPresets returns all four built-in semantic DesignTokens presets.
func AllPresets() []DesignTokens {
	return []DesignTokens{
		PrecisionDarkTokens(),
		TechnicalDaylightTokens(),
		HighContrastTokens(),
		CarbonGlassTokens(),
	}
}

// PresetByName looks up a built-in preset by canonical name (case-insensitive).
func PresetByName(name string) (DesignTokens, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "precision-dark", "precisiondark", "dark":
		return PrecisionDarkTokens(), true
	case "technical-daylight", "technicaldaylight", "daylight", "light":
		return TechnicalDaylightTokens(), true
	case "high-contrast", "highcontrast", "hc":
		return HighContrastTokens(), true
	case "carbon-glass", "carbonglass", "carbon":
		return CarbonGlassTokens(), true
	default:
		return DesignTokens{}, false
	}
}

// clampT clamps interpolation factor t to [0, 1], mapping NaN or -Inf to 0 and +Inf to 1.
//
//syubil:no_nan
func clampT(t float32) float32 {
	if math.IsNaN(float64(t)) || t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	return t
}

func lerpF32(a, b, t float32) float32 {
	return a + (b-a)*t
}

func lerpU8(a, b uint8, t float32) uint8 {
	v := float32(a) + (float32(b)-float32(a))*t + 0.5
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v)
}

// LerpColor linearly interpolates two NRGBA colors at factor t clamped to [0, 1] at 0 allocs/op.
func LerpColor(a, b color.NRGBA, t float32) color.NRGBA {
	t = clampT(t)
	if t == 0 {
		return a
	}
	if t == 1 {
		return b
	}
	return color.NRGBA{
		R: lerpU8(a.R, b.R, t),
		G: lerpU8(a.G, b.G, t),
		B: lerpU8(a.B, b.B, t),
		A: lerpU8(a.A, b.A, t),
	}
}

// Lerp smoothly crossfades Palette p toward other at factor t clamped to [0, 1] at 0 allocs/op.
func (p Palette) Lerp(other Palette, t float32) Palette {
	t = clampT(t)
	if t == 0 {
		return p
	}
	if t == 1 {
		return other
	}
	return Palette{
		BgCanvas:       LerpColor(p.BgCanvas, other.BgCanvas, t),
		BgHeader:       LerpColor(p.BgHeader, other.BgHeader, t),
		BgPanel:        LerpColor(p.BgPanel, other.BgPanel, t),
		BgRowAlt:       LerpColor(p.BgRowAlt, other.BgRowAlt, t),
		BgElevated:     LerpColor(p.BgElevated, other.BgElevated, t),
		BgHover:        LerpColor(p.BgHover, other.BgHover, t),
		BgSelection:    LerpColor(p.BgSelection, other.BgSelection, t),
		BorderSubtle:   LerpColor(p.BorderSubtle, other.BorderSubtle, t),
		BorderStrong:   LerpColor(p.BorderStrong, other.BorderStrong, t),
		TextPrimary:    LerpColor(p.TextPrimary, other.TextPrimary, t),
		TextSecondary:  LerpColor(p.TextSecondary, other.TextSecondary, t),
		TextMuted:      LerpColor(p.TextMuted, other.TextMuted, t),
		AccentPrimary:  LerpColor(p.AccentPrimary, other.AccentPrimary, t),
		ContrastFg:     LerpColor(p.ContrastFg, other.ContrastFg, t),
		SelectionCAD:   LerpColor(p.SelectionCAD, other.SelectionCAD, t),
		StatusCaution:  LerpColor(p.StatusCaution, other.StatusCaution, t),
		StatusCritical: LerpColor(p.StatusCritical, other.StatusCritical, t),
	}
}

// Lerp smoothly crossfades GlassTokens g toward other at factor t clamped to [0, 1] at 0 allocs/op.
func (g GlassTokens) Lerp(other GlassTokens, t float32) GlassTokens {
	t = clampT(t)
	if t == 0 {
		return g
	}
	if t == 1 {
		return other
	}
	return GlassTokens{
		Tint:            LerpColor(g.Tint, other.Tint, t),
		RimHighlight:    LerpColor(g.RimHighlight, other.RimHighlight, t),
		Specular:        LerpColor(g.Specular, other.Specular, t),
		Shadow:          LerpColor(g.Shadow, other.Shadow, t),
		RefractionIOR:   lerpF32(g.RefractionIOR, other.RefractionIOR, t),
		BlurRadius:      lerpF32(g.BlurRadius, other.BlurRadius, t),
		CornerSquircleN: lerpF32(g.CornerSquircleN, other.CornerSquircleN, t),
		Opacity:         lerpF32(g.Opacity, other.Opacity, t),
	}
}

// Lerp smoothly crossfades all semantic, palette, and Liquid Glass optical tokens
// between a and b at factor t clamped to [0, 1] with 0 B/op and 0 allocs/op.
func Lerp(a, b DesignTokens, t float32) DesignTokens {
	t = clampT(t)
	if t == 0 {
		return a
	}
	if t == 1 {
		return b
	}
	name := a.Name
	dark := a.Dark
	if t >= 0.5 {
		name = b.Name
		dark = b.Dark
	}
	return DesignTokens{
		Name:     name,
		Dark:     dark,
		Palette:  a.Palette.Lerp(b.Palette, t),
		Surface:  LerpColor(a.Surface, b.Surface, t),
		Elevated: LerpColor(a.Elevated, b.Elevated, t),
		Text:     LerpColor(a.Text, b.Text, t),
		Muted:    LerpColor(a.Muted, b.Muted, t),
		Accent:   LerpColor(a.Accent, b.Accent, t),
		Danger:   LerpColor(a.Danger, b.Danger, t),
		Success:  LerpColor(a.Success, b.Success, t),
		Warning:  LerpColor(a.Warning, b.Warning, t),
		Border:   LerpColor(a.Border, b.Border, t),
		Glass:    a.Glass.Lerp(b.Glass, t),
	}
}

// Crossfader manages a zero-allocation live transition between two DesignTokens presets.
type Crossfader struct {
	From     DesignTokens
	To       DesignTokens
	Progress float32
	Active   bool
}

// Start begins a live crossfade from current to target.
func (c *Crossfader) Start(from, to DesignTokens) {
	c.From = from
	c.To = to
	c.Progress = 0
	c.Active = true
}

// Advance advances the crossfade by delta (in [0, 1]) and returns the interpolated tokens.
func (c *Crossfader) Advance(delta float32) DesignTokens {
	if !c.Active {
		return c.To
	}
	if !math.IsNaN(float64(delta)) && delta > 0 {
		c.Progress = clampT(c.Progress + delta)
	}
	if c.Progress >= 1 {
		c.Progress = 1
		c.Active = false
		return c.To
	}
	return Lerp(c.From, c.To, c.Progress)
}
