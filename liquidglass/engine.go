// SPDX-License-Identifier: Unlicense OR MIT

package liquidglass

import (
	"image"
	"math"
	"runtime"
	"sync"
	"unsafe"
)

type bevelSample struct {
	x          int32
	offRX, offRY float32
	offGX, offGY float32
	offBX, offBY float32
	specAdd    float32
	causticMul float32
	cov        float32
	hasDisp    bool
}

type rowSpan struct {
	bevelStart int32
	bevelEnd   int32
	flatX0     int32
	flatX1     int32
}

type planKey struct {
	w, h   int
	params Params
}

type lensPlan struct {
	key    planKey
	rows   []rowSpan
	bevels []bevelSample
}

// Engine is a reusable, bit-deterministic, 0-alloc per-frame CPU Liquid Glass
// renderer implementing exact SDF bevel normals, Snell's-law refraction,
// rim chromatic dispersion, Schlick Fresnel specular highlights, and Dual-Kawase blur.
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
		n := float64(squircleN)
		qxN := math.Pow(float64(qx), n)
		qyN := math.Pow(float64(qy), n)
		d := math.Pow(qxN+qyN, 1.0/n)
		sd = float32(d) - radius
		// Analytical Lp gradient: (qx^(n-1), qy^(n-1)) normalized.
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
	// Refracted ray T = eta*I + (eta*cosI - sqrt(k))*N, where I = (0, 0, -1).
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

