// SPDX-License-Identifier: Unlicense OR MIT

// Package menu provides a zero-allocation native dropdown and context menu
// with keyboard navigation (Up/Down/Right/Left/Enter/Esc), shortcut hint
// columns, separators, submenus, disabled items, io/focus modal trapping,
// io/a11y semantic tree emission, and native Liquid Glass backdrop support.
package menu

import (
	"image"
	"image/color"

	"github.com/NullPunktsystems/santokki/io/a11y"
	"github.com/NullPunktsystems/santokki/io/focus"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/liquidglass"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
)

const (
	defaultMinWidthDp  = unit.Dp(220)
	defaultRowHeightDp = unit.Dp(30)
	defaultSepHeightDp = unit.Dp(9)
	defaultCornerDp    = unit.Dp(10)
	defaultTrapScope   = 9101
	defaultA11yBaseID  = a11y.NodeID(0x52000)
)

// Item describes a single entry, separator, or submenu parent in a Menu.
type Item struct {
	ID        string
	Label     string
	Shortcut  string
	Disabled  bool
	Separator bool
	Submenu   []Item
	Tag       any
}

// Menu holds the state for a dropdown or context menu. Steady-state keyboard
// navigation, focus/a11y emission, and Liquid Glass layout perform 0 allocs/op.
type Menu struct {
	Open            bool
	Anchor          image.Point
	Selected        int
	SubOpen         bool
	SubSelected     int
	Dark            bool
	GlassStyle      liquidglass.StylePreset
	GlassBackdrop   bool
	MinWidth        unit.Dp
	RowHeight       unit.Dp
	SeparatorHeight unit.Dp
	CornerRadius    unit.Dp
	TrapScope       int
	A11yBaseID      a11y.NodeID

	glassOp    paint.LiquidGlassOp
	subGlassOp paint.LiquidGlassOp
	tag        struct{}
}

// New returns a Menu initialized with Dark Obsidian Liquid Glass backdrop,
// modal focus trapping, and standard industrial CAD row geometry.
func New() *Menu {
	return &Menu{
		Dark:            true,
		GlassStyle:      liquidglass.StyleDarkObsidian,
		GlassBackdrop:   true,
		MinWidth:        defaultMinWidthDp,
		RowHeight:       defaultRowHeightDp,
		SeparatorHeight: defaultSepHeightDp,
		CornerRadius:    defaultCornerDp,
		TrapScope:       defaultTrapScope,
		A11yBaseID:      defaultA11yBaseID,
	}
}

// OpenAt opens the menu anchored at pt and resets selection to the first item.
func (m *Menu) OpenAt(pt image.Point) {
	m.Open = true
	m.Anchor = pt
	m.Selected = 0
	m.SubOpen = false
	m.SubSelected = 0
}

// Close closes the menu and any active submenu.
func (m *Menu) Close() {
	m.Open = false
	m.SubOpen = false
}

// ToggleAt toggles the menu open at pt or closed if already open.
func (m *Menu) ToggleAt(pt image.Point) {
	if m.Open {
		m.Close()
	} else {
		m.OpenAt(pt)
	}
}

func isSelectable(it Item) bool {
	return !it.Separator && !it.Disabled
}

func firstSelectable(items []Item) int {
	for i := range items {
		if isSelectable(items[i]) {
			return i
		}
	}
	return -1
}

func itemAt(items []Item, idx int) (Item, bool) {
	if idx < 0 || idx >= len(items) {
		return Item{}, false
	}
	for i, it := range items {
		if i == idx {
			return it, true
		}
	}
	return Item{}, false
}

func stepSelectable(items []Item, cur, delta int) int {
	n := len(items)
	if n == 0 {
		return -1
	}
	if cur < 0 || cur >= n {
		if delta >= 0 {
			return firstSelectable(items)
		}
		last := -1
		for i, it := range items {
			if isSelectable(it) {
				last = i
			}
		}
		return last
	}
	idx := cur
	for step := 0; step < n; step++ {
		idx = (idx + delta) % n
		if idx < 0 {
			idx += n
		}
		if it, ok := itemAt(items, idx); ok && isSelectable(it) {
			return idx
		}
	}
	return cur
}

func (m *Menu) clampSelection(items []Item) {
	if len(items) == 0 {
		m.Selected = -1
		m.SubOpen = false
		return
	}
	sel, ok := itemAt(items, m.Selected)
	if !ok || !isSelectable(sel) {
		m.Selected = firstSelectable(items)
		m.SubOpen = false
		sel, ok = itemAt(items, m.Selected)
	}
	if m.SubOpen {
		if !ok || len(sel.Submenu) == 0 {
			m.SubOpen = false
			return
		}
		sub := sel.Submenu
		if subIt, subOK := itemAt(sub, m.SubSelected); !subOK || !isSelectable(subIt) {
			m.SubSelected = firstSelectable(sub)
		}
	}
}

