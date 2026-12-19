// SPDX-License-Identifier: Apache-2.0

// Package datagrid implements a high-performance virtualized O(visible) DataGrid
// widget for 100,000+ row tables with sticky Liquid Glass column headers,
// sortable/resizable columns, interactive row selection, wheel/momentum
// scrolling, keyboard navigation, and 0 allocs/frame viewport rendering.
package datagrid

import (
	"image"
	"image/color"
	"math"

	"github.com/NullPunktsystems/santokki/io/event"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/liquidglass"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
)

// SortDir represents the sort direction of a column.
type SortDir uint8

const (
	SortNone SortDir = iota
	SortAsc
	SortDesc
)

// String returns the human-readable sort direction.
func (d SortDir) String() string {
	switch d {
	case SortAsc:
		return "Asc"
	case SortDesc:
		return "Desc"
	default:
		return "None"
	}
}

// Column describes a single column in a virtualized DataGrid.
type Column struct {
	ID        string
	Title     string
	Width     unit.Dp
	MinWidth  unit.Dp
	Sortable  bool
	Resizable bool
}

// Grid maintains state for a virtualized O(visible) DataGrid with sticky Liquid
// Glass column headers and 0 allocs/frame steady-state rendering.
type Grid struct {
	Columns       []Column
	RowCount      int
	RowHeight     unit.Dp
	HeaderHeight  unit.Dp
	SelectedRow   int
	HoveredRow    int
	HoveredCol    int
	SortCol       int
	SortDir       SortDir
	Dark          bool
	GlassStyle    liquidglass.StylePreset
	GlassBackdrop bool
	CornerRadius  unit.Dp
	ZebraStriping bool
	ShowScrollbar bool

	// ScrollY is the current vertical scroll offset in physical pixels.
	ScrollY float32
	// VelocityY is the smooth momentum scroll velocity in pixels/second.
	VelocityY float32

	headerGlassOp    paint.LiquidGlassOp
	headerTag        uint8
	bodyTag          uint8
	keyFilters       [10]event.Filter
	keyFiltersInit   bool
	focused          bool
	lastBodyH        int
	lastRowH         int
	lastHdrH         int
	lastMetric       unit.Metric
	activatedRow     int
	hasActivated     bool
	sortChanged      bool
	selectionChanged bool
}

// New creates a Grid with industrial defaults (28dp rows, 32dp sticky Dark
// Obsidian Liquid Glass header, zebra striping, proportional scrollbar).
func New(cols []Column, rowCount int) *Grid {
	return &Grid{
		Columns:       cols,
		RowCount:      max(0, rowCount),
		RowHeight:     28,
		HeaderHeight:  32,
		SelectedRow:   -1,
		HoveredRow:    -1,
		HoveredCol:    -1,
		SortCol:       -1,
		Dark:          true,
		GlassStyle:    liquidglass.StyleDarkObsidian,
		GlassBackdrop: true,
		ZebraStriping: true,
		ShowScrollbar: true,
		activatedRow:  -1,
	}
}

func (g *Grid) effectiveRowHeight(m unit.Metric) int {
	rh := g.RowHeight
	if rh <= 0 {
		rh = 28
	}
	return max(1, m.Dp(rh))
}

func (g *Grid) effectiveHeaderHeight(m unit.Metric) int {
	hh := g.HeaderHeight
	if hh <= 0 {
		hh = 32
	}
	return max(0, m.Dp(hh))
}

func (g *Grid) maxScrollPx(bodyH, rowH int) float32 {
	if g.RowCount <= 0 || bodyH <= 0 || rowH <= 0 {
		return 0
	}
	totalH := g.RowCount * rowH
	if totalH <= bodyH {
		return 0
	}
	return float32(totalH - bodyH)
}

func (g *Grid) clampScroll(bodyH, rowH int) {
	if math.IsNaN(float64(g.ScrollY)) || math.IsInf(float64(g.ScrollY), 0) {
		g.ScrollY = 0
	}
	maxS := g.maxScrollPx(bodyH, rowH)
	if g.ScrollY < 0 {
		g.ScrollY = 0
		g.VelocityY = 0
	} else if g.ScrollY > maxS {
		g.ScrollY = maxS
		g.VelocityY = 0
	}
}

