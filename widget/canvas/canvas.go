// SPDX-License-Identifier: Apache-2.0

// Package canvas implements a zero-allocation infinite 2D CAD and node-graph
// canvas with smooth cursor-anchored pan/zoom camera transforms, adaptive
// multi-scale engineering grids with snapping, cubic Bezier wire routing,
// draggable Liquid Glass nodes, rubberband box multi-select, and a Liquid
// Glass minimap overlay.
package canvas

import (
	"image"
	"image/color"
	"math"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/liquidglass"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
)

const (
	defaultMinZoom     = float32(0.1)
	defaultMaxZoom     = float32(8.0)
	defaultGridSpacing = float32(32.0)
	bezierSamples      = 12
	invBezierSamples   = float32(1.0) / float32(bezierSamples)
)

// Camera manages world<->screen coordinate transforms with NaN-safe clamping.
type Camera struct {
	Pan     f32.Point // Screen-space offset of world origin (0, 0).
	Zoom    float32
	MinZoom float32
	MaxZoom float32
}

// NewCamera returns a Camera centered at origin with Zoom=1.0.
func NewCamera() Camera {
	return Camera{
		Zoom:    1.0,
		MinZoom: defaultMinZoom,
		MaxZoom: defaultMaxZoom,
	}
}

func finite32(v, fallback float32) float32 {
	if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
		return fallback
	}
	return v
}

func (c *Camera) effectiveZoom() float32 {
	if c == nil {
		return 1.0
	}
	lo := finite32(c.MinZoom, defaultMinZoom)
	hi := finite32(c.MaxZoom, defaultMaxZoom)
	if lo <= 0 {
		lo = defaultMinZoom
	}
	if hi < lo {
		hi = lo
	}
	z := finite32(c.Zoom, 1.0)
	if z < lo {
		z = lo
	} else if z > hi {
		z = hi
	}
	c.Zoom = z
	return z
}

// WorldToScreen transforms a world-space point into screen-space pixels.
func (c *Camera) WorldToScreen(w f32.Point) f32.Point {
	z := c.effectiveZoom()
	px := finite32(c.Pan.X, 0)
	py := finite32(c.Pan.Y, 0)
	return f32.Pt(finite32(w.X, 0)*z+px, finite32(w.Y, 0)*z+py)
}

// ScreenToWorld transforms a screen-space pixel into world-space coordinates.
func (c *Camera) ScreenToWorld(s f32.Point) f32.Point {
	z := c.effectiveZoom()
	px := finite32(c.Pan.X, 0)
	py := finite32(c.Pan.Y, 0)
	if z <= 0 {
		return f32.Point{}
	}
	invZ := 1.0 / z
	return f32.Pt((finite32(s.X, 0)-px)*invZ, (finite32(s.Y, 0)-py)*invZ)
}

// PanBy translates the camera by screenDelta pixels.
func (c *Camera) PanBy(screenDelta f32.Point) {
	if c == nil {
		return
	}
	c.Pan.X = finite32(c.Pan.X, 0) + finite32(screenDelta.X, 0)
	c.Pan.Y = finite32(c.Pan.Y, 0) + finite32(screenDelta.Y, 0)
}

// ZoomAt scales Zoom by factor while keeping the world point under screenPt fixed.
func (c *Camera) ZoomAt(screenPt f32.Point, factor float32) {
	if c == nil {
		return
	}
	f := finite32(factor, 1.0)
	if f <= 0 {
		return
	}
	worldBefore := c.ScreenToWorld(screenPt)
	c.Zoom = c.effectiveZoom() * f
	z := c.effectiveZoom()
	c.Pan.X = finite32(screenPt.X, 0) - worldBefore.X*z
	c.Pan.Y = finite32(screenPt.Y, 0) - worldBefore.Y*z
}

// Port describes an input or output anchor on a graph Node.
type Port struct {
	ID       string
	Offset   f32.Point
	IsOutput bool
}

// Node represents a draggable Liquid Glass card on the infinite canvas.
type Node struct {
	ID            string
	Title         string
	Pos           f32.Point
	Size          f32.Point
	Inputs        []Port
	Outputs       []Port
	Selected      bool
	GlassStyle    liquidglass.StylePreset
	GlassBackdrop bool

	glassOp paint.LiquidGlassOp
}

