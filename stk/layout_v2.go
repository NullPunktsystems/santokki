// SPDX-License-Identifier: Apache-2.0

package stk

import (
	"image"
	"image/color"
	"math"
	"strings"

	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/io/event"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/liquidglass"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/svg"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"
	"github.com/NullPunktsystems/santokki/widget/material"
)

func isDarkTheme(th *material.Theme) bool {
	if th == nil {
		return true
	}
	bg := th.Palette.Bg
	luma := 0.2126*float32(bg.R) + 0.7152*float32(bg.G) + 0.0722*float32(bg.B)
	return luma < 128
}

// drawInsetPillHighlight paints the unified linear-sRGB calibrated translucent
// glass active indicator with a smooth concentric rounded 1px inner rim
// (never a flat chopped top line) used by <segmented>, <tabs>, <button active>,
// and <iconbtn>.
func drawInsetPillHighlight(ops *op.Ops, dark bool, rect image.Rectangle, rad int) {
	if rect.Empty() {
		return
	}
	rad = min(rad, min(rect.Dx(), rect.Dy())/2)
	fill := color.NRGBA{R: 255, G: 255, B: 255, A: 195}
	rim := color.NRGBA{R: 0, G: 0, B: 0, A: 22}
	if dark {
		fill = color.NRGBA{R: 150, G: 168, B: 196, A: 22}
		rim = color.NRGBA{R: 255, G: 255, B: 255, A: 34}
	}
	paint.FillShape(ops, fill, clip.UniformRRect(rect, rad).Op(ops))
	if rect.Dx() > 4 && rect.Dy() > 2 {
		// Inset by 1px so the 1.0px analytical AA stroke renders cleanly without
		// half-clipping aliasing artifacts on circular <iconbtn> capsules.
		inRect := rect.Inset(1)
		inRad := max(0, rad-1)
		paint.FillShape(ops, rim, clip.Stroke{
			Path:  clip.UniformRRect(inRect, inRad).Path(ops),
			Width: 1.0,
		}.Op())
	}
}

// drawHoverPillHighlight paints a smooth animated linear-sRGB translucent hover
// capsule + subtle 1px rim scaled by t in [0..1] for interactive controls.
func drawHoverPillHighlight(ops *op.Ops, dark bool, rect image.Rectangle, rad int, t float32) {
	if rect.Empty() || t <= 0.005 {
		return
	}
	if t > 1 {
		t = 1
	}
	rad = min(rad, min(rect.Dx(), rect.Dy())/2)
	fill := color.NRGBA{R: 0, G: 0, B: 0, A: uint8(math.Round(float64(18 * t)))}
	rim := color.NRGBA{R: 0, G: 0, B: 0, A: uint8(math.Round(float64(22 * t)))}
	if dark {
		fill = color.NRGBA{R: 170, G: 190, B: 220, A: uint8(math.Round(float64(16 * t)))}
		rim = color.NRGBA{R: 200, G: 220, B: 255, A: uint8(math.Round(float64(24 * t)))}
	}
	if fill.A > 0 {
		paint.FillShape(ops, fill, clip.UniformRRect(rect, rad).Op(ops))
	}
	if rim.A > 0 && rect.Dx() > 4 && rect.Dy() > 2 {
		inRect := rect.Inset(1)
		inRad := max(0, rad-1)
		paint.FillShape(ops, rim, clip.Stroke{
			Path:  clip.UniformRRect(inRect, inRad).Path(ops),
			Width: 1.0,
		}.Op())
	}
}

// stepHover advances the per-control smooth hover animation (~140ms exponential
// ease) with 0 heap allocations and requests a redraw only while animating.
func (v *View) stepHover(gtx layout.Context, clickIdx int, hovered bool) float32 {
	target := float32(0)
	if hovered {
		target = 1
	}
	if clickIdx < 0 || clickIdx >= len(v.hoverT) {
		return target
	}
	cur := v.hoverT[clickIdx]
	if gtx.Now.IsZero() {
		v.hoverT[clickIdx] = target
		return target
	}
	prev := v.hoverTime[clickIdx]
	v.hoverTime[clickIdx] = gtx.Now
	if prev.IsZero() {
		v.hoverT[clickIdx] = target
		return target
	}
	dt := float32(gtx.Now.Sub(prev).Seconds())
	if dt <= 0 {
		return cur
	}
	if dt > 0.05 {
		dt = 0.05
	}
	// invTau = 1/0.045s reaches 95% in ~135ms for crisp, silky hover transitions.
	const invTau = float32(22.222222)
	alpha := 1.0 - float32(math.Exp(float64(-dt*invTau)))
	cur += (target - cur) * alpha
	if math.Abs(float64(target-cur)) <= 0.002 {
		cur = target
	} else {
		gtx.Execute(op.InvalidateCmd{})
	}
	v.hoverT[clickIdx] = cur
	return cur
}

