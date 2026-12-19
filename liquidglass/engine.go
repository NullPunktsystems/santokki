// SPDX-License-Identifier: Unlicense OR MIT

package liquidglass

import (
	"image"
	"math"
	"runtime"
	"sync"
	"unsafe"
)

var (
	circleMapLUT [257]float32
	lumaGateLUT  [256]uint8
)

func init() {
	for i := 0; i <= 256; i++ {
		u := float64(i) / 256.0
		v := 1.0 - u*u
		if v < 0 {
			v = 0
		}
		circleMapLUT[i] = float32(1.0 - math.Sqrt(v))
	}
	for i := 0; i < 256; i++ {
		luma := float64(i) / 255.0
		// Smoothstep(0.03, 0.72, luma): dim on pure black, blazing where bright ribbons cross rim.
		t := (luma - 0.03) / (0.72 - 0.03)
		if t < 0 {
			t = 0
		} else if t > 1 {
			t = 1
		}
		s := t * t * (3.0 - 2.0*t)
		lumaGateLUT[i] = uint8(s*255.0 + 0.5)
	}
}

// Compact 20-byte precomputed bevel sample (high L1/L2 cache density).
type bevelSample struct {
	x           int16
	offRX       int16 // 12.4 fixed-point offset in sampleImg coordinates
	offRY       int16
	offGX       int16
	offGY       int16
	offBX       int16
	offBY       int16
	rimAmbient  uint8 // subtle base rim wire on pure black backdrop (0..255)
	rimAdaptive uint8 // backdrop-lit adaptive rim boost (0..255)
	causticMul  uint8 // 0..255 (255 = 1.0)
	cov         uint8 // 0..255 (255 = 1.0)
	hasDisp     uint8
	_           uint8
}

type rowSpan struct {
	bevelStart int32
	bevelEnd   int32
	flatX0     int32
	flatX1     int32
	clearLeft  int32 // pixels [0, clearLeft) outside rounded corner
	clearRight int32 // pixels [clearRight, w) outside rounded corner
}

type planKey struct {
	w, h   int
	params Params
}

type lensPlan struct {
	key          planKey
	rows         []rowSpan
	bevels       []bevelSample
	minSampleX16 int // min (x<<shift + offX) across all bevel samples
	maxSampleX16 int // max (x<<shift + offX) across all bevel samples
	minSampleY16 int // min (y<<shift + offY) across all bevel samples
	maxSampleY16 int // max (y<<shift + offY) across all bevel samples
}

// Engine is a reusable, bit-deterministic, 0-alloc per-frame CPU Liquid Glass
// renderer implementing exact SDF bevel normals, Snell's-law refraction,
// rim chromatic dispersion, Schlick Fresnel specular highlights, backdrop-lit
// adaptive rim lighting, and Dual-Kawase blur.
// Safe for concurrent use from multiple goroutines.
type Engine struct {
	mu   sync.Mutex
	blur DualKawaseBlur
	plan lensPlan
	cfg  renderRowCfg
}

// NewEngine creates a reusable Liquid Glass rendering engine.
func NewEngine() *Engine {
	return &Engine{}
}