// HandleKey processes Up/Down/Right/Left/Home/End/Enter/Return/Esc events.
// Returns the invoked Item and true when an enabled leaf item is triggered.
func (m *Menu) HandleKey(ke key.Event, items []Item) (Item, bool) {
	if !m.Open || ke.State != key.Press || len(items) == 0 {
		return Item{}, false
	}
	m.clampSelection(items)
	sel, hasSel := itemAt(items, m.Selected)

	switch ke.Name {
	case key.NameEscape:
		if m.SubOpen {
			m.SubOpen = false
		} else {
			m.Close()
		}
	case key.NameUpArrow:
		if m.SubOpen && hasSel {
			m.SubSelected = stepSelectable(sel.Submenu, m.SubSelected, -1)
		} else {
			m.Selected = stepSelectable(items, m.Selected, -1)
			m.SubOpen = false
		}
	case key.NameDownArrow:
		if m.SubOpen && hasSel {
			m.SubSelected = stepSelectable(sel.Submenu, m.SubSelected, 1)
		} else {
			m.Selected = stepSelectable(items, m.Selected, 1)
			m.SubOpen = false
		}
	case key.NameRightArrow:
		if !m.SubOpen && hasSel && isSelectable(sel) && len(sel.Submenu) > 0 {
			m.SubOpen = true
			m.SubSelected = firstSelectable(sel.Submenu)
		}
	case key.NameLeftArrow:
		if m.SubOpen {
			m.SubOpen = false
		}
	case key.NameHome:
		if m.SubOpen && hasSel {
			m.SubSelected = firstSelectable(sel.Submenu)
		} else {
			m.Selected = firstSelectable(items)
		}
	case key.NameEnd:
		if m.SubOpen && hasSel {
			m.SubSelected = stepSelectable(sel.Submenu, -1, -1)
		} else {
			m.Selected = stepSelectable(items, -1, -1)
		}
	case key.NameReturn, key.NameEnter:
		if !hasSel {
			return Item{}, false
		}
		if m.SubOpen {
			if chosen, ok := itemAt(sel.Submenu, m.SubSelected); ok && isSelectable(chosen) {
				m.Close()
				return chosen, true
			}
			return Item{}, false
		}
		if !isSelectable(sel) {
			return Item{}, false
		}
		if len(sel.Submenu) > 0 {
			m.SubOpen = true
			m.SubSelected = firstSelectable(sel.Submenu)
			return Item{}, false
		}
		m.Close()
		return sel, true
	}
	return Item{}, false
}

// Update polls keyboard events from gtx and returns any triggered menu Item.
func (m *Menu) Update(gtx layout.Context, items []Item) (Item, bool) {
	if !m.Open {
		return Item{}, false
	}
	var chosen Item
	var ok bool
	for {
		ev, more := gtx.Event(
			key.Filter{Name: key.NameEscape},
			key.Filter{Name: key.NameUpArrow},
			key.Filter{Name: key.NameDownArrow},
			key.Filter{Name: key.NameLeftArrow},
			key.Filter{Name: key.NameRightArrow},
			key.Filter{Name: key.NameHome},
			key.Filter{Name: key.NameEnd},
			key.Filter{Name: key.NameReturn},
			key.Filter{Name: key.NameEnter},
		)
		if !more {
			break
		}
		if ke, isKey := ev.(key.Event); isKey {
			if it, ran := m.HandleKey(ke, items); ran {
				chosen = it
				ok = true
			}
		}
	}
	return chosen, ok
}

// RegisterFocus wires the open menu into Santokki's focus.Manager with a modal
// focus trap so Tab/Shift+Tab stays contained while the menu is open.
func (m *Menu) RegisterFocus(fm *focus.Manager, bounds image.Rectangle) {
	if fm == nil || !m.Open {
		return
	}
	scope := m.TrapScope
	if scope <= 0 {
		scope = defaultTrapScope
	}
	fm.PushTrap(scope)
	fm.Register(&m.tag, bounds, 0, false)
	fm.Focus(&m.tag, true)
	fm.PopTrap()
}

