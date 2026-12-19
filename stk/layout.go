// SPDX-License-Identifier: Apache-2.0

package stk

import (
	"image"
	"image/color"

	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"
	"github.com/NullPunktsystems/santokki/widget/commandpalette"
	"github.com/NullPunktsystems/santokki/widget/datagrid"
	"github.com/NullPunktsystems/santokki/widget/material"
	"github.com/NullPunktsystems/santokki/widget/menu"
)

// Layout renders the compiled .stk View into gtx using th, state, actions, and slots.
// Steady-state calls execute with 0 heap allocations per frame.
func (v *View) Layout(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots) layout.Dimensions {
	if v == nil || len(v.nodes) == 0 {
		return layout.Dimensions{}
	}
	if th == nil {
		return layout.Dimensions{}
	}
	return v.layoutNode(gtx, th, state, actions, slots, 0, "", nil)
}

func (v *View) layoutNode(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots, idx int32, loopVar string, loopVal any) layout.Dimensions {
	if idx < 0 || int(idx) >= len(v.nodes) {
		return layout.Dimensions{}
	}
	n := &v.nodes[idx]
	if n.IfExpr != "" && !v.evalCond(state, loopVar, loopVal, n.IfExpr, n.IfNegated) {
		return layout.Dimensions{}
	}

	// Handle for="item in items" repetition.
	if n.ForVar != "" && n.ForListKey != "" && loopVar != n.ForVar {
		return v.layoutFor(gtx, th, state, actions, slots, idx, n)
	}

	// Apply explicit width/height constraints if specified.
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

	switch n.Kind {
	case TagRoot:
		return v.layoutVStack(gtx, th, state, actions, slots, n, loopVar, loopVal)
	case TagVStack:
		return v.layoutVStack(gtx, th, state, actions, slots, n, loopVar, loopVal)
	case TagHStack:
		return v.layoutHStack(gtx, th, state, actions, slots, n, loopVar, loopVal)
	case TagZStack:
		return v.layoutZStack(gtx, th, state, actions, slots, n, loopVar, loopVal)
	case TagGlass:
		return v.layoutGlass(gtx, th, state, actions, slots, n, loopVar, loopVal)
	case TagCard, TagPanel:
		return v.layoutSurface(gtx, th, state, actions, slots, n, loopVar, loopVal)
	case TagTabs:
		return v.layoutTabs(gtx, th, state, actions, n)
	case TagButton:
		return v.layoutButton(gtx, th, state, actions, n, loopVar, loopVal)
	case TagBadge:
		return v.layoutBadge(gtx, th, state, n, loopVar, loopVal)
	case TagText, TagH1, TagH2, TagH3:
		return v.layoutText(gtx, th, state, n, loopVar, loopVal)
	case TagDivider:
		return v.layoutDivider(gtx, th, n)
	case TagSpacer:
		return v.layoutSpacer(gtx, n)
	case TagInput:
		return v.layoutInput(gtx, th, state, actions, n)
	case TagSlider:
		return v.layoutSlider(gtx, th, state, actions, n)
	case TagToggle:
		return v.layoutToggle(gtx, th, state, actions, n)
	case TagScroll:
		return v.layoutScroll(gtx, th, state, actions, slots, n, loopVar, loopVal)
	case TagSplitter:
		return v.layoutSplitter(gtx, th, state, actions, slots, n, loopVar, loopVal)
	case TagToast:
		return v.layoutToast(gtx, th, state, n, loopVar, loopVal)
	case TagCommandPalette:
		return v.layoutCommandPalette(gtx, th, state, actions, n)
	case TagDataGrid:
		return v.layoutDataGrid(gtx, th, state, actions, n)
	case TagMenu:
		return v.layoutMenu(gtx, th, state, actions, n)
	case TagSlot:
		if slots != nil {
			if w, ok := slots[n.SlotName]; ok && w != nil {
				return w(gtx)
			}
		}
		return layout.Dimensions{}
	default:
		return layout.Dimensions{}
	}
}