func (v *View) layoutOverlay(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots, n *Node, loopVar string, loopVal any, origin image.Point) layout.Dimensions {
	if n == nil || th == nil || n.FirstChild < 0 {
		return layout.Dimensions{}
	}
	insetX := gtx.Dp(unit.Dp(n.InsetX))
	insetY := gtx.Dp(unit.Dp(n.InsetY))
	availW := gtx.Constraints.Max.X
	availH := gtx.Constraints.Max.Y
	innerMax := image.Pt(max(0, availW-2*insetX), max(0, availH-2*insetY))

	anchor := n.Anchor
	if anchor == "" && n.Align != "" {
		anchor = n.Align
	}
	if anchor == "" {
		anchor = "top-left"
	}

	if anchor == "top-left" {
		offPt := image.Pt(insetX, insetY)
		cgtx := gtx
		cgtx.Constraints.Min = image.Point{}
		cgtx.Constraints.Max = innerMax
		st := op.Offset(offPt).Push(gtx.Ops)
		v.layoutOverlayChildren(cgtx, th, state, actions, slots, n, loopVar, loopVal, origin.Add(offPt))
		st.Pop()
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}

	// Measure children into reusable scratch ops (0 allocs, no event consumption)
	// so we compute exact screen-space PanelOrigin before rendering nested <glass>.
	savedSnap := v.snapRec
	v.snapRec = nil
	v.measureOps.Reset()
	mgtx := gtx
	mgtx.Ops = &v.measureOps
	mgtx.Source = input.Source{}
	mgtx.Constraints.Min = image.Point{}
	mgtx.Constraints.Max = innerMax
	childDims := v.layoutOverlayChildren(mgtx, th, state, nil, slots, n, loopVar, loopVal, image.Point{})
	v.snapRec = savedSnap

	ox := insetX
	oy := insetY
	switch anchor {
	case "top-center":
		ox = max(insetX, (availW-childDims.Size.X)/2)
		oy = insetY
	case "top-right":
		ox = max(insetX, availW-insetX-childDims.Size.X)
		oy = insetY
	case "center-left":
		ox = insetX
		oy = max(insetY, (availH-childDims.Size.Y)/2)
	case "center":
		ox = max(insetX, (availW-childDims.Size.X)/2)
		oy = max(insetY, (availH-childDims.Size.Y)/2)
	case "center-right":
		ox = max(insetX, availW-insetX-childDims.Size.X)
		oy = max(insetY, (availH-childDims.Size.Y)/2)
	case "bottom-left":
		ox = insetX
		oy = max(insetY, availH-insetY-childDims.Size.Y)
	case "bottom-center":
		ox = max(insetX, (availW-childDims.Size.X)/2)
		oy = max(insetY, availH-insetY-childDims.Size.Y)
	case "bottom-right":
		ox = max(insetX, availW-insetX-childDims.Size.X)
		oy = max(insetY, availH-insetY-childDims.Size.Y)
	}

	offPt := image.Pt(ox, oy)
	cgtx := gtx
	cgtx.Constraints.Min = image.Point{}
	cgtx.Constraints.Max = innerMax
	st := op.Offset(offPt).Push(gtx.Ops)
	v.layoutOverlayChildren(cgtx, th, state, actions, slots, n, loopVar, loopVal, origin.Add(offPt))
	st.Pop()
	return layout.Dimensions{Size: gtx.Constraints.Max}
}

func (v *View) layoutOverlayChildren(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots, n *Node, loopVar string, loopVal any, origin image.Point) layout.Dimensions {
	if n == nil || th == nil || n.FirstChild < 0 {
		return layout.Dimensions{}
	}
	if v.nodes[n.FirstChild].NextSibling < 0 {
		return v.layoutNode(gtx, th, state, actions, slots, n.FirstChild, loopVar, loopVal, origin)
	}
	return v.layoutVStack(gtx, th, state, actions, slots, &Node{
		Kind:       TagVStack,
		FirstChild: n.FirstChild,
		Gap:        n.Gap,
	}, loopVar, loopVal, origin)
}

