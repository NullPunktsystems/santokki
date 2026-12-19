// SPDX-License-Identifier: Unlicense OR MIT

// Package splitter implements a draggable horizontal or vertical split-pane
// widget with minimum-pane-size clamping, double-click ratio reset, resize
// cursor hints, and 0 allocs/frame steady-state layout.
package splitter

import (
	"image"
	"math"
	"time"

	"github.com/NullPunktsystems/santokki/io/event"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/unit"
)

const (
	defaultBarDp             = unit.Dp(6)
	defaultRatio             = float32(0.5)
	defaultDoubleClickWindow = 350 * time.Millisecond
)

// Split holds interactive state for a two-pane resizable splitter.
type Split struct {
	// Axis selects Horizontal (left/right) or Vertical (top/bottom) splitting.
	Axis layout.Axis
	// Ratio is the fraction of available space assigned to the first pane in [0, 1].
	Ratio float32
	// DefaultRatio is the ratio restored on double-click (defaults to 0.5 when <= 0).
	DefaultRatio float32
	// Bar is the draggable divider thickness (defaults to 6dp when <= 0).
	Bar unit.Dp
	// MinFirst is the minimum main-axis size of the first pane.
	MinFirst unit.Dp
	// MinSecond is the minimum main-axis size of the second pane.
	MinSecond unit.Dp
	// DoubleClickWindow is the maximum interval between clicks to trigger Reset
	// (defaults to 350ms when <= 0).
	DoubleClickWindow time.Duration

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

// Dragging reports whether the divider handle is actively being dragged.
func (s *Split) Dragging() bool { return s.drag }

// Hovered reports whether a pointer is currently hovering the divider handle.
func (s *Split) Hovered() bool { return s.hovered }

// SetRatio sets Ratio safely, clamping NaN/Inf/out-of-range values to [0, 1].
func (s *Split) SetRatio(r float32) {
	s.Ratio = sanitizeRatio(r)
}

// Reset restores Ratio to DefaultRatio (or 0.5 if DefaultRatio <= 0).
func (s *Split) Reset() {
	def := s.DefaultRatio
	if def <= 0 || math.IsNaN(float64(def)) || math.IsInf(float64(def), 0) {
		def = defaultRatio
	}
	s.Ratio = sanitizeRatio(def)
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

// ClampRatio clamps s.Ratio to satisfy MinFirst, MinSecond, and Bar within totalPx.
func (s *Split) ClampRatio(totalPx int, m unit.Metric) float32 {
	r := sanitizeRatio(s.Ratio)
	barPx := s.effectiveBar(m)
	avail := totalPx - barPx
	if avail <= 0 {
		s.Ratio = r
		return r
	}
	min1 := max(0, m.Dp(s.MinFirst))
	min2 := max(0, m.Dp(s.MinSecond))
	if min1+min2 >= avail {
		// Preserve proportional split when container is tighter than min1+min2.
		if sum := min1 + min2; sum > 0 {
			r = float32(min1) / float32(sum)
		}
		s.Ratio = r
		return r
	}
	lo := float32(min1) / float32(avail)
	hi := float32(avail-min2) / float32(avail)
	if r < lo {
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

// Layout lays out first, optional handle, and second panes inside gtx.Constraints.Max.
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
