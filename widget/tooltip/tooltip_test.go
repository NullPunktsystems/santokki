// SPDX-License-Identifier: Unlicense OR MIT

package tooltip

import (
	"image"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/io/a11y"
	"github.com/NullPunktsystems/santokki/io/focus"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/liquidglass"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
)

func TestComputeRectFlipAndClamp(t *testing.T) {
	vp := image.Rect(0, 0, 800, 600)
	card := image.Pt(200, 80)

	// Anchor near top edge with PlacementTop -> flips to PlacementBottom.
	rect, side := ComputeRect(image.Rect(300, 10, 380, 40), card, vp, PlacementTop, 8, 8)
	if side != PlacementBottom {
		t.Fatalf("expected flip to PlacementBottom, got %v", side)
	}
	if rect.Min.Y != 48 || rect.Max.Y != 128 {
		t.Fatalf("unexpected bottom rect: %v", rect)
	}

	// Anchor near bottom edge with PlacementBottom -> flips to PlacementTop.
	rect, side = ComputeRect(image.Rect(300, 560, 380, 590), card, vp, PlacementBottom, 8, 8)
	if side != PlacementTop {
		t.Fatalf("expected flip to PlacementTop, got %v", side)
	}
	if rect.Max.Y != 552 {
		t.Fatalf("expected Max.Y=552, got %v", rect)
	}

	// Anchor near left edge with PlacementLeft -> flips to PlacementRight.
	rect, side = ComputeRect(image.Rect(4, 250, 44, 290), card, vp, PlacementLeft, 8, 8)
	if side != PlacementRight {
		t.Fatalf("expected flip to PlacementRight, got %v", side)
	}
	if rect.Min.X != 52 {
		t.Fatalf("expected Min.X=52, got %v", rect)
	}

	// Anchor near right corner -> flips Left and clamps Y within margin.
	rect, side = ComputeRect(image.Rect(760, 580, 796, 600), card, vp, PlacementRight, 8, 8)
	if side != PlacementLeft {
		t.Fatalf("expected flip to PlacementLeft, got %v", side)
	}
	if rect.Min.X < 8 || rect.Max.X > 792 || rect.Min.Y < 8 || rect.Max.Y > 592 {
		t.Fatalf("rect escaped viewport margin: %v", rect)
	}
}

func TestTooltipHoverDelayAndFade(t *testing.T) {
	tt := New()
	tt.Delay = 400 * time.Millisecond
	tt.FadeIn = 100 * time.Millisecond
	tt.FadeOut = 100 * time.Millisecond

	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	tt.SetHovered(true, t0)

	// Before delay expires: invisible.
	if vis, p := tt.Step(t0.Add(200 * time.Millisecond)); vis || p != 0 {
		t.Fatalf("expected invisible before delay, got vis=%v p=%v", vis, p)
	}

	// Halfway through fade-in: visible, 0 < p < 1.
	vis, p := tt.Step(t0.Add(450 * time.Millisecond))
	if !vis || p <= 0 || p >= 1 {
		t.Fatalf("expected mid fade-in, got vis=%v p=%v", vis, p)
	}

	// After fade-in completes: visible, p == 1.
	vis, p = tt.Step(t0.Add(600 * time.Millisecond))
	if !vis || p != 1 {
		t.Fatalf("expected steady visible p=1, got vis=%v p=%v", vis, p)
	}

	// Leave hover -> fades out smoothly.
	leaveAt := t0.Add(700 * time.Millisecond)
	tt.SetHovered(false, leaveAt)
	vis, p = tt.Step(leaveAt.Add(40 * time.Millisecond))
	if !vis || p <= 0 || p >= 1 {
		t.Fatalf("expected mid fade-out, got vis=%v p=%v", vis, p)
	}

	// After fade-out completes: invisible.
	vis, p = tt.Step(leaveAt.Add(120 * time.Millisecond))
	if vis || p != 0 {
		t.Fatalf("expected invisible after fade-out, got vis=%v p=%v", vis, p)
	}

	// Instant hide.
	tt.SetHovered(true, t0)
	_, _ = tt.Step(t0.Add(600 * time.Millisecond))
	tt.Hide()
	if vis, _ := tt.Step(t0.Add(600 * time.Millisecond)); vis {
		t.Fatal("expected Hide() to dismiss immediately")
	}
}

