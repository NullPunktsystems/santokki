// SPDX-License-Identifier: Unlicense OR MIT

// Package chart provides a zero-allocation 240Hz real-time telemetry and
// engineering plotter (LineChart, Sparkline, ScatterPlot) with fixed-capacity
// RingSeries streaming, NaN/Inf-guarded auto-ranging, min/max pixel-bucket
// decimation for 10,000+ point streams, and a Liquid Glass tooltip overlay.
package chart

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

// Point is a 2D telemetry sample.
type Point struct {
	X float64
	Y float64
}

// Bounds holds finite axis limits computed from one or more series.
type Bounds struct {
	MinX  float64
	MaxX  float64
	MinY  float64
	MaxY  float64
	Valid bool
}

// RingSeries is a fixed-capacity ring buffer for zero-allocation 240Hz
// telemetry streaming. Pushing beyond capacity overwrites the oldest sample.
type RingSeries struct {
	Name        string
	Color       color.NRGBA
	StrokeWidth float32

	buf   []Point
	head  int // index of oldest element
	count int
	seq   float64
}

// NewRingSeries allocates a RingSeries with capacity capSamples.
func NewRingSeries(name string, col color.NRGBA, capSamples int) *RingSeries {
	if capSamples < 1 {
		capSamples = 1
	}
	return &RingSeries{
		Name:        name,
		Color:       col,
		StrokeWidth: 1.5,
		buf:         make([]Point, capSamples),
	}
}

// Cap returns the ring buffer capacity.
func (r *RingSeries) Cap() int {
	if r == nil {
		return 0
	}
	return len(r.buf)
}

// Len returns the number of stored samples.
func (r *RingSeries) Len() int {
	if r == nil {
		return 0
	}
	return r.count
}

// Clear resets the series without deallocating its backing slice.
func (r *RingSeries) Clear() {
	if r == nil {
		return
	}
	r.head = 0
	r.count = 0
	r.seq = 0
}

// Push appends (x, y) to the ring buffer in O(1) with 0 allocations.
func (r *RingSeries) Push(x, y float64) {
	if r == nil {
		return
	}
	capN := len(r.buf)
	if capN <= 0 {
		return
	}
	if r.count < capN {
		idx := (r.head + r.count) % capN
		r.buf[idx] = Point{X: x, Y: y}
		r.count++
		return
	}
	r.buf[r.head] = Point{X: x, Y: y}
	r.head = (r.head + 1) % capN
}

// PushY appends y with an auto-incrementing sequence X coordinate.
func (r *RingSeries) PushY(y float64) {
	if r == nil {
		return
	}
	r.Push(r.seq, y)
	r.seq++
}

