// SPDX-License-Identifier: Apache-2.0

package stk

import (
	"image"
	"image/color"
	"strings"

	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/liquidglass"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"
	"github.com/NullPunktsystems/santokki/widget/material"
)

// Layout renders the compiled .stk View into gtx using th, state, actions, and slots.
// Steady-state calls execute with 0 heap allocations per frame.
func (v *View) Layout(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots) layout.Dimensions {
	return v.layoutWithSnapshot(gtx, th, state, actions, slots, nil)
}

func (v *View) layoutWithSnapshot(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots, rec *snapshotRecorder) layout.Dimensions {
	if v == nil || len(v.nodes) == 0 {
		return layout.Dimensions{}
	}
	if th == nil {
		return layout.Dimensions{}
	}
	if rec != nil {
		prev := v.snapRec
		v.snapRec = rec
		defer func() { v.snapRec = prev }()
	}
	return v.layoutNode(gtx, th, state, actions, slots, 0, "", nil, image.Point{})
}

func (v *View) layoutNode(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots, idx int32, loopVar string, loopVal any, origin image.Point) layout.Dimensions {
	if idx < 0 || int(idx) >= len(v.nodes) {
		return layout.Dimensions{}
	}
	n := &v.nodes[idx]
	if n.IfExpr != "" && !v.evalCond(state, loopVar, loopVal, n.IfExpr, n.IfNegated) {
		return layout.Dimensions{}
	}

	// Handle for="item in items" repetition.
	if n.ForVar != "" && n.ForListKey != "" && loopVar != n.ForVar {
		return v.layoutFor(gtx, th, state, actions, slots, idx, n, origin)
	}

	// Apply explicit width/height constraints if specified (except for <modal>
	// and <popover>, which apply Width/Height to their inner floating card while
	// preserving full-viewport Constraints.Max for dead-center positioning).
	if n.Kind != TagModal && n.Kind != TagPopover && n.Kind != TagMarquee {
		if n.Width > 0 {
			w := gtx.Dp(unit.Dp(n.Width))
			gtx.Constraints.Min.X = min(w, gtx.Constraints.Max.X)
			gtx.Constraints.Max.X = min(w, gtx.Constraints.Max.X)
		}
		if n.Height > 0 {
			h := gtx.Dp(unit.Dp(n.Height))
			gtx.Constraints.Min.Y = min(h, gtx.Constraints.Max.Y)
			gtx.Constraints.Max.Y = min(h, gtx.Constraints.Max.Y)
		}
	}

	switch n.Kind {
	case TagRoot, TagVStack, TagHStack, TagZStack, TagOverlay, TagGlass, TagCard, TagPanel, TagScroll, TagSplitter:
		snapIdx := -1
		if v.snapRec != nil {
			snapIdx = v.snapPushContainer(n)
		}
		var dims layout.Dimensions
		switch n.Kind {
		case TagRoot, TagVStack:
			dims = v.layoutVStack(gtx, th, state, actions, slots, n, loopVar, loopVal, origin)
		case TagHStack:
			dims = v.layoutHStack(gtx, th, state, actions, slots, n, loopVar, loopVal, origin)
		case TagZStack:
			dims = v.layoutZStack(gtx, th, state, actions, slots, n, loopVar, loopVal, origin)
		case TagOverlay:
			dims = v.layoutOverlay(gtx, th, state, actions, slots, n, loopVar, loopVal, origin)
		case TagGlass:
			dims = v.layoutGlass(gtx, th, state, actions, slots, n, loopVar, loopVal, origin)
		case TagCard, TagPanel:
			dims = v.layoutSurface(gtx, th, state, actions, slots, n, loopVar, loopVal, origin)
		case TagScroll:
			dims = v.layoutScroll(gtx, th, state, actions, slots, n, loopVar, loopVal, origin)
		case TagSplitter:
			dims = v.layoutSplitter(gtx, th, state, actions, slots, n, loopVar, loopVal, origin)
		default:
		}
		if v.snapRec != nil {
			v.snapRec.popContainer(snapIdx, image.Rectangle{Min: origin, Max: origin.Add(dims.Size)})
		}
		return dims
	case TagTabs, TagSegmented:
		return v.layoutSegmentedPill(gtx, th, state, actions, n, origin)
	case TagIconBtn:
		return v.layoutIconBtn(gtx, th, state, actions, n, loopVar, loopVal, origin)
	case TagAccordion:
		return v.layoutAccordion(gtx, th, state, actions, slots, n, loopVar, loopVal, origin)
	case TagModal:
		return v.layoutModal(gtx, th, state, actions, slots, n, loopVar, loopVal, origin)
	case TagPopover:
		return v.layoutPopover(gtx, th, state, actions, slots, n, loopVar, loopVal, origin)
	case TagButton:
		return v.layoutButton(gtx, th, state, actions, n, loopVar, loopVal, origin)
	case TagBadge:
		return v.layoutBadge(gtx, th, state, n, loopVar, loopVal, origin)
	case TagText, TagH1, TagH2, TagH3:
		return v.layoutText(gtx, th, state, n, loopVar, loopVal, origin)
	case TagInput:
		return v.layoutInput(gtx, th, state, actions, n, origin)
	case TagSlider:
		return v.layoutSlider(gtx, th, state, actions, n, origin)
	case TagToggle:
		return v.layoutToggle(gtx, th, state, actions, n, origin)
	case TagToast:
		return v.layoutToast(gtx, th, state, n, loopVar, loopVal, origin)
	case TagMenu:
		return v.layoutMenu(gtx, th, state, actions, n, origin)
	case TagSwatch:
		return v.layoutSwatch(gtx, th, state, actions, n, loopVar, loopVal, origin)
	case TagIcon, TagDivider, TagSpacer, TagCommandPalette, TagDataGrid, TagSlot, TagViewport, TagMarquee:
		var dims layout.Dimensions
		switch n.Kind {
		case TagIcon:
			dims = v.layoutIcon(gtx, th, n)
		case TagDivider:
			dims = v.layoutDivider(gtx, th, n)
		case TagSpacer:
			dims = v.layoutSpacer(gtx, n)
		case TagCommandPalette:
			dims = v.layoutCommandPalette(gtx, th, state, actions, n)
		case TagDataGrid:
			dims = v.layoutDataGrid(gtx, th, state, actions, n)
		case TagSlot:
			if slots != nil {
				if w, ok := slots[n.SlotName]; ok && w != nil {
					dims = w(gtx)
				}
			}
		case TagViewport:
			dims = v.layoutViewport(gtx, n)
		case TagMarquee:
			dims = v.layoutMarquee(gtx, th, state, n, loopVar, loopVal)
		default:
		}
		if v.snapRec != nil {
			v.snapRec.recordLeaf(snapshotTagName(n.Kind), snapshotNodeID(n), "", image.Rectangle{Min: origin, Max: origin.Add(dims.Size)}, false, 0, 0, false)
		}
		return dims
	default:
		return layout.Dimensions{}
	}
}

