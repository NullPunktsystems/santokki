// SPDX-License-Identifier: Unlicense OR MIT

// Package colorpicker implements a zero-allocation Liquid Glass color picker
// with an SV saturation/value square, Hue and Alpha spectrum bars, preset
// swatches, exact HSV/HSL<->sRGB conversion math, and zero-alloc hex/RGB/HSL
// readouts.
package colorpicker

import (
	"image"
	"image/color"
	"math"
	"strconv"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/liquidglass"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
)

const (
	defaultCornerDp = unit.Dp(12)
	svBands         = 16
	hueBands        = 24
	alphaBands      = 16
	invSVBands      = float32(1.0) / float32(svBands-1)
	invAlphaBands   = float32(1.0) / float32(alphaBands-1)
)

// DefaultSwatches returns Nullpunkt industrial & optical accent swatches.
func DefaultSwatches() []color.NRGBA {
	return []color.NRGBA{
		{R: 0xE8, G: 0x6F, B: 0x3A, A: 0xFF}, // Signal Orange
		{R: 0x3B, G: 0x82, B: 0xF6, A: 0xFF}, // Telemetry Blue
		{R: 0x10, G: 0xB9, B: 0x81, A: 0xFF}, // Nominal Green
		{R: 0xF5, G: 0x9E, B: 0x0B, A: 0xFF}, // Caution Amber
		{R: 0xEF, G: 0x44, B: 0x44, A: 0xFF}, // Alert Red
		{R: 0xA8, G: 0x55, B: 0xF7, A: 0xFF}, // Prism Violet
		{R: 0xF8, G: 0xFA, B: 0xFC, A: 0xFF}, // Daylight White
		{R: 0x14, G: 0x16, B: 0x1A, A: 0xFF}, // Obsidian Charcoal
	}
}

// ColorPicker holds HSVA state, preset swatches, and reusable Liquid Glass
// backdrop state so steady-state Layout and readout formatting perform 0 allocs/op.
type ColorPicker struct {
	Hue           float32 // [0, 360)
	Sat           float32 // [0, 1]
	Val           float32 // [0, 1]
	Alpha         float32 // [0, 1]
	Swatches      []color.NRGBA
	Dark          bool
	GlassStyle    liquidglass.StylePreset
	GlassBackdrop bool
	CornerRadius  unit.Dp

	glassOp paint.LiquidGlassOp
}

// New returns a ColorPicker initialized to initial with Liquid Glass enabled.
func New(initial color.NRGBA) *ColorPicker {
	h, s, v, a := RGBAToHSV(initial)
	return &ColorPicker{
		Hue:           h,
		Sat:           s,
		Val:           v,
		Alpha:         a,
		Swatches:      DefaultSwatches(),
		Dark:          true,
		GlassStyle:    liquidglass.StyleDarkObsidian,
		GlassBackdrop: true,
		CornerRadius:  defaultCornerDp,
	}
}

