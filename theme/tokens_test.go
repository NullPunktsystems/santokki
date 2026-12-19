// SPDX-License-Identifier: Apache-2.0

package theme

import (
	"image/color"
	"math"
	"sync"
	"testing"
)

func TestAllPresetsMeetWCAGAA(t *testing.T) {
	presets := AllPresets()
	if len(presets) != 4 {
		t.Fatalf("expected 4 built-in presets, got %d", len(presets))
	}
	for _, p := range presets {
		if violations := AuditPreset(p); len(violations) > 0 {
			for _, v := range violations {
				t.Errorf("preset %q failed WCAG AA for %s: ratio=%.2f < %.2f", p.Name, v.Pair, v.Ratio, v.Required)
			}
		}
		if !MeetsAA(p.Text, p.Surface) {
			t.Errorf("preset %q Text/Surface failed MeetsAA (%.2f)", p.Name, ContrastRatio(p.Text, p.Surface))
		}
		if !MeetsAA(p.Text, p.Elevated) {
			t.Errorf("preset %q Text/Elevated failed MeetsAA (%.2f)", p.Name, ContrastRatio(p.Text, p.Elevated))
		}
		if !MeetsAA(p.Muted, p.Surface) {
			t.Errorf("preset %q Muted/Surface failed MeetsAA (%.2f)", p.Name, ContrastRatio(p.Muted, p.Surface))
		}
	}

	// HighContrast must satisfy WCAG AAA (>= 7.0:1) on body & muted text.
	hc := HighContrastTokens()
	for _, pair := range []struct {
		name   string
		fg, bg color.NRGBA
	}{
		{"Text/Surface", hc.Text, hc.Surface},
		{"Text/Elevated", hc.Text, hc.Elevated},
		{"Muted/Surface", hc.Muted, hc.Surface},
		{"Accent/ContrastFg", hc.Accent, hc.Palette.ContrastFg},
		{"Danger/Surface", hc.Danger, hc.Surface},
		{"Success/Surface", hc.Success, hc.Surface},
	} {
		if !MeetsAAA(pair.fg, pair.bg) {
			t.Errorf("HighContrast %s failed WCAG AAA: ratio=%.2f < 7.0", pair.name, ContrastRatio(pair.fg, pair.bg))
		}
	}
}

func TestWCAGContrastMath(t *testing.T) {
	black := color.NRGBA{R: 0, G: 0, B: 0, A: 255}
	white := color.NRGBA{R: 255, G: 255, B: 255, A: 255}

	if l := RelativeLuminance(black); l != 0 {
		t.Fatalf("black luminance = %v, want 0", l)
	}
	if l := RelativeLuminance(white); math.Abs(l-1.0) > 1e-9 {
		t.Fatalf("white luminance = %v, want 1", l)
	}
	if cr := ContrastRatio(white, black); math.Abs(cr-21.0) > 1e-6 {
		t.Fatalf("white/black contrast = %v, want 21.0", cr)
	}
	if cr := ContrastRatio(black, black); math.Abs(cr-1.0) > 1e-9 {
		t.Fatalf("black/black contrast = %v, want 1.0", cr)
	}
	if !MeetsAAA(white, black) || !MeetsAA(white, black) || !MeetsAALarge(white, black) || !MeetsAAALarge(white, black) {
		t.Fatal("white/black must pass all WCAG thresholds")
	}

	// Alpha compositing: 50% white over black -> mid-gray (~#808080).
	halfWhite := color.NRGBA{R: 255, G: 255, B: 255, A: 128}
	comp := CompositeOver(halfWhite, black)
	if comp.A != 255 || comp.R < 127 || comp.R > 129 {
		t.Fatalf("unexpected CompositeOver(50%% white, black) = %+v", comp)
	}
	if cr := ContrastRatio(halfWhite, black); cr <= 4.0 || cr >= 7.0 {
		t.Fatalf("unexpected translucent contrast = %.2f", cr)
	}

	// BestForeground picks black on white and white on black.
	if best := BestForeground(white, black, white); best != black {
		t.Fatalf("BestForeground(white) = %+v, want black", best)
	}
	if best := BestForeground(black, black, white); best != white {
		t.Fatalf("BestForeground(black) = %+v, want white", best)
	}
}

