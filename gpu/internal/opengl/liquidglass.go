// SPDX-License-Identifier: Unlicense OR MIT

package opengl

import (
	"fmt"
	"image"
	"math"
	"strings"

	"github.com/NullPunktsystems/santokki/gpu/internal/driver"
	"github.com/NullPunktsystems/santokki/internal/gl"
	"github.com/NullPunktsystems/santokki/liquidglass"
)

// Compile-time check that *Backend implements driver.LiquidGlassRenderer.
var _ driver.LiquidGlassRenderer = (*Backend)(nil)

const liquidGlassVertGLES = `#version 300 es
precision highp float;

uniform vec4 uDrawRect;    // (drawX, drawY, drawW, drawH) top-left viewport px
uniform vec2 uPanelOrigin; // (panelX, panelY) top-left viewport px
uniform vec2 uViewport;    // (viewportW, viewportH)

out vec2 vLocalPx;

void main() {
    vec2 corner = vec2(float(gl_VertexID & 1), float((gl_VertexID >> 1) & 1));
    vec2 posPx = uDrawRect.xy + corner * uDrawRect.zw;
    vLocalPx = posPx - uPanelOrigin;
    vec2 ndc = vec2(
        (posPx.x / max(uViewport.x, 1.0)) * 2.0 - 1.0,
        1.0 - (posPx.y / max(uViewport.y, 1.0)) * 2.0
    );
    gl_Position = vec4(ndc, 0.0, 1.0);
}
`

const liquidGlassInteriorVertGLES = `#version 300 es
precision highp float;

uniform vec4 uDrawRect; // (drawX, drawY, drawW, drawH) top-left viewport px
uniform vec4 uUVRect;   // (u0, v0, uW, vH) in [0..1]
uniform vec2 uViewport; // (viewportW, viewportH)

out vec2 vUV;

void main() {
    vec2 corner = vec2(float(gl_VertexID & 1), float((gl_VertexID >> 1) & 1));
    vec2 posPx = uDrawRect.xy + corner * uDrawRect.zw;
    vUV = uUVRect.xy + corner * uUVRect.zw;
    vec2 ndc = vec2(
        (posPx.x / max(uViewport.x, 1.0)) * 2.0 - 1.0,
        1.0 - (posPx.y / max(uViewport.y, 1.0)) * 2.0
    );
    gl_Position = vec4(ndc, 0.0, 1.0);
}
`

