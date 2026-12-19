// SPDX-License-Identifier: Unlicense OR MIT

package opengl

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/NullPunktsystems/santokki/gpu/internal/driver"
)

// Compile-time check that *Backend implements driver.ExternalTextureImporter.
var _ driver.ExternalTextureImporter = (*Backend)(nil)

// ErrUnsupported is returned when the active OpenGL/EGL context does not
// support Linux DMABUF zero-copy texture import (EGL_EXT_image_dma_buf_import
// and GL_OES_EGL_image), when modifiers are requested without
// EGL_EXT_image_dma_buf_import_modifiers, or on non-Linux platforms.
var ErrUnsupported = errors.Join(driver.ErrExternalTextureUnsupported, errors.ErrUnsupported)

const (
	drmFormatModInvalid uint64 = 0x00ffffffffffffff
	maxDMABUFDim               = 65536
)

// DMABUFSupported reports whether the active OpenGL/EGL context supports
// zero-copy Linux DMABUF external texture import.
func (b *Backend) DMABUFSupported() bool {
	return b != nil && b.dmabuf.supported
}

// DMABUFModifiersSupported reports whether the active EGL display supports
// explicit DRM format modifiers (EGL_EXT_image_dma_buf_import_modifiers).
func (b *Backend) DMABUFModifiersSupported() bool {
	return b != nil && b.dmabuf.supported && b.dmabuf.hasModifiers
}

// DMABUFSRGBSupported reports whether the active EGL display supports
// importing sRGB-encoded DMABUF planes via EGL_EXT_image_gl_colorspace
// (preventing hardware sRGB framebuffer double-gamma lift on pre-tonemapped
// VK_FORMAT_R8G8B8A8_UNORM / sRGB DMABUFs).
func (b *Backend) DMABUFSRGBSupported() bool {
	return b != nil && b.dmabuf.supported && b.dmabuf.hasColorspace
}

// ImportExternalTexture imports a zero-copy Linux DMABUF into an OpenGL
// texture backed by EGLImageKHR without CPU readback or pixel upload.
//
// Color-space semantics: Santokki's OpenGL/EGL compositor renders in linear
// light into an sRGB framebuffer (_EGL_GL_COLORSPACE_SRGB_KHR / GL_FRAMEBUFFER_SRGB).
// When desc.Format is driver.ExternalFormatRGBA8 or ExternalFormatBGRA8, the
// DMABUF is imported as linear GL_RGBA8 (so 8-bit values 0, 1, 2 written by a
// linear shader are hardware-encoded to sRGB #00, #14, #1C on presentation).
// When desc.Format is driver.ExternalFormatSRGBA and EGL_EXT_image_gl_colorspace
// is available, EGL_GL_COLORSPACE_SRGB_KHR is requested so hardware sRGB decode
// cancels the framebuffer sRGB encode 1:1 (matching paint.ImageOp).
//
// Returns ErrUnsupported when the backend or active EGL/GL context lacks the
// required extensions so callers gracefully fall back to software upload.
func (b *Backend) ImportExternalTexture(desc driver.ExternalTextureDesc) (driver.Texture, error) {
	if b == nil {
		return nil, ErrUnsupported
	}
	if desc.Backend != driver.ExternalBackendDMABUF {
		return nil, ErrUnsupported
	}
	if err := validateDMABUFDesc(desc); err != nil {
		return nil, err
	}
	if !b.dmabuf.supported {
		return nil, ErrUnsupported
	}
	if desc.DMABUFModifier != 0 && desc.DMABUFModifier != drmFormatModInvalid && !b.dmabuf.hasModifiers {
		return nil, ErrUnsupported
	}
	return b.importDMABUF(desc)
}

func validateDMABUFDesc(desc driver.ExternalTextureDesc) error {
	if desc.DMABUFFD < 0 || int64(desc.DMABUFFD) > math.MaxInt32 {
		return fmt.Errorf("opengl: invalid DMABUF fd %d", desc.DMABUFFD)
	}
	if desc.Width <= 0 || desc.Height <= 0 || desc.Width > maxDMABUFDim || desc.Height > maxDMABUFDim {
		return fmt.Errorf("opengl: invalid DMABUF dimensions %dx%d", desc.Width, desc.Height)
	}
	minStride := int64(desc.Width) * 4
	if int64(desc.Stride) < minStride || int64(desc.Stride) > math.MaxInt32 {
		return fmt.Errorf("opengl: invalid DMABUF stride %d for width %d", desc.Stride, desc.Width)
	}
	if int64(desc.DMABUFOffset) > math.MaxInt32 {
		return fmt.Errorf("opengl: invalid DMABUF offset %d", desc.DMABUFOffset)
	}
	if int64(desc.Height) > (math.MaxInt64-int64(desc.DMABUFOffset))/int64(desc.Stride) {
		return fmt.Errorf("opengl: DMABUF plane size overflows int64")
	}
	if desc.DMABUFFourCC == 0 {
		return fmt.Errorf("opengl: missing DMABUF fourcc")
	}
	return nil
}

func hasExtToken(extList, target string) bool {
	return slices.Contains(strings.Fields(extList), target)
}
