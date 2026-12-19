// SPDX-License-Identifier: Unlicense OR MIT

package clip_test

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
)

func BenchmarkClipRRectAndPath(b *testing.B) {
	var o op.Ops
	o.Reserve(16*1024, 128)
	rect := image.Rect(0, 0, 240, 32)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		o.Reset()
		for range 16 {
			st := clip.UniformRRect(rect, 2).Push(&o)
			var p clip.Path
			p.Begin(&o)
			p.MoveTo(f32.Pt(0, 0))
			p.LineTo(f32.Pt(240, 0))
			p.LineTo(f32.Pt(240, 32))
			p.Close()
			sp := clip.Outline{Path: p.End()}.Op().Push(&o)
			sp.Pop()
			st.Pop()
		}
	}
}

func BenchmarkClipRRect256(b *testing.B) {
	var o op.Ops
	o.Reserve(128*1024, 512)
	rect := image.Rect(0, 0, 240, 36)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		o.Reset()
		for range 256 {
			st := clip.UniformRRect(rect, 8).Push(&o)
			st.Pop()
		}
	}
}

func BenchmarkClipRect256(b *testing.B) {
	var o op.Ops
	o.Reserve(32*1024, 64)
	rect := image.Rect(0, 0, 240, 36)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		o.Reset()
		for range 256 {
			st := clip.Rect(rect).Push(&o)
			st.Pop()
		}
	}
}

func BenchmarkRRectClip(b *testing.B) {
	var o op.Ops
	o.Reserve(16*1024, 64)
	rect := image.Rect(0, 0, 240, 36)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		o.Reset()
		st := clip.UniformRRect(rect, 8).Push(&o)
		st.Pop()
	}
}
