// SPDX-License-Identifier: Unlicense OR MIT

// Package toast implements a lightweight animated notification toast queue
// designed for zero-allocation steady-state overlays (including Liquid Glass
// floating cards).
package toast

import (
	"image"
	"time"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
)

// Pre-boxed InvalidateCmd avoids a per-frame interface boxing allocation.
var invalidateCmd input.Command = op.InvalidateCmd{}

// Level classifies the severity of a notification toast.
type Level uint8

const (
	LevelInfo Level = iota
	LevelSuccess
	LevelWarning
	LevelError
)

// String returns the human-readable level name.
func (l Level) String() string {
	switch l {
	case LevelInfo:
		return "Info"
	case LevelSuccess:
		return "Success"
	case LevelWarning:
		return "Warning"
	case LevelError:
		return "Error"
	default:
		return "Unknown"
	}
}

// Position selects the viewport anchor for stacked toasts.
type Position uint8

const (
	PosBottomRight Position = iota
	PosTopRight
	PosTopCenter
	PosBottomCenter
)

const (
	defaultDuration      = 3500 * time.Millisecond
	defaultEnterDuration = 220 * time.Millisecond
	defaultExitDuration  = 180 * time.Millisecond
	defaultMaxVisible    = 4
	defaultGapDp         = unit.Dp(8)
	defaultMarginDp      = unit.Dp(16)
	defaultSlideDp       = unit.Dp(16)
)

// Item represents a single queued toast notification.
type Item struct {
	ID        uint64
	Title     string
	Message   string
	Level     Level
	Duration  time.Duration
	CreatedAt time.Time
	Dismissed bool
	dismissAt time.Time
}

// RenderState carries per-frame animation metrics for a toast renderer
// (e.g. a Liquid Glass floating card or Precision Dark notification pill).
type RenderState struct {
	Item Item
	// Progress is the eased [0..1] visibility factor for opacity/scale.
	Progress float32
	// SlideY is the vertical entrance/exit offset in physical pixels.
	SlideY float32
	// Remaining is the [1..0] fraction of lifetime remaining before auto-dismiss.
	Remaining float32
}

// Queue manages active and animating notification toasts without steady-state
// heap allocations.
type Queue struct {
	MaxVisible    int
	Position      Position
	Gap           unit.Dp
	Margin        unit.Dp
	EnterDuration time.Duration
	ExitDuration  time.Duration

	items  []Item
	nextID uint64
}

// New creates a toast Queue with industrial defaults (bottom-right, 4 visible,
// 220ms enter, 180ms exit, 8dp gap, 16dp margin).
func New() *Queue {
	return &Queue{
		MaxVisible:    defaultMaxVisible,
		Position:      PosBottomRight,
		Gap:           defaultGapDp,
		Margin:        defaultMarginDp,
		EnterDuration: defaultEnterDuration,
		ExitDuration:  defaultExitDuration,
		items:         make([]Item, 0, 8),
	}
}

func (q *Queue) enterDur() time.Duration {
	if q.EnterDuration > 0 {
		return q.EnterDuration
	}
	return defaultEnterDuration
}

func (q *Queue) exitDur() time.Duration {
	if q.ExitDuration > 0 {
		return q.ExitDuration
	}
	return defaultExitDuration
}

func (q *Queue) maxVisible() int {
	if q.MaxVisible > 0 {
		return q.MaxVisible
	}
	return defaultMaxVisible
}

// Push enqueues a new toast and returns its unique ID.
func (q *Queue) Push(now time.Time, level Level, title, message string, duration time.Duration) uint64 {
	if duration <= 0 {
		duration = defaultDuration
	}
	q.nextID++
	id := q.nextID
	q.items = append(q.items, Item{
		ID:        id,
		Title:     title,
		Message:   message,
		Level:     level,
		Duration:  duration,
		CreatedAt: now,
	})
	return id
}

// Dismiss begins the smooth exit animation for the toast with id.
func (q *Queue) Dismiss(id uint64, now time.Time) bool {
	for i := range q.items {
		if q.items[i].ID == id && !q.items[i].Dismissed {
			q.items[i].Dismissed = true
			q.items[i].dismissAt = now
			return true
		}
	}
	return false
}

// Clear removes all active toasts while retaining backing slice capacity.
func (q *Queue) Clear() {
	clear(q.items)
	q.items = q.items[:0]
}

// Len returns the number of currently active or exiting toasts.
func (q *Queue) Len() int { return len(q.items) }