func (v *View) layoutFor(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots, idx int32, n *Node, origin image.Point) layout.Dimensions {
	raw, ok := v.lookup(state, "", nil, n.ForListKey)
	if !ok || raw == nil {
		return layout.Dimensions{}
	}
	gap := gtx.Dp(unit.Dp(n.Gap))
	y := 0
	maxW := 0
	switch list := raw.(type) {
	case []string:
		for i, item := range list {
			if i > 0 && gap > 0 {
				y += gap
			}
			cgtx := gtx
			cgtx.Constraints.Min = image.Point{}
			cgtx.Constraints.Max.Y = max(0, gtx.Constraints.Max.Y-y)
			offPt := image.Pt(0, y)
			st := op.Offset(offPt).Push(gtx.Ops)
			dims := v.layoutNode(cgtx, th, state, actions, slots, idx, n.ForVar, item, origin.Add(offPt))
			st.Pop()
			if dims.Size.X > maxW {
				maxW = dims.Size.X
			}
			y += dims.Size.Y
		}
	case []any:
		for i, item := range list {
			if i > 0 && gap > 0 {
				y += gap
			}
			cgtx := gtx
			cgtx.Constraints.Min = image.Point{}
			cgtx.Constraints.Max.Y = max(0, gtx.Constraints.Max.Y-y)
			offPt := image.Pt(0, y)
			st := op.Offset(offPt).Push(gtx.Ops)
			dims := v.layoutNode(cgtx, th, state, actions, slots, idx, n.ForVar, item, origin.Add(offPt))
			st.Pop()
			if dims.Size.X > maxW {
				maxW = dims.Size.X
			}
			y += dims.Size.Y
		}
	}
	return layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(maxW, y))}
}

func (v *View) layoutVStack(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots, n *Node, loopVar string, loopVal any, origin image.Point) layout.Dimensions {
	pad := gtx.Dp(unit.Dp(n.Pad))
	gap := gtx.Dp(unit.Dp(n.Gap))

	innerMaxW := max(0, gtx.Constraints.Max.X-2*pad)
	innerMaxH := max(0, gtx.Constraints.Max.Y-2*pad)

	y := pad
	maxW := 0
	first := true
	for child := n.FirstChild; child >= 0; child = v.nodes[child].NextSibling {
		if !first && gap > 0 {
			y += gap
		}
		cgtx := gtx
		cgtx.Constraints.Min = image.Point{}
		cgtx.Constraints.Max = image.Pt(innerMaxW, max(0, innerMaxH-(y-pad)))
		offPt := image.Pt(pad, y)
		st := op.Offset(offPt).Push(gtx.Ops)
		dims := v.layoutNode(cgtx, th, state, actions, slots, child, loopVar, loopVal, origin.Add(offPt))
		st.Pop()
		if dims.Size.X > 0 || dims.Size.Y > 0 {
			first = false
			if dims.Size.X > maxW {
				maxW = dims.Size.X
			}
			y += dims.Size.Y
		}
	}
	totalW := maxW + 2*pad
	totalH := y + pad
	return layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(totalW, totalH))}
}