// EvalBevelOptics evaluates the 3D spherical-meniscus bevel normal using a
// circular profile circleMap(u) = 1 - sqrt(1 - u^2) for dramatic perimeter
// refraction curving, Schlick Fresnel reflectance, and a razor-sharp ~1.2px
// double-sided specular rim wire (zero cloudy haze across the interior).
func EvalBevelOptics(sd, gx, gy float32, p Params) (nx, ny, nz, u, fresnel, spec, caustic float32) {
	edgeDist := -sd
	if edgeDist < 0 {
		edgeDist = 0
	}
	if edgeDist >= p.BevelWidth {
		return 0, 0, 1, 0, p.FresnelF0, 0, 0
	}
	u = 1.0 - edgeDist/p.BevelWidth
	// Spherical glass meniscus curve: flat inner transition, steep optical bend at outer rim!
	circleU := 1.0 - float32(math.Sqrt(float64(max(0.0, 1.0-u*u))))
	sinT := circleU * 0.86
	cosT := float32(math.Sqrt(float64(max(0.0, 1.0-sinT*sinT))))
	nx = gx * sinT
	ny = gy * sinT
	nz = cosT

	// Schlick Fresnel: F0 + (1 - F0) * (1 - cosT)^5.
	om := 1.0 - cosT
	om2 := om * om
	om5 := om2 * om2 * om
	fresnel = p.FresnelF0 + (1.0-p.FresnelF0)*om5

	// Razor-sharp ~1.1px luminous perimeter border with double-sided opposing catchlights.
	rimWire := float32(math.Exp(float64(-edgeDist / 1.15)))
	const lDiag = float32(0.70710678)
	align := gx*(-lDiag) + gy*(-lDiag)
	var diagCatch float32
	if align > 0 {
		diagCatch = float32(math.Pow(float64(align), 1.4))
	} else {
		diagCatch = float32(math.Pow(float64(-align), 1.6)) * 0.85
	}
	spec = (0.18 + 0.82*diagCatch) * rimWire * p.SpecularStrength

	// Ultra-subtle inner edge depth (zero muddy gray fill).
	caustic = p.CausticStrength * (4.0 * circleU * (1.0 - circleU)) * (0.5 - 0.5*align)
	return nx, ny, nz, u, fresnel, spec, caustic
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

	fw, fh := float32(w), float32(h)
	hasDisp := p.Dispersion > 1e-4
	iorR := max(1.0, p.IOR-p.Dispersion)
	iorG := p.IOR
	iorB := p.IOR + p.Dispersion
	specScale := float32(255.0)
	if p.Theme == ThemeTechnicalDaylight {
		specScale = 220.0
	}

	for y := 0; y < h; y++ {
		ly := float32(y)
		bStart := int32(len(e.plan.bevels))
		flatX0 := int32(w)
		flatX1 := int32(0)

		for x := 0; x < w; x++ {
			sd, _, _ := EvalSDF(float32(x), ly, fw, fh, p.CornerRadius, p.SquircleN)
			if sd >= 0.5 {
				continue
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

			// Smooth corner refraction gradient using expanded corner radius (prevents corner pinch).
			gradR := min(p.CornerRadius*1.5, min(fw, fh)*0.5)
			_, smGX, smGY := EvalSDF(float32(x), ly, fw, fh, gradR, p.SquircleN)
			nx, ny, nz, u, fresnel, spec, caustic := EvalBevelOptics(sd, smGX, smGY, p)
			dxG, dyG := EvalSnellOffset(nx, ny, nz, iorG, p.Thickness)
			dxR, dyR := dxG, dyG
			dxB, dyB := dxG, dyG
			pixDisp := hasDisp && u > 1e-4
			if pixDisp {
				dxR, dyR = EvalSnellOffset(nx, ny, nz, iorR, p.Thickness)
				dxB, dyB = EvalSnellOffset(nx, ny, nz, iorB, p.Thickness)
			}

			// Razor-sharp ~1.2px luminous specular wire confined strictly to outer rim.
			rimBand := float32(math.Exp(float64(-max(-sd, 0) / 1.25)))
			specAdd := (spec + fresnel*rimBand*0.28) * specScale
			causticMul := 1.0 - caustic

			e.plan.bevels = append(e.plan.bevels, bevelSample{
				x:          int32(x),
				offRX:      dxR,
				offRY:      dyR,
				offGX:      dxG,
				offGY:      dyG,
				offBX:      dxB,
				offBY:      dyB,
				specAdd:    specAdd,
				causticMul: causticMul,
				cov:        cov,
				hasDisp:    pixDisp,
			})
		}

		if flatX0 > flatX1 {
			flatX0, flatX1 = 0, 0
		}
		e.plan.rows[y] = rowSpan{
			bevelStart: bStart,
			bevelEnd:   int32(len(e.plan.bevels)),
			flatX0:     flatX0,
			flatX1:     flatX1,
		}
	}
	return &e.plan
}

type renderRowCfg struct {
	sz           image.Point
	dpix         []byte
	dstride      int
	rows         []rowSpan
	bevels       []bevelSample
	bPix         []byte
	bStride      int
	bw, bh       int
	maxBX, maxBY float32
	ox, oy       float32
	sampleScale  float32
	isUnitSample bool
	invA256      uint32
	tintR256     uint32
	tintG256     uint32
	tintB256     uint32
	invTintA     float32
	tintR        float32
	tintG        float32
	tintB        float32
	vib          float32
}

func renderLiquidGlassRows(c *renderRowCfg, y0, y1 int) {
	w := c.sz.X
	dpix := c.dpix
	dstride := c.dstride
	rows := c.rows
	bevels := c.bevels
	bPix := c.bPix
	bStride := c.bStride
	bw, bh := c.bw, c.bh
	maxBX, maxBY := c.maxBX, c.maxBY
	ox, oy := c.ox, c.oy
	sampleScale := c.sampleScale
	isUnitSample := c.isUnitSample
	invA256 := c.invA256
	tintR256, tintG256, tintB256 := c.tintR256, c.tintG256, c.tintB256
	invTintA := c.invTintA
	tintR, tintG, tintB := c.tintR, c.tintG, c.tintB
	vib := c.vib

	for y := y0; y < y1; y++ {
		rs := rows[y]
		drow := dpix[y*dstride : y*dstride+w*4]
		d32 := unsafe.Slice((*uint32)(unsafe.Pointer(&drow[0])), w)

		// Clear pixels outside rounded corners on rows that have exterior margins.
		if rs.bevelStart < rs.bevelEnd {
			clear(d32)
		}

		// 1. Flat crystal-clear interior span (zero refraction, zero dispersion).
		if rs.flatX0 < rs.flatX1 {
			sy := (oy + float32(y)) * sampleScale
			if isUnitSample {
				iy := clampInt(int(sy+0.5), 0, bh-1)
				sRowOff := iy * bStride
				baseX := int(ox + 0.5)
				for x := int(rs.flatX0); x < int(rs.flatX1); x++ {
					ix := clampInt(baseX+x, 0, bw-1)
					off := sRowOff + ix*4
					r := (uint32(bPix[off])*invA256 + tintR256 + 127) / 255
					g := (uint32(bPix[off+1])*invA256 + tintG256 + 127) / 255
					b := (uint32(bPix[off+2])*invA256 + tintB256 + 127) / 255
					d32[x] = r | (g << 8) | (b << 16) | 0xFF000000
				}
			} else {
				for x := int(rs.flatX0); x < int(rs.flatX1); x++ {
					sx := (ox + float32(x)) * sampleScale
					r, g, b := sampleBilinearRGB(bPix, bStride, bw, bh, maxBX, maxBY, sx, sy)
					r, g, b = applyVibrancy(r, g, b, vib)
					r = r*invTintA + tintR
					g = g*invTintA + tintG
					b = b*invTintA + tintB
					d32[x] = packRGB32(r, g, b, 255)
				}
			}
		}

		// 2. Curved bevel rim samples (Snell refraction + chromatic dispersion + Fresnel + specular).
		for bi := rs.bevelStart; bi < rs.bevelEnd; bi++ {
			bs := &bevels[bi]
			baseX := ox + float32(bs.x)
			baseY := oy + float32(y)

			var r, g, b float32
			if bs.hasDisp {
				r, _, _ = sampleBilinearRGB(bPix, bStride, bw, bh, maxBX, maxBY, (baseX+bs.offRX)*sampleScale, (baseY+bs.offRY)*sampleScale)
				_, g, _ = sampleBilinearRGB(bPix, bStride, bw, bh, maxBX, maxBY, (baseX+bs.offGX)*sampleScale, (baseY+bs.offGY)*sampleScale)
				_, _, b = sampleBilinearRGB(bPix, bStride, bw, bh, maxBX, maxBY, (baseX+bs.offBX)*sampleScale, (baseY+bs.offBY)*sampleScale)
			} else {
				r, g, b = sampleBilinearRGB(bPix, bStride, bw, bh, maxBX, maxBY, (baseX+bs.offGX)*sampleScale, (baseY+bs.offGY)*sampleScale)
			}

			r, g, b = applyVibrancy(r, g, b, vib)
			r = (r*invTintA+tintR)*bs.causticMul + bs.specAdd
			g = (g*invTintA+tintG)*bs.causticMul + bs.specAdd
			b = (b*invTintA+tintB)*bs.causticMul + bs.specAdd

			alpha := uint32(255)
			if bs.cov < 0.999 {
				// Premultiplied alpha for smooth anti-aliased rounded corners.
				r *= bs.cov
				g *= bs.cov
				b *= bs.cov
				alpha = uint32(bs.cov*255.0 + 0.5)
			}
			d32[bs.x] = packRGB32(r, g, b, alpha)
		}
	}
}

type lgWorkerTask struct {
	cfg *renderRowCfg
	y0  int
	y1  int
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
						renderLiquidGlassRows(task.cfg, task.y0, task.y1)
						out <- struct{}{}
					}
				}(ch, dn)
			}
		}
	})
	return &globalLGPool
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
	sampleScale := float32(1.0)
	sampleOffX := float32(backdrop.Bounds().Min.X)
	sampleOffY := float32(backdrop.Bounds().Min.Y)

	if sp.BlurPasses > 0 {
		rect := image.Rectangle{Min: origin, Max: origin.Add(sz)}
		blurred, originHalf := e.blur.BlurRegion(backdrop, rect, sp.BlurPasses)
		if blurred != nil && blurred != backdrop {
			sampleImg = blurred
			sampleScale = 0.5
			sampleOffX = float32(backdrop.Bounds().Min.X) + float32(originHalf.X)*2.0
			sampleOffY = float32(backdrop.Bounds().Min.Y) + float32(originHalf.Y)*2.0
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

	tintA := float32(sp.Tint.A) / 255.0
	tintA256 := uint32(sp.Tint.A)
	e.cfg = renderRowCfg{
		sz:           sz,
		dpix:         dst.Pix,
		dstride:      dst.Stride,
		rows:         plan.rows,
		bevels:       plan.bevels,
		bPix:         bPix,
		bStride:      bStride,
		bw:           bw,
		bh:           bh,
		maxBX:        float32(bw - 1),
		maxBY:        float32(bh - 1),
		ox:           float32(origin.X) - sampleOffX,
		oy:           float32(origin.Y) - sampleOffY,
		sampleScale:  sampleScale,
		isUnitSample: sampleScale == 1.0 && sp.Vibrancy >= 0.999 && sp.Vibrancy <= 1.001,
		invA256:      255 - tintA256,
		tintR256:     uint32(sp.Tint.R) * tintA256,
		tintG256:     uint32(sp.Tint.G) * tintA256,
		tintB256:     uint32(sp.Tint.B) * tintA256,
		invTintA:     1.0 - tintA,
		tintR:        float32(sp.Tint.R) * tintA,
		tintG:        float32(sp.Tint.G) * tintA,
		tintB:        float32(sp.Tint.B) * tintA,
		vib:          sp.Vibrancy,
	}

	if sz.X*sz.Y >= 65536 && sz.Y >= 64 {
		pool := getLGRowPool()
		if pool.workers > 1 && pool.mu.TryLock() {
			workers := pool.workers
			chunk := (sz.Y + workers - 1) / workers
			dispatched := 0
			for w := 1; w < workers; w++ {
				s0 := w * chunk
				if s0 >= sz.Y {
					break
				}
				s1 := min(s0+chunk, sz.Y)
				pool.ch[w-1] <- lgWorkerTask{cfg: &e.cfg, y0: s0, y1: s1}
				dispatched++
			}
			renderLiquidGlassRows(&e.cfg, 0, min(chunk, sz.Y))
			for w := 0; w < dispatched; w++ {
				<-pool.done[w]
			}
			pool.mu.Unlock()
			return dst
		}
	}

	renderLiquidGlassRows(&e.cfg, 0, sz.Y)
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

func sampleBilinearRGB(pix []byte, stride, w, h int, maxX, maxY, x, y float32) (r, g, b float32) {
	if x < 0 {
		x = 0
	} else if x > maxX {
		x = maxX
	}
	if y < 0 {
		y = 0
	} else if y > maxY {
		y = maxY
	}
	x0 := int(x)
	y0 := int(y)
	x1 := x0 + 1
	if x1 >= w {
		x1 = w - 1
	}
	y1 := y0 + 1
	if y1 >= h {
		y1 = h - 1
	}
	fx := x - float32(x0)
	fy := y - float32(y0)
	invFX := 1.0 - fx
	invFY := 1.0 - fy

	w00 := invFX * invFY
	w10 := fx * invFY
	w01 := invFX * fy
	w11 := fx * fy

	o00 := y0*stride + x0*4
	o10 := y0*stride + x1*4
	o01 := y1*stride + x0*4
	o11 := y1*stride + x1*4

	r = float32(pix[o00])*w00 + float32(pix[o10])*w10 + float32(pix[o01])*w01 + float32(pix[o11])*w11
	g = float32(pix[o00+1])*w00 + float32(pix[o10+1])*w10 + float32(pix[o01+1])*w01 + float32(pix[o11+1])*w11
	b = float32(pix[o00+2])*w00 + float32(pix[o10+2])*w10 + float32(pix[o01+2])*w01 + float32(pix[o11+2])*w11
	return r, g, b
}

func applyVibrancy(r, g, b, vib float32) (float32, float32, float32) {
	if vib >= 0.999 && vib <= 1.001 {
		return r, g, b
	}
	luma := 0.2126*r + 0.7152*g + 0.0722*b
	r = luma + (r-luma)*vib
	g = luma + (g-luma)*vib
	b = luma + (b-luma)*vib
	return clamp32(r, 0, 255), clamp32(g, 0, 255), clamp32(b, 0, 255)
}

func packRGB32(r, g, b float32, a uint32) uint32 {
	ri := uint32(clamp32(r, 0, 255) + 0.5)
	gi := uint32(clamp32(g, 0, 255) + 0.5)
	bi := uint32(clamp32(b, 0, 255) + 0.5)
	return ri | (gi << 8) | (bi << 16) | (a << 24)
}
