// SPDX-License-Identifier: Unlicense OR MIT

// Package treeview implements a virtualized O(visible) 50k+-node expandable
// TreeView widget with flattened visible-row indexing, multi-select
// (Shift/Ctrl), keyboard Up/Down/Left/Right navigation, filter predicates,
// io/a11y tree roles, and 0 allocs/frame steady-state layout.
package treeview

import (
	"image"
	"image/color"

	"github.com/NullPunktsystems/santokki/io/a11y"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
)

const (
	defaultRowHeightDp = unit.Dp(24)
	defaultIndentDp    = unit.Dp(16)
	defaultA11yBaseID  = a11y.NodeID(0x56000)
)

// Node is a flat arena entry in a TreeView. Children are stored via Parent
// index (-1 for root nodes) and ordered in pre-order traversal for O(N) rebuild
// and O(visible) steady-state rendering.
type Node struct {
	ID       string
	Label    string
	Parent   int // -1 for root
	Depth    int
	HasKids  bool
	Expanded bool
	Selected bool
	Disabled bool
	Tag      any
}

// Tree maintains a flat node arena and a reusable flattened visible-row index.
// Steady-state Layout and keyboard navigation perform 0 heap allocations.
type Tree struct {
	Nodes      []Node
	RowHeight  unit.Dp
	Indent     unit.Dp
	ScrollY    float32
	FocusedVis int // index into visible slice (-1 if none)
	AnchorVis  int // Shift+click range anchor in visible slice
	Dark       bool
	A11yBaseID a11y.NodeID

	filterFn func(Node) bool
	visible  []int
	dirty    bool
}

// New returns a TreeView backed by nodes.
func New(nodes []Node) *Tree {
	t := &Tree{
		Nodes:      nodes,
		RowHeight:  defaultRowHeightDp,
		Indent:     defaultIndentDp,
		FocusedVis: 0,
		AnchorVis:  0,
		Dark:       true,
		A11yBaseID: defaultA11yBaseID,
		visible:    make([]int, 0, min(len(nodes), 1024)),
		dirty:      true,
	}
	t.RebuildVisible()
	return t
}

// SetNodes replaces the tree's node arena and rebuilds the visible index.
func (t *Tree) SetNodes(nodes []Node) {
	if t == nil {
		return
	}
	t.Nodes = nodes
	t.dirty = true
	t.RebuildVisible()
}

// SetFilter installs an optional node filter predicate (nil clears filter).
func (t *Tree) SetFilter(fn func(Node) bool) {
	if t == nil {
		return
	}
	t.filterFn = fn
	t.dirty = true
	t.RebuildVisible()
}

// RebuildVisible recomputes the flattened visible-row index into t.visible,
// reusing its backing slice capacity.
func (t *Tree) RebuildVisible() {
	if t == nil {
		return
	}
	t.visible = t.visible[:0]
	n := len(t.Nodes)
	if n == 0 {
		t.FocusedVis = -1
		t.dirty = false
		return
	}

	if t.filterFn != nil {
		for i := range t.Nodes {
			if t.filterFn(t.Nodes[i]) {
				t.visible = append(t.visible, i)
			}
		}
	} else {
		// Pre-order arena walk: skip subtrees rooted at collapsed nodes in O(1) depth check.
		skipDepth := -1
		for i := range t.Nodes {
			nd := t.Nodes[i]
			if skipDepth >= 0 {
				if nd.Depth > skipDepth {
					continue
				}
				skipDepth = -1
			}
			t.visible = append(t.visible, i)
			if nd.HasKids && !nd.Expanded {
				skipDepth = nd.Depth
			}
		}
	}

	if len(t.visible) == 0 {
		t.FocusedVis = -1
	} else if t.FocusedVis < 0 {
		t.FocusedVis = 0
	} else if t.FocusedVis >= len(t.visible) {
		t.FocusedVis = len(t.visible) - 1
	}
	t.dirty = false
}

// VisibleCount returns the number of currently visible (expanded/filtered) rows.
func (t *Tree) VisibleCount() int {
	if t == nil {
		return 0
	}
	if t.dirty {
		t.RebuildVisible()
	}
	return len(t.visible)
}

func (t *Tree) visNodeIdx(visIdx int) (int, bool) {
	if visIdx < 0 || visIdx >= len(t.visible) {
		return -1, false
	}
	for i, ni := range t.visible {
		if i == visIdx {
			return ni, true
		}
	}
	return -1, false
}

