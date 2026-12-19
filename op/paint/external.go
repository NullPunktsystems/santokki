// SPDX-License-Identifier: Unlicense OR MIT

package paint

import (
	"encoding/binary"
	"image"

	"github.com/NullPunktsystems/santokki/internal/ops"
	"github.com/NullPunktsystems/santokki/op"
)

// ExternalImageFormat describes the pixel layout of an external GPU image.
type ExternalImageFormat uint8

const (
	// ExternalFormatSRGBA is 8-bit per channel sRGBA (default).
	ExternalFormatSRGBA ExternalImageFormat = iota
	// ExternalFormatRGBA8 is linear 8-bit per channel RGBA.
	ExternalFormatRGBA8
	// ExternalFormatBGRA8 is 8-bit per channel BGRA (common for swapchains/IOSurface/DXGI).
	ExternalFormatBGRA8
)

// ExternalImageBackend identifies the native GPU handle kind carried by ExternalImageHandle.
type ExternalImageBackend uint8

const (
	// ExternalBackendNone indicates no native GPU handle (always uses software Fallback).
	ExternalBackendNone ExternalImageBackend = iota
	// ExternalBackendVulkan wraps an existing non-owning VkImage (and optional VkImageView)
	// on the same Vulkan device as Gio's renderer.
	ExternalBackendVulkan
	// ExternalBackendDMABUF wraps a Linux DMABUF file descriptor.
	ExternalBackendDMABUF
	// ExternalBackendMetal wraps a non-owning macOS/iOS id<MTLTexture>.
	ExternalBackendMetal
	// ExternalBackendIOSurface wraps a non-owning macOS/iOS IOSurfaceRef.
	ExternalBackendIOSurface
	// ExternalBackendD3D11 wraps a non-owning Windows ID3D11Texture2D*.
	ExternalBackendD3D11
	// ExternalBackendDXGI wraps a non-owning Windows DXGI shared HANDLE.
	ExternalBackendDXGI
	// ExternalBackendOpenGL wraps a non-owning OpenGL / OpenGL ES GLuint texture name.
	ExternalBackendOpenGL
)

// ExternalImageHandle describes a zero-copy GPU texture owned by an external
// renderer (e.g. a hardware Vulkan 3D viewport, Metal render target, or D3D11 surface).
//
// All native handles are non-owning: the caller remains responsible for keeping
// the underlying GPU image alive while frames referencing it are in flight.
// Increment Generation whenever the handle or backing image changes so Gio's
// texture cache re-imports the handle cleanly.
type ExternalImageHandle struct {
	Backend ExternalImageBackend

	// Linux Vulkan / DMABUF handles.
	VkImage        uint64
	VkView         uint64
	VkFormat       int32
	VkLayout       int32
	DMABUFFD       int
	DMABUFOffset   uint32
	DMABUFFourCC   uint32
	DMABUFModifier uint64

	// macOS / iOS Metal / IOSurface handles.
	MTLTexture uintptr
	IOSurface  uintptr

	// Windows D3D11 / DXGI handles.
	D3D11Texture uintptr
	DXGIHandle   uintptr

	// OpenGL / OpenGL ES texture name (GLuint).
	GLTexture uint32

	// Dimensions, row stride (optional, 0 = tightly packed), pixel format,
	// and monotonic content/handle generation.
	Size       image.Point
	Stride     int
	Format     ExternalImageFormat
	Generation uint64
}

// Valid reports whether h carries non-empty dimensions and a recognized native
// handle for its configured Backend.
func (h ExternalImageHandle) Valid() bool {
	if h.Size.X <= 0 || h.Size.Y <= 0 {
		return false
	}
	switch h.Backend {
	case ExternalBackendVulkan:
		return h.VkImage != 0
	case ExternalBackendDMABUF:
		return h.DMABUFFD >= 0
	case ExternalBackendMetal:
		return h.MTLTexture != 0
	case ExternalBackendIOSurface:
		return h.IOSurface != 0
	case ExternalBackendD3D11:
		return h.D3D11Texture != 0
	case ExternalBackendDXGI:
		return h.DXGIHandle != 0
	case ExternalBackendOpenGL:
		return h.GLTexture != 0
	default:
		return false
	}
}

