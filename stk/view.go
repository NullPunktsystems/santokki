// SPDX-License-Identifier: Apache-2.0

package stk

import (
	"image"
	"image/color"
	"sort"
	"time"

	"github.com/NullPunktsystems/santokki/anim"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/liquidglass"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"
	"github.com/NullPunktsystems/santokki/widget/commandpalette"
	"github.com/NullPunktsystems/santokki/widget/datagrid"
	"github.com/NullPunktsystems/santokki/widget/menu"
	"github.com/NullPunktsystems/santokki/widget/splitter"
)

// View is a pre-compiled .stk component with a flat Node arena and
// pre-allocated interactive widget state pool for 0 allocs/frame steady-state Layout.
type View struct {
	defaults State
	styles   map[string]StyleRule
	nodes    []Node

	// Pre-allocated widget state pools (allocated once during Parse).
	clicks      []widget.Clickable
	hoverT      []float32
	hoverTime   []time.Time
	bools       []widget.Bool
	floats      []widget.Float
	sliderDrag  []bool
	sliderHover []bool
	sliderFocus []bool
	editors     []widget.Editor
	lists       []widget.List
	splits      []*splitter.Split
	glasses     []paint.LiquidGlassOp
	segX        []anim.Spring
	segW        []anim.Spring
	segInit     []bool
	accOpen     []bool
	palettes    []*commandpalette.Palette
	paletteCmds [][]commandpalette.Command
	grids       []*datagrid.Grid
	menus       []*menu.Menu
	menuItems   [][]menu.Item
	viewports   []viewportState

	// Shared backdrop handles propagated to all <glass> and <modal> nodes.
	backdrop    *image.RGBA
	extBackdrop *paint.ExternalImageHandle
	vpRuntime   *viewportRuntime

	// Reusable per-frame scratch buffers (0 allocs steady-state).
	scratch        []byte
	childMacros    []op.CallOp
	childDims      []layout.Dimensions
	measureOps     op.Ops
	segMeasureOps  op.Ops
	inGlass        bool
	inGlassCapsule bool
	capsuleRad     int
	capsuleInnerH  int

	// Optional read-only layout snapshot recorder (nil in production -> 0 allocs).
	snapRec *snapshotRecorder
}

// SetBackdrop sets a software RGBA backdrop image used by all <glass> and
// <modal> nodes inside v (used for CPU/reference rendering and fallback).
func (v *View) SetBackdrop(img *image.RGBA) {
	if v == nil {
		return
	}
	v.backdrop = img
}

// SetExternalBackdrop sets a zero-copy external GPU texture handle (e.g.
// DMABUF) used by all <glass> and <modal> nodes inside v for native GPU
// Liquid Glass compositing with auto-tracked screen-space PanelOrigin.
func (v *View) SetExternalBackdrop(handle *paint.ExternalImageHandle) {
	if v == nil {
		return
	}
	v.extBackdrop = handle
}

// Defaults returns a copy of the default values parsed from the `--- data` section.
func (v *View) Defaults() State {
	out := make(State, len(v.defaults))
	for k, val := range v.defaults {
		out[k] = val
	}
	return out
}

// ViewSchema describes the typed data keys, actions, bindings, and slots
// referenced by a compiled .stk View. Used by cmd/stk-gen for code generation.
type ViewSchema struct {
	Defaults State
	Actions  []string
	Bindings []string
	Slots    []string
}