func clampRadius(rad int, sz image.Point) int {
	maxRad := min(sz.X, sz.Y) / 2
	if maxRad < 0 {
		maxRad = 0
	}
	if rad > maxRad {
		rad = maxRad
	}
	if rad < 0 {
		rad = 0
	}
	return rad
}

func isCompactHStackChild(k TagKind) bool {
	switch k {
	case TagBadge, TagButton, TagIconBtn, TagIcon, TagToggle, TagSegmented, TagTabs, TagSwatch:
		return true
	default:
		return false
	}
}

func (v *View) layoutHStack(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots, n *Node, loopVar string, loopVal any, origin image.Point) layout.Dimensions {
	pad := gtx.Dp(unit.Dp(n.Pad))
	gap := gtx.Dp(unit.Dp(n.Gap))
	innerMaxW := max(0, gtx.Constraints.Max.X-2*pad)
	innerMaxH := max(0, gtx.Constraints.Max.Y-2*pad)

	// Record children into reusable slices so justify="between"/"end"/"center"
	// and align="center"/"end" work with 0 heap allocations.
	startIdx := len(v.childMacros)
	totalW := 0
	maxH := 0
	count := 0

	// For justify="between", measure compact non-wrapping children (badges,
	// buttons, icons, toggles) first so a long sibling <text> receives the
	// remaining width and never crushes a trailing <badge>.
	var childBuf [32]int32
	children := childBuf[:0]
	for child := n.FirstChild; child >= 0; child = v.nodes[child].NextSibling {
		children = append(children, child)
	}

	var snapTrack []hstackSnapChild
	if v.snapRec != nil {
		snapTrack = make([]hstackSnapChild, 0, len(children))
	}
	if n.Justify == "between" && len(children) >= 2 && len(children) <= len(childBuf) {
		var done [32]bool
		var recMacros [32]op.CallOp
		var recDims [32]layout.Dimensions
		var recSnap [32]hstackSnapChild
		reservedW := 0
		compactCount := 0

		for i, child := range children {
			if !isCompactHStackChild(v.nodes[child].Kind) {
				continue
			}
			cgtx := gtx
			cgtx.Constraints.Min = image.Point{}
			remW := max(0, innerMaxW-reservedW)
			if compactCount > 0 {
				remW = max(0, remW-gap)
			}
			cgtx.Constraints.Max = image.Pt(remW, innerMaxH)
			estOrg := origin.Add(image.Pt(pad, pad))
			snStart := 0
			if v.snapRec != nil {
				snStart = len(v.snapRec.snap.Nodes)
			}
			m := op.Record(gtx.Ops)
			dims := v.layoutNode(cgtx, th, state, actions, slots, child, loopVar, loopVal, estOrg)
			call := m.Stop()
			if v.snapRec != nil {
				recSnap[i] = hstackSnapChild{estOrigin: estOrg, startIdx: snStart, endIdx: len(v.snapRec.snap.Nodes)}
			}
			done[i] = true
			recMacros[i] = call
			recDims[i] = dims
			if dims.Size.X > 0 || dims.Size.Y > 0 {
				if compactCount > 0 {
					reservedW += gap
				}
				reservedW += dims.Size.X
				compactCount++
			}
		}

		flexUsedW := 0
		flexCount := 0
		for i, child := range children {
			if done[i] {
				continue
			}
			cgtx := gtx
			cgtx.Constraints.Min = image.Point{}
			used := reservedW + flexUsedW
			gaps := compactCount + flexCount
			remW := max(0, innerMaxW-used-gaps*gap)
			cgtx.Constraints.Max = image.Pt(remW, innerMaxH)
			estOrg := origin.Add(image.Pt(pad+flexUsedW, pad))
			snStart := 0
			if v.snapRec != nil {
				snStart = len(v.snapRec.snap.Nodes)
			}
			m := op.Record(gtx.Ops)
			dims := v.layoutNode(cgtx, th, state, actions, slots, child, loopVar, loopVal, estOrg)
			call := m.Stop()
			if v.snapRec != nil {
				recSnap[i] = hstackSnapChild{estOrigin: estOrg, startIdx: snStart, endIdx: len(v.snapRec.snap.Nodes)}
			}
			recMacros[i] = call
			recDims[i] = dims
			if dims.Size.X > 0 || dims.Size.Y > 0 {
				flexUsedW += dims.Size.X
				flexCount++
			}
		}

		for i := range children {
			dims := recDims[i]
			if dims.Size.X == 0 && dims.Size.Y == 0 {
				continue
			}
			v.childMacros = append(v.childMacros, recMacros[i])
			v.childDims = append(v.childDims, dims)
			if v.snapRec != nil {
				snapTrack = append(snapTrack, recSnap[i])
			}
			if count > 0 {
				totalW += gap
			}
			totalW += dims.Size.X
			if dims.Size.Y > maxH {
				maxH = dims.Size.Y
			}
			count++
		}
	} else {
		for _, child := range children {
			cgtx := gtx
			cgtx.Constraints.Min = image.Point{}
			remW := max(0, innerMaxW-totalW)
			if count > 0 {
				remW = max(0, remW-gap)
			}
			cgtx.Constraints.Max = image.Pt(remW, innerMaxH)
			estX := pad + totalW
			if count > 0 {
				estX += gap
			}
			estOrg := origin.Add(image.Pt(estX, pad))
			snStart := 0
			if v.snapRec != nil {
				snStart = len(v.snapRec.snap.Nodes)
			}
			m := op.Record(gtx.Ops)
			dims := v.layoutNode(cgtx, th, state, actions, slots, child, loopVar, loopVal, estOrg)
			call := m.Stop()
			if dims.Size.X == 0 && dims.Size.Y == 0 {
				continue
			}
			v.childMacros = append(v.childMacros, call)
			v.childDims = append(v.childDims, dims)
			if v.snapRec != nil {
				snapTrack = append(snapTrack, hstackSnapChild{estOrigin: estOrg, startIdx: snStart, endIdx: len(v.snapRec.snap.Nodes)})
			}
			if count > 0 {
				totalW += gap
			}
			totalW += dims.Size.X
			if dims.Size.Y > maxH {
				maxH = dims.Size.Y
			}
			count++
		}
	}

	macros := v.childMacros[startIdx:]
	dimsList := v.childDims[startIdx:]

	extraSpace := max(0, innerMaxW-totalW)
	x := pad
	stepGap := gap
	switch n.Justify {
	case "between":
		if count > 1 && extraSpace > 0 {
			stepGap = gap + extraSpace/(count-1)
		}
	case "center":
		x = pad + extraSpace/2
	case "end":
		x = pad + extraSpace
	}

	align := n.Align
	if align == "" && v.inGlassCapsule {
		align = "center"
	}
	for i := range macros {
		d := dimsList[i]
		y := pad
		switch align {
		case "center":
			y = pad + (maxH-d.Size.Y)/2
		case "end":
			y = pad + (maxH - d.Size.Y)
		}
		st := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
		macros[i].Add(gtx.Ops)
		st.Pop()
		if v.snapRec != nil && i < len(snapTrack) {
			tr := snapTrack[i]
			v.snapRec.shiftSubtree(tr.startIdx, tr.endIdx, origin.Add(image.Pt(x, y)).Sub(tr.estOrigin))
		}
		x += d.Size.X + stepGap
	}

	v.childMacros = v.childMacros[:startIdx]
	v.childDims = v.childDims[:startIdx]

	finalW := totalW + 2*pad
	if n.Justify == "between" || n.Justify == "end" || n.Justify == "center" {
		if innerMaxW > totalW {
			finalW = innerMaxW + 2*pad
		}
	}
	return layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(finalW, maxH+2*pad))}
}

