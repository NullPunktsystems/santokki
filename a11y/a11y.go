// SPDX-License-Identifier: Apache-2.0

// Package a11y implements a zero-allocation accessibility focus-ring traversal,
// 2D spatial keyboard navigation, modal focus-trap stack, live-region
// announcement queue, and semantic role tree.
package a11y

import (
	"image"
	"math"
	"time"
)

// NodeID uniquely identifies an accessible node in the semantic tree.
// Zero represents no node.
type NodeID uint64

// Role describes the semantic ARIA-style role of an accessible UI node.
type Role uint8

const (
	RoleGeneric Role = iota
	RoleWindow
	RoleDialog
	RoleRegion
	RoleToolbar
	RoleButton
	RoleToggleButton
	RoleCheckbox
	RoleRadio
	RoleSlider
	RoleTextField
	RoleMenu
	RoleMenuItem
	RoleTabList
	RoleTab
	RoleList
	RoleListItem
	RoleTree
	RoleTreeItem
	RoleCanvas
	RoleStatus
	RoleAlert
)

// String returns the canonical role name.
func (r Role) String() string {
	switch r {
	case RoleWindow:
		return "window"
	case RoleDialog:
		return "dialog"
	case RoleRegion:
		return "region"
	case RoleToolbar:
		return "toolbar"
	case RoleButton:
		return "button"
	case RoleToggleButton:
		return "togglebutton"
	case RoleCheckbox:
		return "checkbox"
	case RoleRadio:
		return "radio"
	case RoleSlider:
		return "slider"
	case RoleTextField:
		return "textfield"
	case RoleMenu:
		return "menu"
	case RoleMenuItem:
		return "menuitem"
	case RoleTabList:
		return "tablist"
	case RoleTab:
		return "tab"
	case RoleList:
		return "list"
	case RoleListItem:
		return "listitem"
	case RoleTree:
		return "tree"
	case RoleTreeItem:
		return "treeitem"
	case RoleCanvas:
		return "canvas"
	case RoleStatus:
		return "status"
	case RoleAlert:
		return "alert"
	default:
		return "generic"
	}
}

// State is a bitmask of semantic node states.
type State uint16

const (
	StateNone      State = 0
	StateFocusable State = 1 << iota
	StateDisabled
	StateSelected
	StateChecked
	StateExpanded
	StateHidden
	StateModal
)

// Rect represents a 2D screen-space bounding box in pixels.
type Rect struct {
	MinX, MinY float32
	MaxX, MaxY float32
}

// FromImageRect converts an image.Rectangle to a Rect.
func FromImageRect(r image.Rectangle) Rect {
	return Rect{
		MinX: float32(r.Min.X),
		MinY: float32(r.Min.Y),
		MaxX: float32(r.Max.X),
		MaxY: float32(r.Max.Y),
	}
}

// Center returns the geometric center (cx, cy) of the Rect.
func (r Rect) Center() (float64, float64) {
	return 0.5 * (float64(r.MinX) + float64(r.MaxX)),
		0.5 * (float64(r.MinY) + float64(r.MaxY))
}

// Node represents a single element in the semantic accessibility tree.
type Node struct {
	ID          NodeID
	ParentID    NodeID
	Role        Role
	Label       string
	Description string
	Bounds      Rect
	TabIndex    int32 // >0 ordered first ascending; 0 uses registration order; <0 skipped in Tab order
	State       State
}

// CanFocus reports whether the node can currently receive keyboard focus.
func (n Node) CanFocus() bool {
	return n.ID != 0 &&
		n.State&StateFocusable != 0 &&
		n.State&StateDisabled == 0 &&
		n.State&StateHidden == 0
}

// Direction specifies a 2D cardinal direction for spatial keyboard navigation.
type Direction uint8

const (
	DirUp Direction = iota
	DirDown
	DirLeft
	DirRight
)

// Politeness controls how screen-reader live regions queue announcements.
type Politeness uint8

const (
	PolitenessOff Politeness = iota
	PolitenessPolite
	PolitenessAssertive
)

// Announcement is a single queued live-region message.
type Announcement struct {
	Politeness Politeness
	Text       string
	Seq        uint64
	At         time.Time
}

const liveRegionCap = 16

// LiveRegion is a zero-allocation, value-type ring queue for Polite and
// Assertive accessibility announcements. Assertive messages preempt pending
// Polite messages on Next().
type LiveRegion struct {
	buf     [liveRegionCap]Announcement
	head    int
	count   int
	nextSeq uint64
}