// Wire connects an output port on FromNode to an input port on ToNode.
type Wire struct {
	FromNode int
	FromPort int
	ToNode   int
	ToPort   int
	Color    color.NRGBA
	Width    float32
}

// Canvas holds the infinite 2D node-graph state, camera, grid config,
// rubberband selection box, and minimap overlay. Steady-state Layout performs
// 0 heap allocations per frame.
type Canvas struct {
	Camera      Camera
	Nodes       []Node
	Wires       []Wire
	GridSpacing float32
	SnapToGrid  bool
	DotGrid     bool
	Dark        bool
	ShowMinimap bool
	MinimapSize image.Point
	CornerDp    unit.Dp

	// Rubberband box selection state (screen coordinates).
	Selecting    bool
	SelectOrigin f32.Point
	SelectCur    f32.Point

	minimapGlassOp paint.LiquidGlassOp
}

// New returns a Canvas initialized with industrial CAD defaults.
func New() *Canvas {
	return &Canvas{
		Camera:      NewCamera(),
		GridSpacing: defaultGridSpacing,
		DotGrid:     true,
		Dark:        true,
		ShowMinimap: true,
		MinimapSize: image.Pt(180, 120),
		CornerDp:    unit.Dp(8),
	}
}

// Snap snaps w to the nearest GridSpacing intersection when SnapToGrid is true.
func (cv *Canvas) Snap(w f32.Point) f32.Point {
	if cv == nil || !cv.SnapToGrid {
		return w
	}
	sp := finite32(cv.GridSpacing, defaultGridSpacing)
	if sp <= 0 {
		return w
	}
	inv := 1.0 / sp
	return f32.Pt(
		float32(math.Round(float64(w.X*inv)))*sp,
		float32(math.Round(float64(w.Y*inv)))*sp,
	)
}

// DragSelected moves all selected nodes by screenDelta pixels (converted to
// world space and optionally snapped to grid).
func (cv *Canvas) DragSelected(screenDelta f32.Point) {
	if cv == nil {
		return
	}
	z := cv.Camera.effectiveZoom()
	if z <= 0 {
		return
	}
	invZ := 1.0 / z
	dx := finite32(screenDelta.X, 0) * invZ
	dy := finite32(screenDelta.Y, 0) * invZ
	for i := range cv.Nodes {
		if cv.Nodes[i].Selected {
			next := f32.Pt(cv.Nodes[i].Pos.X+dx, cv.Nodes[i].Pos.Y+dy)
			cv.Nodes[i].Pos = cv.Snap(next)
		}
	}
}

// BeginSelect starts a rubberband box selection at screenPt.
func (cv *Canvas) BeginSelect(screenPt f32.Point) {
	if cv == nil {
		return
	}
	cv.Selecting = true
	cv.SelectOrigin = screenPt
	cv.SelectCur = screenPt
}

// UpdateSelect updates the rubberband box corner and selects intersecting nodes.
func (cv *Canvas) UpdateSelect(screenPt f32.Point) int {
	if cv == nil || !cv.Selecting {
		return 0
	}
	cv.SelectCur = screenPt
	w0 := cv.Camera.ScreenToWorld(cv.SelectOrigin)
	w1 := cv.Camera.ScreenToWorld(cv.SelectCur)
	minX, maxX := min(w0.X, w1.X), max(w0.X, w1.X)
	minY, maxY := min(w0.Y, w1.Y), max(w0.Y, w1.Y)
	count := 0
	for i := range cv.Nodes {
		nd := &cv.Nodes[i]
		hit := nd.Pos.X+nd.Size.X >= minX && nd.Pos.X <= maxX &&
			nd.Pos.Y+nd.Size.Y >= minY && nd.Pos.Y <= maxY
		nd.Selected = hit
		if hit {
			count++
		}
	}
	return count
}

// EndSelect finishes the rubberband box selection.
func (cv *Canvas) EndSelect() {
	if cv != nil {
		cv.Selecting = false
	}
}

// EvalCubicBezier evaluates a cubic Bezier curve at t in [0, 1].
func EvalCubicBezier(p0, p1, p2, p3 f32.Point, t float32) f32.Point {
	u := 1.0 - t
	tt := t * t
	uu := u * u
	uuu := uu * u
	ttt := tt * t
	return f32.Pt(
		uuu*p0.X+3*uu*t*p1.X+3*u*tt*p2.X+ttt*p3.X,
		uuu*p0.Y+3*uu*t*p1.Y+3*u*tt*p2.Y+ttt*p3.Y,
	)
}

