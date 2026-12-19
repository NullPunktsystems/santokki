// SPDX-License-Identifier: Unlicense OR MIT

package paint

import (
	"image"
	"image/color"
	"testing"

	"github.com/NullPunktsystems/santokki/liquidglass"
	"github.com/NullPunktsystems/santokki/op"
)

func TestLiquidGlassOpZeroAllocsSteadyState(t *testing.T) {
	bg := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for i := 0; i < len(bg.Pix); i += 4 {
		bg.Pix[i] = 48
		bg.Pix[i+1] = 64
		bg.Pix[i+2] = 92
		bg.Pix[i+3] = 255
	}

	p := liquidglass.DefaultParams(true, true, color.NRGBA{}, 16)
	lg := NewLiquidGlassOp(image.Pt(20, 20), image.Pt(160, 48), p)
	lg.Backdrop = bg

	var ops op.Ops
	// Warm up op buffer and glass scratch.
	lg.Add(&ops)
	u := lg.Uniforms()
	if u.RectOriginAndSize[2] != 160 || u.RectOriginAndSize[3] != 48 {
		t.Fatalf("unexpected Uniforms size: %+v", u.RectOriginAndSize)
	}

	allocs := testing.AllocsPerRun(20, func() {
		ops.Reset()
		lg.Add(&ops)
	})
	if allocs > 0 {
		t.Fatalf("LiquidGlassOp.Add steady-state allocs = %.1f, want 0", allocs)
	}
}
