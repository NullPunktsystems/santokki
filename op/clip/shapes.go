// SPDX-License-Identifier: Unlicense OR MIT

package clip

import (
	"encoding/binary"
	"hash/maphash"
	"image"
	"math"
	"sync/atomic"

	"github.com/NullPunktsystems/santokki/f32"
	f32internal "github.com/NullPunktsystems/santokki/internal/f32"
	"github.com/NullPunktsystems/santokki/internal/ops"
	"github.com/NullPunktsystems/santokki/internal/scene"
	"github.com/NullPunktsystems/santokki/op"
)

type rrectCacheEntry struct {
	key      RRect
	raw      []byte // complete TypeAux payload (ops.TypeAux + encoded segments)
	hash     uint64
	segCount int
}

const rrectCacheMask = 255

var rrectPathCache [rrectCacheMask + 1]atomic.Pointer[rrectCacheEntry]

func rrectCacheSlot(rr RRect) uint32 {
	// Fast multiplicative mix of RRect geometry fields.
	h := uint64(uint32(rr.Rect.Min.X))
	h = h*0x9e3779b97f4a7c15 ^ uint64(uint32(rr.Rect.Min.Y))
	h = h*0x9e3779b97f4a7c15 ^ uint64(uint32(rr.Rect.Max.X))
	h = h*0x9e3779b97f4a7c15 ^ uint64(uint32(rr.Rect.Max.Y))
	h = h*0x9e3779b97f4a7c15 ^ (uint64(uint32(rr.SE))<<32 | uint64(uint32(rr.SW)))
	h = h*0x9e3779b97f4a7c15 ^ (uint64(uint32(rr.NW))<<32 | uint64(uint32(rr.NE)))
	h ^= h >> 33
	return uint32(h) & rrectCacheMask
}

// Rect represents the clip area of a pixel-aligned rectangle.
type Rect image.Rectangle

// Op returns the op for the rectangle.
func (r Rect) Op() Op {
	return Op{
		outline: true,
		path:    r.Path(),
	}
}

// Push the clip operation on the clip stack.
func (r Rect) Push(o *op.Ops) Stack {
	id, macroID := ops.PushOp(&o.Internal, ops.ClipStack)
	data := ops.WriteRaw(&o.Internal, ops.TypeClipLen)
	bo := binary.LittleEndian
	data[0] = byte(ops.TypeClip)
	bo.PutUint32(data[1:], uint32(r.Min.X))
	bo.PutUint32(data[5:], uint32(r.Min.Y))
	bo.PutUint32(data[9:], uint32(r.Max.X))
	bo.PutUint32(data[13:], uint32(r.Max.Y))
	data[17] = 1
	data[18] = byte(ops.Rect)
	return Stack{ops: &o.Internal, id: id, macroID: macroID}
}

// Path returns the PathSpec for the rectangle.
func (r Rect) Path() PathSpec {
	return PathSpec{
		shape:  ops.Rect,
		bounds: image.Rectangle(r),
	}
}

// UniformRRect returns an RRect with all corner radii set to the
// provided radius.
func UniformRRect(rect image.Rectangle, radius int) RRect {
	return RRect{
		Rect: rect,
		SE:   radius,
		SW:   radius,
		NE:   radius,
		NW:   radius,
	}
}

// RRect represents the clip area of a rectangle with rounded
// corners.
//
// Specify a square with corner radii equal to half the square size to
// construct a circular clip area.
type RRect struct {
	Rect image.Rectangle
	// The corner radii.
	SE, SW, NW, NE int
}

// Op returns the op for the rounded rectangle.
// Non-positive radii are clamped to 0 and use the fast Rect path.
func (rr RRect) Op(ops *op.Ops) Op {
	if rr.SE <= 0 && rr.SW <= 0 && rr.NW <= 0 && rr.NE <= 0 {
		return Rect(rr.Rect).Op()
	}
	if rr.SE < 0 {
		rr.SE = 0
	}
	if rr.SW < 0 {
		rr.SW = 0
	}
	if rr.NW < 0 {
		rr.NW = 0
	}
	if rr.NE < 0 {
		rr.NE = 0
	}
	return Outline{Path: rr.Path(ops)}.Op()
}

