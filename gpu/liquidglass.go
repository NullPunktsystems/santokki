// SPDX-License-Identifier: Unlicense OR MIT

package gpu

import (
	"image"
	"math"

	"github.com/NullPunktsystems/santokki/gpu/internal/driver"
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

// LiquidGlassInteriorShaderSource returns the Split-Draw interior fast-path
// fragment shader source for backend.
func LiquidGlassInteriorShaderSource(backend LiquidGlassBackend) string {
	switch backend {
	case LiquidGlassVulkan:
		return liquidglass.ShaderInteriorVulkanGLSL
	case LiquidGlassOpenGLES:
		return liquidglass.ShaderInteriorOpenGLESGLSL
	case LiquidGlassMetal:
		return liquidglass.ShaderInteriorMetalMSL
	case LiquidGlassD3D11:
		return liquidglass.ShaderInteriorD3D11HLSL
	default:
		return liquidglass.ShaderInteriorVulkanGLSL
	}
}

// LiquidGlassBlurShaderSource returns the Dual-Kawase blur fragment shader
// source for backend.
func LiquidGlassBlurShaderSource(backend LiquidGlassBackend) string {
	return liquidglass.ShaderDualKawaseVulkanGLSL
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

// LiquidGlassSplitRects decomposes a panel into an opaque flat interior rect
// and 4 optical rim strips (top, bottom, left, right) when the panel is large
// enough for Split-Draw fast-path compositing.
func LiquidGlassSplitRects(origin, size image.Point, radius, bevelWidth float32) (interior image.Rectangle, rimStrips [4]image.Rectangle, split bool) {
	margin := int(math.Ceil(float64(max(max(bevelWidth, 1.0), radius))))
	p := image.Rectangle{Min: origin, Max: origin.Add(size)}
	if p.Dx() <= 2*margin+16 || p.Dy() <= 2*margin+16 {
		return image.Rectangle{}, [4]image.Rectangle{}, false
	}
	interior = image.Rect(p.Min.X+margin, p.Min.Y+margin, p.Max.X-margin, p.Max.Y-margin)
	rimStrips = [4]image.Rectangle{
		image.Rect(p.Min.X, p.Min.Y, p.Max.X, interior.Min.Y),
		image.Rect(p.Min.X, interior.Max.Y, p.Max.X, p.Max.Y),
		image.Rect(p.Min.X, interior.Min.Y, interior.Min.X, interior.Max.Y),
		image.Rect(interior.Max.X, interior.Min.Y, p.Max.X, interior.Max.Y),
	}
	return interior, rimStrips, true
}

func makeLiquidGlassDriverDesc(viewport image.Point, spec LiquidGlassPassSpec, backdropTex driver.Texture, backdropTopLeft bool) driver.LiquidGlassPassDesc {
	return driver.LiquidGlassPassDesc{
		Viewport:          viewport,
		Scissor:           spec.Scissor,
		BlurPasses:        spec.BlurPasses,
		BlurHalfSize:      spec.BlurHalfSize,
		BackdropTex:       backdropTex,
		BackdropTopLeft:   backdropTopLeft,
		RectOriginAndSize: spec.Uniforms.RectOriginAndSize,
		BackdropAndShape:  spec.Uniforms.BackdropAndShape,
		Optics:            spec.Uniforms.Optics,
		TintRGBA:          spec.Uniforms.TintRGBA,
		Lighting:          spec.Uniforms.Lighting,
	}
}

// LiquidGlassFramePlan batches all GPU Dual-Kawase + Liquid Glass composite
// passes for a single frame using reusable slices (0 allocs steady-state).
type LiquidGlassFramePlan struct {
	Backend        LiquidGlassBackend
	ShaderSource   string
	InteriorShader string
	BlurShader     string
	BackdropSize   image.Point
	MaxBlurSize    image.Point
	MaxBlurPass    int
	Passes         []LiquidGlassPassSpec
}

// Reset clears the frame plan for the next frame while keeping backing capacity.
func (p *LiquidGlassFramePlan) Reset(backend LiquidGlassBackend, backdropSize image.Point) {
	p.Backend = backend
	p.ShaderSource = LiquidGlassShaderSource(backend)
	p.InteriorShader = LiquidGlassInteriorShaderSource(backend)
	p.BlurShader = LiquidGlassBlurShaderSource(backend)
	p.BackdropSize = backdropSize
	p.MaxBlurSize = image.Point{}
	p.MaxBlurPass = 0
	p.Passes = p.Passes[:0]
}

// Add appends a clamped Liquid Glass GPU draw pass to the frame plan.
func (p *LiquidGlassFramePlan) Add(origin, size image.Point, params liquidglass.Params) {
	spec := PrepareLiquidGlassPass(origin, size, p.BackdropSize, params)
	if spec.Scissor.Empty() {
		return
	}
	if spec.BlurPasses > p.MaxBlurPass {
		p.MaxBlurPass = spec.BlurPasses
	}
	if spec.BlurHalfSize.X > p.MaxBlurSize.X {
		p.MaxBlurSize.X = spec.BlurHalfSize.X
	}
	if spec.BlurHalfSize.Y > p.MaxBlurSize.Y {
		p.MaxBlurSize.Y = spec.BlurHalfSize.Y
	}
	p.Passes = append(p.Passes, spec)
}

// RenderLiquidGlassFallback executes the 0-alloc CPU/reference Liquid Glass engine
// when a GPU driver cannot sample the live swapchain backdrop directly.
func RenderLiquidGlassFallback(engine *liquidglass.Engine, dst, backdrop *image.RGBA, origin, size image.Point, params liquidglass.Params) *image.RGBA {
	if engine == nil {
		engine = liquidglass.NewEngine()
	}
	return engine.Render(dst, backdrop, origin, size, params)
}