// EvalSDF evaluates the analytical rounded-box or squircle signed distance field
// and unit outward 2D gradient at local coordinates (lx, ly) inside a box of size (w, h).
// Uses zero-math.Pow fast paths for n=2 (rounded box), n=3, and n=4 (Apple squircle).
func EvalSDF(lx, ly, w, h, radius, squircleN float32) (sd, gx, gy float32) {
	halfW := w * 0.5
	halfH := h * 0.5
	px := lx + 0.5 - halfW
	py := ly + 0.5 - halfH

	sx := float32(1.0)
	ax := px
	if ax < 0 {
		ax = -ax
		sx = -1.0
	}
	sy := float32(1.0)
	ay := py
	if ay < 0 {
		ay = -ay
		sy = -1.0
	}

	bx := halfW - radius
	by := halfH - radius
	qx := ax - bx
	qy := ay - by

	if qx > 0 && qy > 0 {
		if squircleN <= 2.01 {
			d := float32(math.Sqrt(float64(qx*qx + qy*qy)))
			sd = d - radius
			if d > 1e-6 {
				invD := 1.0 / d
				gx = sx * qx * invD
				gy = sy * qy * invD
			}
			return sd, gx, gy
		}
		if squircleN >= 3.99 && squircleN <= 4.01 {
			qx2 := float64(qx) * float64(qx)
			qy2 := float64(qy) * float64(qy)
			d := math.Sqrt(math.Sqrt(qx2*qx2 + qy2*qy2))
			sd = float32(d) - radius
			dx := qx2 * float64(qx)
			dy := qy2 * float64(qy)
			gl := math.Sqrt(dx*dx + dy*dy)
			if gl > 1e-9 {
				invG := 1.0 / gl
				gx = sx * float32(dx*invG)
				gy = sy * float32(dy*invG)
			}
			return sd, gx, gy
		}
		if squircleN >= 2.99 && squircleN <= 3.01 {
			qx64 := float64(qx)
			qy64 := float64(qy)
			d := math.Cbrt(qx64*qx64*qx64 + qy64*qy64*qy64)
			sd = float32(d) - radius
			dx := qx64 * qx64
			dy := qy64 * qy64
			gl := math.Sqrt(dx*dx + dy*dy)
			if gl > 1e-9 {
				invG := 1.0 / gl
				gx = sx * float32(dx*invG)
				gy = sy * float32(dy*invG)
			}
			return sd, gx, gy
		}
		n := float64(squircleN)
		qxN := math.Pow(float64(qx), n)
		qyN := math.Pow(float64(qy), n)
		d := math.Pow(qxN+qyN, 1.0/n)
		sd = float32(d) - radius
		dx := math.Pow(float64(qx), n-1.0)
		dy := math.Pow(float64(qy), n-1.0)
		gl := math.Hypot(dx, dy)
		if gl > 1e-9 {
			gx = sx * float32(dx/gl)
			gy = sy * float32(dy/gl)
		}
		return sd, gx, gy
	}

	if qx > qy {
		return qx - radius, sx, 0
	}
	return qy - radius, 0, sy
}

// EvalSnellOffset computes the 2D UV refraction displacement (in pixels) for
// an incoming orthographic view ray I = (0, 0, -1) refracting through 3D surface
// normal (nx, ny, nz) with index of refraction ior and glass thickness.
func EvalSnellOffset(nx, ny, nz, ior, thickness float32) (dx, dy float32) {
	if ior <= 1.0001 || thickness <= 0 {
		return 0, 0
	}
	eta := 1.0 / ior
	cosI := nz
	k := 1.0 - eta*eta*(1.0-cosI*cosI)
	if k < 0 {
		k = 0
	}
	coeff := eta*cosI - float32(math.Sqrt(float64(k)))
	tx := coeff * nx
	ty := coeff * ny
	tz := -eta + coeff*nz
	denom := -tz
	if denom < 0.25 {
		denom = 0.25
	}
	scale := thickness / denom
	return tx * scale, ty * scale
}

func circleMapFast(u float32) float32 {
	if u <= 0 {
		return 0
	}
	if u >= 1 {
		return 1
	}
	idx := u * 256.0
	i := int(idx)
	f := idx - float32(i)
	return circleMapLUT[i] + (circleMapLUT[i+1]-circleMapLUT[i])*f
}