// EmitA11y emits RoleMenu and RoleMenuItem nodes (including an expanded submenu
// when SubOpen is true) into col with 0 steady-state allocations.
func (m *Menu) EmitA11y(col *a11y.Collector, bounds image.Rectangle, items []Item) {
	if col == nil || !m.Open {
		return
	}
	base := m.A11yBaseID
	if base == 0 {
		base = defaultA11yBaseID
	}
	col.Begin(a11y.Node{
		ID:     base,
		Role:   a11y.RoleMenu,
		State:  a11y.StateModal | a11y.StateExpanded,
		Label:  "Menu",
		Bounds: bounds,
	})
	for i := range items {
		it := items[i]
		if it.Separator {
			continue
		}
		st := a11y.State(0)
		if i == m.Selected && !m.SubOpen {
			st |= a11y.StateSelected | a11y.StateFocused
		} else if i == m.Selected {
			st |= a11y.StateSelected
		}
		if it.Disabled {
			st |= a11y.StateDisabled
		}
		if i == m.Selected && m.SubOpen && len(it.Submenu) > 0 {
			st |= a11y.StateExpanded
		}
		col.Leaf(a11y.Node{
			ID:     base + 1 + a11y.NodeID(i),
			Role:   a11y.RoleMenuItem,
			State:  st,
			Label:  it.Label,
			Value:  it.Shortcut,
			Bounds: bounds,
		})
	}
	if sel, ok := itemAt(items, m.Selected); m.SubOpen && ok && len(sel.Submenu) > 0 {
		sub := sel.Submenu
		col.Begin(a11y.Node{
			ID:     base + 1000,
			Role:   a11y.RoleMenu,
			State:  a11y.StateExpanded,
			Label:  sel.Label,
			Bounds: bounds,
		})
		for j := range sub {
			sit := sub[j]
			if sit.Separator {
				continue
			}
			st := a11y.State(0)
			if j == m.SubSelected {
				st |= a11y.StateSelected | a11y.StateFocused
			}
			if sit.Disabled {
				st |= a11y.StateDisabled
			}
			col.Leaf(a11y.Node{
				ID:     base + 1001 + a11y.NodeID(j),
				Role:   a11y.RoleMenuItem,
				State:  st,
				Label:  sit.Label,
				Value:  sit.Shortcut,
				Bounds: bounds,
			})
		}
		col.End()
	}
	col.End()
}

// Layout renders the menu (and expanded submenu if SubOpen) with a Liquid Glass
// backdrop, crisp 1px specular hairline, separator rules, and row callbacks.
// Steady-state calls perform 0 heap allocations.
func (m *Menu) Layout(
	gtx layout.Context,
	items []Item,
	renderRow func(gtx layout.Context, item Item, selected bool, hasSubmenu bool) layout.Dimensions,
) layout.Dimensions {
	if !m.Open || len(items) == 0 {
		return layout.Dimensions{}
	}
	m.clampSelection(items)

	cardW, cardH := m.measureMenu(gtx, items)
	pos := clampAnchor(m.Anchor, image.Pt(cardW, cardH), gtx.Constraints.Max)
	m.drawCard(gtx, pos, image.Pt(cardW, cardH), items, m.Selected, &m.glassOp, renderRow)

	if sel, ok := itemAt(items, m.Selected); m.SubOpen && ok && len(sel.Submenu) > 0 {
		sub := sel.Submenu
		subW, subH := m.measureMenu(gtx, sub)
		subY := pos.Y + m.itemOffsetY(gtx, items, m.Selected)
		subX := pos.X + cardW + gtx.Dp(4)
		if subX+subW > gtx.Constraints.Max.X {
			subX = max(0, pos.X-subW-gtx.Dp(4))
		}
		subPos := clampAnchor(image.Pt(subX, subY), image.Pt(subW, subH), gtx.Constraints.Max)
		m.drawCard(gtx, subPos, image.Pt(subW, subH), sub, m.SubSelected, &m.subGlassOp, renderRow)
	}

	return layout.Dimensions{Size: image.Pt(cardW, cardH)}
}

func (m *Menu) measureMenu(gtx layout.Context, items []Item) (int, int) {
	minW := m.MinWidth
	if minW <= 0 {
		minW = defaultMinWidthDp
	}
	rowH := m.RowHeight
	if rowH <= 0 {
		rowH = defaultRowHeightDp
	}
	sepH := m.SeparatorHeight
	if sepH <= 0 {
		sepH = defaultSepHeightDp
	}
	pad := gtx.Dp(6)
	rowPx := gtx.Dp(rowH)
	sepPx := gtx.Dp(sepH)
	h := pad * 2
	for i := range items {
		if items[i].Separator {
			h += sepPx
		} else {
			h += rowPx
		}
	}
	w := min(gtx.Dp(minW), max(0, gtx.Constraints.Max.X))
	if h > gtx.Constraints.Max.Y && gtx.Constraints.Max.Y > 0 {
		h = gtx.Constraints.Max.Y
	}
	return w, h
}

