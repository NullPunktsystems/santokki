// SPDX-License-Identifier: Unlicense OR MIT

package a11y

import (
	"encoding/json"
	"image"
	"sync"
	"testing"
)

func TestCollectorHierarchyHitTestAndExports(t *testing.T) {
	t.Parallel()

	var col Collector
	col.Begin(Node{ID: 1, Role: RoleWindow, Label: "Santokki IDE", Bounds: image.Rect(0, 0, 800, 600)})
	col.Begin(Node{ID: 2, Role: RoleToolbar, Label: "Main Toolbar", Bounds: image.Rect(0, 0, 800, 48)})
	col.Leaf(Node{ID: 3, Role: RoleButton, Label: "Run Solver", Bounds: image.Rect(16, 8, 120, 40), State: StateFocused})
	col.Leaf(Node{ID: 4, Role: RoleButton, Label: "Hidden", Bounds: image.Rect(16, 8, 120, 40), State: StateHidden})
	col.End()
	col.End()

	tree := col.Snapshot()
	if len(tree.Nodes) != 4 {
		t.Fatalf("nodes = %d, want 4", len(tree.Nodes))
	}
	if tree.FocusedID != 3 {
		t.Fatalf("FocusedID = %d, want 3", tree.FocusedID)
	}

	// Hit-test skips hidden nodes and returns deepest visible node.
	hit, ok := tree.HitTest(image.Pt(50, 20))
	if !ok || hit.ID != 3 {
		t.Fatalf("HitTest(50,20) = (%+v, %v), want ID 3", hit, ok)
	}
	hitBg, ok := tree.HitTest(image.Pt(400, 300))
	if !ok || hitBg.ID != 1 {
		t.Fatalf("HitTest(400,300) = (%+v, %v), want ID 1", hitBg, ok)
	}

	// ARIA JSON export.
	ariaJSON, err := tree.ExportARIA()
	if err != nil {
		t.Fatalf("ExportARIA: %v", err)
	}
	var roots []ARIANode
	if err := json.Unmarshal(ariaJSON, &roots); err != nil {
		t.Fatalf("unmarshal ARIA: %v", err)
	}
	if len(roots) != 1 || roots[0].Role != "application" || len(roots[0].Children) != 1 || len(roots[0].Children[0].Children) != 2 {
		t.Fatalf("unexpected ARIA tree: %s", string(ariaJSON))
	}

	// AT-SPI flat export.
	atspi := tree.ExportATSPI()
	if len(atspi) != 4 || atspi[2].Role != "push-button" || atspi[2].ParentID != 2 {
		t.Fatalf("unexpected AT-SPI export: %+v", atspi)
	}
}

func TestStoreConcurrentRace(t *testing.T) {
	t.Parallel()

	var store Store
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			var col Collector
			for i := range 100 {
				col.Reset()
				col.Begin(Node{ID: 1, Role: RoleWindow, Bounds: image.Rect(0, 0, 500, 500)})
				col.Leaf(Node{ID: NodeID(10 + id), Role: RoleButton, Bounds: image.Rect(10, 10, 100, 50), Label: "Btn"})
				col.End()
				if i%2 == 0 {
					store.Publish(col.Snapshot())
				} else {
					_, _ = store.HitTest(image.Pt(25, 25))
					_, _ = store.FindByID(1)
				}
			}
		}(g)
	}
	wg.Wait()
}

func TestCollectorZeroAllocsSteadyState(t *testing.T) {
	var col Collector
	run := func() {
		col.Reset()
		col.Begin(Node{ID: 1, Role: RoleWindow, Bounds: image.Rect(0, 0, 1920, 1080)})
		for i := range 200 {
			col.Leaf(Node{ID: NodeID(i + 2), Role: RoleButton, Bounds: image.Rect(i*8, 0, i*8+8, 32)})
		}
		col.End()
		_ = col.Snapshot()
	}
	run() // warm backing slice
	allocs := testing.AllocsPerRun(50, run)
	if allocs != 0 {
		t.Fatalf("Collector steady-state allocs/frame = %.1f, want 0", allocs)
	}
}

func BenchmarkA11yCollect500Nodes(b *testing.B) {
	var col Collector
	fill := func() {
		col.Reset()
		col.Begin(Node{ID: 1, Role: RoleWindow, Bounds: image.Rect(0, 0, 1920, 1080)})
		for i := range 499 {
			col.Leaf(Node{ID: NodeID(i + 2), Role: RoleCell, Bounds: image.Rect(0, i*2, 100, i*2+2)})
		}
		col.End()
	}
	fill()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		fill()
	}
}
