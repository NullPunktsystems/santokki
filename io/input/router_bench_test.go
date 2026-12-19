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

func BenchmarkRouterPointerMove240Hz(b *testing.B) {
	var r input.Router
	var o op.Ops
	o.Reserve(16*1024, 128)
	tags := make([]int, 32)
	for j := range tags {
		st := op.Offset(image.Pt((j%4)*100, (j/4)*32)).Push(&o)
		cl := clip.Rect{Max: image.Pt(96, 28)}.Push(&o)
		event.Op(&o, &tags[j])
		cl.Pop()
		st.Pop()
	}
	r.Frame(&o)
	// Warm initial pointer entry into tile 0.
	r.Queue(pointer.Event{
		Kind:     pointer.Move,
		Source:   pointer.Mouse,
		Position: f32.Pt(10, 10),
	})

	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		// Simulate 240Hz smooth pointer motion across a hovered widget.
		r.Queue(pointer.Event{
			Kind:     pointer.Move,
			Source:   pointer.Mouse,
			Position: f32.Pt(10+float32(i&63), 10+float32((i>>6)&15)),
		})
	}
}

func TestRouterPointerMove240HzParity(t *testing.T) {
	t.Parallel()

	var r input.Router
	var o op.Ops
	tags := make([]int, 8)
	for j := range tags {
		st := op.Offset(image.Pt(j*50, 0)).Push(&o)
		cl := clip.Rect{Max: image.Pt(40, 40)}.Push(&o)
		event.Op(&o, &tags[j])
		cl.Pop()
		st.Pop()
	}
	r.Frame(&o)
	// Register Move/Enter/Leave filters for tag[0] and tag[3].
	src := r.Source()
	for {
		if _, ok := src.Event(
			pointer.Filter{Target: &tags[0], Kinds: pointer.Enter | pointer.Leave | pointer.Move | pointer.Press | pointer.Drag | pointer.Release},
			pointer.Filter{Target: &tags[3], Kinds: pointer.Enter | pointer.Leave | pointer.Move},
		); !ok {
			break
		}
	}
	r.Frame(&o)

	// Move across tag[0] -> gap -> tag[3] -> press/drag/release on tag[0].
	r.Queue(
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(10, 10)},
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(15, 12)},
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(160, 10)},
	)
	var kinds0, kinds3 []pointer.Kind
	for {
		ev, ok := src.Event(pointer.Filter{Target: &tags[0], Kinds: pointer.Enter | pointer.Leave | pointer.Move})
		if !ok {
			break
		}
		kinds0 = append(kinds0, ev.(pointer.Event).Kind)
	}
	for {
		ev, ok := src.Event(pointer.Filter{Target: &tags[3], Kinds: pointer.Enter | pointer.Leave | pointer.Move})
		if !ok {
			break
		}
		kinds3 = append(kinds3, ev.(pointer.Event).Kind)
	}
	// tag[0]: Enter, Move, Move, Leave
	if len(kinds0) != 4 || kinds0[0] != pointer.Enter || kinds0[1] != pointer.Move || kinds0[2] != pointer.Move || kinds0[3] != pointer.Leave {
		t.Fatalf("tag[0] event sequence = %v, want [Enter Move Move Leave]", kinds0)
	}
	// tag[3]: Enter, Move
	if len(kinds3) != 2 || kinds3[0] != pointer.Enter || kinds3[1] != pointer.Move {
		t.Fatalf("tag[3] event sequence = %v, want [Enter Move]", kinds3)
	}
}
