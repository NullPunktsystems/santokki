// SPDX-License-Identifier: Unlicense OR MIT

package theme

import (
	"image"
	"image/color"
	"math"

	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/text"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"
)

// LabelStyle configures a pure-widget industrial text label enforcing the >=12sp floor.
type LabelStyle struct {
	Text      string
	Color     color.NRGBA
	TextSize  unit.Sp
	Font      font.Font
	Alignment text.Alignment
	MaxLines  int
}

// Label creates a LabelStyle using theme defaults and the 12sp typography floor.
func Label(th *Theme, txt string) LabelStyle {
	col := PrecisionDark().TextPrimary
	sz := MinTextSize
	if th != nil {
		col = th.Pal.TextPrimary
		if th.TextSize >= MinTextSize {
			sz = th.TextSize
		}
	}
	return LabelStyle{
		Text:     txt,
		Color:    col,
		TextSize: sz,
	}
}

// Layout shapes and paints the label via widget.Label without Material wrappers.
func (l LabelStyle) Layout(gtx layout.Context, th *Theme) layout.Dimensions {
	if th == nil || th.Shaper == nil {
		return layout.Dimensions{}
	}
	sz := l.TextSize
	if sz < MinTextSize {
		sz = MinTextSize
	}
	col := l.Color
	if col.A == 0 {
		col = th.Pal.TextPrimary
	}
	macro := op.Record(gtx.Ops)
	paint.ColorOp{Color: col}.Add(gtx.Ops)
	textMat := macro.Stop()
	wl := widget.Label{
		Alignment: l.Alignment,
		MaxLines:  l.MaxLines,
	}
	return wl.Layout(gtx, th.Shaper, l.Font, sz, l.Text, textMat)
}