// EvalBevelOptics evaluates the 3D spherical-meniscus bevel normal using the
// LUT-accelerated circular profile circleMap(u) = 1 - sqrt(1 - u^2) for deep
// perimeter refraction curving, Schlick Fresnel reflectance, and razor-sharp
// ~1.15px double-sided specular rim wire.
func EvalBevelOptics(sd, gx, gy float32, p Params) (nx, ny, nz, u, fresnel, spec, caustic float32) {
	edgeDist := -sd
	if edgeDist < 0 {
		edgeDist = 0
	}
	if edgeDist >= p.BevelWidth {
		return 0, 0, 1, 0, p.FresnelF0, 0, 0
	}
	u = 1.0 - edgeDist/p.BevelWidth
	circleU := circleMapFast(u)
	sinT := circleU * 0.88
	cosT := float32(math.Sqrt(float64(max(0.0, 1.0-sinT*sinT))))
	nx = gx * sinT
	ny = gy * sinT
	nz = cosT

	om := 1.0 - cosT
	om2 := om * om
	om5 := om2 * om2 * om
	fresnel = p.FresnelF0 + (1.0-p.FresnelF0)*om5

	rimWire := float32(math.Exp(float64(-edgeDist / 1.15)))
	const lDiag = float32(0.70710678)
	align := gx*(-lDiag) + gy*(-lDiag)
	var diagCatch float32
	if align > 0 {
		diagCatch = align * float32(math.Sqrt(float64(align)))
	} else {
		a := -align
		diagCatch = a * float32(math.Sqrt(float64(a))) * 0.85
	}
	spec = (0.14 + 0.86*diagCatch) * rimWire * p.SpecularStrength
	caustic = p.CausticStrength * (4.0 * circleU * (1.0 - circleU)) * (0.5 - 0.5*align)
	return nx, ny, nz, u, fresnel, spec, caustic
}

func toFixed16(v float32) int16 {
	s := v * 16.0
	if s > 32767 {
		return 32767
	}
	if s < -32768 {
		return -32768
	}
	if s >= 0 {
		return int16(s + 0.5)
	}
	return int16(s - 0.5)
}