// Step advances toast lifetimes to now, compacting expired toasts in-place
// with 0 heap allocations. It returns true while any toast remains active.
func (q *Queue) Step(now time.Time) bool {
	if len(q.items) == 0 {
		return false
	}
	exitDur := q.exitDur()
	w := 0
	for i := range q.items {
		it := q.items[i]
		if it.Dismissed {
			if now.Sub(it.dismissAt) >= exitDur {
				continue
			}
		} else if now.Sub(it.CreatedAt) >= it.Duration+exitDur {
			continue
		}
		q.items[w] = it
		w++
	}
	if w < len(q.items) {
		clear(q.items[w:])
		q.items = q.items[:w]
	}
	return len(q.items) > 0
}

func easeOutCubic(t float32) float32 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	u := 1 - t
	return 1 - u*u*u
}

func (q *Queue) renderState(it Item, now time.Time, slidePx float32) RenderState {
	enterDur := q.enterDur()
	exitDur := q.exitDur()
	elapsed := now.Sub(it.CreatedAt)
	if elapsed < 0 {
		elapsed = 0
	}

	var prog float32 = 1
	var rem float32 = 1
	if it.Duration > 0 {
		rem = 1 - float32(elapsed)/float32(it.Duration)
		if rem < 0 {
			rem = 0
		} else if rem > 1 {
			rem = 1
		}
	}

	if it.Dismissed {
		ex := now.Sub(it.dismissAt)
		if ex < 0 {
			ex = 0
		}
		t := float32(1)
		if exitDur > 0 {
			t = float32(ex) / float32(exitDur)
		}
		prog = 1 - easeOutCubic(t)
		rem = 0
	} else if elapsed < enterDur && enterDur > 0 {
		t := float32(elapsed) / float32(enterDur)
		prog = easeOutCubic(t)
	} else if elapsed > it.Duration {
		ex := elapsed - it.Duration
		t := float32(1)
		if exitDur > 0 {
			t = float32(ex) / float32(exitDur)
		}
		prog = 1 - easeOutCubic(t)
	}

	sign := float32(1)
	if q.Position == PosTopRight || q.Position == PosTopCenter {
		sign = -1
	}
	return RenderState{
		Item:      it,
		Progress:  prog,
		SlideY:    sign * (1 - prog) * slidePx,
		Remaining: rem,
	}
}

// Layout renders up to MaxVisible toasts anchored at q.Position.
// Steady-state execution performs 0 heap allocations per frame.
func (q *Queue) Layout(gtx layout.Context, render func(gtx layout.Context, state RenderState) layout.Dimensions) layout.Dimensions {
	size := gtx.Constraints.Max
	if !q.Step(gtx.Now) || render == nil || size.X <= 0 || size.Y <= 0 {
		return layout.Dimensions{Size: size}
	}

	gapPx := gtx.Dp(q.Gap)
	if q.Gap <= 0 {
		gapPx = gtx.Dp(defaultGapDp)
	}
	marginPx := gtx.Dp(q.Margin)
	if q.Margin <= 0 {
		marginPx = gtx.Dp(defaultMarginDp)
	}
	slidePx := float32(gtx.Dp(defaultSlideDp))

	limit := min(len(q.items), q.maxVisible())
	startIdx := len(q.items) - limit
	isTop := q.Position == PosTopRight || q.Position == PosTopCenter
	isCenter := q.Position == PosTopCenter || q.Position == PosBottomCenter

	cursorY := marginPx
	if !isTop {
		cursorY = size.Y - marginPx
	}

	childConstraints := layout.Constraints{
		Max: image.Pt(max(0, size.X-2*marginPx), max(0, size.Y-2*marginPx)),
	}

	// Render newest toast nearest the anchor edge.
	for i := len(q.items) - 1; i >= startIdx; i-- {
		st := q.renderState(q.items[i], gtx.Now, slidePx)
		m := op.Record(gtx.Ops)
		cgtx := gtx
		cgtx.Constraints = childConstraints
		dims := render(cgtx, st)
		call := m.Stop()

		var x, y int
		if isCenter {
			x = (size.X - dims.Size.X) / 2
		} else {
			x = size.X - marginPx - dims.Size.X
		}
		if x < marginPx {
			x = marginPx
		}
		if isTop {
			y = cursorY + int(st.SlideY)
			cursorY += dims.Size.Y + gapPx
		} else {
			y = cursorY - dims.Size.Y + int(st.SlideY)
			cursorY -= dims.Size.Y + gapPx
		}

		off := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
		call.Add(gtx.Ops)
		off.Pop()
	}

	// Keep animating smoothly while any toast is visible.
	gtx.Execute(invalidateCmd)
	return layout.Dimensions{Size: size}
}