// Push the rectangle clip on the clip stack.
func (rr RRect) Push(o *op.Ops) Stack {
	if rr.SE <= 0 && rr.SW <= 0 && rr.NW <= 0 && rr.NE <= 0 {
		return Rect(rr.Rect).Push(o)
	}
	return rr.Op(o).Push(o)
}

// Path returns the PathSpec for the rounded rectangle.
func (rr RRect) Path(o *op.Ops) PathSpec {
	// https://pomax.github.io/bezierinfo/#circles_cubic.
	const q = 4 * (math.Sqrt2 - 1) / 3
	const iq = 1 - q

	dx := rr.Rect.Max.X - rr.Rect.Min.X
	dy := rr.Rect.Max.Y - rr.Rect.Min.Y
	if dx >= 0 && dy >= 0 &&
		rr.SE >= 0 && rr.SW >= 0 && rr.NW >= 0 && rr.NE >= 0 &&
		rr.NW+rr.NE <= dx && rr.SW+rr.SE <= dx &&
		rr.NW+rr.SW <= dy && rr.NE+rr.SE <= dy {
		return rr.pathFast(o, iq)
	}

	var p Path
	p.Begin(o)

	se, sw, nw, ne := float32(rr.SE), float32(rr.SW), float32(rr.NW), float32(rr.NE)
	rrf := f32internal.FRect(rr.Rect)
	w, n, e, s := rrf.Min.X, rrf.Min.Y, rrf.Max.X, rrf.Max.Y

	p.MoveTo(f32.Point{X: w + nw, Y: n})
	p.LineTo(f32.Point{X: e - ne, Y: n}) // N
	p.CubeTo(                            // NE
		f32.Point{X: e - ne*iq, Y: n},
		f32.Point{X: e, Y: n + ne*iq},
		f32.Point{X: e, Y: n + ne})
	p.LineTo(f32.Point{X: e, Y: s - se}) // E
	p.CubeTo(                            // SE
		f32.Point{X: e, Y: s - se*iq},
		f32.Point{X: e - se*iq, Y: s},
		f32.Point{X: e - se, Y: s})
	p.LineTo(f32.Point{X: w + sw, Y: s}) // S
	p.CubeTo(                            // SW
		f32.Point{X: w + sw*iq, Y: s},
		f32.Point{X: w, Y: s - sw*iq},
		f32.Point{X: w, Y: s - sw})
	p.LineTo(f32.Point{X: w, Y: n + nw}) // W
	p.CubeTo(                            // NW
		f32.Point{X: w, Y: n + nw*iq},
		f32.Point{X: w + nw*iq, Y: n},
		f32.Point{X: w + nw, Y: n})

	return p.End()
}

