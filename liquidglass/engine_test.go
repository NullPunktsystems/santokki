// SPDX-License-Identifier: Unlicense OR MIT

package liquidglass

import (
	"image"
	"image/color"
	"math"
	"strings"
	"sync"
	"testing"
	"unsafe"
)

func makeStepBackdrop(w, h, splitX int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x >= splitX {
				img.SetRGBA(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
			} else {
				img.SetRGBA(x, y, color.RGBA{R: 0, G: 0, B: 0, A: 255})
			}
		}
	}
	return img
}

func makeGridBackdrop(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x%16 == 0 || y%16 == 0 {
				img.SetRGBA(x, y, color.RGBA{R: 240, G: 240, B: 240, A: 255})
			} else {
				img.SetRGBA(x, y, color.RGBA{R: 24, G: 28, B: 34, A: 255})
			}
		}
	}
	return img
}

func TestSnellRefractionBendsRimAndPreservesFlatCenter(t *testing.T) {
	t.Parallel()

	p := DefaultParams(true, true, color.NRGBA{R: 26, G: 28, B: 30, A: 0}, 20)
	p.Tint = color.NRGBA{R: 0, G: 0, B: 0, A: 0}
	p.BlurPasses = 0
	p.Dispersion = 0
	p.SpecularStrength = 0
	p.CausticStrength = 0
	p.FresnelF0 = 0
	p.Vibrancy = 1.0
	p.BevelWidth = 20
	p.Thickness = 24
	p.IOR = 1.48

	// Flat center: sd = -50 -> N = (0,0,1) -> exact zero refraction offset.
	nx, ny, nz, u, _, _, _ := EvalBevelOptics(-50, 1, 0, p)
	if nx != 0 || ny != 0 || nz != 1 || u != 0 {
		t.Fatalf("flat center expected N=(0,0,1) u=0, got N=(%v,%v,%v) u=%v", nx, ny, nz, u)
	}
	dx, dy := EvalSnellOffset(nx, ny, nz, p.IOR, p.Thickness)
	if dx != 0 || dy != 0 {
		t.Fatalf("flat center expected 0 Snell offset, got (%v, %v)", dx, dy)
	}

	// Curved right rim: sd = -2, grad = (+1, 0) -> ray refracts inward (dx < 0).
	nxR, nyR, nzR, uR, fresR, _, _ := EvalBevelOptics(-2, 1, 0, p)
	if nxR <= 0 || nzR >= 1 || uR <= 0.8 {
		t.Fatalf("rim expected tilted normal, got N=(%v,%v,%v) u=%v", nxR, nyR, nzR, uR)
	}
	dxR, dyR := EvalSnellOffset(nxR, nyR, nzR, p.IOR, p.Thickness)
	if dxR >= -2.0 || math.Abs(float64(dyR)) > 1e-4 {
		t.Fatalf("rim Snell refraction expected strong inward dx < -2px, dy~0, got (%v, %v)", dxR, dyR)
	}

	// Verify grazing Fresnel peaks at outer rim vs flat interior.
	_, _, _, _, fresInner, _, _ := EvalBevelOptics(-18, 1, 0, p)
	if fresR <= fresInner {
		t.Fatalf("expected grazing Fresnel at rim (%v) > inner bevel (%v)", fresR, fresInner)
	}

	// End-to-end render: vertical white/black edge placed inside the panel center
	// must remain completely unshifted at the center, while a step near the rim bends.
	eng := NewEngine()
	bg := makeStepBackdrop(240, 120, 120)
	dst := eng.Render(nil, bg, image.Pt(20, 10), image.Pt(200, 100), p)

	// Center pixel at x=98 (backdrop x=118 < 120 -> black) vs x=102 (backdrop x=122 >= 120 -> white).
	leftCenter := dst.RGBAAt(98, 50)
	rightCenter := dst.RGBAAt(102, 50)
	if leftCenter.R != 0 || rightCenter.R != 255 {
		t.Fatalf("flat center distorted step edge: left=%+v right=%+v", leftCenter, rightCenter)
	}

	// Place a white/black edge at backdrop x=214 (6 px inside the right rim at x=220).
	// Without refraction, local x=196 (backdrop 216) is white (255). With inward Snell
	// refraction (dx < -4 px), local x=196 samples backdrop < 214 (black)!
	bgRim := makeStepBackdrop(240, 120, 214)
	dstRim := eng.Render(nil, bgRim, image.Pt(20, 10), image.Pt(200, 100), p)
	rimPx := dstRim.RGBAAt(196, 50)
	if rimPx.R > 80 {
		t.Fatalf("expected Snell rim refraction to pull dark pixels across x=214 into x=196, got R=%d", rimPx.R)
	}
}

