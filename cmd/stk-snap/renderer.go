// SPDX-License-Identifier: Apache-2.0

package main

import (
	"image"

	"github.com/NullPunktsystems/santokki/op"
)

// Renderer executes Santokki op.Ops on a real headless GPU framebuffer and
// reads back RGBA pixels.
type Renderer interface {
	Size() image.Point
	Render(frame *op.Ops, dst *image.RGBA) error
	Release()
}