func (v *View) layoutFor(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots, idx int32, n *Node) layout.Dimensions {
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
			st := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
			dims := v.layoutNode(cgtx, th, state, actions, slots, idx, n.ForVar, item)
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
			st := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
			dims := v.layoutNode(cgtx, th, state, actions, slots, idx, n.ForVar, item)
			st.Pop()
			if dims.Size.X > maxW {
				maxW = dims.Size.X
			}
			y += dims.Size.Y
		}
	}
	return layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(maxW, y))}
}

func (v *View) layoutVStack(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots, n *Node, loopVar string, loopVal any) layout.Dimensions {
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
		st := op.Offset(image.Pt(pad, y)).Push(gtx.Ops)
		dims := v.layoutNode(cgtx, th, state, actions, slots, child, loopVar, loopVal)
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

func (v *View) layoutHStack(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots, n *Node, loopVar string, loopVal any) layout.Dimensions {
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

	for child := n.FirstChild; child >= 0; child = v.nodes[child].NextSibling {
		cgtx := gtx
		cgtx.Constraints.Min = image.Point{}
		remW := max(0, innerMaxW-totalW)
		if count > 0 {
			remW = max(0, remW-gap)
		}
		cgtx.Constraints.Max = image.Pt(remW, innerMaxH)
		m := op.Record(gtx.Ops)
		dims := v.layoutNode(cgtx, th, state, actions, slots, child, loopVar, loopVal)
		call := m.Stop()
		if dims.Size.X == 0 && dims.Size.Y == 0 {
			continue
		}
		v.childMacros = append(v.childMacros, call)
		v.childDims = append(v.childDims, dims)
		if count > 0 {
			totalW += gap
		}
		totalW += dims.Size.X
		if dims.Size.Y > maxH {
			maxH = dims.Size.Y
		}
		count++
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

	for i := range macros {
		d := dimsList[i]
		y := pad
		switch n.Align {
		case "center":
			y = pad + (maxH-d.Size.Y)/2
		case "end":
			y = pad + (maxH - d.Size.Y)
		}
		st := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
		macros[i].Add(gtx.Ops)
		st.Pop()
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

func (v *View) layoutZStack(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots, n *Node, loopVar string, loopVal any) layout.Dimensions {
	maxW, maxH := 0, 0
	for child := n.FirstChild; child >= 0; child = v.nodes[child].NextSibling {
		cgtx := gtx
		cgtx.Constraints.Min = image.Point{}
		dims := v.layoutNode(cgtx, th, state, actions, slots, child, loopVar, loopVal)
		if dims.Size.X > maxW {
			maxW = dims.Size.X
		}
		if dims.Size.Y > maxH {
			maxH = dims.Size.Y
		}
	}
	return layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(maxW, maxH))}
}

func (v *View) layoutGlass(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots, n *Node, loopVar string, loopVal any) layout.Dimensions {
	pad := gtx.Dp(unit.Dp(n.Pad))
	rad := gtx.Dp(unit.Dp(8))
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
	}, loopVar, loopVal)
	childCall := m.Stop()

	boxSize := gtx.Constraints.Constrain(image.Pt(childDims.Size.X+2*pad, childDims.Size.Y+2*pad))
	rect := image.Rectangle{Max: boxSize}

	// Native GPU Liquid Glass pass (0 CPU readback on OpenGL 3.3+/GLES 3.0+).
	if n.GlassIdx >= 0 && int(n.GlassIdx) < len(v.glasses) {
		lg := &v.glasses[n.GlassIdx]
		lg.Size = boxSize
		lg.Params.CornerRadius = float32(rad)
		st := clip.UniformRRect(rect, rad).Push(gtx.Ops)
		lg.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		st.Pop()
	}

	// Crisp 1-physical-pixel rim hairline.
	borderCol := color.NRGBA{R: 255, G: 255, B: 255, A: 28}
	if n.HasBg {
		paint.FillShape(gtx.Ops, n.Bg, clip.UniformRRect(rect, rad).Op(gtx.Ops))
	}
	paint.FillShape(gtx.Ops, borderCol, clip.Stroke{
		Path:  clip.UniformRRect(rect, rad).Path(gtx.Ops),
		Width: 1,
	}.Op())

	st := op.Offset(image.Pt(pad, pad)).Push(gtx.Ops)
	childCall.Add(gtx.Ops)
	st.Pop()
	return layout.Dimensions{Size: boxSize}
}