func (cv *Canvas) portWorldPos(nodeIdx, portIdx int, output bool) (f32.Point, bool) {
	if nodeIdx < 0 || nodeIdx >= len(cv.Nodes) {
		return f32.Point{}, false
	}
	nd := cv.Nodes[nodeIdx]
	ports := nd.Inputs
	if output {
		ports = nd.Outputs
	}
	if portIdx >= 0 && portIdx < len(ports) {
		for i, pt := range ports {
			if i == portIdx {
				return f32.Pt(nd.Pos.X+pt.Offset.X, nd.Pos.Y+pt.Offset.Y), true
			}
		}
	}
	if output {
		return f32.Pt(nd.Pos.X+nd.Size.X, nd.Pos.Y+nd.Size.Y*0.5), true
	}
	return f32.Pt(nd.Pos.X, nd.Pos.Y+nd.Size.Y*0.5), true
}

// Layout draws the adaptive grid, frustum-culled Bezier wires, Liquid Glass
// nodes, rubberband selection box, and minimap at 0 allocs/frame steady-state.
func (cv *Canvas) Layout(
	gtx layout.Context,
	renderNode func(gtx layout.Context, idx int, node *Node) layout.Dimensions,
) layout.Dimensions {
	if cv == nil {
		return layout.Dimensions{}
	}
	full := gtx.Constraints.Max
	if full.X <= 0 || full.Y <= 0 {
		return layout.Dimensions{Size: full}
	}

	bg := color.NRGBA{R: 15, G: 17, B: 21, A: 255}
	if !cv.Dark {
		bg = color.NRGBA{R: 245, G: 245, B: 242, A: 255}
	}
	st := clip.Rect(image.Rectangle{Max: full}).Push(gtx.Ops)
	paint.FillShape(gtx.Ops, bg, clip.Rect(image.Rectangle{Max: full}).Op())

	cv.drawGrid(gtx, full)
	cv.drawWires(gtx, full)
	cv.drawNodes(gtx, full, renderNode)
	if cv.Selecting {
		cv.drawRubberband(gtx)
	}
	if cv.ShowMinimap {
		cv.drawMinimap(gtx, full)
	}

	st.Pop()
	return layout.Dimensions{Size: full}
}

func (cv *Canvas) drawGrid(gtx layout.Context, full image.Point) {
	baseSp := finite32(cv.GridSpacing, defaultGridSpacing)
	if baseSp <= 0 {
		baseSp = defaultGridSpacing
	}
	z := cv.Camera.effectiveZoom()
	step := baseSp * z
	for step < 16 {
		step *= 2
	}
	for step > 128 {
		step *= 0.5
	}
	if step < 4 {
		return
	}

	gridCol := color.NRGBA{R: 255, G: 255, B: 255, A: 22}
	if !cv.Dark {
		gridCol = color.NRGBA{R: 15, G: 23, B: 42, A: 24}
	}

	ox := float32(math.Mod(float64(finite32(cv.Camera.Pan.X, 0)), float64(step)))
	if ox < 0 {
		ox += step
	}
	oy := float32(math.Mod(float64(finite32(cv.Camera.Pan.Y, 0)), float64(step)))
	if oy < 0 {
		oy += step
	}

	if cv.DotGrid {
		for y := oy; y < float32(full.Y); y += step {
			iy := int(y)
			for x := ox; x < float32(full.X); x += step {
				ix := int(x)
				paint.FillShape(gtx.Ops, gridCol, clip.Rect(image.Rect(ix, iy, ix+2, iy+2)).Op())
			}
		}
		return
	}
	for x := ox; x < float32(full.X); x += step {
		ix := int(x)
		paint.FillShape(gtx.Ops, gridCol, clip.Rect(image.Rect(ix, 0, ix+1, full.Y)).Op())
	}
	for y := oy; y < float32(full.Y); y += step {
		iy := int(y)
		paint.FillShape(gtx.Ops, gridCol, clip.Rect(image.Rect(0, iy, full.X, iy+1)).Op())
	}
}

