// SPDX-License-Identifier: Unlicense OR MIT

package ui

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
)

func testContext(ops *op.Ops, w, h int) layout.Context {
	return layout.Context{
		Ops:         ops,
		Metric:      unit.Metric{PxPerDp: 1.5, PxPerSp: 1.5},
		Constraints: layout.Constraints{Max: image.Pt(w, h)},
	}
}

func boxWidget(w, h int) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(w, h))}
	}
}

func TestStacksPadCardDividerAndSplit(t *testing.T) {
	t.Parallel()

	var ops op.Ops
	gtx := testContext(&ops, 600, 400)

	// VStack: 40 + 12 (8dp @ 1.5x) + 60 = 112px tall, 120px wide.
	vd := VStack(gtx, 8, boxWidget(100, 40), boxWidget(120, 60))
	if vd.Size != image.Pt(120, 112) {
		t.Fatalf("VStack size = %v, want (120,112)", vd.Size)
	}

	// HStack: 100 + 12 + 80 = 192px wide, 60px tall.
	hd := HStack(gtx, 8, boxWidget(100, 40), boxWidget(80, 60))
	if hd.Size != image.Pt(192, 60) {
		t.Fatalf("HStack size = %v, want (192,60)", hd.Size)
	}

	// Card with 10dp pad (15px @ 1.5x): 100+30 x 40+30 = 130x70.
	cd := Card(gtx, color.NRGBA{R: 26, G: 28, B: 30, A: 255}, color.NRGBA{R: 80, G: 84, B: 90, A: 255}, 8, 10, boxWidget(100, 40))
	if cd.Size != image.Pt(130, 70) {
		t.Fatalf("Card size = %v, want (130,70)", cd.Size)
	}

	// Divider is 1 physical pixel regardless of 1.5x HiDPI.
	dd := Divider(gtx, layout.Horizontal, color.NRGBA{R: 200, G: 200, B: 200, A: 255})
	if dd.Size != image.Pt(600, 1) {
		t.Fatalf("Divider size = %v, want (600,1)", dd.Size)
	}

	// Split handles NaN ratio safely (defaults to 0.5).
	sd := Split(gtx, layout.Horizontal, float32(math.NaN()), 4, boxWidget(600, 400), boxWidget(600, 400))
	if sd.Size != image.Pt(600, 400) {
		t.Fatalf("Split size = %v, want (600,400)", sd.Size)
	}
}

func TestLayoutUIZeroAllocsSteadyState(t *testing.T) {
	var ops op.Ops
	w1 := boxWidget(100, 30)
	w2 := boxWidget(120, 40)
	w3 := boxWidget(80, 20)

	run := func() {
		ops.Reset()
		gtx := testContext(&ops, 800, 600)
		_ = VStack(gtx, 8, w1, w2, w3)
		_ = HStack(gtx, 8, w1, w2)
		_ = Pad(gtx, 8, w1)
		_ = Divider(gtx, layout.Horizontal, color.NRGBA{R: 120, G: 120, B: 120, A: 255})
		_ = Split(gtx, layout.Horizontal, 0.3, 4, w1, w2)
	}
	run() // warm ops buffer
	if allocs := testing.AllocsPerRun(50, run); allocs != 0 {
		t.Fatalf("layout/ui steady-state allocs = %.1f, want 0", allocs)
	}
}
