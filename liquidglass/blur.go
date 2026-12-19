// SPDX-License-Identifier: Unlicense OR MIT

package liquidglass

import (
	"image"
	"unsafe"
)

// DualKawaseBlur maintains reusable half-res ping-pong RGBA slabs for
// allocation-free multi-pass Dual-Kawase backdrop blurring.
type DualKawaseBlur struct {
	bufA *image.RGBA
	bufB *image.RGBA
	bufC *image.RGBA
	bcfg blurRowCfg
}

type blurRowCfg struct {
	src      *image.RGBA
	dst      *image.RGBA
	sx0, sy0 int
	dw, dh   int
	offset   int
	vib256   int32
	invA256  int32
	tintR256 int32
	tintG256 int32
	tintB256 int32
	hasVib   bool
}

// BlurRegion downsamples the padded screen-space region around rect from src
// (1/2 resolution) and runs passes iterations of Kawase blur (offsets 1..passes).
// Returns the blurred half-res image and the half-res origin offset so callers
// can map full-res coordinates directly without allocating per frame.
func (b *DualKawaseBlur) BlurRegion(src *image.RGBA, rect image.Rectangle, passes int) (blurred *image.RGBA, originHalf image.Point) {
	if src == nil || src.Bounds().Empty() || passes <= 0 {
		return src, image.Point{}
	}
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw <= 0 || sh <= 0 {
		return src, image.Point{}
	}
	if passes > 4 {
		passes = 4
	}
	// Pad region in full-res pixels so refraction + Kawase taps stay valid.
	pad := 28 + passes*8
	rx0 := max(0, rect.Min.X-sb.Min.X-pad)
	ry0 := max(0, rect.Min.Y-sb.Min.Y-pad)
	rx1 := min(sw, rect.Max.X-sb.Min.X+pad)
	ry1 := min(sh, rect.Max.Y-sb.Min.Y+pad)
	if rx0 >= rx1 || ry0 >= ry1 {
		return src, image.Point{}
	}
	// Align origin to even coordinates so 2x2 downsample maps cleanly.
	rx0 &^= 1
	ry0 &^= 1
	dw := max(1, (rx1-rx0+1)/2)
	dh := max(1, (ry1-ry0+1)/2)

	b.bufA = ensureScratchRGBA(b.bufA, dw, dh)
	b.bufB = ensureScratchRGBA(b.bufB, dw, dh)

	b.bcfg = blurRowCfg{
		src: src,
		dst: b.bufA,
		sx0: sb.Min.X + rx0,
		sy0: sb.Min.Y + ry0,
		dw:  dw,
		dh:  dh,
	}
	dispatchBlurRows(taskDownsample, &b.bcfg, dh, dw*dh >= 32768 && dh >= 32)

	curSrc, curDst := b.bufA, b.bufB
	for pass := 1; pass <= passes; pass++ {
		b.bcfg.src = curSrc
		b.bcfg.dst = curDst
		b.bcfg.offset = pass
		dispatchBlurRows(taskKawase, &b.bcfg, dh, dw*dh >= 32768 && dh >= 32)
		curSrc, curDst = curDst, curSrc
	}
	return curSrc, image.Pt(rx0/2, ry0/2)
}

// prepareTintedHalf applies integer vibrancy + optical tint once at half
// resolution into reusable scratch bufC so the full-resolution flat interior
// only needs a pure SWAR 2x bilinear upsample (0 multiplies, 0 allocs).
func (b *DualKawaseBlur) prepareTintedHalf(src *image.RGBA, vib256, invA256, tintR256, tintG256, tintB256 int32) *image.RGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if w <= 0 || h <= 0 {
		return src
	}
	hasVib := vib256 != 256
	if !hasVib && invA256 == 256 && tintR256 == 0 && tintG256 == 0 && tintB256 == 0 {
		return src
	}
	b.bufC = ensureScratchRGBA(b.bufC, w, h)
	b.bcfg = blurRowCfg{
		src:      src,
		dst:      b.bufC,
		dw:       w,
		dh:       h,
		vib256:   vib256,
		invA256:  invA256,
		tintR256: tintR256,
		tintG256: tintG256,
		tintB256: tintB256,
		hasVib:   hasVib,
	}
	dispatchBlurRows(taskTintHalf, &b.bcfg, h, w*h >= 32768 && h >= 32)
	return b.bufC
}