func (e *Engine) ensurePlan(w, h int, p Params) *lensPlan {
	key := planKey{w: w, h: h, params: p}
	if e.plan.key == key && len(e.plan.rows) == h {
		return &e.plan
	}
	e.plan.key = key
	if cap(e.plan.rows) < h {
		e.plan.rows = make([]rowSpan, h)
	} else {
		e.plan.rows = e.plan.rows[:h]
	}
	e.plan.bevels = e.plan.bevels[:0]
	e.plan.minSampleX16 = math.MaxInt
	e.plan.maxSampleX16 = math.MinInt
	e.plan.minSampleY16 = math.MaxInt
	e.plan.maxSampleY16 = math.MinInt

	fw, fh := float32(w), float32(h)
	hasDisp := p.Dispersion > 1e-4
	iorR := max(1.0, p.IOR-p.Dispersion)
	iorG := p.IOR
	iorB := p.IOR + p.Dispersion
	sampleScale := float32(1.0)
	shift := 4
	if p.BlurPasses > 0 {
		sampleScale = 0.5
		shift = 3
	}
	specScale := float32(255.0)
	if p.Theme == ThemeTechnicalDaylight {
		specScale = 230.0
	}
	gradR := min(p.CornerRadius*1.5, min(fw, fh)*0.5)

	// Fast interior bounding box where sd is guaranteed <= -BevelWidth.
	inset := int(math.Ceil(float64(max(p.CornerRadius, p.BevelWidth)))) + 2
	innerX0 := inset
	innerX1 := w - inset
	innerY0 := inset
	innerY1 := h - inset
	hasFastCore := innerX0 < innerX1 && innerY0 < innerY1

	const lDiag = float32(0.70710678)

	for y := 0; y < h; y++ {
		ly := float32(y)
		bStart := int32(len(e.plan.bevels))
		flatX0 := int32(w)
		flatX1 := int32(0)
		firstIn := int32(w)
		lastIn := int32(0)

		inCoreY := hasFastCore && y >= innerY0 && y < innerY1

		for x := 0; x < w; x++ {
			if inCoreY && x == innerX0 {
				if int32(innerX0) < flatX0 {
					flatX0 = int32(innerX0)
				}
				if int32(innerX1) > flatX1 {
					flatX1 = int32(innerX1)
				}
				if int32(innerX0) < firstIn {
					firstIn = int32(innerX0)
				}
				if int32(innerX1) > lastIn {
					lastIn = int32(innerX1)
				}
				x = innerX1 - 1
				continue
			}

			sd, _, _ := EvalSDF(float32(x), ly, fw, fh, p.CornerRadius, p.SquircleN)
			if sd >= 0.5 {
				continue
			}
			if int32(x) < firstIn {
				firstIn = int32(x)
			}
			if int32(x+1) > lastIn {
				lastIn = int32(x + 1)
			}
			cov := clamp32(0.5-sd, 0, 1)
			edgeDist := -sd
			if edgeDist >= p.BevelWidth && cov >= 0.999 {
				if int32(x) < flatX0 {
					flatX0 = int32(x)
				}
				if int32(x+1) > flatX1 {
					flatX1 = int32(x + 1)
				}
				continue
			}

			_, smGX, smGY := EvalSDF(float32(x), ly, fw, fh, gradR, p.SquircleN)
			nx, ny, nz, u, fresnel, _, caustic := EvalBevelOptics(sd, smGX, smGY, p)
			dxG, dyG := EvalSnellOffset(nx, ny, nz, iorG, p.Thickness)
			dxR, dyR := dxG, dyG
			dxB, dyB := dxG, dyG
			pixDisp := hasDisp && u > 1e-4
			if pixDisp {
				dxR, dyR = EvalSnellOffset(nx, ny, nz, iorR, p.Thickness)
				dxB, dyB = EvalSnellOffset(nx, ny, nz, iorB, p.Thickness)
			}

			// Backdrop-lit adaptive rim: dim sleek edge on black, blazing luminous where bright ribbons cross.
			rimWire := float32(math.Exp(float64(-max(edgeDist, 0) / 1.15)))
			align := smGX*(-lDiag) + smGY*(-lDiag)
			var diagCatch float32
			if align > 0 {
				diagCatch = align * float32(math.Sqrt(float64(align)))
			} else {
				a := -align
				diagCatch = a * float32(math.Sqrt(float64(a))) * 0.85
			}
			rimAmbF := (0.10 + 0.24*diagCatch) * rimWire * p.SpecularStrength
			rimAdaptF := (0.68 + 0.55*diagCatch) * rimWire * p.SpecularStrength + fresnel*rimWire*0.28
			if p.SpecularStrength <= 0 && p.FresnelF0 <= 0 {
				rimAmbF = 0
				rimAdaptF = 0
			}

			offRX := toFixed16(dxR * sampleScale)
			offRY := toFixed16(dyR * sampleScale)
			offGX := toFixed16(dxG * sampleScale)
			offGY := toFixed16(dyG * sampleScale)
			offBX := toFixed16(dxB * sampleScale)
			offBY := toFixed16(dyB * sampleScale)
			if offRX == offBX && offRY == offBY {
				pixDisp = false
			}
			rimAmbU := uint8(clamp32(rimAmbF*specScale, 0, 255) + 0.5)
			rimAdaptU := uint8(clamp32(rimAdaptF*specScale, 0, 255) + 0.5)
			causticU := uint8(clamp32((1.0-caustic)*255.0, 0, 255) + 0.5)
			covU := uint8(clamp32(cov*255.0, 0, 255) + 0.5)

			// Promote optically flat inner-bevel pixels to the zero-cost interior span.
			if !pixDisp && offGX == 0 && offGY == 0 && rimAmbU == 0 && rimAdaptU == 0 && causticU >= 253 && covU == 255 {
				if int32(x) < flatX0 {
					flatX0 = int32(x)
				}
				if int32(x+1) > flatX1 {
					flatX1 = int32(x + 1)
				}
				continue
			}

			bx16 := x << shift
			by16 := y << shift
			updateSampleBounds(&e.plan.minSampleX16, &e.plan.maxSampleX16, bx16+int(offRX), bx16+int(offGX), bx16+int(offBX))
			updateSampleBounds(&e.plan.minSampleY16, &e.plan.maxSampleY16, by16+int(offRY), by16+int(offGY), by16+int(offBY))

			var dispFlag uint8
			if pixDisp {
				dispFlag = 1
			}
			e.plan.bevels = append(e.plan.bevels, bevelSample{
				x:           int16(x),
				offRX:       offRX,
				offRY:       offRY,
				offGX:       offGX,
				offGY:       offGY,
				offBX:       offBX,
				offBY:       offBY,
				rimAmbient:  rimAmbU,
				rimAdaptive: rimAdaptU,
				causticMul:  causticU,
				cov:         covU,
				hasDisp:     dispFlag,
			})
		}

		if flatX0 > flatX1 {
			flatX0, flatX1 = 0, 0
		}
		if firstIn > lastIn {
			firstIn, lastIn = int32(w), int32(w)
		}
		e.plan.rows[y] = rowSpan{
			bevelStart: bStart,
			bevelEnd:   int32(len(e.plan.bevels)),
			flatX0:     flatX0,
			flatX1:     flatX1,
			clearLeft:  firstIn,
			clearRight: lastIn,
		}
	}
	return &e.plan
}