// ScrollBy shifts the vertical scroll offset by deltaPx and clamps to valid bounds.
func (g *Grid) ScrollBy(deltaPx float32) {
	if math.IsNaN(float64(deltaPx)) || math.IsInf(float64(deltaPx), 0) {
		return
	}
	g.ScrollY += deltaPx
	if g.lastBodyH > 0 && g.lastRowH > 0 {
		g.clampScroll(g.lastBodyH, g.lastRowH)
	} else if g.ScrollY < 0 {
		g.ScrollY = 0
	}
}

// StepMomentum advances smooth momentum scrolling by dtSec seconds with
// exponential friction decay. Returns true while still animating.
func (g *Grid) StepMomentum(dtSec float32) bool {
	if math.IsNaN(float64(dtSec)) || math.IsInf(float64(dtSec), 0) || dtSec <= 0 {
		return false
	}
	if math.IsNaN(float64(g.VelocityY)) || math.IsInf(float64(g.VelocityY), 0) {
		g.VelocityY = 0
		return false
	}
	if g.VelocityY > -5 && g.VelocityY < 5 {
		g.VelocityY = 0
		return false
	}
	g.ScrollY += g.VelocityY * dtSec
	decay := float32(math.Exp(float64(-9.0 * dtSec)))
	g.VelocityY *= decay
	if g.lastBodyH > 0 && g.lastRowH > 0 {
		g.clampScroll(g.lastBodyH, g.lastRowH)
	} else if g.ScrollY < 0 {
		g.ScrollY = 0
		g.VelocityY = 0
	}
	return g.VelocityY <= -5 || g.VelocityY >= 5
}

// ToggleSort cycles sort direction on column col (None -> Asc -> Desc -> None).
func (g *Grid) ToggleSort(col int) (int, SortDir) {
	if col < 0 || col >= len(g.Columns) || !g.Columns[col].Sortable {
		return g.SortCol, g.SortDir
	}
	if g.SortCol != col {
		g.SortCol = col
		g.SortDir = SortAsc
		g.sortChanged = true
		return g.SortCol, g.SortDir
	}
	switch g.SortDir {
	case SortNone:
		g.SortDir = SortAsc
	case SortAsc:
		g.SortDir = SortDesc
	default:
		g.SortDir = SortNone
		g.SortCol = -1
	}
	g.sortChanged = true
	return g.SortCol, g.SortDir
}

// SelectRow selects row (clamped to [0, RowCount-1]) and scrolls it into view.
func (g *Grid) SelectRow(row int) bool {
	if g.RowCount <= 0 {
		g.SelectedRow = -1
		return false
	}
	if row < 0 {
		row = 0
	} else if row >= g.RowCount {
		row = g.RowCount - 1
	}
	changed := g.SelectedRow != row
	g.SelectedRow = row
	if g.lastBodyH > 0 && g.lastRowH > 0 {
		g.EnsureRowVisible(row, g.lastBodyH, g.lastRowH)
	}
	if changed {
		g.selectionChanged = true
	}
	return changed
}

// SortChanged reports and clears whether the sort column or direction changed
// since the last check.
func (g *Grid) SortChanged() bool {
	c := g.sortChanged
	g.sortChanged = false
	return c
}

// SelectionChanged reports and clears whether SelectedRow changed since the last check.
func (g *Grid) SelectionChanged() bool {
	c := g.selectionChanged
	g.selectionChanged = false
	return c
}

// Activated reports and clears the row index activated via Enter/Space.
func (g *Grid) Activated() (int, bool) {
	if !g.hasActivated {
		return -1, false
	}
	r := g.activatedRow
	g.hasActivated = false
	g.activatedRow = -1
	return r, true
}