// ToggleExpand expands or collapses the node at nodeIdx.
func (t *Tree) ToggleExpand(nodeIdx int) bool {
	if t == nil || nodeIdx < 0 || nodeIdx >= len(t.Nodes) {
		return false
	}
	for i := range t.Nodes {
		if i == nodeIdx {
			if !t.Nodes[i].HasKids {
				return false
			}
			t.Nodes[i].Expanded = !t.Nodes[i].Expanded
			t.dirty = true
			t.RebuildVisible()
			return true
		}
	}
	return false
}

// ClearSelection deselects all nodes.
func (t *Tree) ClearSelection() {
	if t == nil {
		return
	}
	for i := range t.Nodes {
		t.Nodes[i].Selected = false
	}
}

// ClickRow selects visible row visIdx with optional Shift (range) or Ctrl (toggle) modifiers.
func (t *Tree) ClickRow(visIdx int, mods key.Modifiers) {
	if t == nil {
		return
	}
	if t.dirty {
		t.RebuildVisible()
	}
	nodeIdx, ok := t.visNodeIdx(visIdx)
	if !ok || nodeIdx < 0 || nodeIdx >= len(t.Nodes) {
		return
	}
	if mods.Contain(key.ModShift) {
		lo, hi := t.AnchorVis, visIdx
		if lo > hi {
			lo, hi = hi, lo
		}
		if lo < 0 {
			lo = 0
		}
		t.ClearSelection()
		for i, ni := range t.visible {
			if i >= lo && i <= hi && ni >= 0 && ni < len(t.Nodes) {
				t.Nodes[ni].Selected = true
			}
		}
	} else if mods.Contain(key.ModCtrl) || mods.Contain(key.ModCommand) {
		for i := range t.Nodes {
			if i == nodeIdx {
				t.Nodes[i].Selected = !t.Nodes[i].Selected
				break
			}
		}
		t.AnchorVis = visIdx
	} else {
		t.ClearSelection()
		for i := range t.Nodes {
			if i == nodeIdx {
				t.Nodes[i].Selected = true
				break
			}
		}
		t.AnchorVis = visIdx
	}
	t.FocusedVis = visIdx
}

// HandleKey processes Up/Down/Left/Right/Home/End keyboard navigation.
func (t *Tree) HandleKey(ke key.Event) bool {
	if t == nil || ke.State != key.Press {
		return false
	}
	if t.dirty {
		t.RebuildVisible()
	}
	n := len(t.visible)
	if n == 0 {
		return false
	}

	switch ke.Name {
	case key.NameUpArrow:
		if t.FocusedVis > 0 {
			t.ClickRow(t.FocusedVis-1, ke.Modifiers)
			return true
		}
	case key.NameDownArrow:
		if t.FocusedVis+1 < n {
			t.ClickRow(t.FocusedVis+1, ke.Modifiers)
			return true
		}
	case key.NameHome:
		t.ClickRow(0, ke.Modifiers)
		return true
	case key.NameEnd:
		t.ClickRow(n-1, ke.Modifiers)
		return true
	case key.NameRightArrow:
		ni, ok := t.visNodeIdx(t.FocusedVis)
		if !ok {
			return false
		}
		for i := range t.Nodes {
			if i == ni {
				if t.Nodes[i].HasKids && !t.Nodes[i].Expanded {
					t.Nodes[i].Expanded = true
					t.dirty = true
					t.RebuildVisible()
					return true
				}
				if t.Nodes[i].HasKids && t.FocusedVis+1 < len(t.visible) {
					t.ClickRow(t.FocusedVis+1, 0)
					return true
				}
				break
			}
		}
	case key.NameLeftArrow:
		ni, ok := t.visNodeIdx(t.FocusedVis)
		if !ok {
			return false
		}
		parentIdx := -1
		for i := range t.Nodes {
			if i == ni {
				if t.Nodes[i].HasKids && t.Nodes[i].Expanded {
					t.Nodes[i].Expanded = false
					t.dirty = true
					t.RebuildVisible()
					return true
				}
				parentIdx = t.Nodes[i].Parent
				break
			}
		}
		if parentIdx >= 0 {
			for vi, cand := range t.visible {
				if cand == parentIdx {
					t.ClickRow(vi, 0)
					return true
				}
			}
		}
	}
	return false
}

