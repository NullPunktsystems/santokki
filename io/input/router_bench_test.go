// SPDX-License-Identifier: Unlicense OR MIT

package input_test

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/io/event"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
)

func BenchmarkRouterFrameAndPointerHitTest(b *testing.B) {
	var r input.Router
	var o op.Ops
	o.Reserve(16*1024, 128)
	tags := make([]int, 32)
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		o.Reset()
		for j := range tags {
			st := op.Offset(image.Pt((j%4)*100, (j/4)*32)).Push(&o)
			cl := clip.Rect{Max: image.Pt(96, 28)}.Push(&o)
			event.Op(&o, &tags[j])
			cl.Pop()
			st.Pop()
		}
		r.Frame(&o)
		r.Queue(pointer.Event{
			Kind:     pointer.Move,
			Source:   pointer.Mouse,
			Position: f32.Pt(float32(20+(i%3)*100), float32(10+(i%4)*32)),
		})
	}
}