func ensureScratchRGBA(img *image.RGBA, w, h int) *image.RGBA {
	need := w * h * 4
	if img != nil && cap(img.Pix) >= need {
		img.Pix = img.Pix[:need]
		img.Stride = w * 4
		img.Rect = image.Rect(0, 0, w, h)
		return img
	}
	return image.NewRGBA(image.Rect(0, 0, w, h))
}

func downsampleHalfSubrectRows(c *blurRowCfg, dy0, dy1 int) {
	src, dst := c.src, c.dst
	sx0, sy0, dw := c.sx0, c.sy0, c.dw
	sb := src.Bounds()
	maxX := sb.Max.X - 1
	maxY := sb.Max.Y - 1
	spix := src.Pix
	dpix := dst.Pix
	dstride := dst.Stride

	for dy := dy0; dy < dy1; dy++ {
		y0 := sy0 + dy*2
		y1 := min(y0+1, maxY)
		drow := dpix[dy*dstride : dy*dstride+dw*4]
		d32 := unsafe.Slice((*uint32)(unsafe.Pointer(&drow[0])), dw)

		fullPairs := min(dw, max(0, (sb.Max.X-sx0)/2))
		if y0+1 <= maxY && fullPairs > 0 {
			p0 := unsafe.Pointer(&spix[src.PixOffset(sx0, y0)])
			p1 := unsafe.Pointer(&spix[src.PixOffset(sx0, y1)])
			pD := unsafe.Pointer(&d32[0])
			dx := 0
			if useAVX2 && fullPairs >= 8 {
				nVec := fullPairs &^ 7
				downsampleHalfAVX2((*byte)(pD), (*byte)(p0), (*byte)(p1), nVec)
				dx = nVec
			}
			for ; dx < fullPairs; dx++ {
				off := uintptr(dx) * 8
				q0 := *(*uint64)(unsafe.Add(p0, off))
				q1 := *(*uint64)(unsafe.Add(p1, off))
				rb64 := (q0 & 0x00FF00FF00FF00FF) + (q1 & 0x00FF00FF00FF00FF)
				rb := (((uint32(rb64) + uint32(rb64>>32)) + 0x00020002) >> 2) & 0x00FF00FF
				g64 := ((q0 >> 8) & 0x000000FF000000FF) + ((q1 >> 8) & 0x000000FF000000FF)
				g := (((uint32(g64) + uint32(g64>>32)) + 2) >> 2) << 8
				*(*uint32)(unsafe.Add(pD, uintptr(dx)*4)) = rb | g | 0xFF000000
			}
		} else {
			fullPairs = 0
		}
		for dx := fullPairs; dx < dw; dx++ {
			x0 := min(sx0+dx*2, maxX)
			x1 := min(x0+1, maxX)
			o00 := src.PixOffset(x0, y0)
			o10 := src.PixOffset(x1, y0)
			o01 := src.PixOffset(x0, y1)
			o11 := src.PixOffset(x1, y1)
			r := (uint32(spix[o00]) + uint32(spix[o10]) + uint32(spix[o01]) + uint32(spix[o11]) + 2) >> 2
			g := (uint32(spix[o00+1]) + uint32(spix[o10+1]) + uint32(spix[o01+1]) + uint32(spix[o11+1]) + 2) >> 2
			bl := (uint32(spix[o00+2]) + uint32(spix[o10+2]) + uint32(spix[o01+2]) + uint32(spix[o11+2]) + 2) >> 2
			d32[dx] = r | (g << 8) | (bl << 16) | 0xFF000000
		}
	}
}

