// SPDX-License-Identifier: Unlicense OR MIT

package gpu

import (
	"image"
	"image/color"
	"sync"
	"testing"

	"github.com/NullPunktsystems/santokki/gpu/internal/driver"
	"github.com/NullPunktsystems/santokki/internal/ops"
	"github.com/NullPunktsystems/santokki/liquidglass"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/paint"
)

type mockLGDevice struct {
	mockDevice
	allowLG   bool
	lgDraws   int
	lastLG    driver.LiquidGlassPassDesc
	uploads   int
}

type mockCountTex struct {
	mockTex
	uploads int
}

func (m *mockCountTex) Upload(offset, size image.Point, pixels []byte, stride int) {
	m.uploaded = true
	m.uploads++
}

func (d *mockLGDevice) NewTexture(format driver.TextureFormat, width, height int, minFilter, magFilter driver.TextureFilter, bindings driver.BufferBinding) (driver.Texture, error) {
	d.newTexCalls++
	return &mockCountTex{mockTex: mockTex{width: width, height: height}}, nil
}

func (d *mockLGDevice) LiquidGlassSupported() bool {
	return d.allowLG
}

func (d *mockLGDevice) DrawLiquidGlass(desc driver.LiquidGlassPassDesc) error {
	if !d.allowLG {
		return driver.ErrLiquidGlassUnsupported
	}
	d.lgDraws++
	d.lastLG = desc
	return nil
}

func TestPrepareLiquidGlassPassAndShaders(t *testing.T) {
	t.Parallel()

	for _, b := range []LiquidGlassBackend{
		LiquidGlassVulkan,
		LiquidGlassOpenGLES,
		LiquidGlassMetal,
		LiquidGlassD3D11,
	} {
		if src := LiquidGlassShaderSource(b); len(src) < 100 {
			t.Fatalf("backend %d returned unexpectedly short shader source (%d bytes)", b, len(src))
		}
		if src := LiquidGlassInteriorShaderSource(b); len(src) < 40 {
			t.Fatalf("backend %d returned unexpectedly short interior shader (%d bytes)", b, len(src))
		}
		if src := LiquidGlassBlurShaderSource(b); len(src) < 100 {
			t.Fatalf("backend %d returned unexpectedly short blur shader (%d bytes)", b, len(src))
		}
	}

	p := liquidglass.DefaultParams(true, false, color.NRGBA{}, 20)
	spec := PrepareLiquidGlassPass(image.Pt(100, 50), image.Pt(320, 900), image.Pt(1920, 1080), p)
	if spec.Scissor != image.Rect(100, 50, 420, 950) {
		t.Fatalf("unexpected scissor: %+v", spec.Scissor)
	}
	if spec.BlurPasses != p.BlurPasses || spec.BlurHalfSize.X <= 0 || spec.BlurHalfSize.Y <= 0 {
		t.Fatalf("expected non-empty Dual-Kawase half-res target, got %+v", spec)
	}
	if spec.Uniforms.Optics[2] != p.IOR {
		t.Fatalf("expected IOR %v in Uniforms, got %v", p.IOR, spec.Uniforms.Optics[2])
	}

	// Verify Split-Draw decomposition covers exact panel area without overlap.
	inner, strips, split := LiquidGlassSplitRects(image.Pt(100, 50), image.Pt(320, 900), 20, 28)
	if !split || inner.Empty() {
		t.Fatalf("expected Split-Draw for 320x900 panel")
	}
	totalArea := inner.Dx() * inner.Dy()
	for _, s := range strips {
		totalArea += s.Dx() * s.Dy()
	}
	if totalArea != 320*900 {
		t.Fatalf("Split-Draw area mismatch: got %d, want %d", totalArea, 320*900)
	}
	if _, _, smallSplit := LiquidGlassSplitRects(image.Pt(0, 0), image.Pt(64, 32), 12, 24); smallSplit {
		t.Fatalf("expected small pill not to use Split-Draw")
	}

	bg := image.NewRGBA(image.Rect(0, 0, 128, 128))
	eng := liquidglass.NewEngine()
	out := RenderLiquidGlassFallback(eng, nil, bg, image.Pt(16, 16), image.Pt(64, 48), p)
	if out == nil || out.Bounds().Dx() != 64 || out.Bounds().Dy() != 48 {
		t.Fatalf("unexpected fallback output: %+v", out)
	}

	var plan LiquidGlassFramePlan
	plan.Reset(LiquidGlassOpenGLES, image.Pt(1920, 1080))
	plan.Add(image.Pt(100, 50), image.Pt(320, 900), p)
	plan.Add(image.Pt(500, 100), image.Pt(400, 60), liquidglass.DefaultParams(true, true, color.NRGBA{}, 20))
	if len(plan.Passes) != 2 || plan.MaxBlurPass != p.BlurPasses || plan.MaxBlurSize.X <= 0 || plan.ShaderSource == "" || plan.InteriorShader == "" || plan.BlurShader == "" {
		t.Fatalf("unexpected GPU frame plan: %+v", plan)
	}
}

