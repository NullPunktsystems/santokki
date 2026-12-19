// SPDX-License-Identifier: Unlicense OR MIT

package gpu

import (
	"image"
	"image/color"
	"testing"

	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
)

func BenchmarkDrawOpsCollect200(b *testing.B) {
	var o op.Ops
	o.Reserve(32*1024, 256)
	viewport := image.Pt(1920, 1080)
	col := color.NRGBA{R: 0x1A, G: 0x1C, B: 0x1E, A: 0xFF}
	accent := color.NRGBA{R: 0xE8, G: 0x6F, B: 0x3A, A: 0xFF}

	for i := range 200 {
		st := op.Offset(image.Pt((i%10)*180, (i/10)*48)).Push(&o)
		cl := clip.Rect{Max: image.Pt(170, 40)}.Push(&o)
		if i%10 == 0 {
			paint.Fill(&o, accent)
		} else {
			paint.Fill(&o, col)
		}
		cl.Pop()
		st.Pop()
	}

	var d drawOps
	d.pathCache = newOpCache()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		d.reset(viewport)
		d.collect(&o, viewport)
	}
	d.pathCache.release()
}