func (rr RRect) pathFast(o *op.Ops, iq float32) PathSpec {
	slot := rrectCacheSlot(rr)
	if entry := rrectPathCache[slot].Load(); entry != nil && entry.key == rr {
		macro := op.Record(o)
		ops.BeginMulti(&o.Internal)
		data := ops.WriteMultiRaw(&o.Internal, len(entry.raw))
		copy(data, entry.raw)
		c := macro.Stop()
		ops.EndMulti(&o.Internal)
		if entry.segCount == 0 {
			return PathSpec{
				spec: c,
				hash: entry.hash,
			}
		}
		return PathSpec{
			spec:        c,
			hasSegments: true,
			bounds:      rr.Rect,
			hash:        entry.hash,
		}
	}

	se, sw, nw, ne := float32(rr.SE), float32(rr.SW), float32(rr.NW), float32(rr.NE)
	w, n, e, s := float32(rr.Rect.Min.X), float32(rr.Rect.Min.Y), float32(rr.Rect.Max.X), float32(rr.Rect.Max.Y)

	// Count emitted segments up front so we do one contiguous WriteMultiRaw.
	hasN := w+nw != e-ne
	hasNE := ne > 0
	hasE := n+ne != s-se
	hasSE := se > 0
	hasS := e-se != w+sw
	hasSW := sw > 0
	hasW := s-sw != n+nw
	hasNW := nw > 0

	segCount := 0
	if hasN {
		segCount++
	}
	if hasNE {
		segCount++
	}
	if hasE {
		segCount++
	}
	if hasSE {
		segCount++
	}
	if hasS {
		segCount++
	}
	if hasSW {
		segCount++
	}
	if hasW {
		segCount++
	}
	if hasNW {
		segCount++
	}

	const elemSize = scene.CommandSize + 4
	macro := op.Record(o)
	ops.BeginMulti(&o.Internal)
	data := ops.WriteMultiRaw(&o.Internal, ops.TypeAuxLen+segCount*elemSize)
	data[0] = byte(ops.TypeAux)

	if segCount == 0 {
		hash := maphash.Bytes(pathSeed, nil)
		raw := make([]byte, len(data))
		copy(raw, data)
		rrectPathCache[slot].Store(&rrectCacheEntry{
			key:      rr,
			raw:      raw,
			hash:     hash,
			segCount: 0,
		})
		c := macro.Stop()
		ops.EndMulti(&o.Internal)
		return PathSpec{
			spec: c,
			hash: hash,
		}
	}

	const contour uint32 = 2
	bo := binary.LittleEndian
	off := ops.TypeAuxLen

	if hasN {
		bo.PutUint32(data[off:], contour)
		ops.EncodeCommand(data[off+4:], scene.Line(f32.Pt(w+nw, n), f32.Pt(e-ne, n)))
		off += elemSize
	}
	if hasNE {
		bo.PutUint32(data[off:], contour)
		ops.EncodeCommand(data[off+4:], scene.Cubic(
			f32.Pt(e-ne, n),
			f32.Pt(e-ne*iq, n),
			f32.Pt(e, n+ne*iq),
			f32.Pt(e, n+ne),
		))
		off += elemSize
	}
	if hasE {
		bo.PutUint32(data[off:], contour)
		ops.EncodeCommand(data[off+4:], scene.Line(f32.Pt(e, n+ne), f32.Pt(e, s-se)))
		off += elemSize
	}
	if hasSE {
		bo.PutUint32(data[off:], contour)
		ops.EncodeCommand(data[off+4:], scene.Cubic(
			f32.Pt(e, s-se),
			f32.Pt(e, s-se*iq),
			f32.Pt(e-se*iq, s),
			f32.Pt(e-se, s),
		))
		off += elemSize
	}
	if hasS {
		bo.PutUint32(data[off:], contour)
		ops.EncodeCommand(data[off+4:], scene.Line(f32.Pt(e-se, s), f32.Pt(w+sw, s)))
		off += elemSize
	}
	if hasSW {
		bo.PutUint32(data[off:], contour)
		ops.EncodeCommand(data[off+4:], scene.Cubic(
			f32.Pt(w+sw, s),
			f32.Pt(w+sw*iq, s),
			f32.Pt(w, s-sw*iq),
			f32.Pt(w, s-sw),
		))
		off += elemSize
	}
	if hasW {
		bo.PutUint32(data[off:], contour)
		ops.EncodeCommand(data[off+4:], scene.Line(f32.Pt(w, s-sw), f32.Pt(w, n+nw)))
		off += elemSize
	}
	if hasNW {
		bo.PutUint32(data[off:], contour)
		ops.EncodeCommand(data[off+4:], scene.Cubic(
			f32.Pt(w, n+nw),
			f32.Pt(w, n+nw*iq),
			f32.Pt(w+nw*iq, n),
			f32.Pt(w+nw, n),
		))
	}

	hash := maphash.Bytes(pathSeed, data[ops.TypeAuxLen:])
	raw := make([]byte, len(data))
	copy(raw, data)
	rrectPathCache[slot].Store(&rrectCacheEntry{
		key:      rr,
		raw:      raw,
		hash:     hash,
		segCount: segCount,
	})
	c := macro.Stop()
	ops.EndMulti(&o.Internal)
	return PathSpec{
		spec:        c,
		hasSegments: true,
		bounds:      rr.Rect,
		hash:        hash,
	}
}

