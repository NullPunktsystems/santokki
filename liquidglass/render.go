// SPDX-License-Identifier: Unlicense OR MIT

package liquidglass

import (
	"image"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"
)

type renderRowCfg struct {
	sz                 image.Point
	dpix               []byte
	dstride            int
	rows               []rowSpan
	bevels             []bevelSample
	hBevels            []bevelSample
	bPix               []byte // raw blurred (or backdrop) for bevel refraction
	bStride            int
	tPix               []byte // pre-tinted quarter-res bufC for ultra-fast AVX2 flat interior
	tStride            int
	bw, bh             int
	maxBX16, maxBY16   int
	oxInt, oyInt       int // origin - sampleOff in full-res pixels
	isQuarterSample    bool
	isIdentityInterior bool
	bevelInBounds      bool
	hasVib             bool
	vib256             int32
	c0, c1             int32 // pre-folded vibrancy*invA coefficients
	invA256            int32
	tintBaseR          int32
	tintBaseG          int32
	tintBaseB          int32
	tintR256           int32
	tintG256           int32
	tintB256           int32
	topBevelEnd        int
	botBevelStart      int
}

// avgSWARUp computes per-byte (a + b + 1) >> 1 on packed RGBA uint32 pixels,
// matching x86 AVX2 VPAVGB bit-for-bit with zero overflow.
func avgSWARUp(a, b uint32) uint32 {
	return ((a | b) - (((a ^ b) & 0xFEFEFEFE) >> 1)) | 0xFF000000
}

// avgSWARUp64 computes per-byte (a + b + 1) >> 1 on two packed RGBA pixels.
func avgSWARUp64(a, b uint64) uint64 {
	return (a | b) - (((a ^ b) & 0xFEFEFEFEFEFEFEFE) >> 1)
}

func blendQuarterV(r0, r1 uint32, yMod int) uint32 {
	switch yMod {
	case 0:
		return r0 | 0xFF000000
	case 2:
		return avgSWARUp(r0, r1)
	case 1:
		return avgSWARUp(r0, avgSWARUp(r0, r1))
	default:
		return avgSWARUp(avgSWARUp(r0, r1), r1)
	}
}

func blendQuarterH(p0, p1 uint32, xMod int) uint32 {
	switch xMod {
	case 0:
		return p0 | 0xFF000000
	case 2:
		return avgSWARUp(p0, p1)
	case 1:
		return avgSWARUp(p0, avgSWARUp(p0, p1))
	default:
		return avgSWARUp(avgSWARUp(p0, p1), p1)
	}
}

