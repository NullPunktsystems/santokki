// SPDX-License-Identifier: Apache-2.0

// Package svg provides a pure-Go, zero-allocation-per-frame vector SVG path
// compiler, minimal zero-dependency SVG document parser, built-in industrial
// CAD/UI vector icon set, and native vector rendering for Santokki.
package svg

import (
	"errors"
	"fmt"
	"image/color"
	"math"
	"strconv"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
)

const (
	// MaxPathBytes bounds raw SVG path string length to prevent OOM on hostile inputs.
	MaxPathBytes = 1 << 20 // 1 MiB
	// MaxPathSegments bounds compiled segment count per path.
	MaxPathSegments = 65536
)

// SegmentKind identifies a normalized vector path primitive.
type SegmentKind uint8

const (
	SegMoveTo SegmentKind = iota
	SegLineTo
	SegQuadTo
	SegCubeTo
	SegClose
)

// Segment is a single normalized, absolute-coordinate path instruction.
//   - SegMoveTo / SegLineTo: P0 is the destination point.
//   - SegQuadTo: P0 is the control point, P1 is the destination point.
//   - SegCubeTo: P0 and P1 are control points, P2 is the destination point.
//   - SegClose: closes the current subpath.
type Segment struct {
	Kind SegmentKind
	P0   f32.Point
	P1   f32.Point
	P2   f32.Point
}

// Bounds holds the axis-aligned control-point bounding box of a compiled path.
type Bounds struct {
	Min   f32.Point
	Max   f32.Point
	Valid bool
}

// Width returns the horizontal extent of the bounding box.
func (b Bounds) Width() float32 {
	if !b.Valid {
		return 0
	}
	return b.Max.X - b.Min.X
}

// Height returns the vertical extent of the bounding box.
func (b Bounds) Height() float32 {
	if !b.Valid {
		return 0
	}
	return b.Max.Y - b.Min.Y
}

// Size returns the width and height of the bounding box.
func (b Bounds) Size() f32.Point {
	return f32.Pt(b.Width(), b.Height())
}

// Empty reports whether the bounding box is invalid or has zero area.
func (b Bounds) Empty() bool {
	return !b.Valid || b.Max.X <= b.Min.X || b.Max.Y <= b.Min.Y
}

func (b *Bounds) expand(pt f32.Point) {
	if !b.Valid {
		b.Min = pt
		b.Max = pt
		b.Valid = true
		return
	}
	if pt.X < b.Min.X {
		b.Min.X = pt.X
	}
	if pt.Y < b.Min.Y {
		b.Min.Y = pt.Y
	}
	if pt.X > b.Max.X {
		b.Max.X = pt.X
	}
	if pt.Y > b.Max.Y {
		b.Max.Y = pt.Y
	}
}

// CompiledPath is an immutable, precompiled vector path backed by a dedicated
// op.Ops recording so repeated frame draws execute at 0 allocs/frame.
type CompiledPath struct {
	ops         op.Ops
	spec        clip.PathSpec
	segments    []Segment
	bounds      Bounds
	hasSegments bool
}

// CompilePath parses an SVG <path d="..."> string into a reusable CompiledPath.
// It supports all SVG 1.1/2.0 commands (M/m, L/l, H/h, V/v, C/c, S/s, Q/q, T/t,
// A/a, Z/z), exact elliptical arc-to-cubic Bezier conversion, and rejects
// non-finite (NaN/Inf) coordinates or malformed syntax.
func CompilePath(d string) (*CompiledPath, error) {
	if len(d) > MaxPathBytes {
		return nil, fmt.Errorf("svg: path length %d exceeds limit %d", len(d), MaxPathBytes)
	}
	segs, err := parsePathData(d)
	if err != nil {
		return nil, err
	}
	return compileSegments(segs), nil
}

// MustCompilePath compiles d and panics if parsing fails.
func MustCompilePath(d string) *CompiledPath {
	cp, err := CompilePath(d)
	if err != nil {
		panic(err)
	}
	return cp
}

