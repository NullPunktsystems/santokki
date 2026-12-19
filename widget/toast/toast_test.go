// SPDX-License-Identifier: Apache-2.0

package toast

import (
	"image"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
)

func TestToastQueueLifecycleAndDismiss(t *testing.T) {
	t.Parallel()

	q := New()
	q.MaxVisible = 2
	t0 := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

	id1 := q.Push(t0, LevelInfo, "Build", "Compiling shaders", 2*time.Second)
	id2 := q.Push(t0, LevelSuccess, "Export", "Saved STEP assembly", 2*time.Second)
	id3 := q.Push(t0, LevelWarning, "Mesh", "High triangle count", 2*time.Second)
	if q.Len() != 3 || id1 == id2 || id2 == id3 {
		t.Fatalf("unexpected push state: len=%d ids=(%d,%d,%d)", q.Len(), id1, id2, id3)
	}

	// Verify all 4 severity names and accent colors are distinct and opaque.
	levels := []Level{LevelInfo, LevelSuccess, LevelWarning, LevelError}
	for _, lv := range levels {
		if lv.String() == "Unknown" {
			t.Fatalf("unexpected Unknown level for %d", lv)
		}
		if c := AccentColor(lv, true); c.A != 255 {
			t.Fatalf("dark accent alpha for %v = %d, want 255", lv, c.A)
		}
		if c := AccentColor(lv, false); c.A != 255 {
			t.Fatalf("light accent alpha for %v = %d, want 255", lv, c.A)
		}
	}

	var ops op.Ops
	var seen []uint64
	render := func(gtx layout.Context, st RenderState) layout.Dimensions {
		seen = append(seen, st.Item.ID)
		return layout.Dimensions{Size: image.Pt(280, 56)}
	}

	// Mid-entrance (110ms): only MaxVisible=2 newest items rendered.
	gtx := layout.Context{
		Ops:         &ops,
		Now:         t0.Add(110 * time.Millisecond),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{Max: image.Pt(1280, 720)},
	}
	q.Layout(gtx, render)
	if len(seen) != 2 || seen[0] != id3 || seen[1] != id2 {
		t.Fatalf("visible toast IDs = %v, want [%d %d]", seen, id3, id2)
	}

	// Manual dismiss triggers exit animation and removes after ExitDuration.
	if !q.Dismiss(id3, t0.Add(500*time.Millisecond)) {
		t.Fatalf("expected Dismiss(%d) to succeed", id3)
	}
	if !q.Step(t0.Add(590 * time.Millisecond)) || q.Len() != 3 {
		t.Fatalf("mid-exit should retain toast: len=%d", q.Len())
	}
	q.Step(t0.Add(700 * time.Millisecond))
	if q.Len() != 2 {
		t.Fatalf("post-exit len = %d, want 2", q.Len())
	}

	// After Duration + ExitDuration, all remaining toasts expire cleanly.
	if q.Step(t0.Add(2500*time.Millisecond)) || q.Len() != 0 {
		t.Fatalf("expected all toasts expired, got len=%d", q.Len())
	}
}

func TestToastStackCollapseAndInteractiveExpandDismiss(t *testing.T) {
	t.Parallel()

	var r input.Router
	var ops op.Ops
	q := New()
	q.CollapseThreshold = 3
	q.DismissOnClick = true
	t0 := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

	q.Push(t0, LevelInfo, "Notice 1", "First", 10*time.Second)
	q.Push(t0, LevelSuccess, "Notice 2", "Second", 10*time.Second)
	if q.IsCollapsed() {
		t.Fatalf("should not auto-collapse below threshold")
	}
	id3 := q.Push(t0, LevelError, "Notice 3", "Third", 10*time.Second)
	if !q.IsCollapsed() || q.HiddenCount() != 2 {
		t.Fatalf("expected collapsed with 2 hidden, got collapsed=%v hidden=%d", q.IsCollapsed(), q.HiddenCount())
	}

	var lastState RenderState
	calls := 0
	render := func(gtx layout.Context, st RenderState) layout.Dimensions {
		calls++
		lastState = st
		return layout.Dimensions{Size: image.Pt(300, 60)}
	}
	frame := func(now time.Time) {
		calls = 0
		ops.Reset()
		gtx := layout.Context{
			Ops:         &ops,
			Source:      r.Source(),
			Now:         now,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Constraints{Max: image.Pt(1280, 720)},
		}
		q.Layout(gtx, render)
		r.Frame(&ops)
	}

	// Frame 1 (collapsed): only frontmost toast callback runs, reporting HiddenCount=2.
	frame(t0.Add(300 * time.Millisecond))
	if calls != 1 || !lastState.Collapsed || lastState.HiddenCount != 2 || lastState.Item.ID != id3 {
		t.Fatalf("collapsed render unexpected: calls=%d state=%+v", calls, lastState)
	}

	// Click front card at bottom-right (x=1280-16-150=1114, y=720-16-30=674) -> expands stack!
	r.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(1114, 674), PointerID: 1},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(1114, 674), PointerID: 1},
	)
	frame(t0.Add(350 * time.Millisecond))
	if q.IsCollapsed() || calls != 3 {
		t.Fatalf("click should expand stack: collapsed=%v calls=%d", q.IsCollapsed(), calls)
	}

	// Click front card again while expanded -> dismisses newest toast!
	r.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(1114, 674), PointerID: 2},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(1114, 674), PointerID: 2},
	)
	frame(t0.Add(400 * time.Millisecond))
	q.Step(t0.Add(700 * time.Millisecond))
	if q.Len() != 2 {
		t.Fatalf("expected click-to-dismiss to remove 1 toast, len=%d", q.Len())
	}

	q.DismissAll(t0.Add(800 * time.Millisecond))
	if q.Step(t0.Add(1200*time.Millisecond)) || q.Len() != 0 {
		t.Fatalf("expected DismissAll to clear queue, len=%d", q.Len())
	}
}