// layoutSegmentedPill renders ONE single unified concentric inset pill active
// indicator (3dp inset, concentric capsule radius, smooth anim.Spring slide)
// shared identically by <segmented> and <tabs>.
func (v *View) layoutSegmentedPill(gtx layout.Context, th *material.Theme, state State, actions Actions, n *Node, origin image.Point) layout.Dimensions {
	if n == nil || th == nil || len(n.Items) == 0 {
		return layout.Dimensions{}
	}
	activeIdx := 0
	if n.BindKey != "" {
		if raw, ok := v.lookup(state, "", nil, n.BindKey); ok {
			switch x := raw.(type) {
			case int:
				activeIdx = x
			case float32:
				activeIdx = int(x)
			}
		}
	}
	if activeIdx < 0 {
		activeIdx = 0
	} else if activeIdx >= len(n.Items) {
		activeIdx = len(n.Items) - 1
	}

	for i := range n.Items {
		if n.TabStart >= 0 && int(n.TabStart)+i < len(v.clicks) {
			cl := &v.clicks[int(n.TabStart)+i]
			if cl.Clicked(gtx) {
				activeIdx = i
				if state != nil && n.BindKey != "" {
					state[n.BindKey] = i
				}
				v.dispatchChange(actions, n.OnChange, Event{Action: n.OnChange, Bind: n.BindKey, Value: i, Index: i})
			}
		}
	}

	inset := gtx.Dp(3)
	if v.inGlassCapsule {
		inset = 0
	}
	gap := gtx.Dp(2)
	padX := gtx.Dp(12)
	padY := gtx.Dp(4)
	minSegH := gtx.Dp(28)
	if v.inGlassCapsule && v.capsuleInnerH > 0 {
		minSegH = v.capsuleInnerH
	}

	startIdx := len(v.childMacros)
	var segXs [32]int
	var segWs [32]int
	var segHoverT [32]float32
	x := inset
	maxH := minSegH

	for i, item := range n.Items {
		if i > 0 {
			x += gap
		}
		active := i == activeIdx
		hovered := false
		cIdx := -1
		if n.TabStart >= 0 && int(n.TabStart)+i < len(v.clicks) {
			cIdx = int(n.TabStart) + i
			if !active {
				hovered = v.clicks[cIdx].Hovered()
			}
		}
		ht := v.stepHover(gtx, cIdx, hovered)
		if i < len(segHoverT) {
			segHoverT[i] = ht
		}
		fg := mixColor(th.Palette.Fg, th.Palette.Bg, 0.32*(1-ht))
		w := font.Normal
		if active {
			fg = th.Palette.Fg
			w = font.SemiBold
		}
		m := op.Record(gtx.Ops)
		cgtx := gtx
		cgtx.Constraints.Min = image.Point{}
		td := drawTextRunLines(cgtx, th, item, font.Font{Typeface: th.Face, Weight: w}, th.TextSize, fg, 1)
		tCall := m.Stop()

		// Lock segment width using SemiBold metrics regardless of active state so
		// switching active segment never resizes the pill by even 1px.
		cellW := td.Size.X
		if !active {
			v.segMeasureOps.Reset()
			mgtx := cgtx
			mgtx.Ops = &v.segMeasureOps
			boldDims := drawTextRunLines(mgtx, th, item, font.Font{Typeface: th.Face, Weight: font.SemiBold}, th.TextSize, fg, 1)
			if boldDims.Size.X > cellW {
				cellW = boldDims.Size.X
			}
		}

		segW := cellW + 2*padX
		segH := max(td.Size.Y+2*padY, minSegH)
		v.childMacros = append(v.childMacros, tCall)
		v.childDims = append(v.childDims, td)
		if i < len(segXs) {
			segXs[i] = x
			segWs[i] = segW
		}
		x += segW
		if segH > maxH {
			maxH = segH
		}
	}

	totalW := x + inset
	totalH := maxH + 2*inset
	innerRad := maxH / 2
	if v.inGlassCapsule && v.capsuleRad > 0 && v.capsuleRad < innerRad {
		innerRad = v.capsuleRad
	}

	pillX := inset
	pillW := 0
	if activeIdx < len(segXs) {
		pillX = segXs[activeIdx]
		pillW = segWs[activeIdx]
	}
	if n.SpringIdx >= 0 && int(n.SpringIdx) < len(v.segX) && pillW > 0 {
		sx := &v.segX[n.SpringIdx]
		sw := &v.segW[n.SpringIdx]
		if !v.segInit[n.SpringIdx] {
			sx.Snap(float64(pillX))
			sw.Snap(float64(pillW))
			v.segInit[n.SpringIdx] = true
		} else {
			sx.SetTarget(float64(pillX))
			sw.SetTarget(float64(pillW))
			pillX = int(math.Round(sx.Drive(gtx.Now, gtx.Source)))
			pillW = int(math.Round(sw.Drive(gtx.Now, gtx.Source)))
		}
	}

	if pillW > 0 && maxH > 0 {
		pillRect := image.Rect(pillX, inset, pillX+pillW, inset+maxH)
		drawInsetPillHighlight(gtx.Ops, isDarkTheme(th), pillRect, innerRad)
	}

	macros := v.childMacros[startIdx:]
	dimsList := v.childDims[startIdx:]
	for i := range macros {
		sx := inset
		sw := dimsList[i].Size.X + 2*padX
		if i < len(segXs) {
			sx = segXs[i]
			sw = segWs[i]
		}
		st := op.Offset(image.Pt(sx, inset)).Push(gtx.Ops)
		if n.TabStart >= 0 && int(n.TabStart)+i < len(v.clicks) {
			cl := &v.clicks[int(n.TabStart)+i]
			cgtx := gtx
			cgtx.Constraints = layout.Exact(image.Pt(sw, maxH))
			var ht float32
			if i != activeIdx && i < len(segHoverT) {
				ht = segHoverT[i]
			}
			dark := isDarkTheme(th)
			cl.Layout(cgtx, func(bgtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(bgtx.Ops)
				if ht > 0.005 {
					drawHoverPillHighlight(bgtx.Ops, dark, image.Rectangle{Max: image.Pt(sw, maxH)}, innerRad, ht)
				}
				off := op.Offset(image.Pt((sw-dimsList[i].Size.X)/2, (maxH-dimsList[i].Size.Y)/2)).Push(bgtx.Ops)
				macros[i].Add(bgtx.Ops)
				off.Pop()
				return layout.Dimensions{Size: image.Pt(sw, maxH)}
			})
		} else {
			off := op.Offset(image.Pt((sw-dimsList[i].Size.X)/2, (maxH-dimsList[i].Size.Y)/2)).Push(gtx.Ops)
			macros[i].Add(gtx.Ops)
			off.Pop()
		}
		st.Pop()
	}

	v.childMacros = v.childMacros[:startIdx]
	v.childDims = v.childDims[:startIdx]
	dims := layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(totalW, totalH))}
	if v.snapRec != nil {
		v.snapRecordSegmented(gtx, th, n, origin, dims.Size, inset, padX, maxH, activeIdx, segXs[:], segWs[:])
	}
	return dims
}

