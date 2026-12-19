// SPDX-License-Identifier: Unlicense OR MIT

package layout

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
)

func TestFlexAndInsetLayoutParity(t *testing.T) {
	t.Parallel()

	var o op.Ops
	gtx := Context{
		Ops:         &o,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: Exact(image.Pt(800, 60)),
	}

	leaf := func(w, h int) Widget {
		return func(gtx Context) Dimensions {
			return Dimensions{Size: image.Pt(w, h), Baseline: 4}
		}
	}

	// 1. Rigid-only (<=16 children) fast path.
	o.Reset()
	dims := Flex{Axis: Horizontal, Alignment: Middle, Gap: 8}.Layout(gtx,
		Rigid(leaf(50, 20)),
		Rigid(leaf(70, 30)),
		Rigid(leaf(40, 24)),
	)
	if dims.Size != image.Pt(800, 60) {
		t.Fatalf("Rigid-only Flex dims = %v, want (800,60)", dims.Size)
	}

	// 2. >16 children (heap spill path).
	many := make([]FlexChild, 24)
	for i := range many {
		if i%3 == 0 {
			many[i] = Flexed(1, leaf(20, 20))
		} else {
			many[i] = Rigid(leaf(20, 20))
		}
	}
	o.Reset()
	dimsMany := Flex{Axis: Horizontal, Spacing: SpaceBetween}.Layout(gtx, many...)
	if dimsMany.Size != image.Pt(800, 60) {
		t.Fatalf("24-child Flex dims = %v, want (800,60)", dimsMany.Size)
	}

	// 3. Zero and non-zero Inset parity.
	o.Reset()
	dZero := Inset{}.Layout(gtx, leaf(100, 20))
	if dZero.Size != image.Pt(100, 20) || dZero.Baseline != 4 {
		t.Fatalf("zero Inset dims = %+v, want (100,20) baseline=4", dZero)
	}
	o.Reset()
	dPad := Inset{Top: 6, Bottom: 8, Left: 10, Right: 12}.Layout(gtx, leaf(100, 20))
	if dPad.Size != image.Pt(122, 34) || dPad.Baseline != 12 {
		t.Fatalf("padded Inset dims = %+v, want (122,34) baseline=12", dPad)
	}
}