func TestChromaticDispersionRimOnlyZeroCenterFringing(t *testing.T) {
	t.Parallel()

	p := DefaultParams(true, true, color.NRGBA{R: 0, G: 0, B: 0, A: 1}, 16)
	p.Tint = color.NRGBA{R: 0, G: 0, B: 0, A: 0}
	p.BlurPasses = 0
	p.IOR = 1.50
	p.Dispersion = 0.10
	p.BevelWidth = 20
	p.Thickness = 30
	p.SpecularStrength = 0
	p.CausticStrength = 0
	p.FresnelF0 = 0
	p.Vibrancy = 1.0

	eng := NewEngine()
	// Place high-contrast step edge right where the rim refracts across it.
	bg := makeStepBackdrop(240, 120, 206)
	dst := eng.Render(nil, bg, image.Pt(20, 10), image.Pt(200, 100), p)

	// Center must have ZERO chromatic fringing (R == G == B for every center pixel).
	for x := 40; x < 160; x++ {
		c := dst.RGBAAt(x, 50)
		if c.R != c.G || c.G != c.B {
			t.Fatalf("unexpected chromatic fringing in flat center x=%d: %+v", x, c)
		}
	}

	// Along the right bevel rim (x in 181..199), dispersion must separate R and B channels.
	maxRBDelta := 0
	for x := 181; x < 199; x++ {
		c := dst.RGBAAt(x, 50)
		d := int(c.R) - int(c.B)
		if d < 0 {
			d = -d
		}
		if d > maxRBDelta {
			maxRBDelta = d
		}
	}
	if maxRBDelta < 10 {
		t.Fatalf("expected visible R/B chromatic dispersion at curved bevel rim, max |R-B|=%d", maxRBDelta)
	}
}

func TestDualKawaseBlurReducesHighFrequencyEnergy(t *testing.T) {
	t.Parallel()

	bg := makeGridBackdrop(320, 180)
	var b1Blur, b3Blur DualKawaseBlur
	b1, _ := b1Blur.BlurRegion(bg, image.Rect(40, 20, 280, 160), 1)
	b3, _ := b3Blur.BlurRegion(bg, image.Rect(40, 20, 280, 160), 3)

	gradEnergy := func(img *image.RGBA) float64 {
		w, h := img.Bounds().Dx(), img.Bounds().Dy()
		var sum float64
		for y := 1; y < h-1; y++ {
			for x := 1; x < w-1; x++ {
				c0 := float64(img.RGBAAt(x, y).R)
				c1 := float64(img.RGBAAt(x+1, y).R)
				sum += math.Abs(c1 - c0)
			}
		}
		return sum / float64((w-2)*(h-2))
	}

	e0 := gradEnergy(bg)
	e1 := gradEnergy(b1)
	e3 := gradEnergy(b3)
	if !(e1 < e0 && e3 < e1) {
		t.Fatalf("expected monotonic Dual-Kawase smoothing e3 < e1 < e0, got e0=%.2f e1=%.2f e3=%.2f", e0, e1, e3)
	}
}

func TestLiquidGlassNaNInfZeroSizeAndConcurrencySafety(t *testing.T) {
	t.Parallel()

	eng := NewEngine()
	bg := makeGridBackdrop(160, 120)
	nan := float32(math.NaN())
	inf := float32(math.Inf(1))

	bad := Params{
		CornerRadius:     nan,
		SquircleN:        inf,
		BevelWidth:       -10,
		Thickness:        nan,
		IOR:              inf,
		Dispersion:       nan,
		BlurPasses:       99,
		FresnelF0:        nan,
		SpecularStrength: inf,
		CausticStrength:  -5,
		Vibrancy:         nan,
	}
	// Zero/negative sizes must not panic.
	_ = eng.Render(nil, bg, image.Pt(0, 0), image.Pt(0, 0), bad)
	_ = eng.Render(nil, bg, image.Pt(-10, -10), image.Pt(-5, 10), bad)
	_ = eng.Render(nil, nil, image.Pt(0, 0), image.Pt(32, 32), bad)

	out := eng.Render(nil, bg, image.Pt(10, 10), image.Pt(64, 48), bad)
	if out == nil || out.Bounds().Dx() != 64 || out.Bounds().Dy() != 48 {
		t.Fatalf("unexpected output bounds: %+v", out)
	}

	// Concurrent -race stress test on shared Engine.
	var wg sync.WaitGroup
	for g := 0; g < 6; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			p := DefaultParams(id%2 == 0, id%3 == 0, color.NRGBA{}, 14)
			var dst *image.RGBA
			for i := 0; i < 10; i++ {
				dst = eng.Render(dst, bg, image.Pt(10+id*2, 10+i), image.Pt(64, 48), p)
			}
		}(g)
	}
	wg.Wait()
}