// Ellipse represents the largest axis-aligned ellipse that
// is contained in its bounds.
type Ellipse image.Rectangle

// Op returns the op for the filled ellipse.
func (e Ellipse) Op(ops *op.Ops) Op {
	return Outline{Path: e.Path(ops)}.Op()
}

// Push the filled ellipse clip op on the clip stack.
func (e Ellipse) Push(ops *op.Ops) Stack {
	return e.Op(ops).Push(ops)
}

// Path constructs a path for the ellipse using a single contiguous op write.
func (e Ellipse) Path(o *op.Ops) PathSpec {
	bounds := image.Rectangle(e)
	if bounds.Dx() == 0 || bounds.Dy() == 0 {
		return PathSpec{shape: ops.Rect}
	}

	bf := f32internal.FRect(bounds)
	center := bf.Max.Add(bf.Min).Mul(.5)
	diam := bf.Dx()
	r := diam * .5
	// Model the ellipse as a circle scaled in the Y direction.
	scale := bf.Dy() / diam

	// https://pomax.github.io/bezierinfo/#circles_cubic.
	const q = 4 * (math.Sqrt2 - 1) / 3
	curve := r * q
	ry := r * scale
	cy := curve * scale

	top := f32.Point{X: center.X, Y: center.Y - ry}
	right := f32.Point{X: center.X + r, Y: center.Y}
	bottom := f32.Point{X: center.X, Y: center.Y + ry}
	left := f32.Point{X: center.X - r, Y: center.Y}

	const elemSize = scene.CommandSize + 4
	const contour uint32 = 2
	macro := op.Record(o)
	ops.BeginMulti(&o.Internal)
	data := ops.WriteMultiRaw(&o.Internal, ops.TypeAuxLen+4*elemSize)
	data[0] = byte(ops.TypeAux)

	bo := binary.LittleEndian
	off := ops.TypeAuxLen

	bo.PutUint32(data[off:], contour)
	ops.EncodeCommand(data[off+4:], scene.Cubic(
		top,
		f32.Point{X: center.X + curve, Y: center.Y - ry},
		f32.Point{X: center.X + r, Y: center.Y - cy},
		right,
	))
	off += elemSize

	bo.PutUint32(data[off:], contour)
	ops.EncodeCommand(data[off+4:], scene.Cubic(
		right,
		f32.Point{X: center.X + r, Y: center.Y + cy},
		f32.Point{X: center.X + curve, Y: center.Y + ry},
		bottom,
	))
	off += elemSize

	bo.PutUint32(data[off:], contour)
	ops.EncodeCommand(data[off+4:], scene.Cubic(
		bottom,
		f32.Point{X: center.X - curve, Y: center.Y + ry},
		f32.Point{X: center.X - r, Y: center.Y + cy},
		left,
	))
	off += elemSize

	bo.PutUint32(data[off:], contour)
	ops.EncodeCommand(data[off+4:], scene.Cubic(
		left,
		f32.Point{X: center.X - r, Y: center.Y - cy},
		f32.Point{X: center.X - curve, Y: center.Y - ry},
		top,
	))

	hash := maphash.Bytes(pathSeed, data[ops.TypeAuxLen:])
	c := macro.Stop()
	ops.EndMulti(&o.Internal)
	return PathSpec{
		spec:        c,
		hasSegments: true,
		bounds:      bounds.Canon(),
		shape:       ops.Ellipse,
		hash:        hash,
	}
}