func kawasePassU32Rows(c *blurRowCfg, y0, y1 int) {
	src, dst := c.src, c.dst
	offset := c.offset
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if w <= 0 || h <= 0 {
		return
	}
	maxX, maxY := w-1, h-1
	leftEnd := min(offset, w)
	rightStart := max(leftEnd, w-offset)
	offBytes := uintptr(offset) * 4

	spix := src.Pix
	sstride := src.Stride
	dpix := dst.Pix
	dstride := dst.Stride

	for y := y0; y < y1; y++ {
		ym := max(0, y-offset)
		yp := min(maxY, y+offset)
		rC := unsafe.Slice((*uint32)(unsafe.Pointer(&spix[y*sstride])), w)
		rM := unsafe.Slice((*uint32)(unsafe.Pointer(&spix[ym*sstride])), w)
		rP := unsafe.Slice((*uint32)(unsafe.Pointer(&spix[yp*sstride])), w)
		d32 := unsafe.Slice((*uint32)(unsafe.Pointer(&dpix[y*dstride])), w)

		for x := 0; x < leftEnd; x++ {
			d32[x] = kawaseClamped(rC, rM, rP, x, maxX, offset)
		}
		if leftEnd < rightStart {
			pC := unsafe.Pointer(&rC[0])
			pM := unsafe.Pointer(&rM[0])
			pP := unsafe.Pointer(&rP[0])
			pD := unsafe.Pointer(&d32[0])
			const maskRB = uint64(0x00FF00FF00FF00FF)
			const maskG = uint64(0x000000FF000000FF)
			x := leftEnd
			if useAVX2 && rightStart-x >= 8 {
				nVec := (rightStart - x) &^ 7
				off := uintptr(x) * 4
				kawaseRowAVX2(
					(*byte)(unsafe.Add(pD, off)),
					(*byte)(unsafe.Add(pC, off)),
					(*byte)(unsafe.Add(pM, off-offBytes)),
					(*byte)(unsafe.Add(pM, off+offBytes)),
					(*byte)(unsafe.Add(pP, off-offBytes)),
					(*byte)(unsafe.Add(pP, off+offBytes)),
					nVec,
				)
				x += nVec
			}
			for ; x+1 < rightStart; x += 2 {
				off := uintptr(x) * 4
				c0 := *(*uint64)(unsafe.Add(pC, off))
				mm := *(*uint64)(unsafe.Add(pM, off-offBytes))
				mp := *(*uint64)(unsafe.Add(pM, off+offBytes))
				pm := *(*uint64)(unsafe.Add(pP, off-offBytes))
				pp := *(*uint64)(unsafe.Add(pP, off+offBytes))

				rb := (c0&maskRB)*2 + (mm & maskRB) + (mp & maskRB) + (pm & maskRB) + (pp & maskRB)
				g := ((c0>>8)&maskG)*2 + ((mm>>8) & maskG) + ((mp>>8) & maskG) + ((pm>>8) & maskG) + ((pp>>8) & maskG)

				r0 := (((uint32(rb) & 0xFFFF) + 3) * 43691) >> 18
				b0 := (((uint32(rb) >> 16) + 3) * 43691) >> 18
				g0 := ((uint32(g) + 3) * 43691) >> 18
				rbHi := uint32(rb >> 32)
				r1 := (((rbHi & 0xFFFF) + 3) * 43691) >> 18
				b1 := (((rbHi >> 16) + 3) * 43691) >> 18
				g1 := ((uint32(g>>32) + 3) * 43691) >> 18

				px0 := uint64(r0 | (g0 << 8) | (b0 << 16) | 0xFF000000)
				px1 := uint64(r1 | (g1 << 8) | (b1 << 16) | 0xFF000000)
				*(*uint64)(unsafe.Add(pD, off)) = px0 | (px1 << 32)
			}
			for ; x < rightStart; x++ {
				off := uintptr(x) * 4
				c0 := *(*uint32)(unsafe.Add(pC, off))
				mm := *(*uint32)(unsafe.Add(pM, off-offBytes))
				mp := *(*uint32)(unsafe.Add(pM, off+offBytes))
				pm := *(*uint32)(unsafe.Add(pP, off-offBytes))
				pp := *(*uint32)(unsafe.Add(pP, off+offBytes))

				rb := (c0&0x00FF00FF)*2 + (mm & 0x00FF00FF) + (mp & 0x00FF00FF) + (pm & 0x00FF00FF) + (pp & 0x00FF00FF)
				rOut := (((rb & 0xFFFF) + 3) * 43691) >> 18
				bOut := (((rb >> 16) + 3) * 43691) >> 18
				gSum := ((c0>>8)&0xFF)*2 + ((mm>>8) & 0xFF) + ((mp>>8) & 0xFF) + ((pm>>8) & 0xFF) + ((pp>>8) & 0xFF)
				gOut := ((gSum + 3) * 43691) >> 18
				*(*uint32)(unsafe.Add(pD, off)) = rOut | (gOut << 8) | (bOut << 16) | 0xFF000000
			}
		}
		for x := rightStart; x < w; x++ {
			d32[x] = kawaseClamped(rC, rM, rP, x, maxX, offset)
		}
	}
}