func (v *View) layoutIcon(gtx layout.Context, th *material.Theme, n *Node) layout.Dimensions {
	if n == nil || th == nil {
		return layout.Dimensions{}
	}
	sz := n.IconSize
	if sz <= 0 {
		sz = 18
	}
	fg := th.Palette.Fg
	if n.HasFg {
		fg = n.Fg
	} else if n.Accent || n.Primary {
		fg = th.Palette.ContrastBg
	}
	doc, ok := svg.IconByName(n.IconName)
	if !ok || doc == nil {
		px := gtx.Dp(unit.Dp(sz))
		return layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(px, px))}
	}
	return doc.LayoutTinted(gtx, unit.Dp(sz), fg)
}

func (v *View) layoutIconBtn(gtx layout.Context, th *material.Theme, state State, actions Actions, n *Node, loopVar string, loopVal any, origin image.Point) layout.Dimensions {
	if n == nil || th == nil {
		return layout.Dimensions{}
	}
	var click *widget.Clickable
	if n.ClickIdx >= 0 && int(n.ClickIdx) < len(v.clicks) {
		click = &v.clicks[n.ClickIdx]
		if click.Clicked(gtx) && n.OnClick != "" {
			v.dispatchAction(actions, n.OnClick, Event{Action: n.OnClick, Bind: n.BindKey})
		}
	}
	active := false
	if n.ActiveExpr != "" {
		if strings.EqualFold(n.ActiveExpr, "true") {
			active = !n.ActiveNegated
		} else if strings.EqualFold(n.ActiveExpr, "false") {
			active = n.ActiveNegated
		} else {
			active = v.evalCond(state, loopVar, loopVal, n.ActiveExpr, n.ActiveNegated)
		}
	}

	iconDp := n.IconSize
	if iconDp <= 0 {
		iconDp = 18
	}
	iconPx := gtx.Dp(unit.Dp(iconDp))
	inset := gtx.Dp(3)
	btnW := max(iconPx+gtx.Dp(14), gtx.Dp(32))
	btnH := max(iconPx+gtx.Dp(14), gtx.Dp(32))
	if v.inGlassCapsule {
		inset = 0
		btnW = gtx.Dp(32)
		btnH = gtx.Dp(32)
	}
	if n.Width > 0 {
		btnW = gtx.Dp(unit.Dp(n.Width))
	}
	if n.Height > 0 {
		btnH = gtx.Dp(unit.Dp(n.Height))
	}
	sz := gtx.Constraints.Constrain(image.Pt(btnW, btnH))

	btnHovered := false
	if click != nil {
		btnHovered = !active && click.Hovered() && !n.Disabled
	}
	hoverT := v.stepHover(gtx, int(n.ClickIdx), btnHovered)
	fg := mixColor(th.Palette.Fg, th.Palette.Bg, 0.25*(1-hoverT))
	if active {
		fg = th.Palette.Fg
	}
	if n.HasFg {
		fg = n.Fg
	} else if active && (n.Accent || n.Primary) {
		fg = th.Palette.ContrastBg
	}

	drawBtn := func(bgtx layout.Context) layout.Dimensions {
		if !n.Disabled {
			pointer.CursorPointer.Add(bgtx.Ops)
		}
		if active {
			pillRect := image.Rect(inset, inset, max(inset+1, sz.X-inset), max(inset+1, sz.Y-inset))
			rad := max(min(pillRect.Dx(), pillRect.Dy())/2, gtx.Dp(4))
			drawInsetPillHighlight(bgtx.Ops, isDarkTheme(th), pillRect, rad)
		} else if hoverT > 0.005 {
			pillRect := image.Rect(inset, inset, max(inset+1, sz.X-inset), max(inset+1, sz.Y-inset))
			rad := max(min(pillRect.Dx(), pillRect.Dy())/2, gtx.Dp(4))
			drawHoverPillHighlight(bgtx.Ops, isDarkTheme(th), pillRect, rad, hoverT)
		}
		if doc, ok := svg.IconByName(n.IconName); ok && doc != nil {
			off := op.Offset(image.Pt((sz.X-iconPx)/2, (sz.Y-iconPx)/2)).Push(bgtx.Ops)
			igtx := bgtx
			igtx.Constraints = layout.Exact(image.Pt(iconPx, iconPx))
			doc.LayoutTinted(igtx, unit.Dp(iconDp), fg)
			off.Pop()
		}
		return layout.Dimensions{Size: sz}
	}

	if v.snapRec != nil {
		v.snapRec.recordLeaf("iconbtn", snapshotNodeID(n), n.IconName, image.Rectangle{Min: origin, Max: origin.Add(sz)}, !n.Disabled, 0, 0, false)
	}
	if click != nil {
		cgtx := gtx
		cgtx.Constraints = layout.Exact(sz)
		return click.Layout(cgtx, drawBtn)
	}
	return drawBtn(gtx)
}

