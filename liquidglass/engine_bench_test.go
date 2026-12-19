// SPDX-License-Identifier: Unlicense OR MIT

package liquidglass

import (
	"image"
	"image/color"
	"testing"
)

func benchLiquidGlassRegion(b *testing.B, fullW, fullH, regW, regH int, clearMode bool) {
	bg := makeGridBackdrop(fullW, fullH)
	eng := NewEngine()
	p := DefaultParams(true, clearMode, color.NRGBA{}, 18)
	origin := image.Pt((fullW-regW)/2, (fullH-regH)/2)
	sz := image.Pt(regW, regH)

	// Warm plan cache + Dual-Kawase slabs + output RGBA.
	dst := eng.Render(nil, bg, origin, sz, p)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		dst = eng.Render(dst, bg, origin, sz, p)
	}
	b.StopTimer()
	if dst.Pix[len(dst.Pix)/2] == 0 && dst.Pix[len(dst.Pix)/2+3] == 0 {
		b.Fatal("unexpected empty center pixel")
	}
	if sec := b.Elapsed().Seconds(); sec > 0 {
		b.ReportMetric(float64(b.N)/sec, "fps")
	}
}

func BenchmarkLiquidGlass_Region_400x60(b *testing.B) {
	benchLiquidGlassRegion(b, 1920, 1080, 400, 60, true)
}

func BenchmarkLiquidGlass_Panel_320x900(b *testing.B) {
	benchLiquidGlassRegion(b, 1920, 1080, 320, 900, false)
}

func BenchmarkLiquidGlass_Full1080p(b *testing.B) {
	benchLiquidGlassRegion(b, 1920, 1080, 1920, 1080, false)
}

func BenchmarkLiquidGlass_Full4K(b *testing.B) {
	benchLiquidGlassRegion(b, 3840, 2160, 3840, 2160, false)
}

func BenchmarkLiquidGlass_Full8K(b *testing.B) {
	benchLiquidGlassRegion(b, 7680, 4320, 7680, 4320, false)
}