func (v *View) layoutZStack(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots, n *Node, loopVar string, loopVal any, origin image.Point) layout.Dimensions {
	maxW, maxH := 0, 0
	for child := n.FirstChild; child >= 0; child = v.nodes[child].NextSibling {
		cgtx := gtx
		cgtx.Constraints.Min = image.Point{}
		dims := v.layoutNode(cgtx, th, state, actions, slots, child, loopVar, loopVal, origin)
		if dims.Size.X > maxW {
			maxW = dims.Size.X
		}
		if dims.Size.Y > maxH {
			maxH = dims.Size.Y
		}
	}
	return layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(maxW, maxH))}
}

func (v *View) layoutGlass(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots, n *Node, loopVar string, loopVal any, origin image.Point) layout.Dimensions {
	pad := gtx.Dp(unit.Dp(n.Pad))
	rad := gtx.Dp(unit.Dp(8))
	if n.HasRadius {
		rad = gtx.Dp(unit.Dp(n.Radius))
	}

	prevInGlass := v.inGlass
	prevInCapsule := v.inGlassCapsule
	prevCapsuleRad := v.capsuleRad
	prevCapsuleInnerH := v.capsuleInnerH
	isCapsule := n.HasRadius && n.Radius >= 18
	if isCapsule && n.Width > 0 && n.Height > 0 {
		minD := min(gtx.Dp(unit.Dp(n.Width)), gtx.Dp(unit.Dp(n.Height)))
		if rad < minD/2-2 {
			isCapsule = false
		}
	}
	if isCapsule && pad < gtx.Dp(4) {
		pad = gtx.Dp(4)
	}
	v.inGlass = true
	v.inGlassCapsule = isCapsule
	v.capsuleRad = max(rad-pad, 0)
	v.capsuleInnerH = gtx.Dp(28)

	m := op.Record(gtx.Ops)
	cgtx := gtx
	cgtx.Constraints.Min = image.Point{}
	cgtx.Constraints.Max = image.Pt(max(0, gtx.Constraints.Max.X-2*pad), max(0, gtx.Constraints.Max.Y-2*pad))
	childDims := v.layoutVStack(cgtx, th, state, actions, slots, &Node{
		Kind:       TagVStack,
		FirstChild: n.FirstChild,
		Gap:        n.Gap,
	}, loopVar, loopVal, origin.Add(image.Pt(pad, pad)))
	childCall := m.Stop()

	v.inGlass = prevInGlass
	v.inGlassCapsule = prevInCapsule
	v.capsuleRad = prevCapsuleRad
	v.capsuleInnerH = prevCapsuleInnerH

	boxSize := gtx.Constraints.Constrain(image.Pt(childDims.Size.X+2*pad, childDims.Size.Y+2*pad))
	rect := image.Rectangle{Max: boxSize}
	rad = clampRadius(rad, boxSize)

	// Native GPU Liquid Glass pass via paint.NewLiquidGlassOp using auto-tracked
	// screen-space PanelOrigin and shared ExternalBackdrop / Backdrop.
	// Use rectangular bounds (never polygonal UniformRRect) so the GPU shader's
	// analytical highp SDF handles outer rounded corners with subpixel AA.
	if n.GlassIdx >= 0 && int(n.GlassIdx) < len(v.glasses) {
		lg := &v.glasses[n.GlassIdx]
		style := liquidglass.StyleFrosted
		if n.HasGlass {
			style = n.GlassStyle
		}
		lg.Origin = origin
		lg.Size = boxSize
		lg.Backdrop = v.backdrop
		lg.ExternalBackdrop = v.extBackdrop
		lg.Params = liquidglass.ParamsForStyle(style, isDarkTheme(th), 0.25, float32(rad))
		st := clip.Rect(rect).Push(gtx.Ops)
		lg.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		st.Pop()
	}

	if n.HasBg {
		paint.FillShape(gtx.Ops, n.Bg, clip.UniformRRect(rect, rad).Op(gtx.Ops))
	}

	// Clip children strictly inside the rounded glass boundary so buttons,
	// highlights, or text can never poke outside the curved corners.
	cst := clip.UniformRRect(rect, rad).Push(gtx.Ops)
	st := op.Offset(image.Pt(pad, pad)).Push(gtx.Ops)
	childCall.Add(gtx.Ops)
	st.Pop()
	cst.Pop()
	return layout.Dimensions{Size: boxSize}
}

