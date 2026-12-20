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

func TestThinPillOpticalClampingAndWhisperDispersion(t *testing.T) {
	t.Parallel()

	// Thin 34px-tall toolbar pill: effective bevel <= 0.26*34 = 8.84px,
	// effective thickness <= 0.85*34 = 28.9px, calm undistorted center,
	// 1-pass silky micro-frost, linear-sRGB dark tint rgba(140,168,210,12),
	// crisp 1.15 specular rim, and subtle 0.008 dispersion.
	clearDark := ParamsForStyle(StyleClear, true, 0.20, 17)
	if clearDark.Dispersion != 0.008 {
		t.Fatalf("StyleClear dispersion = %v, want 0.008", clearDark.Dispersion)
	}
	if clearDark.BlurPasses != 1 {
		t.Fatalf("StyleClear BlurPasses = %d, want 1", clearDark.BlurPasses)
	}
	if clearDark.Tint != (color.NRGBA{R: 16, G: 21, B: 30, A: 108}) {
		t.Fatalf("StyleClear dark tint = %+v, want rgba(16,21,30,108)", clearDark.Tint)
	}
	if clearDark.SpecularStrength != 1.15 {
		t.Fatalf("StyleClear SpecularStrength = %v, want 1.15", clearDark.SpecularStrength)
	}
	if clearDark.Vibrancy != 1.30 {
		t.Fatalf("StyleClear Vibrancy = %v, want 1.30", clearDark.Vibrancy)
	}
	if clearDark.IOR != 1.42 || clearDark.BevelWidth != 12.0 || clearDark.Thickness != 18.0 || clearDark.CausticStrength != 0.14 {
		t.Fatalf("StyleClear optics = (IOR=%v Bevel=%v Thick=%v Caustic=%v), want (1.42, 12, 18, 0.14)",
			clearDark.IOR, clearDark.BevelWidth, clearDark.Thickness, clearDark.CausticStrength)
	}

	frostedDark := ParamsForStyle(StyleFrosted, true, 0.2, 16)
	if frostedDark.Tint != (color.NRGBA{R: 12, G: 15, B: 22, A: 145}) {
		t.Fatalf("StyleFrosted dark tint = %+v, want rgba(12,15,22,145)", frostedDark.Tint)
	}
	if frostedDark.BlurPasses != 4 || frostedDark.Vibrancy != 1.28 || frostedDark.SpecularStrength != 1.05 {
		t.Fatalf("StyleFrosted params = (Blur=%d Vib=%v Spec=%v), want (4, 1.28, 1.05)",
			frostedDark.BlurPasses, frostedDark.Vibrancy, frostedDark.SpecularStrength)
	}
	if frostedDark.IOR != 1.46 || frostedDark.Dispersion != 0.010 {
		t.Fatalf("StyleFrosted optics = (IOR=%v Disp=%v), want (1.46, 0.010)", frostedDark.IOR, frostedDark.Dispersion)
	}
	if frostedLight := ParamsForStyle(StyleFrosted, false, 0.8, 16); frostedLight.Tint != (color.NRGBA{R: 248, G: 250, B: 252, A: 165}) {
		t.Fatalf("StyleFrosted light tint = %+v, want rgba(248,250,252,165)", frostedLight.Tint)
	}
	if clearLight := ParamsForStyle(StyleClear, false, 0.8, 17); clearLight.Tint != (color.NRGBA{R: 255, G: 255, B: 255, A: 120}) {
		t.Fatalf("StyleClear light tint = %+v, want rgba(255,255,255,120)", clearLight.Tint)
	}
	if d := ParamsForStyle(StyleDarkObsidian, true, 0.2, 16).Dispersion; d != 0.014 {
		t.Fatalf("StyleDarkObsidian dispersion = %v, want 0.014", d)
	}
	// Light-mode StyleDarkObsidian must adapt to bright frosted quartz (never dark charcoal).
	if obsLight := ParamsForStyle(StyleDarkObsidian, false, 0.8, 16); obsLight.Tint.R < 220 || obsLight.Theme != ThemeTechnicalDaylight {
		t.Fatalf("StyleDarkObsidian light mode must render bright frosted glass, got %+v theme=%v", obsLight.Tint, obsLight.Theme)
	}
	if d := ParamsForStyle(StyleUltraThin, true, 0.2, 14).Dispersion; d != 0.008 {
		t.Fatalf("StyleUltraThin dispersion = %v, want 0.008", d)
	}

	// Even an oversized custom hero preset (BevelWidth=44, Thickness=115) must
	// clamp proportionally to minDim on a 220x34px toolbar pill so Snell shift
	// stays a gentle lip meniscus with zero S-loop grid inversion.
	oversized := clearDark
	oversized.BevelWidth = 44.0
	oversized.Thickness = 115.0
	sanPill := oversized.Sanitize(image.Pt(220, 34))
	if sanPill.BevelWidth > 0.26*34.0+1e-4 {
		t.Fatalf("34px pill BevelWidth = %v, want <= %v", sanPill.BevelWidth, 0.26*34.0)
	}
	if sanPill.Thickness > 0.85*34.0+1e-4 {
		t.Fatalf("34px pill Thickness = %v, want <= %v", sanPill.Thickness, 0.85*34.0)
	}
	// Center row y=17 must have zero vertical Snell displacement (calm text band).
	nxC, nyC, nzC, uC, _, _, _ := EvalBevelOptics(-17.0, 0, 1, sanPill)
	if nxC != 0 || nyC != 0 || nzC != 1 || uC != 0 {
		t.Fatalf("34px pill center row expected flat normal, got (%v,%v,%v) u=%v", nxC, nyC, nzC, uC)
	}
}
