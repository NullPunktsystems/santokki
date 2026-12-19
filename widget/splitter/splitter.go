// SPDX-License-Identifier: Apache-2.0

// Package splitter implements a zero-allocation interactive resizable horizontal
// or vertical split-pane widget with drag handle hover/active visual states,
// min/max ratio and pixel clamping, double-click snap-to-default, resize cursor
// hints, and 0 allocs/frame steady-state layout.
package splitter

import (
	"image"
	"image/color"
	"math"
	"time"

	"github.com/NullPunktsystems/santokki/io/event"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
)

const (
	defaultBarDp             = unit.Dp(6)
	defaultRatio             = float32(0.5)
	defaultDoubleClickWindow = 350 * time.Millisecond
)

// HandleState describes the interactive visual state of the splitter drag handle.
type HandleState uint8

const (
	HandleIdle HandleState = iota
	HandleHovered
	HandleActive
)

// String returns the human-readable handle state name.
func (h HandleState) String() string {
	switch h {
	case HandleIdle:
		return "Idle"
	case HandleHovered:
		return "Hovered"
	case HandleActive:
		return "Active"
	default:
		return "Unknown"
	}
}

// Split holds interactive state for a two-pane resizable splitter.
type Split struct {
	// Axis selects Horizontal (left/right) or Vertical (top/bottom) splitting.
	Axis layout.Axis
	// Ratio is the fraction of available space assigned to the first pane in [0, 1].
	Ratio float32
	// DefaultRatio is the ratio restored on double-click (defaults to 0.5 when <= 0).
	DefaultRatio float32
	// MinRatio optionally clamps Ratio from below in (0, 1] when > 0.
	MinRatio float32
	// MaxRatio optionally clamps Ratio from above in (0, 1] when > 0.
	MaxRatio float32
	// Bar is the draggable divider thickness (defaults to 6dp when <= 0).
	Bar unit.Dp
	// MinFirst is the minimum main-axis size of the first pane.
	MinFirst unit.Dp
	// MinSecond is the minimum main-axis size of the second pane.
	MinSecond unit.Dp
	// DoubleClickWindow is the maximum interval between clicks to trigger Reset
	// (defaults to 350ms when <= 0).
	DoubleClickWindow time.Duration

	// Dark selects the Precision Dark palette for the built-in default handle
	// (false selects Technical Daylight).
	Dark bool
	// HandleColor, HoverColor, and ActiveColor optionally override the built-in
	// drag handle colors when non-zero (A > 0).
	HandleColor color.NRGBA
	HoverColor  color.NRGBA
	ActiveColor color.NRGBA

	drag           bool
	dragID         pointer.ID
	dragStartPos   float32
	dragStartRatio float32
	dragMoved      bool
	lastClickAt    time.Time
	hovered        bool
	lastTotal      int
}

// New creates a Split with the given axis and initial ratio (clamped to [0, 1]).
func New(axis layout.Axis, ratio float32) *Split {
	r := sanitizeRatio(ratio)
	return &Split{
		Axis:         axis,
		Ratio:        r,
		DefaultRatio: r,
		Bar:          defaultBarDp,
		Dark:         true,
	}
}

func sanitizeRatio(r float32) float32 {
	if math.IsNaN(float64(r)) || math.IsInf(float64(r), 0) {
		return defaultRatio
	}
	if r < 0 {
		return 0
	}
	if r > 1 {
		return 1
	}
	return r
}

func isValidRatioBound(r float32) bool {
	return r > 0 && !math.IsNaN(float64(r)) && !math.IsInf(float64(r), 0)
}

// Dragging reports whether the divider handle is actively being dragged.
func (s *Split) Dragging() bool { return s.drag }

// Hovered reports whether a pointer is currently hovering the divider handle.
func (s *Split) Hovered() bool { return s.hovered }

// State returns the current interactive visual state of the drag handle.
func (s *Split) State() HandleState {
	if s.drag {
		return HandleActive
	}
	if s.hovered {
		return HandleHovered
	}
	return HandleIdle
}

// SetRatio sets Ratio safely, clamping NaN/Inf/out-of-range values to [0, 1]
// and enforcing configured MinRatio/MaxRatio bounds.
func (s *Split) SetRatio(r float32) {
	r = sanitizeRatio(r)
	r = s.clampRatioBounds(r)
	s.Ratio = r
}

// Reset restores Ratio to DefaultRatio (or 0.5 if DefaultRatio <= 0),
// respecting MinRatio/MaxRatio bounds.
func (s *Split) Reset() {
	def := s.DefaultRatio
	if def <= 0 || math.IsNaN(float64(def)) || math.IsInf(float64(def), 0) {
		def = defaultRatio
	}
	s.Ratio = s.clampRatioBounds(sanitizeRatio(def))
}

func (s *Split) clampRatioBounds(r float32) float32 {
	lo := float32(0)
	hi := float32(1)
	if isValidRatioBound(s.MinRatio) {
		lo = sanitizeRatio(s.MinRatio)
	}
	if isValidRatioBound(s.MaxRatio) {
		hi = sanitizeRatio(s.MaxRatio)
	}
	if lo > hi {
		return lo
	}
	if r < lo {
		return lo
	}
	if r > hi {
		return hi
	}
	return r
}

