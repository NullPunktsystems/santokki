// SPDX-License-Identifier: Unlicense OR MIT

//go:build !linux

package opengl

import (
	"unsafe"

	"github.com/NullPunktsystems/santokki/gpu/internal/driver"
)

type dmabufLoader struct {
	supported     bool
	hasModifiers  bool
	hasColorspace bool
}

func initDMABUFLoader([]string) dmabufLoader {
	return dmabufLoader{}
}

func (l *dmabufLoader) destroyImage(unsafe.Pointer, unsafe.Pointer) {}

func (b *Backend) importDMABUF(driver.ExternalTextureDesc) (driver.Texture, error) {
	return nil, ErrUnsupported
}