func TestLiquidGlassOpGPUNativeAndCPUFallback(t *testing.T) {
	t.Parallel()

	p := liquidglass.DefaultParams(true, false, color.NRGBA{}, 18)
	bg := image.NewRGBA(image.Rect(0, 0, 256, 256))
	lg := paint.NewLiquidGlassOp(image.Pt(20, 30), image.Pt(160, 120), p)
	lg.Backdrop = bg

	var o op.Ops
	lg.Add(&o)
	paint.PaintOp{}.Add(&o)

	var reader ops.Reader
	reader.Reset(&o.Internal)
	enc, ok := reader.Decode()
	if !ok || ops.OpType(enc.Data[0]) != ops.TypeLiquidGlass {
		t.Fatalf("expected TypeLiquidGlass op, got ok=%v", ok)
	}
	lgData := decodeLiquidGlassOp(enc.Data, enc.Refs)
	if lgData.origin != image.Pt(20, 30) || lgData.size != image.Pt(160, 120) || lgData.blurPasses != p.BlurPasses {
		t.Fatalf("decoded LiquidGlassOp mismatch: %+v", lgData)
	}

	// 1. Native GPU path: zero CPU texture uploads, calls DrawLiquidGlass directly.
	devGPU := &mockLGDevice{allowLG: true}
	rGPU := &renderer{ctx: devGPU}
	cacheGPU := newTextureCache()
	imgOps := []imageOp{{
		clip: image.Rect(20, 30, 180, 150),
		material: material{
			material: materialLiquidGlass,
			lg:       lgData,
		},
	}}
	rGPU.uploadImages(cacheGPU, imgOps)
	if devGPU.newTexCalls != 0 {
		t.Fatalf("native GPU liquid glass should not allocate CPU fallback textures, got %d", devGPU.newTexCalls)
	}
	rGPU.drawOps(false, image.Point{}, image.Pt(1920, 1080), imgOps)
	if devGPU.lgDraws != 1 || devGPU.lastLG.BackdropTex != nil || devGPU.lastLG.Scissor != image.Rect(20, 30, 180, 150) {
		t.Fatalf("unexpected native GPU DrawLiquidGlass call: draws=%d desc=%+v", devGPU.lgDraws, devGPU.lastLG)
	}
	cacheGPU.release()

	// 2. CPU AVX2 fallback path when GPU driver does not support native Liquid Glass.
	devCPU := &mockLGDevice{allowLG: false}
	rCPU := &renderer{ctx: devCPU}
	cacheCPU := newTextureCache()
	for frame := range 2 {
		opsFrame := []imageOp{{
			clip: image.Rect(20, 30, 180, 150),
			material: material{
				material: materialLiquidGlass,
				lg:       lgData,
			},
		}}
		rCPU.uploadImages(cacheCPU, opsFrame)
		if opsFrame[0].material.material != materialTexture || opsFrame[0].material.tex == nil {
			t.Fatalf("frame %d: expected CPU fallback to produce materialTexture", frame)
		}
		cacheCPU.frame()
	}
	if devCPU.newTexCalls != 1 {
		t.Fatalf("expected CPU fallback to reuse 1 texture in-place across 2 frames, got %d NewTexture calls", devCPU.newTexCalls)
	}
	cacheCPU.release()
}