// ResizeColumn adjusts column col's width by deltaDp, respecting MinWidth.
func (g *Grid) ResizeColumn(col int, deltaDp unit.Dp) unit.Dp {
	if col < 0 || col >= len(g.Columns) || !g.Columns[col].Resizable {
		return 0
	}
	c := &g.Columns[col]
	minW := c.MinWidth
	if minW <= 0 {
		minW = 40
	}
	next := c.Width + deltaDp
	if math.IsNaN(float64(next)) || math.IsInf(float64(next), 0) {
		return c.Width
	}
	if next < minW {
		next = minW
	}
	c.Width = next
	return c.Width
}

// VisibleRange returns the half-open row index range [first, last) visible
// inside a body viewport of height bodyH pixels with row height rowH pixels.
// Runs in O(1) time regardless of RowCount (e.g. 100k+ rows).
func (g *Grid) VisibleRange(bodyH, rowH int) (first, last int) {
	if g.RowCount <= 0 || bodyH <= 0 || rowH <= 0 {
		return 0, 0
	}
	g.clampScroll(bodyH, rowH)
	first = int(g.ScrollY) / rowH
	if first < 0 {
		first = 0
	}
	if first >= g.RowCount {
		return g.RowCount, g.RowCount
	}
	visible := (bodyH + rowH - 1) / rowH
	last = min(g.RowCount, first+visible+1)
	return first, last
}

// EnsureRowVisible adjusts ScrollY minimally so row is fully inside bodyH.
func (g *Grid) EnsureRowVisible(row, bodyH, rowH int) {
	if row < 0 || row >= g.RowCount || bodyH <= 0 || rowH <= 0 {
		return
	}
	top := float32(row * rowH)
	bot := float32((row + 1) * rowH)
	if top < g.ScrollY {
		g.ScrollY = top
	} else if bot > g.ScrollY+float32(bodyH) {
		g.ScrollY = bot - float32(bodyH)
	}
	g.clampScroll(bodyH, rowH)
}

// HandleKey processes Up, Down, PageUp, PageDown, Home, End, and Enter/Space
// navigation keys, updating SelectedRow and scrolling the selection into view.
func (g *Grid) HandleKey(ev key.Event) bool {
	if ev.State != key.Press || g.RowCount <= 0 {
		return false
	}
	bodyH := max(1, g.lastBodyH)
	rowH := max(1, g.lastRowH)
	pageRows := max(1, bodyH/rowH)

	cur := g.SelectedRow
	next := cur
	switch ev.Name {
	case key.NameDownArrow:
		if cur < 0 {
			next = 0
		} else {
			next = min(g.RowCount-1, cur+1)
		}
	case key.NameUpArrow:
		if cur < 0 {
			next = 0
		} else {
			next = max(0, cur-1)
		}
	case key.NamePageDown:
		if cur < 0 {
			next = 0
		} else {
			next = min(g.RowCount-1, cur+pageRows)
		}
	case key.NamePageUp:
		if cur < 0 {
			next = 0
		} else {
			next = max(0, cur-pageRows)
		}
	case key.NameHome:
		next = 0
	case key.NameEnd:
		next = g.RowCount - 1
	case key.NameReturn, key.NameEnter, key.NameSpace:
		if cur >= 0 && cur < g.RowCount {
			g.activatedRow = cur
			g.hasActivated = true
			return true
		}
		return false
	default:
		return false
	}
	if g.SelectedRow != next {
		g.selectionChanged = true
	}
	g.SelectedRow = next
	g.EnsureRowVisible(next, bodyH, rowH)
	return true
}

func (g *Grid) columnAtX(x float32, m unit.Metric) int {
	if x < 0 {
		return -1
	}
	cur := 0
	ix := int(x)
	for ci := range g.Columns {
		cw := max(1, m.Dp(g.Columns[ci].Width))
		if ix >= cur && ix < cur+cw {
			return ci
		}
		cur += cw
	}
	return -1
}

func (g *Grid) rowAtBodyY(y float32, rowH int) int {
	if y < 0 || rowH <= 0 || g.RowCount <= 0 {
		return -1
	}
	row := (int(y) + int(g.ScrollY)) / rowH
	if row < 0 || row >= g.RowCount {
		return -1
	}
	return row
}

