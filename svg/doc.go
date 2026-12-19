// SPDX-License-Identifier: Apache-2.0

package svg

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
)

const (
	// MaxDocumentBytes bounds raw SVG XML input size.
	MaxDocumentBytes = 2 << 20 // 2 MiB
	// MaxDocumentShapes bounds compiled shapes per SVG document.
	MaxDocumentShapes = 4096
	// MaxNestingDepth bounds XML element nesting depth.
	MaxNestingDepth = 64

	// circleKappa is the 4-segment cubic Bezier approximation constant (4/3)*(sqrt(2)-1).
	circleKappa = 0.5522847498307936
)

// ViewBox defines the source coordinate frame of an SVG document.
type ViewBox struct {
	MinX   float32
	MinY   float32
	Width  float32
	Height float32
}

// Shape is a precompiled vector primitive inside a Document.
type Shape struct {
	Path               *CompiledPath
	Transform          f32.Affine2D
	HasTransform       bool
	HasFill            bool
	FillColor          color.NRGBA
	FillCurrentColor   bool
	HasStroke          bool
	StrokeColor        color.NRGBA
	StrokeCurrentColor bool
	StrokeWidth        float32
	Opacity            float32
}

// Document is a precompiled, immutable vector SVG ready for 0-alloc per-frame rendering.
type Document struct {
	ViewBox ViewBox
	Width   float32
	Height  float32
	Shapes  []Shape
}

type paintColor struct {
	set          bool
	none         bool
	currentColor bool
	col          color.NRGBA
}

type styleState struct {
	fill          paintColor
	stroke        paintColor
	strokeWidth   float32
	opacity       float32
	fillOpacity   float32
	strokeOpacity float32
	transform     f32.Affine2D
	hasTransform  bool
}

func defaultStyleState() styleState {
	return styleState{
		fill:          paintColor{set: true, col: color.NRGBA{R: 0, G: 0, B: 0, A: 255}},
		stroke:        paintColor{set: true, none: true},
		strokeWidth:   1,
		opacity:       1,
		fillOpacity:   1,
		strokeOpacity: 1,
		transform:     f32.AffineId(),
	}
}

// ParseDocumentString parses SVG XML from a string into a precompiled Document.
func ParseDocumentString(src string) (*Document, error) {
	return ParseDocument([]byte(src))
}

// MustParseDocument parses src and panics if parsing fails.
func MustParseDocument(src string) *Document {
	doc, err := ParseDocumentString(src)
	if err != nil {
		panic(err)
	}
	return doc
}