func (v *View) layoutSurface(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots, n *Node, loopVar string, loopVal any) layout.Dimensions {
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
	}, loopVar, loopVal)
	childCall := m.Stop()

	boxSize := gtx.Constraints.Constrain(image.Pt(childDims.Size.X+2*pad, childDims.Size.Y+2*pad))
	rect := image.Rectangle{Max: boxSize}
	bg := th.Palette.Bg
	if n.HasBg {
		bg = n.Bg
	} else {
		bg = mixColor(th.Palette.Bg, th.Palette.Fg, 0.05)
	}
	paint.FillShape(gtx.Ops, bg, clip.UniformRRect(rect, rad).Op(gtx.Ops))
	border := mixColor(th.Palette.Bg, th.Palette.Fg, 0.14)
	paint.FillShape(gtx.Ops, border, clip.Stroke{
		Path:  clip.UniformRRect(rect, rad).Path(gtx.Ops),
		Width: 1,
	}.Op())

	st := op.Offset(image.Pt(pad, pad)).Push(gtx.Ops)
	childCall.Add(gtx.Ops)
	st.Pop()
	return layout.Dimensions{Size: boxSize}
}

func (v *View) layoutText(gtx layout.Context, th *material.Theme, state State, n *Node, loopVar string, loopVal any) layout.Dimensions {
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
		return drawTextRun(gtx, th, txt, font.Font{Typeface: th.Face, Weight: weight, Style: style}, size, col)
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
	return layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(x, maxH))}
}

func drawTextRun(gtx layout.Context, th *material.Theme, txt string, f font.Font, size unit.Sp, col color.NRGBA) layout.Dimensions {
	if th.Shaper == nil {
		// Graceful sizing even in headless unit tests without loaded font faces.
		w := len(txt) * max(gtx.Sp(size)*6/10, 6)
		h := max(gtx.Sp(size)+4, 14)
		return layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(w, h))}
	}
	m := op.Record(gtx.Ops)
	paint.ColorOp{Color: col}.Add(gtx.Ops)
	mat := m.Stop()
	lbl := widget.Label{MaxLines: 0}
	return lbl.Layout(gtx, th.Shaper, f, size, txt, mat)
}

func (v *View) layoutButton(gtx layout.Context, th *material.Theme, state State, actions Actions, n *Node, loopVar string, loopVal any) layout.Dimensions {
	var click *widget.Clickable
	if n.ClickIdx >= 0 && int(n.ClickIdx) < len(v.clicks) {
		click = &v.clicks[n.ClickIdx]
		if click.Clicked(gtx) && n.OnClick != "" && actions != nil {
			if fn, ok := actions[n.OnClick]; ok && fn != nil {
				fn(Event{Action: n.OnClick, Bind: n.BindKey})
			}
		}
	}

	txt := v.formatSpans(n.Spans, state, loopVar, loopVal)
	padX := gtx.Dp(12)
	padY := gtx.Dp(6)
	rad := gtx.Dp(4)
	if n.HasRadius {
		rad = gtx.Dp(unit.Dp(n.Radius))
	}

	bg := mixColor(th.Palette.Bg, th.Palette.Fg, 0.10)
	fg := th.Palette.Fg
	if n.Primary || n.Accent {
		bg = th.Palette.ContrastBg
		fg = th.Palette.ContrastFg
	} else if n.Ghost {
		bg = color.NRGBA{}
	}
	if n.HasBg {
		bg = n.Bg
	}
	if n.HasFg {
		fg = n.Fg
	}
	if click != nil && click.Hovered() && !n.Disabled {
		bg = mixColor(bg, th.Palette.Fg, 0.12)
	}

	m := op.Record(gtx.Ops)
	cgtx := gtx
	cgtx.Constraints.Min = image.Point{}
	td := drawTextRun(cgtx, th, txt, font.Font{Typeface: th.Face, Weight: font.Medium}, th.TextSize, fg)
	tCall := m.Stop()

	btnSize := gtx.Constraints.Constrain(image.Pt(td.Size.X+2*padX, max(td.Size.Y+2*padY, gtx.Dp(th.FingerSize))))
	rect := image.Rectangle{Max: btnSize}
	if bg.A > 0 {
		paint.FillShape(gtx.Ops, bg, clip.UniformRRect(rect, rad).Op(gtx.Ops))
	} else if n.Ghost {
		border := mixColor(th.Palette.Bg, th.Palette.Fg, 0.22)
		paint.FillShape(gtx.Ops, border, clip.Stroke{
			Path:  clip.UniformRRect(rect, rad).Path(gtx.Ops),
			Width: 1,
		}.Op())
	}
	off := op.Offset(image.Pt((btnSize.X-td.Size.X)/2, (btnSize.Y-td.Size.Y)/2)).Push(gtx.Ops)
	tCall.Add(gtx.Ops)
	off.Pop()

	return layout.Dimensions{Size: btnSize}
}

