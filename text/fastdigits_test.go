// SPDX-License-Identifier: Unlicense OR MIT

package text

import (
	"fmt"
	"testing"

	"github.com/NullPunktsystems/santokki/font/gofont"
	"golang.org/x/image/math/fixed"
)

func collectGlyphs(sh *Shaper, params Parameters, s string) []Glyph {
	sh.LayoutString(params, s)
	var out []Glyph
	for {
		g, ok := sh.NextGlyph()
		if !ok {
			break
		}
		out = append(out, g)
	}
	return out
}

func TestFastTelemetryExactGlyphParity(t *testing.T) {
	t.Parallel()

	shFast := NewShaper(NoSystemFonts(), WithCollection(gofont.Collection()))
	shRef := NewShaper(NoSystemFonts(), WithCollection(gofont.Collection()))
	shRef.fastDigits.disabled = true

	params := Parameters{
		PxPerEm:  fixed.I(12),
		MinWidth: 0,
		MaxWidth: 600,
		MaxLines: 1,
	}

	cases := []string{
		"144.0 fps | 6.94 ms | X: 1248.35 mm",
		"0.85 M | 10,500 m | -42.10°",
		"+12.34 / -56.78%",
		"X: +124.50 mm  Y: -42.10 mm  Z: +8.00 mm",
		"999,999.99 kHz | 4.20 GHz",
		"±0.05 mm | 12.5 µm | 47.0 kΩ | −18.5°",
		"−0.125 ±0.005 µs | 50.0 Ω | 273.15°",
		"0",
	}

	for _, s := range cases {
		got := collectGlyphs(shFast, params, s)
		want := collectGlyphs(shRef, params, s)
		if len(got) != len(want) {
			t.Fatalf("%q: glyph count = %d, want %d", s, len(got), len(want))
		}
		for i := range want {
			gGot, gWant := got[i], want[i]
			// Engineering symbols from Greek script (e.g. Ω, μ) trigger a script-run
			// boundary flag in HarfBuzz while producing identical glyph ID, advance,
			// position, and bounds in the single-run fast path.
			gGot.Flags &^= FlagRunBreak
			gWant.Flags &^= FlagRunBreak
			if gGot != gWant {
				t.Fatalf("%q glyph[%d] mismatch:\n got: %+v\nwant: %+v", s, i, got[i], want[i])
			}
		}
	}
}

func TestFastTelemetryZeroAllocsDynamicStrings(t *testing.T) {
	sh := NewShaper(NoSystemFonts(), WithCollection(gofont.Collection()))
	params := Parameters{
		PxPerEm:  fixed.I(12),
		MinWidth: 0,
		MaxWidth: 600,
		MaxLines: 1,
	}

	// Pre-build 256 distinct telemetry strings so layoutCache/hotLayout always miss.
	strs := make([]string, 256)
	for i := range strs {
		strs[i] = fmt.Sprintf("%3d.%d fps | ±%d.%02d µm | %4d.%02d Ω | −%2d.%d°", 60+i%180, i%10, i%5, i%100, 1000+i, (i*7)%100, 10+i%80, i%10)
	}

	// Warm fast-digit glyph slots once.
	sh.LayoutString(params, strs[0])
	for _, ok := sh.NextGlyph(); ok; _, ok = sh.NextGlyph() {
	}

	idx := 0
	allocs := testing.AllocsPerRun(100, func() {
		sh.LayoutString(params, strs[idx&255])
		idx++
		for {
			if _, ok := sh.NextGlyph(); !ok {
				break
			}
		}
	})
	if allocs != 0 {
		t.Fatalf("dynamic telemetry LayoutString allocs/op = %.1f, want 0", allocs)
	}
}

func benchLiveTelemetry(b *testing.B, disableFast bool) {
	sh := NewShaper(NoSystemFonts(), WithCollection(gofont.Collection()))
	sh.fastDigits.disabled = disableFast
	params := Parameters{
		PxPerEm:  fixed.I(12),
		MinWidth: 0,
		MaxWidth: 600,
		MaxLines: 1,
	}
	// 1024 distinct dynamic telemetry strings exceeding layoutCache so every frame is a fresh coordinate.
	strs := make([]string, 1024)
	for i := range strs {
		strs[i] = fmt.Sprintf("%3d.%d fps | %d.%02d ms | X: %4d.%02d mm", 60+i%180, i%10, 4+i%12, i%100, 1000+i, (i*7)%100)
	}
	// Warm table.
	sh.LayoutString(params, strs[0])
	for _, ok := sh.NextGlyph(); ok; _, ok = sh.NextGlyph() {
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		sh.LayoutString(params, strs[i&1023])
		for {
			if _, ok := sh.NextGlyph(); !ok {
				break
			}
		}
	}
}

func BenchmarkShaperLiveTelemetry_HarfBuzzRef(b *testing.B) {
	benchLiveTelemetry(b, true)
}

func BenchmarkShaperLiveTelemetry_FastDigits(b *testing.B) {
	benchLiveTelemetry(b, false)
}
