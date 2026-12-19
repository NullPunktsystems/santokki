// SPDX-License-Identifier: Unlicense OR MIT

package material_test

import (
	"image"
	"math"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"
	"github.com/NullPunktsystems/santokki/widget/material"
)

func TestIndustrialDefaultsAndProgressBarNaN(t *testing.T) {
	th := material.NewTheme()
	if th.Palette != material.PrecisionDarkPalette() {
		t.Fatalf("default material.NewTheme() palette = %+v, want PrecisionDarkPalette", th.Palette)
	}
	if th.TextSize < 12 {
		t.Fatalf("default TextSize = %v, want >= 12sp", th.TextSize)
	}
	var click widget.Clickable
	btn := material.Button(th, &click, "RUN")
	if btn.CornerRadius > 2 {
		t.Fatalf("default Button CornerRadius = %v, want <= 2dp", btn.CornerRadius)
	}
	if btn.TextSize < 12 {
		t.Fatalf("default Button TextSize = %v, want >= 12sp", btn.TextSize)
	}

	var o op.Ops
	gtx := layout.Context{
		Ops:         &o,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(200, 8)),
	}
	dims := material.ProgressBar(th, float32(math.NaN())).Layout(gtx)
	if dims.Size.X != 200 || dims.Size.Y <= 0 {
		t.Fatalf("ProgressBar(NaN) dims = %+v", dims)
	}
	var sb widget.Scrollbar
	sbStyle := material.Scrollbar(th, &sb)
	if sbStyle.Indicator.CornerRadius > 2 {
		t.Fatalf("Scrollbar CornerRadius = %v, want <= 2dp", sbStyle.Indicator.CornerRadius)
	}
	var list widget.List
	list.Axis = layout.Vertical
	// Zero-element list must not divide by zero or produce NaN in scrollbar math.
	listDims := material.List(th, &list).Layout(gtx, 0, func(gtx layout.Context, idx int) layout.Dimensions {
		return layout.Dimensions{}
	})
	if listDims.Size.X < 0 || listDims.Size.Y < 0 {
		t.Fatalf("empty List dims = %+v", listDims)
	}
}