func clamp01(v float32) float32 {
	if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func normHue(h float32) float32 {
	if math.IsNaN(float64(h)) || math.IsInf(float64(h), 0) {
		return 0
	}
	h = float32(math.Mod(float64(h), 360))
	if h < 0 {
		h += 360
	}
	return h
}

// RGBA returns the current selected sRGB color.
func (cp *ColorPicker) RGBA() color.NRGBA {
	if cp == nil {
		return color.NRGBA{}
	}
	return HSVToRGBA(cp.Hue, cp.Sat, cp.Val, cp.Alpha)
}

// SetRGBA updates Hue/Sat/Val/Alpha from c.
func (cp *ColorPicker) SetRGBA(c color.NRGBA) {
	if cp == nil {
		return
	}
	cp.Hue, cp.Sat, cp.Val, cp.Alpha = RGBAToHSV(c)
}

// SetSV updates saturation and value, clamped to [0, 1].
func (cp *ColorPicker) SetSV(s, v float32) {
	if cp == nil {
		return
	}
	cp.Sat = clamp01(s)
	cp.Val = clamp01(v)
}

// SetHue updates hue in degrees [0, 360).
func (cp *ColorPicker) SetHue(h float32) {
	if cp == nil {
		return
	}
	cp.Hue = normHue(h)
}

// SetAlpha updates alpha in [0, 1].
func (cp *ColorPicker) SetAlpha(a float32) {
	if cp == nil {
		return
	}
	cp.Alpha = clamp01(a)
}

// SelectSwatch applies Swatches[idx] if in range.
func (cp *ColorPicker) SelectSwatch(idx int) bool {
	if cp == nil || idx < 0 || idx >= len(cp.Swatches) {
		return false
	}
	for i, c := range cp.Swatches {
		if i == idx {
			cp.SetRGBA(c)
			return true
		}
	}
	return false
}

// HSVToRGBA converts HSVA (h in [0,360), s,v,a in [0,1]) to sRGB NRGBA.
func HSVToRGBA(h, s, v, a float32) color.NRGBA {
	h = normHue(h)
	s = clamp01(s)
	v = clamp01(v)
	a = clamp01(a)

	c := v * s
	x := c * (1 - float32(math.Abs(math.Mod(float64(h)/60.0, 2.0)-1.0)))
	m := v - c

	var r1, g1, b1 float32
	switch {
	case h < 60:
		r1, g1, b1 = c, x, 0
	case h < 120:
		r1, g1, b1 = x, c, 0
	case h < 180:
		r1, g1, b1 = 0, c, x
	case h < 240:
		r1, g1, b1 = 0, x, c
	case h < 300:
		r1, g1, b1 = x, 0, c
	default:
		r1, g1, b1 = c, 0, x
	}
	return color.NRGBA{
		R: toByte(r1 + m),
		G: toByte(g1 + m),
		B: toByte(b1 + m),
		A: toByte(a),
	}
}

// RGBAToHSV converts sRGB NRGBA to HSVA (h in [0,360), s,v,a in [0,1]).
func RGBAToHSV(c color.NRGBA) (h, s, v, a float32) {
	r := float32(c.R) / 255.0
	g := float32(c.G) / 255.0
	b := float32(c.B) / 255.0
	a = float32(c.A) / 255.0

	maxC := max(r, max(g, b))
	minC := min(r, min(g, b))
	delta := maxC - minC

	v = maxC
	if maxC > 0 {
		s = delta / maxC
	}
	if delta > 0 {
		switch maxC {
		case r:
			h = 60 * float32(math.Mod(float64((g-b)/delta), 6.0))
		case g:
			h = 60 * (((b - r) / delta) + 2)
		default:
			h = 60 * (((r - g) / delta) + 4)
		}
		h = normHue(h)
	}
	return h, s, v, a
}

// HSLToRGBA converts HSLA (h in [0,360), s,l,a in [0,1]) to sRGB NRGBA.
func HSLToRGBA(h, s, l, a float32) color.NRGBA {
	h = normHue(h)
	s = clamp01(s)
	l = clamp01(l)
	a = clamp01(a)

	c := (1 - float32(math.Abs(float64(2*l-1)))) * s
	x := c * (1 - float32(math.Abs(math.Mod(float64(h)/60.0, 2.0)-1.0)))
	m := l - c/2

	var r1, g1, b1 float32
	switch {
	case h < 60:
		r1, g1, b1 = c, x, 0
	case h < 120:
		r1, g1, b1 = x, c, 0
	case h < 180:
		r1, g1, b1 = 0, c, x
	case h < 240:
		r1, g1, b1 = 0, x, c
	case h < 300:
		r1, g1, b1 = x, 0, c
	default:
		r1, g1, b1 = c, 0, x
	}
	return color.NRGBA{
		R: toByte(r1 + m),
		G: toByte(g1 + m),
		B: toByte(b1 + m),
		A: toByte(a),
	}
}

// RGBAToHSL converts sRGB NRGBA to HSLA (h in [0,360), s,l,a in [0,1]).
func RGBAToHSL(c color.NRGBA) (h, s, l, a float32) {
	r := float32(c.R) / 255.0
	g := float32(c.G) / 255.0
	b := float32(c.B) / 255.0
	a = float32(c.A) / 255.0

	maxC := max(r, max(g, b))
	minC := min(r, min(g, b))
	delta := maxC - minC
	l = (maxC + minC) * 0.5

	if delta > 0 {
		denom := 1 - float32(math.Abs(float64(2*l-1)))
		if denom > 0 {
			s = clamp01(delta / denom)
		}
		switch maxC {
		case r:
			h = 60 * float32(math.Mod(float64((g-b)/delta), 6.0))
		case g:
			h = 60 * (((b - r) / delta) + 2)
		default:
			h = 60 * (((r - g) / delta) + 4)
		}
		h = normHue(h)
	}
	return h, s, l, a
}

func toByte(f float32) uint8 {
	f = clamp01(f)
	return uint8(f*255.0 + 0.5)
}

const hexDigits = "0123456789ABCDEF"

// AppendHex appends #RRGGBB (or #RRGGBBAA when Alpha < 1) to dst with 0 allocs.
func (cp *ColorPicker) AppendHex(dst []byte) []byte {
	c := cp.RGBA()
	dst = append(dst, '#',
		hexDigits[c.R>>4], hexDigits[c.R&0xF],
		hexDigits[c.G>>4], hexDigits[c.G&0xF],
		hexDigits[c.B>>4], hexDigits[c.B&0xF],
	)
	if c.A < 255 {
		dst = append(dst, hexDigits[c.A>>4], hexDigits[c.A&0xF])
	}
	return dst
}

// AppendRGB appends "rgb(R, G, B)" to dst with 0 allocs.
func (cp *ColorPicker) AppendRGB(dst []byte) []byte {
	c := cp.RGBA()
	dst = append(dst, "rgb("...)
	dst = strconv.AppendInt(dst, int64(c.R), 10)
	dst = append(dst, ", "...)
	dst = strconv.AppendInt(dst, int64(c.G), 10)
	dst = append(dst, ", "...)
	dst = strconv.AppendInt(dst, int64(c.B), 10)
	dst = append(dst, ')')
	return dst
}

// AppendHSL appends "hsl(H, S%, L%)" to dst with 0 allocs.
func (cp *ColorPicker) AppendHSL(dst []byte) []byte {
	h, s, l, _ := RGBAToHSL(cp.RGBA())
	dst = append(dst, "hsl("...)
	dst = strconv.AppendInt(dst, int64(h+0.5), 10)
	dst = append(dst, ", "...)
	dst = strconv.AppendInt(dst, int64(s*100+0.5), 10)
	dst = append(dst, "%, "...)
	dst = strconv.AppendInt(dst, int64(l*100+0.5), 10)
	dst = append(dst, "%)"...)
	return dst
}

// Layout draws the Liquid Glass card, SV square, Hue spectrum bar, Alpha bar,
// preset swatches, and optional readout callback at 0 allocs/frame steady-state.
func (cp *ColorPicker) Layout(
	gtx layout.Context,
	renderReadout func(gtx layout.Context, cur color.NRGBA) layout.Dimensions,
) layout.Dimensions {
	if cp == nil {
		return layout.Dimensions{}
	}
	full := gtx.Constraints.Max
	if full.X <= 0 || full.Y <= 0 {
		return layout.Dimensions{Size: full}
	}

	radDp := cp.CornerRadius
	if radDp <= 0 {
		radDp = defaultCornerDp
	}
	radPx := gtx.Dp(radDp)
	pad := gtx.Dp(12)
	gap := gtx.Dp(8)
	rect := image.Rectangle{Max: full}

	if cp.GlassBackdrop {
		cp.glassOp.Size = full
		cp.glassOp.Params = liquidglass.ParamsForStyle(cp.GlassStyle, cp.Dark, 0.25, float32(radPx))
		gst := clip.UniformRRect(rect, radPx).Push(gtx.Ops)
		cp.glassOp.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		gst.Pop()
	} else {
		bg := color.NRGBA{R: 22, G: 24, B: 28, A: 245}
		if !cp.Dark {
			bg = color.NRGBA{R: 250, G: 250, B: 248, A: 248}
		}
		paint.FillShape(gtx.Ops, bg, clip.UniformRRect(rect, radPx).Op(gtx.Ops))
	}

	rim := color.NRGBA{R: 255, G: 255, B: 255, A: 36}
	if !cp.Dark {
		rim = color.NRGBA{R: 15, G: 23, B: 42, A: 30}
	}
	paint.FillShape(gtx.Ops, rim, clip.Stroke{
		Path:  clip.UniformRRect(rect, radPx).Path(gtx.Ops),
		Width: 1,
	}.Op())

	innerW := max(0, full.X-2*pad)
	y := pad

	// 1. SV Saturation/Value square (16x16 quantized bands, 0 allocs).
	svH := min(innerW, max(gtx.Dp(96), full.Y/2))
	if innerW > 0 && svH > 0 {
		cellW := max(1, innerW/svBands)
		cellH := max(1, svH/svBands)
		for row := 0; row < svBands; row++ {
			v := 1.0 - float32(row)*invSVBands
			y0 := y + row*cellH
			y1 := min(y+svH, y0+cellH)
			if row == svBands-1 {
				y1 = y + svH
			}
			for col := 0; col < svBands; col++ {
				s := float32(col) * invSVBands
				x0 := pad + col*cellW
				x1 := min(pad+innerW, x0+cellW)
				if col == svBands-1 {
					x1 = pad + innerW
				}
				paint.FillShape(gtx.Ops, HSVToRGBA(cp.Hue, s, v, 1), clip.Rect(image.Rect(x0, y0, x1, y1)).Op())
			}
		}
		// Active SV reticle.
		rx := pad + int(clamp01(cp.Sat)*float32(innerW))
		ry := y + int((1-clamp01(cp.Val))*float32(svH))
		paint.FillShape(gtx.Ops, color.NRGBA{R: 255, G: 255, B: 255, A: 235}, clip.Stroke{
			Path:  clip.UniformRRect(image.Rect(rx-5, ry-5, rx+5, ry+5), 5).Path(gtx.Ops),
			Width: 2,
		}.Op())
		y += svH + gap
	}

	// 2. Hue spectrum bar.
	barH := gtx.Dp(14)
	if innerW > 0 && barH > 0 {
		segW := max(1, innerW/hueBands)
		for i := 0; i < hueBands; i++ {
			h := float32(i) * (360.0 / float32(hueBands))
			x0 := pad + i*segW
			x1 := min(pad+innerW, x0+segW)
			if i == hueBands-1 {
				x1 = pad + innerW
			}
			paint.FillShape(gtx.Ops, HSVToRGBA(h, 1, 1, 1), clip.Rect(image.Rect(x0, y, x1, y+barH)).Op())
		}
		hx := pad + int((normHue(cp.Hue)/360.0)*float32(innerW))
		paint.FillShape(gtx.Ops, color.NRGBA{R: 255, G: 255, B: 255, A: 245}, clip.Rect(image.Rect(hx-2, y-2, hx+2, y+barH+2)).Op())
		y += barH + gap
	}

	// 3. Alpha spectrum bar.
	if innerW > 0 && barH > 0 {
		segW := max(1, innerW/alphaBands)
		for i := 0; i < alphaBands; i++ {
			a := float32(i) * invAlphaBands
			x0 := pad + i*segW
			x1 := min(pad+innerW, x0+segW)
			if i == alphaBands-1 {
				x1 = pad + innerW
			}
			paint.FillShape(gtx.Ops, HSVToRGBA(cp.Hue, cp.Sat, cp.Val, a), clip.Rect(image.Rect(x0, y, x1, y+barH)).Op())
		}
		ax := pad + int(clamp01(cp.Alpha)*float32(innerW))
		paint.FillShape(gtx.Ops, color.NRGBA{R: 255, G: 255, B: 255, A: 245}, clip.Rect(image.Rect(ax-2, y-2, ax+2, y+barH+2)).Op())
		y += barH + gap
	}

	// 4. Preset swatches.
	swSz := gtx.Dp(18)
	swGap := gtx.Dp(6)
	x := pad
	for _, sw := range cp.Swatches {
		if x+swSz > pad+innerW {
			break
		}
		paint.FillShape(gtx.Ops, sw, clip.UniformRRect(image.Rect(x, y, x+swSz, y+swSz), gtx.Dp(4)).Op(gtx.Ops))
		x += swSz + swGap
	}
	y += swSz + gap

	// 5. Optional live readout callback.
	if renderReadout != nil && y < full.Y-pad {
		rgtx := gtx
		rgtx.Constraints = layout.Exact(image.Pt(innerW, full.Y-pad-y))
		off := op.Offset(image.Pt(pad, y)).Push(gtx.Ops)
		renderReadout(rgtx, cp.RGBA())
		off.Pop()
	}

	return layout.Dimensions{Size: full}
}