func renderLiquidGlassRows(c *renderRowCfg, yStart, yEnd, yStep int) {
	w := c.sz.X
	dpix := c.dpix
	dstride := c.dstride
	rows := c.rows
	bevels := c.bevels
	bPixBase := unsafe.Pointer(&c.bPix[0])
	bStride := c.bStride
	tPixBase := unsafe.Pointer(&c.tPix[0])
	tStride := c.tStride
	bw, bh := c.bw, c.bh
	maxBX16, maxBY16 := c.maxBX16, c.maxBY16
	oxInt, oyInt := c.oxInt, c.oyInt
	isQuarter := c.isQuarterSample
	isIdent := c.isIdentityInterior
	inBounds := c.bevelInBounds
	hasVib := c.hasVib
	vib256 := c.vib256
	c0, c1 := c.c0, c.c1
	invA256 := c.invA256
	tintBaseR, tintBaseG, tintBaseB := c.tintBaseR, c.tintBaseG, c.tintBaseB
	tintR256, tintG256, tintB256 := c.tintR256, c.tintG256, c.tintB256
	maxBX := bw - 1
	maxBY := bh - 1

	for y := yStart; y < yEnd; y += yStep {
		rs := rows[y]
		drow := dpix[y*dstride : y*dstride+w*4]
		d32 := unsafe.Slice((*uint32)(unsafe.Pointer(&drow[0])), w)

		// Only zero pixels strictly outside rounded corners (0 memclr on middle rows!).
		if rs.clearLeft > 0 {
			clear(d32[:rs.clearLeft])
		}
		if rs.clearRight < int32(w) {
			clear(d32[rs.clearRight:])
		}

		// 1. Flat crystal-clear interior span (0 SDF, 0 Snell, 0 floats!).
		if rs.flatX0 < rs.flatX1 {
			xStart := int(rs.flatX0)
			xEnd := int(rs.flatX1)
			syFull := oyInt + y
			dBase := unsafe.Pointer(&d32[0])

			if isQuarter {
				qy0 := clampInt(syFull>>2, 0, maxBY)
				qy1 := clampInt(qy0+1, 0, maxBY)
				yMod := syFull & 3
				r0Base := unsafe.Add(tPixBase, uintptr(qy0*tStride))
				r1Base := unsafe.Add(tPixBase, uintptr(qy1*tStride))

				// Fast branch-free span [fastX0, fastX1) aligned to 4 full-res pixels where qx+1 < bw.
				fastX0 := xStart
				if oxInt+fastX0 < 0 {
					fastX0 = -oxInt
				}
				if rem := (oxInt + fastX0) & 3; rem != 0 {
					fastX0 += 4 - rem
				}
				fastX1 := min(xEnd, (bw-1)*4-oxInt)
				if fastX1 < fastX0 {
					fastX1 = fastX0
				}
				fastX1 = fastX0 + ((fastX1 - fastX0) &^ 3)

				for x := xStart; x < min(fastX0, xEnd); x++ {
					sxFull := oxInt + x
					qx0 := clampInt(sxFull>>2, 0, maxBX)
					v0 := blendQuarterV(*(*uint32)(unsafe.Add(r0Base, uintptr(qx0*4))), *(*uint32)(unsafe.Add(r1Base, uintptr(qx0*4))), yMod)
					if xMod := sxFull & 3; xMod == 0 {
						*(*uint32)(unsafe.Add(dBase, uintptr(x*4))) = v0
					} else {
						qx1 := clampInt(qx0+1, 0, maxBX)
						v1 := blendQuarterV(*(*uint32)(unsafe.Add(r0Base, uintptr(qx1*4))), *(*uint32)(unsafe.Add(r1Base, uintptr(qx1*4))), yMod)
						*(*uint32)(unsafe.Add(dBase, uintptr(x*4))) = blendQuarterH(v0, v1, xMod)
					}
				}
				if fastX0 < fastX1 {
					qx := (oxInt + fastX0) >> 2
					x := fastX0
					if useAVX2 && (fastX1-x) >= 32 {
						nQuarter := ((fastX1 - x) >> 2) &^ 7
						upsample4xRowAVX2(
							(*byte)(unsafe.Add(dBase, uintptr(x*4))),
							(*byte)(unsafe.Add(r0Base, uintptr(qx*4))),
							(*byte)(unsafe.Add(r1Base, uintptr(qx*4))),
							nQuarter, yMod,
						)
						qx += nQuarter
						x += nQuarter << 2
					}
					if x < fastX1 {
						v0 := blendQuarterV(*(*uint32)(unsafe.Add(r0Base, uintptr(qx*4))), *(*uint32)(unsafe.Add(r1Base, uintptr(qx*4))), yMod)
						for ; x < fastX1; x += 4 {
							qx++
							v1 := blendQuarterV(*(*uint32)(unsafe.Add(r0Base, uintptr(qx*4))), *(*uint32)(unsafe.Add(r1Base, uintptr(qx*4))), yMod)
							m := avgSWARUp(v0, v1)
							q1 := avgSWARUp(v0, m)
							q3 := avgSWARUp(m, v1)
							*(*uint64)(unsafe.Add(dBase, uintptr(x*4))) = uint64(v0) | (uint64(q1) << 32)
							*(*uint64)(unsafe.Add(dBase, uintptr((x+2)*4))) = uint64(m) | (uint64(q3) << 32)
							v0 = v1
						}
					}
				}
				for x := max(fastX1, xStart); x < xEnd; x++ {
					sxFull := oxInt + x
					qx0 := clampInt(sxFull>>2, 0, maxBX)
					v0 := blendQuarterV(*(*uint32)(unsafe.Add(r0Base, uintptr(qx0*4))), *(*uint32)(unsafe.Add(r1Base, uintptr(qx0*4))), yMod)
					if xMod := sxFull & 3; xMod == 0 {
						*(*uint32)(unsafe.Add(dBase, uintptr(x*4))) = v0
					} else {
						qx1 := clampInt(qx0+1, 0, maxBX)
						v1 := blendQuarterV(*(*uint32)(unsafe.Add(r0Base, uintptr(qx1*4))), *(*uint32)(unsafe.Add(r1Base, uintptr(qx1*4))), yMod)
						*(*uint32)(unsafe.Add(dBase, uintptr(x*4))) = blendQuarterH(v0, v1, xMod)
					}
				}
			} else {
				iy := clampInt(syFull, 0, maxBY)
				sRowOff := iy * bStride
				if isIdent && oxInt+xStart >= 0 && oxInt+xEnd <= bw {
					copy(drow[xStart*4:xEnd*4], c.bPix[sRowOff+(oxInt+xStart)*4:sRowOff+(oxInt+xEnd)*4])
				} else if useAVX2 && hasVib && oxInt+xStart >= 0 && oxInt+xEnd <= bw && (xEnd-xStart) >= 4 {
					sRowBase := unsafe.Add(bPixBase, uintptr(sRowOff))
					c0_64, c1_64 := c0>>2, c1>>2
					tR_64, tG_64, tB_64 := tintR256>>2, tintG256>>2, tintB256>>2
					nVec := (xEnd - xStart) &^ 3
					tintRowAVX2(
						(*byte)(unsafe.Add(dBase, uintptr(xStart*4))),
						(*byte)(unsafe.Add(sRowBase, uintptr((oxInt+xStart)*4))),
						nVec, c0_64, c1_64, tR_64, tG_64, tB_64,
					)
					for x := xStart + nVec; x < xEnd; x++ {
						px := *(*uint32)(unsafe.Add(sRowBase, uintptr((oxInt+x)*4)))
						r := int32(px & 0xFF)
						g := int32((px >> 8) & 0xFF)
						bl := int32((px >> 16) & 0xFF)
						luma := (54*r + 183*g + 19*bl) >> 8
						lc0 := luma*c0_64 + 32
						r = clampByteI32((lc0 + r*c1_64 + tR_64) >> 6)
						g = clampByteI32((lc0 + g*c1_64 + tG_64) >> 6)
						bl = clampByteI32((lc0 + bl*c1_64 + tB_64) >> 6)
						*(*uint32)(unsafe.Add(dBase, uintptr(x*4))) = uint32(r) | (uint32(g) << 8) | (uint32(bl) << 16) | 0xFF000000
					}
				} else {
					sRowBase := unsafe.Add(bPixBase, uintptr(sRowOff))
					c0_64, c1_64 := c0>>2, c1>>2
					tR_64, tG_64, tB_64 := tintR256>>2, tintG256>>2, tintB256>>2
					for x := xStart; x < xEnd; x++ {
						ix := clampInt(oxInt+x, 0, maxBX)
						px := *(*uint32)(unsafe.Add(sRowBase, uintptr(ix*4)))
						r := int32(px & 0xFF)
						g := int32((px >> 8) & 0xFF)
						bl := int32((px >> 16) & 0xFF)
						if hasVib {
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
						} else {
							r = (r*invA256 + tintR256 + 128) >> 8
							g = (g*invA256 + tintG256 + 128) >> 8
							bl = (bl*invA256 + tintB256 + 128) >> 8
						}
						*(*uint32)(unsafe.Add(dBase, uintptr(x*4))) = uint32(r) | (uint32(g) << 8) | (uint32(bl) << 16) | 0xFF000000
					}
				}
			}
		}

		// 2. Compressed straight horizontal top/bottom bevel span (hoisted Y lookups!).
		if rs.hBevelIdx >= 0 {
			renderHBevelSpan(c, y, int(rs.hBevelX0), int(rs.hBevelX1), &c.hBevels[rs.hBevelIdx], unsafe.Pointer(&d32[0]))
		}

		// 3. Curved bevel rim samples (12.4 fixed-point Snell refraction + rim-only
		// dispersion + fiber-optic rim tint bleed + backdrop-lit adaptive specular rim, 0 floats!).
		if rs.bevelStart < rs.bevelEnd {
			var baseY16 int
			shiftX := uint(4)
			if isQuarter {
				baseY16 = (oyInt + y) << 2
				shiftX = 2
			} else {
				baseY16 = (oyInt + y) << 4
			}
			dBase := unsafe.Pointer(&d32[0])
			strideU := uintptr(bStride)

			if inBounds {
				for bi := rs.bevelStart; bi < rs.bevelEnd; bi++ {
					bs := &bevels[bi]
					baseX16 := (oxInt + int(bs.x)) << shiftX

					var r, g, bl int32
					if bs.hasDisp != 0 {
						// Inlined branchless 12.4 single-channel bilinear for R, G, B (0 call overhead!).
						fx := baseX16 + int(bs.offRX)
						fy := baseY16 + int(bs.offRY)
						wx := int32(fx & 15)
						wy := int32(fy & 15)
						r0 := uintptr((fy>>4)*bStride + (fx>>4)*4)
						p00 := int32(*(*uint8)(unsafe.Add(bPixBase, r0)))
						p10 := int32(*(*uint8)(unsafe.Add(bPixBase, r0+4)))
						p01 := int32(*(*uint8)(unsafe.Add(bPixBase, r0+strideU)))
						p11 := int32(*(*uint8)(unsafe.Add(bPixBase, r0+strideU+4)))
						top := (p00 << 4) + (p10-p00)*wx
						bot := (p01 << 4) + (p11-p01)*wx
						r = ((top << 4) + (bot-top)*wy + 128) >> 8

						fx = baseX16 + int(bs.offGX)
						fy = baseY16 + int(bs.offGY)
						wx = int32(fx & 15)
						wy = int32(fy & 15)
						r0 = uintptr((fy>>4)*bStride + (fx>>4)*4 + 1)
						p00 = int32(*(*uint8)(unsafe.Add(bPixBase, r0)))
						p10 = int32(*(*uint8)(unsafe.Add(bPixBase, r0+4)))
						p01 = int32(*(*uint8)(unsafe.Add(bPixBase, r0+strideU)))
						p11 = int32(*(*uint8)(unsafe.Add(bPixBase, r0+strideU+4)))
						top = (p00 << 4) + (p10-p00)*wx
						bot = (p01 << 4) + (p11-p01)*wx
						g = ((top << 4) + (bot-top)*wy + 128) >> 8

						fx = baseX16 + int(bs.offBX)
						fy = baseY16 + int(bs.offBY)
						wx = int32(fx & 15)
						wy = int32(fy & 15)
						r0 = uintptr((fy>>4)*bStride + (fx>>4)*4 + 2)
						p00 = int32(*(*uint8)(unsafe.Add(bPixBase, r0)))
						p10 = int32(*(*uint8)(unsafe.Add(bPixBase, r0+4)))
						p01 = int32(*(*uint8)(unsafe.Add(bPixBase, r0+strideU)))
						p11 = int32(*(*uint8)(unsafe.Add(bPixBase, r0+strideU+4)))
						top = (p00 << 4) + (p10-p00)*wx
						bot = (p01 << 4) + (p11-p01)*wx
						bl = ((top << 4) + (bot-top)*wy + 128) >> 8
					} else {
						fx := baseX16 + int(bs.offGX)
						fy := baseY16 + int(bs.offGY)
						wx := uint32(fx & 15)
						wy := uint32(fy & 15)
						invWX := 16 - wx
						invWY := 16 - wy
						w00 := invWX * invWY
						w10 := wx * invWY
						w01 := invWX * wy
						w11 := wx * wy
						r0 := uintptr((fy>>4)*bStride + (fx>>4)*4)
						r1 := r0 + strideU
						p00 := *(*uint32)(unsafe.Add(bPixBase, r0))
						p10 := *(*uint32)(unsafe.Add(bPixBase, r0+4))
						p01 := *(*uint32)(unsafe.Add(bPixBase, r1))
						p11 := *(*uint32)(unsafe.Add(bPixBase, r1+4))
						rb := (p00&0x00FF00FF)*w00 + (p10&0x00FF00FF)*w10 + (p01&0x00FF00FF)*w01 + (p11&0x00FF00FF)*w11 + 0x00800080
						r = int32((rb >> 8) & 0xFF)
						bl = int32((rb >> 24) & 0xFF)
						g = int32((((p00>>8)&0xFF)*w00 + ((p10>>8)&0xFF)*w10 + ((p01>>8)&0xFF)*w01 + ((p11>>8)&0xFF)*w11 + 128) >> 8)
					}

					*(*uint32)(unsafe.Add(dBase, uintptr(bs.x)*4)) = shadeBevelSample(
						r, g, bl, int(bs.x), y, bs, hasVib, vib256, tintBaseR, tintBaseG, tintBaseB,
					)
				}
			} else {
				for bi := rs.bevelStart; bi < rs.bevelEnd; bi++ {
					bs := &bevels[bi]
					baseX16 := (oxInt + int(bs.x)) << shiftX

					var r, g, bl int32
					if bs.hasDisp != 0 {
						r = sampleCh16(bPixBase, bStride, maxBX16, maxBY16, baseX16+int(bs.offRX), baseY16+int(bs.offRY), 0)
						g = sampleCh16(bPixBase, bStride, maxBX16, maxBY16, baseX16+int(bs.offGX), baseY16+int(bs.offGY), 1)
						bl = sampleCh16(bPixBase, bStride, maxBX16, maxBY16, baseX16+int(bs.offBX), baseY16+int(bs.offBY), 2)
					} else {
						r, g, bl = sampleRGB16(bPixBase, bStride, maxBX16, maxBY16, baseX16+int(bs.offGX), baseY16+int(bs.offGY))
					}
					*(*uint32)(unsafe.Add(dBase, uintptr(bs.x)*4)) = shadeBevelSample(
						r, g, bl, int(bs.x), y, bs, hasVib, vib256, tintBaseR, tintBaseG, tintBaseB,
					)
				}
			}
		}
	}
}