// Announce enqueues an announcement and returns its monotonic sequence number.
// PolitenessOff or empty text is ignored and returns 0. Zero heap allocations.
func (lr *LiveRegion) Announce(p Politeness, text string, now time.Time) uint64 {
	if p == PolitenessOff || text == "" {
		return 0
	}
	lr.nextSeq++
	if lr.count == liveRegionCap {
		// Overwrite oldest slot.
		lr.head = liveRingIndex(lr.head, 1, liveRegionCap)
		lr.count--
	}
	idx := liveRingIndex(lr.head, lr.count, liveRegionCap)
	lr.buf[idx] = Announcement{
		Politeness: p,
		Text:       text,
		Seq:        lr.nextSeq,
		At:         now,
	}
	lr.count++
	return lr.nextSeq
}

// Pending returns the number of queued announcements.
//
//syubil:ensures result >= 0
func (lr *LiveRegion) Pending() int {
	if lr.count < 0 {
		return 0
	}
	return lr.count
}

// Clear drops all queued announcements.
func (lr *LiveRegion) Clear() {
	lr.head = 0
	lr.count = 0
}

// Next dequeues the highest-priority announcement (the earliest Assertive
// announcement if any exist, otherwise the earliest Polite announcement).
// Zero heap allocations.
func (lr *LiveRegion) Next() (Announcement, bool) {
	if lr.count <= 0 {
		return Announcement{}, false
	}

	// Scan for earliest Assertive announcement.
	pickOffset := 0
	for i := 0; i < lr.count; i++ {
		idx := liveRingIndex(lr.head, i, liveRegionCap)
		if lr.buf[idx].Politeness == PolitenessAssertive {
			pickOffset = i
			break
		}
	}

	pickIdx := liveRingIndex(lr.head, pickOffset, liveRegionCap)
	out := lr.buf[pickIdx]

	if pickOffset == 0 {
		lr.buf[pickIdx] = Announcement{}
		lr.head = liveRingIndex(lr.head, 1, liveRegionCap)
		lr.count--
		return out, true
	}

	// Compact remaining elements in-place without allocating.
	for i := pickOffset; i+1 < lr.count; i++ {
		dst := liveRingIndex(lr.head, i, liveRegionCap)
		src := liveRingIndex(lr.head, i+1, liveRegionCap)
		lr.buf[dst] = lr.buf[src]
	}
	tail := liveRingIndex(lr.head, lr.count-1, liveRegionCap)
	lr.buf[tail] = Announcement{}
	lr.count--
	return out, true
}

type trapEntry struct {
	containerID   NodeID
	previousFocus NodeID
}

// FocusGraph manages the semantic node tree, deterministic Tab/Shift+Tab
// focus-ring order, 2D spatial directional navigation, modal focus-traps,
// and live-region announcements with zero per-navigation heap allocations.
type FocusGraph struct {
	nodes       []Node
	index       map[NodeID]int
	order       []int // indices into nodes, sorted in deterministic Tab order
	orderDirty  bool
	focused     NodeID
	traps       []trapEntry
	LiveRegion  LiveRegion
}

// NewFocusGraph creates a FocusGraph with pre-allocated capacity for capHint nodes.
func NewFocusGraph(capHint int) *FocusGraph {
	if capHint <= 0 {
		capHint = 64
	}
	return &FocusGraph{
		nodes: make([]Node, 0, capHint),
		index: make(map[NodeID]int, capHint),
		order: make([]int, 0, capHint),
		traps: make([]trapEntry, 0, 8),
	}
}

// BeginFrame resets the semantic node tree for a new frame while retaining
// backing storage, current focus, trap stack, and live-region announcements.
// Zero heap allocations.
func (g *FocusGraph) BeginFrame() {
	for i := range g.nodes {
		g.nodes[i] = Node{}
	}
	g.nodes = g.nodes[:0]
	g.order = g.order[:0]
	clear(g.index)
	g.orderDirty = true
}

// Register adds a semantic Node to the current frame's tree.
func (g *FocusGraph) Register(n Node) {
	if n.ID == 0 {
		return
	}
	if idx, exists := g.index[n.ID]; exists {
		g.nodes[idx] = n
		g.orderDirty = true
		return
	}
	idx := len(g.nodes)
	g.nodes = append(g.nodes, n)
	g.index[n.ID] = idx
	g.orderDirty = true
}

// Len returns the number of registered nodes in the current tree.
func (g *FocusGraph) Len() int {
	return len(g.nodes)
}

// Node looks up a registered node by ID. Zero heap allocations.
func (g *FocusGraph) Node(id NodeID) (Node, bool) {
	idx, ok := g.index[id]
	if !ok {
		return Node{}, false
	}
	return g.nodes[idx], true
}

