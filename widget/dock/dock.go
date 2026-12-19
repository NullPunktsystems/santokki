// SPDX-License-Identifier: Unlicense OR MIT

// Package dock implements a zero-allocation native multi-zone resizable tabbed
// docking system built on a recursive binary split tree. It supports tabbed
// pane groups, tab drag/reorder, closeable/pinned tabs, pane collapse and
// maximize, draggable dividers, JSON-free layout snapshots, io/focus, and
// io/a11y semantic tree emission.
package dock

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strconv"
	"strings"

	"github.com/NullPunktsystems/santokki/io/a11y"
	"github.com/NullPunktsystems/santokki/io/focus"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
)

const (
	defaultDividerDp   = unit.Dp(4)
	defaultTabBarDp    = unit.Dp(32)
	defaultMinPaneDp   = unit.Dp(96)
	defaultCollapsedDp = unit.Dp(32)
	defaultA11yBaseID  = a11y.NodeID(0x54000)
)

// Axis defines the split orientation of an internal dock node.
type Axis uint8

const (
	AxisHorizontal Axis = iota // Left | Right
	AxisVertical               // Top / Bottom
)

// String returns "horizontal" or "vertical".
func (a Axis) String() string {
	if a == AxisVertical {
		return "vertical"
	}
	return "horizontal"
}

// Tab describes a single dockable view inside a tabbed pane group.
type Tab struct {
	ID        string
	Title     string
	Closeable bool
	Pinned    bool
}

// Node is either a binary split (IsSplit == true) or a tabbed leaf pane.
type Node struct {
	ID        string
	IsSplit   bool
	Axis      Axis
	Ratio     float32
	First     *Node
	Second    *Node
	Tabs      []Tab
	ActiveTab int
	Collapsed bool

	tag struct{}
}

// NewPane creates a tabbed leaf pane node.
func NewPane(id string, tabs ...Tab) *Node {
	return &Node{
		ID:    id,
		Ratio: 0.5,
		Tabs:  tabs,
	}
}

// NewSplit creates a binary split node dividing first and second along axis.
func NewSplit(id string, axis Axis, ratio float32, first, second *Node) *Node {
	return &Node{
		ID:      id,
		IsSplit: true,
		Axis:    axis,
		Ratio:   clampRatio(ratio),
		First:   first,
		Second:  second,
	}
}

// PaneRect records the computed viewport rectangle of a rendered leaf pane.
type PaneRect struct {
	Node *Node
	Rect image.Rectangle
}

// Tree manages the root dock layout, maximized pane state, and reusable
// per-frame geometry buffers for 0 allocs/frame steady-state Layout.
type Tree struct {
	Root         *Node
	MaximizedID  string
	Dark         bool
	DividerSize  unit.Dp
	TabBarHeight unit.Dp
	MinPaneSize  unit.Dp
	A11yBaseID   a11y.NodeID

	// Reusable per-frame geometry buffer (0 allocs steady-state).
	paneRects []PaneRect
}

// New returns a Tree rooted at root with industrial CAD defaults.
func New(root *Node) *Tree {
	return &Tree{
		Root:         root,
		Dark:         true,
		DividerSize:  defaultDividerDp,
		TabBarHeight: defaultTabBarDp,
		MinPaneSize:  defaultMinPaneDp,
		A11yBaseID:   defaultA11yBaseID,
		paneRects:    make([]PaneRect, 0, 8),
	}
}

func clampRatio(r float32) float32 {
	if math.IsNaN(float64(r)) || math.IsInf(float64(r), 0) {
		return 0.5
	}
	if r < 0.05 {
		return 0.05
	}
	if r > 0.95 {
		return 0.95
	}
	return r
}

// Find locates a node by ID in the split tree.
func (t *Tree) Find(id string) *Node {
	if t == nil || t.Root == nil || id == "" {
		return nil
	}
	return findNode(t.Root, id)
}

func findNode(n *Node, id string) *Node {
	if n == nil {
		return nil
	}
	if n.ID == id {
		return n
	}
	if found := findNode(n.First, id); found != nil {
		return found
	}
	return findNode(n.Second, id)
}

