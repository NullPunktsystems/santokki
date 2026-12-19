// SPDX-License-Identifier: Unlicense OR MIT

package datagrid

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/io/key"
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
	if col, dir := g.ToggleSort(1); col != 1 || dir != SortAsc {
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
	if !g.HandleKey(key.Event{Name: key.NameHome, State: key.Press}) || g.SelectedRow != 0 || g.ScrollY != 0 {
		t.Fatalf("Home nav: SelectedRow=%d ScrollY=%.1f", g.SelectedRow, g.ScrollY)
	}

	// Smooth momentum scrolling decays monotonically.
	g.VelocityY = 2000
	if !g.StepMomentum(0.016) || g.ScrollY <= 0 || g.VelocityY >= 2000 {
		t.Fatalf("momentum step unexpected: ScrollY=%.1f Vel=%.1f", g.ScrollY, g.VelocityY)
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
	var ops op.Ops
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
