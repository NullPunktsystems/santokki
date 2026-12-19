// SPDX-License-Identifier: Unlicense OR MIT

package text

import (
	"fmt"
	"testing"

	giofont "github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/font/gofont"
	"github.com/NullPunktsystems/santokki/io/system"
	"golang.org/x/image/math/fixed"
)

func assertExactGlyphParity(t *testing.T, shFast, shRef *Shaper, params Parameters, s string) {
	t.Helper()
	got := collectGlyphs(shFast, params, s)
	want := collectGlyphs(shRef, params, s)
	if len(got) != len(want) {
		t.Fatalf("%q (font=%+v align=%v maxW=%d): glyph count = %d, want %d", s, params.Font, params.Alignment, params.MaxWidth, len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%q (font=%+v align=%v maxW=%d) glyph[%d] mismatch:\n got: %+v\nwant: %+v", s, params.Font, params.Alignment, params.MaxWidth, i, got[i], want[i])
		}
	}
}

func TestFastASCIIExactGlyphParityLabels(t *testing.T) {
	t.Parallel()

	shFast := NewShaper(NoSystemFonts(), WithCollection(gofont.Collection()))
	shRef := NewShaper(NoSystemFonts(), WithCollection(gofont.Collection()))
	shRef.fastASCII.disabled = true
	shRef.fastDigits.disabled = true

	labels := []string{
		"Design",
		"Studio",
		"Inspector",
		"File",
		"Props",
		"Airfoil",
		"Save Project",
		"Export STEP (AP242)",
		"Ctrl+Shift+S",
		"Viewport: 4x MSAA | 240 Hz",
		"AVATAR To Wa Te Va Yo LT FA",
		"fi fl ff ffi ffl",
		" Leading space",
		"Trailing space ",
		"Double  Space",
		"a",
		"!\"#$%&'()*+,-./0123456789:;<=>?@ABCDEFGHIJKLMNOPQRSTUVWXYZ[\\]^_`abcdefghijklmnopqrstuvwxyz{|}~",
		// Fallback edge cases: empty, control chars, non-ASCII, emoji, RTL text
		"",
		"Line 1\nLine 2",
		"Tab\tSeparated",
		"Café résumé naïve",
		"한국어 라벨",
		"🚀 Launch",
	}

	fonts := []giofont.Font{
		{}, // Go Regular
		{Weight: giofont.Bold},
		{Style: giofont.Italic},
		{Typeface: "Go Mono"},
	}

	for _, f := range fonts {
		for _, align := range []Alignment{Start, Middle, End} {
			params := Parameters{
				Font:      f,
				Alignment: align,
				PxPerEm:   fixed.I(13),
				MinWidth:  80,
				MaxWidth:  1200,
				MaxLines:  1,
			}
			for _, s := range labels {
				assertExactGlyphParity(t, shFast, shRef, params, s)
			}
		}
	}

	// Verify automatic fallback when wrapping/truncation/RTL/DisableSpaceTrim/MaxWidth<=0 apply.
	edgeParams := []Parameters{
		{PxPerEm: fixed.I(13), MaxWidth: 28, MaxLines: 1},                                // tight wrap/truncate
		{PxPerEm: fixed.I(13), MaxWidth: 28, MaxLines: 0},                                // multi-line wrap
		{PxPerEm: fixed.I(13), MaxWidth: 0, MaxLines: 1},                                 // zero MaxWidth
		{PxPerEm: fixed.I(13), MaxWidth: 400, MaxLines: 1, DisableSpaceTrim: true},       // trailing space preserved
		{PxPerEm: fixed.I(13), MaxWidth: 400, MaxLines: 1, Locale: system.Locale{Direction: system.RTL}},
	}
	for _, p := range edgeParams {
		for _, s := range []string{"Design", "Save Project", "Save Project ", "Inspector Panel"} {
			assertExactGlyphParity(t, shFast, shRef, p, s)
		}
	}
}

