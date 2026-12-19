// SPDX-License-Identifier: Unlicense OR MIT

package paint

import (
	"image"

	"github.com/NullPunktsystems/santokki/liquidglass"
	"github.com/NullPunktsystems/santokki/op"
)

// LiquidGlassOp renders a physically-inspired Liquid Glass panel (live Dual-Kawase
// backdrop blur, analytical rounded-box/squircle SDF 3D bevel normals, Snell's-law
// refraction, rim chromatic dispersion, and Schlick Fresnel specular highlights)
// into the current paint stream.
//
// Reuse a single LiquidGlassOp across frames to achieve 0 heap allocations per frame.
type LiquidGlassOp struct {
	// Origin is the panel's top-left corner in backdrop pixel coordinates.
	Origin image.Point
	// Size is the panel's dimensions in physical pixels.
	Size image.Point
	// Params configures the optical physics (IOR, bevel, dispersion, blur, tint).
	Params liquidglass.Params

	// Backdrop is the live underlying RGBA framebuffer for CPU/reference rendering
	// and automatic software fallback on GPU backends without backdrop readback.
	Backdrop *image.RGBA
	// ExternalBackdrop optionally references a zero-copy GPU texture for native
	// Vulkan/Metal/D3D11 Liquid Glass shader passes.
	ExternalBackdrop *ExternalImageHandle

	engine *liquidglass.Engine
	dst    *image.RGBA
	imgOp  ImageOp
}

// NewLiquidGlassOp creates a reusable LiquidGlassOp with an attached 0-alloc engine.
func NewLiquidGlassOp(origin, size image.Point, params liquidglass.Params) LiquidGlassOp {
	return LiquidGlassOp{
		Origin: origin,
		Size:   size,
		Params: params,
		engine: liquidglass.NewEngine(),
	}
}

// Uniforms returns the 16-byte-aligned GPU constant buffer matching all Santokki
// Liquid Glass shaders (Vulkan GLSL 450, GLSL 300 es, Metal MSL, D3D11 HLSL).
func (g *LiquidGlassOp) Uniforms() liquidglass.Uniforms {
	var bSz image.Point
	if g.ExternalBackdrop != nil && g.ExternalBackdrop.Size.X > 0 && g.ExternalBackdrop.Size.Y > 0 {
		bSz = g.ExternalBackdrop.Size
	} else if g.Backdrop != nil {
		bSz = g.Backdrop.Bounds().Size()
	} else {
		bSz = g.Size
	}
	return liquidglass.PackUniforms(g.Origin, g.Size, bSz, g.Params)
}

// Add renders the Liquid Glass region (reusing internal scratch buffers for 0
// allocations on steady-state frames) and records the resulting paint brush into o.
func (g *LiquidGlassOp) Add(o *op.Ops) {
	if g == nil || o == nil || g.Size.X <= 0 || g.Size.Y <= 0 || g.Backdrop == nil {
		return
	}
	if g.engine == nil {
		g.engine = liquidglass.NewEngine()
	}
	g.dst = g.engine.Render(g.dst, g.Backdrop, g.Origin, g.Size, g.Params)
	if g.dst == nil {
		return
	}
	if g.imgOp.src == nil || g.imgOp.src != g.dst {
		g.imgOp = NewImageOp(g.dst)
	}
	g.imgOp.Add(o)
}
