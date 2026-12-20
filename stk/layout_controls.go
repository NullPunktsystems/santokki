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
	"github.com/NullPunktsystems/santokki/widget"
	"github.com/NullPunktsystems/santokki/widget/commandpalette"
	"github.com/NullPunktsystems/santokki/widget/datagrid"
	"github.com/NullPunktsystems/santokki/widget/material"
	"github.com/NullPunktsystems/santokki/widget/menu"
)

func (v *View) layoutSlider(gtx layout.Context, th *material.Theme, state State, actions Actions, n *Node) layout.Dimensions {
	if n == nil || th == nil || n.FloatIdx < 0 || int(n.FloatIdx) >= len(v.floats) {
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
		v.dispatchChange(actions, n.OnChange, Event{Action: n.OnChange, Bind: n.BindKey, Value: fl.Value})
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
	if n == nil || th == nil || n.BoolIdx < 0 || int(n.BoolIdx) >= len(v.bools) {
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
		v.dispatchChange(actions, n.OnChange, Event{Action: n.OnChange, Bind: n.BindKey, Value: bl.Value})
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
	if n == nil || th == nil || n.EditorIdx < 0 || int(n.EditorIdx) >= len(v.editors) {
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
			v.dispatchChange(actions, n.OnChange, Event{Action: n.OnChange, Bind: n.BindKey, Value: txt})
		}
	}

	w := gtx.Constraints.Max.X
	if w <= 0 {
		w = gtx.Dp(180)
	}
	h := max(gtx.Dp(28), gtx.Sp(th.TextSize)+gtx.Dp(12))
	rect := image.Rect(0, 0, w, h)
	inBg := mixColor(th.Palette.Bg, th.Palette.Fg, 0.06)
	inBorder := mixColor(th.Palette.Bg, th.Palette.Fg, 0.22)
	if v.inGlass {
		if isDarkTheme(th) {
			inBg = color.NRGBA{R: 255, G: 255, B: 255, A: 14}
			inBorder = color.NRGBA{R: 255, G: 255, B: 255, A: 28}
		} else {
			inBg = color.NRGBA{R: 0, G: 0, B: 0, A: 10}
			inBorder = color.NRGBA{R: 0, G: 0, B: 0, A: 24}
		}
	}
	paint.FillShape(gtx.Ops, inBg, clip.UniformRRect(rect, gtx.Dp(6)).Op(gtx.Ops))
	paint.FillShape(gtx.Ops, inBorder, clip.Stroke{
		Path:  clip.UniformRRect(rect, gtx.Dp(6)).Path(gtx.Ops),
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

func (v *View) layoutScroll(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots, n *Node, loopVar string, loopVal any, origin image.Point) layout.Dimensions {
	// Clip to available viewport and lay out vertical stack inside.
	st := clip.Rect(image.Rectangle{Max: gtx.Constraints.Max}).Push(gtx.Ops)
	dims := v.layoutVStack(gtx, th, state, actions, slots, n, loopVar, loopVal, origin)
	st.Pop()
	return dims
}

func (v *View) layoutSplitter(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots, n *Node, loopVar string, loopVal any, origin image.Point) layout.Dimensions {
	if n == nil || th == nil {
		return layout.Dimensions{}
	}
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
		v.layoutNode(g1, th, state, actions, slots, first, loopVar, loopVal, origin)
		if second >= 0 {
			g2 := gtx
			g2.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, h2))
			offPt := image.Pt(0, h1+bar)
			off := op.Offset(offPt).Push(gtx.Ops)
			v.layoutNode(g2, th, state, actions, slots, second, loopVar, loopVal, origin.Add(offPt))
			off.Pop()
		}
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	w1 := int(float32(max(0, gtx.Constraints.Max.X-bar)) * ratio)
	w2 := max(0, gtx.Constraints.Max.X-bar-w1)
	g1 := gtx
	g1.Constraints = layout.Exact(image.Pt(w1, gtx.Constraints.Max.Y))
	v.layoutNode(g1, th, state, actions, slots, first, loopVar, loopVal, origin)
	if second >= 0 {
		g2 := gtx
		g2.Constraints = layout.Exact(image.Pt(w2, gtx.Constraints.Max.Y))
		offPt := image.Pt(w1+bar, 0)
		off := op.Offset(offPt).Push(gtx.Ops)
		v.layoutNode(g2, th, state, actions, slots, second, loopVar, loopVal, origin.Add(offPt))
		off.Pop()
	}
	return layout.Dimensions{Size: gtx.Constraints.Max}
}

func (v *View) layoutToast(gtx layout.Context, th *material.Theme, state State, n *Node, loopVar string, loopVal any) layout.Dimensions {
	if n == nil || th == nil {
		return layout.Dimensions{}
	}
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
	if n == nil || th == nil || n.PaletteIdx < 0 || int(n.PaletteIdx) >= len(v.palettes) {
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
		v.dispatchChange(actions, handler, Event{Action: handler, Bind: n.BindKey, Value: chosen.ID})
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
	if n == nil || th == nil || n.GridIdx < 0 || int(n.GridIdx) >= len(v.grids) {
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
	if n == nil || th == nil || n.MenuIdx < 0 || int(n.MenuIdx) >= len(v.menus) {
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
		v.dispatchAction(actions, handler, Event{Action: handler, Bind: n.BindKey, Value: chosen.ID})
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