func TestUniformsAlignmentAndEmbeddedShaders(t *testing.T) {
	t.Parallel()

	if sz := unsafe.Sizeof(Uniforms{}); sz != 80 || sz%16 != 0 {
		t.Fatalf("Uniforms size = %d, want 80 bytes (5x vec4, 16-byte aligned)", sz)
	}

	checks := []struct {
		name string
		src  string
		must string
	}{
		{"VulkanGLSL", ShaderVulkanGLSL, "#version 450"},
		{"OpenGLESGLSL", ShaderOpenGLESGLSL, "#version 300 es"},
		{"MetalMSL", ShaderMetalMSL, "liquidGlassFragment"},
		{"D3D11HLSL", ShaderD3D11HLSL, "SV_TARGET"},
		{"DualKawaseVK", ShaderDualKawaseVulkanGLSL, "#version 450"},
		{"InteriorVK", ShaderInteriorVulkanGLSL, "#version 450"},
		{"InteriorGLES", ShaderInteriorOpenGLESGLSL, "#version 300 es"},
		{"InteriorMetal", ShaderInteriorMetalMSL, "liquidGlassInteriorFragment"},
		{"InteriorHLSL", ShaderInteriorD3D11HLSL, "PSMainInterior"},
	}
	for _, tc := range checks {
		if !strings.Contains(tc.src, tc.must) {
			t.Errorf("shader %s missing expected token %q", tc.name, tc.must)
		}
	}
}

func TestAVX2ScalarParity(t *testing.T) {
	if !useAVX2 {
		t.Skip("AVX2 not available on this host")
	}
	orig := useAVX2
	defer func() { useAVX2 = orig }()

	// Build a high-contrast gradient + checkerboard backdrop with odd dimensions
	// so both AVX2 vector bodies and scalar remainder tails are exercised.
	const bgW, bgH = 333, 219
	bg := image.NewRGBA(image.Rect(0, 0, bgW, bgH))
	for y := 0; y < bgH; y++ {
		for x := 0; x < bgW; x++ {
			r := uint8((x*7 + y*3) & 0xFF)
			g := uint8((x*11 + y*5) & 0xFF)
			b := uint8((x*13 + y*17) & 0xFF)
			if (x/7+y/7)%2 == 0 {
				r = 255 - r
			}
			bg.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}

	// 1. Dual-Kawase downsample + blur + tintHalf bit-exact parity.
	var bVec, bRef DualKawaseBlur
	rect := image.Rect(17, 13, 309, 205)
	useAVX2 = true
	blurVec, orgVec := bVec.BlurRegion(bg, rect, 2)
	tintVec := bVec.prepareTintedHalf(blurVec, 317, 234, 14*22, 16*22, 22*22)

	useAVX2 = false
	blurRef, orgRef := bRef.BlurRegion(bg, rect, 2)
	tintRef := bRef.prepareTintedHalf(blurRef, 317, 234, 14*22, 16*22, 22*22)

	if orgVec != orgRef {
		t.Fatalf("BlurRegion origin mismatch: avx2=%v scalar=%v", orgVec, orgRef)
	}
	for i := range blurVec.Pix {
		if blurVec.Pix[i] != blurRef.Pix[i] {
			t.Fatalf("BlurRegion byte %d mismatch: avx2=%d scalar=%d", i, blurVec.Pix[i], blurRef.Pix[i])
		}
	}
	for i := range tintVec.Pix {
		if tintVec.Pix[i] != tintRef.Pix[i] {
			t.Fatalf("prepareTintedHalf byte %d mismatch: avx2=%d scalar=%d", i, tintVec.Pix[i], tintRef.Pix[i])
		}
	}

	// 2. Full Engine.Render parity (both clear BlurPasses=0 and frosted BlurPasses=1, odd origin & size).
	for _, clearMode := range []bool{false, true} {
		p := DefaultParams(true, clearMode, color.NRGBA{}, 24)
		engVec := NewEngine()
		engRef := NewEngine()

		useAVX2 = true
		outVec := engVec.Render(nil, bg, image.Pt(23, 19), image.Pt(277, 173), p)
		useAVX2 = false
		outRef := engRef.Render(nil, bg, image.Pt(23, 19), image.Pt(277, 173), p)

		for i := range outVec.Pix {
			if outVec.Pix[i] != outRef.Pix[i] {
				t.Fatalf("Engine.Render(clear=%v) byte %d mismatch: avx2=%d scalar=%d", clearMode, i, outVec.Pix[i], outRef.Pix[i])
			}
		}
	}
}