// Maximize expands the pane with paneID to fill the entire dock viewport.
func (t *Tree) Maximize(paneID string) bool {
	if t == nil || t.Find(paneID) == nil {
		return false
	}
	t.MaximizedID = paneID
	return true
}

// Restore exits maximized mode and restores the full split tree.
func (t *Tree) Restore() {
	if t != nil {
		t.MaximizedID = ""
	}
}

// ToggleCollapse toggles the collapsed state of paneID.
func (t *Tree) ToggleCollapse(paneID string) bool {
	p := t.Find(paneID)
	if p == nil || p.IsSplit {
		return false
	}
	p.Collapsed = !p.Collapsed
	return true
}

// SetRatio updates the split ratio of splitID, clamped to [0.05, 0.95].
func (t *Tree) SetRatio(splitID string, ratio float32) bool {
	s := t.Find(splitID)
	if s == nil || !s.IsSplit {
		return false
	}
	s.Ratio = clampRatio(ratio)
	return true
}

// DragDivider adjusts splitID's ratio by deltaPx relative to totalPx.
func (t *Tree) DragDivider(splitID string, deltaPx, totalPx int) bool {
	if totalPx <= 0 {
		return false
	}
	s := t.Find(splitID)
	if s == nil || !s.IsSplit {
		return false
	}
	s.Ratio = clampRatio(s.Ratio + float32(deltaPx)/float32(totalPx))
	return true
}

// CloseTab removes tabID from paneID unless it is pinned or not closeable.
func (t *Tree) CloseTab(paneID, tabID string) bool {
	p := t.Find(paneID)
	if p == nil || p.IsSplit {
		return false
	}
	idx := -1
	for i, tab := range p.Tabs {
		if tab.ID == tabID {
			if tab.Pinned || !tab.Closeable {
				return false
			}
			idx = i
			break
		}
	}
	if idx < 0 {
		return false
	}
	p.Tabs = append(p.Tabs[:idx], p.Tabs[idx+1:]...)
	if p.ActiveTab >= len(p.Tabs) && len(p.Tabs) > 0 {
		p.ActiveTab = len(p.Tabs) - 1
	} else if len(p.Tabs) == 0 {
		p.ActiveTab = 0
	}
	return true
}

// MoveTab reorders a tab within the same pane or drags it to another pane.
func (t *Tree) MoveTab(srcPaneID, tabID, dstPaneID string, dstIndex int) bool {
	src := t.Find(srcPaneID)
	dst := t.Find(dstPaneID)
	if src == nil || dst == nil || src.IsSplit || dst.IsSplit {
		return false
	}
	srcIdx := -1
	var moved Tab
	for i, tab := range src.Tabs {
		if tab.ID == tabID {
			srcIdx = i
			moved = tab
			break
		}
	}
	if srcIdx < 0 {
		return false
	}
	src.Tabs = append(src.Tabs[:srcIdx], src.Tabs[srcIdx+1:]...)
	if src.ActiveTab >= len(src.Tabs) && len(src.Tabs) > 0 {
		src.ActiveTab = len(src.Tabs) - 1
	}
	if dstIndex < 0 {
		dstIndex = 0
	}
	if dstIndex > len(dst.Tabs) {
		dstIndex = len(dst.Tabs)
	}
	dst.Tabs = append(dst.Tabs, Tab{})
	copy(dst.Tabs[dstIndex+1:], dst.Tabs[dstIndex:])
	dst.Tabs[dstIndex] = moved
	dst.ActiveTab = dstIndex
	return true
}

// PaneRects returns the leaf pane rectangles computed during the last Layout.
func (t *Tree) PaneRects() []PaneRect {
	if t == nil {
		return nil
	}
	return t.paneRects
}

