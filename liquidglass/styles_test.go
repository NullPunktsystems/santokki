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

func TestCapsuleCircleContinuityAndConvexDomeProfile(t *testing.T) {
	t.Parallel()

	// Circular droplet buttons and full-height stadium pills must blend SquircleN
	// to 2.0 (true Euclidean circle/capsule) and scale Thickness proportionally
	// when BevelWidth is clamped to widget bounds.
	raw := ParamsForStyle(StyleClear, false, 0.45, 36)
	raw.BevelWidth = 44
	raw.Thickness = 88
	sanCircle := raw.Sanitize(image.Pt(60, 60))
	if sanCircle.SquircleN != 2.0 {
		t.Fatalf("circular button SquircleN = %v, want 2.0", sanCircle.SquircleN)
	}
	if sanCircle.Thickness >= raw.Thickness {
		t.Fatalf("expected proportional Thickness scaling on compact circle, got %v", sanCircle.Thickness)
	}

	// Rectangular card with moderate corner radius preserves SquircleN = 4.0.
	sanCard := raw.Sanitize(image.Pt(400, 260))
	if sanCard.SquircleN != 4.0 {
		t.Fatalf("rectangular card SquircleN = %v, want 4.0", sanCard.SquircleN)
	}

	// C2 convex dome must join flat center seamlessly at edgeDist == BevelWidth
	// while delivering active convex lens tilt at mid-bevel (u = 0.5).
	nx0, ny0, nz0, u0, _, _, _ := EvalBevelOptics(-sanCard.BevelWidth, 1, 0, sanCard)
	if nx0 != 0 || ny0 != 0 || nz0 != 1 || u0 != 0 {
		t.Fatalf("expected seamless flat join at inner bevel boundary, got N=(%v,%v,%v) u=%v", nx0, ny0, nz0, u0)
	}
	nxMid, _, nzMid, uMid, _, _, _ := EvalBevelOptics(-sanCard.BevelWidth*0.5, 1, 0, sanCard)
	if nxMid < 0.30 || nzMid >= 0.96 || uMid < 0.49 || uMid > 0.51 {
		t.Fatalf("expected full convex mid-dome tilt at u=0.5, got nx=%v nz=%v u=%v", nxMid, nzMid, uMid)
	}
}