const dualKawaseFragGLES = `#version 300 es
precision highp float;

// Santokki Dual-Kawase Live Backdrop Blur & Pre-Tint Fragment Shader (OpenGL ES 3.0 / WebGL 2)
// Modes (uTexelAndOffset.w):
//   0 = 5-tap Dual-Kawase downsample (exact 2*center + 4*diagonal / 6)
//   1 = 8-tap Dual-Kawase upsample (exact 1/12 tent)
//   2 = 1-tap copy / Y-flip blit
//   3 = 1-tap vibrancy + optical absorption pre-tint for Split-Draw interior fast-path

in vec2 vUV;
out vec4 outColor;

uniform sampler2D uSrc;
uniform vec4 uTexelAndOffset; // (invW, invH, offsetPx, mode)
uniform vec4 uTintRGBA;       // (r, g, b, a)
uniform float uVibrancy;      // chroma vibrancy factor (1.0 = neutral)
uniform float uSrcLinear;     // 1.0 when uSrc returns linear RGB that must be stored in perceptual sRGB

vec3 linearToSRGB(vec3 lin) {
    vec3 c = clamp(lin, 0.0, 1.0);
    vec3 lo = c * 12.92;
    vec3 hi = 1.055 * pow(c, vec3(1.0 / 2.4)) - 0.055;
    return mix(hi, lo, vec3(lessThanEqual(c, vec3(0.0031308))));
}

void main() {
    float mode = uTexelAndOffset.w;
    if (mode >= 2.5) {
        vec3 bg = textureLod(uSrc, clamp(vUV, 0.0, 1.0), 0.0).rgb;
        if (uSrcLinear > 0.5) {
            bg = linearToSRGB(bg);
        }
        float luma = dot(bg, vec3(0.2126, 0.7152, 0.0722));
        bg = clamp(bg * uVibrancy + luma * (1.0 - uVibrancy), 0.0, 1.0);
        outColor = vec4(mix(bg, uTintRGBA.rgb, uTintRGBA.a), 1.0);
        return;
    }
    if (mode >= 1.5) {
        vec3 rgb = textureLod(uSrc, clamp(vUV, 0.0, 1.0), 0.0).rgb;
        if (uSrcLinear > 0.5) {
            rgb = linearToSRGB(rgb);
        }
        outColor = vec4(rgb, 1.0);
        return;
    }
    vec2 halfPixel = uTexelAndOffset.xy * uTexelAndOffset.z;
    if (mode < 0.5) {
        vec4 sum = textureLod(uSrc, clamp(vUV, 0.0, 1.0), 0.0) * 2.0;
        sum += textureLod(uSrc, clamp(vUV - halfPixel, 0.0, 1.0), 0.0);
        sum += textureLod(uSrc, clamp(vUV + halfPixel, 0.0, 1.0), 0.0);
        sum += textureLod(uSrc, clamp(vUV + vec2(halfPixel.x, -halfPixel.y), 0.0, 1.0), 0.0);
        sum += textureLod(uSrc, clamp(vUV - vec2(halfPixel.x, -halfPixel.y), 0.0, 1.0), 0.0);
        vec3 rgb = (sum / 6.0).rgb;
        if (uSrcLinear > 0.5) {
            rgb = linearToSRGB(rgb);
        }
        outColor = vec4(rgb, 1.0);
    } else {
        vec4 sum = textureLod(uSrc, clamp(vUV + vec2(-halfPixel.x * 2.0, 0.0), 0.0, 1.0), 0.0);
        sum += textureLod(uSrc, clamp(vUV + vec2(-halfPixel.x, halfPixel.y), 0.0, 1.0), 0.0) * 2.0;
        sum += textureLod(uSrc, clamp(vUV + vec2(0.0, halfPixel.y * 2.0), 0.0, 1.0), 0.0);
        sum += textureLod(uSrc, clamp(vUV + vec2(halfPixel.x, halfPixel.y), 0.0, 1.0), 0.0) * 2.0;
        sum += textureLod(uSrc, clamp(vUV + vec2(halfPixel.x * 2.0, 0.0), 0.0, 1.0), 0.0);
        sum += textureLod(uSrc, clamp(vUV + vec2(halfPixel.x, -halfPixel.y), 0.0, 1.0), 0.0) * 2.0;
        sum += textureLod(uSrc, clamp(vUV + vec2(0.0, -halfPixel.y * 2.0), 0.0, 1.0), 0.0);
        sum += textureLod(uSrc, clamp(vUV + vec2(-halfPixel.x, -halfPixel.y), 0.0, 1.0), 0.0) * 2.0;
        outColor = vec4((sum / 12.0).rgb, 1.0);
    }
}
`

const kawaseVertGLES = `#version 300 es
precision highp float;

uniform vec4 uSrcUVRect; // (u0, v0, uW, vH)
uniform float uFlipY;    // 1.0 = flip GL bottom-left FBO to top-left UV, 0.0 = keep

out vec2 vUV;

void main() {
    vec2 corner = vec2(float(gl_VertexID & 1), float((gl_VertexID >> 1) & 1));
    vec2 uv = vec2(corner.x, mix(corner.y, 1.0 - corner.y, uFlipY));
    vUV = uSrcUVRect.xy + uv * uSrcUVRect.zw;
    gl_Position = vec4(corner * 2.0 - 1.0, 0.0, 1.0);
}
`

type lgRenderTarget struct {
	tex    gl.Texture
	fbo    gl.Framebuffer
	width  int
	height int
}

func (rt *lgRenderTarget) ensure(b *Backend, w, h int, withFBO bool) bool {
	if w <= 0 || h <= 0 {
		return false
	}
	f := b.funcs
	if rt.tex.Equal(gl.Texture{}) {
		rt.tex = f.CreateTexture()
		b.glstate.bindTexture(f, 0, rt.tex)
		f.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR)
		f.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR)
		f.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
		f.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
	}
	if rt.width != w || rt.height != h {
		b.glstate.bindTexture(f, 0, rt.tex)
		f.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA8, w, h, gl.RGBA, gl.UNSIGNED_BYTE)
		rt.width = w
		rt.height = h
	}
	if withFBO && !rt.fbo.Valid() {
		rt.fbo = f.CreateFramebuffer()
		b.glstate.bindFramebuffer(f, gl.FRAMEBUFFER, rt.fbo)
		f.FramebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, rt.tex, 0)
		if st := f.CheckFramebufferStatus(gl.FRAMEBUFFER); st != gl.FRAMEBUFFER_COMPLETE {
			b.glstate.deleteFramebuffer(f, rt.fbo)
			rt.fbo = gl.Framebuffer{}
			return false
		}
	}
	return true
}