const (
	taskRender uint8 = iota
	taskRenderQuad
	taskDownsample
	taskDownsampleQuarter
	taskKawase
	taskTintHalf
	taskUpsample2x
)

// shadeBevelSample applies vibrancy, fiber-optic rim tint bleed, 1.7 fixed-point
// internal caustic brightening / meniscus wall depth darkening, dual-angle
// Fresnel specular catchlights, and deterministic sub-LSB micro-dithering (zero
// 8-bit color banding), shared 1:1 across scalar, AVX2-quad, and hBevel paths.
func shadeBevelSample(r, g, bl int32, x, y int, bs *bevelSample, hasVib bool, vib256, tintBaseR, tintBaseG, tintBaseB int32) uint32 {
	luma := (54*r + 183*g + 19*bl) >> 8
	hasRim := (bs.rimAmbient | bs.rimAdaptive) != 0
	cm := int32(bs.causticMul)
	hasCaustic := cm != 128
	dith := int32(128)
	if hasRim || hasCaustic {
		// Deterministic spatial blue-ish sub-LSB rounding offset [0..255] (mean 127.5).
		h := uint32(x)*0x9E3779B1 ^ uint32(y)*0x85EBCA77
		h ^= h >> 15
		dith = int32(h & 255)
	}
	if hasVib {
		r = luma + (((r - luma)*vib256 + dith) >> 8)
		g = luma + (((g - luma)*vib256 + dith) >> 8)
		bl = luma + (((bl - luma)*vib256 + dith) >> 8)
		if uint32(r) > 255 {
			r = clampByteI32(r)
		}
		if uint32(g) > 255 {
			g = clampByteI32(g)
		}
		if uint32(bl) > 255 {
			bl = clampByteI32(bl)
		}
	}
	if ta := int32(bs.tintAlpha); ta > 0 {
		ia := 256 - ta
		r = (r*ia + tintBaseR*ta + dith) >> 8
		g = (g*ia + tintBaseG*ta + dith) >> 8
		bl = (bl*ia + tintBaseB*ta + dith) >> 8
	}
	if hasCaustic {
		d7 := dith >> 1
		r = clampByteI32((r*cm + d7) >> 7)
		g = clampByteI32((g*cm + d7) >> 7)
		bl = clampByteI32((bl*cm + d7) >> 7)
	}
	if hasRim {
		rim := int32(bs.rimAmbient)
		if bs.rimAdaptive != 0 {
			rim += (int32(bs.rimAdaptive)*int32(lumaGateLUT[luma&255]) + 128) >> 8
		}
		if rim > 0 {
			r += (rim*(184+((r*72)>>8)) + dith) >> 8
			g += (rim*(184+((g*72)>>8)) + dith) >> 8
			bl += (rim*(184+((bl*72)>>8)) + dith) >> 8
			if r > 255 {
				r = 255
			}
			if g > 255 {
				g = 255
			}
			if bl > 255 {
				bl = 255
			}
		}
	}
	cov := uint32(bs.cov)
	if cov == 255 {
		return uint32(r) | (uint32(g) << 8) | (uint32(bl) << 16) | 0xFF000000
	}
	c32 := int32(cov)
	r = (r*c32 + 128) >> 8
	g = (g*c32 + 128) >> 8
	bl = (bl*c32 + 128) >> 8
	return uint32(r) | (uint32(g) << 8) | (uint32(bl) << 16) | (cov << 24)
}

type bevelShadeParams struct {
	yHash      uint32
	x0         uint32
	vib256     int32
	hasVib     int32
	ta         int32
	ia         int32
	tR         int32
	tG         int32
	tB         int32
	cm         int32
	hasCaustic int32
	rimAmb     int32
	rimAdapt   int32
	hasRim     int32
	cov        int32
	_          int32
	lumaLUT    *int32
}