// ExternalImageOp sets the brush to a zero-copy external GPU image, with an
// optional software RGBA fallback when the active backend cannot import Handle.
//
// Reuse a single ExternalImageOp across frames (updating Handle via SetHandle
// or mutating Handle.Generation) to submit external textures with zero heap
// allocations per frame.
type ExternalImageOp struct {
	Handle ExternalImageHandle
	Filter ImageFilter

	// Fallback is an optional software RGBA image used automatically when the
	// active GPU driver does not support zero-copy import for Handle.
	Fallback *image.RGBA

	handle uint64
}

// NewExternalImageOp creates an ExternalImageOp with a unique cache identity.
func NewExternalImageOp(handle ExternalImageHandle, fallback *image.RGBA) ExternalImageOp {
	return ExternalImageOp{
		Handle:   handle,
		Fallback: fallback,
		handle:   nextImageHandle.Add(1),
	}
}

// SetHandle updates the external GPU handle and optional software fallback in place
// while preserving the op's cache identity.
func (e *ExternalImageOp) SetHandle(handle ExternalImageHandle, fallback *image.RGBA) {
	if e.handle == 0 {
		e.handle = nextImageHandle.Add(1)
	}
	e.Handle = handle
	e.Fallback = fallback
}

// Size returns the dimensions of the external image, falling back to Fallback's
// bounds if Handle.Size is empty.
func (e ExternalImageOp) Size() image.Point {
	if e.Handle.Size.X > 0 && e.Handle.Size.Y > 0 {
		return e.Handle.Size
	}
	if e.Fallback != nil {
		return e.Fallback.Bounds().Size()
	}
	return image.Point{}
}

// Add records the zero-copy external image brush operation into o with zero
// heap allocations.
func (e ExternalImageOp) Add(o *op.Ops) {
	sz := e.Size()
	if sz.X <= 0 || sz.Y <= 0 {
		return
	}
	id := e.handle
	if id == 0 {
		// Derive a stable non-zero identity if the caller used a struct literal
		// without NewExternalImageOp.
		id = e.Handle.VkImage ^ uint64(e.Handle.MTLTexture) ^ uint64(e.Handle.IOSurface) ^
			uint64(e.Handle.D3D11Texture) ^ uint64(e.Handle.DXGIHandle) ^
			(uint64(uint32(e.Handle.DMABUFFD+1)) << 32) ^ uint64(e.Handle.GLTexture)
		if id == 0 {
			id = nextImageHandle.Add(1)
		}
	}
	dmabufFD := int32(-1)
	if e.Handle.Backend == ExternalBackendDMABUF {
		dmabufFD = int32(e.Handle.DMABUFFD)
	}
	data := ops.Write1(&o.Internal, ops.TypeExternalImageLen, e.Fallback)
	bo := binary.LittleEndian
	data[0] = byte(ops.TypeExternalImage)
	data[1] = byte(e.Filter)
	data[2] = byte(e.Handle.Backend)
	data[3] = byte(e.Handle.Format)
	bo.PutUint64(data[4:], id)
	bo.PutUint64(data[12:], e.Handle.Generation)
	bo.PutUint64(data[20:], e.Handle.VkImage)
	bo.PutUint64(data[28:], e.Handle.VkView)
	bo.PutUint32(data[36:], uint32(e.Handle.VkFormat))
	bo.PutUint32(data[40:], uint32(e.Handle.VkLayout))
	bo.PutUint32(data[44:], uint32(dmabufFD))
	bo.PutUint64(data[48:], uint64(e.Handle.MTLTexture))
	bo.PutUint64(data[56:], uint64(e.Handle.IOSurface))
	bo.PutUint64(data[64:], uint64(e.Handle.D3D11Texture))
	bo.PutUint64(data[72:], uint64(e.Handle.DXGIHandle))
	bo.PutUint32(data[80:], uint32(sz.X))
	bo.PutUint32(data[84:], uint32(sz.Y))
	bo.PutUint32(data[88:], uint32(e.Handle.Stride))
	bo.PutUint32(data[92:], e.Handle.GLTexture)
	bo.PutUint32(data[96:], e.Handle.DMABUFOffset)
	bo.PutUint32(data[100:], e.Handle.DMABUFFourCC)
	bo.PutUint64(data[104:], e.Handle.DMABUFModifier)
}