func (v *View) layoutSurface(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots, n *Node, loopVar string, loopVal any, origin image.Point) layout.Dimensions {
	pad := gtx.Dp(unit.Dp(n.Pad))
	if pad == 0 {
		pad = gtx.Dp(10)
	}
	rad := gtx.Dp(unit.Dp(4))
	if n.HasRadius {
		rad = gtx.Dp(unit.Dp(n.Radius))
	}
	m := op.Record(gtx.Ops)
	cgtx := gtx
	cgtx.Constraints.Min = image.Point{}
	cgtx.Constraints.Max = image.Pt(max(0, gtx.Constraints.Max.X-2*pad), max(0, gtx.Constraints.Max.Y-2*pad))
	childDims := v.layoutVStack(cgtx, th, state, actions, slots, &Node{
		Kind:       TagVStack,
		FirstChild: n.FirstChild,
		Gap:        n.Gap,
	}, loopVar, loopVal, origin.Add(image.Pt(pad, pad)))
	childCall := m.Stop()

	boxSize := gtx.Constraints.Constrain(image.Pt(childDims.Size.X+2*pad, childDims.Size.Y+2*pad))
	rect := image.Rectangle{Max: boxSize}
	rad = clampRadius(rad, boxSize)
	bg := th.Palette.Bg
	border := mixColor(th.Palette.Bg, th.Palette.Fg, 0.14)
	if n.HasBg {
		bg = n.Bg
	} else if v.inGlass {
		// Inside <glass>, keep sub-cards genuinely translucent so frosted glass
		// shines cleanly through the entire Inspector/Explorer panel.
		if isDarkTheme(th) {
			bg = color.NRGBA{R: 255, G: 255, B: 255, A: 10}
			border = color.NRGBA{R: 255, G: 255, B: 255, A: 22}
		} else {
			bg = color.NRGBA{R: 0, G: 0, B: 0, A: 8}
			border = color.NRGBA{R: 0, G: 0, B: 0, A: 18}
		}
	} else {
		bg = mixColor(th.Palette.Bg, th.Palette.Fg, 0.05)
	}
	paint.FillShape(gtx.Ops, bg, clip.UniformRRect(rect, rad).Op(gtx.Ops))
	paint.FillShape(gtx.Ops, border, clip.Stroke{
		Path:  clip.UniformRRect(rect, rad).Path(gtx.Ops),
		Width: 1,
	}.Op())

	st := op.Offset(image.Pt(pad, pad)).Push(gtx.Ops)
	childCall.Add(gtx.Ops)
	st.Pop()
	return layout.Dimensions{Size: boxSize}
}