func (v *View) layoutBadge(gtx layout.Context, th *material.Theme, state State, n *Node, loopVar string, loopVal any) layout.Dimensions {
	txt := v.formatSpans(n.Spans, state, loopVar, loopVal)
	padX := gtx.Dp(8)
	padY := gtx.Dp(3)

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
	td := drawTextRun(cgtx, th, txt, font.Font{Typeface: th.Face, Weight: font.SemiBold}, th.TextSize, fg)
	tCall := m.Stop()

	sz := gtx.Constraints.Constrain(image.Pt(td.Size.X+2*padX, td.Size.Y+2*padY))
	rad := sz.Y / 2
	paint.FillShape(gtx.Ops, bg, clip.UniformRRect(image.Rectangle{Max: sz}, rad).Op(gtx.Ops))
	off := op.Offset(image.Pt(padX, padY)).Push(gtx.Ops)
	tCall.Add(gtx.Ops)
	off.Pop()
	return layout.Dimensions{Size: sz}
}

func (v *View) layoutTabs(gtx layout.Context, th *material.Theme, state State, actions Actions, n *Node) layout.Dimensions {
	if len(n.Items) == 0 {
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

	gap := gtx.Dp(4)
	padX := gtx.Dp(10)
	padY := gtx.Dp(6)
	x := 0
	maxH := 0

	for i, item := range n.Items {
		if n.TabStart >= 0 && int(n.TabStart)+i < len(v.clicks) {
			cl := &v.clicks[int(n.TabStart)+i]
			if cl.Clicked(gtx) {
				activeIdx = i
				if state != nil && n.BindKey != "" {
					state[n.BindKey] = i
				}
				if n.OnChange != "" && actions != nil {
					if fn, ok := actions[n.OnChange]; ok && fn != nil {
						fn(Event{Action: n.OnChange, Bind: n.BindKey, Value: i, Index: i})
					}
				}
			}
		}
		if i > 0 {
			x += gap
		}
		active := i == activeIdx
		fg := mixColor(th.Palette.Fg, th.Palette.Bg, 0.35)
		w := font.Normal
		if active {
			fg = th.Palette.Fg
			w = font.SemiBold
		}
		m := op.Record(gtx.Ops)
		cgtx := gtx
		cgtx.Constraints.Min = image.Point{}
		td := drawTextRun(cgtx, th, item, font.Font{Typeface: th.Face, Weight: w}, th.TextSize, fg)
		tCall := m.Stop()

		tabW := td.Size.X + 2*padX
		tabH := td.Size.Y + 2*padY
		st := op.Offset(image.Pt(x, 0)).Push(gtx.Ops)
		if active {
			paint.FillShape(gtx.Ops, mixColor(th.Palette.Bg, th.Palette.Fg, 0.10), clip.UniformRRect(image.Rect(0, 0, tabW, tabH), gtx.Dp(4)).Op(gtx.Ops))
			barH := max(gtx.Dp(2), 2)
			paint.FillShape(gtx.Ops, th.Palette.ContrastBg, clip.Rect(image.Rect(padX/2, tabH-barH, tabW-padX/2, tabH)).Op())
		}
		off := op.Offset(image.Pt(padX, padY)).Push(gtx.Ops)
		tCall.Add(gtx.Ops)
		off.Pop()
		st.Pop()

		x += tabW
		if tabH > maxH {
			maxH = tabH
		}
	}
	return layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(x, maxH))}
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

