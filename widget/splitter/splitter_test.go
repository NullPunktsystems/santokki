// SPDX-License-Identifier: Apache-2.0

package splitter

import (
	"image"
	"math"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
)

func TestSplitHorizontalAndVerticalMinMaxClamp(t *testing.T) {
	t.Parallel()

	s := New(layout.Horizontal, 0.05)
	s.Bar = 6
	s.MinFirst = 150
	s.MinSecond = 200

	var ops op.Ops
	var gotFirst, gotSecond image.Point
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{Max: image.Pt(1006, 600)},
	}

	s.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			gotFirst = gtx.Constraints.Max
			return layout.Dimensions{Size: gotFirst}
		},
		func(gtx layout.Context) layout.Dimensions {
			gotSecond = gtx.Constraints.Max
			return layout.Dimensions{Size: gotSecond}
		},
		nil,
	)

	if gotFirst.X != 150 || gotSecond.X != 850 {
		t.Fatalf("clamped horizontal panes = (%v, %v), want (150, 850)", gotFirst, gotSecond)
	}

	// Explicit MinRatio / MaxRatio clamping.
	s.MinFirst = 0
	s.MinSecond = 0
	s.MinRatio = 0.25
	s.MaxRatio = 0.75
	s.SetRatio(0.10)
	if s.Ratio != 0.25 {
		t.Fatalf("MinRatio clamp = %v, want 0.25", s.Ratio)
	}
	s.SetRatio(0.95)
	if s.Ratio != 0.75 {
		t.Fatalf("MaxRatio clamp = %v, want 0.75", s.Ratio)
	}

	// NaN / Inf sanitization respects bounds.
	s.SetRatio(float32(math.NaN()))
	if s.Ratio != 0.5 {
		t.Fatalf("NaN ratio = %v, want 0.5", s.Ratio)
	}
	s.SetRatio(float32(math.Inf(1)))
	if s.Ratio != 0.5 {
		t.Fatalf("+Inf ratio = %v, want 0.5", s.Ratio)
	}

	// Vertical axis with pixel + ratio clamping.
	sv := New(layout.Vertical, 0.95)
	sv.Bar = 8
	sv.MinFirst = 100
	sv.MinSecond = 150
	sv.MaxRatio = 0.65
	ops.Reset()
	gtx.Constraints = layout.Constraints{Max: image.Pt(800, 508)}
	sv.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			gotFirst = gtx.Constraints.Max
			return layout.Dimensions{Size: gotFirst}
		},
		func(gtx layout.Context) layout.Dimensions {
			gotSecond = gtx.Constraints.Max
			return layout.Dimensions{Size: gotSecond}
		},
		nil,
	)
	if gotFirst.Y != 325 || gotSecond.Y != 175 {
		t.Fatalf("clamped vertical panes = (%v, %v), want (325, 175)", gotFirst, gotSecond)
	}
}

func TestSplitHoverActiveDragAndDoubleClickReset(t *testing.T) {
	t.Parallel()

	var r input.Router
	var ops op.Ops
	s := New(layout.Horizontal, 0.5)
	s.DefaultRatio = 0.5
	s.MinRatio = 0.2
	s.MaxRatio = 0.8
	s.Bar = 6

	noop := func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}

	t0 := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	frame := func(now time.Time) {
		ops.Reset()
		gtx := layout.Context{
			Ops:         &ops,
			Source:      r.Source(),
			Now:         now,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Constraints{Max: image.Pt(1006, 600)},
		}
		// Pass nil handle to exercise built-in hover/active handle drawing.
		s.Layout(gtx, noop, noop, nil)
		r.Frame(&ops)
	}

	// Initial frame registers hit area at X=[500..506].
	frame(t0)
	if s.State() != HandleIdle {
		t.Fatalf("initial state = %v, want Idle", s.State())
	}

	// Hover over divider handle.
	r.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(503, 300), PointerID: 1})
	frame(t0.Add(8 * time.Millisecond))
	if s.State() != HandleHovered || !s.Hovered() {
		t.Fatalf("hovered state = %v (Hovered=%v), want Hovered", s.State(), s.Hovered())
	}

	// Press and drag +100px right -> Active state, ratio ~0.6.
	r.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(503, 300), PointerID: 1},
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(603, 300), PointerID: 1},
	)
	frame(t0.Add(16 * time.Millisecond))
	if s.State() != HandleActive || !s.Dragging() {
		t.Fatalf("active drag state = %v (Dragging=%v), want Active", s.State(), s.Dragging())
	}
	if math.Abs(float64(s.Ratio-0.6)) > 0.01 {
		t.Fatalf("after +100px drag Ratio = %.3f, want ~0.600", s.Ratio)
	}

	// Release drag.
	r.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(603, 300), PointerID: 1})
	frame(t0.Add(24 * time.Millisecond))
	if s.Dragging() {
		t.Fatalf("expected Dragging=false after Release")
	}

	// Double-click at new bar position (X=603) within 350ms snaps back to DefaultRatio (0.5).
	r.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(603, 300), PointerID: 2},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(603, 300), PointerID: 2},
	)
	frame(t0.Add(100 * time.Millisecond))
	r.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(603, 300), PointerID: 3},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(603, 300), PointerID: 3},
	)
	frame(t0.Add(220 * time.Millisecond))
	if math.Abs(float64(s.Ratio-0.5)) > 0.001 {
		t.Fatalf("after double-click Ratio = %.3f, want 0.500", s.Ratio)
	}
}

func TestSplitZeroAllocsSteadyState(t *testing.T) {
	s := New(layout.Horizontal, 0.35)
	s.MinFirst = 120
	s.MinSecond = 120
	s.MinRatio = 0.15
	s.MaxRatio = 0.85

	var ops op.Ops
	ops.Reserve(4096, 16)
	noop := func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{Max: image.Pt(1280, 720)},
	}
	// Exercise built-in default handle chrome (handle == nil).
	s.Layout(gtx, noop, noop, nil)

	allocs := testing.AllocsPerRun(100, func() {
		ops.Reset()
		s.Layout(gtx, noop, noop, nil)
	})
	if allocs != 0 {
		t.Fatalf("splitter steady-state Layout allocs/op = %.1f, want 0", allocs)
	}
}

func BenchmarkSplitterLayout(b *testing.B) {
	s := New(layout.Horizontal, 0.35)
	s.MinFirst = 120
	s.MinSecond = 120
	s.MinRatio = 0.15
	s.MaxRatio = 0.85
	var ops op.Ops
	ops.Reserve(4096, 16)
	noop := func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{Max: image.Pt(1280, 720)},
	}
	s.Layout(gtx, noop, noop, nil)

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		ops.Reset()
		s.Layout(gtx, noop, noop, nil)
	}
}
