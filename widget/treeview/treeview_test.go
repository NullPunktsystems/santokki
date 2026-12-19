// SPDX-License-Identifier: Unlicense OR MIT

package treeview

import (
	"fmt"
	"image"
	"strings"
	"testing"

	"github.com/NullPunktsystems/santokki/io/a11y"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
)

func build50kNodes() []Node {
	// 500 top-level assemblies x 100 parts each = 50,500 nodes in pre-order.
	nodes := make([]Node, 0, 50500)
	for g := 0; g < 500; g++ {
		parentIdx := len(nodes)
		nodes = append(nodes, Node{
			ID:       fmt.Sprintf("asm.%03d", g),
			Label:    fmt.Sprintf("Assembly %03d", g),
			Parent:   -1,
			Depth:    0,
			HasKids:  true,
			Expanded: g < 10, // first 10 expanded, rest collapsed
		})
		for c := 0; c < 100; c++ {
			nodes = append(nodes, Node{
				ID:     fmt.Sprintf("asm.%03d.part.%02d", g, c),
				Label:  fmt.Sprintf("Part %03d-%02d", g, c),
				Parent: parentIdx,
				Depth:  1,
			})
		}
	}
	return nodes
}

func TestTreeViewExpandCollapseKeyboardMultiSelectFilter(t *testing.T) {
	nodes := []Node{
		{ID: "root", Label: "Aircraft", Parent: -1, Depth: 0, HasKids: true, Expanded: true},
		{ID: "wing", Label: "Main Wing", Parent: 0, Depth: 1, HasKids: true, Expanded: false},
		{ID: "spar", Label: "Carbon Spar", Parent: 1, Depth: 2},
		{ID: "fuse", Label: "Fuselage", Parent: 0, Depth: 1},
	}
	tr := New(nodes)
	if tr.VisibleCount() != 3 {
		t.Fatalf("expected 3 visible rows (spar collapsed), got %d", tr.VisibleCount())
	}

	// Down to Main Wing, Right expands it -> 4 visible rows.
	tr.HandleKey(key.Event{Name: key.NameDownArrow, State: key.Press})
	tr.HandleKey(key.Event{Name: key.NameRightArrow, State: key.Press})
	if tr.VisibleCount() != 4 {
		t.Fatalf("expected 4 visible rows after Right expand, got %d", tr.VisibleCount())
	}

	// Shift+Down multi-selects Main Wing + Carbon Spar.
	tr.HandleKey(key.Event{Name: key.NameDownArrow, Modifiers: key.ModShift, State: key.Press})
	if !tr.Nodes[1].Selected || !tr.Nodes[2].Selected {
		t.Fatal("expected Shift+Down to select range [1..2]")
	}

	// Left on leaf Carbon Spar jumps to parent Main Wing; Left again collapses it.
	tr.HandleKey(key.Event{Name: key.NameLeftArrow, State: key.Press})
	if tr.FocusedVis != 1 {
		t.Fatalf("expected Left on leaf to jump to parent vis 1, got %d", tr.FocusedVis)
	}
	tr.HandleKey(key.Event{Name: key.NameLeftArrow, State: key.Press})
	if tr.VisibleCount() != 3 {
		t.Fatalf("expected 3 visible rows after Left collapse, got %d", tr.VisibleCount())
	}

	// Filter predicate finds Carbon Spar directly.
	tr.SetFilter(func(n Node) bool { return strings.Contains(n.Label, "Spar") })
	if tr.VisibleCount() != 1 {
		t.Fatalf("expected 1 filtered row, got %d", tr.VisibleCount())
	}
	tr.SetFilter(nil)

	// A11y emission.
	var col a11y.Collector
	col.Reset()
	tr.EmitA11y(&col, image.Rect(0, 0, 300, 400), unit.Metric{PxPerDp: 1, PxPerSp: 1})
	if len(col.Snapshot().Nodes) != 4 {
		t.Fatalf("expected list + 3 visible items, got %d", len(col.Snapshot().Nodes))
	}
}

func BenchmarkTreeView50kNodes(b *testing.B) {
	tr := New(build50kNodes())
	tr.ScrollY = 4800 // mid-tree virtualized scroll

	var ops op.Ops
	ops.Reserve(64*1024, 128)
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(360, 720)),
	}
	renderRow := func(gtx layout.Context, node Node, focused bool, indentPx int) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}

	// Warm up backing buffers.
	_ = tr.Layout(gtx, renderRow)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ops.Reset()
		_ = tr.Layout(gtx, renderRow)
	}
}
