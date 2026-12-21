// SPDX-License-Identifier: Apache-2.0

package stk

import (
	"fmt"
	"image"
	"image/color"
	"math"

	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/io/event"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/io/pointer"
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

func quantizeSliderValue(val, minV, maxV, step float32) float32 {
	if step > 0 {
		steps := math.Round(float64((val - minV) / step))
		val = minV + float32(steps)*step
	}
	if math.IsNaN(float64(val)) || math.IsInf(float64(val), 0) || val < minV {
		return minV
	}
	if val > maxV {
		return maxV
	}
	return val
}

func formatSliderValue(val, step float32) string {
	if step >= 1 || (step == 0 && math.Abs(float64(val-float32(math.Round(float64(val))))) < 1e-4) {
		return fmt.Sprintf("%.0f", val)
	}
	if step >= 0.1 || step == 0 {
		return fmt.Sprintf("%.1f", val)
	}
	return fmt.Sprintf("%.2f", val)
}

func writeSliderState(state State, key string, val float32) {
	if state == nil || key == "" {
		return
	}
	switch state[key].(type) {
	case float64:
		state[key] = float64(val)
	case int:
		state[key] = int(math.Round(float64(val)))
	default:
		state[key] = val
	}
}

func (v *View) layoutSlider(gtx layout.Context, th *material.Theme, state State, actions Actions, n *Node, origin image.Point) layout.Dimensions {
	if n == nil || th == nil || n.FloatIdx < 0 || int(n.FloatIdx) >= len(v.floats) {
		return layout.Dimensions{}
	}
	idx := int(n.FloatIdx)
	fl := &v.floats[idx]
	minV, maxV := n.Min, n.Max
	if maxV <= minV {
		maxV = minV + 100
	}
	bindKey := n.BindKey
	if bindKey == "" {
		bindKey = n.ValueExpr
	}
	if bindKey != "" {
		if raw, ok := v.lookup(state, "", nil, bindKey); ok {
			switch x := raw.(type) {
			case float32:
				fl.Value = x
			case float64:
				fl.Value = float32(x)
			case int:
				fl.Value = float32(x)
			case int64:
				fl.Value = float32(x)
			}
		}
	} else if n.HasValueAttr && fl.Value == 0 && n.ValueDefault != 0 {
		fl.Value = n.ValueDefault
	}
	if fl.Value < minV {
		fl.Value = minV
	} else if fl.Value > maxV {
		fl.Value = maxV
	}

	w := gtx.Constraints.Max.X
	if w <= 0 {
		w = gtx.Dp(160)
	}
	trackAreaH := gtx.Dp(22)
	knobR := gtx.Dp(7)
	labelH := 0
	if n.Label != "" {
		labelH = max(gtx.Sp(th.TextSize)+gtx.Dp(4), gtx.Dp(16))
	}
	totalH := labelH + trackAreaH

	// Process interactive pointer drag, click-to-jump, and keyboard nudging.
	changed := false
	updateFromX := func(px float32) {
		usable := float32(max(1, w-2*knobR))
		t := (px - float32(knobR)) / usable
		if t < 0 {
			t = 0
		} else if t > 1 {
			t = 1
		}
		nv := quantizeSliderValue(minV+t*(maxV-minV), minV, maxV, n.Step)
		if nv != fl.Value {
			fl.Value = nv
			changed = true
		}
	}
	for {
		ev, ok := gtx.Event(
			pointer.Filter{
				Target: fl,
				Kinds:  pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel | pointer.Enter | pointer.Leave,
			},
			key.FocusFilter{Target: fl},
			key.Filter{Focus: fl, Name: key.NameLeftArrow},
			key.Filter{Focus: fl, Name: key.NameRightArrow},
			key.Filter{Focus: fl, Name: key.NameUpArrow},
			key.Filter{Focus: fl, Name: key.NameDownArrow},
		)
		if !ok {
			break
		}
		switch e := ev.(type) {
		case pointer.Event:
			switch e.Kind {
			case pointer.Enter:
				v.sliderHover[idx] = true
			case pointer.Leave:
				v.sliderHover[idx] = false
			case pointer.Press:
				if e.Buttons.Contain(pointer.ButtonPrimary) || e.Source == pointer.Touch {
					v.sliderDrag[idx] = true
					gtx.Execute(key.FocusCmd{Tag: fl})
					updateFromX(e.Position.X)
				}
			case pointer.Drag:
				if v.sliderDrag[idx] {
					updateFromX(e.Position.X)
				}
			case pointer.Release, pointer.Cancel:
				if v.sliderDrag[idx] && e.Kind == pointer.Release {
					updateFromX(e.Position.X)
				}
				v.sliderDrag[idx] = false
			}
		case key.FocusEvent:
			v.sliderFocus[idx] = e.Focus
		case key.Event:
			if e.State == key.Press {
				delta := n.Step
				if delta <= 0 {
					delta = (maxV - minV) * 0.02
				}
				switch e.Name {
				case key.NameLeftArrow, key.NameDownArrow:
					nv := quantizeSliderValue(fl.Value-delta, minV, maxV, n.Step)
					if nv != fl.Value {
						fl.Value = nv
						changed = true
					}
				case key.NameRightArrow, key.NameUpArrow:
					nv := quantizeSliderValue(fl.Value+delta, minV, maxV, n.Step)
					if nv != fl.Value {
						fl.Value = nv
						changed = true
					}
				}
			}
		}
	}
	if changed {
		writeSliderState(state, bindKey, fl.Value)
		v.dispatchChange(actions, n.OnChange, Event{Action: n.OnChange, Bind: bindKey, Value: fl.Value})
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

	// Optional label + right-aligned formatted value readout.
	if n.Label != "" {
		lblGtx := gtx
		lblGtx.Constraints.Min = image.Point{}
		lblGtx.Constraints.Max = image.Pt(w, labelH)
		lblCol := mixColor(th.Palette.Fg, th.Palette.Bg, 0.22)
		drawTextRunLines(lblGtx, th, n.Label, font.Font{Typeface: th.Face, Weight: font.Medium}, max(th.TextSize-1, 11), lblCol, 1)

		valStr := formatSliderValue(fl.Value, n.Step)
		m := op.Record(gtx.Ops)
		vd := drawTextRunLines(lblGtx, th, valStr, font.Font{Typeface: th.Face, Weight: font.SemiBold}, max(th.TextSize-1, 11), th.Palette.Fg, 1)
		vCall := m.Stop()
		off := op.Offset(image.Pt(max(0, w-vd.Size.X), 0)).Push(gtx.Ops)
		vCall.Add(gtx.Ops)
		off.Pop()
	}

	// Interactive track & thumb region.
	tOff := op.Offset(image.Pt(0, labelH)).Push(gtx.Ops)
	area := clip.Rect(image.Rect(0, 0, w, trackAreaH)).Push(gtx.Ops)
	event.Op(gtx.Ops, fl)
	pointer.CursorPointer.Add(gtx.Ops)

	trackH := max(gtx.Dp(4), 4)
	trackY := (trackAreaH - trackH) / 2
	trackBg := mixColor(th.Palette.Bg, th.Palette.Fg, 0.18)
	if v.inGlass && isDarkTheme(th) {
		trackBg = color.NRGBA{R: 255, G: 255, B: 255, A: 36}
	}
	paint.FillShape(gtx.Ops, trackBg, clip.UniformRRect(image.Rect(0, trackY, w, trackY+trackH), trackH/2).Op(gtx.Ops))

	kx := knobR + int(math.Round(float64(max(0, w-2*knobR))*float64(norm)))
	if kx > 0 {
		paint.FillShape(gtx.Ops, th.Palette.ContrastBg, clip.UniformRRect(image.Rect(0, trackY, kx, trackY+trackH), trackH/2).Op(gtx.Ops))
	}

	if v.sliderDrag[idx] || v.sliderHover[idx] || v.sliderFocus[idx] {
		haloR := knobR + gtx.Dp(3)
		haloCol := th.Palette.ContrastBg
		haloCol.A = 64
		if v.sliderDrag[idx] {
			haloCol.A = 96
		}
		paint.FillShape(gtx.Ops, haloCol, clip.Ellipse(image.Rect(kx-haloR, trackAreaH/2-haloR, kx+haloR, trackAreaH/2+haloR)).Op(gtx.Ops))
	}
	thumbRect := image.Rect(kx-knobR, trackAreaH/2-knobR, kx+knobR, trackAreaH/2+knobR)
	paint.FillShape(gtx.Ops, color.NRGBA{R: 250, G: 251, B: 253, A: 255}, clip.Ellipse(thumbRect).Op(gtx.Ops))
	paint.FillShape(gtx.Ops, color.NRGBA{R: 0, G: 0, B: 0, A: 72}, clip.Stroke{
		Path:  clip.Ellipse(thumbRect).Path(gtx.Ops),
		Width: 1.0,
	}.Op())

	area.Pop()
	tOff.Pop()
	dims := layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(w, totalH))}
	if v.snapRec != nil {
		innerW := dims.Size.X
		if n.Label != "" {
			valW, _ := v.snapRec.measureSingleLineText(gtx, th, font.Font{Typeface: th.Face, Weight: font.SemiBold}, max(th.TextSize-1, 11), formatSliderValue(fl.Value, n.Step))
			innerW = max(0, dims.Size.X-valW-gtx.Dp(4))
		}
		v.snapRecordSingleLineControl(gtx, th, "slider", snapshotNodeID(n), n.Label, origin, dims.Size, !n.Disabled, font.Font{Typeface: th.Face, Weight: font.Medium}, max(th.TextSize-1, 11), innerW)
	}
	return dims
}