func compileSegments(segs []Segment) *CompiledPath {
	cp := &CompiledPath{
		segments: segs,
	}
	var p clip.Path
	p.Begin(&cp.ops)
	for _, s := range segs {
		switch s.Kind {
		case SegMoveTo:
			p.MoveTo(s.P0)
			cp.bounds.expand(s.P0)
		case SegLineTo:
			p.LineTo(s.P0)
			cp.bounds.expand(s.P0)
			cp.hasSegments = true
		case SegQuadTo:
			p.QuadTo(s.P0, s.P1)
			cp.bounds.expand(s.P0)
			cp.bounds.expand(s.P1)
			cp.hasSegments = true
		case SegCubeTo:
			p.CubeTo(s.P0, s.P1, s.P2)
			cp.bounds.expand(s.P0)
			cp.bounds.expand(s.P1)
			cp.bounds.expand(s.P2)
			cp.hasSegments = true
		case SegClose:
			p.Close()
		}
	}
	cp.spec = p.End()
	return cp
}

// PathSpec returns the precompiled clip.PathSpec for zero-allocation reuse.
func (cp *CompiledPath) PathSpec() clip.PathSpec {
	if cp == nil {
		return clip.PathSpec{}
	}
	return cp.spec
}

// HasSegments reports whether the path contains any drawable line or curve segments.
func (cp *CompiledPath) HasSegments() bool {
	return cp != nil && cp.hasSegments
}

// Bounds returns the path's control-point bounding box in source coordinates.
func (cp *CompiledPath) Bounds() Bounds {
	if cp == nil {
		return Bounds{}
	}
	return cp.bounds
}

// Segments returns the normalized absolute-coordinate segments of the path.
// Callers must not mutate the returned slice.
func (cp *CompiledPath) Segments() []Segment {
	if cp == nil {
		return nil
	}
	return cp.segments
}

// Build records a freshly transformed clip.PathSpec into dst.
// Prefer DrawFillTransformed / DrawStrokeTransformed for 0-alloc per-frame rendering.
func (cp *CompiledPath) Build(dst *op.Ops, transform f32.Affine2D) clip.PathSpec {
	if cp == nil || dst == nil {
		return clip.PathSpec{}
	}
	var p clip.Path
	p.Begin(dst)
	for _, s := range cp.segments {
		switch s.Kind {
		case SegMoveTo:
			p.MoveTo(transform.Transform(s.P0))
		case SegLineTo:
			p.LineTo(transform.Transform(s.P0))
		case SegQuadTo:
			p.QuadTo(transform.Transform(s.P0), transform.Transform(s.P1))
		case SegCubeTo:
			p.CubeTo(transform.Transform(s.P0), transform.Transform(s.P1), transform.Transform(s.P2))
		case SegClose:
			p.Close()
		}
	}
	return p.End()
}

// DrawFill fills the precompiled path with col at 0 allocs/frame.
func (cp *CompiledPath) DrawFill(ops *op.Ops, col color.NRGBA) {
	if cp == nil || ops == nil || !cp.hasSegments || col.A == 0 {
		return
	}
	st := clip.Outline{Path: cp.spec}.Op().Push(ops)
	paint.Fill(ops, col)
	st.Pop()
}

// DrawStroke strokes the precompiled path with col and width at 0 allocs/frame.
func (cp *CompiledPath) DrawStroke(ops *op.Ops, col color.NRGBA, width float32) {
	if cp == nil || ops == nil || !cp.hasSegments || col.A == 0 || !isFinite32(width) || width <= 0 {
		return
	}
	st := clip.Stroke{Path: cp.spec, Width: width}.Op().Push(ops)
	paint.Fill(ops, col)
	st.Pop()
}

// DrawFillTransformed draws the precompiled filled path under transform at 0 allocs/frame.
func (cp *CompiledPath) DrawFillTransformed(ops *op.Ops, transform f32.Affine2D, col color.NRGBA) {
	if cp == nil || ops == nil || !cp.hasSegments || col.A == 0 {
		return
	}
	tr := op.Affine(transform).Push(ops)
	st := clip.Outline{Path: cp.spec}.Op().Push(ops)
	paint.Fill(ops, col)
	st.Pop()
	tr.Pop()
}

// DrawStrokeTransformed draws the precompiled stroked path under transform at 0 allocs/frame.
func (cp *CompiledPath) DrawStrokeTransformed(ops *op.Ops, transform f32.Affine2D, col color.NRGBA, width float32) {
	if cp == nil || ops == nil || !cp.hasSegments || col.A == 0 || !isFinite32(width) || width <= 0 {
		return
	}
	tr := op.Affine(transform).Push(ops)
	st := clip.Stroke{Path: cp.spec, Width: width}.Op().Push(ops)
	paint.Fill(ops, col)
	st.Pop()
	tr.Pop()
}

