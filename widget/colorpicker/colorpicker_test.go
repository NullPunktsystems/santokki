// SPDX-License-Identifier: Unlicense OR MIT

package colorpicker

import (
	"image"
	"image/color"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
)

func absDiff(a, b uint8) uint8 {
	if a > b {
		return a - b
	}
	return b - a
}

func TestHSVAndHSLRoundTrip(t *testing.T) {
	for _, want := range DefaultSwatches() {
		h, s, v, a := RGBAToHSV(want)
		gotHSV := HSVToRGBA(h, s, v, a)
		if absDiff(gotHSV.R, want.R) > 1 || absDiff(gotHSV.G, want.G) > 1 || absDiff(gotHSV.B, want.B) > 1 || gotHSV.A != want.A {
			t.Fatalf("HSV round-trip mismatch: want %+v, got %+v", want, gotHSV)
		}

		hh, hs, hl, ha := RGBAToHSL(want)
		gotHSL := HSLToRGBA(hh, hs, hl, ha)
		if absDiff(gotHSL.R, want.R) > 1 || absDiff(gotHSL.G, want.G) > 1 || absDiff(gotHSL.B, want.B) > 1 || gotHSL.A != want.A {
			t.Fatalf("HSL round-trip mismatch: want %+v, got %+v", want, gotHSL)
		}
	}
}

func TestZeroAllocReadoutsAndSwatches(t *testing.T) {
	cp := New(color.NRGBA{R: 0xE8, G: 0x6F, B: 0x3A, A: 0xFF})
	var buf [32]byte
	if got := string(cp.AppendHex(buf[:0])); got != "#E86F3A" {
		t.Fatalf("AppendHex = %q, want #E86F3A", got)
	}
	if got := string(cp.AppendRGB(buf[:0])); got != "rgb(232, 111, 58)" {
		t.Fatalf("AppendRGB = %q, want rgb(232, 111, 58)", got)
	}
	if got := string(cp.AppendHSL(buf[:0])); got != "hsl(18, 79%, 57%)" {
		t.Fatalf("AppendHSL = %q, want hsl(18, 79%%, 57%%)", got)
	}
	if !cp.SelectSwatch(1) {
		t.Fatal("SelectSwatch(1) failed")
	}
	if got := string(cp.AppendHex(buf[:0])); got != "#3B82F6" {
		t.Fatalf("swatch 1 hex = %q, want #3B82F6", got)
	}
}

func BenchmarkColorPickerLayout(b *testing.B) {
	cp := New(color.NRGBA{R: 0xE8, G: 0x6F, B: 0x3A, A: 0xFF})
	var ops op.Ops
	ops.Reserve(128*1024, 128)
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(280, 340)),
	}
	var scratch [32]byte
	readout := func(gtx layout.Context, cur color.NRGBA) layout.Dimensions {
		_ = cp.AppendHex(scratch[:0])
		_ = cp.AppendRGB(scratch[:0])
		_ = cp.AppendHSL(scratch[:0])
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}

	// Warm up ops buffer.
	_ = cp.Layout(gtx, readout)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ops.Reset()
		_ = cp.Layout(gtx, readout)
	}
}