func (m *Menu) itemOffsetY(gtx layout.Context, items []Item, target int) int {
	rowH := m.RowHeight
	if rowH <= 0 {
		rowH = defaultRowHeightDp
	}
	sepH := m.SeparatorHeight
	if sepH <= 0 {
		sepH = defaultSepHeightDp
	}
	rowPx := gtx.Dp(rowH)
	sepPx := gtx.Dp(sepH)
	y := gtx.Dp(6)
	for i, it := range items {
		if i >= target {
			break
		}
		if it.Separator {
			y += sepPx
		} else {
			y += rowPx
		}
	}
	return y
}

func clampAnchor(anchor, size, viewport image.Point) image.Point {
	x := anchor.X
	y := anchor.Y
	if viewport.X > 0 && x+size.X > viewport.X {
		x = max(0, viewport.X-size.X)
	}
	if viewport.Y > 0 && y+size.Y > viewport.Y {
		y = max(0, viewport.Y-size.Y)
	}
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	return image.Pt(x, y)
}

func (m *Menu) drawCard(
	gtx layout.Context,
	pos, size image.Point,
	items []Item,
	selected int,
	glassOp *paint.LiquidGlassOp,
	renderRow func(gtx layout.Context, item Item, selected bool, hasSubmenu bool) layout.Dimensions,
) {
	rad := m.CornerRadius
	if rad <= 0 {
		rad = defaultCornerDp
	}
	radPx := gtx.Dp(rad)
	pad := gtx.Dp(6)
	rowH := m.RowHeight
	if rowH <= 0 {
		rowH = defaultRowHeightDp
	}
	sepH := m.SeparatorHeight
	if sepH <= 0 {
		sepH = defaultSepHeightDp
	}
	rowPx := gtx.Dp(rowH)
	sepPx := gtx.Dp(sepH)
	rect := image.Rectangle{Max: size}

	cardOff := op.Offset(pos).Push(gtx.Ops)
	if m.GlassBackdrop && glassOp != nil {
		glassOp.Size = size
		glassOp.Params = liquidglass.ParamsForStyle(m.GlassStyle, m.Dark, 0.25, float32(radPx))
		st := clip.UniformRRect(rect, radPx).Push(gtx.Ops)
		glassOp.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		st.Pop()
	} else {
		bg := color.NRGBA{R: 24, G: 26, B: 30, A: 245}
		if !m.Dark {
			bg = color.NRGBA{R: 250, G: 250, B: 248, A: 248}
		}
		paint.FillShape(gtx.Ops, bg, clip.UniformRRect(rect, radPx).Op(gtx.Ops))
	}

	rim := color.NRGBA{R: 255, G: 255, B: 255, A: 36}
	sepCol := color.NRGBA{R: 255, G: 255, B: 255, A: 24}
	selBg := color.NRGBA{R: 232, G: 111, B: 58, A: 56}
	if !m.Dark {
		rim = color.NRGBA{R: 15, G: 23, B: 42, A: 30}
		sepCol = color.NRGBA{R: 15, G: 23, B: 42, A: 24}
		selBg = color.NRGBA{R: 184, G: 67, B: 22, A: 36}
	}
	paint.FillShape(gtx.Ops, rim, clip.Stroke{
		Path:  clip.UniformRRect(rect, radPx).Path(gtx.Ops),
		Width: 1,
	}.Op())

	innerW := max(0, size.X-2*pad)
	y := pad
	for i := range items {
		it := items[i]
		if it.Separator {
			lineY := y + sepPx/2
			paint.FillShape(gtx.Ops, sepCol, clip.Rect(image.Rect(pad, lineY, pad+innerW, lineY+1)).Op())
			y += sepPx
			continue
		}
		isSel := i == selected && !it.Disabled
		if isSel {
			paint.FillShape(gtx.Ops, selBg, clip.UniformRRect(image.Rect(pad, y, pad+innerW, y+rowPx), gtx.Dp(5)).Op(gtx.Ops))
		}
		if renderRow != nil {
			rgtx := gtx
			rgtx.Constraints = layout.Exact(image.Pt(innerW, rowPx))
			off := op.Offset(image.Pt(pad, y)).Push(gtx.Ops)
			renderRow(rgtx, it, isSel, len(it.Submenu) > 0)
			off.Pop()
		}
		y += rowPx
	}
	cardOff.Pop()
}