// Focused returns the currently focused NodeID (0 if none).
func (g *FocusGraph) Focused() NodeID {
	return g.focused
}

// FocusedNode returns the currently focused Node, if present in the tree.
func (g *FocusGraph) FocusedNode() (Node, bool) {
	if g.focused == 0 {
		return Node{}, false
	}
	return g.Node(g.focused)
}

// Blur clears the current keyboard focus.
func (g *FocusGraph) Blur() {
	g.focused = 0
}

// Focus moves keyboard focus directly to id if it exists, is focusable, and
// belongs to the active modal focus trap (if any). Zero heap allocations.
func (g *FocusGraph) Focus(id NodeID) bool {
	idx, ok := g.index[id]
	if !ok {
		return false
	}
	if !g.nodes[idx].CanFocus() {
		return false
	}
	if trap, hasTrap := g.ActiveTrap(); hasTrap && !g.isWithinContainer(id, trap) {
		return false
	}
	g.focused = id
	return true
}

// ActiveTrap returns the topmost modal focus-trap container ID, if any.
func (g *FocusGraph) ActiveTrap() (NodeID, bool) {
	if len(g.traps) == 0 {
		return 0, false
	}
	return g.traps[len(g.traps)-1].containerID, true
}

// TrapDepth returns the number of nested active focus traps.
//
//syubil:ensures result >= 0
func (g *FocusGraph) TrapDepth() int {
	return len(g.traps)
}

// PushTrap activates a modal focus trap rooted at containerID, saving the
// previously focused node and moving focus to the first focusable node inside
// containerID (if any). Zero heap allocations when trap stack capacity suffices.
func (g *FocusGraph) PushTrap(containerID NodeID) bool {
	if containerID == 0 {
		return false
	}
	g.traps = append(g.traps, trapEntry{
		containerID:   containerID,
		previousFocus: g.focused,
	})
	g.orderDirty = true
	g.ensureOrder()
	if len(g.order) > 0 {
		g.focused = g.nodes[g.order[0]].ID
	} else {
		g.focused = 0
	}
	return true
}

// PopTrap exits the topmost modal focus trap and restores the previously
// focused node if it is still focusable within the outer scope.
func (g *FocusGraph) PopTrap() (NodeID, bool) {
	if len(g.traps) == 0 {
		return 0, false
	}
	top := g.traps[len(g.traps)-1]
	g.traps = g.traps[:len(g.traps)-1]
	g.orderDirty = true
	if top.previousFocus != 0 && g.Focus(top.previousFocus) {
		return g.focused, true
	}
	g.focused = 0
	return 0, true
}

// FocusNext advances focus to the next node in deterministic Tab order,
// wrapping around within the active trap (or global ring). Zero heap allocations.
func (g *FocusGraph) FocusNext() (NodeID, bool) {
	return g.stepFocus(1)
}

// FocusPrev moves focus to the previous node in deterministic Shift+Tab order,
// wrapping around within the active trap (or global ring). Zero heap allocations.
func (g *FocusGraph) FocusPrev() (NodeID, bool) {
	return g.stepFocus(-1)
}

func (g *FocusGraph) stepFocus(delta int) (NodeID, bool) {
	g.ensureOrder()
	n := len(g.order)
	if n == 0 {
		g.focused = 0
		return 0, false
	}

	curPos := 0
	found := false
	if g.focused != 0 {
		for i, nodeIdx := range g.order {
			if g.nodes[nodeIdx].ID == g.focused {
				curPos = i
				found = true
				break
			}
		}
	}

	var nextPos int
	if !found {
		if delta >= 0 {
			nextPos = 0
		} else {
			nextPos = n - 1
		}
	} else {
		nextPos = wrapIndex(curPos, delta, n)
	}

	g.focused = g.nodes[g.order[nextPos]].ID
	return g.focused, true
}