// At returns the i-th logical sample (0 = oldest, Len()-1 = newest).
func (r *RingSeries) At(i int) (Point, bool) {
	if r == nil || len(r.buf) == 0 || i < 0 || i >= r.count {
		return Point{}, false
	}
	idx := (r.head + i) % len(r.buf)
	if idx < 0 || idx >= len(r.buf) {
		return Point{}, false
	}
	return r.buf[idx], true
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// ComputeBounds scans r ignoring NaN and +/-Inf samples.
func (r *RingSeries) ComputeBounds() Bounds {
	if r == nil || r.count == 0 || len(r.buf) == 0 {
		return Bounds{}
	}
	var b Bounds
	for i := 0; i < r.count; i++ {
		pt, ok := r.At(i)
		if !ok || !isFinite(pt.X) || !isFinite(pt.Y) {
			continue
		}
		if !b.Valid {
			b = Bounds{MinX: pt.X, MaxX: pt.X, MinY: pt.Y, MaxY: pt.Y, Valid: true}
			continue
		}
		if pt.X < b.MinX {
			b.MinX = pt.X
		}
		if pt.X > b.MaxX {
			b.MaxX = pt.X
		}
		if pt.Y < b.MinY {
			b.MinY = pt.Y
		}
		if pt.Y > b.MaxY {
			b.MaxY = pt.Y
		}
	}
	return b
}

func mergeBounds(a, b Bounds) Bounds {
	if !a.Valid {
		return b
	}
	if !b.Valid {
		return a
	}
	if b.MinX < a.MinX {
		a.MinX = b.MinX
	}
	if b.MaxX > a.MaxX {
		a.MaxX = b.MaxX
	}
	if b.MinY < a.MinY {
		a.MinY = b.MinY
	}
	if b.MaxY > a.MaxY {
		a.MaxY = b.MaxY
	}
	return a
}

func normalizeBounds(b Bounds) Bounds {
	if !b.Valid {
		return Bounds{MinX: 0, MaxX: 1, MinY: 0, MaxY: 1, Valid: true}
	}
	if b.MaxX <= b.MinX {
		b.MinX -= 0.5
		b.MaxX += 0.5
	}
	if b.MaxY <= b.MinY {
		b.MinY -= 0.5
		b.MaxY += 0.5
	}
	return b
}

type bucket struct {
	minY float32
	maxY float32
	has  bool
}

// LineChart renders one or more RingSeries with auto-ranging, gridlines,
// pixel-bucket min/max decimation for 10,000+ points, and an optional Liquid
// Glass hover tooltip overlay. Steady-state Layout performs 0 allocs/op.
type LineChart struct {
	Series       []*RingSeries
	Dark         bool
	GridLines    int
	GlassStyle   liquidglass.StylePreset
	ShowTooltip  bool
	TooltipPos   image.Point
	TooltipSize  image.Point
	FixedBounds  Bounds
	UseFixed     bool

	buckets []bucket
	glassOp paint.LiquidGlassOp
}

// NewLineChart creates a LineChart with Dark Obsidian glass tooltip and 4 gridlines.
func NewLineChart(series ...*RingSeries) *LineChart {
	return &LineChart{
		Series:      series,
		Dark:        true,
		GridLines:   4,
		GlassStyle:  liquidglass.StyleDarkObsidian,
		TooltipSize: image.Pt(160, 48),
		buckets:     make([]bucket, 0, 2048),
	}
}

// Layout draws the background, gridlines, decimated series polylines, and
// optional Liquid Glass tooltip overlay at 0 allocs/frame steady-state.
func (c *LineChart) Layout(
	gtx layout.Context,
	renderTooltip func(gtx layout.Context) layout.Dimensions,
) layout.Dimensions {
	if c == nil {
		return layout.Dimensions{}
	}
	full := gtx.Constraints.Max
	if full.X <= 0 || full.Y <= 0 {
		return layout.Dimensions{Size: full}
	}

	bg := color.NRGBA{R: 16, G: 18, B: 22, A: 255}
	gridCol := color.NRGBA{R: 255, G: 255, B: 255, A: 18}
	if !c.Dark {
		bg = color.NRGBA{R: 248, G: 248, B: 246, A: 255}
		gridCol = color.NRGBA{R: 15, G: 23, B: 42, A: 20}
	}
	paint.FillShape(gtx.Ops, bg, clip.Rect(image.Rectangle{Max: full}).Op())

	// Gridlines.
	if c.GridLines > 0 {
		stepY := full.Y / (c.GridLines + 1)
		if stepY > 0 {
			for g := 1; g <= c.GridLines; g++ {
				y := g * stepY
				paint.FillShape(gtx.Ops, gridCol, clip.Rect(image.Rect(0, y, full.X, y+1)).Op())
			}
		}
	}

	// Auto-range bounds across all series (NaN/Inf-guarded).
	var b Bounds
	if c.UseFixed && c.FixedBounds.Valid {
		b = c.FixedBounds
	} else {
		for _, s := range c.Series {
			b = mergeBounds(b, s.ComputeBounds())
		}
	}
	b = normalizeBounds(b)
	spanX := b.MaxX - b.MinX
	spanY := b.MaxY - b.MinY
	if spanX <= 0 || spanY <= 0 {
		return layout.Dimensions{Size: full}
	}
	invSpanX := float64(full.X-1) / spanX
	invSpanY := float64(full.Y-1) / spanY

	// Ensure reusable pixel-bucket slice has capacity >= full.X (0 allocs steady-state).
	if cap(c.buckets) < full.X {
		c.buckets = make([]bucket, full.X)
	}
	buckets := c.buckets[:full.X]

	st := clip.Rect(image.Rectangle{Max: full}).Push(gtx.Ops)
	for _, s := range c.Series {
		if s == nil || s.Len() < 2 {
			continue
		}
		for i := range buckets {
			buckets[i] = bucket{}
		}
		n := s.Len()
		for i := 0; i < n; i++ {
			pt, ok := s.At(i)
			if !ok || !isFinite(pt.X) || !isFinite(pt.Y) {
				continue
			}
			px := int((pt.X - b.MinX) * invSpanX)
			if px < 0 {
				px = 0
			} else if px >= len(buckets) {
				px = len(buckets) - 1
			}
			py := float32(full.Y-1) - float32((pt.Y-b.MinY)*invSpanY)
			bk := buckets[px]
			if !bk.has {
				bk = bucket{minY: py, maxY: py, has: true}
			} else {
				if py < bk.minY {
					bk.minY = py
				}
				if py > bk.maxY {
					bk.maxY = py
				}
			}
			buckets[px] = bk
		}

		strokePx := max(1, int(s.StrokeWidth+0.5))
		prevY := 0
		hasPrev := false
		for px, bk := range buckets {
			if !bk.has {
				continue
			}
			y0 := int(bk.minY)
			y1 := int(bk.maxY)
			if hasPrev {
				if prevY < y0 {
					y0 = prevY
				}
				if prevY > y1 {
					y1 = prevY
				}
			}
			if y1-y0 < strokePx {
				y1 = y0 + strokePx
			}
			paint.FillShape(gtx.Ops, s.Color, clip.Rect(image.Rect(px, y0, px+strokePx, y1)).Op())
			prevY = int((bk.minY + bk.maxY) * 0.5)
			hasPrev = true
		}
	}

	// Optional Liquid Glass tooltip overlay.
	if c.ShowTooltip {
		c.drawTooltip(gtx, full, renderTooltip)
	}
	st.Pop()
	return layout.Dimensions{Size: full}
}

func (c *LineChart) drawTooltip(gtx layout.Context, full image.Point, renderTooltip func(layout.Context) layout.Dimensions) {
	sz := c.TooltipSize
	if sz.X <= 0 || sz.Y <= 0 {
		sz = image.Pt(gtx.Dp(unit.Dp(160)), gtx.Dp(unit.Dp(48)))
	}
	x := c.TooltipPos.X + gtx.Dp(10)
	y := c.TooltipPos.Y - sz.Y - gtx.Dp(10)
	if x+sz.X > full.X {
		x = max(0, full.X-sz.X)
	}
	if y < 0 {
		y = min(max(0, full.Y-sz.Y), c.TooltipPos.Y+gtx.Dp(10))
	}
	rad := gtx.Dp(8)
	rect := image.Rectangle{Max: sz}

	off := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
	c.glassOp.Size = sz
	c.glassOp.Params = liquidglass.ParamsForStyle(c.GlassStyle, c.Dark, 0.25, float32(rad))
	gst := clip.UniformRRect(rect, rad).Push(gtx.Ops)
	c.glassOp.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	gst.Pop()

	rim := color.NRGBA{R: 255, G: 255, B: 255, A: 36}
	if !c.Dark {
		rim = color.NRGBA{R: 15, G: 23, B: 42, A: 30}
	}
	paint.FillShape(gtx.Ops, rim, clip.Stroke{
		Path:  clip.UniformRRect(rect, rad).Path(gtx.Ops),
		Width: 1,
	}.Op())

	if renderTooltip != nil {
		tgtx := gtx
		tgtx.Constraints = layout.Exact(sz)
		renderTooltip(tgtx)
	}
	off.Pop()
}

// Sparkline renders a compact inline trendline for a single RingSeries.
type Sparkline struct {
	Series      *RingSeries
	StrokeWidth float32
}

// Layout draws the sparkline polyline at 0 allocs/frame.
func (s *Sparkline) Layout(gtx layout.Context) layout.Dimensions {
	if s == nil || s.Series == nil {
		return layout.Dimensions{}
	}
	full := gtx.Constraints.Max
	if full.X <= 1 || full.Y <= 1 || s.Series.Len() < 2 {
		return layout.Dimensions{Size: full}
	}
	b := normalizeBounds(s.Series.ComputeBounds())
	spanX := b.MaxX - b.MinX
	spanY := b.MaxY - b.MinY
	if spanX <= 0 || spanY <= 0 {
		return layout.Dimensions{Size: full}
	}
	invX := float64(full.X-1) / spanX
	invY := float64(full.Y-1) / spanY

	var p clip.Path
	p.Begin(gtx.Ops)
	started := false
	n := s.Series.Len()
	for i := 0; i < n; i++ {
		pt, ok := s.Series.At(i)
		if !ok || !isFinite(pt.X) || !isFinite(pt.Y) {
			continue
		}
		fx := float32((pt.X - b.MinX) * invX)
		fy := float32(full.Y-1) - float32((pt.Y-b.MinY)*invY)
		if !started {
			p.MoveTo(f32.Pt(fx, fy))
			started = true
		} else {
			p.LineTo(f32.Pt(fx, fy))
		}
	}
	if started {
		w := s.StrokeWidth
		if w <= 0 {
			w = 1.5
		}
		paint.FillShape(gtx.Ops, s.Series.Color, clip.Stroke{Path: p.End(), Width: w}.Op())
	}
	return layout.Dimensions{Size: full}
}

// ScatterPlot renders a point-cloud series with configurable marker radius.
type ScatterPlot struct {
	Series       []*RingSeries
	MarkerRadius unit.Dp
}

// Layout draws all finite scatter markers at 0 allocs/frame.
func (sp *ScatterPlot) Layout(gtx layout.Context) layout.Dimensions {
	if sp == nil {
		return layout.Dimensions{}
	}
	full := gtx.Constraints.Max
	if full.X <= 1 || full.Y <= 1 {
		return layout.Dimensions{Size: full}
	}
	var b Bounds
	for _, s := range sp.Series {
		b = mergeBounds(b, s.ComputeBounds())
	}
	b = normalizeBounds(b)
	spanX := b.MaxX - b.MinX
	spanY := b.MaxY - b.MinY
	if spanX <= 0 || spanY <= 0 {
		return layout.Dimensions{Size: full}
	}
	invX := float64(full.X-1) / spanX
	invY := float64(full.Y-1) / spanY

	rDp := sp.MarkerRadius
	if rDp <= 0 {
		rDp = unit.Dp(2)
	}
	rPx := max(1, gtx.Dp(rDp))

	st := clip.Rect(image.Rectangle{Max: full}).Push(gtx.Ops)
	for _, s := range sp.Series {
		if s == nil {
			continue
		}
		n := s.Len()
		for i := 0; i < n; i++ {
			pt, ok := s.At(i)
			if !ok || !isFinite(pt.X) || !isFinite(pt.Y) {
				continue
			}
			cx := int((pt.X - b.MinX) * invX)
			cy := (full.Y - 1) - int((pt.Y-b.MinY)*invY)
			paint.FillShape(gtx.Ops, s.Color, clip.Rect(image.Rect(cx-rPx, cy-rPx, cx+rPx, cy+rPx)).Op())
		}
	}
	st.Pop()
	return layout.Dimensions{Size: full}
}