func (rt *lgRenderTarget) release(b *Backend) {
	if rt.fbo.Valid() {
		b.glstate.deleteFramebuffer(b.funcs, rt.fbo)
		rt.fbo = gl.Framebuffer{}
	}
	if !rt.tex.Equal(gl.Texture{}) {
		b.glstate.deleteTexture(b.funcs, rt.tex)
		rt.tex = gl.Texture{}
	}
	rt.width = 0
	rt.height = 0
}

type liquidGlassState struct {
	initialized bool
	supported   bool

	rimProg  gl.Program
	rimLocs  struct {
		backdrop          gl.Uniform
		drawRect          gl.Uniform
		panelOrigin       gl.Uniform
		rectOriginAndSize gl.Uniform
		backdropAndShape  gl.Uniform
		optics            gl.Uniform
		tintRGBA          gl.Uniform
		lighting          gl.Uniform
		viewport          gl.Uniform
		outputLinear      gl.Uniform
	}

	interiorProg gl.Program
	interiorLocs struct {
		preTintedBlur gl.Uniform
		drawRect      gl.Uniform
		uvRect        gl.Uniform
		viewport      gl.Uniform
		outputLinear  gl.Uniform
	}

	kawaseProg gl.Program
	kawaseLocs struct {
		src            gl.Uniform
		texelAndOffset gl.Uniform
		tintRGBA       gl.Uniform
		vibrancy       gl.Uniform
		srcUVRect      gl.Uniform
		flipY          gl.Uniform
		srcLinear      gl.Uniform
	}

	capture    lgRenderTarget
	blurA      lgRenderTarget
	blurB      lgRenderTarget
	preTint    lgRenderTarget
}

func (s *liquidGlassState) release(b *Backend) {
	if b == nil || b.funcs == nil {
		return
	}
	if s.rimProg.Valid() {
		b.glstate.deleteProgram(b.funcs, s.rimProg)
		s.rimProg = gl.Program{}
	}
	if s.interiorProg.Valid() {
		b.glstate.deleteProgram(b.funcs, s.interiorProg)
		s.interiorProg = gl.Program{}
	}
	if s.kawaseProg.Valid() {
		b.glstate.deleteProgram(b.funcs, s.kawaseProg)
		s.kawaseProg = gl.Program{}
	}
	s.capture.release(b)
	s.blurA.release(b)
	s.blurB.release(b)
	s.preTint.release(b)
	s.initialized = false
	s.supported = false
}

// adaptGLES300Shader rewrites GLSL 300 es headers to Desktop GLSL 330 core
// when running on a non-ES desktop OpenGL context.
func adaptGLES300Shader(src string, gles bool) string {
	if gles {
		return src
	}
	out := strings.Replace(src, "#version 300 es", "#version 330 core", 1)
	out = strings.Replace(out, "precision highp float;", "", 1)
	out = strings.Replace(out, "precision mediump float;", "", 1)
	return out
}

// supportsGLES300Shaders reports whether the GL version supports GLSL 300 es
// (OpenGL ES 3.0+) or Desktop GLSL 330 core (OpenGL 3.3+).
func supportsGLES300Shaders(ver [2]int, gles bool) bool {
	if gles {
		return ver[0] >= 3
	}
	return ver[0] > 3 || (ver[0] == 3 && ver[1] >= 3)
}

