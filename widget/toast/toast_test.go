// SPDX-License-Identifier: Unlicense OR MIT

package toast

import (
	"image"
	"testing"
	"time"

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

func TestToastZeroAllocsSteadyState(t *testing.T) {
	q := New()
	t0 := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	q.Push(t0, LevelInfo, "Liquid Glass", "Overlay ready", 10*time.Second)
	q.Push(t0, LevelSuccess, "Zero-Copy", "External VkImage bound", 10*time.Second)

	var ops op.Ops
	ops.Reserve(4096, 16)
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

	allocs := testing.AllocsPerRun(100, func() {
		ops.Reset()
		q.Layout(gtx, render)
	})
	if allocs != 0 {
		t.Fatalf("toast steady-state Layout allocs/op = %.1f, want 0", allocs)
	}
}

func BenchmarkToastQueueLayout(b *testing.B) {
	q := New()
	t0 := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	q.Push(t0, LevelInfo, "Liquid Glass", "Overlay ready", 60*time.Second)
	q.Push(t0, LevelSuccess, "Zero-Copy", "External VkImage bound", 60*time.Second)
	q.Push(t0, LevelWarning, "Telemetry", "144.0 fps steady", 60*time.Second)

	var ops op.Ops
	ops.Reserve(4096, 16)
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
