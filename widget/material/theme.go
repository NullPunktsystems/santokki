// SPDX-License-Identifier: Unlicense OR MIT

package material

import (
	"image/color"

	"golang.org/x/exp/shiny/materialdesign/icons"

	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/text"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"
)

// Palette contains the minimal set of colors that a widget may need to
// draw itself.
type Palette struct {
	// Bg is the background color atop which content is currently being
	// drawn.
	Bg color.NRGBA

	// Fg is a color suitable for drawing on top of Bg.
	Fg color.NRGBA

	// ContrastBg is a color used to draw attention to active,
	// important, interactive widgets such as buttons.
	ContrastBg color.NRGBA

	// ContrastFg is a color suitable for content drawn on top of
	// ContrastBg.
	ContrastFg color.NRGBA
}

// Theme holds the general theme of an app or window. Different top-level
// windows should have different instances of Theme (with different Shapers;
// see the godoc for [text.Shaper]), though their other fields can be equal.
type Theme struct {
	Shaper *text.Shaper
	Palette
	TextSize unit.Sp
	Icon     struct {
		CheckBoxChecked   *widget.Icon
		CheckBoxUnchecked *widget.Icon
		RadioChecked      *widget.Icon
		RadioUnchecked    *widget.Icon
	}
	// Face selects the default typeface for text.
	Face font.Typeface

	// FingerSize is the minimum touch target size.
	FingerSize unit.Dp
}

// PrecisionDarkPalette returns Santokki's built-in Precision Dark industrial CAD palette.
func PrecisionDarkPalette() Palette {
	return Palette{
		Fg:         rgb(0xF2F4F7),
		Bg:         rgb(0x1A1C1E),
		ContrastBg: rgb(0xE86F3A),
		ContrastFg: rgb(0x111213),
	}
}

// TechnicalDaylightPalette returns Santokki's built-in Technical Daylight industrial CAD palette.
func TechnicalDaylightPalette() Palette {
	return Palette{
		Fg:         rgb(0x111315),
		Bg:         rgb(0xFFFFFF),
		ContrastBg: rgb(0xB84316),
		ContrastFg: rgb(0xFFFFFF),
	}
}

// NewTheme constructs a theme (and underlying text shaper) defaulting to
// Santokki's Precision Dark industrial CAD palette and 12sp typography floor.
func NewTheme() *Theme {
	t := &Theme{Shaper: &text.Shaper{}}
	t.Palette = PrecisionDarkPalette()
	t.TextSize = 12

	t.Icon.CheckBoxChecked = mustIcon(widget.NewIcon(icons.ToggleCheckBox))
	t.Icon.CheckBoxUnchecked = mustIcon(widget.NewIcon(icons.ToggleCheckBoxOutlineBlank))
	t.Icon.RadioChecked = mustIcon(widget.NewIcon(icons.ToggleRadioButtonChecked))
	t.Icon.RadioUnchecked = mustIcon(widget.NewIcon(icons.ToggleRadioButtonUnchecked))

	t.FingerSize = 28

	return t
}

func (t Theme) WithPalette(p Palette) Theme {
	t.Palette = p
	return t
}

func mustIcon(ic *widget.Icon, err error) *widget.Icon {
	if err != nil {
		panic(err)
	}
	return ic
}

func rgb(c uint32) color.NRGBA {
	return argb(0xff000000 | c)
}

func argb(c uint32) color.NRGBA {
	return color.NRGBA{A: uint8(c >> 24), R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c)}
}
