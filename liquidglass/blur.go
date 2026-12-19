// SPDX-License-Identifier: Unlicense OR MIT

package liquidglass

import (
	"image"
	"unsafe"
)

// DualKawaseBlur maintains reusable half-res and quarter-res ping-pong RGBA
// slabs for allocation-free multi-pass Dual-Kawase backdrop blurring.
type DualKawaseBlur struct {
	bufHalf    *image.RGBA
	bufQuarter *image.RGBA
	bufA       *image.RGBA
	bufB       *image.RGBA
	bufC       *image.RGBA
	bcfg       blurRowCfg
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
	if passes > 6 {
		passes = 6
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

// BlurRegionQuarter downsamples the padded screen-space region around rect from
// src to 1/4 resolution (2x AVX2 downsample stages) and runs passes iterations
// of Kawase blur at 1/4 resolution. This yields a lush, wide optical blur at
// 4x higher throughput (1/16th pixel count) with 0 per-frame allocations.
func (b *DualKawaseBlur) BlurRegionQuarter(src *image.RGBA, rect image.Rectangle, passes int) (blurred *image.RGBA, originQuarter image.Point) {
	if src == nil || src.Bounds().Empty() || passes <= 0 {
		return src, image.Point{}
	}
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw <= 0 || sh <= 0 {
		return src, image.Point{}
	}
	if passes > 6 {
		passes = 6
	}
	pad := 36 + passes*12
	rx0 := max(0, rect.Min.X-sb.Min.X-pad)
	ry0 := max(0, rect.Min.Y-sb.Min.Y-pad)
	rx1 := min(sw, rect.Max.X-sb.Min.X+pad)
	ry1 := min(sh, rect.Max.Y-sb.Min.Y+pad)
	if rx0 >= rx1 || ry0 >= ry1 {
		return src, image.Point{}
	}
	// Align origin to multiple of 4 so fused 4x4 downsampling maps cleanly.
	rx0 &^= 3
	ry0 &^= 3
	hw := max(1, (rx1-rx0+1)/2)
	hh := max(1, (ry1-ry0+1)/2)
	qw := max(1, (hw+1)/2)
	qh := max(1, (hh+1)/2)

	// For 1080p/4K/8K regions (>= 1920*1080 full-res pixels), downsample directly
	// full -> 1/4 in a single fused AVX2 pass (zero intermediate 1/2 buffer!),
	// then 1/4 -> 1/8, run Kawase at 1/8, and parallel AVX2 upsample 1/8 -> 1/4.
	if (rx1-rx0)*(ry1-ry0) >= 1920*1080 && qw >= 16 && qh >= 16 {
		ew := max(1, (qw+1)/2)
		eh := max(1, (qh+1)/2)
		b.bufQuarter = ensureScratchRGBA(b.bufQuarter, qw, qh)
		b.bufA = ensureScratchRGBA(b.bufA, ew, eh)
		b.bufB = ensureScratchRGBA(b.bufB, ew, eh)

		// Stage 1: direct fused full -> 1/4 into bufQuarter (eliminates bufHalf!).
		b.bcfg = blurRowCfg{
			src: src,
			dst: b.bufQuarter,
			sx0: sb.Min.X + rx0,
			sy0: sb.Min.Y + ry0,
			dw:  qw,
			dh:  qh,
		}
		dispatchBlurRows(taskDownsampleQuarter, &b.bcfg, qh, qw*qh >= 8192 && qh >= 16)

		// Stage 2: 1/4 -> 1/8 into bufA.
		b.bcfg = blurRowCfg{src: b.bufQuarter, dst: b.bufA, dw: ew, dh: eh}
		dispatchBlurRows(taskDownsample, &b.bcfg, eh, ew*eh >= 16384 && eh >= 16)

		curSrc, curDst := b.bufA, b.bufB
		for pass := 1; pass <= passes; pass++ {
			b.bcfg.src = curSrc
			b.bcfg.dst = curDst
			b.bcfg.offset = pass
			dispatchBlurRows(taskKawase, &b.bcfg, eh, ew*eh >= 16384 && eh >= 16)
			curSrc, curDst = curDst, curSrc
		}
		// Parallel AVX2 upsample 1/8 -> 1/4 into bufQuarter.
		b.bcfg = blurRowCfg{src: curSrc, dst: b.bufQuarter, dw: qw, dh: qh}
		dispatchBlurRows(taskUpsample2x, &b.bcfg, qh, qw*qh >= 16384 && qh >= 16)
		return b.bufQuarter, image.Pt(rx0/4, ry0/4)
	}

	b.bufA = ensureScratchRGBA(b.bufA, qw, qh)
	b.bufB = ensureScratchRGBA(b.bufB, qw, qh)

	// Single-pass fused full -> 1/4 AVX2 downsample (eliminates bufHalf!).
	b.bcfg = blurRowCfg{
		src: src,
		dst: b.bufA,
		sx0: sb.Min.X + rx0,
		sy0: sb.Min.Y + ry0,
		dw:  qw,
		dh:  qh,
	}
	dispatchBlurRows(taskDownsampleQuarter, &b.bcfg, qh, qw*qh >= 8192 && qh >= 16)

	curSrc, curDst := b.bufA, b.bufB
	for pass := 1; pass <= passes; pass++ {
		b.bcfg.src = curSrc
		b.bcfg.dst = curDst
		b.bcfg.offset = pass
		dispatchBlurRows(taskKawase, &b.bcfg, qh, qw*qh >= 16384 && qh >= 16)
		curSrc, curDst = curDst, curSrc
	}
	return curSrc, image.Pt(rx0/4, ry0/4)
}

// downsampleQuarterSubrectRows performs direct fused 4x4 downsampling (full -> 1/4)
// across rows [dy0, dy1) with exact AVX2 / scalar bit parity.
func downsampleQuarterSubrectRows(c *blurRowCfg, dy0, dy1 int) {
	src, dst := c.src, c.dst
	sx0, sy0, dw := c.sx0, c.sy0, c.dw
	sb := src.Bounds()
	maxX := sb.Max.X - 1
	maxY := sb.Max.Y - 1
	spix := src.Pix
	dpix := dst.Pix
	dstride := dst.Stride

	fullQuads := min(dw, max(0, (sb.Max.X-sx0)/4))
	for dy := dy0; dy < dy1; dy++ {
		y0 := sy0 + dy*4
		y2 := min(y0+2, maxY)
		drow := dpix[dy*dstride : dy*dstride+dw*4]
		d32 := unsafe.Slice((*uint32)(unsafe.Pointer(&drow[0])), dw)

		dx := 0
		if fullQuads > 0 {
			p0 := unsafe.Pointer(&spix[src.PixOffset(sx0, y0)])
			p2 := unsafe.Pointer(&spix[src.PixOffset(sx0, y2)])
			if useAVX512 && fullQuads >= 16 {
				nVec := fullQuads &^ 15
				downsampleQuarterAVX512((*byte)(unsafe.Pointer(&d32[0])), (*byte)(p0), (*byte)(p2), nVec)
				dx = nVec
			}
			if useAVX2 && fullQuads-dx >= 8 {
				nVec := (fullQuads - dx) &^ 7
				downsampleQuarterAVX2((*byte)(unsafe.Pointer(&d32[dx])), (*byte)(unsafe.Add(p0, uintptr(dx)*16)), (*byte)(unsafe.Add(p2, uintptr(dx)*16)), nVec)
				dx += nVec
			}
			for ; dx < fullQuads; dx++ {
				off := uintptr(dx * 16)
				v0 := avgSWARUp(*(*uint32)(unsafe.Add(p0, off)), *(*uint32)(unsafe.Add(p2, off)))
				v1 := avgSWARUp(*(*uint32)(unsafe.Add(p0, off+4)), *(*uint32)(unsafe.Add(p2, off+4)))
				v2 := avgSWARUp(*(*uint32)(unsafe.Add(p0, off+8)), *(*uint32)(unsafe.Add(p2, off+8)))
				v3 := avgSWARUp(*(*uint32)(unsafe.Add(p0, off+12)), *(*uint32)(unsafe.Add(p2, off+12)))
				d32[dx] = avgSWARUp(avgSWARUp(v0, v1), avgSWARUp(v2, v3))
			}
		}
		for ; dx < dw; dx++ {
			x0 := min(sx0+dx*4, maxX)
			x1 := min(x0+1, maxX)
			x2 := min(x0+2, maxX)
			x3 := min(x0+3, maxX)
			v0 := avgSWARUp(*(*uint32)(unsafe.Pointer(&spix[src.PixOffset(x0, y0)])), *(*uint32)(unsafe.Pointer(&spix[src.PixOffset(x0, y2)])))
			v1 := avgSWARUp(*(*uint32)(unsafe.Pointer(&spix[src.PixOffset(x1, y0)])), *(*uint32)(unsafe.Pointer(&spix[src.PixOffset(x1, y2)])))
			v2 := avgSWARUp(*(*uint32)(unsafe.Pointer(&spix[src.PixOffset(x2, y0)])), *(*uint32)(unsafe.Pointer(&spix[src.PixOffset(x2, y2)])))
			v3 := avgSWARUp(*(*uint32)(unsafe.Pointer(&spix[src.PixOffset(x3, y0)])), *(*uint32)(unsafe.Pointer(&spix[src.PixOffset(x3, y2)])))
			d32[dx] = avgSWARUp(avgSWARUp(v0, v1), avgSWARUp(v2, v3))
		}
	}
}

// upsample2xSubrectRows performs parallel AVX2 2x bilinear upsampling across
// rows [dy0, dy1) with exact AVX2 / scalar bit parity.
func upsample2xSubrectRows(c *blurRowCfg, dy0, dy1 int) {
	src, dst := c.src, c.dst
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	dw := c.dw
	if sw <= 0 || sh <= 0 || dw <= 0 {
		return
	}
	maxSX, maxSY := sw-1, sh-1
	sBase := unsafe.Pointer(&src.Pix[0])
	sStride := src.Stride
	dStride := dst.Stride
	// Maximum half-pixels where sx+1 < sw and 2*nHalf <= dw.
	safeHalf := min(dw/2, max(0, sw-1))
	nVecHalf := safeHalf &^ 7

	for y := dy0; y < dy1; y++ {
		sy0 := min(y>>1, maxSY)
		sy1 := min(sy0+1, maxSY)
		r0Ptr := unsafe.Add(sBase, uintptr(sy0*sStride))
		r1Ptr := unsafe.Add(sBase, uintptr(sy1*sStride))
		r0 := unsafe.Slice((*uint32)(r0Ptr), sw)
		r1 := unsafe.Slice((*uint32)(r1Ptr), sw)
		d32 := unsafe.Slice((*uint32)(unsafe.Pointer(&dst.Pix[y*dStride])), dw)

		x := 0
		if y&1 == 0 {
			if useAVX2 && nVecHalf >= 8 {
				upsample2xEvenAVX2((*byte)(unsafe.Pointer(&d32[0])), (*byte)(r0Ptr), nVecHalf)
				x = nVecHalf * 2
			}
			for ; x < dw; x++ {
				sx0 := min(x>>1, maxSX)
				if x&1 == 0 {
					d32[x] = r0[sx0] | 0xFF000000
				} else {
					sx1 := min(sx0+1, maxSX)
					d32[x] = avgSWARUp(r0[sx0], r0[sx1])
				}
			}
		} else {
			if useAVX2 && nVecHalf >= 8 {
				upsample2xOddAVX2((*byte)(unsafe.Pointer(&d32[0])), (*byte)(r0Ptr), (*byte)(r1Ptr), nVecHalf)
				x = nVecHalf * 2
			}
			for ; x < dw; x++ {
				sx0 := min(x>>1, maxSX)
				c0 := avgSWARUp(r0[sx0], r1[sx0])
				if x&1 == 0 {
					d32[x] = c0
				} else {
					sx1 := min(sx0+1, maxSX)
					c1 := avgSWARUp(r0[sx1], r1[sx1])
					d32[x] = avgSWARUp(c0, c1)
				}
			}
		}
	}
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
			if useAVX512 && fullPairs >= 16 {
				nVec := fullPairs &^ 15
				downsampleHalfAVX512((*byte)(pD), (*byte)(p0), (*byte)(p1), nVec)
				dx = nVec
			}
			if useAVX2 && fullPairs-dx >= 8 {
				nVec := (fullPairs - dx) &^ 7
				downsampleHalfAVX2((*byte)(unsafe.Add(pD, uintptr(dx)*4)), (*byte)(unsafe.Add(p0, uintptr(dx)*8)), (*byte)(unsafe.Add(p1, uintptr(dx)*8)), nVec)
				dx += nVec
			}
			for ; dx < fullPairs; dx++ {
				off := uintptr(dx) * 8
				q0 := *(*uint64)(unsafe.Add(p0, off))
				q1 := *(*uint64)(unsafe.Add(p1, off))
				v := avgSWARUp64(q0, q1)
				*(*uint32)(unsafe.Add(pD, uintptr(dx)*4)) = avgSWARUp(uint32(v), uint32(v>>32))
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
			x := leftEnd
			if useAVX512 && rightStart-x >= 16 {
				nVec := (rightStart - x) &^ 15
				off := uintptr(x) * 4
				kawaseRowAVX512(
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
				res := avgSWARUp64(c0, avgSWARUp64(avgSWARUp64(mm, mp), avgSWARUp64(pm, pp)))
				*(*uint64)(unsafe.Add(pD, off)) = res | 0xFF000000FF000000
			}
			for ; x < rightStart; x++ {
				off := uintptr(x) * 4
				c0 := *(*uint32)(unsafe.Add(pC, off))
				mm := *(*uint32)(unsafe.Add(pM, off-offBytes))
				mp := *(*uint32)(unsafe.Add(pM, off+offBytes))
				pm := *(*uint32)(unsafe.Add(pP, off-offBytes))
				pp := *(*uint32)(unsafe.Add(pP, off+offBytes))
				*(*uint32)(unsafe.Add(pD, off)) = avgSWARUp(c0, avgSWARUp(avgSWARUp(mm, mp), avgSWARUp(pm, pp)))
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
				lc0 := luma*c0_64 + 32
				r = (lc0 + r*c1_64 + tR_64) >> 6
				g = (lc0 + g*c1_64 + tG_64) >> 6
				bl = (lc0 + bl*c1_64 + tB_64) >> 6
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
	return avgSWARUp(rC[x], avgSWARUp(avgSWARUp(rM[xm], rM[xp]), avgSWARUp(rP[xm], rP[xp])))
}
