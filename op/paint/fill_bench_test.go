// SPDX-License-Identifier: Unlicense OR MIT

package paint_test

import (
	"image"
	"image/color"
	"testing"

	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
)

func BenchmarkFillShape256Rects(b *testing.B) {
	var o op.Ops
	o.Reserve(32*1024, 256)
	col := color.NRGBA{R: 0x1A, G: 0x1C, B: 0x1E, A: 0xFF}
	rect := clip.Rect{Max: image.Pt(160, 28)}.Op()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		o.Reset()
		for range 256 {
			paint.FillShape(&o, col, rect)
		}
	}
}