// ParseDocument parses a minimal SVG document (<svg>, <g>, <path>, <rect>,
// <circle>, <ellipse>, <line>, <polyline>, <polygon>) with viewBox, fill,
// stroke, stroke-width, opacity, and transform attributes into a precompiled
// Document whose Draw methods run at 0 allocs/frame.
func ParseDocument(data []byte) (*Document, error) {
	if len(data) == 0 {
		return nil, errors.New("svg: empty document")
	}
	if len(data) > MaxDocumentBytes {
		return nil, fmt.Errorf("svg: document size %d exceeds limit %d", len(data), MaxDocumentBytes)
	}

	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false

	doc := &Document{}
	sawSVG := false
	hasViewBox := false
	stack := make([]styleState, 0, 8)
	skipDepth := 0
	depth := 0

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("svg: xml decode error: %w", err)
		}

		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if depth > MaxNestingDepth {
				return nil, fmt.Errorf("svg: xml nesting depth exceeds limit %d", MaxNestingDepth)
			}
			if skipDepth > 0 {
				skipDepth++
				continue
			}

			name := strings.ToLower(t.Name.Local)
			attrs := collectAttrs(t.Attr)

			if !sawSVG {
				if name != "svg" {
					return nil, fmt.Errorf("svg: expected root <svg> element, got <%s>", t.Name.Local)
				}
				sawSVG = true
				if vbStr, ok := attrs["viewbox"]; ok {
					vb, err := parseViewBox(vbStr)
					if err != nil {
						return nil, err
					}
					doc.ViewBox = vb
					hasViewBox = true
				}
				if wStr, ok := attrs["width"]; ok {
					if w, err := parseLength(wStr); err == nil && w > 0 {
						doc.Width = w
					}
				}
				if hStr, ok := attrs["height"]; ok {
					if h, err := parseLength(hStr); err == nil && h > 0 {
						doc.Height = h
					}
				}
				st, err := deriveStyle(defaultStyleState(), attrs)
				if err != nil {
					return nil, err
				}
				stack = append(stack, st)
				continue
			}

			// Skip non-renderable definition / text / metadata subtrees cleanly.
			switch name {
			case "defs", "clippath", "mask", "style", "script", "title", "desc", "metadata", "text", "tspan", "filter", "lineargradient", "radialgradient", "pattern":
				skipDepth = 1
				continue
			}

			parent := stack[len(stack)-1]
			cur, err := deriveStyle(parent, attrs)
			if err != nil {
				return nil, err
			}
			stack = append(stack, cur)

			var cp *CompiledPath
			switch name {
			case "g", "svg":
				continue
			case "path":
				d := attrs["d"]
				if strings.TrimSpace(d) == "" {
					continue
				}
				cp, err = CompilePath(d)
				if err != nil {
					return nil, err
				}
			case "rect":
				cp, err = compileRect(attrs)
				if err != nil {
					return nil, err
				}
			case "circle":
				cp, err = compileCircle(attrs)
				if err != nil {
					return nil, err
				}
			case "ellipse":
				cp, err = compileEllipse(attrs)
				if err != nil {
					return nil, err
				}
			case "line":
				cp, err = compileLine(attrs)
				if err != nil {
					return nil, err
				}
			case "polyline":
				cp, err = compilePoly(attrs, false)
				if err != nil {
					return nil, err
				}
			case "polygon":
				cp, err = compilePoly(attrs, true)
				if err != nil {
					return nil, err
				}
			default:
				continue
			}

			if cp == nil || !cp.HasSegments() {
				continue
			}
			if len(doc.Shapes) >= MaxDocumentShapes {
				return nil, fmt.Errorf("svg: document exceeds maximum shape count (%d)", MaxDocumentShapes)
			}

			sh := buildShape(cp, cur)
			if sh.HasFill || sh.HasStroke {
				doc.Shapes = append(doc.Shapes, sh)
			}

		case xml.EndElement:
			if depth > 0 {
				depth--
			}
			if skipDepth > 0 {
				skipDepth--
				continue
			}
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}

	if !sawSVG {
		return nil, errors.New("svg: missing root <svg> element")
	}

	if !hasViewBox {
		w, h := doc.Width, doc.Height
		if w <= 0 || h <= 0 {
			w, h = 24, 24
		}
		doc.ViewBox = ViewBox{Width: w, Height: h}
	}
	if doc.Width <= 0 {
		doc.Width = doc.ViewBox.Width
	}
	if doc.Height <= 0 {
		doc.Height = doc.ViewBox.Height
	}
	return doc, nil
}

func buildShape(cp *CompiledPath, st styleState) Shape {
	sh := Shape{
		Path:         cp,
		Transform:    st.transform,
		HasTransform: st.hasTransform,
		StrokeWidth:  st.strokeWidth,
		Opacity:      st.opacity,
	}
	if st.fill.set && !st.fill.none {
		effAlpha := clamp01(st.opacity * st.fillOpacity)
		if st.fill.currentColor {
			sh.HasFill = effAlpha > 0
			sh.FillCurrentColor = true
			sh.FillColor = color.NRGBA{A: uint8(math.Round(float64(effAlpha) * 255))}
		} else {
			col := applyAlpha(st.fill.col, effAlpha)
			if col.A > 0 {
				sh.HasFill = true
				sh.FillColor = col
			}
		}
	}
	if st.stroke.set && !st.stroke.none && st.strokeWidth > 0 {
		effAlpha := clamp01(st.opacity * st.strokeOpacity)
		if st.stroke.currentColor {
			sh.HasStroke = effAlpha > 0
			sh.StrokeCurrentColor = true
			sh.StrokeColor = color.NRGBA{A: uint8(math.Round(float64(effAlpha) * 255))}
		} else {
			col := applyAlpha(st.stroke.col, effAlpha)
			if col.A > 0 {
				sh.HasStroke = true
				sh.StrokeColor = col
			}
		}
	}
	return sh
}