// Focused reports whether the grid body currently holds keyboard focus.
func (g *Grid) Focused() bool { return g.focused }

// Update processes header clicks (column sort), body wheel/trackpad scrolling,
// row hover/click selection, and keyboard navigation events.
func (g *Grid) Update(gtx layout.Context) {
	rowH := g.effectiveRowHeight(gtx.Metric)

	// Header pointer interactions (hover & click-to-sort).
	for {
		ev, ok := gtx.Event(pointer.Filter{
			Target: &g.headerTag,
			Kinds:  pointer.Press | pointer.Move | pointer.Enter | pointer.Leave | pointer.Cancel,
		})
		if !ok {
			break
		}
		pe, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch pe.Kind {
		case pointer.Move, pointer.Enter:
			g.HoveredCol = g.columnAtX(pe.Position.X, gtx.Metric)
		case pointer.Leave, pointer.Cancel:
			g.HoveredCol = -1
		case pointer.Press:
			if pe.Buttons.Contain(pointer.ButtonPrimary) {
				if ci := g.columnAtX(pe.Position.X, gtx.Metric); ci >= 0 {
					g.ToggleSort(ci)
				}
			}
		}
	}

	// Body pointer interactions (scroll, hover, click-to-select).
	for {
		ev, ok := gtx.Event(pointer.Filter{
			Target:  &g.bodyTag,
			Kinds:   pointer.Press | pointer.Move | pointer.Enter | pointer.Leave | pointer.Cancel | pointer.Scroll,
			ScrollY: pointer.ScrollRange{Min: -1_000_000, Max: 1_000_000},
		})
		if !ok {
			break
		}
		pe, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch pe.Kind {
		case pointer.Scroll:
			g.ScrollBy(pe.Scroll.Y)
		case pointer.Move, pointer.Enter:
			g.HoveredRow = g.rowAtBodyY(pe.Position.Y, rowH)
		case pointer.Leave, pointer.Cancel:
			g.HoveredRow = -1
		case pointer.Press:
			if pe.Buttons.Contain(pointer.ButtonPrimary) {
				if row := g.rowAtBodyY(pe.Position.Y, rowH); row >= 0 {
					g.SelectRow(row)
				}
				gtx.Execute(key.FocusCmd{Tag: &g.bodyTag})
			}
		}
	}

	// Keyboard navigation when the grid body holds focus.
	if !g.keyFiltersInit {
		g.keyFilters = [10]event.Filter{
			key.FocusFilter{Target: &g.bodyTag},
			key.Filter{Focus: &g.bodyTag, Name: key.NameDownArrow},
			key.Filter{Focus: &g.bodyTag, Name: key.NameUpArrow},
			key.Filter{Focus: &g.bodyTag, Name: key.NamePageDown},
			key.Filter{Focus: &g.bodyTag, Name: key.NamePageUp},
			key.Filter{Focus: &g.bodyTag, Name: key.NameHome},
			key.Filter{Focus: &g.bodyTag, Name: key.NameEnd},
			key.Filter{Focus: &g.bodyTag, Name: key.NameReturn},
			key.Filter{Focus: &g.bodyTag, Name: key.NameEnter},
			key.Filter{Focus: &g.bodyTag, Name: key.NameSpace},
		}
		g.keyFiltersInit = true
	}
	for {
		ev, ok := gtx.Event(g.keyFilters[:]...)
		if !ok {
			break
		}
		switch ev := ev.(type) {
		case key.FocusEvent:
			g.focused = ev.Focus
		case key.Event:
			g.HandleKey(ev)
		}
	}
}

func fillRect(ops *op.Ops, r image.Rectangle, col color.NRGBA) {
	if r.Empty() || col.A == 0 {
		return
	}
	cl := clip.Rect(r).Push(ops)
	paint.ColorOp{Color: col}.Add(ops)
	paint.PaintOp{}.Add(ops)
	cl.Pop()
}