// Layout computes all split rectangles and renders every visible pane with
// zero steady-state heap allocations.
func (t *Tree) Layout(
	gtx layout.Context,
	renderTabBar func(gtx layout.Context, pane *Node) layout.Dimensions,
	renderContent func(gtx layout.Context, pane *Node, activeTab Tab) layout.Dimensions,
) layout.Dimensions {
	if t == nil || t.Root == nil {
		return layout.Dimensions{}
	}
	t.paneRects = t.paneRects[:0]
	full := gtx.Constraints.Max
	bounds := image.Rectangle{Max: full}

	if t.MaximizedID != "" {
		if p := t.Find(t.MaximizedID); p != nil && !p.IsSplit {
			t.layoutPane(gtx, p, bounds, renderTabBar, renderContent)
			return layout.Dimensions{Size: full}
		}
	}
	t.layoutNode(gtx, t.Root, bounds, renderTabBar, renderContent)
	return layout.Dimensions{Size: full}
}

func (t *Tree) layoutNode(
	gtx layout.Context,
	n *Node,
	rect image.Rectangle,
	renderTabBar func(layout.Context, *Node) layout.Dimensions,
	renderContent func(layout.Context, *Node, Tab) layout.Dimensions,
) {
	if n == nil || rect.Dx() <= 0 || rect.Dy() <= 0 {
		return
	}
	if !n.IsSplit {
		t.layoutPane(gtx, n, rect, renderTabBar, renderContent)
		return
	}

	divDp := t.DividerSize
	if divDp <= 0 {
		divDp = defaultDividerDp
	}
	divPx := max(1, gtx.Dp(divDp))
	minDp := t.MinPaneSize
	if minDp <= 0 {
		minDp = defaultMinPaneDp
	}
	minPx := gtx.Dp(minDp)
	collapsedPx := gtx.Dp(defaultCollapsedDp)

	divCol := color.NRGBA{R: 255, G: 255, B: 255, A: 24}
	if !t.Dark {
		divCol = color.NRGBA{R: 15, G: 23, B: 42, A: 24}
	}

	r := clampRatio(n.Ratio)
	firstCollapsed := n.First != nil && !n.First.IsSplit && n.First.Collapsed
	secondCollapsed := n.Second != nil && !n.Second.IsSplit && n.Second.Collapsed
	if n.Axis == AxisHorizontal {
		avail := max(0, rect.Dx()-divPx)
		w1 := computeSplitSize(avail, r, minPx, collapsedPx, firstCollapsed, secondCollapsed)
		r1 := image.Rect(rect.Min.X, rect.Min.Y, rect.Min.X+w1, rect.Max.Y)
		divRect := image.Rect(r1.Max.X, rect.Min.Y, min(rect.Max.X, r1.Max.X+divPx), rect.Max.Y)
		r2 := image.Rect(divRect.Max.X, rect.Min.Y, rect.Max.X, rect.Max.Y)
		t.layoutNode(gtx, n.First, r1, renderTabBar, renderContent)
		paint.FillShape(gtx.Ops, divCol, clip.Rect(divRect).Op())
		t.layoutNode(gtx, n.Second, r2, renderTabBar, renderContent)
		return
	}

	avail := max(0, rect.Dy()-divPx)
	h1 := computeSplitSize(avail, r, minPx, collapsedPx, firstCollapsed, secondCollapsed)
	r1 := image.Rect(rect.Min.X, rect.Min.Y, rect.Max.X, rect.Min.Y+h1)
	divRect := image.Rect(rect.Min.X, r1.Max.Y, rect.Max.X, min(rect.Max.Y, r1.Max.Y+divPx))
	r2 := image.Rect(rect.Min.X, divRect.Max.Y, rect.Max.X, rect.Max.Y)
	t.layoutNode(gtx, n.First, r1, renderTabBar, renderContent)
	paint.FillShape(gtx.Ops, divCol, clip.Rect(divRect).Op())
	t.layoutNode(gtx, n.Second, r2, renderTabBar, renderContent)
}

func computeSplitSize(avail int, ratio float32, minPx, collapsedPx int, firstCollapsed, secondCollapsed bool) int {
	if avail <= 0 {
		return 0
	}
	if firstCollapsed {
		return min(avail, collapsedPx)
	}
	if secondCollapsed {
		return max(0, avail-collapsedPx)
	}
	sz := int(float32(avail) * ratio)
	if avail >= 2*minPx {
		if sz < minPx {
			sz = minPx
		} else if sz > avail-minPx {
			sz = avail - minPx
		}
	}
	return sz
}

