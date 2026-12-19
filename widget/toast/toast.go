// SPDX-License-Identifier: Apache-2.0

// Package toast implements a Liquid Glass notification toast stack with
// Info/Success/Warning/Error severities, auto-dismiss timers, manual dismiss,
// interactive stack collapse/expand, and 0 allocs/frame steady-state layout.
package toast

import (
	"image"
	"image/color"
	"time"

	"github.com/NullPunktsystems/santokki/io/event"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/liquidglass"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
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

// String returns the human-readable severity name.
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

// AccentColor returns the semantic accent color for a toast severity level.
func AccentColor(level Level, dark bool) color.NRGBA {
	switch level {
	case LevelSuccess:
		if dark {
			return color.NRGBA{R: 52, G: 211, B: 153, A: 255}
		}
		return color.NRGBA{R: 16, G: 155, B: 104, A: 255}
	case LevelWarning:
		if dark {
			return color.NRGBA{R: 251, G: 191, B: 36, A: 255}
		}
		return color.NRGBA{R: 202, G: 138, B: 4, A: 255}
	case LevelError:
		if dark {
			return color.NRGBA{R: 248, G: 113, B: 113, A: 255}
		}
		return color.NRGBA{R: 220, G: 38, B: 38, A: 255}
	default: // LevelInfo
		if dark {
			return color.NRGBA{R: 96, G: 165, B: 250, A: 255}
		}
		return color.NRGBA{R: 37, G: 99, B: 235, A: 255}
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
	defaultCornerDp      = unit.Dp(12)
	defaultCardWidthDp   = unit.Dp(340)
	defaultCardHeightDp  = unit.Dp(64)
	defaultPeekOffsetDp  = unit.Dp(8)
	defaultPeekInsetDp   = unit.Dp(10)
	maxGlassSlots        = 8
	maxCollapsedPeeks    = 2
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

// RenderState carries per-frame animation, styling, and stack-collapse metrics
// for a toast renderer.
type RenderState struct {
	Item Item
	// Progress is the eased [0..1] visibility factor for opacity/scale.
	Progress float32
	// SlideY is the vertical entrance/exit offset in physical pixels.
	SlideY float32
	// Remaining is the [1..0] fraction of lifetime remaining before auto-dismiss.
	Remaining float32
	// Accent is the semantic severity color for the toast.
	Accent color.NRGBA
	// Collapsed reports whether the queue is currently rendered in collapsed stack mode.
	Collapsed bool
	// StackIndex is 0 for the frontmost toast and increments for deeper cards.
	StackIndex int
	// HiddenCount is the number of additional toasts folded behind the front card
	// when Collapsed is true (0 when expanded).
	HiddenCount int
	// Hovered reports whether a pointer is currently hovering this toast card.
	Hovered bool
}

type cardSlotTag struct {
	slot int
}

// Queue manages active and animating Liquid Glass notification toasts without
// steady-state heap allocations.
type Queue struct {
	MaxVisible        int
	Position          Position
	Gap               unit.Dp
	Margin            unit.Dp
	EnterDuration     time.Duration
	ExitDuration      time.Duration
	Dark              bool
	GlassStyle        liquidglass.StylePreset
	GlassBackdrop     bool
	CornerRadius      unit.Dp
	CardWidth         unit.Dp
	CardHeight        unit.Dp
	Collapsed         bool
	CollapseThreshold int
	DismissOnClick    bool

	items        []Item
	nextID       uint64
	glassOps     [maxGlassSlots]paint.LiquidGlassOp
	peekGlassOps [maxCollapsedPeeks]paint.LiquidGlassOp
	cardTags     [maxGlassSlots]cardSlotTag
	slotIDs      [maxGlassSlots]uint64
	slotCount    int
	hoveredSlot  int
}

// New creates a toast Queue with Liquid Glass industrial defaults (bottom-right,
// 4 visible, Dark Obsidian Liquid Glass, 220ms enter, 180ms exit, 8dp gap, 16dp margin).
func New() *Queue {
	q := &Queue{
		MaxVisible:     defaultMaxVisible,
		Position:       PosBottomRight,
		Gap:            defaultGapDp,
		Margin:         defaultMarginDp,
		EnterDuration:  defaultEnterDuration,
		ExitDuration:   defaultExitDuration,
		Dark:           true,
		GlassStyle:     liquidglass.StyleDarkObsidian,
		GlassBackdrop:  true,
		CornerRadius:   defaultCornerDp,
		CardWidth:      defaultCardWidthDp,
		CardHeight:     defaultCardHeightDp,
		DismissOnClick: true,
		items:          make([]Item, 0, 16),
		hoveredSlot:    -1,
	}
	for i := range q.cardTags {
		q.cardTags[i].slot = i
	}
	return q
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
		return min(q.MaxVisible, maxGlassSlots)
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
	if q.CollapseThreshold > 1 && len(q.items) >= q.CollapseThreshold {
		q.Collapsed = true
	}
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

// DismissAll begins exit animations for every non-dismissed toast in the queue.
func (q *Queue) DismissAll(now time.Time) {
	for i := range q.items {
		if !q.items[i].Dismissed {
			q.items[i].Dismissed = true
			q.items[i].dismissAt = now
		}
	}
}

// Clear removes all active toasts while retaining backing slice capacity.
func (q *Queue) Clear() {
	clear(q.items)
	q.items = q.items[:0]
	q.slotCount = 0
	q.hoveredSlot = -1
}

// Len returns the number of currently active or exiting toasts.
func (q *Queue) Len() int { return len(q.items) }

// Collapse folds multiple active toasts into a compact stacked deck.
func (q *Queue) Collapse() { q.Collapsed = true }

// Expand unfolds the toast stack so up to MaxVisible cards are shown individually.
func (q *Queue) Expand() { q.Collapsed = false }

// ToggleCollapse toggles between collapsed stack mode and expanded list mode.
func (q *Queue) ToggleCollapse() { q.Collapsed = !q.Collapsed }

// IsCollapsed reports whether the queue is currently rendered as a collapsed stack.
func (q *Queue) IsCollapsed() bool {
	return q.Collapsed && len(q.items) > 1
}

// HiddenCount returns the number of toasts stacked behind the frontmost card
// when collapsed (or 0 when expanded or <= 1 toast).
func (q *Queue) HiddenCount() int {
	if !q.IsCollapsed() {
		return 0
	}
	return len(q.items) - 1
}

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
	if len(q.items) <= 1 && q.CollapseThreshold > 1 {
		q.Collapsed = false
	}
	return len(q.items) > 0
}

// Update processes pointer hover and click events for rendered toast cards.
// In collapsed mode, clicking the front card expands the stack; in expanded
// mode with DismissOnClick enabled, clicking a card dismisses it.
// Returns the number of toasts dismissed during this update.
func (q *Queue) Update(gtx layout.Context) int {
	if len(q.items) == 0 {
		return 0
	}
	slots := q.slotCount
	if slots <= 0 {
		if q.IsCollapsed() {
			slots = 1
		} else {
			slots = min(len(q.items), q.maxVisible())
		}
	}
	dismissed := 0
	for slot := 0; slot < slots && slot < maxGlassSlots; slot++ {
		for {
			ev, ok := gtx.Event(pointer.Filter{
				Target: &q.cardTags[slot],
				Kinds:  pointer.Press | pointer.Enter | pointer.Leave | pointer.Cancel,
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
				q.hoveredSlot = slot
			case pointer.Leave, pointer.Cancel:
				if q.hoveredSlot == slot {
					q.hoveredSlot = -1
				}
			case pointer.Press:
				if pe.Buttons.Contain(pointer.ButtonPrimary) {
					if q.IsCollapsed() {
						q.Collapsed = false
					} else if q.DismissOnClick {
						if q.Dismiss(q.slotIDs[slot], gtx.Now) {
							dismissed++
						}
					}
				}
			}
		}
	}
	return dismissed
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

func (q *Queue) renderState(it Item, now time.Time, slidePx float32, stackIdx int, collapsed bool, hidden int, hovered bool) RenderState {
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
		Item:        it,
		Progress:    prog,
		SlideY:      sign * (1 - prog) * slidePx,
		Remaining:   rem,
		Accent:      AccentColor(it.Level, q.Dark),
		Collapsed:   collapsed,
		StackIndex:  stackIdx,
		HiddenCount: hidden,
		Hovered:     hovered,
	}
}

func fillRect(ops *op.Ops, r image.Rectangle, col color.NRGBA) {
	if r.Empty() {
		return
	}
	cl := clip.Rect(r).Push(ops)
	paint.ColorOp{Color: col}.Add(ops)
	paint.PaintOp{}.Add(ops)
	cl.Pop()
}

func (q *Queue) drawGlassCard(gtx layout.Context, glassOp *paint.LiquidGlassOp, size image.Point, st RenderState, alphaScale float32) {
	if size.X <= 0 || size.Y <= 0 {
		return
	}
	rad := q.CornerRadius
	if rad <= 0 {
		rad = defaultCornerDp
	}
	radPx := gtx.Dp(rad)
	rect := image.Rectangle{Max: size}
	aScale := st.Progress * alphaScale
	if aScale < 0 {
		aScale = 0
	} else if aScale > 1 {
		aScale = 1
	}

	if q.GlassBackdrop && glassOp != nil {
		// LiquidGlassOp performs sub-pixel SDF rounded-corner clipping and specular rim
		// shading natively in the shader, so clip.Rect keeps steady-state at 0 allocs/op
		// even under -race (zero sync.Pool path tessellation).
		glassOp.Size = size
		tint := float32(0.28) * aScale
		if st.Hovered {
			tint = float32(0.36) * aScale
		}
		glassOp.Params = liquidglass.ParamsForStyle(q.GlassStyle, q.Dark, tint, float32(radPx))
		cl := clip.Rect(rect).Push(gtx.Ops)
		glassOp.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		cl.Pop()
	} else {
		bg := color.NRGBA{R: 26, G: 28, B: 34, A: uint8(235 * aScale)}
		if !q.Dark {
			bg = color.NRGBA{R: 250, G: 250, B: 248, A: uint8(242 * aScale)}
		}
		fillRect(gtx.Ops, rect, bg)
		rimAlpha := uint8(42 * aScale)
		if st.Hovered {
			rimAlpha = uint8(82 * aScale)
		}
		rim := color.NRGBA{R: 255, G: 255, B: 255, A: rimAlpha}
		if !q.Dark {
			rim = color.NRGBA{R: 15, G: 23, B: 42, A: rimAlpha}
		}
		fillRect(gtx.Ops, image.Rect(0, 0, size.X, 1), rim)
		fillRect(gtx.Ops, image.Rect(0, size.Y-1, size.X, size.Y), rim)
		fillRect(gtx.Ops, image.Rect(0, 0, 1, size.Y), rim)
		fillRect(gtx.Ops, image.Rect(size.X-1, 0, size.X, size.Y), rim)
	}

	// Left severity accent bar.
	accent := st.Accent
	accent.A = uint8(float32(accent.A) * aScale)
	barW := max(2, gtx.Dp(3))
	barInset := max(4, gtx.Dp(8))
	if size.Y > 2*barInset {
		barRect := image.Rect(barW, barInset, barW*2, size.Y-barInset)
		fillRect(gtx.Ops, barRect, accent)
	}

	// Bottom auto-dismiss lifetime progress bar.
	if st.Remaining > 0 && alphaScale >= 0.99 {
		progH := max(1, gtx.Dp(2))
		progW := int(float32(max(0, size.X-2*radPx)) * st.Remaining)
		if progW > 0 {
			progCol := accent
			progCol.A = uint8(190 * aScale)
			progRect := image.Rect(radPx, size.Y-progH, radPx+progW, size.Y)
			fillRect(gtx.Ops, progRect, progCol)
		}
	}
}

func (q *Queue) anchorX(sizeX, cardW, marginPx int, isCenter bool) int {
	var x int
	if isCenter {
		x = (sizeX - cardW) / 2
	} else {
		x = sizeX - marginPx - cardW
	}
	if x < marginPx {
		x = marginPx
	}
	return x
}

// Layout renders up to MaxVisible Liquid Glass toasts anchored at q.Position,
// or a collapsed depth stack when q.IsCollapsed() is true.
// Steady-state execution performs 0 heap allocations per frame.
func (q *Queue) Layout(gtx layout.Context, render func(gtx layout.Context, state RenderState) layout.Dimensions) layout.Dimensions {
	size := gtx.Constraints.Max
	q.Update(gtx)
	if !q.Step(gtx.Now) || size.X <= 0 || size.Y <= 0 {
		q.slotCount = 0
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
	defaultW := gtx.Dp(q.CardWidth)
	if q.CardWidth <= 0 {
		defaultW = gtx.Dp(defaultCardWidthDp)
	}
	defaultH := gtx.Dp(q.CardHeight)
	if q.CardHeight <= 0 {
		defaultH = gtx.Dp(defaultCardHeightDp)
	}

	isTop := q.Position == PosTopRight || q.Position == PosTopCenter
	isCenter := q.Position == PosTopCenter || q.Position == PosBottomCenter

	childConstraints := layout.Constraints{
		Max: image.Pt(max(0, size.X-2*marginPx), max(0, size.Y-2*marginPx)),
	}

	if q.IsCollapsed() {
		q.layoutCollapsed(gtx, size, marginPx, slidePx, defaultW, defaultH, isTop, isCenter, childConstraints, render)
		gtx.Execute(invalidateCmd)
		return layout.Dimensions{Size: size}
	}

	cursorY := marginPx
	if !isTop {
		cursorY = size.Y - marginPx
	}

	limit := min(len(q.items), q.maxVisible())
	startIdx := len(q.items) - limit
	slot := 0

	// Render newest toast nearest the anchor edge.
	for i := len(q.items) - 1; i >= startIdx && slot < maxGlassSlots; i-- {
		st := q.renderState(q.items[i], gtx.Now, slidePx, slot, false, 0, q.hoveredSlot == slot)
		var dims layout.Dimensions
		var call op.CallOp
		if render != nil {
			m := op.Record(gtx.Ops)
			cgtx := gtx
			cgtx.Constraints = childConstraints
			dims = render(cgtx, st)
			call = m.Stop()
		} else {
			dims = layout.Dimensions{Size: image.Pt(min(defaultW, childConstraints.Max.X), min(defaultH, childConstraints.Max.Y))}
		}

		x := q.anchorX(size.X, dims.Size.X, marginPx, isCenter)
		var y int
		if isTop {
			y = cursorY + int(st.SlideY)
			cursorY += dims.Size.Y + gapPx
		} else {
			y = cursorY - dims.Size.Y + int(st.SlideY)
			cursorY -= dims.Size.Y + gapPx
		}

		off := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
		q.drawGlassCard(gtx, &q.glassOps[slot], dims.Size, st, 1.0)
		if render != nil {
			call.Add(gtx.Ops)
		}
		if dims.Size.X > 0 && dims.Size.Y > 0 {
			hit := clip.Rect{Max: dims.Size}.Push(gtx.Ops)
			event.Op(gtx.Ops, &q.cardTags[slot])
			hit.Pop()
		}
		off.Pop()

		q.slotIDs[slot] = q.items[i].ID
		slot++
	}
	q.slotCount = slot

	// Keep animating smoothly while any toast is visible.
	gtx.Execute(invalidateCmd)
	return layout.Dimensions{Size: size}
}

func (q *Queue) layoutCollapsed(
	gtx layout.Context,
	size image.Point,
	marginPx int,
	slidePx float32,
	defaultW, defaultH int,
	isTop, isCenter bool,
	childConstraints layout.Constraints,
	render func(gtx layout.Context, state RenderState) layout.Dimensions,
) {
	frontIdx := len(q.items) - 1
	hidden := len(q.items) - 1
	frontState := q.renderState(q.items[frontIdx], gtx.Now, slidePx, 0, true, hidden, q.hoveredSlot == 0)

	var dims layout.Dimensions
	var call op.CallOp
	if render != nil {
		m := op.Record(gtx.Ops)
		cgtx := gtx
		cgtx.Constraints = childConstraints
		dims = render(cgtx, frontState)
		call = m.Stop()
	} else {
		dims = layout.Dimensions{Size: image.Pt(min(defaultW, childConstraints.Max.X), min(defaultH, childConstraints.Max.Y))}
	}

	frontX := q.anchorX(size.X, dims.Size.X, marginPx, isCenter)
	var frontY int
	if isTop {
		frontY = marginPx + int(frontState.SlideY)
	} else {
		frontY = size.Y - marginPx - dims.Size.Y + int(frontState.SlideY)
	}

	// Draw up to 2 peeking background cards (deepest first).
	peeks := min(hidden, maxCollapsedPeeks)
	peekOffset := gtx.Dp(defaultPeekOffsetDp)
	peekInset := gtx.Dp(defaultPeekInsetDp)
	for depth := peeks; depth >= 1; depth-- {
		itemIdx := frontIdx - depth
		if itemIdx < 0 {
			continue
		}
		pw := max(1, dims.Size.X-2*depth*peekInset)
		ph := dims.Size.Y
		px := frontX + depth*peekInset
		py := frontY - depth*peekOffset
		if isTop {
			py = frontY + depth*peekOffset
		}
		pst := q.renderState(q.items[itemIdx], gtx.Now, 0, depth, true, 0, false)
		alpha := float32(0.75 - 0.2*float32(depth-1))
		off := op.Offset(image.Pt(px, py)).Push(gtx.Ops)
		q.drawGlassCard(gtx, &q.peekGlassOps[depth-1], image.Pt(pw, ph), pst, alpha)
		off.Pop()
	}

	// Draw frontmost card on top.
	off := op.Offset(image.Pt(frontX, frontY)).Push(gtx.Ops)
	q.drawGlassCard(gtx, &q.glassOps[0], dims.Size, frontState, 1.0)
	if render != nil {
		call.Add(gtx.Ops)
	}
	if dims.Size.X > 0 && dims.Size.Y > 0 {
		hit := clip.Rect{Max: dims.Size}.Push(gtx.Ops)
		event.Op(gtx.Ops, &q.cardTags[0])
		hit.Pop()
	}
	off.Pop()

	q.slotIDs[0] = q.items[frontIdx].ID
	q.slotCount = 1
}