func (v *View) layoutAccordion(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots, n *Node, loopVar string, loopVal any, origin image.Point) layout.Dimensions {
	if n == nil || th == nil {
		return layout.Dimensions{}
	}
	isOpen := n.OpenDefault
	useState := n.OpenExpr != ""
	if useState {
		isOpen = v.evalCond(state, loopVar, loopVal, n.OpenExpr, n.OpenNegated)
	} else if n.AccOpenIdx >= 0 && int(n.AccOpenIdx) < len(v.accOpen) {
		isOpen = v.accOpen[n.AccOpenIdx]
	}

	var click *widget.Clickable
	if n.ClickIdx >= 0 && int(n.ClickIdx) < len(v.clicks) {
		click = &v.clicks[n.ClickIdx]
		if click.Clicked(gtx) {
			isOpen = !isOpen
			if useState && state != nil {
				val := isOpen
				if n.OpenNegated {
					val = !val
				}
				state[n.OpenExpr] = val
			} else if n.AccOpenIdx >= 0 && int(n.AccOpenIdx) < len(v.accOpen) {
				v.accOpen[n.AccOpenIdx] = isOpen
			}
			v.dispatchChange(actions, n.OnChange, Event{Action: n.OnChange, Bind: n.OpenExpr, Value: isOpen})
		}
	}

	padX := gtx.Dp(8)
	padY := gtx.Dp(6)
	iconPx := gtx.Dp(14)
	title := n.Title
	if title == "" && len(n.Spans) > 0 {
		title = v.formatSpans(n.Spans, state, loopVar, loopVal)
	}

	m := op.Record(gtx.Ops)
	tgtx := gtx
	tgtx.Constraints.Min = image.Point{}
	td := drawTextRun(tgtx, th, title, font.Font{Typeface: th.Face, Weight: font.SemiBold}, th.TextSize, th.Palette.Fg)
	tCall := m.Stop()

	hdrW := max(gtx.Constraints.Max.X, td.Size.X+iconPx+3*padX)
	if gtx.Constraints.Max.X > 0 {
		hdrW = gtx.Constraints.Max.X
	}
	hdrH := max(td.Size.Y+2*padY, iconPx+2*padY)
	hdrSz := image.Pt(hdrW, hdrH)

	accHovered := false
	if click != nil {
		accHovered = click.Hovered()
	}
	accHoverT := v.stepHover(gtx, int(n.ClickIdx), accHovered)
	drawHdr := func(hgtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(hgtx.Ops)
		if accHoverT > 0.005 {
			drawHoverPillHighlight(hgtx.Ops, isDarkTheme(th), image.Rectangle{Max: hdrSz}, gtx.Dp(8), accHoverT)
		}
		chevName := "chevron"
		if isOpen {
			chevName = "chevron-down"
		}
		if doc, ok := svg.IconByName(chevName); ok && doc != nil {
			off := op.Offset(image.Pt(padX, (hdrH-iconPx)/2)).Push(hgtx.Ops)
			igtx := hgtx
			igtx.Constraints = layout.Exact(image.Pt(iconPx, iconPx))
			doc.LayoutTinted(igtx, unit.Dp(14), mixColor(th.Palette.Fg, th.Palette.Bg, 0.30))
			off.Pop()
		}
		off := op.Offset(image.Pt(padX+iconPx+gtx.Dp(6), (hdrH-td.Size.Y)/2)).Push(hgtx.Ops)
		tCall.Add(hgtx.Ops)
		off.Pop()
		return layout.Dimensions{Size: hdrSz}
	}

	accSnapIdx := -1
	if v.snapRec != nil {
		accSnapIdx = v.snapPushContainer(n)
		v.snapRecordSingleLineControl(gtx, th, "accordion-header", snapshotNodeID(n), title, origin, hdrSz, true, font.Font{Typeface: th.Face, Weight: font.SemiBold}, th.TextSize, hdrW-(2*padX+iconPx+gtx.Dp(6)))
	}
	if click != nil {
		hgtx := gtx
		hgtx.Constraints = layout.Exact(hdrSz)
		click.Layout(hgtx, drawHdr)
	} else {
		drawHdr(gtx)
	}

	totalH := hdrH
	maxW := hdrW
	if isOpen && n.FirstChild >= 0 {
		bodyOff := image.Pt(gtx.Dp(8), hdrH+gtx.Dp(4))
		bgtx := gtx
		bgtx.Constraints.Min = image.Point{}
		bgtx.Constraints.Max = image.Pt(max(0, gtx.Constraints.Max.X-bodyOff.X), max(0, gtx.Constraints.Max.Y-bodyOff.Y))
		st := op.Offset(bodyOff).Push(gtx.Ops)
		bd := v.layoutVStack(bgtx, th, state, actions, slots, &Node{
			Kind:       TagVStack,
			FirstChild: n.FirstChild,
			Gap:        n.Gap,
			Pad:        n.Pad,
		}, loopVar, loopVal, origin.Add(bodyOff))
		st.Pop()
		totalH = bodyOff.Y + bd.Size.Y
		if bodyOff.X+bd.Size.X > maxW {
			maxW = bodyOff.X + bd.Size.X
		}
	}
	dims := layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(maxW, totalH))}
	if v.snapRec != nil {
		v.snapRec.popContainer(accSnapIdx, image.Rectangle{Min: origin, Max: origin.Add(dims.Size)})
	}
	return dims
}

