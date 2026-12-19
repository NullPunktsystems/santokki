// SPDX-License-Identifier: Unlicense OR MIT

package layout_test

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
)

func BenchmarkFlexLayout(b *testing.B) {
	var ops op.Ops
	ops.Reserve(16*1024, 128)
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1280, 32)),
	}
	leaf := func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(80, 24)}
	}
	children := []layout.FlexChild{
		layout.Rigid(leaf),
		layout.Flexed(1, leaf),
		layout.Rigid(leaf),
		layout.Flexed(2, leaf),
		layout.Rigid(leaf),
		layout.Rigid(leaf),
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		ops.Reset()
		layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
	}
}

func BenchmarkStackLayout(b *testing.B) {
	var ops op.Ops
	ops.Reserve(16*1024, 128)
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(800, 600)),
	}
	bg := func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Min}
	}
	fg := func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(200, 40)}
	}
	children := []layout.StackChild{
		layout.Expanded(bg),
		layout.Stacked(fg),
		layout.Stacked(fg),
		layout.Stacked(fg),
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		ops.Reset()
		layout.Stack{Alignment: layout.Center}.Layout(gtx, children...)
	}
}

func BenchmarkInsetLayout(b *testing.B) {
	var ops op.Ops
	ops.Reserve(4096, 32)
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(400, 40)),
	}
	in := layout.Inset{Top: 6, Bottom: 6, Left: 10, Right: 10}
	leaf := func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(100, 20)}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		ops.Reset()
		in.Layout(gtx, leaf)
	}
}

func BenchmarkListLayout(b *testing.B) {
	var ops op.Ops
	ops.Reserve(32*1024, 256)
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(320, 600)),
	}
	var list layout.List
	list.Axis = layout.Vertical
	elem := func(gtx layout.Context, idx int) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(320, 24)}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		ops.Reset()
		list.Layout(gtx, 200, elem)
	}
}
