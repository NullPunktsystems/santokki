// SPDX-License-Identifier: Unlicense OR MIT

// Package ui provides zero-allocation ergonomic layout primitives (VStack,
// HStack, Pad, Card, Divider, Split) that eliminate deep nested Gio closures.
package ui

import (
	"image"
	"image/color"
	"math"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
)

// VStack lays out children vertically with gap spacing and 0 heap allocations.
func VStack(gtx layout.Context, gap unit.Dp, children ...layout.Widget) layout.Dimensions {
	if len(children) == 0 {
		return layout.Dimensions{}
	}
	gapPx := gtx.Dp(gap)
	y := 0
	maxW := 0
	placed := 0

	for _, child := range children {
		if child == nil {
			continue
		}
		if placed > 0 && gapPx > 0 {
			y += gapPx
		}
		remH := max(0, gtx.Constraints.Max.Y-y)
		cgtx := gtx
		cgtx.Constraints.Min = image.Point{}
		cgtx.Constraints.Max.Y = remH

		tr := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
		dims := child(cgtx)
		tr.Pop()

		if dims.Size.X > maxW {
			maxW = dims.Size.X
		}
		y += dims.Size.Y
		placed++
	}
	return layout.Dimensions{
		Size: gtx.Constraints.Constrain(image.Pt(maxW, y)),
	}
}

// HStack lays out children horizontally with gap spacing and 0 heap allocations.
func HStack(gtx layout.Context, gap unit.Dp, children ...layout.Widget) layout.Dimensions {
	if len(children) == 0 {
		return layout.Dimensions{}
	}
	gapPx := gtx.Dp(gap)
	x := 0
	maxH := 0
	placed := 0

	for _, child := range children {
		if child == nil {
			continue
		}
		if placed > 0 && gapPx > 0 {
			x += gapPx
		}
		remW := max(0, gtx.Constraints.Max.X-x)
		cgtx := gtx
		cgtx.Constraints.Min = image.Point{}
		cgtx.Constraints.Max.X = remW

		tr := op.Offset(image.Pt(x, 0)).Push(gtx.Ops)
		dims := child(cgtx)
		tr.Pop()

		if dims.Size.Y > maxH {
			maxH = dims.Size.Y
		}
		x += dims.Size.X
		placed++
	}
	return layout.Dimensions{
		Size: gtx.Constraints.Constrain(image.Pt(x, maxH)),
	}
}

// Pad applies uniform padding on all four sides of child without closure nesting.
func Pad(gtx layout.Context, all unit.Dp, child layout.Widget) layout.Dimensions {
	return PadXY(gtx, all, all, child)
}

// PadXY applies horizontal (x) and vertical (y) padding around child.
func PadXY(gtx layout.Context, x, y unit.Dp, child layout.Widget) layout.Dimensions {
	if child == nil {
		return layout.Dimensions{}
	}
	px := gtx.Dp(x)
	py := gtx.Dp(y)
	cgtx := gtx
	cgtx.Constraints.Min.X = max(0, gtx.Constraints.Min.X-2*px)
	cgtx.Constraints.Min.Y = max(0, gtx.Constraints.Min.Y-2*py)
	cgtx.Constraints.Max.X = max(0, gtx.Constraints.Max.X-2*px)
	cgtx.Constraints.Max.Y = max(0, gtx.Constraints.Max.Y-2*py)

	tr := op.Offset(image.Pt(px, py)).Push(gtx.Ops)
	dims := child(cgtx)
	tr.Pop()

	return layout.Dimensions{
		Size:     gtx.Constraints.Constrain(image.Pt(dims.Size.X+2*px, dims.Size.Y+2*py)),
		Baseline: dims.Baseline + py,
	}
}

// Card renders a rounded surface with optional background fill, crisp 1px
// hairline border, and uniform inner padding around child.
func Card(gtx layout.Context, bg, border color.NRGBA, radius, pad unit.Dp, child layout.Widget) layout.Dimensions {
	macro := op.Record(gtx.Ops)
	dims := Pad(gtx, pad, child)
	call := macro.Stop()

	if dims.Size.X > 0 && dims.Size.Y > 0 {
		rad := gtx.Dp(radius)
		rr := clip.UniformRRect(image.Rectangle{Max: dims.Size}, rad)
		if bg.A > 0 {
			paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
		}
		if border.A > 0 {
			strokeW := float32(gtx.Metric.HairlinePx())
			paint.FillShape(gtx.Ops, border, clip.Stroke{
				Path:  rr.Path(gtx.Ops),
				Width: strokeW,
			}.Op())
		}
	}
	call.Add(gtx.Ops)
	return dims
}

// Divider renders a crisp 1-physical-pixel HiDPI hairline along axis.
func Divider(gtx layout.Context, axis layout.Axis, col color.NRGBA) layout.Dimensions {
	px := gtx.Metric.HairlinePx()
	var sz image.Point
	if axis == layout.Horizontal {
		sz = image.Pt(gtx.Constraints.Max.X, px)
	} else {
		sz = image.Pt(px, gtx.Constraints.Max.Y)
	}
	if sz.X > 0 && sz.Y > 0 && col.A > 0 {
		paint.FillShape(gtx.Ops, col, clip.Rect{Max: sz}.Op())
	}
	return layout.Dimensions{Size: sz}
}

// Split divides available space along axis into two panes according to ratio
// (clamped to [0.05, 0.95], NaN-safe) separated by gap.
func Split(gtx layout.Context, axis layout.Axis, ratio float32, gap unit.Dp, first, second layout.Widget) layout.Dimensions {
	if math.IsNaN(float64(ratio)) || math.IsInf(float64(ratio), 0) {
		ratio = 0.5
	}
	if ratio < 0.05 {
		ratio = 0.05
	} else if ratio > 0.95 {
		ratio = 0.95
	}
	gapPx := gtx.Dp(gap)
	maxSz := gtx.Constraints.Max

	if axis == layout.Horizontal {
		avail := max(0, maxSz.X-gapPx)
		w1 := int(float32(avail)*ratio + 0.5)
		w2 := max(0, avail-w1)
		var d1, d2 layout.Dimensions
		if first != nil {
			g1 := gtx
			g1.Constraints = layout.Exact(image.Pt(w1, maxSz.Y))
			d1 = first(g1)
		}
		if second != nil {
			tr := op.Offset(image.Pt(w1+gapPx, 0)).Push(gtx.Ops)
			g2 := gtx
			g2.Constraints = layout.Exact(image.Pt(w2, maxSz.Y))
			d2 = second(g2)
			tr.Pop()
		}
		return layout.Dimensions{Size: image.Pt(maxSz.X, max(d1.Size.Y, d2.Size.Y))}
	}

	avail := max(0, maxSz.Y-gapPx)
	h1 := int(float32(avail)*ratio + 0.5)
	h2 := max(0, avail-h1)
	var d1, d2 layout.Dimensions
	if first != nil {
		g1 := gtx
		g1.Constraints = layout.Exact(image.Pt(maxSz.X, h1))
		d1 = first(g1)
	}
	if second != nil {
		tr := op.Offset(image.Pt(0, h1+gapPx)).Push(gtx.Ops)
		g2 := gtx
		g2.Constraints = layout.Exact(image.Pt(maxSz.X, h2))
		d2 = second(g2)
		tr.Pop()
	}
	_ = f32.Point{}
	return layout.Dimensions{Size: image.Pt(max(d1.Size.X, d2.Size.X), maxSz.Y)}
}