func (v *View) layoutModal(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots, n *Node, loopVar string, loopVal any, origin image.Point) layout.Dimensions {
	if n == nil || th == nil {
		return layout.Dimensions{}
	}
	isOpen := n.OpenDefault
	if n.OpenExpr != "" {
		isOpen = v.evalCond(state, loopVar, loopVal, n.OpenExpr, n.OpenNegated)
	}
	if !isOpen {
		return layout.Dimensions{}
	}

	avail := gtx.Constraints.Max
	if avail.X <= 0 || avail.Y <= 0 {
		return layout.Dimensions{}
	}

	// Close modal immediately on Escape key or dim-backdrop click outside card.
	closeModal := func() {
		if state != nil && n.OpenExpr != "" {
			state[n.OpenExpr] = n.OpenNegated
		}
		handler := n.OnClose
		if handler == "" {
			handler = n.OnChange
		}
		if handler != "" {
			v.dispatchAction(actions, handler, Event{Action: handler, Bind: n.OpenExpr})
		}
	}
	for {
		ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
		if !ok {
			break
		}
		if ke, isKey := ev.(key.Event); isKey && ke.State == key.Press {
			closeModal()
			return layout.Dimensions{}
		}
	}

	var backdropClick *widget.Clickable
	backdropClicked := false
	if n.ClickIdx >= 0 && int(n.ClickIdx) < len(v.clicks) {
		backdropClick = &v.clicks[n.ClickIdx]
		backdropClicked = backdropClick.Clicked(gtx)
	}

	// Dim backdrop scrim covering the full viewport (clickable to dismiss).
	drawScrim := func(sgtx layout.Context) layout.Dimensions {
		paint.FillShape(sgtx.Ops, color.NRGBA{R: 0, G: 0, B: 0, A: 128}, clip.Rect(image.Rectangle{Max: avail}).Op())
		return layout.Dimensions{Size: avail}
	}
	if backdropClick != nil {
		sgtx := gtx
		sgtx.Constraints = layout.Exact(avail)
		backdropClick.Layout(sgtx, drawScrim)
	} else {
		drawScrim(gtx)
	}

	pad := gtx.Dp(unit.Dp(n.Pad))
	if pad == 0 {
		pad = gtx.Dp(18)
	}
	rad := gtx.Dp(16)
	if n.HasRadius {
		rad = gtx.Dp(unit.Dp(n.Radius))
	}
	cardMaxW := min(avail.X-gtx.Dp(32), gtx.Dp(480))
	if n.Width > 0 {
		cardMaxW = min(avail.X-gtx.Dp(32), gtx.Dp(unit.Dp(n.Width)))
	}
	cardMaxH := max(0, avail.Y-gtx.Dp(32))
	innerMax := image.Pt(max(0, cardMaxW-2*pad), max(0, cardMaxH-2*pad))

	savedSnap := v.snapRec
	v.snapRec = nil
	v.measureOps.Reset()
	mgtx := gtx
	mgtx.Ops = &v.measureOps
	mgtx.Source = input.Source{}
	mgtx.Constraints.Min = image.Point{}
	mgtx.Constraints.Max = innerMax
	bodyDims := v.layoutVStack(mgtx, th, state, nil, slots, &Node{
		Kind:       TagVStack,
		FirstChild: n.FirstChild,
		Gap:        n.Gap,
	}, loopVar, loopVal, image.Point{})
	v.snapRec = savedSnap

	titleH := 0
	if n.Title != "" {
		titleH = max(gtx.Sp(th.TextSize)+gtx.Dp(14), gtx.Dp(28))
	}
	boxW := min(cardMaxW, max(bodyDims.Size.X+2*pad, gtx.Dp(260)))
	boxH := min(cardMaxH, bodyDims.Size.Y+titleH+2*pad)
	boxSize := image.Pt(boxW, boxH)
	ox := max(0, (avail.X-boxSize.X)/2)
	oy := max(0, (avail.Y-boxSize.Y)/2)
	cardOrigin := origin.Add(image.Pt(ox, oy))

	st := op.Offset(image.Pt(ox, oy)).Push(gtx.Ops)
	rect := image.Rectangle{Max: boxSize}
	rad = clampRadius(rad, boxSize)

	// Absorb pointer clicks inside the card so they do not dismiss the backdrop
	// or leak to underlying <viewport> nodes.
	cardArea := clip.Rect(rect).Push(gtx.Ops)
	event.Op(gtx.Ops, n)
	for {
		if _, ok := gtx.Event(pointer.Filter{
			Target: n,
			Kinds:  pointer.Press | pointer.Release | pointer.Move | pointer.Drag | pointer.Scroll,
		}); !ok {
			break
		}
	}
	cardArea.Pop()

	// Centered frosted glass 16dp squircle with exact screen-space PanelOrigin
	// (rectangular clip so analytical highp SDF renders silky-smooth corners).
	if n.GlassIdx >= 0 && int(n.GlassIdx) < len(v.glasses) {
		lg := &v.glasses[n.GlassIdx]
		lg.Origin = cardOrigin
		lg.Size = boxSize
		lg.Backdrop = v.backdrop
		lg.ExternalBackdrop = v.extBackdrop
		lg.Params = liquidglass.ParamsForStyle(liquidglass.StyleFrosted, isDarkTheme(th), 0.25, float32(rad))
		gst := clip.Rect(rect).Push(gtx.Ops)
		lg.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		gst.Pop()
	}

	modalSnapIdx := -1
	if v.snapRec != nil {
		modalSnapIdx = v.snapPushContainer(n)
	}
	curY := pad
	if n.Title != "" {
		toff := op.Offset(image.Pt(pad, curY)).Push(gtx.Ops)
		tgtx := gtx
		tgtx.Constraints.Min = image.Point{}
		tgtx.Constraints.Max = image.Pt(max(0, boxSize.X-2*pad), titleH)
		td := drawTextRun(tgtx, th, n.Title, font.Font{Typeface: th.Face, Weight: font.SemiBold}, max(th.TextSize+2, 15), th.Palette.Fg)
		if v.snapRec != nil {
			v.snapRecordSingleLineControl(tgtx, th, "heading", "", n.Title, cardOrigin.Add(image.Pt(pad, curY)), td.Size, false, font.Font{Typeface: th.Face, Weight: font.SemiBold}, max(th.TextSize+2, 15), max(0, boxSize.X-2*pad))
		}
		toff.Pop()
		curY += titleH
	}

	if n.FirstChild >= 0 {
		prevInGlass := v.inGlass
		v.inGlass = true
		boff := image.Pt(pad, curY)
		bst := op.Offset(boff).Push(gtx.Ops)
		cgtx := gtx
		cgtx.Constraints.Min = image.Point{}
		cgtx.Constraints.Max = image.Pt(max(0, boxSize.X-2*pad), max(0, boxSize.Y-curY-pad))
		v.layoutVStack(cgtx, th, state, actions, slots, &Node{
			Kind:       TagVStack,
			FirstChild: n.FirstChild,
			Gap:        n.Gap,
		}, loopVar, loopVal, cardOrigin.Add(boff))
		bst.Pop()
		v.inGlass = prevInGlass
	}
	if v.snapRec != nil {
		v.snapRec.popContainer(modalSnapIdx, image.Rectangle{Min: cardOrigin, Max: cardOrigin.Add(boxSize)})
	}
	st.Pop()
	if backdropClicked {
		closeModal()
	}
	return layout.Dimensions{Size: avail}
}