func (b *Backend) initLiquidGlass() bool {
	if b.lg.initialized {
		return b.lg.supported
	}
	b.lg.initialized = true
	if b.funcs == nil || !supportsGLES300Shaders(b.glver, b.gles) {
		b.lg.supported = false
		return false
	}

	rimProg, err := gl.CreateProgram(
		b.funcs,
		adaptGLES300Shader(liquidGlassVertGLES, b.gles),
		adaptGLES300Shader(liquidglass.ShaderOpenGLESGLSL, b.gles),
		nil,
	)
	if err != nil {
		b.lg.supported = false
		return false
	}
	interiorProg, err := gl.CreateProgram(
		b.funcs,
		adaptGLES300Shader(liquidGlassInteriorVertGLES, b.gles),
		adaptGLES300Shader(liquidglass.ShaderInteriorOpenGLESGLSL, b.gles),
		nil,
	)
	if err != nil {
		b.funcs.DeleteProgram(rimProg)
		b.lg.supported = false
		return false
	}
	kawaseProg, err := gl.CreateProgram(
		b.funcs,
		adaptGLES300Shader(kawaseVertGLES, b.gles),
		adaptGLES300Shader(dualKawaseFragGLES, b.gles),
		nil,
	)
	if err != nil {
		b.funcs.DeleteProgram(rimProg)
		b.funcs.DeleteProgram(interiorProg)
		b.lg.supported = false
		return false
	}

	f := b.funcs
	b.lg.rimProg = rimProg
	b.lg.rimLocs.backdrop = f.GetUniformLocation(rimProg, "uBackdrop")
	b.lg.rimLocs.drawRect = f.GetUniformLocation(rimProg, "uDrawRect")
	b.lg.rimLocs.panelOrigin = f.GetUniformLocation(rimProg, "uPanelOrigin")
	b.lg.rimLocs.rectOriginAndSize = f.GetUniformLocation(rimProg, "uRectOriginAndSize")
	b.lg.rimLocs.backdropAndShape = f.GetUniformLocation(rimProg, "uBackdropAndShape")
	b.lg.rimLocs.optics = f.GetUniformLocation(rimProg, "uOptics")
	b.lg.rimLocs.tintRGBA = f.GetUniformLocation(rimProg, "uTintRGBA")
	b.lg.rimLocs.lighting = f.GetUniformLocation(rimProg, "uLighting")
	b.lg.rimLocs.viewport = f.GetUniformLocation(rimProg, "uViewport")
	b.lg.rimLocs.outputLinear = f.GetUniformLocation(rimProg, "uOutputLinear")

	b.lg.interiorProg = interiorProg
	b.lg.interiorLocs.preTintedBlur = f.GetUniformLocation(interiorProg, "uPreTintedBlur")
	b.lg.interiorLocs.drawRect = f.GetUniformLocation(interiorProg, "uDrawRect")
	b.lg.interiorLocs.uvRect = f.GetUniformLocation(interiorProg, "uUVRect")
	b.lg.interiorLocs.viewport = f.GetUniformLocation(interiorProg, "uViewport")
	b.lg.interiorLocs.outputLinear = f.GetUniformLocation(interiorProg, "uOutputLinear")

	b.lg.kawaseProg = kawaseProg
	b.lg.kawaseLocs.src = f.GetUniformLocation(kawaseProg, "uSrc")
	b.lg.kawaseLocs.texelAndOffset = f.GetUniformLocation(kawaseProg, "uTexelAndOffset")
	b.lg.kawaseLocs.tintRGBA = f.GetUniformLocation(kawaseProg, "uTintRGBA")
	b.lg.kawaseLocs.vibrancy = f.GetUniformLocation(kawaseProg, "uVibrancy")
	b.lg.kawaseLocs.srcUVRect = f.GetUniformLocation(kawaseProg, "uSrcUVRect")
	b.lg.kawaseLocs.flipY = f.GetUniformLocation(kawaseProg, "uFlipY")
	b.lg.kawaseLocs.srcLinear = f.GetUniformLocation(kawaseProg, "uSrcLinear")

	if !b.lg.allUniformsValid() {
		b.funcs.DeleteProgram(rimProg)
		b.funcs.DeleteProgram(interiorProg)
		b.funcs.DeleteProgram(kawaseProg)
		b.lg.rimProg = gl.Program{}
		b.lg.interiorProg = gl.Program{}
		b.lg.kawaseProg = gl.Program{}
		b.lg.supported = false
		return false
	}

	b.lg.supported = true
	return true
}

// allUniformsValid reports whether every Carbon C2 dome, Split-Draw interior,
// and Dual-Kawase shader uniform resolved to a valid OpenGL uniform location.
func (s *liquidGlassState) allUniformsValid() bool {
	locs := [...]gl.Uniform{
		s.rimLocs.backdrop,
		s.rimLocs.drawRect,
		s.rimLocs.panelOrigin,
		s.rimLocs.rectOriginAndSize,
		s.rimLocs.backdropAndShape,
		s.rimLocs.optics,
		s.rimLocs.tintRGBA,
		s.rimLocs.lighting,
		s.rimLocs.viewport,
		s.rimLocs.outputLinear,
		s.interiorLocs.preTintedBlur,
		s.interiorLocs.drawRect,
		s.interiorLocs.uvRect,
		s.interiorLocs.viewport,
		s.interiorLocs.outputLinear,
		s.kawaseLocs.src,
		s.kawaseLocs.texelAndOffset,
		s.kawaseLocs.tintRGBA,
		s.kawaseLocs.vibrancy,
		s.kawaseLocs.srcUVRect,
		s.kawaseLocs.flipY,
		s.kawaseLocs.srcLinear,
	}
	for _, loc := range locs {
		if !loc.Valid() {
			return false
		}
	}
	return true
}