// CenteredLabel lays out lbl with relaxed Min constraints and optically centers
// the cap-height/baseline band vertically inside fixed row height h.
func CenteredLabel(gtx layout.Context, th *Theme, h int, alignX layout.Direction, lbl LabelStyle) layout.Dimensions {
	if h <= 0 {
		h = gtx.Constraints.Max.Y
	}
	macro := op.Record(gtx.Ops)
	mgtx := gtx
	mgtx.Constraints.Min = image.Point{}
	if h > 0 && (mgtx.Constraints.Max.Y == 0 || mgtx.Constraints.Max.Y > h) {
		mgtx.Constraints.Max.Y = h
	}
	dims := lbl.Layout(mgtx, th)
	call := macro.Stop()

	if h < dims.Size.Y {
		h = dims.Size.Y
	}
	w := max(dims.Size.X, gtx.Constraints.Min.X)

	var offX int
	switch alignX {
	case layout.Center, layout.N, layout.S:
		if w > dims.Size.X {
			offX = (w - dims.Size.X) / 2
		}
	case layout.E, layout.NE, layout.SE:
		if w > dims.Size.X {
			offX = w - dims.Size.X
		}
	}

	ascent := dims.Size.Y - dims.Baseline
	var offY int
	if ascent > 0 {
		visualCenter := float64(ascent) * 0.61
		offY = int(math.Round(float64(h)/2.0 - visualCenter))
	} else {
		offY = (h - dims.Size.Y) / 2
	}
	if offY < 0 {
		offY = 0
	}

	st := op.Offset(image.Pt(offX, offY)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	st.Pop()

	return layout.Dimensions{
		Size:     image.Pt(w, h),
		Baseline: max(0, h-(offY+ascent)),
	}
}

// HRow lays out children horizontally inside a fixed-height row with vertical
// middle alignment, resetting Constraints.Min.Y = 0 so text and icons are never
// top-pinned.
func HRow(gtx layout.Context, height unit.Dp, spacing layout.Spacing, children ...layout.FlexChild) layout.Dimensions {
	h := gtx.Dp(height)
	rowGtx := gtx
	rowGtx.Constraints.Min.Y = 0
	if h > 0 {
		rowGtx.Constraints.Max.Y = h
	}
	dims := layout.Flex{
		Axis:      layout.Horizontal,
		Alignment: layout.Middle,
		Spacing:   spacing,
	}.Layout(rowGtx, children...)
	if h > dims.Size.Y {
		dims.Size.Y = h
	}
	if gtx.Constraints.Min.X > dims.Size.X {
		dims.Size.X = gtx.Constraints.Min.X
	}
	return dims
}

// FillRect fills rect with col using a sharp industrial radius clamped to [0, 2dp].
func FillRect(gtx layout.Context, rect image.Rectangle, radius unit.Dp, col color.NRGBA) {
	if rect.Empty() || col.A == 0 {
		return
	}
	r := clampRadius(gtx, radius)
	if r <= 0 {
		paint.FillShape(gtx.Ops, col, clip.Rect(rect).Op())
		return
	}
	paint.FillShape(gtx.Ops, col, clip.UniformRRect(rect, r).Op(gtx.Ops))
}

// BorderedRect fills rect and strokes a crisp 1px (or strokePx) industrial bezel.
func BorderedRect(gtx layout.Context, rect image.Rectangle, radius unit.Dp, strokePx float32, fill, border color.NRGBA) {
	if rect.Empty() {
		return
	}
	if fill.A > 0 {
		FillRect(gtx, rect, radius, fill)
	}
	if border.A == 0 || strokePx <= 0 {
		return
	}
	r := clampRadius(gtx, radius)
	var path clip.PathSpec
	if r <= 0 {
		path = clip.Rect(rect).Path()
	} else {
		path = clip.UniformRRect(rect, r).Path(gtx.Ops)
	}
	paint.FillShape(gtx.Ops, border, clip.Stroke{
		Path:  path,
		Width: strokePx,
	}.Op())
}

func clampRadius(gtx layout.Context, radius unit.Dp) int {
	if radius <= 0 {
		return 0
	}
	if radius > RadiusMax {
		radius = RadiusMax
	}
	return gtx.Dp(radius)
}

// Divider renders a crisp 1px industrial hairline along axis (Horizontal draws a
// 1px-tall full-width rule; Vertical draws a 1px-wide full-height rule).
func Divider(gtx layout.Context, axis layout.Axis, col color.NRGBA) layout.Dimensions {
	if col.A == 0 {
		return layout.Dimensions{}
	}
	var sz image.Point
	if axis == layout.Horizontal {
		sz = image.Pt(gtx.Constraints.Max.X, 1)
	} else {
		sz = image.Pt(1, gtx.Constraints.Max.Y)
	}
	if sz.X <= 0 || sz.Y <= 0 {
		return layout.Dimensions{}
	}
	paint.FillShape(gtx.Ops, col, clip.Rect{Max: sz}.Op())
	return layout.Dimensions{Size: sz}
}

// FocusRing strokes a crisp 1px industrial focus bezel around rect with a
// radius clamped to [0, 2dp].
func FocusRing(gtx layout.Context, rect image.Rectangle, radius unit.Dp, col color.NRGBA) {
	BorderedRect(gtx, rect, radius, 1, color.NRGBA{}, col)
}

// StatusBadge renders a compact machined inline badge (1dp radius, >=12sp text)
// with optical vertical centering inside height h.
func StatusBadge(gtx layout.Context, th *Theme, height unit.Dp, txt string, bg, fg color.NRGBA) layout.Dimensions {
	h := gtx.Dp(height)
	if h < 18 {
		h = 18
	}
	padX := gtx.Dp(6)
	lbl := Label(th, txt)
	lbl.Color = fg
	macro := op.Record(gtx.Ops)
	mgtx := gtx
	mgtx.Constraints.Min = image.Point{}
	mgtx.Constraints.Max.Y = h
	ldims := CenteredLabel(mgtx, th, h, layout.Center, lbl)
	call := macro.Stop()

	sz := image.Pt(ldims.Size.X+padX*2, h)
	FillRect(gtx, image.Rectangle{Max: sz}, RadiusTight, bg)
	st := op.Offset(image.Pt(padX, 0)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	st.Pop()
	return layout.Dimensions{Size: sz, Baseline: ldims.Baseline}
}