func (v *View) layoutText(gtx layout.Context, th *material.Theme, state State, n *Node, loopVar string, loopVal any, origin image.Point) layout.Dimensions {
	size := th.TextSize
	weight := font.Normal
	switch n.Kind {
	case TagH1:
		size = max(th.TextSize+8, 20)
		weight = font.SemiBold
	case TagH2:
		size = max(th.TextSize+4, 16)
		weight = font.SemiBold
	case TagH3:
		size = max(th.TextSize+2, 14)
		weight = font.Medium
	}
	if n.Bold {
		weight = font.Bold
	}
	col := th.Palette.Fg
	if n.HasFg {
		col = n.Fg
	} else if n.Accent {
		col = th.Palette.ContrastBg
	}

	// Single-span fast path (most headings/labels).
	if len(n.Spans) <= 1 {
		txt := v.formatSpans(n.Spans, state, loopVar, loopVal)
		style := font.Regular
		if n.Italic {
			style = font.Italic
		}
		if len(n.Spans) == 1 {
			switch n.Spans[0].Style {
			case SpanBold:
				weight = font.Bold
			case SpanItalic:
				style = font.Italic
			}
		}
		f := font.Font{Typeface: th.Face, Weight: weight, Style: style}
		d := drawTextRun(gtx, th, txt, f, size, col)
		if v.snapRec != nil {
			v.snapRecordTextLeaf(gtx, th, n, origin, d, txt, f, size)
		}
		return d
	}

	// Multi-span inline Markdown row (**bold**, *italic*, `code`).
	x := 0
	maxH := 0
	for i := range n.Spans {
		sp := n.Spans[i]
		txt := v.formatSpan(sp, state, loopVar, loopVal)
		if txt == "" {
			continue
		}
		w := weight
		st := font.Regular
		sc := col
		switch sp.Style {
		case SpanBold:
			w = font.Bold
		case SpanItalic:
			st = font.Italic
		case SpanCode:
			sc = th.Palette.ContrastBg
		}
		cgtx := gtx
		cgtx.Constraints.Min = image.Point{}
		cgtx.Constraints.Max.X = max(0, gtx.Constraints.Max.X-x)
		off := op.Offset(image.Pt(x, 0)).Push(gtx.Ops)
		d := drawTextRun(cgtx, th, txt, font.Font{Typeface: th.Face, Weight: w, Style: st}, size, sc)
		off.Pop()
		x += d.Size.X
		if d.Size.Y > maxH {
			maxH = d.Size.Y
		}
	}
	dims := layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(x, maxH))}
	if v.snapRec != nil {
		fullTxt := v.formatSpans(n.Spans, state, loopVar, loopVal)
		v.snapRecordTextLeaf(gtx, th, n, origin, dims, fullTxt, font.Font{Typeface: th.Face, Weight: weight}, size)
	}
	return dims
}

func drawTextRun(gtx layout.Context, th *material.Theme, txt string, f font.Font, size unit.Sp, col color.NRGBA) layout.Dimensions {
	return drawTextRunLines(gtx, th, txt, f, size, col, 0)
}

func drawTextRunLines(gtx layout.Context, th *material.Theme, txt string, f font.Font, size unit.Sp, col color.NRGBA, maxLines int) layout.Dimensions {
	if th == nil || th.Shaper == nil {
		// Graceful sizing even in headless unit tests without loaded font faces.
		w := len(txt) * max(gtx.Sp(size)*6/10, 6)
		h := max(gtx.Sp(size)+4, 14)
		return layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(w, h))}
	}
	m := op.Record(gtx.Ops)
	paint.ColorOp{Color: col}.Add(gtx.Ops)
	mat := m.Stop()
	lbl := widget.Label{MaxLines: maxLines}
	return lbl.Layout(gtx, th.Shaper, f, size, txt, mat)
}

