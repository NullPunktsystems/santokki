// SPDX-License-Identifier: Apache-2.0

package datagrid

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
)

func TestDataGrid100kVirtualizationSortResizeNavAndMomentum(t *testing.T) {
	t.Parallel()

	cols := []Column{
		{ID: "id", Title: "ID", Width: 80, MinWidth: 50, Sortable: true, Resizable: true},
		{ID: "part", Title: "Part", Width: 200, MinWidth: 80, Sortable: true, Resizable: true},
		{ID: "mass", Title: "Mass (g)", Width: 120, MinWidth: 60, Sortable: true, Resizable: true},
	}
	g := New(cols, 100_000)

	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{Max: image.Pt(800, 600)},
	}

	renderedRows := 0
	g.Layout(gtx,
		func(gtx layout.Context, col int, c Column, dir SortDir) layout.Dimensions {
			return layout.Dimensions{Size: gtx.Constraints.Max}
		},
		func(gtx layout.Context, row, col int, selected bool) layout.Dimensions {
			if col == 0 {
				renderedRows++
			}
			return layout.Dimensions{Size: gtx.Constraints.Max}
		},
	)

	// 568px body / 28px row = ~21-22 visible rows out of 100,000!
	if renderedRows < 18 || renderedRows > 25 {
		t.Fatalf("expected O(visible) ~21 rendered rows out of 100k, got %d", renderedRows)
	}

	// Sort cycling: None -> Asc -> Desc -> None.
	if col, dir := g.ToggleSort(1); col != 1 || dir != SortAsc || !g.SortChanged() {
		t.Fatalf("ToggleSort #1 = (%d, %v)", col, dir)
	}
	if col, dir := g.ToggleSort(1); col != 1 || dir != SortDesc {
		t.Fatalf("ToggleSort #2 = (%d, %v)", col, dir)
	}
	if col, dir := g.ToggleSort(1); col != -1 || dir != SortNone {
		t.Fatalf("ToggleSort #3 = (%d, %v)", col, dir)
	}

	// Column resize clamps to MinWidth.
	if w := g.ResizeColumn(0, -100); w != 50 {
		t.Fatalf("ResizeColumn clamped = %v, want 50", w)
	}

	// Keyboard navigation: End jumps to row 99,999 and scrolls into view!
	if !g.HandleKey(key.Event{Name: key.NameEnd, State: key.Press}) {
		t.Fatalf("expected End key handled")
	}
	if g.SelectedRow != 99_999 || g.ScrollY <= 2_700_000 {
		t.Fatalf("End nav: SelectedRow=%d ScrollY=%.1f", g.SelectedRow, g.ScrollY)
	}
	if !g.HandleKey(key.Event{Name: key.NameReturn, State: key.Press}) {
		t.Fatalf("expected Return key handled")
	}
	if actRow, ok := g.Activated(); !ok || actRow != 99_999 {
		t.Fatalf("Activated() = (%d, %v), want (99999, true)", actRow, ok)
	}
	if !g.HandleKey(key.Event{Name: key.NameHome, State: key.Press}) || g.SelectedRow != 0 || g.ScrollY != 0 {
		t.Fatalf("Home nav: SelectedRow=%d ScrollY=%.1f", g.SelectedRow, g.ScrollY)
	}

	// Smooth momentum scrolling decays monotonically.
	g.VelocityY = 2000
	if !g.StepMomentum(0.016) || g.ScrollY <= 0 || g.VelocityY >= 2000 {
		t.Fatalf("momentum step unexpected: ScrollY=%.1f Vel=%.1f", g.ScrollY, g.VelocityY)
	}
}