// FocusDirection moves focus to the geometrically closest focusable node in
// cardinal direction dir (Up/Down/Left/Right) using weighted primary/orthogonal
// cone scoring, respecting any active modal focus trap. Zero heap allocations.
func (g *FocusGraph) FocusDirection(dir Direction) (NodeID, bool) {
	g.ensureOrder()
	if len(g.order) == 0 {
		return 0, false
	}

	curNode, hasCur := g.FocusedNode()
	if !hasCur || !curNode.CanFocus() {
		g.focused = g.nodes[g.order[0]].ID
		return g.focused, true
	}
	if trap, hasTrap := g.ActiveTrap(); hasTrap && !g.isWithinContainer(curNode.ID, trap) {
		g.focused = g.nodes[g.order[0]].ID
		return g.focused, true
	}

	fx, fy := curNode.Bounds.Center()
	bestID := NodeID(0)
	bestScore := math.MaxFloat64

	for _, nodeIdx := range g.order {
		cand := g.nodes[nodeIdx]
		if cand.ID == curNode.ID {
			continue
		}
		cx, cy := cand.Bounds.Center()
		var primary, secondary float64
		switch dir {
		case DirUp:
			primary = fy - cy
			secondary = cx - fx
		case DirDown:
			primary = cy - fy
			secondary = cx - fx
		case DirLeft:
			primary = fx - cx
			secondary = cy - fy
		case DirRight:
			primary = cx - fx
			secondary = cy - fy
		}
		if primary <= 0 {
			continue
		}
		score := spatialScore(primary, secondary)
		if score < bestScore {
			bestScore = score
			bestID = cand.ID
		}
	}

	if bestID == 0 {
		return 0, false
	}
	g.focused = bestID
	return bestID, true
}

// ensureOrder builds the deterministic Tab order in-place without allocating:
// positive TabIndex ascending first, then TabIndex == 0 in registration order.
// Nodes with TabIndex < 0 are excluded from Tab order.
func (g *FocusGraph) ensureOrder() {
	if !g.orderDirty {
		return
	}
	g.order = g.order[:0]
	trap, hasTrap := g.ActiveTrap()

	for i := range g.nodes {
		n := &g.nodes[i]
		if !n.CanFocus() || n.TabIndex < 0 {
			continue
		}
		if hasTrap && !g.isWithinContainer(n.ID, trap) {
			continue
		}
		g.order = append(g.order, i)
	}

	// Zero-alloc stable insertion sort by (positive TabIndex first, then registration order).
	for i := 1; i < len(g.order); i++ {
		keyIdx := g.order[i]
		j := i - 1
		for j >= 0 && g.tabLess(keyIdx, g.order[j]) {
			g.order[j+1] = g.order[j]
			j--
		}
		g.order[j+1] = keyIdx
	}
	g.orderDirty = false
}

func (g *FocusGraph) tabLess(aIdx, bIdx int) bool {
	ta := g.nodes[aIdx].TabIndex
	tb := g.nodes[bIdx].TabIndex
	if ta == tb {
		return aIdx < bIdx
	}
	if ta > 0 && tb == 0 {
		return true
	}
	if ta == 0 && tb > 0 {
		return false
	}
	return ta < tb
}

func (g *FocusGraph) isWithinContainer(id, containerID NodeID) bool {
	cur := id
	// Bounded walk prevents infinite loops on cyclic ParentID input.
	for depth := 0; depth < 64 && cur != 0; depth++ {
		if cur == containerID {
			return true
		}
		idx, ok := g.index[cur]
		if !ok {
			return false
		}
		cur = g.nodes[idx].ParentID
	}
	return false
}

// spatialScore returns a non-negative weighted distance score favoring
// alignment along the primary navigation axis over orthogonal drift.
//
//syubil:ensures finite(result) && result >= 0
//syubil:no_nan
func spatialScore(primary, secondary float64) float64 {
	if math.IsNaN(primary) || math.IsInf(primary, 0) || primary < -1e6 || primary > 1e6 {
		return 1e18
	}
	if math.IsNaN(secondary) || math.IsInf(secondary, 0) || secondary < -1e6 || secondary > 1e6 {
		return 1e18
	}
	score := primary*primary + 4.0*secondary*secondary
	if score < 0 {
		return 0
	}
	return score
}

// wrapIndex steps cur by delta modulo n, returning an index in [0, n-1].
//
//syubil:requires n > 0
//syubil:ensures result >= 0 && result < n
func wrapIndex(cur, delta, n int) int {
	if n <= 0 {
		return 0
	}
	next := (cur + delta) % n
	if next < 0 {
		next += n
	}
	if next < 0 || next >= n {
		return 0
	}
	return next
}

// liveRingIndex computes (head + offset) % capacity safely for LiveRegion.
//
//syubil:requires cap > 0 && head >= 0 && head < cap && offset >= 0 && offset <= cap
//syubil:ensures result >= 0 && result < cap
func liveRingIndex(head, offset, cap int) int {
	if cap <= 0 {
		return 0
	}
	idx := head + offset
	if idx >= cap {
		idx -= cap
	}
	if idx < 0 || idx >= cap {
		return 0
	}
	return idx
}