func (v *View) layoutSlider(gtx layout.Context, th *material.Theme, state State, actions Actions, n *Node) layout.Dimensions {
	if n.FloatIdx < 0 || int(n.FloatIdx) >= len(v.floats) {
		return layout.Dimensions{}
	}
	fl := &v.floats[n.FloatIdx]
	minV, maxV := n.Min, n.Max
	if maxV <= minV {
		maxV = minV + 100
	}
	if n.BindKey != "" {
		if raw, ok := v.lookup(state, "", nil, n.BindKey); ok {
			switch x := raw.(type) {
			case float32:
				fl.Value = x
			case float64:
				fl.Value = float32(x)
			case int:
				fl.Value = float32(x)
			}
		}
	}
	if fl.Update(gtx) {
		if state != nil && n.BindKey != "" {
			state[n.BindKey] = fl.Value
		}
		if n.OnChange != "" && actions != nil {
			if fn, ok := actions[n.OnChange]; ok && fn != nil {
				fn(Event{Action: n.OnChange, Bind: n.BindKey, Value: fl.Value})
			}
		}
	}
	var norm float32
	if span := maxV - minV; span > 0 {
		norm = (fl.Value - minV) / span
	}
	if norm < 0 {
		norm = 0
	}
	if norm > 1 {
		norm = 1
	}

	w := gtx.Constraints.Max.X
	if w <= 0 {
		w = gtx.Dp(160)
	}
	h := gtx.Dp(20)
	trackH := max(gtx.Dp(4), 3)
	trackY := (h - trackH) / 2
	paint.FillShape(gtx.Ops, mixColor(th.Palette.Bg, th.Palette.Fg, 0.16), clip.UniformRRect(image.Rect(0, trackY, w, trackY+trackH), trackH/2).Op(gtx.Ops))
	fillW := int(float32(w) * norm)
	if fillW > 0 {
		paint.FillShape(gtx.Ops, th.Palette.ContrastBg, clip.UniformRRect(image.Rect(0, trackY, fillW, trackY+trackH), trackH/2).Op(gtx.Ops))
	}
	knobR := gtx.Dp(6)
	kx := max(knobR, min(w-knobR, fillW))
	paint.FillShape(gtx.Ops, th.Palette.Fg, clip.Ellipse(image.Rect(kx-knobR, h/2-knobR, kx+knobR, h/2+knobR)).Op(gtx.Ops))
	return layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(w, h))}
}

func (v *View) layoutToggle(gtx layout.Context, th *material.Theme, state State, actions Actions, n *Node) layout.Dimensions {
	if n.BoolIdx < 0 || int(n.BoolIdx) >= len(v.bools) {
		return layout.Dimensions{}
	}
	bl := &v.bools[n.BoolIdx]
	if n.BindKey != "" {
		if raw, ok := v.lookup(state, "", nil, n.BindKey); ok {
			if bv, isBool := raw.(bool); isBool {
				bl.Value = bv
			}
		}
	}
	if bl.Update(gtx) {
		if state != nil && n.BindKey != "" {
			state[n.BindKey] = bl.Value
		}
		if n.OnChange != "" && actions != nil {
			if fn, ok := actions[n.OnChange]; ok && fn != nil {
				fn(Event{Action: n.OnChange, Bind: n.BindKey, Value: bl.Value})
			}
		}
	}

	w := gtx.Dp(36)
	h := gtx.Dp(20)
	bg := mixColor(th.Palette.Bg, th.Palette.Fg, 0.18)
	knobX := gtx.Dp(3)
	if bl.Value {
		bg = th.Palette.ContrastBg
		knobX = w - h + gtx.Dp(3)
	}
	paint.FillShape(gtx.Ops, bg, clip.UniformRRect(image.Rect(0, 0, w, h), h/2).Op(gtx.Ops))
	knobD := h - gtx.Dp(6)
	paint.FillShape(gtx.Ops, th.Palette.Fg, clip.Ellipse(image.Rect(knobX, gtx.Dp(3), knobX+knobD, gtx.Dp(3)+knobD)).Op(gtx.Ops))
	return layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(w, h))}
}