func isFinite64(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFinite32(v float32) bool {
	return isFinite64(float64(v))
}

type pathScanner struct {
	s   string
	pos int
}

func (sc *pathScanner) skipWS() {
	for sc.pos < len(sc.s) {
		c := sc.s[sc.pos]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' {
			sc.pos++
		} else {
			break
		}
	}
}

func (sc *pathScanner) skipCommaWS() {
	sc.skipWS()
	if sc.pos < len(sc.s) && sc.s[sc.pos] == ',' {
		sc.pos++
		sc.skipWS()
	}
}

func (sc *pathScanner) eof() bool {
	sc.skipWS()
	return sc.pos >= len(sc.s)
}

func isCommandByte(c byte) bool {
	switch c {
	case 'M', 'm', 'L', 'l', 'H', 'h', 'V', 'v',
		'C', 'c', 'S', 's', 'Q', 'q', 'T', 't',
		'A', 'a', 'Z', 'z':
		return true
	default:
		return false
	}
}

func (sc *pathScanner) peekNumber() bool {
	sc.skipCommaWS()
	if sc.pos >= len(sc.s) {
		return false
	}
	c := sc.s[sc.pos]
	return (c >= '0' && c <= '9') || c == '+' || c == '-' || c == '.'
}

func (sc *pathScanner) readFloat() (float64, error) {
	sc.skipCommaWS()
	if sc.pos >= len(sc.s) {
		return 0, errors.New("svg: unexpected end of path data while reading number")
	}
	start := sc.pos
	if sc.s[sc.pos] == '+' || sc.s[sc.pos] == '-' {
		sc.pos++
	}
	digits := 0
	for sc.pos < len(sc.s) && sc.s[sc.pos] >= '0' && sc.s[sc.pos] <= '9' {
		sc.pos++
		digits++
	}
	if sc.pos < len(sc.s) && sc.s[sc.pos] == '.' {
		sc.pos++
		for sc.pos < len(sc.s) && sc.s[sc.pos] >= '0' && sc.s[sc.pos] <= '9' {
			sc.pos++
			digits++
		}
	}
	if digits == 0 {
		return 0, fmt.Errorf("svg: invalid number at byte %d", start)
	}
	if sc.pos < len(sc.s) && (sc.s[sc.pos] == 'e' || sc.s[sc.pos] == 'E') {
		expStart := sc.pos
		sc.pos++
		if sc.pos < len(sc.s) && (sc.s[sc.pos] == '+' || sc.s[sc.pos] == '-') {
			sc.pos++
		}
		expDigits := 0
		for sc.pos < len(sc.s) && sc.s[sc.pos] >= '0' && sc.s[sc.pos] <= '9' {
			sc.pos++
			expDigits++
		}
		if expDigits == 0 {
			sc.pos = expStart
		}
	}
	val, err := strconv.ParseFloat(sc.s[start:sc.pos], 64)
	if err != nil {
		return 0, fmt.Errorf("svg: invalid float %q at byte %d: %w", sc.s[start:sc.pos], start, err)
	}
	if !isFinite64(val) || !isFinite32(float32(val)) {
		return 0, fmt.Errorf("svg: non-finite number %q at byte %d", sc.s[start:sc.pos], start)
	}
	return val, nil
}

// readFlag parses a single-digit SVG arc flag ('0' or '1'), which per SVG spec
// need not be separated from adjacent flags or numbers by whitespace or commas.
func (sc *pathScanner) readFlag() (bool, error) {
	sc.skipCommaWS()
	if sc.pos >= len(sc.s) {
		return false, errors.New("svg: unexpected end of path data while reading arc flag")
	}
	c := sc.s[sc.pos]
	if c == '0' {
		sc.pos++
		return false, nil
	}
	if c == '1' {
		sc.pos++
		return true, nil
	}
	return false, fmt.Errorf("svg: invalid arc flag %q at byte %d (expected '0' or '1')", c, sc.pos)
}

