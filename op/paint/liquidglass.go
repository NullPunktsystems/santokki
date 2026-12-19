// SPDX-License-Identifier: Unlicense OR MIT

package paint

import (
	"encoding/binary"
	"image"
	"math"

	"github.com/NullPunktsystems/santokki/internal/ops"
	"github.com/NullPunktsystems/santokki/liquidglass"
	"github.com/NullPunktsystems/santokki/op"
)

// LiquidGlassOp renders a physically-inspired Liquid Glass panel (live Dual-Kawase
// backdrop blur, analytical rounded-box/squircle SDF 3D bevel normals, Snell's-law
// refraction, rim chromatic dispersion, and Schlick Fresnel specular highlights)
// into the current paint stream.
//
// On GPU backends supporting native Liquid Glass passes (OpenGL 3.3+ / OpenGL ES 3.0+),
// LiquidGlassOp executes 100% on the GPU directly against ExternalBackdrop (e.g. DMABUF)
// or the live active framebuffer with zero CPU readback. When a backend lacks native
// shader/FBO support, it automatically falls back to the 0-alloc AVX2 CPU engine using
// Backdrop.
//
// Reuse a single LiquidGlassOp across frames to achieve 0 heap allocations per frame.
type LiquidGlassOp struct {
	// Origin is the panel's top-left corner in backdrop pixel coordinates.
	Origin image.Point
	// Size is the panel's dimensions in physical pixels.
	Size image.Point
	// Params configures the optical physics (IOR, bevel, dispersion, blur, tint).
	Params liquidglass.Params

	// Backdrop is the optional underlying RGBA framebuffer for CPU/reference rendering
	// and automatic software fallback on GPU backends without native FBO/shader support.
	Backdrop *image.RGBA
	// ExternalBackdrop optionally references a zero-copy GPU texture (e.g. DMABUF)
	// for native GPU Liquid Glass shader passes without framebuffer copy.
	ExternalBackdrop *ExternalImageHandle

	handle uint64
}

// NewLiquidGlassOp creates a reusable LiquidGlassOp with a stable GPU cache handle.
func NewLiquidGlassOp(origin, size image.Point, params liquidglass.Params) LiquidGlassOp {
	return LiquidGlassOp{
		Origin: origin,
		Size:   size,
		Params: params,
		handle: nextImageHandle.Add(1),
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

// Add records a native GPU Liquid Glass paint brush into o with 0 heap allocations
// on steady-state frames. Follow with PaintOp{}.Add(o) to composite the panel.
func (g *LiquidGlassOp) Add(o *op.Ops) {
	if g == nil || o == nil || g.Size.X <= 0 || g.Size.Y <= 0 {
		return
	}
	if g.handle == 0 {
		g.handle = nextImageHandle.Add(1)
	}
	sp := g.Params.Sanitize(g.Size)
	u := g.Uniforms()

	data := ops.Write2(&o.Internal, ops.TypeLiquidGlassLen, g.Backdrop, g.ExternalBackdrop)
	bo := binary.LittleEndian
	data[0] = byte(ops.TypeLiquidGlass)
	data[1] = byte(sp.BlurPasses)
	data[2] = byte(sp.Theme)
	var flags byte
	if g.ExternalBackdrop != nil {
		flags |= 1
	}
	if g.Backdrop != nil {
		flags |= 2
	}
	data[3] = flags
	bo.PutUint32(data[4:], uint32(int32(g.Origin.X)))
	bo.PutUint32(data[8:], uint32(int32(g.Origin.Y)))
	bo.PutUint32(data[12:], uint32(int32(g.Size.X)))
	bo.PutUint32(data[16:], uint32(int32(g.Size.Y)))
	putVec4(bo, data[20:], u.RectOriginAndSize)
	putVec4(bo, data[36:], u.BackdropAndShape)
	putVec4(bo, data[52:], u.Optics)
	putVec4(bo, data[68:], u.TintRGBA)
	putVec4(bo, data[84:], u.Lighting)
	bo.PutUint64(data[100:], g.handle)
}

func putVec4(bo binary.ByteOrder, dst []byte, v [4]float32) {
	bo.PutUint32(dst[0:], math.Float32bits(v[0]))
	bo.PutUint32(dst[4:], math.Float32bits(v[1]))
	bo.PutUint32(dst[8:], math.Float32bits(v[2]))
	bo.PutUint32(dst[12:], math.Float32bits(v[3]))
}