func (t *Tree) layoutPane(
	gtx layout.Context,
	pane *Node,
	rect image.Rectangle,
	renderTabBar func(layout.Context, *Node) layout.Dimensions,
	renderContent func(layout.Context, *Node, Tab) layout.Dimensions,
) {
	if pane == nil {
		return
	}
	t.paneRects = append(t.paneRects, PaneRect{Node: pane, Rect: rect})

	tabBarDp := t.TabBarHeight
	if tabBarDp <= 0 {
		tabBarDp = defaultTabBarDp
	}
	tabH := min(rect.Dy(), gtx.Dp(tabBarDp))

	st := clip.Rect(rect).Push(gtx.Ops)
	paneOff := op.Offset(rect.Min).Push(gtx.Ops)

	if renderTabBar != nil && tabH > 0 {
		tgtx := gtx
		tgtx.Constraints = layout.Exact(image.Pt(rect.Dx(), tabH))
		renderTabBar(tgtx, pane)
	}

	if !pane.Collapsed && renderContent != nil && rect.Dy() > tabH {
		var active Tab
		for i, tab := range pane.Tabs {
			if i == pane.ActiveTab {
				active = tab
				break
			}
		}
		cgtx := gtx
		cgtx.Constraints = layout.Exact(image.Pt(rect.Dx(), rect.Dy()-tabH))
		cOff := op.Offset(image.Pt(0, tabH)).Push(gtx.Ops)
		renderContent(cgtx, pane, active)
		cOff.Pop()
	}

	paneOff.Pop()
	st.Pop()
}

// RegisterFocus registers all visible leaf panes with Santokki's focus.Manager.
func (t *Tree) RegisterFocus(fm *focus.Manager) {
	if t == nil || fm == nil {
		return
	}
	for i, pr := range t.paneRects {
		if pr.Node != nil {
			fm.Register(&pr.Node.tag, pr.Rect, i, pr.Node.Collapsed)
		}
	}
}

// EmitA11y emits RoleGroup panes and RoleTab / RoleTabPanel nodes into col.
func (t *Tree) EmitA11y(col *a11y.Collector) {
	if t == nil || col == nil {
		return
	}
	base := t.A11yBaseID
	if base == 0 {
		base = defaultA11yBaseID
	}
	nextID := base
	for _, pr := range t.paneRects {
		p := pr.Node
		if p == nil {
			continue
		}
		paneID := nextID
		nextID++
		st := a11y.State(0)
		if !p.Collapsed {
			st |= a11y.StateExpanded
		}
		col.Begin(a11y.Node{
			ID:     paneID,
			Role:   a11y.RoleTabPanel,
			State:  st,
			Label:  p.ID,
			Bounds: pr.Rect,
		})
		for j, tab := range p.Tabs {
			tabSt := a11y.State(0)
			if j == p.ActiveTab {
				tabSt |= a11y.StateSelected
			}
			col.Leaf(a11y.Node{
				ID:     nextID,
				Role:   a11y.RoleTab,
				State:  tabSt,
				Label:  tab.Title,
				Value:  tab.ID,
				Bounds: pr.Rect,
			})
			nextID++
		}
		col.End()
	}
}

// EncodeSnapshot serializes the dock split tree into a compact, JSON-free
// line-oriented text format suitable for workspace persistence.
func (t *Tree) EncodeSnapshot() string {
	if t == nil || t.Root == nil {
		return ""
	}
	var b strings.Builder
	if t.MaximizedID != "" {
		fmt.Fprintf(&b, "maximized %s\n", t.MaximizedID)
	}
	encodeNode(&b, t.Root, 0)
	return b.String()
}