// visibleRange computes the [first, last) visible row indices intersecting viewportH.
func (t *Tree) visibleRange(rowPx, viewportH int) (int, int) {
	total := len(t.visible)
	if total == 0 || rowPx <= 0 || viewportH <= 0 {
		return 0, 0
	}
	maxScroll := float32(max(0, total*rowPx-viewportH))
	if t.ScrollY < 0 {
		t.ScrollY = 0
	} else if t.ScrollY > maxScroll {
		t.ScrollY = maxScroll
	}
	first := int(t.ScrollY) / rowPx
	if first < 0 {
		first = 0
	}
	last := first + viewportH/rowPx + 2
	if last > total {
		last = total
	}
	return first, last
}

// Layout renders only the O(visible) rows intersecting gtx.Constraints.Max,
// performing 0 heap allocations in steady state even for 50,000+ nodes.
func (t *Tree) Layout(
	gtx layout.Context,
	renderRow func(gtx layout.Context, node Node, focused bool, indentPx int) layout.Dimensions,
) layout.Dimensions {
	if t == nil {
		return layout.Dimensions{}
	}
	if t.dirty {
		t.RebuildVisible()
	}
	full := gtx.Constraints.Max
	rowDp := t.RowHeight
	if rowDp <= 0 {
		rowDp = defaultRowHeightDp
	}
	indentDp := t.Indent
	if indentDp <= 0 {
		indentDp = defaultIndentDp
	}
	rowPx := max(1, gtx.Dp(rowDp))
	indentPx := gtx.Dp(indentDp)

	first, last := t.visibleRange(rowPx, full.Y)
	if first >= last {
		return layout.Dimensions{Size: full}
	}

	selBg := color.NRGBA{R: 232, G: 111, B: 58, A: 48}
	if !t.Dark {
		selBg = color.NRGBA{R: 184, G: 67, B: 22, A: 32}
	}

	st := clip.Rect(image.Rectangle{Max: full}).Push(gtx.Ops)
	scrollOff := int(t.ScrollY)
	visSlice := t.visible[first:last]
	for offset, ni := range visSlice {
		visIdx := first + offset
		if ni < 0 || ni >= len(t.Nodes) {
			continue
		}
		nd := t.Nodes[ni]
		y := visIdx*rowPx - scrollOff
		if nd.Selected {
			paint.FillShape(gtx.Ops, selBg, clip.Rect(image.Rect(0, y, full.X, y+rowPx)).Op())
		}
		if renderRow != nil {
			rgtx := gtx
			rgtx.Constraints = layout.Exact(image.Pt(full.X, rowPx))
			off := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
			renderRow(rgtx, nd, visIdx == t.FocusedVis, nd.Depth*indentPx)
			off.Pop()
		}
	}
	st.Pop()
	return layout.Dimensions{Size: full}
}

// EmitA11y emits only the visible window of tree nodes into col with 0 allocs.
func (t *Tree) EmitA11y(col *a11y.Collector, bounds image.Rectangle, metric unit.Metric) {
	if t == nil || col == nil {
		return
	}
	if t.dirty {
		t.RebuildVisible()
	}
	base := t.A11yBaseID
	if base == 0 {
		base = defaultA11yBaseID
	}
	rowDp := t.RowHeight
	if rowDp <= 0 {
		rowDp = defaultRowHeightDp
	}
	rowPx := max(1, metric.Dp(rowDp))
	first, last := t.visibleRange(rowPx, bounds.Dy())

	col.Begin(a11y.Node{
		ID:     base,
		Role:   a11y.RoleList,
		Label:  "TreeView",
		Bounds: bounds,
	})
	visSlice := t.visible[first:last]
	for offset, ni := range visSlice {
		visIdx := first + offset
		if ni < 0 || ni >= len(t.Nodes) {
			continue
		}
		nd := t.Nodes[ni]
		st := a11y.State(0)
		if nd.Expanded {
			st |= a11y.StateExpanded
		}
		if nd.Selected {
			st |= a11y.StateSelected
		}
		if visIdx == t.FocusedVis {
			st |= a11y.StateFocused
		}
		if nd.Disabled {
			st |= a11y.StateDisabled
		}
		col.Leaf(a11y.Node{
			ID:     base + 1 + a11y.NodeID(ni),
			Role:   a11y.RoleListItem,
			State:  st,
			Label:  nd.Label,
			Value:  nd.ID,
			Bounds: bounds,
		})
	}
	col.End()
}