func tintHalfRows(c *blurRowCfg, y0, y1 int) {
	w := c.dw
	spix := c.src.Pix
	sstride := c.src.Stride
	dpix := c.dst.Pix
	dstride := c.dst.Stride
	invA256 := c.invA256
	tintR256, tintG256, tintB256 := c.tintR256, c.tintG256, c.tintB256

	if c.hasVib {
		// Pre-fold vibrancy * invA so each pixel does half the multiplies and 1 clamp.
		c1 := (c.vib256 * invA256) >> 8
		c0 := ((256 - c.vib256) * invA256) >> 8
		c0_64 := c0 >> 2
		c1_64 := c1 >> 2
		tR_64 := tintR256 >> 2
		tG_64 := tintG256 >> 2
		tB_64 := tintB256 >> 2
		for y := y0; y < y1; y++ {
			pS := unsafe.Pointer(&spix[y*sstride])
			pD := unsafe.Pointer(&dpix[y*dstride])
			x := 0
			if useAVX2 && w >= 4 {
				nVec := w &^ 3
				tintRowAVX2((*byte)(pD), (*byte)(pS), nVec, c0_64, c1_64, tR_64, tG_64, tB_64)
				x = nVec
			}
			for ; x < w; x++ {
				off := uintptr(x) * 4
				px := *(*uint32)(unsafe.Add(pS, off))
				r := int32(px & 0xFF)
				g := int32((px >> 8) & 0xFF)
				bl := int32((px >> 16) & 0xFF)
				luma := (54*r + 183*g + 19*bl) >> 8
				lc0 := luma*c0 + 128
				r = (lc0 + r*c1 + tintR256) >> 8
				g = (lc0 + g*c1 + tintG256) >> 8
				bl = (lc0 + bl*c1 + tintB256) >> 8
				if uint32(r) > 255 {
					r = clampByteI32(r)
				}
				if uint32(g) > 255 {
					g = clampByteI32(g)
				}
				if uint32(bl) > 255 {
					bl = clampByteI32(bl)
				}
				*(*uint32)(unsafe.Add(pD, off)) = uint32(r) | (uint32(g) << 8) | (uint32(bl) << 16) | 0xFF000000
			}
		}
		return
	}

	for y := y0; y < y1; y++ {
		pS := unsafe.Pointer(&spix[y*sstride])
		pD := unsafe.Pointer(&dpix[y*dstride])
		for x := 0; x < w; x++ {
			off := uintptr(x) * 4
			px := *(*uint32)(unsafe.Add(pS, off))
			r := (int32(px&0xFF)*invA256 + tintR256 + 128) >> 8
			g := (int32((px>>8)&0xFF)*invA256 + tintG256 + 128) >> 8
			bl := (int32((px>>16)&0xFF)*invA256 + tintB256 + 128) >> 8
			*(*uint32)(unsafe.Add(pD, off)) = uint32(r) | (uint32(g) << 8) | (uint32(bl) << 16) | 0xFF000000
		}
	}
}

func kawaseClamped(rC, rM, rP []uint32, x, maxX, offset int) uint32 {
	xm := max(0, x-offset)
	xp := min(maxX, x+offset)
	c := rC[x]
	mm := rM[xm]
	mp := rM[xp]
	pm := rP[xm]
	pp := rP[xp]
	rb := (c&0x00FF00FF)*2 + (mm & 0x00FF00FF) + (mp & 0x00FF00FF) + (pm & 0x00FF00FF) + (pp & 0x00FF00FF)
	rOut := (((rb & 0xFFFF) + 3) * 43691) >> 18
	bOut := (((rb >> 16) + 3) * 43691) >> 18
	gSum := ((c>>8)&0xFF)*2 + ((mm>>8) & 0xFF) + ((mp>>8) & 0xFF) + ((pm>>8) & 0xFF) + ((pp>>8) & 0xFF)
	gOut := ((gSum + 3) * 43691) >> 18
	return rOut | (gOut << 8) | (bOut << 16) | 0xFF000000
}
