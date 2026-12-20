// SPDX-License-Identifier: Apache-2.0

//go:build !linux

package main

import (
	"fmt"
	"image"

	"github.com/NullPunktsystems/santokki/gpu/headless"
	"github.com/NullPunktsystems/santokki/op"
)

type headlessRenderer struct {
	win *headless.Window
}

// NewRenderer creates a headless GPU window using Santokki's gpu/headless package.
func NewRenderer(width, height int) (Renderer, error) {
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("stk-snap: invalid render dimensions %dx%d", width, height)
	}
	w, err := headless.NewWindow(width, height)
	if err != nil {
		return nil, fmt.Errorf("stk-snap: headless.NewWindow failed: %w", err)
	}
	return &headlessRenderer{win: w}, nil
}

func (r *headlessRenderer) Size() image.Point {
	return r.win.Size()
}

func (r *headlessRenderer) Render(frame *op.Ops, dst *image.RGBA) error {
	if err := r.win.Frame(frame); err != nil {
		return err
	}
	return r.win.Screenshot(dst)
}

func (r *headlessRenderer) Release() {
	if r.win != nil {
		r.win.Release()
		r.win = nil
	}
}
