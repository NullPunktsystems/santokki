// SPDX-License-Identifier: Unlicense OR MIT

package liquidglass

import (
	"image"
	"runtime"
	"sync"
	"unsafe"
)

type renderRowCfg struct {
	sz                 image.Point
	dpix               []byte
	dstride            int
	rows               []rowSpan
	bevels             []bevelSample
	bPix               []byte // raw blurred (or backdrop) for bevel refraction
	bStride            int
	tPix               []byte // pre-tinted half-res bufC for ultra-fast SWAR flat interior
	tStride            int
	bw, bh             int
	maxBX16, maxBY16   int
	oxInt, oyInt       int // origin - sampleOff in full-res pixels
	isHalfSample       bool
	isIdentityInterior bool
	bevelInBounds      bool
	hasVib             bool
	vib256             int32
	c0, c1             int32 // pre-folded vibrancy*invA coefficients
	invA256            int32
	tintR256           int32
	tintG256           int32
	tintB256           int32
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
	isHalf := c.isHalfSample
	isIdent := c.isIdentityInterior
	inBounds := c.bevelInBounds
	hasVib := c.hasVib
	c0, c1 := c.c0, c.c1
	invA256 := c.invA256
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

			if isHalf {
				hy0 := clampInt(syFull>>1, 0, maxBY)
				oddY := (syFull & 1) != 0
				r0Base := unsafe.Add(tPixBase, uintptr(hy0*tStride))

				// Compute branch-free fast span [fastX0, fastX1) where sxFull is even and hx0+1 < bw.
				fastX0 := xStart
				if oxInt+fastX0 < 0 {
					fastX0 = -oxInt
				}
				if ((oxInt + fastX0) & 1) != 0 {
					fastX0++
				}
				fastX1 := min(xEnd, (bw-1)*2-oxInt)
				if fastX1 < fastX0 {
					fastX1 = fastX0
				}
				// Ensure even number of pixels in fast span so each step writes 64 bits (2 pixels).
				fastX1 = fastX0 + ((fastX1 - fastX0) &^ 1)

				if !oddY {
					for x := xStart; x < min(fastX0, xEnd); x++ {
						sxFull := oxInt + x
						hx0 := clampInt(sxFull>>1, 0, maxBX)
						p0 := *(*uint32)(unsafe.Add(r0Base, uintptr(hx0*4)))
						if (sxFull & 1) == 0 {
							*(*uint32)(unsafe.Add(dBase, uintptr(x*4))) = p0
						} else {
							p1 := *(*uint32)(unsafe.Add(r0Base, uintptr(clampInt(hx0+1, 0, maxBX)*4)))
							*(*uint32)(unsafe.Add(dBase, uintptr(x*4))) = avgSWARUp(p0, p1)
						}
					}
					if fastX0 < fastX1 {
						hx := (oxInt + fastX0) >> 1
						x := fastX0
						if useAVX2 && (fastX1-x) >= 16 {
							nHalf := ((fastX1 - x) >> 1) &^ 7
							upsample2xEvenAVX2(
								(*byte)(unsafe.Add(dBase, uintptr(x*4))),
								(*byte)(unsafe.Add(r0Base, uintptr(hx*4))),
								nHalf,
							)
							hx += nHalf
							x += nHalf << 1
						}
						if x < fastX1 {
							p0 := *(*uint32)(unsafe.Add(r0Base, uintptr(hx*4)))
							for ; x < fastX1; x += 2 {
								hx++
								p1 := *(*uint32)(unsafe.Add(r0Base, uintptr(hx*4)))
								*(*uint64)(unsafe.Add(dBase, uintptr(x*4))) = uint64(p0) | (uint64(avgSWARUp(p0, p1)) << 32)
								p0 = p1
							}
						}
					}
					for x := max(fastX1, xStart); x < xEnd; x++ {
						sxFull := oxInt + x
						hx0 := clampInt(sxFull>>1, 0, maxBX)
						p0 := *(*uint32)(unsafe.Add(r0Base, uintptr(hx0*4)))
						if (sxFull & 1) == 0 {
							*(*uint32)(unsafe.Add(dBase, uintptr(x*4))) = p0
						} else {
							p1 := *(*uint32)(unsafe.Add(r0Base, uintptr(clampInt(hx0+1, 0, maxBX)*4)))
							*(*uint32)(unsafe.Add(dBase, uintptr(x*4))) = avgSWARUp(p0, p1)
						}
					}
				} else {
					hy1 := clampInt(hy0+1, 0, maxBY)
					r1Base := unsafe.Add(tPixBase, uintptr(hy1*tStride))
					for x := xStart; x < min(fastX0, xEnd); x++ {
						sxFull := oxInt + x
						hx0 := clampInt(sxFull>>1, 0, maxBX)
						v0 := avgSWARUp(*(*uint32)(unsafe.Add(r0Base, uintptr(hx0*4))), *(*uint32)(unsafe.Add(r1Base, uintptr(hx0*4))))
						if (sxFull & 1) == 0 {
							*(*uint32)(unsafe.Add(dBase, uintptr(x*4))) = v0
						} else {
							hx1 := clampInt(hx0+1, 0, maxBX)
							v1 := avgSWARUp(*(*uint32)(unsafe.Add(r0Base, uintptr(hx1*4))), *(*uint32)(unsafe.Add(r1Base, uintptr(hx1*4))))
							*(*uint32)(unsafe.Add(dBase, uintptr(x*4))) = avgSWARUp(v0, v1)
						}
					}
					if fastX0 < fastX1 {
						hx := (oxInt + fastX0) >> 1
						x := fastX0
						if useAVX2 && (fastX1-x) >= 16 {
							nHalf := ((fastX1 - x) >> 1) &^ 7
							upsample2xOddAVX2(
								(*byte)(unsafe.Add(dBase, uintptr(x*4))),
								(*byte)(unsafe.Add(r0Base, uintptr(hx*4))),
								(*byte)(unsafe.Add(r1Base, uintptr(hx*4))),
								nHalf,
							)
							hx += nHalf
							x += nHalf << 1
						}
						if x < fastX1 {
							v0 := avgSWARUp(*(*uint32)(unsafe.Add(r0Base, uintptr(hx*4))), *(*uint32)(unsafe.Add(r1Base, uintptr(hx*4))))
							for ; x < fastX1; x += 2 {
								hx++
								v1 := avgSWARUp(*(*uint32)(unsafe.Add(r0Base, uintptr(hx*4))), *(*uint32)(unsafe.Add(r1Base, uintptr(hx*4))))
								*(*uint64)(unsafe.Add(dBase, uintptr(x*4))) = uint64(v0) | (uint64(avgSWARUp(v0, v1)) << 32)
								v0 = v1
							}
						}
					}
					for x := max(fastX1, xStart); x < xEnd; x++ {
						sxFull := oxInt + x
						hx0 := clampInt(sxFull>>1, 0, maxBX)
						v0 := avgSWARUp(*(*uint32)(unsafe.Add(r0Base, uintptr(hx0*4))), *(*uint32)(unsafe.Add(r1Base, uintptr(hx0*4))))
						if (sxFull & 1) == 0 {
							*(*uint32)(unsafe.Add(dBase, uintptr(x*4))) = v0
						} else {
							hx1 := clampInt(hx0+1, 0, maxBX)
							v1 := avgSWARUp(*(*uint32)(unsafe.Add(r0Base, uintptr(hx1*4))), *(*uint32)(unsafe.Add(r1Base, uintptr(hx1*4))))
							*(*uint32)(unsafe.Add(dBase, uintptr(x*4))) = avgSWARUp(v0, v1)
						}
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

		// 2. Curved bevel rim samples (12.4 fixed-point Snell refraction + rim-only
		// dispersion + backdrop-lit adaptive specular rim, 0 floats!).
		if rs.bevelStart < rs.bevelEnd {
			var baseY16 int
			shiftX := uint(4)
			if isHalf {
				baseY16 = (oyInt + y) << 3
				shiftX = 3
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
						r, g, bl = sampleRGB16Fast(bPixBase, bStride, baseX16+int(bs.offGX), baseY16+int(bs.offGY))
					}

					luma := (54*r + 183*g + 19*bl) >> 8
					if hasVib {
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
					} else {
						r = (r*invA256 + tintR256 + 128) >> 8
						g = (g*invA256 + tintG256 + 128) >> 8
						bl = (bl*invA256 + tintB256 + 128) >> 8
					}

					if cm := int32(bs.causticMul); cm < 255 {
						r = (r * cm) >> 8
						g = (g * cm) >> 8
						bl = (bl * cm) >> 8
					}

					if (bs.rimAmbient | bs.rimAdaptive) != 0 {
						gate := int32(lumaGateLUT[luma&255])
						rimTotal := int32(bs.rimAmbient) + ((int32(bs.rimAdaptive) * gate) >> 8)
						r += (rimTotal * (179 + ((r * 77) >> 8))) >> 8
						g += (rimTotal * (179 + ((g * 77) >> 8))) >> 8
						bl += (rimTotal * (179 + ((bl * 77) >> 8))) >> 8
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

					alpha := uint32(255)
					if bs.cov < 255 {
						cov := int32(bs.cov)
						r = (r*cov + 128) >> 8
						g = (g*cov + 128) >> 8
						bl = (bl*cov + 128) >> 8
						alpha = uint32(bs.cov)
					}
					*(*uint32)(unsafe.Add(dBase, uintptr(bs.x)*4)) = uint32(r) | (uint32(g) << 8) | (uint32(bl) << 16) | (alpha << 24)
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

					luma := (54*r + 183*g + 19*bl) >> 8
					if hasVib {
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
					} else {
						r = (r*invA256 + tintR256 + 128) >> 8
						g = (g*invA256 + tintG256 + 128) >> 8
						bl = (bl*invA256 + tintB256 + 128) >> 8
					}

					if cm := int32(bs.causticMul); cm < 255 {
						r = (r * cm) >> 8
						g = (g * cm) >> 8
						bl = (bl * cm) >> 8
					}

					if (bs.rimAmbient | bs.rimAdaptive) != 0 {
						gate := int32(lumaGateLUT[luma&255])
						rimTotal := int32(bs.rimAmbient) + ((int32(bs.rimAdaptive) * gate) >> 8)
						r += (rimTotal * (179 + ((r * 77) >> 8))) >> 8
						g += (rimTotal * (179 + ((g * 77) >> 8))) >> 8
						bl += (rimTotal * (179 + ((bl * 77) >> 8))) >> 8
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

					alpha := uint32(255)
					if bs.cov < 255 {
						cov := int32(bs.cov)
						r = (r*cov + 128) >> 8
						g = (g*cov + 128) >> 8
						bl = (bl*cov + 128) >> 8
						alpha = uint32(bs.cov)
					}
					*(*uint32)(unsafe.Add(dBase, uintptr(bs.x)*4)) = uint32(r) | (uint32(g) << 8) | (uint32(bl) << 16) | (alpha << 24)
				}
			}
		}
	}
}

const (
	taskRender uint8 = iota
	taskDownsample
	taskKawase
	taskTintHalf
)

type lgWorkerTask struct {
	kind    uint8
	cfg     *renderRowCfg
	blurCfg *blurRowCfg
	y0      int
	y1      int
	yStep   int
}

type lgRowWorkerPool struct {
	mu      sync.Mutex
	workers int
	ch      []chan lgWorkerTask
	done    []chan struct{}
}

var (
	globalLGPoolOnce sync.Once
	globalLGPool     lgRowWorkerPool
)

func getLGRowPool() *lgRowWorkerPool {
	globalLGPoolOnce.Do(func() {
		w := min(max(runtime.GOMAXPROCS(0), 1), 8)
		globalLGPool.workers = w
		if w > 1 {
			globalLGPool.ch = make([]chan lgWorkerTask, w-1)
			globalLGPool.done = make([]chan struct{}, w-1)
			for i := 0; i < w-1; i++ {
				ch := make(chan lgWorkerTask, 1)
				dn := make(chan struct{}, 1)
				globalLGPool.ch[i] = ch
				globalLGPool.done[i] = dn
				go func(in chan lgWorkerTask, out chan struct{}) {
					for task := range in {
						switch task.kind {
						case taskRender:
							renderLiquidGlassRows(task.cfg, task.y0, task.y1, task.yStep)
						case taskDownsample:
							downsampleHalfSubrectRows(task.blurCfg, task.y0, task.y1)
						case taskKawase:
							kawasePassU32Rows(task.blurCfg, task.y0, task.y1)
						case taskTintHalf:
							tintHalfRows(task.blurCfg, task.y0, task.y1)
						}
						out <- struct{}{}
					}
				}(ch, dn)
			}
		}
	})
	return &globalLGPool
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
				pool.ch[w-1] <- lgWorkerTask{kind: kind, blurCfg: bcfg, y0: s0, y1: s1}
				dispatched++
			}
			switch kind {
			case taskDownsample:
				downsampleHalfSubrectRows(bcfg, 0, min(chunk, h))
			case taskKawase:
				kawasePassU32Rows(bcfg, 0, min(chunk, h))
			case taskTintHalf:
				tintHalfRows(bcfg, 0, min(chunk, h))
			}
			for w := 0; w < dispatched; w++ {
				<-pool.done[w]
			}
			pool.mu.Unlock()
			return
		}
	}
	switch kind {
	case taskDownsample:
		downsampleHalfSubrectRows(bcfg, 0, h)
	case taskKawase:
		kawasePassU32Rows(bcfg, 0, h)
	case taskTintHalf:
		tintHalfRows(bcfg, 0, h)
	}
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
