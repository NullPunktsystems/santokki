// SPDX-License-Identifier: Unlicense OR MIT

package dock

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/io/a11y"
	"github.com/NullPunktsystems/santokki/io/focus"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
)

func build4ZoneDock() *Tree {
	left := NewPane("explorer",
		Tab{ID: "files", Title: "Files", Pinned: true},
		Tab{ID: "outline", Title: "Outline", Closeable: true},
	)
	viewport := NewPane("viewport",
		Tab{ID: "cad3d", Title: "3D Viewport", Pinned: true},
		Tab{ID: "blueprint", Title: "Blueprint", Closeable: true},
	)
	console := NewPane("console",
		Tab{ID: "logs", Title: "Solver Logs", Closeable: true},
	)
	inspector := NewPane("inspector",
		Tab{ID: "props", Title: "Properties", Pinned: true},
		Tab{ID: "aero", Title: "Aero", Closeable: true},
	)
	center := NewSplit("center-split", AxisVertical, 0.72, viewport, console)
	right := NewSplit("main-split", AxisHorizontal, 0.76, center, inspector)
	root := NewSplit("root-split", AxisHorizontal, 0.20, left, right)
	return New(root)
}

func TestDockSplitTabsReorderCloseMaximizeSnapshot(t *testing.T) {
	tr := build4ZoneDock()

	// Move tab across panes.
	if !tr.MoveTab("explorer", "outline", "inspector", 0) {
		t.Fatal("MoveTab failed")
	}
	insp := tr.Find("inspector")
	if len(insp.Tabs) != 3 || insp.Tabs[0].ID != "outline" {
		t.Fatalf("unexpected inspector tabs after move: %+v", insp.Tabs)
	}

	// Pinned tab cannot be closed; closeable tab can.
	if tr.CloseTab("explorer", "files") {
		t.Fatal("pinned tab should not close")
	}
	if !tr.CloseTab("inspector", "outline") {
		t.Fatal("closeable tab should close")
	}

	// Drag divider & collapse.
	if !tr.DragDivider("root-split", 100, 1000) {
		t.Fatal("DragDivider failed")
	}
	if !tr.ToggleCollapse("console") {
		t.Fatal("ToggleCollapse failed")
	}

	// Snapshot round-trip (JSON-free).
	snap := tr.EncodeSnapshot()
	decoded, err := DecodeSnapshot(snap)
	if err != nil {
		t.Fatalf("DecodeSnapshot failed: %v\n%s", err, snap)
	}
	if decoded.EncodeSnapshot() != snap {
		t.Fatalf("snapshot round-trip mismatch:\ngot:\n%s\nwant:\n%s", decoded.EncodeSnapshot(), snap)
	}

	// Maximize & Restore.
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1440, 900)),
	}
	tr.Maximize("viewport")
	tr.Layout(gtx, nil, nil)
	if len(tr.PaneRects()) != 1 || tr.PaneRects()[0].Node.ID != "viewport" {
		t.Fatalf("expected only maximized viewport, got %+v", tr.PaneRects())
	}
	tr.Restore()
	tr.Layout(gtx, nil, nil)
	if len(tr.PaneRects()) != 4 {
		t.Fatalf("expected 4 restored panes, got %d", len(tr.PaneRects()))
	}

	// Focus & A11y hooks.
	fm := &focus.Manager{}
	fm.BeginFrame()
	tr.RegisterFocus(fm)

	var col a11y.Collector
	col.Reset()
	tr.EmitA11y(&col)
	a11yTree := col.Snapshot()
	if len(a11yTree.Nodes) < 10 {
		t.Fatalf("expected 4 panels + tabs in a11y tree, got %d", len(a11yTree.Nodes))
	}
}

func BenchmarkDockLayout4Zones(b *testing.B) {
	tr := build4ZoneDock()
	var ops op.Ops
	ops.Reserve(64*1024, 128)
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1920, 1080)),
	}
	renderBar := func(gtx layout.Context, pane *Node) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	renderBody := func(gtx layout.Context, pane *Node, activeTab Tab) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}

	// Warm up backing buffers.
	_ = tr.Layout(gtx, renderBar, renderBody)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ops.Reset()
		_ = tr.Layout(gtx, renderBar, renderBody)
	}
}