func (cv *Canvas) drawWires(gtx layout.Context, full image.Point) {
	fw, fh := float32(full.X), float32(full.Y)
	for _, w := range cv.Wires {
		p0w, ok0 := cv.portWorldPos(w.FromNode, w.FromPort, true)
		p3w, ok3 := cv.portWorldPos(w.ToNode, w.ToPort, false)
		if !ok0 || !ok3 {
			continue
		}
		p0 := cv.Camera.WorldToScreen(p0w)
		p3 := cv.Camera.WorldToScreen(p3w)
		// Frustum cull off-screen wires in O(1).
		if max(p0.X, p3.X) < -64 || min(p0.X, p3.X) > fw+64 || max(p0.Y, p3.Y) < -64 || min(p0.Y, p3.Y) > fh+64 {
			continue
		}
		dx := float32(math.Abs(float64(p3.X-p0.X))) * 0.45
		if dx < 24 {
			dx = 24
		}
		p1 := f32.Pt(p0.X+dx, p0.Y)
		p2 := f32.Pt(p3.X-dx, p3.Y)

		col := w.Color
		if col.A == 0 {
			col = color.NRGBA{R: 232, G: 111, B: 58, A: 210}
		}
		thick := max(1, int(w.Width+0.5))
		prev := p0
		for s := 1; s <= bezierSamples; s++ {
			cur := EvalCubicBezier(p0, p1, p2, p3, float32(s)*invBezierSamples)
			x0, x1 := int(min(prev.X, cur.X)), int(max(prev.X, cur.X))
			y0, y1 := int(min(prev.Y, cur.Y)), int(max(prev.Y, cur.Y))
			if x1-x0 < thick {
				x1 = x0 + thick
			}
			if y1-y0 < thick {
				y1 = y0 + thick
			}
			paint.FillShape(gtx.Ops, col, clip.Rect(image.Rect(x0, y0, x1, y1)).Op())
			prev = cur
		}
	}
}

func (cv *Canvas) drawNodes(
	gtx layout.Context,
	full image.Point,
	renderNode func(layout.Context, int, *Node) layout.Dimensions,
) {
	z := cv.Camera.effectiveZoom()
	radPx := max(2, int(float32(gtx.Dp(cv.CornerDp))*z))
	bg := color.NRGBA{R: 28, G: 31, B: 38, A: 235}
	rim := color.NRGBA{R: 255, G: 255, B: 255, A: 36}
	selRim := color.NRGBA{R: 232, G: 111, B: 58, A: 245}
	if !cv.Dark {
		bg = color.NRGBA{R: 250, G: 250, B: 248, A: 242}
		rim = color.NRGBA{R: 15, G: 23, B: 42, A: 36}
		selRim = color.NRGBA{R: 184, G: 67, B: 22, A: 245}
	}

	for i := range cv.Nodes {
		nd := &cv.Nodes[i]
		tl := cv.Camera.WorldToScreen(nd.Pos)
		w := int(nd.Size.X * z)
		h := int(nd.Size.Y * z)
		if w <= 0 || h <= 0 {
			continue
		}
		x0, y0 := int(tl.X), int(tl.Y)
		if x0+w < 0 || y0+h < 0 || x0 > full.X || y0 > full.Y {
			continue
		}
		rect := image.Rectangle{Max: image.Pt(w, h)}
		off := op.Offset(image.Pt(x0, y0)).Push(gtx.Ops)
		if nd.GlassBackdrop {
			nd.glassOp.Size = rect.Max
			nd.glassOp.Params = liquidglass.ParamsForStyle(nd.GlassStyle, cv.Dark, 0.25, float32(radPx))
			gst := clip.UniformRRect(rect, radPx).Push(gtx.Ops)
			nd.glassOp.Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
			gst.Pop()
		} else {
			paint.FillShape(gtx.Ops, bg, clip.Rect(rect).Op())
		}
		borderCol := rim
		if nd.Selected {
			borderCol = selRim
		}
		// Zero-alloc 1px border frame (4 edge rects, avoids Stroke tessellator allocs).
		paint.FillShape(gtx.Ops, borderCol, clip.Rect(image.Rect(0, 0, w, 1)).Op())
		paint.FillShape(gtx.Ops, borderCol, clip.Rect(image.Rect(0, h-1, w, h)).Op())
		paint.FillShape(gtx.Ops, borderCol, clip.Rect(image.Rect(0, 0, 1, h)).Op())
		paint.FillShape(gtx.Ops, borderCol, clip.Rect(image.Rect(w-1, 0, w, h)).Op())

		if renderNode != nil {
			ngtx := gtx
			ngtx.Constraints = layout.Exact(rect.Max)
			renderNode(ngtx, i, nd)
		}
		off.Pop()
	}
}