func (v *View) layoutSwatch(gtx layout.Context, th *material.Theme, state State, actions Actions, n *Node, loopVar string, loopVal any, origin image.Point) layout.Dimensions {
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

	swW := gtx.Dp(24)
	swH := gtx.Dp(24)
	if n.Width > 0 {
		swW = gtx.Dp(unit.Dp(n.Width))
	}
	if n.Height > 0 {
		swH = gtx.Dp(unit.Dp(n.Height))
	}
	sz := gtx.Constraints.Constrain(image.Pt(swW, swH))
	rad := min(sz.X, sz.Y) / 2
	if n.HasRadius {
		rad = clampRadius(gtx.Dp(unit.Dp(n.Radius)), sz)
	}
	fillCol := th.Palette.ContrastBg
	if n.HasFg {
		fillCol = n.Fg
	} else if n.HasBg {
		fillCol = n.Bg
	}

	drawSw := func(sgtx layout.Context) layout.Dimensions {
		if !n.Disabled {
			pointer.CursorPointer.Add(sgtx.Ops)
		}
		outer := image.Rectangle{Max: sz}
		inner := outer.Inset(gtx.Dp(2))
		inRad := max(0, rad-gtx.Dp(2))
		paint.FillShape(sgtx.Ops, fillCol, clip.UniformRRect(inner, inRad).Op(sgtx.Ops))

		borderCol := color.NRGBA{R: 255, G: 255, B: 255, A: 64}
		if !isDarkTheme(th) {
			borderCol = color.NRGBA{R: 0, G: 0, B: 0, A: 56}
		}
		paint.FillShape(sgtx.Ops, borderCol, clip.Stroke{
			Path:  clip.UniformRRect(inner, inRad).Path(sgtx.Ops),
			Width: 1.0,
		}.Op())

		if active {
			ringCol := color.NRGBA{R: 255, G: 255, B: 255, A: 235}
			if !isDarkTheme(th) {
				ringCol = th.Palette.ContrastBg
			}
			paint.FillShape(sgtx.Ops, ringCol, clip.Stroke{
				Path:  clip.UniformRRect(outer.Inset(1), max(0, rad-1)).Path(sgtx.Ops),
				Width: 1.5,
			}.Op())
		} else if hoverT > 0.005 {
			ringCol := color.NRGBA{R: 255, G: 255, B: 255, A: uint8(math.Round(float64(140 * hoverT)))}
			if !isDarkTheme(th) {
				ringCol = color.NRGBA{R: 0, G: 0, B: 0, A: uint8(math.Round(float64(110 * hoverT)))}
			}
			paint.FillShape(sgtx.Ops, ringCol, clip.Stroke{
				Path:  clip.UniformRRect(outer.Inset(1), max(0, rad-1)).Path(sgtx.Ops),
				Width: 1.2,
			}.Op())
		}
		return layout.Dimensions{Size: sz}
	}

	if v.snapRec != nil {
		v.snapRec.recordLeaf("swatch", snapshotNodeID(n), "", image.Rectangle{Min: origin, Max: origin.Add(sz)}, !n.Disabled, 0, 0, false)
	}
	if click != nil && !n.Disabled {
		cgtx := gtx
		cgtx.Constraints = layout.Exact(sz)
		return click.Layout(cgtx, drawSw)
	}
	return drawSw(gtx)
}