// FitTransform computes an aspect-preserving, centered affine transform that
// maps d.ViewBox into the rectangle [0, size.X] x [0, size.Y].
func (d *Document) FitTransform(size f32.Point) f32.Affine2D {
	if d == nil || d.ViewBox.Width <= 0 || d.ViewBox.Height <= 0 || size.X <= 0 || size.Y <= 0 {
		return f32.AffineId()
	}
	if !isFinite32(size.X) || !isFinite32(size.Y) {
		return f32.AffineId()
	}
	sx := size.X / d.ViewBox.Width
	sy := size.Y / d.ViewBox.Height
	s := sx
	if sy < s {
		s = sy
	}
	if !isFinite32(s) || s <= 0 {
		return f32.AffineId()
	}
	offX := (size.X-d.ViewBox.Width*s)*0.5 - d.ViewBox.MinX*s
	offY := (size.Y-d.ViewBox.Height*s)*0.5 - d.ViewBox.MinY*s
	return f32.NewAffine2D(s, 0, offX, 0, s, offY)
}

// Draw renders the document scaled and centered into size using its native
// colors at 0 allocs/frame.
func (d *Document) Draw(ops *op.Ops, size f32.Point) {
	d.drawInternal(ops, size, false, color.NRGBA{}, false)
}

// DrawTinted renders the document scaled and centered into size, overriding all
// shape RGB colors with tint while preserving per-shape opacity at 0 allocs/frame.
func (d *Document) DrawTinted(ops *op.Ops, size f32.Point, tint color.NRGBA) {
	if tint.A == 0 {
		return
	}
	d.drawInternal(ops, size, true, tint, false)
}

// DrawWithCurrentColor renders the document, resolving any currentColor shapes
// to current while preserving explicit shape colors, at 0 allocs/frame.
func (d *Document) DrawWithCurrentColor(ops *op.Ops, size f32.Point, current color.NRGBA) {
	d.drawInternal(ops, size, false, current, true)
}

func (d *Document) drawInternal(ops *op.Ops, size f32.Point, forceTint bool, tint color.NRGBA, useCurrent bool) {
	if d == nil || ops == nil || len(d.Shapes) == 0 || size.X <= 0 || size.Y <= 0 {
		return
	}
	fit := d.FitTransform(size)
	rootTr := op.Affine(fit).Push(ops)
	for i := range d.Shapes {
		sh := &d.Shapes[i]
		if sh.Path == nil || !sh.Path.HasSegments() {
			continue
		}
		var shapeTr op.TransformStack
		if sh.HasTransform {
			shapeTr = op.Affine(sh.Transform).Push(ops)
		}
		if sh.HasFill {
			col := sh.FillColor
			if forceTint || (useCurrent && sh.FillCurrentColor) {
				col = modulateTint(tint, col.A)
			}
			sh.Path.DrawFill(ops, col)
		}
		if sh.HasStroke {
			col := sh.StrokeColor
			if forceTint || (useCurrent && sh.StrokeCurrentColor) {
				col = modulateTint(tint, col.A)
			}
			sh.Path.DrawStroke(ops, col, sh.StrokeWidth)
		}
		if sh.HasTransform {
			shapeTr.Pop()
		}
	}
	rootTr.Pop()
}

// Layout renders the document into gtx at the requested logical dp size
// (scaling automatically with gtx.Metric for HiDPI displays) at 0 allocs/frame.
func (d *Document) Layout(gtx layout.Context, size unit.Dp) layout.Dimensions {
	px := gtx.Dp(size)
	if px <= 0 {
		return layout.Dimensions{}
	}
	dim := gtx.Constraints.Constrain(image.Pt(px, px))
	d.Draw(gtx.Ops, f32.Pt(float32(dim.X), float32(dim.Y)))
	return layout.Dimensions{Size: dim}
}