// renderHBevelSpan renders a compressed straight horizontal bevel span [x0, x1)
// whose optics (offRX==offGX==offBX==0, offRY, offGY, offBY, rim, caustic, cov, tint)
// are constant across the entire span. Hoists all row-constant optics and Y-row
// lookups once per row, writes raw RGB into L1-hot dst, and shades 16 pixels/iter
// in AVX-512F ZMM when available.
func renderHBevelSpan(c *renderRowCfg, y, x0, x1 int, bs *bevelSample, dBase unsafe.Pointer) {
	bPixBase := unsafe.Pointer(&c.bPix[0])
	bStride := c.bStride
	strideU := uintptr(bStride)
	oxInt, oyInt := c.oxInt, c.oyInt
	hasVib := c.hasVib
	vib256 := c.vib256
	tintBaseR, tintBaseG, tintBaseB := c.tintBaseR, c.tintBaseG, c.tintBaseB

	// Step 1: Sample raw RGB into L1-hot dst[x0:x1] when AVX-512 shading can run in-place.
	spanLen := x1 - x0
	if useAVX512 && spanLen >= 16 && c.bevelInBounds {
		if c.isQuarterSample {
			baseY16 := (oyInt + y) << 2
			if bs.hasDisp == 0 {
				fy := baseY16 + int(bs.offGY)
				wy := int32(fy & 15)
				invWY := 16 - wy
				row0 := unsafe.Add(bPixBase, uintptr((fy>>4)*bStride))
				row1 := unsafe.Add(row0, strideU)
				x := x0
				for x < x1 && ((oxInt+x)&3) != 0 {
					fx := (oxInt + x) << 2
					wx := int32(fx & 15)
					invWX := 16 - wx
					off := uintptr((fx >> 4) * 4)
					p00 := *(*uint32)(unsafe.Add(row0, off))
					p10 := *(*uint32)(unsafe.Add(row0, off+4))
					p01 := *(*uint32)(unsafe.Add(row1, off))
					p11 := *(*uint32)(unsafe.Add(row1, off+4))
					w00 := uint32(invWX * invWY)
					w10 := uint32(wx * invWY)
					w01 := uint32(invWX * wy)
					w11 := uint32(wx * wy)
					rb := (p00&0x00FF00FF)*w00 + (p10&0x00FF00FF)*w10 + (p01&0x00FF00FF)*w01 + (p11&0x00FF00FF)*w11 + 0x00800080
					r := (rb >> 8) & 0xFF
					bl := (rb >> 24) & 0xFF
					g := (((p00>>8)&0xFF)*w00 + ((p10>>8)&0xFF)*w10 + ((p01>>8)&0xFF)*w01 + ((p11>>8)&0xFF)*w11 + 128) >> 8
					*(*uint32)(unsafe.Add(dBase, uintptr(x)*4)) = r | (g << 8) | (bl << 16)
					x++
				}
				if x+4 <= x1 {
					qx := (oxInt + x) >> 2
					p0 := *(*uint32)(unsafe.Add(row0, uintptr(qx*4)))
					p1 := *(*uint32)(unsafe.Add(row1, uintptr(qx*4)))
					vR0 := int32(p0&0xFF)*invWY + int32(p1&0xFF)*wy
					vG0 := int32((p0>>8)&0xFF)*invWY + int32((p1>>8)&0xFF)*wy
					vB0 := int32((p0>>16)&0xFF)*invWY + int32((p1>>16)&0xFF)*wy
					for ; x+4 <= x1; x += 4 {
						qx++
						p0 = *(*uint32)(unsafe.Add(row0, uintptr(qx*4)))
						p1 = *(*uint32)(unsafe.Add(row1, uintptr(qx*4)))
						vR1 := int32(p0&0xFF)*invWY + int32(p1&0xFF)*wy
						vG1 := int32((p0>>8)&0xFF)*invWY + int32((p1>>8)&0xFF)*wy
						vB1 := int32((p0>>16)&0xFF)*invWY + int32((p1>>16)&0xFF)*wy
						*(*uint32)(unsafe.Add(dBase, uintptr(x)*4)) = uint32((vR0*16+128)>>8) | (uint32((vG0*16+128)>>8) << 8) | (uint32((vB0*16+128)>>8) << 16)
						*(*uint32)(unsafe.Add(dBase, uintptr(x+1)*4)) = uint32((vR0*12+vR1*4+128)>>8) | (uint32((vG0*12+vG1*4+128)>>8) << 8) | (uint32((vB0*12+vB1*4+128)>>8) << 16)
						*(*uint32)(unsafe.Add(dBase, uintptr(x+2)*4)) = uint32((vR0*8+vR1*8+128)>>8) | (uint32((vG0*8+vG1*8+128)>>8) << 8) | (uint32((vB0*8+vB1*8+128)>>8) << 16)
						*(*uint32)(unsafe.Add(dBase, uintptr(x+3)*4)) = uint32((vR0*4+vR1*12+128)>>8) | (uint32((vG0*4+vG1*12+128)>>8) << 8) | (uint32((vB0*4+vB1*12+128)>>8) << 16)
						vR0, vG0, vB0 = vR1, vG1, vB1
					}
				}
				for ; x < x1; x++ {
					fx := (oxInt + x) << 2
					wx := int32(fx & 15)
					invWX := 16 - wx
					off := uintptr((fx >> 4) * 4)
					p00 := *(*uint32)(unsafe.Add(row0, off))
					p10 := *(*uint32)(unsafe.Add(row0, off+4))
					p01 := *(*uint32)(unsafe.Add(row1, off))
					p11 := *(*uint32)(unsafe.Add(row1, off+4))
					w00 := uint32(invWX * invWY)
					w10 := uint32(wx * invWY)
					w01 := uint32(invWX * wy)
					w11 := uint32(wx * wy)
					rb := (p00&0x00FF00FF)*w00 + (p10&0x00FF00FF)*w10 + (p01&0x00FF00FF)*w01 + (p11&0x00FF00FF)*w11 + 0x00800080
					r := (rb >> 8) & 0xFF
					bl := (rb >> 24) & 0xFF
					g := (((p00>>8)&0xFF)*w00 + ((p10>>8)&0xFF)*w10 + ((p01>>8)&0xFF)*w01 + ((p11>>8)&0xFF)*w11 + 128) >> 8
					*(*uint32)(unsafe.Add(dBase, uintptr(x)*4)) = r | (g << 8) | (bl << 16)
				}
			} else {
				fyR := baseY16 + int(bs.offRY)
				wyR := int32(fyR & 15)
				invWYR := 16 - wyR
				rRow0 := unsafe.Add(bPixBase, uintptr((fyR>>4)*bStride))
				rRow1 := unsafe.Add(rRow0, strideU)

				fyG := baseY16 + int(bs.offGY)
				wyG := int32(fyG & 15)
				invWYG := 16 - wyG
				gRow0 := unsafe.Add(bPixBase, uintptr((fyG>>4)*bStride+1))
				gRow1 := unsafe.Add(gRow0, strideU)

				fyB := baseY16 + int(bs.offBY)
				wyB := int32(fyB & 15)
				invWYB := 16 - wyB
				bRow0 := unsafe.Add(bPixBase, uintptr((fyB>>4)*bStride+2))
				bRow1 := unsafe.Add(bRow0, strideU)

				x := x0
				for x < x1 && ((oxInt+x)&3) != 0 {
					fx := (oxInt + x) << 2
					wx := int32(fx & 15)
					invWX := 16 - wx
					off := uintptr((fx >> 4) * 4)
					vR0 := int32(*(*uint8)(unsafe.Add(rRow0, off)))*invWYR + int32(*(*uint8)(unsafe.Add(rRow1, off)))*wyR
					vR1 := int32(*(*uint8)(unsafe.Add(rRow0, off+4)))*invWYR + int32(*(*uint8)(unsafe.Add(rRow1, off+4)))*wyR
					vG0 := int32(*(*uint8)(unsafe.Add(gRow0, off)))*invWYG + int32(*(*uint8)(unsafe.Add(gRow1, off)))*wyG
					vG1 := int32(*(*uint8)(unsafe.Add(gRow0, off+4)))*invWYG + int32(*(*uint8)(unsafe.Add(gRow1, off+4)))*wyG
					vB0 := int32(*(*uint8)(unsafe.Add(bRow0, off)))*invWYB + int32(*(*uint8)(unsafe.Add(bRow1, off)))*wyB
					vB1 := int32(*(*uint8)(unsafe.Add(bRow0, off+4)))*invWYB + int32(*(*uint8)(unsafe.Add(bRow1, off+4)))*wyB
					*(*uint32)(unsafe.Add(dBase, uintptr(x)*4)) = uint32((vR0*invWX+vR1*wx+128)>>8) | (uint32((vG0*invWX+vG1*wx+128)>>8) << 8) | (uint32((vB0*invWX+vB1*wx+128)>>8) << 16)
					x++
				}
				if x+4 <= x1 {
					qx := (oxInt + x) >> 2
					off := uintptr(qx * 4)
					vR0 := int32(*(*uint8)(unsafe.Add(rRow0, off)))*invWYR + int32(*(*uint8)(unsafe.Add(rRow1, off)))*wyR
					vG0 := int32(*(*uint8)(unsafe.Add(gRow0, off)))*invWYG + int32(*(*uint8)(unsafe.Add(gRow1, off)))*wyG
					vB0 := int32(*(*uint8)(unsafe.Add(bRow0, off)))*invWYB + int32(*(*uint8)(unsafe.Add(bRow1, off)))*wyB
					for ; x+4 <= x1; x += 4 {
						qx++
						off = uintptr(qx * 4)
						vR1 := int32(*(*uint8)(unsafe.Add(rRow0, off)))*invWYR + int32(*(*uint8)(unsafe.Add(rRow1, off)))*wyR
						vG1 := int32(*(*uint8)(unsafe.Add(gRow0, off)))*invWYG + int32(*(*uint8)(unsafe.Add(gRow1, off)))*wyG
						vB1 := int32(*(*uint8)(unsafe.Add(bRow0, off)))*invWYB + int32(*(*uint8)(unsafe.Add(bRow1, off)))*wyB
						*(*uint32)(unsafe.Add(dBase, uintptr(x)*4)) = uint32((vR0*16+128)>>8) | (uint32((vG0*16+128)>>8) << 8) | (uint32((vB0*16+128)>>8) << 16)
						*(*uint32)(unsafe.Add(dBase, uintptr(x+1)*4)) = uint32((vR0*12+vR1*4+128)>>8) | (uint32((vG0*12+vG1*4+128)>>8) << 8) | (uint32((vB0*12+vB1*4+128)>>8) << 16)
						*(*uint32)(unsafe.Add(dBase, uintptr(x+2)*4)) = uint32((vR0*8+vR1*8+128)>>8) | (uint32((vG0*8+vG1*8+128)>>8) << 8) | (uint32((vB0*8+vB1*8+128)>>8) << 16)
						*(*uint32)(unsafe.Add(dBase, uintptr(x+3)*4)) = uint32((vR0*4+vR1*12+128)>>8) | (uint32((vG0*4+vG1*12+128)>>8) << 8) | (uint32((vB0*4+vB1*12+128)>>8) << 16)
						vR0, vG0, vB0 = vR1, vG1, vB1
					}
				}
				for ; x < x1; x++ {
					fx := (oxInt + x) << 2
					wx := int32(fx & 15)
					invWX := 16 - wx
					off := uintptr((fx >> 4) * 4)
					vR0 := int32(*(*uint8)(unsafe.Add(rRow0, off)))*invWYR + int32(*(*uint8)(unsafe.Add(rRow1, off)))*wyR
					vR1 := int32(*(*uint8)(unsafe.Add(rRow0, off+4)))*invWYR + int32(*(*uint8)(unsafe.Add(rRow1, off+4)))*wyR
					vG0 := int32(*(*uint8)(unsafe.Add(gRow0, off)))*invWYG + int32(*(*uint8)(unsafe.Add(gRow1, off)))*wyG
					vG1 := int32(*(*uint8)(unsafe.Add(gRow0, off+4)))*invWYG + int32(*(*uint8)(unsafe.Add(gRow1, off+4)))*wyG
					vB0 := int32(*(*uint8)(unsafe.Add(bRow0, off)))*invWYB + int32(*(*uint8)(unsafe.Add(bRow1, off)))*wyB
					vB1 := int32(*(*uint8)(unsafe.Add(bRow0, off+4)))*invWYB + int32(*(*uint8)(unsafe.Add(bRow1, off+4)))*wyB
					*(*uint32)(unsafe.Add(dBase, uintptr(x)*4)) = uint32((vR0*invWX+vR1*wx+128)>>8) | (uint32((vG0*invWX+vG1*wx+128)>>8) << 8) | (uint32((vB0*invWX+vB1*wx+128)>>8) << 16)
				}
			}
		} else {
			baseY16 := (oyInt + y) << 4
			if bs.hasDisp == 0 {
				fy := baseY16 + int(bs.offGY)
				wy := int32(fy & 15)
				invWY := 16 - wy
				row0 := unsafe.Add(bPixBase, uintptr((fy>>4)*bStride))
				row1 := unsafe.Add(row0, strideU)
				for x := x0; x < x1; x++ {
					off := uintptr((oxInt + x) * 4)
					p0 := *(*uint32)(unsafe.Add(row0, off))
					p1 := *(*uint32)(unsafe.Add(row1, off))
					r := uint32((int32(p0&0xFF)*invWY + int32(p1&0xFF)*wy + 8) >> 4)
					g := uint32((int32((p0>>8)&0xFF)*invWY + int32((p1>>8)&0xFF)*wy + 8) >> 4)
					bl := uint32((int32((p0>>16)&0xFF)*invWY + int32((p1>>16)&0xFF)*wy + 8) >> 4)
					*(*uint32)(unsafe.Add(dBase, uintptr(x)*4)) = r | (g << 8) | (bl << 16)
				}
			} else {
				fyR := baseY16 + int(bs.offRY)
				wyR := int32(fyR & 15)
				invWYR := 16 - wyR
				rRow0 := unsafe.Add(bPixBase, uintptr((fyR>>4)*bStride))
				rRow1 := unsafe.Add(rRow0, strideU)

				fyG := baseY16 + int(bs.offGY)
				wyG := int32(fyG & 15)
				invWYG := 16 - wyG
				gRow0 := unsafe.Add(bPixBase, uintptr((fyG>>4)*bStride+1))
				gRow1 := unsafe.Add(gRow0, strideU)

				fyB := baseY16 + int(bs.offBY)
				wyB := int32(fyB & 15)
				invWYB := 16 - wyB
				bRow0 := unsafe.Add(bPixBase, uintptr((fyB>>4)*bStride+2))
				bRow1 := unsafe.Add(bRow0, strideU)

				for x := x0; x < x1; x++ {
					off := uintptr((oxInt + x) * 4)
					r := uint32((int32(*(*uint8)(unsafe.Add(rRow0, off)))*invWYR + int32(*(*uint8)(unsafe.Add(rRow1, off)))*wyR + 8) >> 4)
					g := uint32((int32(*(*uint8)(unsafe.Add(gRow0, off)))*invWYG + int32(*(*uint8)(unsafe.Add(gRow1, off)))*wyG + 8) >> 4)
					bl := uint32((int32(*(*uint8)(unsafe.Add(bRow0, off)))*invWYB + int32(*(*uint8)(unsafe.Add(bRow1, off)))*wyB + 8) >> 4)
					*(*uint32)(unsafe.Add(dBase, uintptr(x)*4)) = r | (g << 8) | (bl << 16)
				}
			}
		}

		// Step 2: Shade 16 pixels/iter in-place in AVX-512F ZMM + scalar tail (<16 px).
		ta := int32(bs.tintAlpha)
		var hasVibI, hasCausticI, hasRimI int32
		if hasVib {
			hasVibI = 1
		}
		if bs.causticMul != 128 {
			hasCausticI = 1
		}
		if (bs.rimAmbient | bs.rimAdaptive) != 0 {
			hasRimI = 1
		}
		sp := bevelShadeParams{
			yHash:      uint32(y) * 0x85EBCA77,
			x0:         uint32(x0),
			vib256:     vib256,
			hasVib:     hasVibI,
			ta:         ta,
			ia:         256 - ta,
			tR:         tintBaseR * ta,
			tG:         tintBaseG * ta,
			tB:         tintBaseB * ta,
			cm:         int32(bs.causticMul),
			hasCaustic: hasCausticI,
			rimAmb:     int32(bs.rimAmbient),
			rimAdapt:   int32(bs.rimAdaptive),
			hasRim:     hasRimI,
			cov:        int32(bs.cov),
			lumaLUT:    &lumaGateLUT32[0],
		}
		nVec := spanLen &^ 15
		shadeBevelRowAVX512((*byte)(unsafe.Add(dBase, uintptr(x0)*4)), nVec, &sp)
		for x := x0 + nVec; x < x1; x++ {
			px := *(*uint32)(unsafe.Add(dBase, uintptr(x)*4))
			*(*uint32)(unsafe.Add(dBase, uintptr(x)*4)) = shadeBevelSample(
				int32(px&0xFF), int32((px>>8)&0xFF), int32((px>>16)&0xFF),
				x, y, bs, hasVib, vib256, tintBaseR, tintBaseG, tintBaseB,
			)
		}
		return
	}

	// Scalar fallback (non-AVX-512 CPUs, <16 px spans, or out-of-bounds).
	shiftX := uint(4)
	baseY16 := (oyInt + y) << 4
	if c.isQuarterSample {
		shiftX = 2
		baseY16 = (oyInt + y) << 2
	}
	maxBX16, maxBY16 := c.maxBX16, c.maxBY16
	for x := x0; x < x1; x++ {
		baseX16 := (oxInt + x) << shiftX
		var r, g, bl int32
		if bs.hasDisp != 0 {
			r = sampleCh16(bPixBase, bStride, maxBX16, maxBY16, baseX16, baseY16+int(bs.offRY), 0)
			g = sampleCh16(bPixBase, bStride, maxBX16, maxBY16, baseX16, baseY16+int(bs.offGY), 1)
			bl = sampleCh16(bPixBase, bStride, maxBX16, maxBY16, baseX16, baseY16+int(bs.offBY), 2)
		} else {
			r, g, bl = sampleRGB16(bPixBase, bStride, maxBX16, maxBY16, baseX16, baseY16+int(bs.offGY))
		}
		*(*uint32)(unsafe.Add(dBase, uintptr(x)*4)) = shadeBevelSample(
			r, g, bl, x, y, bs, hasVib, vib256, tintBaseR, tintBaseG, tintBaseB,
		)
	}
}