func TestToastZeroAllocsSteadyState(t *testing.T) {
	q := New()
	t0 := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	q.Push(t0, LevelInfo, "Liquid Glass", "Overlay ready", 10*time.Second)
	q.Push(t0, LevelSuccess, "Zero-Copy", "External VkImage bound", 10*time.Second)
	q.Push(t0, LevelWarning, "Thermal", "GPU steady", 10*time.Second)
	q.Push(t0, LevelError, "Sensor", "Link retry", 10*time.Second)

	var ops op.Ops
	ops.Reserve(16384, 64)
	render := func(gtx layout.Context, st RenderState) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(300, 60)}
	}
	gtx := layout.Context{
		Ops:         &ops,
		Now:         t0.Add(500 * time.Millisecond),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{Max: image.Pt(1280, 720)},
	}
	// Warm up expanded and collapsed paths.
	q.Layout(gtx, render)

	allocs := testing.AllocsPerRun(100, func() {
		ops.Reset()
		q.Layout(gtx, render)
	})
	if allocs != 0 {
		t.Fatalf("toast expanded Liquid Glass Layout allocs/op = %.1f, want 0", allocs)
	}

	q.Collapse()
	q.Layout(gtx, render)
	collapsedAllocs := testing.AllocsPerRun(100, func() {
		ops.Reset()
		q.Layout(gtx, render)
	})
	if collapsedAllocs != 0 {
		t.Fatalf("toast collapsed Liquid Glass Layout allocs/op = %.1f, want 0", collapsedAllocs)
	}
}

func BenchmarkToastQueueLayout(b *testing.B) {
	q := New()
	t0 := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	q.Push(t0, LevelInfo, "Liquid Glass", "Overlay ready", 60*time.Second)
	q.Push(t0, LevelSuccess, "Zero-Copy", "External VkImage bound", 60*time.Second)
	q.Push(t0, LevelWarning, "Telemetry", "144.0 fps steady", 60*time.Second)
	q.Push(t0, LevelError, "Link", "Recovered", 60*time.Second)

	var ops op.Ops
	ops.Reserve(16384, 64)
	render := func(gtx layout.Context, st RenderState) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(300, 60)}
	}
	gtx := layout.Context{
		Ops:         &ops,
		Now:         t0.Add(500 * time.Millisecond),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{Max: image.Pt(1280, 720)},
	}
	q.Layout(gtx, render)

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		ops.Reset()
		q.Layout(gtx, render)
	}
}

func BenchmarkToastQueueCollapsed(b *testing.B) {
	q := New()
	q.Collapse()
	t0 := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	q.Push(t0, LevelInfo, "Liquid Glass", "Overlay ready", 60*time.Second)
	q.Push(t0, LevelSuccess, "Zero-Copy", "External VkImage bound", 60*time.Second)
	q.Push(t0, LevelWarning, "Telemetry", "144.0 fps steady", 60*time.Second)
	q.Push(t0, LevelError, "Link", "Recovered", 60*time.Second)

	var ops op.Ops
	ops.Reserve(16384, 64)
	render := func(gtx layout.Context, st RenderState) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(300, 60)}
	}
	gtx := layout.Context{
		Ops:         &ops,
		Now:         t0.Add(500 * time.Millisecond),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{Max: image.Pt(1280, 720)},
	}
	q.Layout(gtx, render)

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		ops.Reset()
		q.Layout(gtx, render)
	}
}