func (s *Split) effectiveBar(m unit.Metric) int {
	b := s.Bar
	if b <= 0 {
		b = defaultBarDp
	}
	return max(1, m.Dp(b))
}

func (s *Split) effectiveDoubleClickWindow() time.Duration {
	if s.DoubleClickWindow > 0 {
		return s.DoubleClickWindow
	}
	return defaultDoubleClickWindow
}

// ClampRatio clamps s.Ratio to satisfy MinRatio, MaxRatio, MinFirst, MinSecond,
// and Bar within totalPx.
func (s *Split) ClampRatio(totalPx int, m unit.Metric) float32 {
	r := sanitizeRatio(s.Ratio)
	lo := float32(0)
	hi := float32(1)
	if isValidRatioBound(s.MinRatio) {
		lo = sanitizeRatio(s.MinRatio)
	}
	if isValidRatioBound(s.MaxRatio) {
		hi = sanitizeRatio(s.MaxRatio)
	}

	barPx := s.effectiveBar(m)
	avail := totalPx - barPx
	if avail > 0 {
		min1 := max(0, m.Dp(s.MinFirst))
		min2 := max(0, m.Dp(s.MinSecond))
		if min1+min2 >= avail {
			if sum := min1 + min2; sum > 0 {
				r = float32(min1) / float32(sum)
			}
			r = s.clampRatioBounds(r)
			s.Ratio = r
			return r
		}
		pxLo := float32(min1) / float32(avail)
		pxHi := float32(avail-min2) / float32(avail)
		if pxLo > lo {
			lo = pxLo
		}
		if pxHi < hi {
			hi = pxHi
		}
	}

	if lo > hi {
		r = lo
	} else if r < lo {
		r = lo
	} else if r > hi {
		r = hi
	}
	s.Ratio = r
	return r
}

func (s *Split) axisCoord(p pointer.Event) float32 {
	if s.Axis == layout.Vertical {
		return p.Position.Y
	}
	return p.Position.X
}