func TestLerpCrossfadeAndNaNSafety(t *testing.T) {
	dark := PrecisionDarkTokens()
	light := TechnicalDaylightTokens()

	if got := Lerp(dark, light, 0); got != dark {
		t.Fatal("Lerp(0) != dark")
	}
	if got := Lerp(dark, light, 1); got != light {
		t.Fatal("Lerp(1) != light")
	}
	if got := Lerp(dark, light, -10); got != dark {
		t.Fatal("Lerp(-10) did not clamp to dark")
	}
	if got := Lerp(dark, light, 10); got != light {
		t.Fatal("Lerp(10) did not clamp to light")
	}
	if got := Lerp(dark, light, float32(math.NaN())); got != dark {
		t.Fatal("Lerp(NaN) did not safely clamp to dark")
	}
	if got := Lerp(dark, light, float32(math.Inf(1))); got != light {
		t.Fatal("Lerp(+Inf) did not safely clamp to light")
	}
	if got := Lerp(dark, light, float32(math.Inf(-1))); got != dark {
		t.Fatal("Lerp(-Inf) did not safely clamp to dark")
	}

	mid := Lerp(dark, light, 0.5)
	if mid.Surface.R <= dark.Surface.R || mid.Surface.R >= light.Surface.R {
		t.Fatalf("unexpected midpoint Surface.R = %d (dark=%d light=%d)", mid.Surface.R, dark.Surface.R, light.Surface.R)
	}
	if math.IsNaN(float64(mid.Glass.RefractionIOR)) || math.IsNaN(float64(mid.Glass.BlurRadius)) {
		t.Fatal("midpoint GlassTokens contains NaN")
	}

	var cf Crossfader
	cf.Start(dark, light)
	if !cf.Active {
		t.Fatal("Crossfader should be active after Start")
	}
	_ = cf.Advance(0.25)
	_ = cf.Advance(0.25)
	end := cf.Advance(0.6)
	if cf.Active || end != light {
		t.Fatalf("Crossfader did not finish cleanly: active=%v", cf.Active)
	}
}

func TestPresetLookupAndConstructors(t *testing.T) {
	for _, tc := range []struct {
		query string
		want  string
	}{
		{"precision-dark", "precision-dark"},
		{"TechnicalDaylight", "technical-daylight"},
		{"high-contrast", "high-contrast"},
		{"carbon-glass", "carbon-glass"},
	} {
		got, ok := PresetByName(tc.query)
		if !ok || got.Name != tc.want {
			t.Fatalf("PresetByName(%q) = (%q, %v), want %q", tc.query, got.Name, ok, tc.want)
		}
	}
	if _, ok := PresetByName("nonexistent"); ok {
		t.Fatal("expected unknown preset to return false")
	}
	if th := NewHighContrast(); th.Pal != HighContrast() || !th.Dark {
		t.Fatal("NewHighContrast mismatch")
	}
	if th := NewCarbonGlass(); th.Pal != CarbonGlass() || !th.Dark {
		t.Fatal("NewCarbonGlass mismatch")
	}
}

func TestConcurrentThemeRace(t *testing.T) {
	a := PrecisionDarkTokens()
	b := CarbonGlassTokens()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				cur := Lerp(a, b, float32(j)/200.0)
				_ = ContrastRatio(cur.Text, cur.Surface)
				_ = MeetsAA(cur.Text, cur.Elevated)
			}
		}(i)
	}
	wg.Wait()
}

var benchSinkTokens DesignTokens
var benchSinkFloat float64
var benchSinkBool bool

func TestZeroAllocThemeOps(t *testing.T) {
	a := PrecisionDarkTokens()
	b := TechnicalDaylightTokens()

	if allocs := testing.AllocsPerRun(100, func() {
		benchSinkTokens = Lerp(a, b, 0.37)
	}); allocs != 0 {
		t.Fatalf("Lerp allocated %.1f allocs/run, want 0", allocs)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		benchSinkFloat = ContrastRatio(a.Text, a.Surface)
	}); allocs != 0 {
		t.Fatalf("ContrastRatio allocated %.1f allocs/run, want 0", allocs)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		benchSinkBool = MeetsAA(a.Text, a.Surface)
	}); allocs != 0 {
		t.Fatalf("MeetsAA allocated %.1f allocs/run, want 0", allocs)
	}
}

func BenchmarkThemeLerp(b *testing.B) {
	a := PrecisionDarkTokens()
	t2 := TechnicalDaylightTokens()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchSinkTokens = Lerp(a, t2, 0.42)
	}
}

func BenchmarkPaletteLerp(b *testing.B) {
	a := PrecisionDark()
	t2 := TechnicalDaylight()
	var sink Palette
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sink = a.Lerp(t2, 0.42)
	}
	_ = sink
}

func BenchmarkContrastRatio(b *testing.B) {
	fg := PrecisionDark().TextPrimary
	bg := PrecisionDark().BgPanel
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchSinkFloat = ContrastRatio(fg, bg)
	}
}
