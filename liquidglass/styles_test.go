// SPDX-License-Identifier: Unlicense OR MIT

package liquidglass

import (
	"image"
	"image/color"
	"testing"
)

func TestAllSevenStylePresets(t *testing.T) {
	bg := makeGridBackdrop(320, 160)
	eng := NewEngine()
	styles := AllStyles()
	if len(styles) != 7 {
		t.Fatalf("len(AllStyles()) = %d, want 7", len(styles))
	}
	seen := make(map[string]bool)
	for _, st := range styles {
		name := st.String()
		if name == "" || name == "Unknown" || seen[name] {
			t.Fatalf("invalid or duplicate style name %q", name)
		}
		seen[name] = true
		for _, dark := range []bool{true, false} {
			p := ParamsForStyle(st, dark, 0.4, 20)
			if st == StyleIndustrial && p.CornerRadius > 2 {
				t.Errorf("StyleIndustrial corner radius = %v, want <= 2", p.CornerRadius)
			}
			if st == StylePrism && p.Dispersion < 0.10 {
				t.Errorf("StylePrism dispersion = %v, want >= 0.10", p.Dispersion)
			}
			dst := eng.Render(nil, bg, image.Pt(20, 20), image.Pt(240, 80), p)
			if dst.Bounds().Size() != image.Pt(240, 80) {
				t.Fatalf("style %s dark=%v wrong size %v", name, dark, dst.Bounds().Size())
			}
		}
	}
	// Custom tinted style preserves accent RGB.
	accent := color.NRGBA{R: 0x38, G: 0x98, B: 0xFF, A: 0xFF}
	pt := ParamsForTintedStyle(StyleTinted, accent, true, 0.5, 22)
	if pt.Tint.R != accent.R || pt.Tint.G != accent.G || pt.Tint.B != accent.B {
		t.Fatalf("StyleTinted did not preserve accent RGB: got %+v", pt.Tint)
	}
}
