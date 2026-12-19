// SPDX-License-Identifier: Unlicense OR MIT

// Package a11y provides a zero-allocation retained-per-frame accessibility
// semantic tree collector for immediate-mode Santokki UIs, with hit-testing
// and ARIA / AT-SPI snapshot export.
package a11y

import (
	"encoding/json"
	"image"
	"sync"
)

// NodeID uniquely identifies a semantic node across frames.
type NodeID uint64

// Role identifies the semantic role of an accessibility node.
type Role uint8

const (
	RoleUnknown Role = iota
	RoleWindow
	RoleGroup
	RoleToolbar
	RoleButton
	RoleCheckBox
	RoleRadioButton
	RoleTextField
	RoleLabel
	RoleHeading
	RoleLink
	RoleList
	RoleListItem
	RoleTable
	RoleRow
	RoleCell
	RoleDialog
	RoleMenu
	RoleMenuItem
	RoleSlider
	RoleTab
	RoleTabPanel
	RoleProgressBar
)

var roleNames = [...]string{
	RoleUnknown:     "unknown",
	RoleWindow:      "window",
	RoleGroup:       "group",
	RoleToolbar:     "toolbar",
	RoleButton:      "button",
	RoleCheckBox:    "checkbox",
	RoleRadioButton: "radio",
	RoleTextField:   "textbox",
	RoleLabel:       "label",
	RoleHeading:     "heading",
	RoleLink:        "link",
	RoleList:        "list",
	RoleListItem:    "listitem",
	RoleTable:       "table",
	RoleRow:         "row",
	RoleCell:        "cell",
	RoleDialog:      "dialog",
	RoleMenu:        "menu",
	RoleMenuItem:    "menuitem",
	RoleSlider:      "slider",
	RoleTab:         "tab",
	RoleTabPanel:    "tabpanel",
	RoleProgressBar: "progressbar",
}

// String returns the canonical role name.
func (r Role) String() string {
	if int(r) < len(roleNames) {
		return roleNames[r]
	}
	return "unknown"
}

// ARIARole returns the WAI-ARIA role string for r.
func (r Role) ARIARole() string {
	switch r {
	case RoleWindow:
		return "application"
	case RoleLabel:
		return "note"
	default:
		return r.String()
	}
}

// ATSPIRole returns the Linux AT-SPI2 role name for r.
func (r Role) ATSPIRole() string {
	switch r {
	case RoleWindow:
		return "frame"
	case RoleGroup:
		return "panel"
	case RoleToolbar:
		return "tool-bar"
	case RoleButton:
		return "push-button"
	case RoleCheckBox:
		return "check-box"
	case RoleRadioButton:
		return "radio-button"
	case RoleTextField:
		return "text"
	case RoleListItem:
		return "list-item"
	case RoleRow:
		return "table-row"
	case RoleCell:
		return "table-cell"
	case RoleMenuItem:
		return "menu-item"
	case RoleTab:
		return "page-tab"
	case RoleTabPanel:
		return "page-tab-list"
	case RoleProgressBar:
		return "progress-bar"
	default:
		return r.String()
	}
}

// State is a bitmask of semantic node states.
type State uint32

const (
	StateFocused State = 1 << iota
	StateDisabled
	StateChecked
	StateSelected
	StateExpanded
	StatePressed
	StateReadOnly
	StateRequired
	StateHidden
	StateModal
)

// Has reports whether s contains all bits in flag.
func (s State) Has(flag State) bool {
	return s&flag == flag
}

// Node represents a single node in a flat, index-linked accessibility tree.
type Node struct {
	ID          NodeID
	ParentIndex int // -1 for root
	FirstChild  int // -1 if leaf
	LastChild   int // -1 if leaf
	NextSibling int // -1 if last sibling
	Role        Role
	State       State
	Label       string
	Value       string
	Description string
	Bounds      image.Rectangle
	TabIndex    int
}

// Tree is a read-only semantic tree snapshot for a frame.
type Tree struct {
	Nodes     []Node
	FocusedID NodeID
}

// FindByID looks up a node by its semantic NodeID.
func (t Tree) FindByID(id NodeID) (Node, bool) {
	for i := range t.Nodes {
		if t.Nodes[i].ID == id {
			return t.Nodes[i], true
		}
	}
	return Node{}, false
}

// HitTest returns the deepest non-hidden node whose Bounds contain pt.
// Nodes emitted later in the frame win on equal depth (front-to-back order).
func (t Tree) HitTest(pt image.Point) (Node, bool) {
	if len(t.Nodes) == 0 {
		return Node{}, false
	}
	bestIdx := -1
	bestDepth := -1
	for i := range t.Nodes {
		n := &t.Nodes[i]
		if n.State.Has(StateHidden) || !pt.In(n.Bounds) {
			continue
		}
		depth := 0
		for p := n.ParentIndex; p >= 0 && p < len(t.Nodes); p = t.Nodes[p].ParentIndex {
			depth++
		}
		if depth >= bestDepth {
			bestDepth = depth
			bestIdx = i
		}
	}
	if bestIdx < 0 {
		return Node{}, false
	}
	return t.Nodes[bestIdx], true
}

// ARIANode is a JSON-serializable WAI-ARIA representation of a semantic node.
type ARIANode struct {
	ID          NodeID     `json:"id"`
	Role        string     `json:"role"`
	Label       string     `json:"label,omitempty"`
	Value       string     `json:"value,omitempty"`
	Description string     `json:"description,omitempty"`
	Bounds      [4]int     `json:"bounds"`
	Focused     bool       `json:"focused,omitempty"`
	Disabled    bool       `json:"disabled,omitempty"`
	Checked     bool       `json:"checked,omitempty"`
	Selected    bool       `json:"selected,omitempty"`
	Expanded    bool       `json:"expanded,omitempty"`
	Modal       bool       `json:"modal,omitempty"`
	Children    []ARIANode `json:"children,omitempty"`
}

