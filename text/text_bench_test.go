// SPDX-License-Identifier: Unlicense OR MIT

package text_test

import (
	"fmt"
	"testing"

	"github.com/NullPunktsystems/santokki/font/gofont"
	"github.com/NullPunktsystems/santokki/text"
	"golang.org/x/image/math/fixed"
)

func BenchmarkShaperHUDNumericRepeated(b *testing.B) {
	sh := text.NewShaper(text.NoSystemFonts(), text.WithCollection(gofont.Collection()))
	params := text.Parameters{
		PxPerEm:  fixed.I(12),
		MinWidth: 0,
		MaxWidth: 400,
		MaxLines: 1,
	}
	hudStrings := []string{
		"FPS 144.0 | 6.9 ms | 128k tris",
		"MACH 0.85 | ALT 10,500 m | CL 0.42",
		"X: +124.50 mm  Y: -42.10 mm  Z: +8.00 mm",
		"NOMINAL | 0 DRC | 4x MSAA",
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		sh.LayoutString(params, hudStrings[i&3])
		for {
			if _, ok := sh.NextGlyph(); !ok {
				break
			}
		}
	}
}

func BenchmarkShaperCADTable24Cells(b *testing.B) {
	sh := text.NewShaper(text.NoSystemFonts(), text.WithCollection(gofont.Collection()))
	params := text.Parameters{
		PxPerEm:  fixed.I(12),
		MinWidth: 0,
		MaxWidth: 240,
		MaxLines: 1,
	}
	cells := make([]string, 24)
	for i := range cells {
		cells[i] = fmt.Sprintf("CELL-%02d: %6.2f mm [OK]", i+1, float64(i)*12.35+1.0)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		sh.LayoutString(params, cells[i%len(cells)])
		for {
			if _, ok := sh.NextGlyph(); !ok {
				break
			}
		}
	}
}