func (v *View) layoutInput(gtx layout.Context, th *material.Theme, state State, actions Actions, n *Node) layout.Dimensions {
	if n.EditorIdx < 0 || int(n.EditorIdx) >= len(v.editors) {
		return layout.Dimensions{}
	}
	ed := &v.editors[n.EditorIdx]
	if n.BindKey != "" {
		if cur, ok := v.lookup(state, "", nil, n.BindKey); ok {
			if s, isStr := cur.(string); isStr && ed.Len() == 0 && s != "" {
				ed.SetText(s)
			}
		}
	}
	for {
		ev, ok := ed.Update(gtx)
		if !ok {
			break
		}
		if _, changed := ev.(widget.ChangeEvent); changed {
			txt := ed.Text()
			if state != nil && n.BindKey != "" {
				state[n.BindKey] = txt
			}
			if n.OnChange != "" && actions != nil {
				if fn, ok := actions[n.OnChange]; ok && fn != nil {
					fn(Event{Action: n.OnChange, Bind: n.BindKey, Value: txt})
				}
			}
		}
	}

	w := gtx.Constraints.Max.X
	if w <= 0 {
		w = gtx.Dp(180)
	}
	h := max(gtx.Dp(28), gtx.Sp(th.TextSize)+gtx.Dp(12))
	rect := image.Rect(0, 0, w, h)
	paint.FillShape(gtx.Ops, mixColor(th.Palette.Bg, th.Palette.Fg, 0.06), clip.UniformRRect(rect, gtx.Dp(4)).Op(gtx.Ops))
	paint.FillShape(gtx.Ops, mixColor(th.Palette.Bg, th.Palette.Fg, 0.22), clip.Stroke{
		Path:  clip.UniformRRect(rect, gtx.Dp(4)).Path(gtx.Ops),
		Width: 1,
	}.Op())

	if th.Shaper != nil {
		pad := gtx.Dp(6)
		m := op.Record(gtx.Ops)
		paint.ColorOp{Color: th.Palette.Fg}.Add(gtx.Ops)
		textMat := m.Stop()
		m2 := op.Record(gtx.Ops)
		paint.ColorOp{Color: mixColor(th.Palette.ContrastBg, th.Palette.Bg, 0.5)}.Add(gtx.Ops)
		selMat := m2.Stop()

		egtx := gtx
		egtx.Constraints = layout.Exact(image.Pt(max(0, w-2*pad), max(0, h-2*pad)))
		off := op.Offset(image.Pt(pad, pad)).Push(gtx.Ops)
		ed.Layout(egtx, th.Shaper, font.Font{Typeface: th.Face}, th.TextSize, textMat, selMat)
		off.Pop()
	}
	return layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(w, h))}
}

func (v *View) layoutScroll(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots, n *Node, loopVar string, loopVal any) layout.Dimensions {
	// Clip to available viewport and lay out vertical stack inside.
	st := clip.Rect(image.Rectangle{Max: gtx.Constraints.Max}).Push(gtx.Ops)
	dims := v.layoutVStack(gtx, th, state, actions, slots, n, loopVar, loopVal)
	st.Pop()
	return dims
}