func (v *View) evalActive(state State, loopVar string, loopVal any, n *Node) bool {
	if n == nil || n.ActiveExpr == "" {
		return false
	}
	if strings.EqualFold(n.ActiveExpr, "true") {
		return !n.ActiveNegated
	}
	if strings.EqualFold(n.ActiveExpr, "false") {
		return n.ActiveNegated
	}
	return v.evalCond(state, loopVar, loopVal, n.ActiveExpr, n.ActiveNegated)
}

func (v *View) layoutButton(gtx layout.Context, th *material.Theme, state State, actions Actions, n *Node, loopVar string, loopVal any, origin image.Point) layout.Dimensions {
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

	active := v.evalActive(state, loopVar, loopVal, n)
	hovered := click != nil && click.Hovered() && !n.Disabled
	hoverT := v.stepHover(gtx, int(n.ClickIdx), hovered)
	inCapsule := v.inGlassCapsule
	dark := isDarkTheme(th)

	txt := v.formatSpans(n.Spans, state, loopVar, loopVal)
	padX := gtx.Dp(12)
	padY := gtx.Dp(6)
	minH := gtx.Dp(th.FingerSize)
	if n.FullWidth {
		padX = gtx.Dp(10)
		padY = gtx.Dp(5)
		minH = gtx.Dp(26)
	} else if inCapsule {
		padX = gtx.Dp(12)
		padY = gtx.Dp(4)
		minH = gtx.Dp(28)
		if v.capsuleInnerH > 0 {
			minH = v.capsuleInnerH
		}
	}
	rad := gtx.Dp(10)
	if n.FullWidth {
		rad = gtx.Dp(6)
	}
	if n.HasRadius {
		rad = gtx.Dp(unit.Dp(n.Radius))
	}

	weight := font.Medium
	if active {
		weight = font.SemiBold
	}

	bg := mixColor(th.Palette.Bg, th.Palette.Fg, 0.10)
	fg := th.Palette.Fg
	if n.Primary || n.Accent {
		bg = th.Palette.ContrastBg
		fg = th.Palette.ContrastFg
	} else if n.FullWidth || inCapsule || n.Ghost {
		bg = color.NRGBA{}
		if (inCapsule || n.FullWidth) && !active {
			fg = mixColor(th.Palette.Fg, th.Palette.Bg, 0.14*(1-hoverT))
		}
	}
	if n.HasBg {
		bg = n.Bg
	}
	if n.HasFg {
		fg = n.Fg
	}
	if hoverT > 0.005 && bg.A > 0 {
		bg = mixColor(bg, th.Palette.Fg, 0.12*hoverT)
	}

	m := op.Record(gtx.Ops)
	cgtx := gtx
	cgtx.Constraints.Min = image.Point{}
	td := drawTextRunLines(cgtx, th, txt, font.Font{Typeface: th.Face, Weight: weight}, th.TextSize, fg, 1)
	tCall := m.Stop()

	btnW := td.Size.X + 2*padX
	if n.FullWidth && gtx.Constraints.Max.X > 0 {
		btnW = gtx.Constraints.Max.X
	}
	btnSize := gtx.Constraints.Constrain(image.Pt(btnW, max(td.Size.Y+2*padY, minH)))
	rect := image.Rectangle{Max: btnSize}
	if inCapsule && !n.FullWidth {
		rad = btnSize.Y / 2
		if v.capsuleRad > 0 && v.capsuleRad < rad {
			rad = v.capsuleRad
		}
	}
	rad = clampRadius(rad, btnSize)

	drawBtn := func(bgtx layout.Context) layout.Dimensions {
		if !n.Disabled {
			pointer.CursorPointer.Add(bgtx.Ops)
		}
		if inCapsule || n.FullWidth {
			switch {
			case n.Primary || n.Accent || n.HasBg:
				if bg.A > 0 {
					paint.FillShape(bgtx.Ops, bg, clip.UniformRRect(rect, rad).Op(bgtx.Ops))
				}
			case active:
				drawInsetPillHighlight(bgtx.Ops, dark, rect, rad)
			case hoverT > 0.005:
				drawHoverPillHighlight(bgtx.Ops, dark, rect, rad, hoverT)
			}
		} else {
			if active && !n.Primary && !n.Accent && !n.HasBg {
				drawInsetPillHighlight(bgtx.Ops, dark, rect, rad)
			} else if hoverT > 0.005 && !n.Primary && !n.Accent && !n.HasBg {
				drawHoverPillHighlight(bgtx.Ops, dark, rect, rad, hoverT)
			} else if bg.A > 0 {
				paint.FillShape(bgtx.Ops, bg, clip.UniformRRect(rect, rad).Op(bgtx.Ops))
			} else if n.Ghost {
				border := mixColor(th.Palette.Bg, th.Palette.Fg, 0.22)
				paint.FillShape(bgtx.Ops, border, clip.Stroke{
					Path:  clip.UniformRRect(rect, rad).Path(bgtx.Ops),
					Width: 1,
				}.Op())
			}
		}
		textX := (btnSize.X - td.Size.X) / 2
		if n.FullWidth {
			textX = padX
		}
		off := op.Offset(image.Pt(textX, (btnSize.Y-td.Size.Y)/2)).Push(bgtx.Ops)
		tCall.Add(bgtx.Ops)
		off.Pop()
		return layout.Dimensions{Size: btnSize}
	}

	if v.snapRec != nil {
		v.snapRecordSingleLineControl(gtx, th, "button", snapshotNodeID(n), txt, origin, btnSize, !n.Disabled, font.Font{Typeface: th.Face, Weight: weight}, th.TextSize, btnSize.X-2*padX)
	}
	if click != nil && !n.Disabled {
		bgtx := gtx
		bgtx.Constraints = layout.Exact(btnSize)
		return click.Layout(bgtx, drawBtn)
	}
	return drawBtn(gtx)
}