// Schema inspects the compiled node arena and returns sorted unique action
// names, bind/row keys, slot names, and default data values.
func (v *View) Schema() ViewSchema {
	if v == nil {
		return ViewSchema{}
	}
	actSet := make(map[string]struct{})
	bindSet := make(map[string]struct{})
	slotSet := make(map[string]struct{})
	for i := range v.nodes {
		n := &v.nodes[i]
		if n.OnClick != "" {
			actSet[n.OnClick] = struct{}{}
		}
		if n.OnChange != "" {
			actSet[n.OnChange] = struct{}{}
		}
		if n.OnClose != "" {
			actSet[n.OnClose] = struct{}{}
		}
		if n.XExpr != "" {
			bindSet[n.XExpr] = struct{}{}
		}
		if n.YExpr != "" {
			bindSet[n.YExpr] = struct{}{}
		}
		if n.BindKey != "" {
			bindSet[n.BindKey] = struct{}{}
		}
		if n.RowsKey != "" {
			bindSet[n.RowsKey] = struct{}{}
		}
		if n.ForListKey != "" {
			bindSet[n.ForListKey] = struct{}{}
		}
		if n.IfExpr != "" {
			bindSet[n.IfExpr] = struct{}{}
		}
		if n.ActiveExpr != "" && n.ActiveExpr != "true" && n.ActiveExpr != "false" {
			bindSet[n.ActiveExpr] = struct{}{}
		}
		if n.OpenExpr != "" {
			bindSet[n.OpenExpr] = struct{}{}
		}
		if n.Kind == TagSlot && n.SlotName != "" {
			slotSet[n.SlotName] = struct{}{}
		}
		for _, sp := range n.Spans {
			for _, pt := range sp.Parts {
				if pt.IsVar && pt.Text != "" {
					bindSet[pt.Text] = struct{}{}
				}
			}
		}
	}
	toSorted := func(m map[string]struct{}) []string {
		out := make([]string, 0, len(m))
		for k := range m {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}
	return ViewSchema{
		Defaults: v.Defaults(),
		Actions:  toSorted(actSet),
		Bindings: toSorted(bindSet),
		Slots:    toSorted(slotSet),
	}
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
		case TagButton, TagIconBtn, TagSwatch:
			n.ClickIdx = int32(len(v.clicks))
			v.clicks = append(v.clicks, widget.Clickable{})
		case TagTabs, TagSegmented:
			if len(n.Items) > 0 {
				n.TabStart = int32(len(v.clicks))
				for range n.Items {
					v.clicks = append(v.clicks, widget.Clickable{})
				}
				n.SpringIdx = int32(len(v.segX))
				v.segX = append(v.segX, anim.NewSpring(anim.SpringSnappy, 0))
				v.segW = append(v.segW, anim.NewSpring(anim.SpringSnappy, 0))
				v.segInit = append(v.segInit, false)
			}
		case TagAccordion:
			n.ClickIdx = int32(len(v.clicks))
			v.clicks = append(v.clicks, widget.Clickable{})
			n.AccOpenIdx = int32(len(v.accOpen))
			v.accOpen = append(v.accOpen, n.OpenDefault)
		case TagModal, TagPopover:
			n.ClickIdx = int32(len(v.clicks))
			v.clicks = append(v.clicks, widget.Clickable{})
			n.GlassIdx = int32(len(v.glasses))
			rad := n.Radius
			if !n.HasRadius {
				rad = 16
				if n.Kind == TagPopover {
					rad = 12
				}
			}
			p := liquidglass.ParamsForStyle(liquidglass.StyleFrosted, true, 0.25, rad)
			v.glasses = append(v.glasses, paint.NewLiquidGlassOp(image.Point{}, image.Pt(1, 1), p))
		case TagToggle:
			n.BoolIdx = int32(len(v.bools))
			v.bools = append(v.bools, widget.Bool{})
		case TagSlider:
			n.FloatIdx = int32(len(v.floats))
			v.floats = append(v.floats, widget.Float{Value: n.ValueDefault})
			v.sliderDrag = append(v.sliderDrag, false)
			v.sliderHover = append(v.sliderHover, false)
			v.sliderFocus = append(v.sliderFocus, false)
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
		case TagCommandPalette:
			n.PaletteIdx = int32(len(v.palettes))
			pal := commandpalette.New()
			if n.HasGlass {
				pal.GlassStyle = n.GlassStyle
			}
			v.palettes = append(v.palettes, pal)
			cmds := make([]commandpalette.Command, len(n.Items))
			for j, label := range n.Items {
				cmds[j] = commandpalette.Command{ID: label, Title: label}
			}
			v.paletteCmds = append(v.paletteCmds, cmds)
		case TagDataGrid:
			n.GridIdx = int32(len(v.grids))
			cols := make([]datagrid.Column, len(n.Columns))
			for j, col := range n.Columns {
				cols[j] = datagrid.Column{ID: col, Title: col, Width: unit.Dp(120), Sortable: true}
			}
			v.grids = append(v.grids, datagrid.New(cols, 0))
		case TagMenu:
			n.MenuIdx = int32(len(v.menus))
			m := menu.New()
			if n.HasGlass {
				m.GlassStyle = n.GlassStyle
			}
			v.menus = append(v.menus, m)
			items := make([]menu.Item, len(n.Items))
			for j, label := range n.Items {
				if label == "---" || label == "-" {
					items[j] = menu.Item{Separator: true}
				} else {
					items[j] = menu.Item{ID: label, Label: label}
				}
			}
			v.menuItems = append(v.menuItems, items)
		case TagViewport:
			n.ViewportIdx = int32(len(v.viewports))
			v.viewports = append(v.viewports, viewportState{})
		}
	}
	for i := range v.viewports {
		v.viewports[i].initFilters()
	}
	v.hoverT = make([]float32, len(v.clicks))
	v.hoverTime = make([]time.Time, len(v.clicks))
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