// renderLiquidGlassBalanced balances full-width top/bottom bevel rows 1-row-per-worker
// across all cores while executing the interior band in 4-row-aligned fused AVX2
// upsample4xQuadAVX2 stripes (zero extra sync barriers).
func renderLiquidGlassBalanced(c *renderRowCfg, workerIdx, workers int) {
	if c.topBevelEnd > 0 {
		renderLiquidGlassRows(c, workerIdx, c.topBevelEnd, workers)
	}
	if c.topBevelEnd < c.botBevelStart {
		renderLiquidGlassQuadRows(c, c.topBevelEnd+workerIdx*4, c.botBevelStart, workers*4)
	}
	if c.botBevelStart < c.sz.Y {
		renderLiquidGlassRows(c, c.botBevelStart+workerIdx, c.sz.Y, workers)
	}
}

// renderLiquidGlassQuadRows processes 4-row-aligned stripes [y, min(y+4, yEnd))
// stepping by yStep (typically 4*workers). When all 4 rows in a stripe share
// the same quarter-res pair (r0, r1) and interior span, it invokes the fused
// upsample4xQuadAVX2 kernel (with non-temporal VMOVNTDQ streaming stores for
// 1080p/4K/8K frames) to load r0/r1 once and eliminate RFO DRAM traffic.
func renderLiquidGlassQuadRows(c *renderRowCfg, yStart, yEnd, yStep int) {
	if !c.isQuarterSample || !useAVX2 {
		for y := yStart; y < yEnd; y += yStep {
			renderLiquidGlassRows(c, y, min(y+4, yEnd), 1)
		}
		return
	}
	w := c.sz.X
	dpix := c.dpix
	dstride := c.dstride
	rows := c.rows
	tPixBase := unsafe.Pointer(&c.tPix[0])
	tStride := c.tStride
	bw, bh := c.bw, c.bh
	oxInt, oyInt := c.oxInt, c.oyInt
	maxBX := bw - 1
	maxBY := bh - 1
	wantStream := c.sz.X*c.sz.Y >= 1920*1080 && (dstride&31) == 0

	for y := yStart; y < yEnd; y += yStep {
		if y+3 >= yEnd || ((oyInt+y)&3) != 0 {
			renderLiquidGlassRows(c, y, min(y+4, yEnd), 1)
			continue
		}
		r0s, r1s, r2s, r3s := rows[y], rows[y+1], rows[y+2], rows[y+3]
		if r0s.flatX0 >= r0s.flatX1 ||
			r1s.flatX0 != r0s.flatX0 || r1s.flatX1 != r0s.flatX1 ||
			r2s.flatX0 != r0s.flatX0 || r2s.flatX1 != r0s.flatX1 ||
			r3s.flatX0 != r0s.flatX0 || r3s.flatX1 != r0s.flatX1 {
			renderLiquidGlassRows(c, y, y+4, 1)
			continue
		}
		xStart := int(r0s.flatX0)
		xEnd := int(r0s.flatX1)
		fastX0 := xStart
		if oxInt+fastX0 < 0 {
			fastX0 = -oxInt
		}
		if rem := (oxInt + fastX0) & 3; rem != 0 {
			fastX0 += 4 - rem
		}
		fastX1 := min(xEnd, (bw-1)*4-oxInt)
		if fastX1 < fastX0 {
			fastX1 = fastX0
		}
		fastX1 = fastX0 + ((fastX1 - fastX0) &^ 3)
		if fastX1-fastX0 < 32 {
			renderLiquidGlassRows(c, y, y+4, 1)
			continue
		}

		d0Base := unsafe.Pointer(&dpix[y*dstride])
		d1Base := unsafe.Add(d0Base, uintptr(dstride))
		d2Base := unsafe.Add(d1Base, uintptr(dstride))
		d3Base := unsafe.Add(d2Base, uintptr(dstride))

		stream := 0
		use512 := useAVX512 && fastX1-fastX0 >= 64
		if wantStream {
			if use512 && (dstride&63) == 0 {
				p0 := uintptr(unsafe.Add(d0Base, uintptr(fastX0*4)))
				if rem := p0 & 63; rem == 0 {
					stream = 1
				} else if (rem&15) == 0 {
					padPx := int((64 - rem) >> 2)
					if fastX1-(fastX0+padPx) >= 64 {
						fastX0 += padPx
						stream = 1
					}
				}
			} else if !use512 {
				p0 := uintptr(unsafe.Add(d0Base, uintptr(fastX0*4)))
				if (p0 & 31) != 0 {
					if (p0&15) == 0 && fastX1-fastX0 >= 36 {
						fastX0 += 4
						stream = 1
					}
				} else {
					stream = 1
				}
			}
		}

		syFull := oyInt + y
		qy0 := clampInt(syFull>>2, 0, maxBY)
		qy1 := clampInt(qy0+1, 0, maxBY)
		qx := (oxInt + fastX0) >> 2
		r0Ptr := unsafe.Add(tPixBase, uintptr(qy0*tStride+qx*4))
		r1Ptr := unsafe.Add(tPixBase, uintptr(qy1*tStride+qx*4))

		vecEnd := fastX0
		if use512 {
			nQ512 := ((fastX1 - fastX0) >> 2) &^ 15
			if nQ512 >= 16 {
				upsample4xQuadAVX512(
					(*byte)(unsafe.Add(d0Base, uintptr(fastX0*4))),
					(*byte)(unsafe.Add(d1Base, uintptr(fastX0*4))),
					(*byte)(unsafe.Add(d2Base, uintptr(fastX0*4))),
					(*byte)(unsafe.Add(d3Base, uintptr(fastX0*4))),
					(*byte)(r0Ptr),
					(*byte)(r1Ptr),
					nQ512, stream,
				)
				vecEnd = fastX0 + (nQ512 << 2)
			}
		}
		if remQ := ((fastX1 - vecEnd) >> 2) &^ 7; remQ >= 8 {
			offQ := (vecEnd - fastX0) >> 2
			stream2 := 0
			if wantStream && (uintptr(unsafe.Add(d0Base, uintptr(vecEnd*4)))&31) == 0 {
				stream2 = 1
			}
			upsample4xQuadAVX2(
				(*byte)(unsafe.Add(d0Base, uintptr(vecEnd*4))),
				(*byte)(unsafe.Add(d1Base, uintptr(vecEnd*4))),
				(*byte)(unsafe.Add(d2Base, uintptr(vecEnd*4))),
				(*byte)(unsafe.Add(d3Base, uintptr(vecEnd*4))),
				(*byte)(unsafe.Add(r0Ptr, uintptr(offQ*4))),
				(*byte)(unsafe.Add(r1Ptr, uintptr(offQ*4))),
				remQ, stream2,
			)
			vecEnd += remQ << 2
		}
		if vecEnd == fastX0 {
			renderLiquidGlassRows(c, y, y+4, 1)
			continue
		}
		r0RowBase := unsafe.Add(tPixBase, uintptr(qy0*tStride))
		r1RowBase := unsafe.Add(tPixBase, uintptr(qy1*tStride))
		for dy := 0; dy < 4; dy++ {
			ry := y + dy
			rs := rows[ry]
			drow := dpix[ry*dstride : ry*dstride+w*4]
			d32 := unsafe.Slice((*uint32)(unsafe.Pointer(&drow[0])), w)
			dBase := unsafe.Pointer(&d32[0])

			if rs.clearLeft > 0 {
				clear(d32[:rs.clearLeft])
			}
			if rs.clearRight < int32(w) {
				clear(d32[rs.clearRight:])
			}
			for x := xStart; x < fastX0; x++ {
				sxFull := oxInt + x
				qx0 := clampInt(sxFull>>2, 0, maxBX)
				v0 := blendQuarterV(*(*uint32)(unsafe.Add(r0RowBase, uintptr(qx0*4))), *(*uint32)(unsafe.Add(r1RowBase, uintptr(qx0*4))), dy)
				if xMod := sxFull & 3; xMod == 0 {
					*(*uint32)(unsafe.Add(dBase, uintptr(x*4))) = v0
				} else {
					qx1 := clampInt(qx0+1, 0, maxBX)
					v1 := blendQuarterV(*(*uint32)(unsafe.Add(r0RowBase, uintptr(qx1*4))), *(*uint32)(unsafe.Add(r1RowBase, uintptr(qx1*4))), dy)
					*(*uint32)(unsafe.Add(dBase, uintptr(x*4))) = blendQuarterH(v0, v1, xMod)
				}
			}
			for x := vecEnd; x < xEnd; x++ {
				sxFull := oxInt + x
				qx0 := clampInt(sxFull>>2, 0, maxBX)
				v0 := blendQuarterV(*(*uint32)(unsafe.Add(r0RowBase, uintptr(qx0*4))), *(*uint32)(unsafe.Add(r1RowBase, uintptr(qx0*4))), dy)
				if xMod := sxFull & 3; xMod == 0 {
					*(*uint32)(unsafe.Add(dBase, uintptr(x*4))) = v0
				} else {
					qx1 := clampInt(qx0+1, 0, maxBX)
					v1 := blendQuarterV(*(*uint32)(unsafe.Add(r0RowBase, uintptr(qx1*4))), *(*uint32)(unsafe.Add(r1RowBase, uintptr(qx1*4))), dy)
					*(*uint32)(unsafe.Add(dBase, uintptr(x*4))) = blendQuarterH(v0, v1, xMod)
				}
			}
			if rs.hBevelIdx >= 0 {
				renderHBevelSpan(c, ry, int(rs.hBevelX0), int(rs.hBevelX1), &c.hBevels[rs.hBevelIdx], dBase)
			}
			if rs.bevelStart < rs.bevelEnd {
				renderBevelSpan(c, ry, rs, dBase)
			}
		}
	}
}