func TestDataGridInteractiveHeaderSortRowSelectAndWheelScroll(t *testing.T) {
	t.Parallel()

	var r input.Router
	var ops op.Ops
	cols := []Column{
		{ID: "id", Title: "ID", Width: 100, Sortable: true},
		{ID: "name", Title: "Name", Width: 200, Sortable: true},
		{ID: "val", Title: "Value", Width: 150, Sortable: true},
	}
	g := New(cols, 100_000)
	hdr := func(gtx layout.Context, col int, c Column, dir SortDir) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	cell := func(gtx layout.Context, row, col int, selected bool) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}

	frame := func() {
		ops.Reset()
		gtx := layout.Context{
			Ops:         &ops,
			Source:      r.Source(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Constraints{Max: image.Pt(800, 600)},
		}
		g.Layout(gtx, hdr, cell)
		r.Frame(&ops)
	}

	// Frame 1 registers header (Y=[0..32)) and body (Y=[32..600)) hit areas.
	frame()

	// Click column 1 header (X=150, Y=16) -> SortCol=1, SortAsc.
	r.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(150, 16), PointerID: 1},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(150, 16), PointerID: 1},
	)
	frame()
	if g.SortCol != 1 || g.SortDir != SortAsc {
		t.Fatalf("header click sort = (%d, %v), want (1, Asc)", g.SortCol, g.SortDir)
	}

	// Click row 3 in body (hdrH=32, rowH=28 -> row 3 is Y=[116..144), center Y=130).
	r.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(150, 130), PointerID: 2},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(150, 130), PointerID: 2},
	)
	frame()
	if g.SelectedRow != 3 || !g.SelectionChanged() {
		t.Fatalf("body click SelectedRow = %d, want 3", g.SelectedRow)
	}

	// Wheel scroll down by 2800px (100 rows) over body.
	r.Queue(pointer.Event{
		Kind:     pointer.Scroll,
		Source:   pointer.Mouse,
		Position: f32.Pt(150, 200),
		Scroll:   f32.Pt(0, 2800),
	})
	frame()
	if g.ScrollY != 2800 {
		t.Fatalf("wheel scroll ScrollY = %.1f, want 2800.0", g.ScrollY)
	}

	// Keyboard DownArrow via focused router moves selection from row 3 -> 4.
	r.Queue(key.Event{Name: key.NameDownArrow, State: key.Press})
	frame()
	if g.SelectedRow != 4 {
		t.Fatalf("keyboard DownArrow SelectedRow = %d, want 4", g.SelectedRow)
	}
}

func TestDataGrid100kZeroAllocsSteadyState(t *testing.T) {
	cols := []Column{
		{ID: "id", Title: "ID", Width: 80, Sortable: true},
		{ID: "part", Title: "Part", Width: 240, Sortable: true},
		{ID: "mass", Title: "Mass", Width: 120, Sortable: true},
		{ID: "cost", Title: "Cost", Width: 120, Sortable: true},
	}
	g := New(cols, 100_000)
	g.SelectedRow = 50_005
	g.SortCol = 1
	g.SortDir = SortAsc
	g.ScrollY = 50_000 * 28

	var ops op.Ops
	ops.Reserve(64*1024, 64)
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{Max: image.Pt(1280, 720)},
	}
	hdr := func(gtx layout.Context, col int, c Column, dir SortDir) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	cell := func(gtx layout.Context, row, col int, selected bool) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	g.Layout(gtx, hdr, cell)

	allocs := testing.AllocsPerRun(100, func() {
		ops.Reset()
		g.Layout(gtx, hdr, cell)
	})
	if allocs != 0 {
		t.Fatalf("datagrid 100k steady-state Layout allocs/op = %.1f, want 0", allocs)
	}
}

func BenchmarkDataGrid100kRows(b *testing.B) {
	cols := []Column{
		{ID: "id", Title: "ID", Width: 80, Sortable: true},
		{ID: "part", Title: "Part", Width: 240, Sortable: true},
		{ID: "mass", Title: "Mass", Width: 120, Sortable: true},
		{ID: "cost", Title: "Cost", Width: 120, Sortable: true},
	}
	g := New(cols, 100_000)
	g.SelectedRow = 50_005
	g.SortCol = 1
	g.SortDir = SortAsc
	var ops op.Ops
	ops.Reserve(64*1024, 64)
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{Max: image.Pt(1280, 720)},
	}
	hdr := func(gtx layout.Context, col int, c Column, dir SortDir) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	cell := func(gtx layout.Context, row, col int, selected bool) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}

	// Warm ops buffer.
	g.Layout(gtx, hdr, cell)

	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		ops.Reset()
		g.ScrollY = float32((i * 13) % 2_000_000)
		g.Layout(gtx, hdr, cell)
	}
}
