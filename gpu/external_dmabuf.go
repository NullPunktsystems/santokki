// SPDX-License-Identifier: Unlicense OR MIT

package gpu

import (
	"fmt"
	"image"
	"math"

	"github.com/NullPunktsystems/santokki/op/paint"
)

// Standard Linux DRM FourCC pixel formats (matching <drm/drm_fourcc.h>) and
// format modifiers for zero-copy DMABUF external texture import.
const (
	// DRMFormatABGR8888 is little-endian [R, G, B, A] 8-bit per channel ('AB24').
	DRMFormatABGR8888 uint32 = 'A' | 'B'<<8 | '2'<<16 | '4'<<24
	// DRMFormatXBGR8888 is little-endian [R, G, B, X] 8-bit per channel ('XB24').
	DRMFormatXBGR8888 uint32 = 'X' | 'B'<<8 | '2'<<16 | '4'<<24
	// DRMFormatARGB8888 is little-endian [B, G, R, A] 8-bit per channel ('AR24').
	DRMFormatARGB8888 uint32 = 'A' | 'R'<<8 | '2'<<16 | '4'<<24
	// DRMFormatXRGB8888 is little-endian [B, G, R, X] 8-bit per channel ('XR24').
	DRMFormatXRGB8888 uint32 = 'X' | 'R'<<8 | '2'<<16 | '4'<<24

	// DRMFormatModLinear indicates a linear (untiled) DMABUF plane layout.
	DRMFormatModLinear uint64 = 0
	// DRMFormatModInvalid indicates an unspecified/implicit modifier (DRM_FORMAT_MOD_INVALID).
	DRMFormatModInvalid uint64 = 0x00ffffffffffffff

	// maxExternalDMABUFDim caps texture dimensions to prevent 32-bit stride/size overflow.
	maxExternalDMABUFDim = 65536
)

// ExternalDMABUF describes a Linux DMABUF file descriptor backed by GPU memory
// for zero-copy external texture import into Santokki's renderer.
//
// The descriptor is non-owning: the caller remains responsible for keeping FD
// open until the onRelease callback passed to RegisterDMABUF is invoked (after
// the GPU finishes all frames referencing the texture).
type ExternalDMABUF struct {
	FD       int
	Width    int
	Height   int
	Stride   int
	Offset   int
	FourCC   uint32
	Modifier uint64
	// SRGB marks the DMABUF plane as sRGB-encoded (e.g. pre-tonemapped sRGB bytes
	// written into VK_FORMAT_R8G8B8A8_UNORM or VK_FORMAT_R8G8B8A8_SRGB) so EGL
	// imports it with EGL_GL_COLORSPACE_SRGB_KHR when EGL_EXT_image_gl_colorspace
	// is available, avoiding hardware sRGB framebuffer double-gamma lift.
	SRGB bool
}

// Validate checks that d carries a non-negative FD, positive bounded dimensions,
// overflow-safe row stride (>= Width*4) and plane offset, and a supported 32-bit
// DRM FourCC format.
func (d ExternalDMABUF) Validate() error {
	if d.FD < 0 || int64(d.FD) > math.MaxInt32 {
		return fmt.Errorf("gpu: invalid DMABUF fd %d (must be >= 0 and <= MaxInt32)", d.FD)
	}
	if d.Width <= 0 || d.Height <= 0 {
		return fmt.Errorf("gpu: invalid DMABUF dimensions %dx%d (must be > 0)", d.Width, d.Height)
	}
	if d.Width > maxExternalDMABUFDim || d.Height > maxExternalDMABUFDim {
		return fmt.Errorf("gpu: DMABUF dimensions %dx%d exceed maximum %d", d.Width, d.Height, maxExternalDMABUFDim)
	}
	minStride := int64(d.Width) * 4
	if int64(d.Stride) < minStride || int64(d.Stride) > math.MaxInt32 {
		return fmt.Errorf("gpu: invalid DMABUF stride %d for width %d (must be >= %d and <= MaxInt32)", d.Stride, d.Width, minStride)
	}
	if d.Offset < 0 || int64(d.Offset) > math.MaxInt32 {
		return fmt.Errorf("gpu: invalid DMABUF offset %d (must be >= 0 and <= MaxInt32)", d.Offset)
	}
	if int64(d.Height) > (math.MaxInt64-int64(d.Offset))/int64(d.Stride) {
		return fmt.Errorf("gpu: DMABUF plane size overflows int64 (%dx%d, stride=%d, offset=%d)", d.Width, d.Height, d.Stride, d.Offset)
	}
	if _, ok := dmabufFourCCToFormat(d.FourCC); !ok {
		return fmt.Errorf("gpu: unsupported DMABUF fourcc 0x%08x", d.FourCC)
	}
	return nil
}

// Handle validates d and converts it into a paint.ExternalImageHandle suitable
// for zero-copy ExternalImageOp submission.
func (d ExternalDMABUF) Handle() (paint.ExternalImageHandle, error) {
	if err := d.Validate(); err != nil {
		return paint.ExternalImageHandle{}, err
	}
	extFmt, _ := dmabufFourCCToFormat(d.FourCC)
	if d.SRGB {
		extFmt = paint.ExternalFormatSRGBA
	}
	return paint.ExternalImageHandle{
		Backend:        paint.ExternalBackendDMABUF,
		DMABUFFD:       d.FD,
		DMABUFOffset:   uint32(d.Offset),
		DMABUFFourCC:   d.FourCC,
		DMABUFModifier: d.Modifier,
		Size:           image.Pt(d.Width, d.Height),
		Stride:         d.Stride,
		Format:         extFmt,
	}, nil
}

func dmabufFourCCToFormat(fourcc uint32) (paint.ExternalImageFormat, bool) {
	switch fourcc {
	case DRMFormatABGR8888, DRMFormatXBGR8888:
		return paint.ExternalFormatRGBA8, true
	case DRMFormatARGB8888, DRMFormatXRGB8888:
		return paint.ExternalFormatBGRA8, true
	default:
		return 0, false
	}
}

// RegisterDMABUF validates desc, allocates a unique ExternalTextureID, and
// registers the Linux DMABUF texture for zero-copy per-frame Record into op.Ops.
//
// If onRelease is non-nil, it is invoked once after the texture is retired and
// all GPU frames referencing it have completed (or on ReleaseAll), making it
// safe for the caller to close desc.FD or recycle the backing DMABUF.
func (r *ExternalTextureRegistry) RegisterDMABUF(desc ExternalDMABUF, onRelease func()) (ExternalTextureID, error) {
	handle, err := desc.Handle()
	if err != nil {
		return 0, err
	}

	r.mu.Lock()
	if r.entries == nil {
		r.entries = make(map[ExternalTextureID]*extRegSlot)
	}
	var id ExternalTextureID
	for {
		r.nextID++
		if r.nextID == 0 {
			r.nextID = 1
		}
		candidate := ExternalTextureID(r.nextID)
		if _, exists := r.entries[candidate]; !exists {
			id = candidate
			break
		}
	}
	handle.Generation = 1
	r.entries[id] = &extRegSlot{
		id:         id,
		op:         paint.NewExternalImageOp(handle, nil),
		generation: 1,
		onRelease:  onRelease,
	}
	r.mu.Unlock()
	return id, nil
}
