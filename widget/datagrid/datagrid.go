// SPDX-License-Identifier: Unlicense OR MIT

// Package datagrid implements a virtualized O(visible) DataGrid widget for
// 100k+ row tables with sticky headers, sortable/resizable columns, keyboard
// row navigation, smooth momentum scrolling, and 0 allocs/frame steady-state.
package datagrid

import (
	"image"
	"math"

	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/unit"
)

// SortDir represents the sort direction of a column.
type SortDir uint8

const (
	SortNone SortDir = iota
	SortAsc
	SortDesc
)

// Column describes a single column in a virtualized DataGrid.
type Column struct {
	ID        string
	Title     string
	Width     unit.Dp
	MinWidth  unit.Dp
	Sortable  bool
	Resizable bool
}

// Grid maintains state for a virtualized O(visible) DataGrid.
type Grid struct {
	Columns      []Column
	RowCount     int
	RowHeight    unit.Dp
	HeaderHeight unit.Dp
	SelectedRow  int
	SortCol      int
	SortDir      SortDir

	// ScrollY is the current vertical scroll offset in physical pixels.
	ScrollY float32
	// VelocityY is the smooth momentum scroll velocity in pixels/second.
	VelocityY float32

	lastBodyH int
	lastRowH  int
}

// New creates a Grid with sensible industrial defaults (28dp rows, 32dp sticky header).
func New(cols []Column, rowCount int) *Grid {
	return &Grid{
		Columns:      cols,
		RowCount:     max(0, rowCount),
		RowHeight:    28,
		HeaderHeight: 32,
		SelectedRow:  -1,
		SortCol:      -1,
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
	return g.SortCol, g.SortDir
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

// HandleKey processes Up, Down, PageUp, PageDown, Home, and End navigation
// keys, updating SelectedRow and scrolling the selection into view.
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
	default:
		return false
	}
	g.SelectedRow = next
	g.EnsureRowVisible(next, bodyH, rowH)
	return true
}

// Layout renders the sticky header and ONLY the visible virtualized rows
// [first..last) in O(visible) time and 0 heap allocations per frame.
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

	// 1. Sticky Header pinned at Y=0..hdrH.
	if hdrH > 0 && renderHeader != nil {
		cl := clip.Rect{Max: image.Pt(sz.X, hdrH)}.Push(gtx.Ops)
		x := 0
		for ci := range g.Columns {
			col := g.Columns[ci]
			cw := max(1, gtx.Dp(col.Width))
			if x >= sz.X {
				break
			}
			dir := SortNone
			if g.SortCol == ci {
				dir = g.SortDir
			}
			tr := op.Offset(image.Pt(x, 0)).Push(gtx.Ops)
			cgtx := gtx
			cgtx.Constraints = layout.Exact(image.Pt(cw, hdrH))
			renderHeader(cgtx, ci, col, dir)
			tr.Pop()
			x += cw
		}
		cl.Pop()
	}

	// 2. Virtualized O(visible) Body clipped to Y=hdrH..sz.Y.
	if bodyH > 0 && renderCell != nil && g.RowCount > 0 {
		first, last := g.VisibleRange(bodyH, rowH)
		bodyClip := clip.Rect{Min: image.Pt(0, hdrH), Max: sz}.Push(gtx.Ops)
		scrollPx := int(g.ScrollY)

		for row := first; row < last; row++ {
			ry := hdrH + row*rowH - scrollPx
			selected := row == g.SelectedRow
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
		bodyClip.Pop()
	}

	return layout.Dimensions{Size: sz}
}