func parsePathData(d string) ([]Segment, error) {
	sc := pathScanner{s: d}
	var segs []Segment
	var curX, curY float64
	var startX, startY float64
	var lastCtrlX, lastCtrlY float64
	var prevCmd byte
	var cmd byte
	hasSubpath := false

	appendSeg := func(seg Segment) error {
		if len(segs) >= MaxPathSegments {
			return fmt.Errorf("svg: path exceeds maximum segment count (%d)", MaxPathSegments)
		}
		segs = append(segs, seg)
		return nil
	}

	for !sc.eof() {
		c := sc.s[sc.pos]
		if isCommandByte(c) {
			cmd = c
			sc.pos++
		} else if cmd == 0 {
			return nil, fmt.Errorf("svg: path must start with a command, got %q at byte %d", c, sc.pos)
		}

		switch cmd {
		case 'M', 'm':
			x, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			y, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			if cmd == 'm' && hasSubpath {
				x += curX
				y += curY
			}
			if !isFinite64(x) || !isFinite64(y) || !isFinite32(float32(x)) || !isFinite32(float32(y)) {
				return nil, errors.New("svg: non-finite moveto coordinates")
			}
			curX, curY = x, y
			startX, startY = x, y
			hasSubpath = true
			if err := appendSeg(Segment{Kind: SegMoveTo, P0: f32.Pt(float32(x), float32(y))}); err != nil {
				return nil, err
			}
			prevCmd = cmd
			// Subsequent coordinate pairs after M/m are treated as implicit L/l.
			if cmd == 'M' {
				cmd = 'L'
			} else {
				cmd = 'l'
			}

		case 'L', 'l':
			x, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			y, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			if cmd == 'l' {
				x += curX
				y += curY
			}
			if !isFinite32(float32(x)) || !isFinite32(float32(y)) {
				return nil, errors.New("svg: non-finite lineto coordinates")
			}
			curX, curY = x, y
			if err := appendSeg(Segment{Kind: SegLineTo, P0: f32.Pt(float32(x), float32(y))}); err != nil {
				return nil, err
			}
			prevCmd = cmd

		case 'H', 'h':
			x, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			if cmd == 'h' {
				x += curX
			}
			if !isFinite32(float32(x)) {
				return nil, errors.New("svg: non-finite horizontal lineto coordinate")
			}
			curX = x
			if err := appendSeg(Segment{Kind: SegLineTo, P0: f32.Pt(float32(curX), float32(curY))}); err != nil {
				return nil, err
			}
			prevCmd = cmd

		case 'V', 'v':
			y, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			if cmd == 'v' {
				y += curY
			}
			if !isFinite32(float32(y)) {
				return nil, errors.New("svg: non-finite vertical lineto coordinate")
			}
			curY = y
			if err := appendSeg(Segment{Kind: SegLineTo, P0: f32.Pt(float32(curX), float32(curY))}); err != nil {
				return nil, err
			}
			prevCmd = cmd

		case 'C', 'c':
			x1, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			y1, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			x2, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			y2, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			x, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			y, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			if cmd == 'c' {
				x1 += curX
				y1 += curY
				x2 += curX
				y2 += curY
				x += curX
				y += curY
			}
			if !allFinite32(x1, y1, x2, y2, x, y) {
				return nil, errors.New("svg: non-finite cubic bezier coordinates")
			}
			if err := appendSeg(Segment{
				Kind: SegCubeTo,
				P0:   f32.Pt(float32(x1), float32(y1)),
				P1:   f32.Pt(float32(x2), float32(y2)),
				P2:   f32.Pt(float32(x), float32(y)),
			}); err != nil {
				return nil, err
			}
			lastCtrlX, lastCtrlY = x2, y2
			curX, curY = x, y
			prevCmd = cmd

		case 'S', 's':
			x2, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			y2, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			x, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			y, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			if cmd == 's' {
				x2 += curX
				y2 += curY
				x += curX
				y += curY
			}
			x1, y1 := curX, curY
			if prevCmd == 'C' || prevCmd == 'c' || prevCmd == 'S' || prevCmd == 's' {
				x1 = 2*curX - lastCtrlX
				y1 = 2*curY - lastCtrlY
			}
			if !allFinite32(x1, y1, x2, y2, x, y) {
				return nil, errors.New("svg: non-finite smooth cubic bezier coordinates")
			}
			if err := appendSeg(Segment{
				Kind: SegCubeTo,
				P0:   f32.Pt(float32(x1), float32(y1)),
				P1:   f32.Pt(float32(x2), float32(y2)),
				P2:   f32.Pt(float32(x), float32(y)),
			}); err != nil {
				return nil, err
			}
			lastCtrlX, lastCtrlY = x2, y2
			curX, curY = x, y
			prevCmd = cmd

		case 'Q', 'q':
			x1, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			y1, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			x, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			y, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			if cmd == 'q' {
				x1 += curX
				y1 += curY
				x += curX
				y += curY
			}
			if !allFinite32(x1, y1, x, y) {
				return nil, errors.New("svg: non-finite quadratic bezier coordinates")
			}
			if err := appendSeg(Segment{
				Kind: SegQuadTo,
				P0:   f32.Pt(float32(x1), float32(y1)),
				P1:   f32.Pt(float32(x), float32(y)),
			}); err != nil {
				return nil, err
			}
			lastCtrlX, lastCtrlY = x1, y1
			curX, curY = x, y
			prevCmd = cmd

		case 'T', 't':
			x, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			y, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			if cmd == 't' {
				x += curX
				y += curY
			}
			x1, y1 := curX, curY
			if prevCmd == 'Q' || prevCmd == 'q' || prevCmd == 'T' || prevCmd == 't' {
				x1 = 2*curX - lastCtrlX
				y1 = 2*curY - lastCtrlY
			}
			if !allFinite32(x1, y1, x, y) {
				return nil, errors.New("svg: non-finite smooth quadratic bezier coordinates")
			}
			if err := appendSeg(Segment{
				Kind: SegQuadTo,
				P0:   f32.Pt(float32(x1), float32(y1)),
				P1:   f32.Pt(float32(x), float32(y)),
			}); err != nil {
				return nil, err
			}
			lastCtrlX, lastCtrlY = x1, y1
			curX, curY = x, y
			prevCmd = cmd

		case 'A', 'a':
			rx, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			ry, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			rotDeg, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			largeArc, err := sc.readFlag()
			if err != nil {
				return nil, err
			}
			sweep, err := sc.readFlag()
			if err != nil {
				return nil, err
			}
			x, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			y, err := sc.readFloat()
			if err != nil {
				return nil, err
			}
			if cmd == 'a' {
				x += curX
				y += curY
			}
			if !allFinite32(rx, ry, rotDeg, x, y) {
				return nil, errors.New("svg: non-finite arc parameters")
			}
			arcSegs, err := arcToCubics(curX, curY, rx, ry, rotDeg, largeArc, sweep, x, y)
			if err != nil {
				return nil, err
			}
			for _, as := range arcSegs {
				if err := appendSeg(as); err != nil {
					return nil, err
				}
			}
			curX, curY = x, y
			prevCmd = cmd

		case 'Z', 'z':
			if err := appendSeg(Segment{Kind: SegClose}); err != nil {
				return nil, err
			}
			curX, curY = startX, startY
			prevCmd = cmd
			cmd = 0
		}

		// If the next token is not a number, clear implicit command repetition.
		if cmd != 0 && !sc.peekNumber() {
			cmd = 0
		}
	}

	return segs, nil
}

