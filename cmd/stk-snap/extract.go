// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/binary"
	"image"
	"math"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/internal/ops"
	"github.com/NullPunktsystems/santokki/op"
)

// GlassElement describes a <glass>, <overlay>, or <modal> surface discovered
// by walking the recorded op.Ops stream.
type GlassElement struct {
	Index      int             `json:"index"`
	Rect       image.Rectangle `json:"rect"`
	CropRect   image.Rectangle `json:"crop_rect"`
	BlurPasses uint8           `json:"blur_passes"`
	Theme      uint8           `json:"theme"`
}

// ExtractGlassElements walks the recorded op.Ops stream using Santokki's
// internal ops.Reader, tracks the exact f32.Affine2D transform stack, and
// returns the screen-space bounding boxes of every LiquidGlass element painted.
func ExtractGlassElements(frame *op.Ops, viewport image.Rectangle) []GlassElement {
	if frame == nil || viewport.Empty() {
		return nil
	}
	var r ops.Reader
	r.Reset(&frame.Internal)

	t := f32.AffineId()
	var transStack []f32.Affine2D

	var pending bool
	var lgSize image.Point
	var lgBlur uint8
	var lgTheme uint8

	seen := make(map[image.Rectangle]struct{})
	var out []GlassElement

	for encOp, ok := r.Decode(); ok; encOp, ok = r.Decode() {
		if len(encOp.Data) == 0 {
			continue
		}
		switch ops.OpType(encOp.Data[0]) {
		case ops.TypeTransform:
			dop, push := ops.DecodeTransform(encOp.Data)
			if push {
				transStack = append(transStack, t)
			}
			if t == f32.AffineId() {
				t = dop
			} else {
				t = t.Mul(dop)
			}
		case ops.TypePopTransform:
			if n := len(transStack); n > 0 {
				t = transStack[n-1]
				transStack = transStack[:n-1]
			}
		case ops.TypeColor, ops.TypeLinearGradient, ops.TypeImage, ops.TypeExternalImage:
			pending = false
		case ops.TypeLiquidGlass:
			if len(encOp.Data) >= ops.TypeLiquidGlassLen {
				bo := binary.LittleEndian
				lgBlur = encOp.Data[1]
				lgTheme = encOp.Data[2]
				sx := int(int32(bo.Uint32(encOp.Data[12:16])))
				sy := int(int32(bo.Uint32(encOp.Data[16:20])))
				lgSize = image.Pt(sx, sy)
				pending = sx > 0 && sy > 0
			}
		case ops.TypePaint:
			if !pending {
				continue
			}
			p0 := t.Transform(f32.Pt(0, 0))
			p1 := t.Transform(f32.Pt(float32(lgSize.X), float32(lgSize.Y)))
			minX := int(math.Floor(float64(min(p0.X, p1.X))))
			minY := int(math.Floor(float64(min(p0.Y, p1.Y))))
			maxX := int(math.Ceil(float64(max(p0.X, p1.X))))
			maxY := int(math.Ceil(float64(max(p0.Y, p1.Y))))
			rect := image.Rect(minX, minY, maxX, maxY).Intersect(viewport)
			if rect.Dx() < 4 || rect.Dy() < 4 {
				continue
			}
			if _, dup := seen[rect]; dup {
				continue
			}
			seen[rect] = struct{}{}
			out = append(out, GlassElement{
				Index:      len(out),
				Rect:       rect,
				BlurPasses: lgBlur,
				Theme:      lgTheme,
			})
		}
	}
	return out
}

// CropAndScale2x extracts rect expanded by margin pixels (clamped to src bounds)
// and returns a crisp 2x integer pixel-doubled RGBA image.
func CropAndScale2x(src *image.RGBA, rect image.Rectangle, margin int) (*image.RGBA, image.Rectangle) {
	return CropAndScaleNx(src, rect, margin, 2)
}

// CropAndScaleNx extracts rect expanded by margin pixels (clamped to src bounds)
// and returns a crisp nearest-neighbor integer-scaled RGBA image at factor scale
// (e.g. 2x for panels, 4x for pills/capsules with h <= 80px) so 1px hairlines,
// concentric margins, and specular rims are unmistakable on inspection.
func CropAndScaleNx(src *image.RGBA, rect image.Rectangle, margin, scale int) (*image.RGBA, image.Rectangle) {
	if scale < 1 {
		scale = 1
	}
	if src == nil {
		return image.NewRGBA(image.Rect(0, 0, scale, scale)), image.Rectangle{}
	}
	b := src.Bounds()
	crop := image.Rect(
		rect.Min.X-margin,
		rect.Min.Y-margin,
		rect.Max.X+margin,
		rect.Max.Y+margin,
	).Intersect(b)
	if crop.Empty() {
		return image.NewRGBA(image.Rect(0, 0, scale, scale)), crop
	}
	cw, ch := crop.Dx(), crop.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, cw*scale, ch*scale))
	for y := range ch {
		sy := crop.Min.Y + y
		srcRow := sy * src.Stride
		for x := range cw {
			sx := crop.Min.X + x
			so := srcRow + sx*4
			r, g, bl, a := src.Pix[so], src.Pix[so+1], src.Pix[so+2], src.Pix[so+3]
			for dy := range scale {
				dstRow := (y*scale + dy) * dst.Stride
				for dx := range scale {
					do := dstRow + (x*scale+dx)*4
					dst.Pix[do+0] = r
					dst.Pix[do+1] = g
					dst.Pix[do+2] = bl
					dst.Pix[do+3] = a
				}
			}
		}
	}
	return dst, crop
}