// Update processes pointer events for the divider handle and returns true if Ratio changed.
func (s *Split) Update(gtx layout.Context) bool {
	changed := false
	barPx := s.effectiveBar(gtx.Metric)
	avail := s.lastTotal - barPx
	for {
		ev, ok := gtx.Event(pointer.Filter{
			Target: s,
			Kinds:  pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel | pointer.Enter | pointer.Leave,
		})
		if !ok {
			break
		}
		pe, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch pe.Kind {
		case pointer.Enter:
			s.hovered = true
		case pointer.Leave:
			s.hovered = false
		case pointer.Press:
			if pe.Buttons.Contain(pointer.ButtonPrimary) {
				s.drag = true
				s.dragID = pe.PointerID
				s.dragStartPos = s.axisCoord(pe)
				s.dragStartRatio = sanitizeRatio(s.Ratio)
				s.dragMoved = false
			}
		case pointer.Drag:
			if s.drag && pe.PointerID == s.dragID && avail > 0 {
				delta := s.axisCoord(pe) - s.dragStartPos
				if delta > 2 || delta < -2 {
					s.dragMoved = true
				}
				prev := s.Ratio
				s.Ratio = s.dragStartRatio + delta/float32(avail)
				s.ClampRatio(s.lastTotal, gtx.Metric)
				if s.Ratio != prev {
					changed = true
				}
			}
		case pointer.Release:
			if s.drag && pe.PointerID == s.dragID {
				s.drag = false
				if !s.dragMoved {
					now := gtx.Now
					if !s.lastClickAt.IsZero() && now.Sub(s.lastClickAt) <= s.effectiveDoubleClickWindow() {
						prev := s.Ratio
						s.Reset()
						s.ClampRatio(s.lastTotal, gtx.Metric)
						s.lastClickAt = time.Time{}
						if s.Ratio != prev {
							changed = true
						}
					} else {
						s.lastClickAt = now
					}
				}
			}
		case pointer.Cancel:
			s.drag = false
			s.hovered = false
		}
	}
	return changed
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

func (s *Split) drawDefaultHandle(gtx layout.Context, barSize image.Point) {
	if barSize.X <= 0 || barSize.Y <= 0 {
		return
	}
	st := s.State()

	var trackCol, gripCol color.NRGBA
	switch st {
	case HandleActive:
		if s.ActiveColor.A > 0 {
			trackCol = s.ActiveColor
		} else if s.Dark {
			trackCol = color.NRGBA{R: 232, G: 111, B: 58, A: 88}
		} else {
			trackCol = color.NRGBA{R: 184, G: 67, B: 22, A: 72}
		}
		if s.Dark {
			gripCol = color.NRGBA{R: 245, G: 132, B: 82, A: 255}
		} else {
			gripCol = color.NRGBA{R: 184, G: 67, B: 22, A: 255}
		}
	case HandleHovered:
		if s.HoverColor.A > 0 {
			trackCol = s.HoverColor
		} else if s.Dark {
			trackCol = color.NRGBA{R: 232, G: 111, B: 58, A: 40}
		} else {
			trackCol = color.NRGBA{R: 184, G: 67, B: 22, A: 32}
		}
		if s.Dark {
			gripCol = color.NRGBA{R: 232, G: 111, B: 58, A: 220}
		} else {
			gripCol = color.NRGBA{R: 184, G: 67, B: 22, A: 210}
		}
	default:
		if s.HandleColor.A > 0 {
			trackCol = s.HandleColor
		} else if s.Dark {
			trackCol = color.NRGBA{R: 255, G: 255, B: 255, A: 18}
		} else {
			trackCol = color.NRGBA{R: 15, G: 23, B: 42, A: 20}
		}
		if s.Dark {
			gripCol = color.NRGBA{R: 255, G: 255, B: 255, A: 72}
		} else {
			gripCol = color.NRGBA{R: 15, G: 23, B: 42, A: 72}
		}
	}

	// Subtle divider track.
	fillRect(gtx.Ops, image.Rectangle{Max: barSize}, trackCol)

	// Centered grip pill along the divider cross-axis.
	gripLen := gtx.Dp(28)
	if st == HandleActive {
		gripLen = gtx.Dp(40)
	} else if st == HandleHovered {
		gripLen = gtx.Dp(34)
	}
	gripThick := max(2, gtx.Dp(2))
	if s.Axis == layout.Vertical {
		gl := min(gripLen, max(0, barSize.X-8))
		gt := min(gripThick, barSize.Y)
		x0 := (barSize.X - gl) / 2
		y0 := (barSize.Y - gt) / 2
		fillRect(gtx.Ops, image.Rect(x0, y0, x0+gl, y0+gt), gripCol)
	} else {
		gl := min(gripLen, max(0, barSize.Y-8))
		gt := min(gripThick, barSize.X)
		x0 := (barSize.X - gt) / 2
		y0 := (barSize.Y - gl) / 2
		fillRect(gtx.Ops, image.Rect(x0, y0, x0+gt, y0+gl), gripCol)
	}
}

// Layout lays out first, optional handle (or built-in hover/active handle when nil),
// and second panes inside gtx.Constraints.Max.
// Steady-state execution performs 0 heap allocations per frame.
func (s *Split) Layout(gtx layout.Context, first, second, handle layout.Widget) layout.Dimensions {
	size := gtx.Constraints.Max
	if size.X <= 0 || size.Y <= 0 {
		return layout.Dimensions{Size: image.Point{}}
	}

	totalPx := size.X
	if s.Axis == layout.Vertical {
		totalPx = size.Y
	}
	s.lastTotal = totalPx
	s.Update(gtx)

	barPx := s.effectiveBar(gtx.Metric)
	if barPx > totalPx {
		barPx = totalPx
	}
	avail := totalPx - barPx
	ratio := s.ClampRatio(totalPx, gtx.Metric)
	firstPx := int(math.Round(float64(ratio) * float64(avail)))
	if firstPx < 0 {
		firstPx = 0
	} else if firstPx > avail {
		firstPx = avail
	}
	secondPx := avail - firstPx

	var firstSize, barSize, secondSize image.Point
	var barOff, secondOff image.Point
	cursor := pointer.CursorColResize
	if s.Axis == layout.Vertical {
		firstSize = image.Pt(size.X, firstPx)
		barSize = image.Pt(size.X, barPx)
		secondSize = image.Pt(size.X, secondPx)
		barOff = image.Pt(0, firstPx)
		secondOff = image.Pt(0, firstPx+barPx)
		cursor = pointer.CursorRowResize
	} else {
		firstSize = image.Pt(firstPx, size.Y)
		barSize = image.Pt(barPx, size.Y)
		secondSize = image.Pt(secondPx, size.Y)
		barOff = image.Pt(firstPx, 0)
		secondOff = image.Pt(firstPx+barPx, 0)
	}

	if first != nil && firstSize.X > 0 && firstSize.Y > 0 {
		cgtx := gtx
		cgtx.Constraints = layout.Exact(firstSize)
		st := clip.Rect{Max: firstSize}.Push(gtx.Ops)
		first(cgtx)
		st.Pop()
	}

	// Interactive divider handle region.
	{
		off := op.Offset(barOff).Push(gtx.Ops)
		st := clip.Rect{Max: barSize}.Push(gtx.Ops)
		event.Op(gtx.Ops, s)
		cursor.Add(gtx.Ops)
		if handle != nil && barSize.X > 0 && barSize.Y > 0 {
			hgtx := gtx
			hgtx.Constraints = layout.Exact(barSize)
			handle(hgtx)
		} else {
			s.drawDefaultHandle(gtx, barSize)
		}
		st.Pop()
		off.Pop()
	}

	if second != nil && secondSize.X > 0 && secondSize.Y > 0 {
		off := op.Offset(secondOff).Push(gtx.Ops)
		st := clip.Rect{Max: secondSize}.Push(gtx.Ops)
		cgtx := gtx
		cgtx.Constraints = layout.Exact(secondSize)
		second(cgtx)
		st.Pop()
		off.Pop()
	}

	return layout.Dimensions{Size: size}
}