// LiquidGlassSupported reports whether the active OpenGL/GLES context supports
// native 100% GPU Liquid Glass shader execution (Dual-Kawase FBO + Split-Draw).
func (b *Backend) LiquidGlassSupported() bool {
	if b == nil || b.funcs == nil {
		return false
	}
	return b.initLiquidGlass()
}

// DrawLiquidGlass executes a native 100% GPU Liquid Glass pass directly against
// desc.BackdropTex (e.g. zero-copy DMABUF) or the live active framebuffer.
func (b *Backend) DrawLiquidGlass(desc driver.LiquidGlassPassDesc) error {
	if !b.LiquidGlassSupported() {
		return driver.ErrLiquidGlassUnsupported
	}
	if desc.Viewport.X <= 0 || desc.Viewport.Y <= 0 {
		return nil
	}
	panelRect := desc.Scissor.Intersect(image.Rectangle{Max: desc.Viewport})
	if panelRect.Empty() {
		return nil
	}

	f := b.funcs
	origDrawFBO := b.glstate.drawFBO
	origViewport := b.glstate.viewport
	origBlendEnable := b.glstate.blend.enable
	origSrcRGB := b.glstate.blend.srcRGB
	origDstRGB := b.glstate.blend.dstRGB
	origSrcA := b.glstate.blend.srcA
	origDstA := b.glstate.blend.dstA
	origProg := b.glstate.prog
	origTex0 := b.glstate.texUnits.binds[0]

	defer func() {
		b.glstate.bindFramebuffer(f, gl.FRAMEBUFFER, origDrawFBO)
		b.glstate.setViewport(f, origViewport[0], origViewport[1], origViewport[2], origViewport[3])
		b.glstate.set(f, gl.BLEND, origBlendEnable)
		b.glstate.setBlendFuncSeparate(f, origSrcRGB, origDstRGB, origSrcA, origDstA)
		b.glstate.useProgram(f, origProg)
		b.glstate.bindTexture(f, 0, origTex0)
	}()

	// Step 1: Acquire cropped backdrop sub-region on GPU (zero CPU readback).
	panelX := desc.RectOriginAndSize[0]
	panelY := desc.RectOriginAndSize[1]
	if desc.HasPanelOrigin {
		panelX = desc.PanelOrigin[0]
		panelY = desc.PanelOrigin[1]
	}
	sampleX := desc.RectOriginAndSize[0]
	sampleY := desc.RectOriginAndSize[1]
	panelW := desc.RectOriginAndSize[2]
	panelH := desc.RectOriginAndSize[3]

	outputLinear := float32(0.0)
	if b.activeFBOSRGB {
		outputLinear = 1.0
	}

	var srcTex gl.Texture
	var capRect image.Rectangle
	srcTopLeft := desc.BackdropTopLeft
	srcUVRect := [4]float32{0, 0, 1, 1}
	srcLinear := float32(0.0)
	needSubCrop := false
	pad := 28 + desc.BlurPasses*8

	if desc.BackdropTex != nil {
		t, ok := desc.BackdropTex.(*texture)
		if !ok || t.obj.Equal(gl.Texture{}) || t.width <= 0 || t.height <= 0 {
			return fmt.Errorf("opengl: invalid liquid glass backdrop texture")
		}
		srcTex = t.obj
		sRect := image.Rect(
			int(math.Floor(float64(sampleX))),
			int(math.Floor(float64(sampleY))),
			int(math.Ceil(float64(sampleX+panelW))),
			int(math.Ceil(float64(sampleY+panelH))),
		)
		capRect = image.Rect(
			max(0, sRect.Min.X-pad),
			max(0, sRect.Min.Y-pad),
			min(t.width, sRect.Max.X+pad),
			min(t.height, sRect.Max.Y+pad),
		)
		if capRect.Empty() {
			capRect = image.Rect(0, 0, min(t.width, 1), min(t.height, 1))
		}
		invTW := 1.0 / float32(t.width)
		invTH := 1.0 / float32(t.height)
		if srcTopLeft {
			srcUVRect = [4]float32{
				float32(capRect.Min.X) * invTW,
				float32(capRect.Min.Y) * invTH,
				float32(capRect.Dx()) * invTW,
				float32(capRect.Dy()) * invTH,
			}
		} else {
			srcUVRect = [4]float32{
				float32(capRect.Min.X) * invTW,
				float32(t.height-capRect.Max.Y) * invTH,
				float32(capRect.Dx()) * invTW,
				float32(capRect.Dy()) * invTH,
			}
		}
		needSubCrop = capRect != image.Rect(0, 0, t.width, t.height)
		isHWSRGB := t.triple.internalFormat == gl.SRGB8_ALPHA8 || t.triple.internalFormat == gl.SRGB_ALPHA_EXT
		if isHWSRGB || (b.activeFBOSRGB && !t.softwareSRGBDecode) {
			srcLinear = 1.0
		}
	} else {
		capRect = image.Rect(
			max(0, panelRect.Min.X-pad),
			max(0, panelRect.Min.Y-pad),
			min(desc.Viewport.X, panelRect.Max.X+pad),
			min(desc.Viewport.Y, panelRect.Max.Y+pad),
		)
		capW, capH := capRect.Dx(), capRect.Dy()
		if !b.lg.capture.ensure(b, capW, capH, false) {
			return driver.ErrLiquidGlassUnsupported
		}
		// Copy sub-region directly from the live active framebuffer (GPU-to-GPU).
		// CopyTexSubImage2D preserves raw perceptual sRGB bytes from an sRGB FBO.
		glY := desc.Viewport.Y - capRect.Max.Y
		b.glstate.bindTexture(f, 0, b.lg.capture.tex)
		f.CopyTexSubImage2D(gl.TEXTURE_2D, 0, 0, 0, capRect.Min.X, glY, capW, capH)
		srcTex = b.lg.capture.tex
		srcTopLeft = false
	}

	// Step 2: Dual-Kawase blur FBO pass (or 1:1 crop/Y-flip/sRGB-normalize copy when BlurPasses == 0).
	backdropTex := srcTex
	backdropW := capRect.Dx()
	backdropH := capRect.Dy()

	b.glstate.set(f, gl.BLEND, false)

	if desc.BlurPasses > 0 {
		halfW := max(1, (backdropW+1)/2)
		halfH := max(1, (backdropH+1)/2)
		if !b.lg.blurA.ensure(b, halfW, halfH, true) || !b.lg.blurB.ensure(b, halfW, halfH, true) {
			return driver.ErrLiquidGlassUnsupported
		}
		flipY := float32(0)
		if !srcTopLeft {
			flipY = 1
		}

		// First downsample: srcTex (cropped via srcUVRect) -> blurA (perceptual sRGB).
		b.runKawasePass(srcTex, b.lg.blurA.fbo, halfW, halfH, float32(backdropW), float32(backdropH), 1.0, 0.0, flipY, srcLinear, srcUVRect, desc.TintRGBA, desc.Lighting[3])

		// Additional Dual-Kawase downsample/upsample iterations in ping-pong FBOs.
		curTex := b.lg.blurA.tex
		curIsA := true
		for p := 1; p < desc.BlurPasses; p++ {
			dst := &b.lg.blurB
			if !curIsA {
				dst = &b.lg.blurA
			}
			b.runKawasePass(curTex, dst.fbo, halfW, halfH, float32(halfW), float32(halfH), 1.0+float32(p), 0.0, 0.0, 0.0, [4]float32{0, 0, 1, 1}, desc.TintRGBA, desc.Lighting[3])
			curTex = dst.tex
			curIsA = !curIsA
		}

		// Final Dual-Kawase 8-tap upsample pass for smooth optical frosted blur.
		dst := &b.lg.blurB
		if !curIsA {
			dst = &b.lg.blurA
		}
		b.runKawasePass(curTex, dst.fbo, halfW, halfH, float32(halfW), float32(halfH), 1.0, 1.0, 0.0, 0.0, [4]float32{0, 0, 1, 1}, desc.TintRGBA, desc.Lighting[3])
		backdropTex = dst.tex
	} else if !srcTopLeft || srcLinear > 0.5 || needSubCrop {
		// BlurPasses == 0: single fast GPU sub-crop / Y-flip / perceptual-sRGB normalize into blurA.
		if !b.lg.blurA.ensure(b, backdropW, backdropH, true) {
			return driver.ErrLiquidGlassUnsupported
		}
		flipY := float32(0)
		if !srcTopLeft {
			flipY = 1
		}
		b.runKawasePass(srcTex, b.lg.blurA.fbo, backdropW, backdropH, float32(backdropW), float32(backdropH), 0.0, 2.0, flipY, srcLinear, srcUVRect, desc.TintRGBA, desc.Lighting[3])
		backdropTex = b.lg.blurA.tex
	}

	// Step 3: Split-Draw interior fast-path + optical rim composite into origDrawFBO.
	minDim := min(panelW, panelH)
	radius := min(max(desc.BackdropAndShape[2], 0.0), minDim*0.5)
	maxBevel := max(1.0, 0.34*minDim)
	bevelW := min(max(desc.Optics[0], 1.0), maxBevel)
	margin := int(math.Ceil(float64(max(bevelW, radius)))) + 1

	// Uniform origin relative to the cropped backdrop texture.
	relOriginX := sampleX - float32(capRect.Min.X)
	relOriginY := sampleY - float32(capRect.Min.Y)

	pInt := image.Rect(int(panelX), int(panelY), int(panelX+panelW), int(panelY+panelH))
	unclipped := panelRect == pInt.Intersect(image.Rectangle{Max: desc.Viewport})
	outerRect := panelRect
	if unclipped {
		const shadowPad = 3
		outerRect = image.Rect(
			max(0, pInt.Min.X-shadowPad),
			max(0, pInt.Min.Y-shadowPad),
			min(desc.Viewport.X, pInt.Max.X+shadowPad),
			min(desc.Viewport.Y, pInt.Max.Y+shadowPad),
		)
	}
	useSplit := unclipped && pInt.Dx() > 2*margin+16 && pInt.Dy() > 2*margin+16

	var preTintReady bool
	if useSplit {
		ptW := max(1, (backdropW+1)/2)
		ptH := max(1, (backdropH+1)/2)
		if b.lg.preTint.ensure(b, ptW, ptH, true) {
			b.runKawasePass(backdropTex, b.lg.preTint.fbo, ptW, ptH, float32(backdropW), float32(backdropH), 0.0, 3.0, 0.0, 0.0, [4]float32{0, 0, 1, 1}, desc.TintRGBA, desc.Lighting[3])
			preTintReady = true
		}
	}

	// Rebind original draw framebuffer and viewport.
	b.glstate.bindFramebuffer(f, gl.FRAMEBUFFER, origDrawFBO)
	b.glstate.setViewport(f, origViewport[0], origViewport[1], origViewport[2], origViewport[3])

	if useSplit && preTintReady {
		innerRect := image.Rect(pInt.Min.X+margin, pInt.Min.Y+margin, pInt.Max.X-margin, pInt.Max.Y-margin)
		// 3a. Opaque Split-Draw interior (zero SDF, zero discard, zero blend).
		b.glstate.set(f, gl.BLEND, false)
		b.glstate.useProgram(f, b.lg.interiorProg)
		b.glstate.bindTexture(f, 0, b.lg.preTint.tex)
		f.Uniform1i(b.lg.interiorLocs.preTintedBlur, 0)
		f.Uniform1f(b.lg.interiorLocs.outputLinear, outputLinear)
		f.Uniform2f(b.lg.interiorLocs.viewport, float32(desc.Viewport.X), float32(desc.Viewport.Y))
		f.Uniform4f(b.lg.interiorLocs.drawRect,
			float32(innerRect.Min.X), float32(innerRect.Min.Y),
			float32(innerRect.Dx()), float32(innerRect.Dy()),
		)
		invBW := 1.0 / float32(max(backdropW, 1))
		invBH := 1.0 / float32(max(backdropH, 1))
		innerLocalX := float32(innerRect.Min.X) - panelX
		innerLocalY := float32(innerRect.Min.Y) - panelY
		f.Uniform4f(b.lg.interiorLocs.uvRect,
			(relOriginX+innerLocalX)*invBW,
			(relOriginY+innerLocalY)*invBH,
			float32(innerRect.Dx())*invBW,
			float32(innerRect.Dy())*invBH,
		)
		f.DrawArrays(gl.TRIANGLE_STRIP, 0, 4)

		// 3b. Optical SDF bevel/refraction/dispersion/Fresnel rim strips + outer contact shadow.
		strips := [4]image.Rectangle{
			image.Rect(outerRect.Min.X, outerRect.Min.Y, outerRect.Max.X, innerRect.Min.Y),           // Top
			image.Rect(outerRect.Min.X, innerRect.Max.Y, outerRect.Max.X, outerRect.Max.Y),           // Bottom
			image.Rect(outerRect.Min.X, innerRect.Min.Y, innerRect.Min.X, innerRect.Max.Y),           // Left
			image.Rect(innerRect.Max.X, innerRect.Min.Y, outerRect.Max.X, innerRect.Max.Y),           // Right
		}
		b.setupRimProgram(backdropTex, desc, panelX, panelY, relOriginX, relOriginY, float32(backdropW), float32(backdropH), outputLinear)
		for _, r := range strips {
			if r.Empty() {
				continue
			}
			f.Uniform4f(b.lg.rimLocs.drawRect, float32(r.Min.X), float32(r.Min.Y), float32(r.Dx()), float32(r.Dy()))
			f.DrawArrays(gl.TRIANGLE_STRIP, 0, 4)
		}
		return nil
	}

	// Single-pass full optical Liquid Glass draw (for small pills/buttons).
	b.setupRimProgram(backdropTex, desc, panelX, panelY, relOriginX, relOriginY, float32(backdropW), float32(backdropH), outputLinear)
	if unclipped {
		f.Uniform4f(b.lg.rimLocs.drawRect, float32(outerRect.Min.X), float32(outerRect.Min.Y), float32(outerRect.Dx()), float32(outerRect.Dy()))
	} else {
		f.Uniform4f(b.lg.rimLocs.drawRect, float32(panelRect.Min.X), float32(panelRect.Min.Y), float32(panelRect.Dx()), float32(panelRect.Dy()))
	}
	f.DrawArrays(gl.TRIANGLE_STRIP, 0, 4)
	return nil
}