func renderBevelSpan(c *renderRowCfg, y int, rs rowSpan, dBase unsafe.Pointer) {
	bevels := c.bevels
	bPixBase := unsafe.Pointer(&c.bPix[0])
	bStride := c.bStride
	maxBX16, maxBY16 := c.maxBX16, c.maxBY16
	oxInt, oyInt := c.oxInt, c.oyInt
	inBounds := c.bevelInBounds
	hasVib := c.hasVib
	vib256 := c.vib256
	tintBaseR, tintBaseG, tintBaseB := c.tintBaseR, c.tintBaseG, c.tintBaseB

	baseY16 := (oyInt + y) << 2
	const shiftX = uint(2)
	strideU := uintptr(bStride)

	if inBounds {
		baseWY := int32(baseY16 & 15)
		baseRow0 := unsafe.Add(bPixBase, uintptr((baseY16>>4)*bStride))
		baseRow1 := unsafe.Add(baseRow0, strideU)
		for bi := rs.bevelStart; bi < rs.bevelEnd; bi++ {
			bs := &bevels[bi]
			baseX16 := (oxInt + int(bs.x)) << shiftX
			var r, g, bl int32
			if bs.hasDisp != 0 {
				if (bs.offRY | bs.offGY | bs.offBY) == 0 {
					// Straight vertical bevel fast-path: fy == baseY16 is constant for all 3 channels.
					fx := baseX16 + int(bs.offRX)
					wx := int32(fx & 15)
					off := uintptr((fx >> 4) * 4)
					p00 := int32(*(*uint8)(unsafe.Add(baseRow0, off)))
					p10 := int32(*(*uint8)(unsafe.Add(baseRow0, off+4)))
					p01 := int32(*(*uint8)(unsafe.Add(baseRow1, off)))
					p11 := int32(*(*uint8)(unsafe.Add(baseRow1, off+4)))
					top := (p00 << 4) + (p10-p00)*wx
					bot := (p01 << 4) + (p11-p01)*wx
					r = ((top << 4) + (bot-top)*baseWY + 128) >> 8

					fx = baseX16 + int(bs.offGX)
					wx = int32(fx & 15)
					off = uintptr((fx>>4)*4 + 1)
					p00 = int32(*(*uint8)(unsafe.Add(baseRow0, off)))
					p10 = int32(*(*uint8)(unsafe.Add(baseRow0, off+4)))
					p01 = int32(*(*uint8)(unsafe.Add(baseRow1, off)))
					p11 = int32(*(*uint8)(unsafe.Add(baseRow1, off+4)))
					top = (p00 << 4) + (p10-p00)*wx
					bot = (p01 << 4) + (p11-p01)*wx
					g = ((top << 4) + (bot-top)*baseWY + 128) >> 8

					fx = baseX16 + int(bs.offBX)
					wx = int32(fx & 15)
					off = uintptr((fx>>4)*4 + 2)
					p00 = int32(*(*uint8)(unsafe.Add(baseRow0, off)))
					p10 = int32(*(*uint8)(unsafe.Add(baseRow0, off+4)))
					p01 = int32(*(*uint8)(unsafe.Add(baseRow1, off)))
					p11 = int32(*(*uint8)(unsafe.Add(baseRow1, off+4)))
					top = (p00 << 4) + (p10-p00)*wx
					bot = (p01 << 4) + (p11-p01)*wx
					bl = ((top << 4) + (bot-top)*baseWY + 128) >> 8
				} else {
					fx := baseX16 + int(bs.offRX)
					fy := baseY16 + int(bs.offRY)
					wx := int32(fx & 15)
					wy := int32(fy & 15)
					r0 := uintptr((fy>>4)*bStride + (fx>>4)*4)
					p00 := int32(*(*uint8)(unsafe.Add(bPixBase, r0)))
					p10 := int32(*(*uint8)(unsafe.Add(bPixBase, r0+4)))
					p01 := int32(*(*uint8)(unsafe.Add(bPixBase, r0+strideU)))
					p11 := int32(*(*uint8)(unsafe.Add(bPixBase, r0+strideU+4)))
					top := (p00 << 4) + (p10-p00)*wx
					bot := (p01 << 4) + (p11-p01)*wx
					r = ((top << 4) + (bot-top)*wy + 128) >> 8

					fx = baseX16 + int(bs.offGX)
					fy = baseY16 + int(bs.offGY)
					wx = int32(fx & 15)
					wy = int32(fy & 15)
					r0 = uintptr((fy>>4)*bStride + (fx>>4)*4 + 1)
					p00 = int32(*(*uint8)(unsafe.Add(bPixBase, r0)))
					p10 = int32(*(*uint8)(unsafe.Add(bPixBase, r0+4)))
					p01 = int32(*(*uint8)(unsafe.Add(bPixBase, r0+strideU)))
					p11 = int32(*(*uint8)(unsafe.Add(bPixBase, r0+strideU+4)))
					top = (p00 << 4) + (p10-p00)*wx
					bot = (p01 << 4) + (p11-p01)*wx
					g = ((top << 4) + (bot-top)*wy + 128) >> 8

					fx = baseX16 + int(bs.offBX)
					fy = baseY16 + int(bs.offBY)
					wx = int32(fx & 15)
					wy = int32(fy & 15)
					r0 = uintptr((fy>>4)*bStride + (fx>>4)*4 + 2)
					p00 = int32(*(*uint8)(unsafe.Add(bPixBase, r0)))
					p10 = int32(*(*uint8)(unsafe.Add(bPixBase, r0+4)))
					p01 = int32(*(*uint8)(unsafe.Add(bPixBase, r0+strideU)))
					p11 = int32(*(*uint8)(unsafe.Add(bPixBase, r0+strideU+4)))
					top = (p00 << 4) + (p10-p00)*wx
					bot = (p01 << 4) + (p11-p01)*wx
					bl = ((top << 4) + (bot-top)*wy + 128) >> 8
				}
			} else {
				fx := baseX16 + int(bs.offGX)
				fy := baseY16 + int(bs.offGY)
				wx := uint32(fx & 15)
				wy := uint32(fy & 15)
				invWX := 16 - wx
				invWY := 16 - wy
				w00 := invWX * invWY
				w10 := wx * invWY
				w01 := invWX * wy
				w11 := wx * wy
				r0 := uintptr((fy>>4)*bStride + (fx>>4)*4)
				r1 := r0 + strideU
				p00 := *(*uint32)(unsafe.Add(bPixBase, r0))
				p10 := *(*uint32)(unsafe.Add(bPixBase, r0+4))
				p01 := *(*uint32)(unsafe.Add(bPixBase, r1))
				p11 := *(*uint32)(unsafe.Add(bPixBase, r1+4))
				rb := (p00&0x00FF00FF)*w00 + (p10&0x00FF00FF)*w10 + (p01&0x00FF00FF)*w01 + (p11&0x00FF00FF)*w11 + 0x00800080
				r = int32((rb >> 8) & 0xFF)
				bl = int32((rb >> 24) & 0xFF)
				g = int32((((p00>>8)&0xFF)*w00 + ((p10>>8)&0xFF)*w10 + ((p01>>8)&0xFF)*w01 + ((p11>>8)&0xFF)*w11 + 128) >> 8)
			}

			*(*uint32)(unsafe.Add(dBase, uintptr(bs.x)*4)) = shadeBevelSample(
				r, g, bl, int(bs.x), y, bs, hasVib, vib256, tintBaseR, tintBaseG, tintBaseB,
			)
		}
		return
	}

	for bi := rs.bevelStart; bi < rs.bevelEnd; bi++ {
		bs := &bevels[bi]
		baseX16 := (oxInt + int(bs.x)) << shiftX
		var r, g, bl int32
		if bs.hasDisp != 0 {
			r = sampleCh16(bPixBase, bStride, maxBX16, maxBY16, baseX16+int(bs.offRX), baseY16+int(bs.offRY), 0)
			g = sampleCh16(bPixBase, bStride, maxBX16, maxBY16, baseX16+int(bs.offGX), baseY16+int(bs.offGY), 1)
			bl = sampleCh16(bPixBase, bStride, maxBX16, maxBY16, baseX16+int(bs.offBX), baseY16+int(bs.offBY), 2)
		} else {
			r, g, bl = sampleRGB16(bPixBase, bStride, maxBX16, maxBY16, baseX16+int(bs.offGX), baseY16+int(bs.offGY))
		}
		*(*uint32)(unsafe.Add(dBase, uintptr(bs.x)*4)) = shadeBevelSample(
			r, g, bl, int(bs.x), y, bs, hasVib, vib256, tintBaseR, tintBaseG, tintBaseB,
		)
	}
}