func TestImageOpNoCopyInPlaceUpload(t *testing.T) {
	t.Parallel()

	img := image.NewRGBA(image.Rect(0, 0, 128, 64))
	imgOp := paint.NewImageOpNoCopy(img)

	dev := &mockLGDevice{}
	r := &renderer{ctx: dev}
	cache := newTextureCache()
	defer cache.release()

	decode := func(opImg paint.ImageOp) imageOpData {
		var o op.Ops
		opImg.Add(&o)
		var reader ops.Reader
		reader.Reset(&o.Internal)
		enc, ok := reader.Decode()
		if !ok {
			t.Fatal("failed to decode ImageOp")
		}
		return decodeImageOp(enc.Data, enc.Refs)
	}

	// Frame 1: allocates texture once and uploads once.
	tex1 := r.texHandle(cache, decode(imgOp)).(*mockCountTex)
	if dev.newTexCalls != 1 || tex1.uploads != 1 {
		t.Fatalf("frame 1: newTex=%d uploads=%d, want 1/1", dev.newTexCalls, tex1.uploads)
	}
	cache.frame()

	// Frame 2 (no Invalidate): cache hit, 0 allocations, 0 uploads.
	tex2 := r.texHandle(cache, decode(imgOp)).(*mockCountTex)
	if tex2 != tex1 || dev.newTexCalls != 1 || tex1.uploads != 1 {
		t.Fatalf("frame 2: expected cache hit without re-upload: same=%v newTex=%d uploads=%d", tex2 == tex1, dev.newTexCalls, tex1.uploads)
	}
	cache.frame()

	// Frame 3 (after Invalidate): updates SAME texture in-place via Upload (glTexSubImage2D).
	img.Pix[0] = 255
	imgOp.Invalidate()
	tex3 := r.texHandle(cache, decode(imgOp)).(*mockCountTex)
	if tex3 != tex1 || dev.newTexCalls != 1 || tex1.uploads != 2 {
		t.Fatalf("frame 3: expected in-place update on same texture: same=%v newTex=%d uploads=%d", tex3 == tex1, dev.newTexCalls, tex1.uploads)
	}
	cache.frame()

	// Frame 4 (dimensions changed): releases old texture and allocates new one.
	resized := image.NewRGBA(image.Rect(0, 0, 256, 128))
	dataResized := decode(imgOp)
	dataResized.src = resized
	dataResized.generation++
	tex4 := r.texHandle(cache, dataResized).(*mockCountTex)
	if tex4 == tex1 || !tex1.released || dev.newTexCalls != 2 || tex4.width != 256 || tex4.height != 128 {
		t.Fatalf("frame 4: expected reallocation on resize: same=%v oldReleased=%v newTex=%d size=%dx%d", tex4 == tex1, tex1.released, dev.newTexCalls, tex4.width, tex4.height)
	}
}

// TestLiquidGlassParamsDriverUniformParity verifies bit-exact shader-uniform
// parity between liquidglass.Params (all 7 Carbon C2 styles, dark & daylight,
// and pill-blend SquircleN corner ratios) and driver.LiquidGlassPassDesc
// produced by paint.LiquidGlassOp -> gpu.renderer.drawOps under -race.
func TestLiquidGlassParamsDriverUniformParity(t *testing.T) {
	t.Parallel()

	viewport := image.Pt(1920, 1080)
	origin := image.Pt(120, 80)
	size := image.Pt(240, 60) // maxR = 30
	accent := color.NRGBA{R: 0x3A, G: 0x9E, B: 0xE8, A: 0xFF}

	// Test standard card (ratio=0.50), pill-transition blend (ratio=0.85 where
	// double-sanitization would drift SquircleN!), and full stadium pill (ratio=1.00).
	radii := []float32{15.0, 25.5, 30.0}

	var wg sync.WaitGroup
	for _, style := range liquidglass.AllStyles() {
		for _, dark := range []bool{true, false} {
			for _, radius := range radii {
				wg.Add(1)
				go func(st liquidglass.StylePreset, isDark bool, rad float32) {
					defer wg.Done()

					params := liquidglass.ParamsForTintedStyle(st, accent, isDark, 0.42, rad)
					wantU := liquidglass.PackUniforms(origin, size, viewport, params)
					wantSan := params.Sanitize(size)

					lg := paint.NewLiquidGlassOp(origin, size, params)
					var o op.Ops
					lg.Add(&o)
					paint.PaintOp{}.Add(&o)

					var reader ops.Reader
					reader.Reset(&o.Internal)
					enc, ok := reader.Decode()
					if !ok || ops.OpType(enc.Data[0]) != ops.TypeLiquidGlass {
						t.Errorf("style=%s dark=%v r=%.1f: failed to decode TypeLiquidGlass", st, isDark, rad)
						return
					}
					lgData := decodeLiquidGlassOp(enc.Data, enc.Refs)

					dev := &mockLGDevice{allowLG: true}
					r := &renderer{ctx: dev}
					imgOps := []imageOp{{
						clip: image.Rectangle{Min: origin, Max: origin.Add(size)},
						material: material{
							material: materialLiquidGlass,
							lg:       lgData,
						},
					}}
					r.drawOps(false, image.Point{}, viewport, imgOps)
					if dev.lgDraws != 1 {
						t.Errorf("style=%s dark=%v r=%.1f: lgDraws = %d, want 1", st, isDark, rad, dev.lgDraws)
						return
					}

					got := dev.lastLG
					if got.BlurPasses != wantSan.BlurPasses {
						t.Errorf("style=%s dark=%v r=%.1f: BlurPasses = %d, want %d", st, isDark, rad, got.BlurPasses, wantSan.BlurPasses)
					}
					if got.RectOriginAndSize != wantU.RectOriginAndSize {
						t.Errorf("style=%s dark=%v r=%.1f: RectOriginAndSize = %v, want %v", st, isDark, rad, got.RectOriginAndSize, wantU.RectOriginAndSize)
					}
					if got.BackdropAndShape != wantU.BackdropAndShape {
						t.Errorf("style=%s dark=%v r=%.1f: BackdropAndShape (incl. SquircleN) = %v, want %v", st, isDark, rad, got.BackdropAndShape, wantU.BackdropAndShape)
					}
					if got.Optics != wantU.Optics {
						t.Errorf("style=%s dark=%v r=%.1f: Optics = %v, want %v", st, isDark, rad, got.Optics, wantU.Optics)
					}
					if got.TintRGBA != wantU.TintRGBA {
						t.Errorf("style=%s dark=%v r=%.1f: TintRGBA = %v, want %v", st, isDark, rad, got.TintRGBA, wantU.TintRGBA)
					}
					if got.Lighting != wantU.Lighting {
						t.Errorf("style=%s dark=%v r=%.1f: Lighting = %v, want %v", st, isDark, rad, got.Lighting, wantU.Lighting)
					}
				}(style, dark, radius)
			}
		}
	}
	wg.Wait()
}