func (b *Backend) setupRimProgram(backdropTex gl.Texture, desc driver.LiquidGlassPassDesc, panelX, panelY, relOriginX, relOriginY, backdropW, backdropH, outputLinear float32) {
	f := b.funcs
	b.glstate.set(f, gl.BLEND, true)
	b.glstate.setBlendFuncSeparate(f, gl.ONE, gl.ONE_MINUS_SRC_ALPHA, gl.ONE, gl.ONE_MINUS_SRC_ALPHA)
	b.glstate.useProgram(f, b.lg.rimProg)
	b.glstate.bindTexture(f, 0, backdropTex)
	f.Uniform1i(b.lg.rimLocs.backdrop, 0)
	f.Uniform1f(b.lg.rimLocs.outputLinear, outputLinear)
	f.Uniform2f(b.lg.rimLocs.panelOrigin, panelX, panelY)
	f.Uniform2f(b.lg.rimLocs.viewport, float32(desc.Viewport.X), float32(desc.Viewport.Y))
	f.Uniform4f(b.lg.rimLocs.rectOriginAndSize, relOriginX, relOriginY, desc.RectOriginAndSize[2], desc.RectOriginAndSize[3])
	f.Uniform4f(b.lg.rimLocs.backdropAndShape, backdropW, backdropH, desc.BackdropAndShape[2], desc.BackdropAndShape[3])
	f.Uniform4f(b.lg.rimLocs.optics, desc.Optics[0], desc.Optics[1], desc.Optics[2], desc.Optics[3])
	f.Uniform4f(b.lg.rimLocs.tintRGBA, desc.TintRGBA[0], desc.TintRGBA[1], desc.TintRGBA[2], desc.TintRGBA[3])
	f.Uniform4f(b.lg.rimLocs.lighting, desc.Lighting[0], desc.Lighting[1], desc.Lighting[2], desc.Lighting[3])
}