func TestPopoverKeyFocusAndA11y(t *testing.T) {
	pop := NewPopover()
	anchor := image.Rect(680, 520, 760, 550)
	pop.OpenAt(anchor)

	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(800, 600)),
	}
	dims := pop.Layout(gtx, image.Pt(240, 140), func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	})
	if dims.Size != image.Pt(240, 140) {
		t.Fatalf("unexpected dims: %v", dims.Size)
	}
	if pop.LastPlacement() != PlacementTop {
		t.Fatalf("expected bottom-edge popover to flip to PlacementTop, got %v", pop.LastPlacement())
	}
	r := pop.LastRect()
	if r.Min.X < 8 || r.Max.X > 792 || r.Min.Y < 8 || r.Max.Y > 592 {
		t.Fatalf("popover rect escaped viewport margin: %v", r)
	}

	fm := &focus.Manager{}
	fm.BeginFrame()
	pop.RegisterFocus(fm)
	if fm.Focused() == nil {
		t.Fatal("expected popover to hold focus")
	}

	var col a11y.Collector
	col.Reset()
	pop.EmitA11y(&col, "Inspector Popover")
	snap := col.Snapshot()
	if len(snap.Nodes) != 1 || snap.Nodes[0].Role != a11y.RoleDialog || !snap.Nodes[0].State.Has(a11y.StateModal) {
		t.Fatalf("unexpected a11y nodes: %+v", snap.Nodes)
	}

	if !pop.HandleKey(key.Event{Name: key.NameEscape, State: key.Press}) || pop.Open {
		t.Fatal("expected Escape to close popover")
	}
}

func TestTooltipAndPopoverZeroAlloc(t *testing.T) {
	tt := New()
	tt.GlassStyle = liquidglass.StyleDarkObsidian
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	tt.SetHovered(true, t0)

	var ops op.Ops
	ops.Reserve(64*1024, 128)
	gtx := layout.Context{
		Ops:         &ops,
		Now:         t0.Add(time.Second),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1280, 720)),
	}
	anchor := image.Rect(500, 300, 580, 332)
	cardSize := image.Pt(180, 36)
	renderTip := func(gtx layout.Context, progress float32) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	// Warm up ops buffer.
	_ = tt.Layout(gtx, anchor, cardSize, renderTip)

	allocs := testing.AllocsPerRun(50, func() {
		ops.Reset()
		_ = tt.Layout(gtx, anchor, cardSize, renderTip)
	})
	if allocs != 0 {
		t.Fatalf("expected 0 allocs/op for Tooltip.Layout, got %v", allocs)
	}

	pop := NewPopover()
	pop.OpenAt(anchor)
	renderPop := func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	_ = pop.Layout(gtx, image.Pt(260, 160), renderPop)
	allocs = testing.AllocsPerRun(50, func() {
		ops.Reset()
		_ = pop.Layout(gtx, image.Pt(260, 160), renderPop)
	})
	if allocs != 0 {
		t.Fatalf("expected 0 allocs/op for Popover.Layout, got %v", allocs)
	}
}

func BenchmarkComputeRect(b *testing.B) {
	anchor := image.Rect(700, 520, 760, 550)
	card := image.Pt(220, 96)
	vp := image.Rect(0, 0, 1280, 720)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, _ = ComputeRect(anchor, card, vp, PlacementBottom, 8, 8)
	}
}

func BenchmarkTooltipLayout(b *testing.B) {
	tt := New()
	tt.GlassStyle = liquidglass.StyleDarkObsidian
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	tt.SetHovered(true, t0)

	var ops op.Ops
	ops.Reserve(64*1024, 128)
	gtx := layout.Context{
		Ops:         &ops,
		Now:         t0.Add(time.Second),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1280, 720)),
	}
	anchor := image.Rect(500, 300, 580, 332)
	cardSize := image.Pt(180, 36)
	renderTip := func(gtx layout.Context, progress float32) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	_ = tt.Layout(gtx, anchor, cardSize, renderTip)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ops.Reset()
		_ = tt.Layout(gtx, anchor, cardSize, renderTip)
	}
}

func BenchmarkPopoverLayout(b *testing.B) {
	pop := NewPopover()
	pop.GlassStyle = liquidglass.StyleDarkObsidian
	pop.OpenAt(image.Rect(500, 300, 580, 332))

	var ops op.Ops
	ops.Reserve(64*1024, 128)
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1280, 720)),
	}
	cardSize := image.Pt(260, 160)
	renderPop := func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	_ = pop.Layout(gtx, cardSize, renderPop)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ops.Reset()
		_ = pop.Layout(gtx, cardSize, renderPop)
	}
}