// TestLiquidGlassOffsetNoDoubleOrigin verifies that a LiquidGlassOp drawn under
// op.Offset(origin) (or drawOps with non-zero opOff) when lg.Origin == origin
// never double-offsets screenOrigin into an empty scissor rect.
func TestLiquidGlassOffsetNoDoubleOrigin(t *testing.T) {
	t.Parallel()

	viewport := image.Pt(1920, 1080)
	origin := image.Pt(1400, 900)
	size := image.Pt(240, 44)
	wantScissor := image.Rect(1400, 900, 1640, 944)
	p := liquidglass.ParamsForStyle(liquidglass.StyleClear, true, 0.25, 22)

	// 1. Full collect -> drawOps path with op.Offset(origin) AND lg.Origin = origin.
	var frameOps op.Ops
	st := op.Offset(origin).Push(&frameOps)
	lg := paint.NewLiquidGlassOp(origin, size, p)
	lg.Add(&frameOps)
	paint.PaintOp{}.Add(&frameOps)
	st.Pop()

	var d drawOps
	d.reset(viewport)
	d.collect(&frameOps, viewport)
	if len(d.imageOps) != 1 {
		t.Fatalf("collect produced %d imageOps, want 1", len(d.imageOps))
	}
	dev1 := &mockLGDevice{allowLG: true}
	r1 := &renderer{ctx: dev1}
	r1.drawOps(false, image.Point{}, viewport, d.imageOps)
	if dev1.lgDraws != 1 {
		t.Fatalf("collected offset LiquidGlassOp lgDraws = %d, want 1", dev1.lgDraws)
	}
	if dev1.lastLG.Scissor != wantScissor {
		t.Fatalf("collected offset LiquidGlassOp Scissor = %v, want %v", dev1.lastLG.Scissor, wantScissor)
	}

	// 2. Direct drawOps path with non-zero opOff == origin and hasDrawOrigin == false.
	var rawOps op.Ops
	lg.Add(&rawOps)
	var reader ops.Reader
	reader.Reset(&rawOps.Internal)
	enc, ok := reader.Decode()
	if !ok || ops.OpType(enc.Data[0]) != ops.TypeLiquidGlass {
		t.Fatalf("failed to decode TypeLiquidGlass")
	}
	lgData := decodeLiquidGlassOp(enc.Data, enc.Refs)
	dev2 := &mockLGDevice{allowLG: true}
	r2 := &renderer{ctx: dev2}
	imgOps := []imageOp{{
		clip: image.Rect(0, 0, size.X, size.Y),
		material: material{
			material: materialLiquidGlass,
			lg:       lgData,
		},
	}}
	r2.drawOps(false, origin, viewport, imgOps)
	if dev2.lgDraws != 1 {
		t.Fatalf("direct opOff LiquidGlassOp lgDraws = %d, want 1", dev2.lgDraws)
	}
	if dev2.lastLG.Scissor != wantScissor {
		t.Fatalf("direct opOff LiquidGlassOp Scissor = %v, want %v", dev2.lastLG.Scissor, wantScissor)
	}
}