type lgWorkerTask struct {
	kind    uint8
	cfg     *renderRowCfg
	blurCfg *blurRowCfg
	y0      int
	y1      int
	yStep   int
}

type lgWorkerSlot struct {
	task   lgWorkerTask
	parked atomic.Int32
	wake   chan struct{}
	_      [64]byte // cache-line padding to eliminate false sharing
}

type lgRowWorkerPool struct {
	mu      sync.Mutex
	workers int

	gen     atomic.Uint64
	_       [56]byte
	pending atomic.Int32
	_       [60]byte
	active  atomic.Int32
	_       [60]byte
	slots   []lgWorkerSlot
}

var (
	globalLGPoolOnce sync.Once
	globalLGPool     lgRowWorkerPool
)

func execLGTask(task lgWorkerTask) {
	switch task.kind {
	case taskRender:
		renderLiquidGlassRows(task.cfg, task.y0, task.y1, task.yStep)
	case taskRenderQuad:
		renderLiquidGlassBalanced(task.cfg, task.y0, task.yStep)
	case taskDownsample:
		downsampleHalfSubrectRows(task.blurCfg, task.y0, task.y1)
	case taskDownsampleQuarter:
		downsampleQuarterSubrectRows(task.blurCfg, task.y0, task.y1)
	case taskKawase:
		kawasePassU32Rows(task.blurCfg, task.y0, task.y1)
	case taskTintHalf:
		tintHalfRows(task.blurCfg, task.y0, task.y1)
	case taskUpsample2x:
		upsample2xSubrectRows(task.blurCfg, task.y0, task.y1)
	}
}