// ExportARIA serializes the tree to WAI-ARIA JSON.
func (t Tree) ExportARIA() ([]byte, error) {
	var roots []ARIANode
	for i := range t.Nodes {
		if t.Nodes[i].ParentIndex < 0 {
			roots = append(roots, t.buildARIA(i))
		}
	}
	return json.Marshal(roots)
}

func (t Tree) buildARIA(idx int) ARIANode {
	n := &t.Nodes[idx]
	out := ARIANode{
		ID:          n.ID,
		Role:        n.Role.ARIARole(),
		Label:       n.Label,
		Value:       n.Value,
		Description: n.Description,
		Bounds:      [4]int{n.Bounds.Min.X, n.Bounds.Min.Y, n.Bounds.Dx(), n.Bounds.Dy()},
		Focused:     n.State.Has(StateFocused),
		Disabled:    n.State.Has(StateDisabled),
		Checked:     n.State.Has(StateChecked),
		Selected:    n.State.Has(StateSelected),
		Expanded:    n.State.Has(StateExpanded),
		Modal:       n.State.Has(StateModal),
	}
	for c := n.FirstChild; c >= 0 && c < len(t.Nodes); c = t.Nodes[c].NextSibling {
		out.Children = append(out.Children, t.buildARIA(c))
	}
	return out
}

// ATSPINode is a flat AT-SPI2 bridge record for Linux screen readers.
type ATSPINode struct {
	ID          NodeID
	ParentID    NodeID
	Role        string
	Name        string
	Value       string
	Description string
	Bounds      image.Rectangle
	State       State
}

// ExportATSPI converts the tree into a flat AT-SPI2 record slice.
func (t Tree) ExportATSPI() []ATSPINode {
	out := make([]ATSPINode, len(t.Nodes))
	for i := range t.Nodes {
		n := &t.Nodes[i]
		var parentID NodeID
		if n.ParentIndex >= 0 && n.ParentIndex < len(t.Nodes) {
			parentID = t.Nodes[n.ParentIndex].ID
		}
		out[i] = ATSPINode{
			ID:          n.ID,
			ParentID:    parentID,
			Role:        n.Role.ATSPIRole(),
			Name:        n.Label,
			Value:       n.Value,
			Description: n.Description,
			Bounds:      n.Bounds,
			State:       n.State,
		}
	}
	return out
}

// Collector builds a frame's accessibility tree using reusable backing slices
// so steady-state frames perform 0 heap allocations.
type Collector struct {
	nodes     []Node
	stack     []int
	focusedID NodeID
}

// Reset clears collected nodes while retaining slice capacity for zero-alloc reuse.
func (c *Collector) Reset() {
	c.nodes = c.nodes[:0]
	c.stack = c.stack[:0]
	c.focusedID = 0
}

func (c *Collector) appendNode(n Node) int {
	idx := len(c.nodes)
	parent := -1
	if len(c.stack) > 0 {
		parent = c.stack[len(c.stack)-1]
	}
	n.ParentIndex = parent
	n.FirstChild = -1
	n.LastChild = -1
	n.NextSibling = -1
	c.nodes = append(c.nodes, n)

	if parent >= 0 {
		p := &c.nodes[parent]
		if p.FirstChild < 0 {
			p.FirstChild = idx
		} else {
			c.nodes[p.LastChild].NextSibling = idx
		}
		p.LastChild = idx
	}
	if n.State.Has(StateFocused) {
		c.focusedID = n.ID
	}
	return idx
}

// Begin pushes a container node onto the current tree stack. Pair with End.
func (c *Collector) Begin(n Node) int {
	idx := c.appendNode(n)
	c.stack = append(c.stack, idx)
	return idx
}

// End pops the current container node from the stack.
func (c *Collector) End() {
	if len(c.stack) > 0 {
		c.stack = c.stack[:len(c.stack)-1]
	}
}

// Leaf appends a leaf semantic node under the current parent.
func (c *Collector) Leaf(n Node) int {
	return c.appendNode(n)
}

// Snapshot returns a view of the collected frame tree (valid until next Reset).
func (c *Collector) Snapshot() Tree {
	return Tree{
		Nodes:     c.nodes,
		FocusedID: c.focusedID,
	}
}

// Store provides thread-safe publication and querying of the latest frame's Tree.
type Store struct {
	mu   sync.RWMutex
	buf  []Node
	tree Tree
}

// Publish copies src into the store under a write lock, reusing internal capacity.
func (s *Store) Publish(src Tree) {
	s.mu.Lock()
	if cap(s.buf) < len(src.Nodes) {
		s.buf = make([]Node, len(src.Nodes))
	} else {
		s.buf = s.buf[:len(src.Nodes)]
	}
	copy(s.buf, src.Nodes)
	s.tree = Tree{
		Nodes:     s.buf,
		FocusedID: src.FocusedID,
	}
	s.mu.Unlock()
}

// HitTest performs a thread-safe hit-test on the latest published tree.
func (s *Store) HitTest(pt image.Point) (Node, bool) {
	s.mu.RLock()
	n, ok := s.tree.HitTest(pt)
	s.mu.RUnlock()
	return n, ok
}

// FindByID performs a thread-safe node lookup on the latest published tree.
func (s *Store) FindByID(id NodeID) (Node, bool) {
	s.mu.RLock()
	n, ok := s.tree.FindByID(id)
	s.mu.RUnlock()
	return n, ok
}
