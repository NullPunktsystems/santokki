// SPDX-License-Identifier: Unlicense OR MIT

// Package tooltip implements a zero-allocation hover-delay Liquid Glass tooltip
// and a viewport-clamped anchor popover for Santokki overlays.
package tooltip

import (
	"image"
	"image/color"
	"time"

	"github.com/NullPunktsystems/santokki/io/a11y"
	"github.com/NullPunktsystems/santokki/io/event"
	"github.com/NullPunktsystems/santokki/io/focus"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/key"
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

// Placement selects the preferred side of the anchor rectangle.
type Placement uint8

const (
	PlacementTop Placement = iota
	PlacementBottom
	PlacementLeft
	PlacementRight
)

const (
	defaultDelay         = 450 * time.Millisecond
	defaultFadeIn        = 140 * time.Millisecond
	defaultFadeOut       = 100 * time.Millisecond
	defaultOffsetDp      = unit.Dp(8)
	defaultMarginDp      = unit.Dp(8)
	defaultCornerDp      = unit.Dp(8)
	defaultPopoverRadDp  = unit.Dp(10)
	defaultTrapScope     = 9201
	defaultTooltipA11yID = a11y.NodeID(0x53000)
	defaultPopoverA11yID = a11y.NodeID(0x53100)
)

// ComputeRect positions a floating card of size cardSize relative to anchor
// inside viewport, preferring pref with gapPx spacing and marginPx edge inset.
// If the preferred side overflows viewport and the opposite side fits better,
// placement automatically flips. The resulting rectangle is strictly clamped
// to viewport (respecting marginPx when viewport is large enough).
func ComputeRect(anchor image.Rectangle, cardSize image.Point, viewport image.Rectangle, pref Placement, gapPx, marginPx int) (image.Rectangle, Placement) {
	if cardSize.X < 0 {
		cardSize.X = 0
	}
	if cardSize.Y < 0 {
		cardSize.Y = 0
	}
	if gapPx < 0 {
		gapPx = 0
	}
	if marginPx < 0 {
		marginPx = 0
	}

	minX := viewport.Min.X + marginPx
	minY := viewport.Min.Y + marginPx
	maxX := viewport.Max.X - marginPx
	maxY := viewport.Max.Y - marginPx
	if maxX < minX {
		minX, maxX = viewport.Min.X, viewport.Max.X
	}
	if maxY < minY {
		minY, maxY = viewport.Min.Y, viewport.Max.Y
	}

	chosen := pref
	switch pref {
	case PlacementTop:
		topY := anchor.Min.Y - gapPx - cardSize.Y
		botY := anchor.Max.Y + gapPx
		if topY < minY && botY+cardSize.Y <= maxY {
			chosen = PlacementBottom
		} else if topY < minY && (maxY-anchor.Max.Y) > (anchor.Min.Y-minY) {
			chosen = PlacementBottom
		}
	case PlacementBottom:
		botY := anchor.Max.Y + gapPx
		topY := anchor.Min.Y - gapPx - cardSize.Y
		if botY+cardSize.Y > maxY && topY >= minY {
			chosen = PlacementTop
		} else if botY+cardSize.Y > maxY && (anchor.Min.Y-minY) > (maxY-anchor.Max.Y) {
			chosen = PlacementTop
		}
	case PlacementLeft:
		leftX := anchor.Min.X - gapPx - cardSize.X
		rightX := anchor.Max.X + gapPx
		if leftX < minX && rightX+cardSize.X <= maxX {
			chosen = PlacementRight
		} else if leftX < minX && (maxX-anchor.Max.X) > (anchor.Min.X-minX) {
			chosen = PlacementRight
		}
	case PlacementRight:
		rightX := anchor.Max.X + gapPx
		leftX := anchor.Min.X - gapPx - cardSize.X
		if rightX+cardSize.X > maxX && leftX >= minX {
			chosen = PlacementLeft
		} else if rightX+cardSize.X > maxX && (anchor.Min.X-minX) > (maxX-anchor.Max.X) {
			chosen = PlacementLeft
		}
	}

	var x, y int
	switch chosen {
	case PlacementTop:
		x = anchor.Min.X + (anchor.Dx()-cardSize.X)/2
		y = anchor.Min.Y - gapPx - cardSize.Y
	case PlacementBottom:
		x = anchor.Min.X + (anchor.Dx()-cardSize.X)/2
		y = anchor.Max.Y + gapPx
	case PlacementLeft:
		x = anchor.Min.X - gapPx - cardSize.X
		y = anchor.Min.Y + (anchor.Dy()-cardSize.Y)/2
	case PlacementRight:
		x = anchor.Max.X + gapPx
		y = anchor.Min.Y + (anchor.Dy()-cardSize.Y)/2
	}

	if x+cardSize.X > maxX {
		x = maxX - cardSize.X
	}
	if x < minX {
		x = minX
	}
	if y+cardSize.Y > maxY {
		y = maxY - cardSize.Y
	}
	if y < minY {
		y = minY
	}

	return image.Rect(x, y, x+cardSize.X, y+cardSize.Y), chosen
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

// Tooltip implements a hover-delay Liquid Glass tooltip with smooth fade-in,
// fade-out, viewport clamping, and 0 steady-state heap allocations.
type Tooltip struct {
	Delay         time.Duration
	FadeIn        time.Duration
	FadeOut       time.Duration
	Placement     Placement
	Offset        unit.Dp
	Margin        unit.Dp
	CornerRadius  unit.Dp
	Dark          bool
	GlassStyle    liquidglass.StylePreset
	GlassBackdrop bool
	A11yBaseID    a11y.NodeID

	hovered        bool
	hoverStart     time.Time
	leaveStart     time.Time
	leaveProgress  float32
	visible        bool
	lastRect       image.Rectangle
	lastPlacement  Placement
	glassOp        paint.LiquidGlassOp
	tag            struct{}
}

// New creates a Tooltip configured with Dark Obsidian Liquid Glass, 450ms hover
// delay, 140ms fade-in, 100ms fade-out, and top placement.
func New() *Tooltip {
	return &Tooltip{
		Delay:         defaultDelay,
		FadeIn:        defaultFadeIn,
		FadeOut:       defaultFadeOut,
		Placement:     PlacementTop,
		Offset:        defaultOffsetDp,
		Margin:        defaultMarginDp,
		CornerRadius:  defaultCornerDp,
		Dark:          true,
		GlassStyle:    liquidglass.StyleDarkObsidian,
		GlassBackdrop: true,
		A11yBaseID:    defaultTooltipA11yID,
	}
}

func (t *Tooltip) delay() time.Duration {
	if t.Delay > 0 {
		return t.Delay
	}
	return defaultDelay
}

func (t *Tooltip) fadeIn() time.Duration {
	if t.FadeIn > 0 {
		return t.FadeIn
	}
	return defaultFadeIn
}

func (t *Tooltip) fadeOut() time.Duration {
	if t.FadeOut > 0 {
		return t.FadeOut
	}
	return defaultFadeOut
}

// SetHovered transitions the hover state at timestamp now with 0 allocations.
func (t *Tooltip) SetHovered(hovered bool, now time.Time) {
	if hovered == t.hovered {
		return
	}
	if hovered {
		t.hovered = true
		t.hoverStart = now
		t.leaveProgress = 0
		return
	}
	// Leaving hover: capture current progress so fade-out starts smoothly.
	_, prog := t.Step(now)
	t.hovered = false
	t.leaveStart = now
	t.leaveProgress = prog
	if prog <= 0 {
		t.visible = false
	}
}

// Hide immediately dismisses the tooltip without waiting for fade-out.
func (t *Tooltip) Hide() {
	t.hovered = false
	t.visible = false
	t.leaveProgress = 0
}

// Hovered reports whether the tooltip trigger is currently hovered.
func (t *Tooltip) Hovered() bool { return t.hovered }

// LastRect returns the viewport-clamped rectangle from the most recent Layout.
func (t *Tooltip) LastRect() image.Rectangle { return t.lastRect }

// LastPlacement returns the resolved Placement (after any flip) from Layout.
func (t *Tooltip) LastPlacement() Placement { return t.lastPlacement }

// Update polls pointer enter/leave/cancel events for this tooltip's tag.
func (t *Tooltip) Update(gtx layout.Context) {
	for {
		ev, ok := gtx.Event(pointer.Filter{
			Target: &t.tag,
			Kinds:  pointer.Enter | pointer.Leave | pointer.Cancel,
		})
		if !ok {
			break
		}
		pe, isPtr := ev.(pointer.Event)
		if !isPtr {
			continue
		}
		switch pe.Kind {
		case pointer.Enter:
			t.SetHovered(true, gtx.Now)
		case pointer.Leave, pointer.Cancel:
			t.SetHovered(false, gtx.Now)
		}
	}
}

// RegisterHover registers a non-blocking pointer hit area over bounds so hover
// events drive the tooltip without intercepting clicks on the underlying widget.
func (t *Tooltip) RegisterHover(gtx layout.Context, bounds image.Rectangle) {
	area := clip.Rect(bounds).Push(gtx.Ops)
	pass := pointer.PassOp{}.Push(gtx.Ops)
	event.Op(gtx.Ops, &t.tag)
	pass.Pop()
	area.Pop()
}

// Step evaluates the hover-delay and fade state machine at now, returning
// (visible, easedProgress) with 0 heap allocations.
func (t *Tooltip) Step(now time.Time) (bool, float32) {
	if t.hovered {
		elapsed := now.Sub(t.hoverStart)
		delay := t.delay()
		if elapsed < delay {
			t.visible = false
			return false, 0
		}
		t.visible = true
		fi := t.fadeIn()
		if fi <= 0 {
			return true, 1
		}
		p := float32(elapsed-delay) / float32(fi)
		return true, easeOutCubic(p)
	}
	if t.leaveProgress <= 0 {
		t.visible = false
		return false, 0
	}
	fo := t.fadeOut()
	if fo <= 0 {
		t.leaveProgress = 0
		t.visible = false
		return false, 0
	}
	elapsed := now.Sub(t.leaveStart)
	if elapsed < 0 {
		elapsed = 0
	}
	if elapsed >= fo {
		t.leaveProgress = 0
		t.visible = false
		return false, 0
	}
	rem := 1 - easeOutCubic(float32(elapsed)/float32(fo))
	prog := t.leaveProgress * rem
	t.visible = prog > 0
	return t.visible, prog
}

// EmitA11y emits a semantic label node for the visible tooltip into col with
// 0 steady-state allocations.
func (t *Tooltip) EmitA11y(col *a11y.Collector, text string) {
	if col == nil || !t.visible {
		return
	}
	id := t.A11yBaseID
	if id == 0 {
		id = defaultTooltipA11yID
	}
	col.Leaf(a11y.Node{
		ID:     id,
		Role:   a11y.RoleLabel,
		State:  a11y.StateExpanded,
		Label:  text,
		Bounds: t.lastRect,
	})
}

// Layout renders the hover-delay Liquid Glass tooltip anchored to anchor using
// cardSize and renderContent. Steady-state execution performs 0 allocs/op.
func (t *Tooltip) Layout(
	gtx layout.Context,
	anchor image.Rectangle,
	cardSize image.Point,
	renderContent func(gtx layout.Context, progress float32) layout.Dimensions,
) layout.Dimensions {
	visible, progress := t.Step(gtx.Now)
	if !visible {
		// While hovering and waiting for delay, request animation frames.
		if t.hovered {
			gtx.Execute(invalidateCmd)
		}
		return layout.Dimensions{}
	}
	if progress < 1 || !t.hovered {
		gtx.Execute(invalidateCmd)
	}

	offset := t.Offset
	if offset <= 0 {
		offset = defaultOffsetDp
	}
	margin := t.Margin
	if margin <= 0 {
		margin = defaultMarginDp
	}
	viewport := image.Rectangle{Max: gtx.Constraints.Max}
	rect, chosen := ComputeRect(anchor, cardSize, viewport, t.Placement, gtx.Dp(offset), gtx.Dp(margin))
	t.lastRect = rect
	t.lastPlacement = chosen

	rad := t.CornerRadius
	if rad <= 0 {
		rad = defaultCornerDp
	}
	drawGlassCard(gtx, rect, gtx.Dp(rad), t.Dark, t.GlassBackdrop, t.GlassStyle, &t.glassOp, progress)

	if renderContent != nil {
		off := op.Offset(rect.Min).Push(gtx.Ops)
		cgtx := gtx
		cgtx.Constraints = layout.Exact(rect.Size())
		renderContent(cgtx, progress)
		off.Pop()
	}
	return layout.Dimensions{Size: rect.Size()}
}

// Popover implements an interactive, viewport-clamped Liquid Glass anchor
// popover with Escape-to-close, modal focus trapping, a11y emission, and
// 0 steady-state heap allocations.
type Popover struct {
	Open          bool
	Anchor        image.Rectangle
	Placement     Placement
	Offset        unit.Dp
	Margin        unit.Dp
	CornerRadius  unit.Dp
	Dark          bool
	GlassStyle    liquidglass.StylePreset
	GlassBackdrop bool
	TrapScope     int
	A11yBaseID    a11y.NodeID

	lastRect      image.Rectangle
	lastPlacement Placement
	glassOp       paint.LiquidGlassOp
	tag           struct{}
}

// NewPopover returns a Popover configured with Dark Obsidian Liquid Glass,
// bottom placement, modal focus trapping, and viewport clamping.
func NewPopover() *Popover {
	return &Popover{
		Placement:     PlacementBottom,
		Offset:        defaultOffsetDp,
		Margin:        defaultMarginDp,
		CornerRadius:  defaultPopoverRadDp,
		Dark:          true,
		GlassStyle:    liquidglass.StyleDarkObsidian,
		GlassBackdrop: true,
		TrapScope:     defaultTrapScope,
		A11yBaseID:    defaultPopoverA11yID,
	}
}

// OpenAt opens the popover anchored to anchor.
func (p *Popover) OpenAt(anchor image.Rectangle) {
	p.Open = true
	p.Anchor = anchor
}

// Close closes the popover.
func (p *Popover) Close() {
	p.Open = false
}

// Toggle opens the popover at anchor if closed, or closes it if already open.
func (p *Popover) Toggle(anchor image.Rectangle) {
	if p.Open {
		p.Close()
	} else {
		p.OpenAt(anchor)
	}
}

// LastRect returns the viewport-clamped rectangle from the most recent Layout.
func (p *Popover) LastRect() image.Rectangle { return p.lastRect }

// LastPlacement returns the resolved Placement (after any flip) from Layout.
func (p *Popover) LastPlacement() Placement { return p.lastPlacement }

// HandleKey closes the popover on Escape and reports whether it consumed the key.
func (p *Popover) HandleKey(ke key.Event) bool {
	if !p.Open || ke.State != key.Press {
		return false
	}
	if ke.Name == key.NameEscape {
		p.Close()
		return true
	}
	return false
}

// Update polls Escape key events from gtx and reports whether the popover closed.
func (p *Popover) Update(gtx layout.Context) bool {
	if !p.Open {
		return false
	}
	closed := false
	for {
		ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
		if !ok {
			break
		}
		if ke, isKey := ev.(key.Event); isKey && p.HandleKey(ke) {
			closed = true
		}
	}
	return closed
}

// RegisterFocus wires the open popover into focus.Manager with a modal trap.
func (p *Popover) RegisterFocus(fm *focus.Manager) {
	if fm == nil || !p.Open {
		return
	}
	scope := p.TrapScope
	if scope <= 0 {
		scope = defaultTrapScope
	}
	fm.PushTrap(scope)
	fm.Register(&p.tag, p.lastRect, 0, false)
	fm.Focus(&p.tag, true)
	fm.PopTrap()
}

// EmitA11y emits a modal RoleDialog node for the open popover with 0 allocs.
func (p *Popover) EmitA11y(col *a11y.Collector, label string) {
	if col == nil || !p.Open {
		return
	}
	id := p.A11yBaseID
	if id == 0 {
		id = defaultPopoverA11yID
	}
	col.Leaf(a11y.Node{
		ID:     id,
		Role:   a11y.RoleDialog,
		State:  a11y.StateModal | a11y.StateExpanded,
		Label:  label,
		Bounds: p.lastRect,
	})
}

// Layout renders the viewport-clamped Liquid Glass popover card and invokes
// renderContent inside its exact bounds. Steady-state execution performs 0 allocs/op.
func (p *Popover) Layout(
	gtx layout.Context,
	cardSize image.Point,
	renderContent func(gtx layout.Context) layout.Dimensions,
) layout.Dimensions {
	if !p.Open {
		return layout.Dimensions{}
	}
	offset := p.Offset
	if offset <= 0 {
		offset = defaultOffsetDp
	}
	margin := p.Margin
	if margin <= 0 {
		margin = defaultMarginDp
	}
	viewport := image.Rectangle{Max: gtx.Constraints.Max}
	rect, chosen := ComputeRect(p.Anchor, cardSize, viewport, p.Placement, gtx.Dp(offset), gtx.Dp(margin))
	p.lastRect = rect
	p.lastPlacement = chosen

	rad := p.CornerRadius
	if rad <= 0 {
		rad = defaultPopoverRadDp
	}
	drawGlassCard(gtx, rect, gtx.Dp(rad), p.Dark, p.GlassBackdrop, p.GlassStyle, &p.glassOp, 1)

	if renderContent != nil {
		off := op.Offset(rect.Min).Push(gtx.Ops)
		cgtx := gtx
		cgtx.Constraints = layout.Exact(rect.Size())
		renderContent(cgtx)
		off.Pop()
	}
	return layout.Dimensions{Size: rect.Size()}
}

func drawGlassCard(
	gtx layout.Context,
	rect image.Rectangle,
	radPx int,
	dark bool,
	glassBackdrop bool,
	style liquidglass.StylePreset,
	glassOp *paint.LiquidGlassOp,
	alpha float32,
) {
	size := rect.Size()
	local := image.Rectangle{Max: size}
	off := op.Offset(rect.Min).Push(gtx.Ops)

	if glassBackdrop && glassOp != nil {
		glassOp.Size = size
		glassOp.Params = liquidglass.ParamsForStyle(style, dark, 0.25*alpha, float32(radPx))
		st := clip.UniformRRect(local, radPx).Push(gtx.Ops)
		glassOp.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		st.Pop()
	} else {
		bg := color.NRGBA{R: 24, G: 26, B: 30, A: scaleAlpha(244, alpha)}
		if !dark {
			bg = color.NRGBA{R: 250, G: 250, B: 248, A: scaleAlpha(248, alpha)}
		}
		paint.FillShape(gtx.Ops, bg, clip.UniformRRect(local, radPx).Op(gtx.Ops))
	}

	rim := color.NRGBA{R: 255, G: 255, B: 255, A: scaleAlpha(38, alpha)}
	if !dark {
		rim = color.NRGBA{R: 15, G: 23, B: 42, A: scaleAlpha(30, alpha)}
	}
	paint.FillShape(gtx.Ops, rim, clip.Stroke{
		Path:  clip.UniformRRect(local, radPx).Path(gtx.Ops),
		Width: 1,
	}.Op())

	off.Pop()
}

func scaleAlpha(base uint8, factor float32) uint8 {
	if factor <= 0 {
		return 0
	}
	if factor >= 1 {
		return base
	}
	return uint8(float32(base)*factor + 0.5)
}