func (v *View) layoutSplitter(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots, n *Node, loopVar string, loopVal any) layout.Dimensions {
	first := n.FirstChild
	if first < 0 {
		return layout.Dimensions{}
	}
	second := v.nodes[first].NextSibling
	ratio := n.Ratio
	if n.SplitIdx >= 0 && int(n.SplitIdx) < len(v.splits) {
		ratio = v.splits[n.SplitIdx].Ratio
	}
	if ratio <= 0.05 || ratio >= 0.95 {
		ratio = 0.5
	}
	bar := gtx.Dp(4)
	if n.Vertical {
		h1 := int(float32(max(0, gtx.Constraints.Max.Y-bar)) * ratio)
		h2 := max(0, gtx.Constraints.Max.Y-bar-h1)
		g1 := gtx
		g1.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, h1))
		v.layoutNode(g1, th, state, actions, slots, first, loopVar, loopVal)
		if second >= 0 {
			g2 := gtx
			g2.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, h2))
			off := op.Offset(image.Pt(0, h1+bar)).Push(gtx.Ops)
			v.layoutNode(g2, th, state, actions, slots, second, loopVar, loopVal)
			off.Pop()
		}
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	w1 := int(float32(max(0, gtx.Constraints.Max.X-bar)) * ratio)
	w2 := max(0, gtx.Constraints.Max.X-bar-w1)
	g1 := gtx
	g1.Constraints = layout.Exact(image.Pt(w1, gtx.Constraints.Max.Y))
	v.layoutNode(g1, th, state, actions, slots, first, loopVar, loopVal)
	if second >= 0 {
		g2 := gtx
		g2.Constraints = layout.Exact(image.Pt(w2, gtx.Constraints.Max.Y))
		off := op.Offset(image.Pt(w1+bar, 0)).Push(gtx.Ops)
		v.layoutNode(g2, th, state, actions, slots, second, loopVar, loopVal)
		off.Pop()
	}
	return layout.Dimensions{Size: gtx.Constraints.Max}
}

func (v *View) layoutToast(gtx layout.Context, th *material.Theme, state State, n *Node, loopVar string, loopVal any) layout.Dimensions {
	txt := v.formatSpans(n.Spans, state, loopVar, loopVal)
	padX := gtx.Dp(12)
	padY := gtx.Dp(8)
	m := op.Record(gtx.Ops)
	cgtx := gtx
	cgtx.Constraints.Min = image.Point{}
	td := drawTextRun(cgtx, th, txt, font.Font{Typeface: th.Face, Weight: font.Medium}, th.TextSize, th.Palette.Fg)
	tCall := m.Stop()

	sz := gtx.Constraints.Constrain(image.Pt(td.Size.X+2*padX, td.Size.Y+2*padY))
	bg := mixColor(th.Palette.Bg, th.Palette.Fg, 0.12)
	paint.FillShape(gtx.Ops, bg, clip.UniformRRect(image.Rectangle{Max: sz}, gtx.Dp(6)).Op(gtx.Ops))
	paint.FillShape(gtx.Ops, th.Palette.ContrastBg, clip.Rect(image.Rect(0, 0, gtx.Dp(3), sz.Y)).Op())
	off := op.Offset(image.Pt(padX, padY)).Push(gtx.Ops)
	tCall.Add(gtx.Ops)
	off.Pop()
	return layout.Dimensions{Size: sz}
}

