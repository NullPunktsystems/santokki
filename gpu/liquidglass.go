// SPDX-License-Identifier: Unlicense OR MIT

package gpu

import (
	"image"

	"github.com/NullPunktsystems/santokki/liquidglass"
)

// LiquidGlassBackend identifies the GPU shading language target for Liquid Glass passes.
type LiquidGlassBackend uint8

const (
	LiquidGlassVulkan LiquidGlassBackend = iota
	LiquidGlassOpenGLES
	LiquidGlassMetal
	LiquidGlassD3D11
)

// LiquidGlassShaderSource returns the validated GPU shader source for backend.
func LiquidGlassShaderSource(backend LiquidGlassBackend) string {
	switch backend {
	case LiquidGlassVulkan:
		return liquidglass.ShaderVulkanGLSL
	case LiquidGlassOpenGLES:
		return liquidglass.ShaderOpenGLESGLSL
	case LiquidGlassMetal:
		return liquidglass.ShaderMetalMSL
	case LiquidGlassD3D11:
		return liquidglass.ShaderD3D11HLSL
	default:
		return liquidglass.ShaderVulkanGLSL
	}
}

// LiquidGlassPassSpec carries the precomputed GPU draw-call state for a native
// Liquid Glass composite pass: scissor/viewport rect, Dual-Kawase blur mip chain
// dimensions, and the 16-byte-aligned Uniforms constant buffer.
type LiquidGlassPassSpec struct {
	Scissor      image.Rectangle
	BlurPasses   int
	BlurHalfSize image.Point
	Uniforms     liquidglass.Uniforms
}

// PrepareLiquidGlassPass computes the clamped GPU scissor rect, Dual-Kawase
// half-res target dimensions, and 16-byte-aligned Uniforms for a Liquid Glass pass.
func PrepareLiquidGlassPass(origin, size, backdropSize image.Point, params liquidglass.Params) LiquidGlassPassSpec {
	sp := params.Sanitize(size)
	rect := image.Rectangle{Min: origin, Max: origin.Add(size)}.Intersect(image.Rectangle{Max: backdropSize})
	bw, bh := 0, 0
	if sp.BlurPasses > 0 && !rect.Empty() {
		pad := 28 + sp.BlurPasses*8
		padded := image.Rect(
			max(0, rect.Min.X-pad),
			max(0, rect.Min.Y-pad),
			min(backdropSize.X, rect.Max.X+pad),
			min(backdropSize.Y, rect.Max.Y+pad),
		)
		bw = max(1, (padded.Dx()+1)/2)
		bh = max(1, (padded.Dy()+1)/2)
	}
	return LiquidGlassPassSpec{
		Scissor:      rect,
		BlurPasses:   sp.BlurPasses,
		BlurHalfSize: image.Pt(bw, bh),
		Uniforms:     liquidglass.PackUniforms(origin, size, backdropSize, sp),
	}
}

// RenderLiquidGlassFallback executes the 0-alloc CPU/reference Liquid Glass engine
// when a GPU driver cannot sample the live swapchain backdrop directly.
func RenderLiquidGlassFallback(engine *liquidglass.Engine, dst, backdrop *image.RGBA, origin, size image.Point, params liquidglass.Params) *image.RGBA {
	if engine == nil {
		engine = liquidglass.NewEngine()
	}
	return engine.Render(dst, backdrop, origin, size, params)
}