func getLGRowPool() *lgRowWorkerPool {
	globalLGPoolOnce.Do(func() {
		w := min(max(runtime.GOMAXPROCS(0), 1), 16)
		globalLGPool.workers = w
		if w > 1 {
			globalLGPool.slots = make([]lgWorkerSlot, w-1)
			for i := 0; i < w-1; i++ {
				globalLGPool.slots[i].wake = make(chan struct{}, 1)
				go func(slotIdx int) {
					slot := &globalLGPool.slots[slotIdx]
					var nextGen uint64 = 1
					for {
						// Lock-free short PAUSE spin (~1 us), then per-slot park (0 shared mutexes, 0% idle CPU).
						spins := 0
						for globalLGPool.gen.Load() < nextGen {
							spins++
							if spins < 64 {
								cpuPause()
								continue
							}
							slot.parked.Store(1)
							if globalLGPool.gen.Load() < nextGen {
								<-slot.wake
							}
							slot.parked.Store(0)
							spins = 0
						}
						if slotIdx < int(globalLGPool.active.Load()) {
							execLGTask(slot.task)
							globalLGPool.pending.Add(-1)
						}
						nextGen++
					}
				}(i)
			}
		}
	})
	return &globalLGPool
}

// dispatch wakes worker slots [0..dispatched) via lock-free atomic generation
// barrier (per-slot wake only when parked), runs localTask, and waits.
func (p *lgRowWorkerPool) dispatch(dispatched int, localTask lgWorkerTask) {
	if dispatched > 0 {
		p.active.Store(int32(dispatched))
		p.pending.Store(int32(dispatched))
		p.gen.Add(1)
		for i := 0; i < dispatched; i++ {
			if p.slots[i].parked.Load() != 0 {
				select {
				case p.slots[i].wake <- struct{}{}:
				default:
				}
			}
		}
	}
	execLGTask(localTask)
	if dispatched > 0 {
		spins := 0
		for p.pending.Load() > 0 {
			spins++
			if spins < 256 {
				cpuPause()
			} else {
				runtime.Gosched()
				spins = 0
			}
		}
	}
}

func dispatchBlurRows(kind uint8, bcfg *blurRowCfg, h int, parallel bool) {
	if parallel {
		pool := getLGRowPool()
		if pool.workers > 1 && pool.mu.TryLock() {
			workers := pool.workers
			chunk := (h + workers - 1) / workers
			dispatched := 0
			for w := 1; w < workers; w++ {
				s0 := w * chunk
				if s0 >= h {
					break
				}
				s1 := min(s0+chunk, h)
				pool.slots[w-1].task = lgWorkerTask{kind: kind, blurCfg: bcfg, y0: s0, y1: s1}
				dispatched++
			}
			pool.dispatch(dispatched, lgWorkerTask{kind: kind, blurCfg: bcfg, y0: 0, y1: min(chunk, h)})
			pool.mu.Unlock()
			return
		}
	}
	execLGTask(lgWorkerTask{kind: kind, blurCfg: bcfg, y0: 0, y1: h})
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampByteI32(v int32) int32 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
}

func sampleRGB16Fast(pixBase unsafe.Pointer, stride, fx16, fy16 int) (r, g, b int32) {
	x0 := fx16 >> 4
	y0 := fy16 >> 4
	wx := uint32(fx16 & 15)
	wy := uint32(fy16 & 15)
	r0 := uintptr(y0*stride + x0*4)
	if wx == 0 && wy == 0 {
		px := *(*uint32)(unsafe.Add(pixBase, r0))
		return int32(px & 0xFF), int32((px >> 8) & 0xFF), int32((px >> 16) & 0xFF)
	}
	invWX := 16 - wx
	invWY := 16 - wy
	w00 := invWX * invWY
	w10 := wx * invWY
	w01 := invWX * wy
	w11 := wx * wy

	r1 := r0 + uintptr(stride)
	p00 := *(*uint32)(unsafe.Add(pixBase, r0))
	p10 := *(*uint32)(unsafe.Add(pixBase, r0+4))
	p01 := *(*uint32)(unsafe.Add(pixBase, r1))
	p11 := *(*uint32)(unsafe.Add(pixBase, r1+4))

	// SWAR RB packed bilinear (max 255*256 = 65280 <= 65535, 0 overflow!).
	rb := (p00&0x00FF00FF)*w00 + (p10&0x00FF00FF)*w10 + (p01&0x00FF00FF)*w01 + (p11&0x00FF00FF)*w11 + 0x00800080
	r = int32((rb >> 8) & 0xFF)
	b = int32((rb >> 24) & 0xFF)
	g = int32((((p00>>8)&0xFF)*w00 + ((p10>>8)&0xFF)*w10 + ((p01>>8)&0xFF)*w01 + ((p11>>8)&0xFF)*w11 + 128) >> 8)
	return r, g, b
}

func sampleCh16(pixBase unsafe.Pointer, stride, maxX16, maxY16, fx16, fy16, ch int) int32 {
	if fx16 < 0 {
		fx16 = 0
	} else if fx16 > maxX16 {
		fx16 = maxX16
	}
	if fy16 < 0 {
		fy16 = 0
	} else if fy16 > maxY16 {
		fy16 = maxY16
	}
	x0 := fx16 >> 4
	y0 := fy16 >> 4
	wx := int32(fx16 & 15)
	wy := int32(fy16 & 15)
	x1 := x0 + 1
	if x0<<4 >= maxX16 {
		x1 = x0
	}
	y1 := y0 + 1
	if y0<<4 >= maxY16 {
		y1 = y0
	}
	r0 := uintptr(y0*stride + ch)
	r1 := uintptr(y1*stride + ch)
	c0 := uintptr(x0 * 4)
	c1 := uintptr(x1 * 4)
	p00 := int32(*(*uint8)(unsafe.Add(pixBase, r0+c0)))
	p10 := int32(*(*uint8)(unsafe.Add(pixBase, r0+c1)))
	p01 := int32(*(*uint8)(unsafe.Add(pixBase, r1+c0)))
	p11 := int32(*(*uint8)(unsafe.Add(pixBase, r1+c1)))
	invWX := 16 - wx
	top := p00*invWX + p10*wx
	bot := p01*invWX + p11*wx
	return (top*(16-wy) + bot*wy + 128) >> 8
}

func sampleRGB16(pixBase unsafe.Pointer, stride, maxX16, maxY16, fx16, fy16 int) (r, g, b int32) {
	if fx16 < 0 {
		fx16 = 0
	} else if fx16 > maxX16 {
		fx16 = maxX16
	}
	if fy16 < 0 {
		fy16 = 0
	} else if fy16 > maxY16 {
		fy16 = maxY16
	}
	x0 := fx16 >> 4
	y0 := fy16 >> 4
	wx := int32(fx16 & 15)
	wy := int32(fy16 & 15)
	x1 := x0 + 1
	if x0<<4 >= maxX16 {
		x1 = x0
	}
	y1 := y0 + 1
	if y0<<4 >= maxY16 {
		y1 = y0
	}
	invWX := 16 - wx
	invWY := 16 - wy
	w00 := invWX * invWY
	w10 := wx * invWY
	w01 := invWX * wy
	w11 := wx * wy

	r0 := uintptr(y0 * stride)
	r1 := uintptr(y1 * stride)
	c0 := uintptr(x0 * 4)
	c1 := uintptr(x1 * 4)
	p00 := *(*uint32)(unsafe.Add(pixBase, r0+c0))
	p10 := *(*uint32)(unsafe.Add(pixBase, r0+c1))
	p01 := *(*uint32)(unsafe.Add(pixBase, r1+c0))
	p11 := *(*uint32)(unsafe.Add(pixBase, r1+c1))

	r = (int32(p00&0xFF)*w00 + int32(p10&0xFF)*w10 + int32(p01&0xFF)*w01 + int32(p11&0xFF)*w11 + 128) >> 8
	g = (int32((p00>>8)&0xFF)*w00 + int32((p10>>8)&0xFF)*w10 + int32((p01>>8)&0xFF)*w01 + int32((p11>>8)&0xFF)*w11 + 128) >> 8
	b = (int32((p00>>16)&0xFF)*w00 + int32((p10>>16)&0xFF)*w10 + int32((p01>>16)&0xFF)*w01 + int32((p11>>16)&0xFF)*w11 + 128) >> 8
	return r, g, b
}
