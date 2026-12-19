// SPDX-License-Identifier: Unlicense OR MIT

package gpu

import (
	"image"
	"image/color"
	"testing"

	"github.com/NullPunktsystems/santokki/liquidglass"
)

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
	}

	p := liquidglass.DefaultParams(true, false, color.NRGBA{}, 20)
	spec := PrepareLiquidGlassPass(image.Pt(100, 50), image.Pt(320, 900), image.Pt(1920, 1080), p)
	if spec.Scissor != image.Rect(100, 50, 420, 950) {
		t.Fatalf("unexpected scissor: %+v", spec.Scissor)
	}
	if spec.BlurPasses != 1 || spec.BlurHalfSize.X <= 0 || spec.BlurHalfSize.Y <= 0 {
		t.Fatalf("expected non-empty Dual-Kawase half-res target, got %+v", spec)
	}
	if spec.Uniforms.Optics[2] != 1.50 {
		t.Fatalf("expected IOR 1.50 in Uniforms, got %v", spec.Uniforms.Optics[2])
	}

	bg := image.NewRGBA(image.Rect(0, 0, 128, 128))
	eng := liquidglass.NewEngine()
	out := RenderLiquidGlassFallback(eng, nil, bg, image.Pt(16, 16), image.Pt(64, 48), p)
	if out == nil || out.Bounds().Dx() != 64 || out.Bounds().Dy() != 48 {
		t.Fatalf("unexpected fallback output: %+v", out)
	}

	var plan LiquidGlassFramePlan
	plan.Reset(LiquidGlassVulkan, image.Pt(1920, 1080))
	plan.Add(image.Pt(100, 50), image.Pt(320, 900), p)
	plan.Add(image.Pt(500, 100), image.Pt(400, 60), liquidglass.DefaultParams(true, true, color.NRGBA{}, 20))
	if len(plan.Passes) != 2 || plan.MaxBlurPass != 1 || plan.MaxBlurSize.X <= 0 || plan.ShaderSource == "" {
		t.Fatalf("unexpected GPU frame plan: %+v", plan)
	}
}