func (v *View) layoutMarquee(gtx layout.Context, th *material.Theme, state State, n *Node, loopVar string, loopVal any) layout.Dimensions {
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
	x := int(math.Round(float64(v.lookupFloatPx(state, loopVar, loopVal, n.XExpr, n.PosX))))
	y := int(math.Round(float64(v.lookupFloatPx(state, loopVar, loopVal, n.YExpr, n.PosY))))
	w := int(math.Round(float64(v.lookupFloatPx(state, loopVar, loopVal, n.WExpr, n.Width))))
	h := int(math.Round(float64(v.lookupFloatPx(state, loopVar, loopVal, n.HExpr, n.Height))))
	if w <= 0 || h <= 0 {
		return layout.Dimensions{}
	}
	rect := image.Rect(x, y, x+w, y+h).Intersect(image.Rectangle{Max: gtx.Constraints.Max})
	if rect.Empty() {
		return layout.Dimensions{}
	}
	accent := th.Palette.ContrastBg
	if n.HasFg {
		accent = n.Fg
	}
	fill := accent
	fill.A = 42
	border := accent
	border.A = 220
	paint.FillShape(gtx.Ops, fill, clip.Rect(rect).Op())
	paint.FillShape(gtx.Ops, border, clip.Stroke{
		Path:  clip.UniformRRect(rect, 0).Path(gtx.Ops),
		Width: 1.0,
	}.Op())
	return layout.Dimensions{Size: gtx.Constraints.Max}
}

