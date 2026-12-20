// SPDX-License-Identifier: Unlicense OR MIT

package liquidglass

import (
	"image"
	"math"
	"sync"
)

var (
	domeMapLUT    [257]float32
	lumaGateLUT   [256]uint8
	lumaGateLUT32 [256]int32
)

func init() {
	for i := 0; i <= 256; i++ {
		u := float64(i) / 256.0
		// C2-continuous convex superelliptical lens dome profile:
		// D(0)=0, D'(0)=0 (seamless join with flat center), broad mid-dome
		// radial magnification (D(0.5)=0.403), smooth meniscus wrap (D(1)=1).
		domeMapLUT[i] = float32(u * math.Sqrt(u) * (1.28 - 0.28*u))
	}
	for i := 0; i < 256; i++ {
		luma := float64(i) / 255.0
		// Smoothstep(0.03, 0.72, luma): subtle studio rim on pure black, blazing where light crosses rim.
		t := (luma - 0.03) / (0.72 - 0.03)
		if t < 0 {
			t = 0
		} else if t > 1 {
			t = 1
		}
		s := t * t * (3.0 - 2.0*t)
		v := uint8(s*255.0 + 0.5)
		lumaGateLUT[i] = v
		lumaGateLUT32[i] = int32(v)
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
	tintAlpha   uint8 // fiber-optic rim tint alpha (reduced at outer rim so smoked glass glows!)
}

type rowSpan struct {
	bevelStart int32
	bevelEnd   int32
	flatX0     int32
	flatX1     int32
	clearLeft  int32 // pixels [0, clearLeft) outside rounded corner
	clearRight int32 // pixels [clearRight, w) outside rounded corner
	hBevelX0   int32 // straight horizontal bevel span [hBevelX0, hBevelX1)
	hBevelX1   int32
	hBevelIdx  int32 // index into lensPlan.hBevels, or -1 if none
}

type planKey struct {
	w, h   int
	params Params
}

type lensPlan struct {
	key          planKey
	rows         []rowSpan
	bevels       []bevelSample
	hBevels      []bevelSample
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

func domeMapFast(u float32) float32 {
	if u <= 0 {
		return 0
	}
	if u >= 1 {
		return 1
	}
	idx := u * 256.0
	i := int(idx)
	f := idx - float32(i)
	return domeMapLUT[i] + (domeMapLUT[i+1]-domeMapLUT[i])*f
}

func evalDomeLighting(sd, gx, gy float32, p Params) (nx, ny, nz, u, domeU, fresnel, rimAmb, rimAdapt, causticMod float32) {
	edgeDist := -sd
	if edgeDist < 0 {
		edgeDist = 0
	}
	if edgeDist >= p.BevelWidth {
		return 0, 0, 1, 0, 0, p.FresnelF0, 0, 0, 1.0
	}
	u = 1.0 - edgeDist/p.BevelWidth
	domeU = domeMapFast(u)
	sinT := domeU * 0.90
	cosT := float32(math.Sqrt(float64(max(0.0, 1.0-sinT*sinT))))
	nx = gx * sinT
	ny = gy * sinT
	nz = cosT

	om := 1.0 - cosT
	om2 := om * om
	om5 := om2 * om2 * om
	grazingFresnel := (1.0 - p.FresnelF0) * om5
	fresnel = p.FresnelF0 + grazingFresnel

	// Elevated top-left studio key light (-0.58, -0.81462) + opposing bottom-right bounce.
	const keyLX = float32(-0.58)
	const keyLY = float32(-0.81461647)
	align := gx*keyLX + gy*keyLY
	var keyCatch, bounceCatch, bncPos float32
	if align > 0 {
		keyCatch = align * float32(math.Sqrt(float64(align)))
	} else {
		bncPos = -align
		bounceCatch = bncPos * bncPos
	}
	dirCatch := 0.78*keyCatch + 0.48*bounceCatch

	// Razor-crisp 1.0px bright silver-white Apple directional specular rim.
	rimDist := sd + 0.5
	if rimDist < 0 {
		rimDist = -rimDist
	}
	rimT := clamp32(1.0-rimDist/1.25, 0, 1)
	rimWire := rimT * rimT * (3.0 - 2.0*rimT)
	fresnelSheen := grazingFresnel * (0.18 + 0.78*keyCatch + 0.48*bounceCatch)
	if p.SpecularStrength > 0 || p.FresnelF0 > 0 {
		rimAmb = min(((0.22+0.72*dirCatch)*rimWire+fresnelSheen*0.24)*p.SpecularStrength, 0.88)
		rimAdapt = min(((0.18+0.56*dirCatch)*rimWire+fresnelSheen*0.36)*p.SpecularStrength, 0.64)
	}

	causticMod = 1.0
	if p.CausticStrength > 0 {
		focusBell := 4.0 * domeU * (1.0 - domeU)
		causticGlow := p.CausticStrength * 0.85 * focusBell * (1.0 - domeU*0.45) * (0.55 + 0.55*bncPos)
		wallBell := domeU * domeU * (1.0 - 0.35*rimWire)
		depthDark := p.CausticStrength * 0.95 * wallBell * (0.72 + 0.28*bncPos)
		causticMod = clamp32(1.0+causticGlow-depthDark, 0.65, 1.35)
	}
	return nx, ny, nz, u, domeU, fresnel, rimAmb, rimAdapt, causticMod
}

// EvalBevelOptics evaluates the 3D C2-continuous convex lens dome normal,
// Schlick Fresnel grazing reflectance, dual opposing rim specular catchlights,
// and internal caustic/depth modulation.
func EvalBevelOptics(sd, gx, gy float32, p Params) (nx, ny, nz, u, fresnel, spec, caustic float32) {
	nx, ny, nz, u, _, fresnel, rimAmb, _, causticMod := evalDomeLighting(sd, gx, gy, p)
	return nx, ny, nz, u, fresnel, rimAmb, 1.0 - causticMod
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
	e.plan.hBevels = e.plan.hBevels[:0]
	e.plan.minSampleX16 = math.MaxInt
	e.plan.maxSampleX16 = math.MinInt
	e.plan.minSampleY16 = math.MaxInt
	e.plan.maxSampleY16 = math.MinInt

	fw, fh := float32(w), float32(h)
	minDim := min(fw, fh)
	p.BevelWidth = clamp32(min(p.BevelWidth, 0.34*minDim), 1.0, max(1.0, 0.34*minDim))
	p.Thickness = min(p.Thickness, max(1.0, 0.85*minDim))
	hasDisp := p.Dispersion > 1e-4
	iorR := max(1.0, p.IOR-p.Dispersion)
	iorG := p.IOR
	iorB := p.IOR + p.Dispersion
	sampleScale := float32(1.0)
	shift := 4
	if p.BlurPasses > 0 {
		sampleScale = 0.25
		shift = 2
	}
	specScale := float32(255.0)
	if p.Theme == ThemeTechnicalDaylight {
		specScale = 232.0
	}
	// Guarantee gradR > BevelWidth (up to half min dimension) so smGrad never hits
	// the inner 45-degree corner ridge singularity when BevelWidth >= CornerRadius.
	gradR := min(max(p.CornerRadius*1.35, p.BevelWidth+4.0), min(fw, fh)*0.5)

	// Fast interior bounding box where sd is guaranteed <= -BevelWidth.
	inset := int(math.Ceil(float64(max(p.CornerRadius, p.BevelWidth)))) + 2
	innerX0 := inset
	innerX1 := w - inset
	innerY0 := inset
	innerY1 := h - inset
	hasFastCore := innerX0 < innerX1 && innerY0 < innerY1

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
			if sd >= 0.6 {
				continue
			}
			if int32(x) < firstIn {
				firstIn = int32(x)
			}
			if int32(x+1) > lastIn {
				lastIn = int32(x + 1)
			}
			tCov := clamp32((0.6-sd)*(1.0/1.2), 0, 1)
			cov := tCov * tCov * (3.0 - 2.0*tCov)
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
			nx, ny, nz, u, domeU, _, rimAmbF, rimAdaptF, causticMod := evalDomeLighting(sd, smGX, smGY, p)
			dxG, dyG := EvalSnellOffset(nx, ny, nz, iorG, p.Thickness)
			dxR, dyR := dxG, dyG
			dxB, dyB := dxG, dyG
			pixDisp := hasDisp && u > 1e-4
			if pixDisp {
				dxR, dyR = EvalSnellOffset(nx, ny, nz, iorR, p.Thickness)
				dxB, dyB = EvalSnellOffset(nx, ny, nz, iorB, p.Thickness)
			}

			offRX := toFixed16(dxR * sampleScale)
			offRY := toFixed16(dyR * sampleScale)
			offGX := toFixed16(dxG * sampleScale)
			offGY := toFixed16(dyG * sampleScale)
			offBX := toFixed16(dxB * sampleScale)
			offBY := toFixed16(dyB * sampleScale)
			if p.Dispersion < 0.08 {
				drx := offRX - offBX
				if drx < 0 {
					drx = -drx
				}
				dry := offRY - offBY
				if dry < 0 {
					dry = -dry
				}
				if drx < 4 && dry < 4 {
					pixDisp = false
				}
			} else if offRX == offBX && offRY == offBY {
				pixDisp = false
			}
			rimAmbU := uint8(clamp32(rimAmbF*specScale, 0, 255) + 0.5)
			rimAdaptU := uint8(clamp32(rimAdaptF*specScale, 0, 255) + 0.5)
			// 1.7 fixed-point optical modulation (128 = 1.0x; >128 = focused inner caustic glow; <128 = meniscus wall depth).
			causticU := uint8(clamp32(causticMod*128.0, 0, 255) + 0.5)
			covU := uint8(clamp32(cov*255.0, 0, 255) + 0.5)
			// Controlled rim tint bleed: preserves dark smoked legibility while allowing subtle meniscus luminance.
			rimTintA := uint8(clamp32(float32(p.Tint.A)*(1.0-0.45*domeU*domeU), 0, 255) + 0.5)

			// Promote optically flat inner-bevel pixels to the zero-cost interior span.
			if !pixDisp && offGX == 0 && offGY == 0 && rimAmbU == 0 && rimAdaptU == 0 && causticU >= 127 && causticU <= 129 && covU == 255 && rimTintA == p.Tint.A {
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
				tintAlpha:   rimTintA,
			})
		}

		if flatX0 > flatX1 {
			flatX0, flatX1 = 0, 0
		}
		if firstIn > lastIn {
			firstIn, lastIn = int32(w), int32(w)
		}
		// Compress long straight horizontal top/bottom bevel runs into a single
		// constant-optics span so renderHBevelQuarterSpan hoists Y-row lookups
		// once per row and steps 4 pixels per quarter-texel.
		hBevelX0, hBevelX1, hBevelIdx := int32(0), int32(0), int32(-1)
		bEnd := int32(len(e.plan.bevels))
		if bEnd-bStart >= 32 {
			bestS, bestE := int32(0), int32(0)
			i := bStart
			for i < bEnd {
				ref := e.plan.bevels[i]
				if ref.offRX != 0 || ref.offGX != 0 || ref.offBX != 0 {
					i++
					continue
				}
				j := i + 1
				for j < bEnd {
					cur := e.plan.bevels[j]
					if int(cur.x) != int(e.plan.bevels[j-1].x)+1 ||
						cur.offRX != 0 || cur.offGX != 0 || cur.offBX != 0 ||
						cur.offRY != ref.offRY || cur.offGY != ref.offGY || cur.offBY != ref.offBY ||
						cur.rimAmbient != ref.rimAmbient || cur.rimAdaptive != ref.rimAdaptive ||
						cur.causticMul != ref.causticMul || cur.cov != ref.cov ||
						cur.hasDisp != ref.hasDisp || cur.tintAlpha != ref.tintAlpha {
						break
					}
					j++
				}
				if j-i > bestE-bestS {
					bestS, bestE = i, j
				}
				i = j
			}
			if bestE-bestS >= 32 {
				hBevelX0 = int32(e.plan.bevels[bestS].x)
				hBevelX1 = int32(e.plan.bevels[bestE-1].x) + 1
				hBevelIdx = int32(len(e.plan.hBevels))
				e.plan.hBevels = append(e.plan.hBevels, e.plan.bevels[bestS])
				copy(e.plan.bevels[bestS:], e.plan.bevels[bestE:bEnd])
				bEnd -= bestE - bestS
				e.plan.bevels = e.plan.bevels[:bEnd]
			}
		}
		e.plan.rows[y] = rowSpan{
			bevelStart: bStart,
			bevelEnd:   bEnd,
			flatX0:     flatX0,
			flatX1:     flatX1,
			clearLeft:  firstIn,
			clearRight: lastIn,
			hBevelX0:   hBevelX0,
			hBevelX1:   hBevelX1,
			hBevelIdx:  hBevelIdx,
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
	isQuarter := false
	sampleOffX := backdrop.Bounds().Min.X
	sampleOffY := backdrop.Bounds().Min.Y

	if sp.BlurPasses > 0 {
		rect := image.Rectangle{Min: origin, Max: origin.Add(sz)}
		blurred, originQuarter := e.blur.BlurRegionQuarter(backdrop, rect, sp.BlurPasses)
		if blurred != nil && blurred != backdrop {
			sampleImg = blurred
			isQuarter = true
			sampleOffX = backdrop.Bounds().Min.X + originQuarter.X*4
			sampleOffY = backdrop.Bounds().Min.Y + originQuarter.Y*4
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
	if isQuarter {
		tintedImg = e.blur.prepareTintedHalf(sampleImg, vib256, invA256, tintR256, tintG256, tintB256)
	}

	oxInt := origin.X - sampleOffX
	oyInt := origin.Y - sampleOffY
	shift := 4
	if isQuarter {
		shift = 2
	}
	bevelInBounds := true
	if len(plan.bevels) > 0 || len(plan.hBevels) > 0 {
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
		hBevels:            plan.hBevels,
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
		isQuarterSample:    isQuarter,
		isIdentityInterior: !hasVib && tintA256 == 0,
		bevelInBounds:      bevelInBounds,
		hasVib:             hasVib,
		vib256:             vib256,
		c0:                 ((256 - vib256) * invA256) >> 8,
		c1:                 (vib256 * invA256) >> 8,
		invA256:            invA256,
		tintBaseR:          int32(sp.Tint.R),
		tintBaseG:          int32(sp.Tint.G),
		tintBaseB:          int32(sp.Tint.B),
		tintR256:           tintR256,
		tintG256:           tintG256,
		tintB256:           tintB256,
	}

	if sz.X*sz.Y >= 16384 && sz.Y >= 32 {
		pool := getLGRowPool()
		if pool.workers > 1 && pool.mu.TryLock() {
			if isQuarter && useAVX2 {
				// Split top/bottom full-width bevel bands (balanced 1-row-per-worker)
				// from the 4-row-aligned middle quad-AVX2 interior band.
				bevelRows := int(sp.BevelWidth) + 2
				topEnd := min(sz.Y, bevelRows)
				if rem := (oyInt + topEnd) & 3; rem != 0 {
					topEnd = min(sz.Y, topEnd+(4-rem))
				}
				botStart := max(topEnd, sz.Y-bevelRows)
				botStart = topEnd + ((botStart - topEnd) &^ 3)
				e.cfg.topBevelEnd = topEnd
				e.cfg.botBevelStart = botStart

				workers := min(pool.workers, sz.Y)
				dispatched := 0
				for w := 1; w < workers; w++ {
					pool.slots[w-1].task = lgWorkerTask{kind: taskRenderQuad, cfg: &e.cfg, y0: w, yStep: workers}
					dispatched++
				}
				pool.dispatch(dispatched, lgWorkerTask{kind: taskRenderQuad, cfg: &e.cfg, y0: 0, yStep: workers})
				pool.mu.Unlock()
				return dst
			}
			workers := min(pool.workers, sz.Y)
			dispatched := 0
			for w := 1; w < workers; w++ {
				pool.slots[w-1].task = lgWorkerTask{kind: taskRender, cfg: &e.cfg, y0: w, y1: sz.Y, yStep: workers}
				dispatched++
			}
			pool.dispatch(dispatched, lgWorkerTask{kind: taskRender, cfg: &e.cfg, y0: 0, y1: sz.Y, yStep: workers})
			pool.mu.Unlock()
			return dst
		}
	}

	if isQuarter && useAVX2 && sz.Y >= 8 {
		yBase := (4 - (oyInt & 3)) & 3
		if yBase > sz.Y {
			yBase = sz.Y
		}
		if yBase > 0 {
			renderLiquidGlassRows(&e.cfg, 0, yBase, 1)
		}
		renderLiquidGlassQuadRows(&e.cfg, yBase, sz.Y, 4)
		return dst
	}

	renderLiquidGlassRows(&e.cfg, 0, sz.Y, 1)
	return dst
}