func (v *View) layoutPopover(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots, n *Node, loopVar string, loopVal any, origin image.Point) layout.Dimensions {
	if n == nil || th == nil {
		return layout.Dimensions{}
	}
	isOpen := n.OpenDefault
	if n.OpenExpr != "" {
		isOpen = v.evalCond(state, loopVar, loopVal, n.OpenExpr, n.OpenNegated)
	}
	if !isOpen {
		return layout.Dimensions{}
	}

	avail := gtx.Constraints.Max
	if avail.X <= 0 || avail.Y <= 0 {
		return layout.Dimensions{}
	}

	closePop := func() {
		if state != nil && n.OpenExpr != "" {
			state[n.OpenExpr] = n.OpenNegated
		}
		handler := n.OnClose
		if handler == "" {
			handler = n.OnChange
		}
		if handler != "" {
			v.dispatchAction(actions, handler, Event{Action: handler, Bind: n.OpenExpr})
		}
	}
	for {
		ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
		if !ok {
			break
		}
		if ke, isKey := ev.(key.Event); isKey && ke.State == key.Press {
			closePop()
			return layout.Dimensions{}
		}
	}

	var backdropClick *widget.Clickable
	backdropClicked := false
	if n.ClickIdx >= 0 && int(n.ClickIdx) < len(v.clicks) {
		backdropClick = &v.clicks[n.ClickIdx]
		backdropClicked = backdropClick.Clicked(gtx)
	}
	if backdropClick != nil {
		sgtx := gtx
		sgtx.Constraints = layout.Exact(avail)
		backdropClick.Layout(sgtx, func(bgtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: avail}
		})
	}

	pad := gtx.Dp(unit.Dp(n.Pad))
	if pad == 0 {
		pad = gtx.Dp(6)
	}
	rad := gtx.Dp(12)
	if n.HasRadius {
		rad = gtx.Dp(unit.Dp(n.Radius))
	}
	popW := gtx.Dp(210)
	if n.Width > 0 {
		popW = gtx.Dp(unit.Dp(n.Width))
	}
	popW = min(popW, max(0, avail.X-gtx.Dp(16)))
	innerMax := image.Pt(max(0, popW-2*pad), max(0, avail.Y-gtx.Dp(16)-2*pad))

	savedSnap := v.snapRec
	v.snapRec = nil
	v.measureOps.Reset()
	mgtx := gtx
	mgtx.Ops = &v.measureOps
	mgtx.Source = input.Source{}
	mgtx.Constraints.Min = image.Point{}
	mgtx.Constraints.Max = innerMax
	bodyDims := v.layoutVStack(mgtx, th, state, nil, slots, &Node{
		Kind:       TagVStack,
		FirstChild: n.FirstChild,
		Gap:        n.Gap,
	}, loopVar, loopVal, image.Point{})
	v.snapRec = savedSnap

	boxSize := image.Pt(max(popW, bodyDims.Size.X+2*pad), min(avail.Y-gtx.Dp(16), bodyDims.Size.Y+2*pad))
	margin := gtx.Dp(8)
	px := int(math.Round(float64(v.lookupFloatPx(state, loopVar, loopVal, n.XExpr, n.PosX))))
	py := int(math.Round(float64(v.lookupFloatPx(state, loopVar, loopVal, n.YExpr, n.PosY))))
	ox := max(margin, min(px, avail.X-boxSize.X-margin))
	oy := max(margin, min(py, avail.Y-boxSize.Y-margin))
	popOrigin := origin.Add(image.Pt(ox, oy))

	st := op.Offset(image.Pt(ox, oy)).Push(gtx.Ops)
	rect := image.Rectangle{Max: boxSize}
	rad = clampRadius(rad, boxSize)

	// Capture all pointer events inside the popover bounding rect so clicks on
	// the popover card never fall through to backdropClick or <viewport>.
	cardArea := clip.Rect(rect).Push(gtx.Ops)
	event.Op(gtx.Ops, n)
	for {
		if _, ok := gtx.Event(pointer.Filter{
			Target: n,
			Kinds:  pointer.Press | pointer.Release | pointer.Move | pointer.Drag | pointer.Scroll,
		}); !ok {
			break
		}
	}
	cardArea.Pop()

	if n.GlassIdx >= 0 && int(n.GlassIdx) < len(v.glasses) {
		lg := &v.glasses[n.GlassIdx]
		lg.Origin = popOrigin
		lg.Size = boxSize
		lg.Backdrop = v.backdrop
		lg.ExternalBackdrop = v.extBackdrop
		lg.Params = liquidglass.ParamsForStyle(liquidglass.StyleFrosted, isDarkTheme(th), 0.25, float32(rad))
		gst := clip.Rect(rect).Push(gtx.Ops)
		lg.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		gst.Pop()
	}

	popSnapIdx := -1
	if v.snapRec != nil {
		popSnapIdx = v.snapPushContainer(n)
	}
	if n.FirstChild >= 0 {
		prevInGlass := v.inGlass
		v.inGlass = true
		cst := clip.UniformRRect(rect, rad).Push(gtx.Ops)
		boff := image.Pt(pad, pad)
		bst := op.Offset(boff).Push(gtx.Ops)
		cgtx := gtx
		cgtx.Constraints.Min = image.Point{}
		cgtx.Constraints.Max = image.Pt(max(0, boxSize.X-2*pad), max(0, boxSize.Y-2*pad))
		v.layoutVStack(cgtx, th, state, actions, slots, &Node{
			Kind:       TagVStack,
			FirstChild: n.FirstChild,
			Gap:        n.Gap,
		}, loopVar, loopVal, popOrigin.Add(boff))
		bst.Pop()
		cst.Pop()
		v.inGlass = prevInGlass
	}
	if v.snapRec != nil {
		v.snapRec.popContainer(popSnapIdx, image.Rectangle{Min: popOrigin, Max: popOrigin.Add(boxSize)})
	}
	st.Pop()
	if backdropClicked {
		closePop()
	}
	return layout.Dimensions{Size: avail}
}
