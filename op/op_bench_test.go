// SPDX-License-Identifier: Unlicense OR MIT

package op_test

import (
	"image"
	"image/color"
	"testing"

	"github.com/NullPunktsystems/santokki/internal/ops"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
)

func BenchmarkOpsFrameRecordAndDecode(b *testing.B) {
	var o op.Ops
	o.Reserve(16*1024, 256)
	var reader ops.Reader
	img := image.NewRGBA(image.Rect(0, 0, 128, 128))
	col := color.NRGBA{R: 0x20, G: 0x80, B: 0xf0, A: 0xff}

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		o.Reset()
		for i := range 64 {
			st := op.Offset(image.Pt(i*4, i*2)).Push(&o)
			cl := clip.Rect{Max: image.Pt(128, 32)}.Push(&o)
			paint.ColorOp{Color: col}.Add(&o)
			paint.PaintOp{}.Add(&o)
			if i%8 == 0 {
				paint.NewImageOp(img).Add(&o)
				paint.PaintOp{}.Add(&o)
			}
			cl.Pop()
			st.Pop()
		}
		reader.Reset(&o.Internal)
		for {
			if _, ok := reader.Decode(); !ok {
				break
			}
		}
	}
}

func BenchmarkOpsFrameEncode(b *testing.B) {
	var o op.Ops
	o.Reserve(16*1024, 256)
	col := color.NRGBA{R: 0xE8, G: 0x6F, B: 0x3A, A: 0xff}

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		o.Reset()
		for i := range 64 {
			m := op.Record(&o)
			st := op.Offset(image.Pt(i*4, i*2)).Push(&o)
			cl := clip.Rect{Max: image.Pt(128, 32)}.Push(&o)
			paint.ColorOp{Color: col}.Add(&o)
			paint.PaintOp{}.Add(&o)
			cl.Pop()
			st.Pop()
			call := m.Stop()
			call.Add(&o)
		}
	}
}