// LayoutTinted renders the document tinted with tint at logical dp size at 0 allocs/frame.
func (d *Document) LayoutTinted(gtx layout.Context, size unit.Dp, tint color.NRGBA) layout.Dimensions {
	px := gtx.Dp(size)
	if px <= 0 {
		return layout.Dimensions{}
	}
	dim := gtx.Constraints.Constrain(image.Pt(px, px))
	d.DrawTinted(gtx.Ops, f32.Pt(float32(dim.X), float32(dim.Y)), tint)
	return layout.Dimensions{Size: dim}
}

func modulateTint(tint color.NRGBA, shapeAlpha uint8) color.NRGBA {
	a := (uint16(tint.A)*uint16(shapeAlpha) + 127) / 255
	return color.NRGBA{R: tint.R, G: tint.G, B: tint.B, A: uint8(a)}
}

func applyAlpha(c color.NRGBA, factor float32) color.NRGBA {
	a := math.Round(float64(c.A) * float64(clamp01(factor)))
	if a < 0 {
		a = 0
	}
	if a > 255 {
		a = 255
	}
	c.A = uint8(a)
	return c
}

func clamp01(v float32) float32 {
	if !isFinite32(v) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func collectAttrs(raw []xml.Attr) map[string]string {
	m := make(map[string]string, len(raw))
	for _, a := range raw {
		k := strings.ToLower(strings.TrimSpace(a.Name.Local))
		m[k] = strings.TrimSpace(a.Value)
	}
	// Expand inline style="..." declarations with lower precedence than explicit attributes?
	// Per SVG/CSS spec, inline style overrides presentation attributes.
	if styleStr, ok := m["style"]; ok && styleStr != "" {
		for _, decl := range strings.Split(styleStr, ";") {
			idx := strings.IndexByte(decl, ':')
			if idx <= 0 {
				continue
			}
			k := strings.ToLower(strings.TrimSpace(decl[:idx]))
			v := strings.TrimSpace(decl[idx+1:])
			if k != "" && v != "" {
				m[k] = v
			}
		}
	}
	return m
}

func deriveStyle(parent styleState, attrs map[string]string) (styleState, error) {
	cur := parent
	if v, ok := attrs["fill"]; ok && v != "" {
		pc, err := parsePaintColor(v)
		if err != nil {
			return cur, err
		}
		cur.fill = pc
	}
	if v, ok := attrs["stroke"]; ok && v != "" {
		pc, err := parsePaintColor(v)
		if err != nil {
			return cur, err
		}
		cur.stroke = pc
	}
	if v, ok := attrs["stroke-width"]; ok && v != "" {
		w, err := parseLength(v)
		if err != nil {
			return cur, fmt.Errorf("svg: invalid stroke-width %q: %w", v, err)
		}
		if w < 0 {
			w = 0
		}
		cur.strokeWidth = w
	}
	if v, ok := attrs["opacity"]; ok && v != "" {
		opVal, err := parseUnitFloat(v)
		if err != nil {
			return cur, fmt.Errorf("svg: invalid opacity %q: %w", v, err)
		}
		cur.opacity *= opVal
	}
	if v, ok := attrs["fill-opacity"]; ok && v != "" {
		opVal, err := parseUnitFloat(v)
		if err != nil {
			return cur, fmt.Errorf("svg: invalid fill-opacity %q: %w", v, err)
		}
		cur.fillOpacity = opVal
	}
	if v, ok := attrs["stroke-opacity"]; ok && v != "" {
		opVal, err := parseUnitFloat(v)
		if err != nil {
			return cur, fmt.Errorf("svg: invalid stroke-opacity %q: %w", v, err)
		}
		cur.strokeOpacity = opVal
	}
	if v, ok := attrs["transform"]; ok && v != "" {
		tr, err := parseTransform(v)
		if err != nil {
			return cur, err
		}
		cur.transform = cur.transform.Mul(tr)
		cur.hasTransform = true
	}
	return cur, nil
}

func parseViewBox(s string) (ViewBox, error) {
	vals, err := parseFloatList(s)
	if err != nil || len(vals) != 4 {
		return ViewBox{}, fmt.Errorf("svg: invalid viewBox %q", s)
	}
	if vals[2] <= 0 || vals[3] <= 0 {
		return ViewBox{}, fmt.Errorf("svg: non-positive viewBox dimensions in %q", s)
	}
	return ViewBox{
		MinX:   float32(vals[0]),
		MinY:   float32(vals[1]),
		Width:  float32(vals[2]),
		Height: float32(vals[3]),
	}, nil
}

func parseLength(s string) (float32, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	for _, suf := range []string{"px", "pt", "pc", "mm", "cm", "in", "%"} {
		if strings.HasSuffix(s, suf) {
			s = strings.TrimSpace(strings.TrimSuffix(s, suf))
			break
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || !isFinite64(v) || !isFinite32(float32(v)) {
		return 0, fmt.Errorf("svg: invalid length %q", s)
	}
	return float32(v), nil
}

func parseUnitFloat(s string) (float32, error) {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || !isFinite64(v) {
		return 0, fmt.Errorf("svg: invalid float %q", s)
	}
	return clamp01(float32(v)), nil
}

func parseFloatList(s string) ([]float64, error) {
	sc := pathScanner{s: s}
	var out []float64
	for !sc.eof() {
		v, err := sc.readFloat()
		if err != nil {
			return nil, err
		}
		out = append(out, v)
		if len(out) > MaxPathSegments {
			return nil, errors.New("svg: coordinate list exceeds limit")
		}
	}
	return out, nil
}

func parsePaintColor(s string) (paintColor, error) {
	raw := strings.ToLower(strings.TrimSpace(s))
	switch raw {
	case "", "none":
		return paintColor{set: true, none: true}, nil
	case "currentcolor":
		return paintColor{set: true, currentColor: true, col: color.NRGBA{A: 255}}, nil
	case "transparent":
		return paintColor{set: true, col: color.NRGBA{}}, nil
	case "black":
		return paintColor{set: true, col: color.NRGBA{A: 255}}, nil
	case "white":
		return paintColor{set: true, col: color.NRGBA{R: 255, G: 255, B: 255, A: 255}}, nil
	case "red":
		return paintColor{set: true, col: color.NRGBA{R: 255, A: 255}}, nil
	case "green":
		return paintColor{set: true, col: color.NRGBA{G: 128, A: 255}}, nil
	case "blue":
		return paintColor{set: true, col: color.NRGBA{B: 255, A: 255}}, nil
	case "gray", "grey":
		return paintColor{set: true, col: color.NRGBA{R: 128, G: 128, B: 128, A: 255}}, nil
	case "yellow":
		return paintColor{set: true, col: color.NRGBA{R: 255, G: 255, A: 255}}, nil
	case "orange":
		return paintColor{set: true, col: color.NRGBA{R: 255, G: 165, A: 255}}, nil
	case "cyan":
		return paintColor{set: true, col: color.NRGBA{G: 255, B: 255, A: 255}}, nil
	case "magenta":
		return paintColor{set: true, col: color.NRGBA{R: 255, B: 255, A: 255}}, nil
	}

	if strings.HasPrefix(raw, "#") {
		col, err := parseHexColor(raw[1:])
		if err != nil {
			return paintColor{}, err
		}
		return paintColor{set: true, col: col}, nil
	}
	if strings.HasPrefix(raw, "rgb(") && strings.HasSuffix(raw, ")") {
		vals, err := parseFloatList(raw[4 : len(raw)-1])
		if err != nil || len(vals) != 3 {
			return paintColor{}, fmt.Errorf("svg: invalid rgb color %q", s)
		}
		return paintColor{set: true, col: color.NRGBA{
			R: clampByte(vals[0]),
			G: clampByte(vals[1]),
			B: clampByte(vals[2]),
			A: 255,
		}}, nil
	}
	if strings.HasPrefix(raw, "rgba(") && strings.HasSuffix(raw, ")") {
		vals, err := parseFloatList(raw[5 : len(raw)-1])
		if err != nil || len(vals) != 4 {
			return paintColor{}, fmt.Errorf("svg: invalid rgba color %q", s)
		}
		return paintColor{set: true, col: color.NRGBA{
			R: clampByte(vals[0]),
			G: clampByte(vals[1]),
			B: clampByte(vals[2]),
			A: clampByte(vals[3] * 255),
		}}, nil
	}
	return paintColor{}, fmt.Errorf("svg: unsupported color %q", s)
}

func parseHexColor(hex string) (color.NRGBA, error) {
	hexByte := func(h string) (uint8, error) {
		v, err := strconv.ParseUint(h, 16, 8)
		return uint8(v), err
	}
	switch len(hex) {
	case 3:
		r, err1 := hexByte(hex[0:1] + hex[0:1])
		g, err2 := hexByte(hex[1:2] + hex[1:2])
		b, err3 := hexByte(hex[2:3] + hex[2:3])
		if err1 != nil || err2 != nil || err3 != nil {
			return color.NRGBA{}, fmt.Errorf("svg: invalid hex color #%s", hex)
		}
		return color.NRGBA{R: r, G: g, B: b, A: 255}, nil
	case 4:
		r, err1 := hexByte(hex[0:1] + hex[0:1])
		g, err2 := hexByte(hex[1:2] + hex[1:2])
		b, err3 := hexByte(hex[2:3] + hex[2:3])
		a, err4 := hexByte(hex[3:4] + hex[3:4])
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
			return color.NRGBA{}, fmt.Errorf("svg: invalid hex color #%s", hex)
		}
		return color.NRGBA{R: r, G: g, B: b, A: a}, nil
	case 6:
		r, err1 := hexByte(hex[0:2])
		g, err2 := hexByte(hex[2:4])
		b, err3 := hexByte(hex[4:6])
		if err1 != nil || err2 != nil || err3 != nil {
			return color.NRGBA{}, fmt.Errorf("svg: invalid hex color #%s", hex)
		}
		return color.NRGBA{R: r, G: g, B: b, A: 255}, nil
	case 8:
		r, err1 := hexByte(hex[0:2])
		g, err2 := hexByte(hex[2:4])
		b, err3 := hexByte(hex[4:6])
		a, err4 := hexByte(hex[6:8])
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
			return color.NRGBA{}, fmt.Errorf("svg: invalid hex color #%s", hex)
		}
		return color.NRGBA{R: r, G: g, B: b, A: a}, nil
	default:
		return color.NRGBA{}, fmt.Errorf("svg: invalid hex color #%s", hex)
	}
}

func clampByte(v float64) uint8 {
	if !isFinite64(v) || v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(math.Round(v))
}

func parseTransform(s string) (f32.Affine2D, error) {
	acc := f32.AffineId()
	rest := strings.TrimSpace(s)
	for len(rest) > 0 {
		open := strings.IndexByte(rest, '(')
		if open <= 0 {
			return f32.AffineId(), fmt.Errorf("svg: invalid transform %q", s)
		}
		fn := strings.ToLower(strings.TrimSpace(rest[:open]))
		closeIdx := strings.IndexByte(rest[open+1:], ')')
		if closeIdx < 0 {
			return f32.AffineId(), fmt.Errorf("svg: unclosed transform %q", s)
		}
		argsStr := rest[open+1 : open+1+closeIdx]
		vals, err := parseFloatList(argsStr)
		if err != nil {
			return f32.AffineId(), fmt.Errorf("svg: invalid transform args in %q: %w", s, err)
		}
		var m f32.Affine2D
		switch fn {
		case "translate":
			if len(vals) < 1 || len(vals) > 2 {
				return f32.AffineId(), fmt.Errorf("svg: translate expects 1 or 2 args in %q", s)
			}
			tx := float32(vals[0])
			ty := float32(0)
			if len(vals) == 2 {
				ty = float32(vals[1])
			}
			m = f32.AffineId().Offset(f32.Pt(tx, ty))
		case "scale":
			if len(vals) < 1 || len(vals) > 2 {
				return f32.AffineId(), fmt.Errorf("svg: scale expects 1 or 2 args in %q", s)
			}
			sx := float32(vals[0])
			sy := sx
			if len(vals) == 2 {
				sy = float32(vals[1])
			}
			m = f32.AffineId().Scale(f32.Point{}, f32.Pt(sx, sy))
		case "rotate":
			if len(vals) != 1 && len(vals) != 3 {
				return f32.AffineId(), fmt.Errorf("svg: rotate expects 1 or 3 args in %q", s)
			}
			rad := float32(vals[0] * (math.Pi / 180.0))
			orig := f32.Point{}
			if len(vals) == 3 {
				orig = f32.Pt(float32(vals[1]), float32(vals[2]))
			}
			m = f32.AffineId().Rotate(orig, rad)
		case "matrix":
			if len(vals) != 6 {
				return f32.AffineId(), fmt.Errorf("svg: matrix expects 6 args in %q", s)
			}
			// SVG matrix(a,b,c,d,e,f) -> row0=[a,c,e], row1=[b,d,f].
			m = f32.NewAffine2D(
				float32(vals[0]), float32(vals[2]), float32(vals[4]),
				float32(vals[1]), float32(vals[3]), float32(vals[5]),
			)
		default:
			return f32.AffineId(), fmt.Errorf("svg: unsupported transform %q", fn)
		}
		acc = acc.Mul(m)
		rest = strings.TrimLeft(rest[open+1+closeIdx+1:], " \t\r\n,")
	}
	return acc, nil
}

func compileRect(attrs map[string]string) (*CompiledPath, error) {
	x, err := parseLength(attrs["x"])
	if err != nil {
		return nil, err
	}
	y, err := parseLength(attrs["y"])
	if err != nil {
		return nil, err
	}
	w, err := parseLength(attrs["width"])
	if err != nil {
		return nil, err
	}
	h, err := parseLength(attrs["height"])
	if err != nil {
		return nil, err
	}
	if w <= 0 || h <= 0 {
		return nil, nil
	}
	rx, err := parseLength(attrs["rx"])
	if err != nil {
		return nil, err
	}
	ry, err := parseLength(attrs["ry"])
	if err != nil {
		return nil, err
	}
	if attrs["rx"] != "" && attrs["ry"] == "" {
		ry = rx
	} else if attrs["ry"] != "" && attrs["rx"] == "" {
		rx = ry
	}
	if rx < 0 {
		rx = 0
	}
	if ry < 0 {
		ry = 0
	}
	if rx > w*0.5 {
		rx = w * 0.5
	}
	if ry > h*0.5 {
		ry = h * 0.5
	}

	var segs []Segment
	if rx == 0 || ry == 0 {
		segs = []Segment{
			{Kind: SegMoveTo, P0: f32.Pt(x, y)},
			{Kind: SegLineTo, P0: f32.Pt(x+w, y)},
			{Kind: SegLineTo, P0: f32.Pt(x+w, y+h)},
			{Kind: SegLineTo, P0: f32.Pt(x, y+h)},
			{Kind: SegClose},
		}
	} else {
		kx := rx * circleKappa
		ky := ry * circleKappa
		x0, x1, x2, x3 := x, x+rx, x+w-rx, x+w
		y0, y1, y2, y3 := y, y+ry, y+h-ry, y+h
		segs = []Segment{
			{Kind: SegMoveTo, P0: f32.Pt(x1, y0)},
			{Kind: SegLineTo, P0: f32.Pt(x2, y0)},
			{Kind: SegCubeTo, P0: f32.Pt(x2+kx, y0), P1: f32.Pt(x3, y1-ky), P2: f32.Pt(x3, y1)},
			{Kind: SegLineTo, P0: f32.Pt(x3, y2)},
			{Kind: SegCubeTo, P0: f32.Pt(x3, y2+ky), P1: f32.Pt(x2+kx, y3), P2: f32.Pt(x2, y3)},
			{Kind: SegLineTo, P0: f32.Pt(x1, y3)},
			{Kind: SegCubeTo, P0: f32.Pt(x1-kx, y3), P1: f32.Pt(x0, y2+ky), P2: f32.Pt(x0, y2)},
			{Kind: SegLineTo, P0: f32.Pt(x0, y1)},
			{Kind: SegCubeTo, P0: f32.Pt(x0, y1-ky), P1: f32.Pt(x1-kx, y0), P2: f32.Pt(x1, y0)},
			{Kind: SegClose},
		}
	}
	return compileSegments(segs), nil
}

func compileCircle(attrs map[string]string) (*CompiledPath, error) {
	cx, err := parseLength(attrs["cx"])
	if err != nil {
		return nil, err
	}
	cy, err := parseLength(attrs["cy"])
	if err != nil {
		return nil, err
	}
	r, err := parseLength(attrs["r"])
	if err != nil {
		return nil, err
	}
	if r <= 0 {
		return nil, nil
	}
	return compileEllipseGeom(cx, cy, r, r), nil
}

func compileEllipse(attrs map[string]string) (*CompiledPath, error) {
	cx, err := parseLength(attrs["cx"])
	if err != nil {
		return nil, err
	}
	cy, err := parseLength(attrs["cy"])
	if err != nil {
		return nil, err
	}
	rx, err := parseLength(attrs["rx"])
	if err != nil {
		return nil, err
	}
	ry, err := parseLength(attrs["ry"])
	if err != nil {
		return nil, err
	}
	if rx <= 0 || ry <= 0 {
		return nil, nil
	}
	return compileEllipseGeom(cx, cy, rx, ry), nil
}

func compileEllipseGeom(cx, cy, rx, ry float32) *CompiledPath {
	kx := rx * circleKappa
	ky := ry * circleKappa
	segs := []Segment{
		{Kind: SegMoveTo, P0: f32.Pt(cx+rx, cy)},
		{Kind: SegCubeTo, P0: f32.Pt(cx+rx, cy+ky), P1: f32.Pt(cx+kx, cy+ry), P2: f32.Pt(cx, cy+ry)},
		{Kind: SegCubeTo, P0: f32.Pt(cx-kx, cy+ry), P1: f32.Pt(cx-rx, cy+ky), P2: f32.Pt(cx-rx, cy)},
		{Kind: SegCubeTo, P0: f32.Pt(cx-rx, cy-ky), P1: f32.Pt(cx-kx, cy-ry), P2: f32.Pt(cx, cy-ry)},
		{Kind: SegCubeTo, P0: f32.Pt(cx+kx, cy-ry), P1: f32.Pt(cx+rx, cy-ky), P2: f32.Pt(cx+rx, cy)},
		{Kind: SegClose},
	}
	return compileSegments(segs)
}

func compileLine(attrs map[string]string) (*CompiledPath, error) {
	x1, err := parseLength(attrs["x1"])
	if err != nil {
		return nil, err
	}
	y1, err := parseLength(attrs["y1"])
	if err != nil {
		return nil, err
	}
	x2, err := parseLength(attrs["x2"])
	if err != nil {
		return nil, err
	}
	y2, err := parseLength(attrs["y2"])
	if err != nil {
		return nil, err
	}
	if x1 == x2 && y1 == y2 {
		return nil, nil
	}
	segs := []Segment{
		{Kind: SegMoveTo, P0: f32.Pt(x1, y1)},
		{Kind: SegLineTo, P0: f32.Pt(x2, y2)},
	}
	return compileSegments(segs), nil
}

func compilePoly(attrs map[string]string, closed bool) (*CompiledPath, error) {
	ptsStr := strings.TrimSpace(attrs["points"])
	if ptsStr == "" {
		return nil, nil
	}
	vals, err := parseFloatList(ptsStr)
	if err != nil {
		return nil, err
	}
	if len(vals) < 4 || len(vals)%2 != 0 {
		return nil, fmt.Errorf("svg: invalid points list %q", ptsStr)
	}
	segs := make([]Segment, 0, len(vals)/2+1)
	segs = append(segs, Segment{Kind: SegMoveTo, P0: f32.Pt(float32(vals[0]), float32(vals[1]))})
	for i := 2; i < len(vals); i += 2 {
		segs = append(segs, Segment{Kind: SegLineTo, P0: f32.Pt(float32(vals[i]), float32(vals[i+1]))})
	}
	if closed {
		segs = append(segs, Segment{Kind: SegClose})
	}
	return compileSegments(segs), nil
}
