// SPDX-License-Identifier: Unlicense OR MIT

package driver

import (
	"errors"
	"image"
)

// ErrLiquidGlassUnsupported is returned when the active GPU driver cannot
// execute native GPU Liquid Glass shader passes (e.g., headless or GLES 2.0).
var ErrLiquidGlassUnsupported = errors.New("driver: native GPU liquid glass unsupported")

// LiquidGlassPassDesc carries the precomputed GPU draw-call state for a native
// Liquid Glass composite pass (Dual-Kawase blur FBO + Split-Draw interior +
// optical SDF bevel/Snell/dispersion/Fresnel rim shader).
type LiquidGlassPassDesc struct {
	// Viewport is the active render target dimensions in physical pixels.
	Viewport image.Point
	// Scissor is the clamped panel rectangle in top-left physical pixel coordinates.
	Scissor image.Rectangle
	// BlurPasses is the number of Dual-Kawase downsample/upsample iterations (0..3).
	BlurPasses int
	// BlurHalfSize is the half-res Dual-Kawase FBO target size.
	BlurHalfSize image.Point
	// BackdropTex is an optional zero-copy GPU backdrop texture (e.g. DMABUF).
	// When nil, the backend samples the live active framebuffer directly on GPU.
	BackdropTex Texture
	// BackdropTopLeft indicates BackdropTex uses top-left UV origin (true for
	// DMABUF/Vulkan/uploaded RGBA; false for OpenGL FBO bottom-left origin).
	BackdropTopLeft bool
	// PanelOrigin overrides the screen-space top-left draw position in Viewport
	// when HasPanelOrigin is true (allowing RectOriginAndSize.xy to address a
	// sub-viewport BackdropTex independently of window coordinates).
	PanelOrigin    [2]float32
	HasPanelOrigin bool

	// 16-byte-aligned shader uniforms matching liquidglass.Uniforms.
	RectOriginAndSize [4]float32
	BackdropAndShape  [4]float32
	Optics            [4]float32
	TintRGBA          [4]float32
	Lighting          [4]float32
}

// LiquidGlassRenderer is an optional interface implemented by GPU drivers
// capable of executing native GPU Liquid Glass passes with zero CPU readback.
type LiquidGlassRenderer interface {
	LiquidGlassSupported() bool
	DrawLiquidGlass(desc LiquidGlassPassDesc) error
}