func encodeNode(b *strings.Builder, n *Node, depth int) {
	if n == nil {
		return
	}
	indent := strings.Repeat("  ", depth)
	if n.IsSplit {
		fmt.Fprintf(b, "%ssplit %s %s %.4f\n", indent, n.ID, n.Axis.String(), clampRatio(n.Ratio))
		encodeNode(b, n.First, depth+1)
		encodeNode(b, n.Second, depth+1)
		return
	}
	colFlag := 0
	if n.Collapsed {
		colFlag = 1
	}
	fmt.Fprintf(b, "%spane %s active=%d collapsed=%d\n", indent, n.ID, n.ActiveTab, colFlag)
	for _, tab := range n.Tabs {
		flags := ""
		if tab.Closeable {
			flags += "c"
		}
		if tab.Pinned {
			flags += "p"
		}
		if flags == "" {
			flags = "-"
		}
		fmt.Fprintf(b, "%s  tab %s %s %s\n", indent, tab.ID, flags, tab.Title)
	}
}

// DecodeSnapshot parses a JSON-free snapshot produced by EncodeSnapshot.
func DecodeSnapshot(raw string) (*Tree, error) {
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	t := New(nil)
	idx := 0
	for idx < len(lines) {
		line := strings.TrimSpace(lines[idx])
		if line == "" {
			idx++
			continue
		}
		if strings.HasPrefix(line, "maximized ") {
			t.MaximizedID = strings.TrimSpace(strings.TrimPrefix(line, "maximized "))
			idx++
			continue
		}
		break
	}
	root, nextIdx, err := decodeNode(lines, idx)
	if err != nil {
		return nil, err
	}
	if root == nil || nextIdx < 0 {
		return nil, fmt.Errorf("dock: empty snapshot")
	}
	t.Root = root
	return t, nil
}

func decodeNode(lines []string, idx int) (*Node, int, error) {
	for idx < len(lines) && strings.TrimSpace(lines[idx]) == "" {
		idx++
	}
	if idx >= len(lines) {
		return nil, idx, nil
	}
	line := ""
	for i, l := range lines {
		if i == idx {
			line = strings.TrimSpace(l)
			break
		}
	}
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return nil, idx + 1, nil
	}
	kind := fields[0]
	switch kind {
	case "split":
		if len(fields) < 4 {
			return nil, idx, fmt.Errorf("dock: invalid split line %q", line)
		}
		axis := AxisHorizontal
		if fields[2] == "vertical" {
			axis = AxisVertical
		}
		ratio64, err := strconv.ParseFloat(fields[3], 32)
		if err != nil {
			return nil, idx, fmt.Errorf("dock: invalid ratio in %q: %w", line, err)
		}
		first, next, err := decodeNode(lines, idx+1)
		if err != nil {
			return nil, next, err
		}
		second, next, err := decodeNode(lines, next)
		if err != nil {
			return nil, next, err
		}
		return NewSplit(fields[1], axis, float32(ratio64), first, second), next, nil

	case "pane":
		if len(fields) < 2 {
			return nil, idx, fmt.Errorf("dock: invalid pane line %q", line)
		}
		p := NewPane(fields[1])
		for _, f := range fields[2:] {
			if strings.HasPrefix(f, "active=") {
				if v, err := strconv.Atoi(strings.TrimPrefix(f, "active=")); err == nil {
					p.ActiveTab = v
				}
			} else if strings.HasPrefix(f, "collapsed=") {
				p.Collapsed = strings.TrimPrefix(f, "collapsed=") == "1"
			}
		}
		next := idx + 1
		for next < len(lines) {
			tl := ""
			for i, l := range lines {
				if i == next {
					tl = strings.TrimSpace(l)
					break
				}
			}
			if !strings.HasPrefix(tl, "tab ") {
				break
			}
			parts := strings.SplitN(strings.TrimPrefix(tl, "tab "), " ", 3)
			if len(parts) < 3 {
				return nil, next, fmt.Errorf("dock: invalid tab line %q", tl)
			}
			p.Tabs = append(p.Tabs, Tab{
				ID:        parts[0],
				Closeable: strings.Contains(parts[1], "c"),
				Pinned:    strings.Contains(parts[1], "p"),
				Title:     parts[2],
			})
			next++
		}
		return p, next, nil

	default:
		return nil, idx, fmt.Errorf("dock: unexpected token %q", kind)
	}
}