func (v *View) layoutToggle(gtx layout.Context, th *material.Theme, state State, actions Actions, n *Node, origin image.Point) layout.Dimensions {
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
	dims := layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(w, h))}
	if v.snapRec != nil {
		v.snapRec.recordLeaf("toggle", snapshotNodeID(n), "", image.Rectangle{Min: origin, Max: origin.Add(dims.Size)}, !n.Disabled, 0, 0, false)
	}
	return dims
}

func (v *View) layoutInput(gtx layout.Context, th *material.Theme, state State, actions Actions, n *Node, origin image.Point) layout.Dimensions {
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
	dims := layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(w, h))}
	if v.snapRec != nil {
		v.snapRec.recordLeaf("input", snapshotNodeID(n), ed.Text(), image.Rectangle{Min: origin, Max: origin.Add(dims.Size)}, !n.Disabled, 0, max(0, dims.Size.X-2*gtx.Dp(6)), false)
	}
	return dims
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

func (v *View) layoutToast(gtx layout.Context, th *material.Theme, state State, n *Node, loopVar string, loopVal any, origin image.Point) layout.Dimensions {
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
	if v.snapRec != nil {
		v.snapRecordSingleLineControl(gtx, th, "toast", snapshotNodeID(n), txt, origin, sz, false, font.Font{Typeface: th.Face, Weight: font.Medium}, th.TextSize, sz.X-2*padX)
	}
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

func (v *View) layoutMenu(gtx layout.Context, th *material.Theme, state State, actions Actions, n *Node, origin image.Point) layout.Dimensions {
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
	dims := m.Layout(gtx, items, func(rgtx layout.Context, item menu.Item, selected bool, hasSubmenu bool) layout.Dimensions {
		col := th.Palette.Fg
		if selected {
			col = th.Palette.ContrastBg
		}
		return drawTextRun(rgtx, th, item.Label, font.Font{Typeface: th.Face}, th.TextSize, col)
	})
	if v.snapRec != nil {
		snapItems := make([]struct {
			ID        string
			Label     string
			Disabled  bool
			Separator bool
		}, len(items))
		for i, it := range items {
			snapItems[i].ID = it.ID
			snapItems[i].Label = it.Label
			snapItems[i].Disabled = it.Disabled
			snapItems[i].Separator = it.Separator
		}
		v.snapRecordMenu(gtx, th, n, origin, dims.Size, m.Anchor, gtx.Dp(m.RowHeight), gtx.Dp(m.SeparatorHeight), snapItems)
	}
	return dims
}

func (v *View) lookupFloatPx(state State, loopVar string, loopVal any, expr string, fallback float32) float32 {
	if expr == "" {
		return fallback
	}
	if raw, ok := v.lookup(state, loopVar, loopVal, expr); ok && raw != nil {
		switch x := raw.(type) {
		case float32:
			return x
		case float64:
			return float32(x)
		case int:
			return float32(x)
		case int64:
			return float32(x)
		}
	}
	return fallback
}