func (v *View) layoutCommandPalette(gtx layout.Context, th *material.Theme, state State, actions Actions, n *Node) layout.Dimensions {
	if n.PaletteIdx < 0 || int(n.PaletteIdx) >= len(v.palettes) {
		return layout.Dimensions{}
	}
	pal := v.palettes[n.PaletteIdx]
	cmds := v.paletteCmds[n.PaletteIdx]
	if n.BindKey != "" {
		if raw, ok := v.lookup(state, "", nil, n.BindKey); ok {
			if b, isBool := raw.(bool); isBool {
				pal.Open = b
			}
		}
	}
	if chosen, ok := pal.Update(gtx, cmds); ok {
		if state != nil && n.BindKey != "" {
			state[n.BindKey] = false
		}
		handler := n.OnChange
		if handler == "" {
			handler = n.OnClick
		}
		if handler != "" && actions != nil {
			if fn, exists := actions[handler]; exists && fn != nil {
				fn(Event{Action: handler, Bind: n.BindKey, Value: chosen.ID})
			}
		}
	}
	if !pal.Open {
		return layout.Dimensions{}
	}
	headerText := n.Placeholder
	if headerText == "" {
		headerText = "Type a command..."
	}
	return pal.Layout(gtx, cmds,
		func(hgtx layout.Context) layout.Dimensions {
			return drawTextRun(hgtx, th, headerText, font.Font{Typeface: th.Face, Weight: font.Medium}, th.TextSize, th.Palette.Fg)
		},
		func(rgtx layout.Context, cmd commandpalette.Command, selected bool) layout.Dimensions {
			col := th.Palette.Fg
			if selected {
				col = th.Palette.ContrastBg
			}
			return drawTextRun(rgtx, th, cmd.Title, font.Font{Typeface: th.Face}, th.TextSize, col)
		},
	)
}

func (v *View) layoutDataGrid(gtx layout.Context, th *material.Theme, state State, actions Actions, n *Node) layout.Dimensions {
	if n.GridIdx < 0 || int(n.GridIdx) >= len(v.grids) {
		return layout.Dimensions{}
	}
	grid := v.grids[n.GridIdx]
	var rowData [][]string
	if n.RowsKey != "" {
		if raw, ok := v.lookup(state, "", nil, n.RowsKey); ok {
			switch r := raw.(type) {
			case [][]string:
				rowData = r
				grid.RowCount = len(r)
			case []string:
				grid.RowCount = len(r)
			}
		}
	}
	if n.BindKey != "" {
		if raw, ok := v.lookup(state, "", nil, n.BindKey); ok {
			if idx, ok := raw.(int); ok {
				grid.SelectedRow = idx
			}
		}
	}
	return grid.Layout(gtx,
		func(cgtx layout.Context, col int, c datagrid.Column, dir datagrid.SortDir) layout.Dimensions {
			return drawTextRun(cgtx, th, c.Title, font.Font{Typeface: th.Face, Weight: font.Bold}, th.TextSize, th.Palette.Fg)
		},
		func(cgtx layout.Context, row, col int, selected bool) layout.Dimensions {
			cell := ""
			if row >= 0 && row < len(rowData) && col >= 0 && col < len(rowData[row]) {
				cell = rowData[row][col]
			}
			colFg := th.Palette.Fg
			if selected {
				colFg = th.Palette.ContrastBg
			}
			return drawTextRun(cgtx, th, cell, font.Font{Typeface: th.Face}, th.TextSize, colFg)
		},
	)
}

func (v *View) layoutMenu(gtx layout.Context, th *material.Theme, state State, actions Actions, n *Node) layout.Dimensions {
	if n.MenuIdx < 0 || int(n.MenuIdx) >= len(v.menus) {
		return layout.Dimensions{}
	}
	m := v.menus[n.MenuIdx]
	items := v.menuItems[n.MenuIdx]
	if n.BindKey != "" {
		if raw, ok := v.lookup(state, "", nil, n.BindKey); ok {
			if b, isBool := raw.(bool); isBool {
				m.Open = b
			}
		}
	}
	if chosen, ok := m.Update(gtx, items); ok {
		if state != nil && n.BindKey != "" {
			state[n.BindKey] = false
		}
		handler := n.OnClick
		if handler == "" {
			handler = n.OnChange
		}
		if handler != "" && actions != nil {
			if fn, exists := actions[handler]; exists && fn != nil {
				fn(Event{Action: handler, Bind: n.BindKey, Value: chosen.ID})
			}
		}
	}
	if !m.Open {
		return layout.Dimensions{}
	}
	return m.Layout(gtx, items, func(rgtx layout.Context, item menu.Item, selected bool, hasSubmenu bool) layout.Dimensions {
		col := th.Palette.Fg
		if selected {
			col = th.Palette.ContrastBg
		}
		return drawTextRun(rgtx, th, item.Label, font.Font{Typeface: th.Face}, th.TextSize, col)
	})
}