func (b *Backend) runKawasePass(srcTex gl.Texture, dstFBO gl.Framebuffer, dstW, dstH int, srcW, srcH, offsetPx, mode, flipY, srcLinear float32, srcUVRect, tint [4]float32, vibrancy float32) {
	f := b.funcs
	b.glstate.bindFramebuffer(f, gl.FRAMEBUFFER, dstFBO)
	b.glstate.setViewport(f, 0, 0, dstW, dstH)
	b.glstate.useProgram(f, b.lg.kawaseProg)
	b.glstate.bindTexture(f, 0, srcTex)
	f.Uniform1i(b.lg.kawaseLocs.src, 0)
	f.Uniform4f(b.lg.kawaseLocs.texelAndOffset, 1.0/max(srcW, 1.0), 1.0/max(srcH, 1.0), offsetPx, mode)
	f.Uniform4f(b.lg.kawaseLocs.tintRGBA, tint[0], tint[1], tint[2], tint[3])
	f.Uniform1f(b.lg.kawaseLocs.vibrancy, vibrancy)
	f.Uniform4f(b.lg.kawaseLocs.srcUVRect, srcUVRect[0], srcUVRect[1], srcUVRect[2], srcUVRect[3])
	f.Uniform1f(b.lg.kawaseLocs.flipY, flipY)
	f.Uniform1f(b.lg.kawaseLocs.srcLinear, srcLinear)
	f.DrawArrays(gl.TRIANGLE_STRIP, 0, 4)
}