// Layout renders the virtualized O(visible) body and sticky Liquid Glass column
// header in O(visible) time and 0 heap allocations per frame.
func (g *Grid) Layout(
	gtx layout.Context,
	renderHeader func(gtx layout.Context, col int, c Column, dir SortDir) layout.Dimensions,
	renderCell func(gtx layout.Context, row, col int, selected bool) layout.Dimensions,
) layout.Dimensions {
	sz := gtx.Constraints.Max
	if sz.X <= 0 || sz.Y <= 0 {
		return layout.Dimensions{}
	}
	rowH := g.effectiveRowHeight(gtx.Metric)
	hdrH := min(sz.Y, g.effectiveHeaderHeight(gtx.Metric))
	bodyH := max(0, sz.Y-hdrH)
	g.lastBodyH = bodyH
	g.lastRowH = rowH
	g.lastHdrH = hdrH
	g.lastMetric = gtx.Metric

	g.Update(gtx)

	var (
		zebraCol   = color.NRGBA{R: 255, G: 255, B: 255, A: 8}
		hoverCol   = color.NRGBA{R: 255, G: 255, B: 255, A: 18}
		selBgCol   = color.NRGBA{R: 232, G: 111, B: 58, A: 48}
		accentCol  = color.NRGBA{R: 232, G: 111, B: 58, A: 255}
		sepCol     = color.NRGBA{R: 255, G: 255, B: 255, A: 20}
		hdrBgCol   = color.NRGBA{R: 24, G: 26, B: 32, A: 235}
		hdrHover   = color.NRGBA{R: 255, G: 255, B: 255, A: 22}
		trackCol   = color.NRGBA{R: 255, G: 255, B: 255, A: 14}
		thumbCol   = color.NRGBA{R: 255, G: 255, B: 255, A: 82}
	)
	if !g.Dark {
		zebraCol = color.NRGBA{R: 15, G: 23, B: 42, A: 7}
		hoverCol = color.NRGBA{R: 15, G: 23, B: 42, A: 16}
		selBgCol = color.NRGBA{R: 184, G: 67, B: 22, A: 34}
		accentCol = color.NRGBA{R: 184, G: 67, B: 22, A: 255}
		sepCol = color.NRGBA{R: 15, G: 23, B: 42, A: 22}
		hdrBgCol = color.NRGBA{R: 245, G: 246, B: 248, A: 242}
		hdrHover = color.NRGBA{R: 15, G: 23, B: 42, A: 16}
		trackCol = color.NRGBA{R: 15, G: 23, B: 42, A: 14}
		thumbCol = color.NRGBA{R: 15, G: 23, B: 42, A: 72}
	}

	// 1. Virtualized O(visible) Body clipped to Y=hdrH..sz.Y.
	if bodyH > 0 {
		bodyOff := op.Offset(image.Pt(0, hdrH)).Push(gtx.Ops)
		bodyClip := clip.Rect{Max: image.Pt(sz.X, bodyH)}.Push(gtx.Ops)
		event.Op(gtx.Ops, &g.bodyTag)

		if g.RowCount > 0 {
			first, last := g.VisibleRange(bodyH, rowH)
			scrollPx := int(g.ScrollY)
			selBarW := max(2, gtx.Dp(3))

			for row := first; row < last; row++ {
				ry := row*rowH - scrollPx
				rowRect := image.Rect(0, ry, sz.X, ry+rowH)
				selected := row == g.SelectedRow
				if selected {
					fillRect(gtx.Ops, rowRect, selBgCol)
					fillRect(gtx.Ops, image.Rect(0, ry, selBarW, ry+rowH), accentCol)
				} else if row == g.HoveredRow {
					fillRect(gtx.Ops, rowRect, hoverCol)
				} else if g.ZebraStriping && row&1 == 1 {
					fillRect(gtx.Ops, rowRect, zebraCol)
				}
				fillRect(gtx.Ops, image.Rect(0, ry+rowH-1, sz.X, ry+rowH), sepCol)

				if renderCell != nil {
					x := 0
					for ci := range g.Columns {
						cw := max(1, gtx.Dp(g.Columns[ci].Width))
						if x >= sz.X {
							break
						}
						tr := op.Offset(image.Pt(x, ry)).Push(gtx.Ops)
						cgtx := gtx
						cgtx.Constraints = layout.Exact(image.Pt(cw, rowH))
						renderCell(cgtx, row, ci, selected)
						tr.Pop()
						x += cw
					}
				}
			}

			// Proportional vertical scrollbar thumb.
			totalH := g.RowCount * rowH
			if g.ShowScrollbar && totalH > bodyH {
				sbW := max(4, gtx.Dp(6))
				sbX := sz.X - sbW - gtx.Dp(2)
				if sbX > 0 {
					fillRect(gtx.Ops, image.Rect(sbX, 0, sbX+sbW, bodyH), trackCol)
					thumbH := max(gtx.Dp(24), int(int64(bodyH)*int64(bodyH)/int64(totalH)))
					if thumbH > bodyH {
						thumbH = bodyH
					}
					maxScroll := g.maxScrollPx(bodyH, rowH)
					thumbY := 0
					if maxScroll > 0 {
						thumbY = int(float32(bodyH-thumbH) * (g.ScrollY / maxScroll))
					}
					fillRect(gtx.Ops, image.Rect(sbX, thumbY, sbX+sbW, thumbY+thumbH), thumbCol)
				}
			}
		}

		bodyClip.Pop()
		bodyOff.Pop()
	}

	// 2. Sticky Liquid Glass Column Header pinned at Y=0..hdrH.
	if hdrH > 0 {
		hdrRect := image.Rectangle{Max: image.Pt(sz.X, hdrH)}
		cl := clip.Rect(hdrRect).Push(gtx.Ops)
		event.Op(gtx.Ops, &g.headerTag)

		if g.GlassBackdrop {
			g.headerGlassOp.Size = hdrRect.Size()
			radPx := float32(gtx.Dp(g.CornerRadius))
			g.headerGlassOp.Params = liquidglass.ParamsForStyle(g.GlassStyle, g.Dark, 0.30, radPx)
			g.headerGlassOp.Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
		} else {
			fillRect(gtx.Ops, hdrRect, hdrBgCol)
		}

		// Bottom sticky header rim hairline.
		fillRect(gtx.Ops, image.Rect(0, hdrH-1, sz.X, hdrH), sepCol)

		x := 0
		for ci := range g.Columns {
			col := g.Columns[ci]
			cw := max(1, gtx.Dp(col.Width))
			if x >= sz.X {
				break
			}
			if ci == g.HoveredCol && col.Sortable {
				fillRect(gtx.Ops, image.Rect(x, 0, min(sz.X, x+cw), hdrH-1), hdrHover)
			}
			dir := SortNone
			if g.SortCol == ci {
				dir = g.SortDir
				// Active sort indicator bar (top edge for Asc, bottom edge for Desc).
				indH := max(2, gtx.Dp(2))
				if dir == SortAsc {
					fillRect(gtx.Ops, image.Rect(x, 0, min(sz.X, x+cw), indH), accentCol)
				} else if dir == SortDesc {
					fillRect(gtx.Ops, image.Rect(x, hdrH-indH, min(sz.X, x+cw), hdrH), accentCol)
				}
			}
			if renderHeader != nil {
				tr := op.Offset(image.Pt(x, 0)).Push(gtx.Ops)
				cgtx := gtx
				cgtx.Constraints = layout.Exact(image.Pt(cw, hdrH))
				renderHeader(cgtx, ci, col, dir)
				tr.Pop()
			}
			// Vertical column divider hairline.
			if x+cw < sz.X {
				fillRect(gtx.Ops, image.Rect(x+cw-1, gtx.Dp(6), x+cw, max(gtx.Dp(6), hdrH-gtx.Dp(6))), sepCol)
			}
			x += cw
		}
		cl.Pop()
	}

	return layout.Dimensions{Size: sz}
}