func (cv *Canvas) drawRubberband(gtx layout.Context) {
	x0 := int(min(cv.SelectOrigin.X, cv.SelectCur.X))
	y0 := int(min(cv.SelectOrigin.Y, cv.SelectCur.Y))
	x1 := int(max(cv.SelectOrigin.X, cv.SelectCur.X))
	y1 := int(max(cv.SelectOrigin.Y, cv.SelectCur.Y))
	if x1 <= x0 || y1 <= y0 {
		return
	}
	fill := color.NRGBA{R: 232, G: 111, B: 58, A: 44}
	edge := color.NRGBA{R: 232, G: 111, B: 58, A: 200}
	paint.FillShape(gtx.Ops, fill, clip.Rect(image.Rect(x0, y0, x1, y1)).Op())
	paint.FillShape(gtx.Ops, edge, clip.Rect(image.Rect(x0, y0, x1, y0+1)).Op())
	paint.FillShape(gtx.Ops, edge, clip.Rect(image.Rect(x0, y1-1, x1, y1)).Op())
	paint.FillShape(gtx.Ops, edge, clip.Rect(image.Rect(x0, y0, x0+1, y1)).Op())
	paint.FillShape(gtx.Ops, edge, clip.Rect(image.Rect(x1-1, y0, x1, y1)).Op())
}

func (cv *Canvas) drawMinimap(gtx layout.Context, full image.Point) {
	sz := cv.MinimapSize
	if sz.X <= 0 || sz.Y <= 0 {
		sz = image.Pt(180, 120)
	}
	margin := gtx.Dp(12)
	pos := image.Pt(max(0, full.X-sz.X-margin), max(0, full.Y-sz.Y-margin))
	rad := gtx.Dp(8)
	rect := image.Rectangle{Max: sz}

	off := op.Offset(pos).Push(gtx.Ops)
	cv.minimapGlassOp.Size = sz
	cv.minimapGlassOp.Params = liquidglass.ParamsForStyle(liquidglass.StyleDarkObsidian, cv.Dark, 0.25, float32(rad))
	gst := clip.UniformRRect(rect, rad).Push(gtx.Ops)
	cv.minimapGlassOp.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)

	// Compute world bounding box of all nodes.
	if len(cv.Nodes) > 0 {
		minX, minY := cv.Nodes[0].Pos.X, cv.Nodes[0].Pos.Y
		maxX, maxY := minX+cv.Nodes[0].Size.X, minY+cv.Nodes[0].Size.Y
		for i := range cv.Nodes {
			nd := cv.Nodes[i]
			if nd.Pos.X < minX {
				minX = nd.Pos.X
			}
			if nd.Pos.Y < minY {
				minY = nd.Pos.Y
			}
			if nd.Pos.X+nd.Size.X > maxX {
				maxX = nd.Pos.X + nd.Size.X
			}
			if nd.Pos.Y+nd.Size.Y > maxY {
				maxY = nd.Pos.Y + nd.Size.Y
			}
		}
		spanX := max(float32(1), maxX-minX)
		spanY := max(float32(1), maxY-minY)
		scaleX := float32(sz.X-12) / spanX
		scaleY := float32(sz.Y-12) / spanY
		scale := min(scaleX, scaleY)
		dotCol := color.NRGBA{R: 255, G: 255, B: 255, A: 140}
		selCol := color.NRGBA{R: 232, G: 111, B: 58, A: 240}
		for i := range cv.Nodes {
			nd := cv.Nodes[i]
			mx := 6 + int((nd.Pos.X-minX)*scale)
			my := 6 + int((nd.Pos.Y-minY)*scale)
			mw := max(2, int(nd.Size.X*scale))
			mh := max(2, int(nd.Size.Y*scale))
			c := dotCol
			if nd.Selected {
				c = selCol
			}
			paint.FillShape(gtx.Ops, c, clip.Rect(image.Rect(mx, my, mx+mw, my+mh)).Op())
		}
	}
	gst.Pop()
	off.Pop()
}