func TestFastASCIIExhaustiveAll95x95PairsParity(t *testing.T) {
	t.Parallel()

	shFast := NewShaper(NoSystemFonts(), WithCollection(gofont.Collection()))
	shRef := NewShaper(NoSystemFonts(), WithCollection(gofont.Collection()))
	shRef.fastASCII.disabled = true
	shRef.fastDigits.disabled = true

	fonts := []giofont.Font{
		{},
		{Weight: giofont.Bold},
		{Typeface: "Go Mono"},
	}
	var buf [2]byte
	for _, f := range fonts {
		params := Parameters{
			Font:     f,
			PxPerEm:  fixed.I(12),
			MaxWidth: 400,
			MaxLines: 1,
		}
		for a := byte(fastASCIIMin); a <= fastASCIIMax; a++ {
			buf[0] = a
			for b := byte(fastASCIIMin); b <= fastASCIIMax; b++ {
				buf[1] = b
				assertExactGlyphParity(t, shFast, shRef, params, string(buf[:]))
			}
		}
	}
}

func TestFastASCIIZeroAllocsDynamicLabels(t *testing.T) {
	sh := NewShaper(NoSystemFonts(), WithCollection(gofont.Collection()))
	params := Parameters{
		PxPerEm:  fixed.I(13),
		MinWidth: 0,
		MaxWidth: 600,
		MaxLines: 1,
	}

	// Verify representative UI labels actually hit tryFastASCIILayout (not HarfBuzz fallback).
	hitLabels := []string{
		"Design",
		"Studio",
		"Inspector",
		"File",
		"Props",
		"Airfoil",
		"Save Project",
	}
	for _, lbl := range hitLabels {
		if !sh.tryFastASCIILayout(params, lbl) {
			t.Fatalf("expected %q to hit tryFastASCIILayout fast path", lbl)
		}
	}

	// Pre-build 256 distinct UI labels exceeding hotLayout/layoutCache.
	strs := make([]string, 256)
	prefixes := []string{"Design", "Studio", "Inspector", "File", "Props", "Airfoil", "Save Project", "Mesh Node"}
	for i := range strs {
		strs[i] = fmt.Sprintf("%s #%03d [Active]", prefixes[i%len(prefixes)], i)
	}

	// Warm printable ASCII glyph table once.
	for _, s := range strs[:16] {
		sh.LayoutString(params, s)
		for _, ok := sh.NextGlyph(); ok; _, ok = sh.NextGlyph() {
		}
	}

	idx := 0
	allocs := testing.AllocsPerRun(200, func() {
		sh.LayoutString(params, strs[idx&255])
		idx++
		for {
			if _, ok := sh.NextGlyph(); !ok {
				break
			}
		}
	})
	if allocs != 0 {
		t.Fatalf("dynamic ASCII UI label LayoutString allocs/op = %.1f, want 0", allocs)
	}
}

func benchASCIILabels(b *testing.B, disableFast bool) {
	sh := NewShaper(NoSystemFonts(), WithCollection(gofont.Collection()))
	sh.fastASCII.disabled = disableFast
	sh.fastDigits.disabled = disableFast
	params := Parameters{
		PxPerEm:  fixed.I(13),
		MinWidth: 0,
		MaxWidth: 600,
		MaxLines: 1,
	}

	prefixes := []string{"Design", "Studio", "Inspector", "File", "Props", "Airfoil", "Save Project", "Layer"}
	strs := make([]string, 1024)
	for i := range strs {
		strs[i] = fmt.Sprintf("%s %04d", prefixes[i&7], i)
	}
	// Warm glyph table.
	for i := range 16 {
		sh.LayoutString(params, strs[i])
		for _, ok := sh.NextGlyph(); ok; _, ok = sh.NextGlyph() {
		}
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

func BenchmarkShaperASCIILabels_HarfBuzzRef(b *testing.B) {
	benchASCIILabels(b, true)
}

func BenchmarkShaperASCIILabels_FastASCII(b *testing.B) {
	benchASCIILabels(b, false)
}