func allFinite32(vals ...float64) bool {
	for _, v := range vals {
		if !isFinite64(v) || !isFinite32(float32(v)) {
			return false
		}
	}
	return true
}

// arcToCubics converts an SVG elliptical arc (W3C SVG 1.1 Appendix F.6.5/F.6.6)
// into 1..4 exact cubic Bezier segments (or a single line segment if degenerate).
func arcToCubics(x1, y1, rx, ry, xAxisRotDeg float64, largeArc, sweep bool, x2, y2 float64) ([]Segment, error) {
	if x1 == x2 && y1 == y2 {
		return nil, nil
	}
	rx = math.Abs(rx)
	ry = math.Abs(ry)
	if rx < 1e-9 || ry < 1e-9 {
		return []Segment{{Kind: SegLineTo, P0: f32.Pt(float32(x2), float32(y2))}}, nil
	}

	phi := xAxisRotDeg * (math.Pi / 180.0)
	sinPhi, cosPhi := math.Sincos(phi)

	// Step 1 (F.6.5.1): Compute (x1', y1') in rotated midpoint frame.
	dx2 := (x1 - x2) * 0.5
	dy2 := (y1 - y2) * 0.5
	x1p := cosPhi*dx2 + sinPhi*dy2
	y1p := -sinPhi*dx2 + cosPhi*dy2

	// Step 2 (F.6.6.2-3): Ensure radii are large enough to reach endpoints.
	rxSq := rx * rx
	rySq := ry * ry
	x1pSq := x1p * x1p
	y1pSq := y1p * y1p

	lambda := x1pSq/rxSq + y1pSq/rySq
	if !isFinite64(lambda) {
		return nil, errors.New("svg: non-finite arc radius scaling")
	}
	if lambda > 1.0 {
		s := math.Sqrt(lambda)
		rx *= s
		ry *= s
		rxSq = rx * rx
		rySq = ry * ry
	}

	// Step 3 (F.6.5.2): Compute center (cx', cy').
	num := rxSq*rySq - rxSq*y1pSq - rySq*x1pSq
	den := rxSq*y1pSq + rySq*x1pSq
	if den <= 0 {
		return []Segment{{Kind: SegLineTo, P0: f32.Pt(float32(x2), float32(y2))}}, nil
	}
	radicand := num / den
	if radicand < 0 {
		radicand = 0
	}
	coef := math.Sqrt(radicand)
	if largeArc == sweep {
		coef = -coef
	}
	cxp := coef * (rx * y1p / ry)
	cyp := coef * (-ry * x1p / rx)

	// Step 4 (F.6.5.3): Transform center back to original coordinates.
	cx := cosPhi*cxp - sinPhi*cyp + (x1+x2)*0.5
	cy := sinPhi*cxp + cosPhi*cyp + (y1+y2)*0.5

	// Step 5 (F.6.5.5-6): Compute start angle theta1 and sweep dTheta.
	ux := (x1p - cxp) / rx
	uy := (y1p - cyp) / ry
	vx := (-x1p - cxp) / rx
	vy := (-y1p - cyp) / ry

	theta1 := vectorAngle(1, 0, ux, uy)
	dTheta := vectorAngle(ux, uy, vx, vy)
	if !sweep && dTheta > 0 {
		dTheta -= 2 * math.Pi
	} else if sweep && dTheta < 0 {
		dTheta += 2 * math.Pi
	}

	if !isFinite64(cx) || !isFinite64(cy) || !isFinite64(theta1) || !isFinite64(dTheta) {
		return nil, errors.New("svg: non-finite arc parameterization")
	}

	// Split into <= 90-degree cubic Bezier segments.
	nSegs := int(math.Ceil(math.Abs(dTheta) / (math.Pi * 0.5)))
	if nSegs < 1 {
		nSegs = 1
	}
	delta := dTheta / float64(nSegs)
	alpha := (4.0 / 3.0) * math.Tan(delta*0.25)

	out := make([]Segment, 0, nSegs)
	t1 := theta1
	for i := 0; i < nSegs; i++ {
		t2 := t1 + delta
		sin1, cos1 := math.Sincos(t1)
		sin2, cos2 := math.Sincos(t2)

		// Unit-circle cubic Bezier points.
		e1x, e1y := cos1, sin1
		e2x, e2y := cos2, sin2
		c1x, c1y := e1x-alpha*sin1, e1y+alpha*cos1
		c2x, c2y := e2x+alpha*sin2, e2y-alpha*cos2

		// Map ellipse coordinates back into world space.
		p1x := cx + cosPhi*rx*c1x - sinPhi*ry*c1y
		p1y := cy + sinPhi*rx*c1x + cosPhi*ry*c1y
		p2x := cx + cosPhi*rx*c2x - sinPhi*ry*c2y
		p2y := cy + sinPhi*rx*c2x + cosPhi*ry*c2y

		var ex, ey float64
		if i == nSegs-1 {
			ex, ey = x2, y2
		} else {
			ex = cx + cosPhi*rx*e2x - sinPhi*ry*e2y
			ey = cy + sinPhi*rx*e2x + cosPhi*ry*e2y
		}
		if !allFinite32(p1x, p1y, p2x, p2y, ex, ey) {
			return nil, errors.New("svg: non-finite arc cubic control point")
		}
		out = append(out, Segment{
			Kind: SegCubeTo,
			P0:   f32.Pt(float32(p1x), float32(p1y)),
			P1:   f32.Pt(float32(p2x), float32(p2y)),
			P2:   f32.Pt(float32(ex), float32(ey)),
		})
		t1 = t2
	}
	return out, nil
}

func vectorAngle(ux, uy, vx, vy float64) float64 {
	dot := ux*vx + uy*vy
	cross := ux*vy - uy*vx
	return math.Atan2(cross, dot)
}
