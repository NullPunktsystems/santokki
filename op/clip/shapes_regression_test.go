// SPDX-License-Identifier: Unlicense OR MIT

package clip_test

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
)

func TestRRectNegativeRadii(t *testing.T) {
	var o op.Ops
	// All negative radii must safely take the fast Rect path without panicking.
	st1 := clip.RRect{Rect: image.Rect(0, 0, 100, 40), SE: -4, SW: -4, NE: -4, NW: -4}.Push(&o)
	st1.Pop()
	// Mixed negative and positive radii must clamp negative corners to 0.
	st2 := clip.RRect{Rect: image.Rect(0, 0, 100, 40), SE: -2, SW: 2, NE: -1, NW: 2}.Push(&o)
	st2.Pop()
}
