// SPDX-License-Identifier: Unlicense OR MIT

package driver

import "errors"

// ErrExternalTextureUnsupported is returned by ExternalTextureImporter when the
// active GPU driver cannot import the requested native external handle zero-copy.
// Callers should fall back to uploading the software RGBA fallback image if present.
var ErrExternalTextureUnsupported = errors.New("driver: external texture import unsupported")

// ExternalTextureBackend mirrors paint.ExternalImageBackend without creating an
// import cycle between gpu/internal/driver and op/paint.
const (
	ExternalBackendNone      uint8 = 0
	ExternalBackendVulkan    uint8 = 1
	ExternalBackendDMABUF    uint8 = 2
	ExternalBackendMetal     uint8 = 3
	ExternalBackendIOSurface uint8 = 4
	ExternalBackendD3D11     uint8 = 5
	ExternalBackendDXGI      uint8 = 6
	ExternalBackendOpenGL    uint8 = 7
)

// ExternalTextureFormat mirrors paint.ExternalImageFormat.
const (
	ExternalFormatSRGBA uint8 = 0
	ExternalFormatRGBA8 uint8 = 1
	ExternalFormatBGRA8 uint8 = 2
)

// ExternalTextureDesc describes an external non-owning GPU texture to import
// into a driver.Device without CPU readback or pixel upload.
type ExternalTextureDesc struct {
	Backend      uint8
	Format       uint8
	VkImage      uint64
	VkView       uint64
	VkFormat     int32
	VkLayout       int32
	DMABUFFD       int
	DMABUFOffset   uint32
	DMABUFFourCC   uint32
	DMABUFModifier uint64
	MTLTexture     uintptr
	IOSurface    uintptr
	D3D11Texture uintptr
	DXGIHandle   uintptr
	GLTexture    uint32
	Width        int
	Height       int
	Stride       int
	MinFilter    TextureFilter
	MagFilter    TextureFilter
}

// ExternalTextureImporter is an optional interface implemented by GPU drivers
// capable of zero-copy external texture import.
type ExternalTextureImporter interface {
	ImportExternalTexture(desc ExternalTextureDesc) (Texture, error)
}