func (v *View) layoutBadge(gtx layout.Context, th *material.Theme, state State, n *Node, loopVar string, loopVal any, origin image.Point) layout.Dimensions {
	if n == nil || th == nil {
		return layout.Dimensions{}
	}
	txt := v.formatSpans(n.Spans, state, loopVar, loopVal)
	padX := gtx.Dp(8)
	padY := gtx.Dp(3)
	minH := 0
	if v.inGlassCapsule {
		padX = gtx.Dp(10)
		padY = gtx.Dp(4)
		minH = gtx.Dp(28)
		if v.capsuleInnerH > 0 {
			minH = v.capsuleInnerH
		}
	}

	bg := mixColor(th.Palette.Bg, th.Palette.Fg, 0.12)
	fg := th.Palette.Fg
	if n.Accent || n.Primary {
		bg = th.Palette.ContrastBg
		fg = th.Palette.ContrastFg
	}
	if n.HasBg {
		bg = n.Bg
	}
	if n.HasFg {
		fg = n.Fg
	}

	m := op.Record(gtx.Ops)
	cgtx := gtx
	cgtx.Constraints.Min = image.Point{}
	if cgtx.Constraints.Max.X > 2*padX {
		cgtx.Constraints.Max.X -= 2 * padX
	}
	td := drawTextRunLines(cgtx, th, txt, font.Font{Typeface: th.Face, Weight: font.SemiBold}, th.TextSize, fg, 1)
	tCall := m.Stop()

	sz := gtx.Constraints.Constrain(image.Pt(td.Size.X+2*padX, max(td.Size.Y+2*padY, minH)))
	rad := sz.Y / 2
	if n.HasRadius && !v.inGlassCapsule {
		rad = gtx.Dp(unit.Dp(n.Radius))
	}
	if v.inGlassCapsule && v.capsuleRad > 0 && v.capsuleRad < rad {
		rad = v.capsuleRad
	}
	rad = clampRadius(rad, sz)
	paint.FillShape(gtx.Ops, bg, clip.UniformRRect(image.Rectangle{Max: sz}, rad).Op(gtx.Ops))
	off := op.Offset(image.Pt((sz.X-td.Size.X)/2, (sz.Y-td.Size.Y)/2)).Push(gtx.Ops)
	tCall.Add(gtx.Ops)
	off.Pop()
	if v.snapRec != nil {
		v.snapRecordSingleLineControl(gtx, th, "badge", snapshotNodeID(n), txt, origin, sz, false, font.Font{Typeface: th.Face, Weight: font.SemiBold}, th.TextSize, sz.X-2*padX)
	}
	return layout.Dimensions{Size: sz}
}

func (v *View) layoutDivider(gtx layout.Context, th *material.Theme, n *Node) layout.Dimensions {
	col := mixColor(th.Palette.Bg, th.Palette.Fg, 0.14)
	if n.HasFg {
		col = n.Fg
	}
	thick := 1
	if n.Vertical {
		h := gtx.Constraints.Max.Y
		if h <= 0 {
			h = gtx.Dp(16)
		}
		paint.FillShape(gtx.Ops, col, clip.Rect(image.Rect(0, 0, thick, h)).Op())
		return layout.Dimensions{Size: image.Pt(thick, h)}
	}
	w := gtx.Constraints.Max.X
	if w <= 0 {
		w = gtx.Dp(64)
	}
	paint.FillShape(gtx.Ops, col, clip.Rect(image.Rect(0, 0, w, thick)).Op())
	return layout.Dimensions{Size: image.Pt(w, thick)}
}

func (v *View) layoutSpacer(gtx layout.Context, n *Node) layout.Dimensions {
	w := gtx.Dp(unit.Dp(n.Width))
	h := gtx.Dp(unit.Dp(n.Height))
	if w == 0 && h == 0 {
		h = gtx.Dp(8)
	}
	return layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(w, h))}
}
