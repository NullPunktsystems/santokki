// SPDX-License-Identifier: Unlicense OR MIT

// Package theme provides Santokki's built-in Precision Dark and Technical
// Daylight industrial CAD themes, sharp 0-2dp geometry tokens, >=12sp
// typography floor, and zero-Material-slop layout/text primitives.
package theme

import (
	"image/color"

	"github.com/NullPunktsystems/santokki/font/gofont"
	"github.com/NullPunktsystems/santokki/text"
	"github.com/NullPunktsystems/santokki/unit"
)

const (
	// MinTextSize is the minimum readable typography floor (12sp).
	MinTextSize unit.Sp = 12
	// RadiusSharp is 0dp (strictly square).
	RadiusSharp unit.Dp = 0
	// RadiusTight is 1dp (recessed inputs, hairlines).
	RadiusTight unit.Dp = 1
	// RadiusMax is the industrial 2dp corner ceiling.
	RadiusMax unit.Dp = 2
)

// Palette defines the complete industrial CAD color token set.
// Normal, nominal, and passing states intentionally remain monochrome graphite.
type Palette struct {
	BgCanvas       color.NRGBA
	BgHeader       color.NRGBA
	BgPanel        color.NRGBA
	BgRowAlt       color.NRGBA
	BgElevated     color.NRGBA
	BgHover        color.NRGBA
	BgSelection    color.NRGBA
	BorderSubtle   color.NRGBA
	BorderStrong   color.NRGBA
	TextPrimary    color.NRGBA
	TextSecondary  color.NRGBA
	TextMuted      color.NRGBA
	AccentPrimary  color.NRGBA
	ContrastFg     color.NRGBA
	SelectionCAD   color.NRGBA
	StatusCaution  color.NRGBA
	StatusCritical color.NRGBA
}

// PrecisionDark returns the default Precision Dark industrial CAD palette
// (#131415 canvas, #1A1C1E panels, #E86F3A Signal Orange accent, #111213 ContrastFg).
func PrecisionDark() Palette {
	return Palette{
		BgCanvas:       hex(0x131415),
		BgHeader:       hex(0x16181A),
		BgPanel:        hex(0x1A1C1E),
		BgRowAlt:       hex(0x1E2023),
		BgElevated:     hex(0x222528),
		BgHover:        hex(0x2A2E33),
		BgSelection:    hex(0x25282D),
		BorderSubtle:   hex(0x2F343A),
		BorderStrong:   hex(0x4A515B),
		TextPrimary:    hex(0xF2F4F7),
		TextSecondary:  hex(0xBDC4CE),
		TextMuted:      hex(0x8F97A3),
		AccentPrimary:  hex(0xE86F3A),
		ContrastFg:     hex(0x111213),
		SelectionCAD:   hex(0xF08A5D),
		StatusCaution:  hex(0xD99B38),
		StatusCritical: hex(0xD45858),
	}
}

// TechnicalDaylight returns the Technical Daylight drafting-vellum palette
// (#F2F1EC canvas, #FFFFFF panels, #B84316 accent, #FFFFFF ContrastFg).
func TechnicalDaylight() Palette {
	return Palette{
		BgCanvas:       hex(0xF2F1EC),
		BgHeader:       hex(0xECEAE2),
		BgPanel:        hex(0xFFFFFF),
		BgRowAlt:       hex(0xF7F6F2),
		BgElevated:     hex(0xE7E5DD),
		BgHover:        hex(0xDDDAD0),
		BgSelection:    hex(0xE2DFD5),
		BorderSubtle:   hex(0xC9C5BC),
		BorderStrong:   hex(0x948F85),
		TextPrimary:    hex(0x111315),
		TextSecondary:  hex(0x3B4048),
		TextMuted:      hex(0x5E646E),
		AccentPrimary:  hex(0xB84316),
		ContrastFg:     hex(0xFFFFFF),
		SelectionCAD:   hex(0xD95D2B),
		StatusCaution:  hex(0xB45309),
		StatusCritical: hex(0xC92A2A),
	}
}

func hex(v uint32) color.NRGBA {
	return color.NRGBA{
		R: uint8((v >> 16) & 0xFF),
		G: uint8((v >> 8) & 0xFF),
		B: uint8(v & 0xFF),
		A: 0xFF,
	}
}

// Theme holds Santokki's built-in industrial CAD palette, text shaper,
// typography floor, and sharp 0-2dp corner tokens.
type Theme struct {
	Pal        Palette
	Dark       bool
	Shaper     *text.Shaper
	TextSize   unit.Sp
	Radius     unit.Dp
	FingerSize unit.Dp
}

// New constructs the default Precision Dark industrial CAD theme with embedded Go fonts.
func New() *Theme {
	return &Theme{
		Pal:        PrecisionDark(),
		Dark:       true,
		Shaper:     text.NewShaper(text.NoSystemFonts(), text.WithCollection(gofont.Collection())),
		TextSize:   MinTextSize,
		Radius:     RadiusMax,
		FingerSize: unit.Dp(24),
	}
}

// NewDaylight constructs the Technical Daylight industrial CAD theme.
func NewDaylight() *Theme {
	t := New()
	t.Pal = TechnicalDaylight()
	t.Dark = false
	return t
}

// Toggle switches between Precision Dark and Technical Daylight.
func (t *Theme) Toggle() {
	t.Dark = !t.Dark
	if t.Dark {
		t.Pal = PrecisionDark()
	} else {
		t.Pal = TechnicalDaylight()
	}
}
