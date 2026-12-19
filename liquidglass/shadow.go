// SPDX-License-Identifier: Unlicense OR MIT

package liquidglass

import (
	"image"
	"math"
)

// DrawDropShadow composites a soft, elevated SDF-based drop shadow beneath a
// floating Liquid Glass surface onto dst so glass pills, toolbars, and modals
// visually lift above the underlying scene.
func DrawDropShadow(dst *image.RGBA, origin, sz image.Point, radius, squircleN float32, offsetY int, blurPx, maxAlpha float32) {
	if dst == nil || sz.X <= 0 || sz.Y <= 0 || maxAlpha <= 0 || blurPx <= 0 {
		return
	}
	pad := int(math.Ceil(float64(blurPx * 2.2)))
	b := dst.Bounds()
	x0 := max(b.Min.X, origin.X-pad)
	x1 := min(b.Max.X, origin.X+sz.X+pad)
	y0 := max(b.Min.Y, origin.Y+offsetY-pad)
	y1 := min(b.Max.Y, origin.Y+offsetY+sz.Y+pad)
	if x0 >= x1 || y0 >= y1 {
		return
	}

	fw, fh := float32(sz.X), float32(sz.Y)
	r := clamp32(radius, 0, min(fw, fh)*0.5)
	sq := clamp32(squircleN, 2.0, 6.0)
	invBlur := 1.0 / blurPx
	pix := dst.Pix
	stride := dst.Stride

	for y := y0; y < y1; y++ {
		ly := float32(y - (origin.Y + offsetY))
		rowOff := (y - b.Min.Y) * stride
		for x := x0; x < x1; x++ {
			lx := float32(x - origin.X)
			sd, _, _ := EvalSDF(lx, ly, fw, fh, r, sq)
			var a float32
			if sd <= 0 {
				a = maxAlpha
			} else {
				t := sd * invBlur
				if t >= 2.5 {
					continue
				}
				a = maxAlpha * float32(math.Exp(float64(-1.45*t*t)))
			}
			if a <= 0.002 {
				continue
			}
			invA := 1.0 - a
			off := rowOff + (x-b.Min.X)*4
			pix[off] = uint8(float32(pix[off])*invA + 0.5)
			pix[off+1] = uint8(float32(pix[off+1])*invA + 0.5)
			pix[off+2] = uint8(float32(pix[off+2])*invA + 0.5)
		}
	}
}
