// SPDX-License-Identifier: Apache-2.0

package stk

import (
	"image"
	"image/color"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/liquidglass"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/widget"
	"github.com/NullPunktsystems/santokki/widget/splitter"
)

// View is a pre-compiled .stk component with a flat Node arena and
// pre-allocated interactive widget state pool for 0 allocs/frame steady-state Layout.
type View struct {
	defaults State
	styles   map[string]StyleRule
	nodes    []Node

	// Pre-allocated widget state pools (allocated once during Parse).
	clicks  []widget.Clickable
	bools   []widget.Bool
	floats  []widget.Float
	editors []widget.Editor
	lists   []widget.List
	splits  []*splitter.Split
	glasses []paint.LiquidGlassOp

	// Reusable per-frame scratch buffers (0 allocs steady-state).
	scratch     []byte
	childMacros []op.CallOp
	childDims   []layout.Dimensions
}

// Defaults returns a copy of the default values parsed from the `--- data` section.
func (v *View) Defaults() State {
	out := make(State, len(v.defaults))
	for k, val := range v.defaults {
		out[k] = val
	}
	return out
}

// NodeCount returns the total number of compiled UI nodes in the flat arena.
func (v *View) NodeCount() int {
	if v == nil {
		return 0
	}
	return len(v.nodes)
}

func (v *View) allocateWidgetPool() {
	for i := range v.nodes {
		n := &v.nodes[i]
		switch n.Kind {
		case TagButton:
			n.ClickIdx = int32(len(v.clicks))
			v.clicks = append(v.clicks, widget.Clickable{})
		case TagTabs:
			if len(n.Items) > 0 {
				n.TabStart = int32(len(v.clicks))
				for range n.Items {
					v.clicks = append(v.clicks, widget.Clickable{})
				}
			}
		case TagToggle:
			n.BoolIdx = int32(len(v.bools))
			v.bools = append(v.bools, widget.Bool{})
		case TagSlider:
			n.FloatIdx = int32(len(v.floats))
			v.floats = append(v.floats, widget.Float{})
		case TagInput:
			n.EditorIdx = int32(len(v.editors))
			v.editors = append(v.editors, widget.Editor{SingleLine: true, Submit: true})
		case TagScroll:
			n.ListIdx = int32(len(v.lists))
			axis := layout.Vertical
			if !n.Vertical && n.Align == "horizontal" {
				axis = layout.Horizontal
			}
			v.lists = append(v.lists, widget.List{List: layout.List{Axis: axis}})
		case TagSplitter:
			n.SplitIdx = int32(len(v.splits))
			axis := layout.Horizontal
			if n.Vertical {
				axis = layout.Vertical
			}
			ratio := n.Ratio
			if ratio <= 0 || ratio >= 1 {
				ratio = 0.5
			}
			v.splits = append(v.splits, splitter.New(axis, ratio))
		case TagGlass:
			n.GlassIdx = int32(len(v.glasses))
			style := liquidglass.StyleFrosted
			if n.HasGlass {
				style = n.GlassStyle
			}
			rad := n.Radius
			if !n.HasRadius {
				rad = 8
			}
			p := liquidglass.ParamsForStyle(style, true, 0.25, rad)
			v.glasses = append(v.glasses, paint.NewLiquidGlassOp(image.Point{}, image.Pt(1, 1), p))
		}
	}
	v.childMacros = make([]op.CallOp, 0, 16)
	v.childDims = make([]layout.Dimensions, 0, 16)
}

// lookup resolves key from runtime state first, then falls back to `--- data` defaults.
func (v *View) lookup(state State, loopVar string, loopVal any, key string) (any, bool) {
	if loopVar != "" && key == loopVar {
		return loopVal, true
	}
	if state != nil {
		if val, ok := state[key]; ok {
			return val, true
		}
	}
	if v.defaults != nil {
		if val, ok := v.defaults[key]; ok {
			return val, true
		}
	}
	return nil, false
}

func (v *View) evalCond(state State, loopVar string, loopVal any, expr string, negated bool) bool {
	if expr == "" {
		return true
	}
	val, ok := v.lookup(state, loopVar, loopVal, expr)
	truthy := false
	if ok && val != nil {
		switch x := val.(type) {
		case bool:
			truthy = x
		case int:
			truthy = x != 0
		case int64:
			truthy = x != 0
		case float32:
			truthy = x != 0
		case float64:
			truthy = x != 0
		case string:
			truthy = x != "" && x != "false" && x != "0"
		case []string:
			truthy = len(x) > 0
		case []any:
			truthy = len(x) > 0
		default:
			truthy = true
		}
	}
	if negated {
		return !truthy
	}
	return truthy
}

// formatSpans evaluates spans into v.scratch and returns a zero-copy temporary string.
func (v *View) formatSpans(spans []TextSpan, state State, loopVar string, loopVal any) string {
	v.scratch = v.scratch[:0]
	for i := range spans {
		parts := spans[i].Parts
		for j := range parts {
			p := parts[j]
			if !p.IsVar {
				v.scratch = append(v.scratch, p.Text...)
				continue
			}
			if val, ok := v.lookup(state, loopVar, loopVal, p.Text); ok {
				v.scratch = appendAny(v.scratch, val)
			}
		}
	}
	return bytesToStringZeroCopy(v.scratch)
}

func (v *View) formatSpan(span TextSpan, state State, loopVar string, loopVal any) string {
	v.scratch = v.scratch[:0]
	for j := range span.Parts {
		p := span.Parts[j]
		if !p.IsVar {
			v.scratch = append(v.scratch, p.Text...)
			continue
		}
		if val, ok := v.lookup(state, loopVar, loopVal, p.Text); ok {
			v.scratch = appendAny(v.scratch, val)
		}
	}
	return bytesToStringZeroCopy(v.scratch)
}

func mixColor(a, b color.NRGBA, t float32) color.NRGBA {
	return color.NRGBA{
		R: uint8(float32(a.R)*(1-t) + float32(b.R)*t),
		G: uint8(float32(a.G)*(1-t) + float32(b.G)*t),
		B: uint8(float32(a.B)*(1-t) + float32(b.B)*t),
		A: uint8(float32(a.A)*(1-t) + float32(b.A)*t),
	}
}