func updateSampleBounds(minV, maxV *int, a, b, c int) {
	for _, v := range [3]int{a, b, c} {
		if v < *minV {
			*minV = v
		}
		if v > *maxV {
			*maxV = v
		}
	}
}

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

// avgSWAR averages two packed RGBA uint32 pixels with 0 multiplies and exact rounding.
func avgSWAR(a, b uint32) uint32 {
	return (((a & 0xFEFEFEFE) >> 1) + ((b & 0xFEFEFEFE) >> 1) + (a & b & 0x01010101)) | 0xFF000000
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
							*(*uint32)(unsafe.Add(dBase, uintptr(x*4))) = avgSWAR(p0, p1)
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
								*(*uint64)(unsafe.Add(dBase, uintptr(x*4))) = uint64(p0) | (uint64(avgSWAR(p0, p1)) << 32)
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
							*(*uint32)(unsafe.Add(dBase, uintptr(x*4))) = avgSWAR(p0, p1)
						}
					}
				} else {
					hy1 := clampInt(hy0+1, 0, maxBY)
					r1Base := unsafe.Add(tPixBase, uintptr(hy1*tStride))
					for x := xStart; x < min(fastX0, xEnd); x++ {
						sxFull := oxInt + x
						hx0 := clampInt(sxFull>>1, 0, maxBX)
						v0 := avgSWAR(*(*uint32)(unsafe.Add(r0Base, uintptr(hx0*4))), *(*uint32)(unsafe.Add(r1Base, uintptr(hx0*4))))
						if (sxFull & 1) == 0 {
							*(*uint32)(unsafe.Add(dBase, uintptr(x*4))) = v0
						} else {
							hx1 := clampInt(hx0+1, 0, maxBX)
							v1 := avgSWAR(*(*uint32)(unsafe.Add(r0Base, uintptr(hx1*4))), *(*uint32)(unsafe.Add(r1Base, uintptr(hx1*4))))
							*(*uint32)(unsafe.Add(dBase, uintptr(x*4))) = avgSWAR(v0, v1)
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
							v0 := avgSWAR(*(*uint32)(unsafe.Add(r0Base, uintptr(hx*4))), *(*uint32)(unsafe.Add(r1Base, uintptr(hx*4))))
							for ; x < fastX1; x += 2 {
								hx++
								v1 := avgSWAR(*(*uint32)(unsafe.Add(r0Base, uintptr(hx*4))), *(*uint32)(unsafe.Add(r1Base, uintptr(hx*4))))
								*(*uint64)(unsafe.Add(dBase, uintptr(x*4))) = uint64(v0) | (uint64(avgSWAR(v0, v1)) << 32)
								v0 = v1
							}
						}
					}
					for x := max(fastX1, xStart); x < xEnd; x++ {
						sxFull := oxInt + x
						hx0 := clampInt(sxFull>>1, 0, maxBX)
						v0 := avgSWAR(*(*uint32)(unsafe.Add(r0Base, uintptr(hx0*4))), *(*uint32)(unsafe.Add(r1Base, uintptr(hx0*4))))
						if (sxFull & 1) == 0 {
							*(*uint32)(unsafe.Add(dBase, uintptr(x*4))) = v0
						} else {
							hx1 := clampInt(hx0+1, 0, maxBX)
							v1 := avgSWAR(*(*uint32)(unsafe.Add(r0Base, uintptr(hx1*4))), *(*uint32)(unsafe.Add(r1Base, uintptr(hx1*4))))
							*(*uint32)(unsafe.Add(dBase, uintptr(x*4))) = avgSWAR(v0, v1)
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
					nVec := (xEnd - xStart) &^ 3
					tintRowAVX2(
						(*byte)(unsafe.Add(dBase, uintptr(xStart*4))),
						(*byte)(unsafe.Add(sRowBase, uintptr((oxInt+xStart)*4))),
						nVec, c0>>2, c1>>2, tintR256>>2, tintG256>>2, tintB256>>2,
					)
					for x := xStart + nVec; x < xEnd; x++ {
						px := *(*uint32)(unsafe.Add(sRowBase, uintptr((oxInt+x)*4)))
						r := int32(px & 0xFF)
						g := int32((px >> 8) & 0xFF)
						bl := int32((px >> 16) & 0xFF)
						luma := (54*r + 183*g + 19*bl) >> 8
						lc0 := luma*c0 + 128
						r = clampByteI32((lc0 + r*c1 + tintR256) >> 8)
						g = clampByteI32((lc0 + g*c1 + tintG256) >> 8)
						bl = clampByteI32((lc0 + bl*c1 + tintB256) >> 8)
						*(*uint32)(unsafe.Add(dBase, uintptr(x*4))) = uint32(r) | (uint32(g) << 8) | (uint32(bl) << 16) | 0xFF000000
					}
				} else {
					sRowBase := unsafe.Add(bPixBase, uintptr(sRowOff))
					for x := xStart; x < xEnd; x++ {
						ix := clampInt(oxInt+x, 0, maxBX)
						px := *(*uint32)(unsafe.Add(sRowBase, uintptr(ix*4)))
						r := int32(px & 0xFF)
						g := int32((px >> 8) & 0xFF)
						bl := int32((px >> 16) & 0xFF)
						if hasVib {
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

// Render renders a physically-inspired Liquid Glass panel of size sz located at
// screen-space origin over backdrop into dst (allocating dst only if nil or too small).
// On steady-state frames with a reused dst and Engine, Render performs 0 heap allocations.
func (e *Engine) Render(dst, backdrop *image.RGBA, origin, sz image.Point, params Params) *image.RGBA {
	if sz.X <= 0 || sz.Y <= 0 {
		return dst
	}
	dst = ensureScratchRGBA(dst, sz.X, sz.Y)
	if backdrop == nil || backdrop.Bounds().Empty() {
		clear(dst.Pix)
		return dst
	}

	sp := params.Sanitize(sz)

	e.mu.Lock()
	defer e.mu.Unlock()

	plan := e.ensurePlan(sz.X, sz.Y, sp)

	sampleImg := backdrop
	isHalf := false
	sampleOffX := backdrop.Bounds().Min.X
	sampleOffY := backdrop.Bounds().Min.Y

	if sp.BlurPasses > 0 {
		rect := image.Rectangle{Min: origin, Max: origin.Add(sz)}
		blurred, originHalf := e.blur.BlurRegion(backdrop, rect, sp.BlurPasses)
		if blurred != nil && blurred != backdrop {
			sampleImg = blurred
			isHalf = true
			sampleOffX = backdrop.Bounds().Min.X + originHalf.X*2
			sampleOffY = backdrop.Bounds().Min.Y + originHalf.Y*2
		}
	}

	bw := sampleImg.Bounds().Dx()
	bh := sampleImg.Bounds().Dy()
	bStride := sampleImg.Stride
	bPix := sampleImg.Pix
	if bw <= 0 || bh <= 0 || len(bPix) == 0 {
		clear(dst.Pix)
		return dst
	}

	tintA256 := int32(sp.Tint.A)
	// Map 0..255 alpha into exact 0..256 fixed-point weight.
	if tintA256 == 255 {
		tintA256 = 256
	}
	invA256 := 256 - tintA256
	tintR256 := int32(sp.Tint.R) * tintA256
	tintG256 := int32(sp.Tint.G) * tintA256
	tintB256 := int32(sp.Tint.B) * tintA256
	vib256 := int32(sp.Vibrancy*256.0 + 0.5)
	hasVib := vib256 != 256

	tintedImg := sampleImg
	if isHalf {
		tintedImg = e.blur.prepareTintedHalf(sampleImg, vib256, invA256, tintR256, tintG256, tintB256)
	}

	oxInt := origin.X - sampleOffX
	oyInt := origin.Y - sampleOffY
	shift := 4
	if isHalf {
		shift = 3
	}
	bevelInBounds := true
	if len(plan.bevels) > 0 {
		minX16 := (oxInt << shift) + plan.minSampleX16
		maxX16 := (oxInt << shift) + plan.maxSampleX16
		minY16 := (oyInt << shift) + plan.minSampleY16
		maxY16 := (oyInt << shift) + plan.maxSampleY16
		bevelInBounds = minX16 >= 0 && minY16 >= 0 && maxX16 < ((bw-1)<<4) && maxY16 < ((bh-1)<<4)
	}

	e.cfg = renderRowCfg{
		sz:                 sz,
		dpix:               dst.Pix,
		dstride:            dst.Stride,
		rows:               plan.rows,
		bevels:             plan.bevels,
		bPix:               bPix,
		bStride:            bStride,
		tPix:               tintedImg.Pix,
		tStride:            tintedImg.Stride,
		bw:                 bw,
		bh:                 bh,
		maxBX16:            (bw - 1) << 4,
		maxBY16:            (bh - 1) << 4,
		oxInt:              oxInt,
		oyInt:              oyInt,
		isHalfSample:       isHalf,
		isIdentityInterior: !hasVib && tintA256 == 0,
		bevelInBounds:      bevelInBounds,
		hasVib:             hasVib,
		vib256:             vib256,
		c0:                 ((256 - vib256) * invA256) >> 8,
		c1:                 (vib256 * invA256) >> 8,
		invA256:            invA256,
		tintR256:           tintR256,
		tintG256:           tintG256,
		tintB256:           tintB256,
	}

	if sz.X*sz.Y >= 16384 && sz.Y >= 32 {
		pool := getLGRowPool()
		if pool.workers > 1 && pool.mu.TryLock() {
			workers := min(pool.workers, sz.Y)
			dispatched := 0
			for w := 1; w < workers; w++ {
				pool.ch[w-1] <- lgWorkerTask{kind: taskRender, cfg: &e.cfg, y0: w, y1: sz.Y, yStep: workers}
				dispatched++
			}
			renderLiquidGlassRows(&e.cfg, 0, sz.Y, workers)
			for w := 0; w < dispatched; w++ {
				<-pool.done[w]
			}
			pool.mu.Unlock()
			return dst
		}
	}

	renderLiquidGlassRows(&e.cfg, 0, sz.Y, 1)
	return dst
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
