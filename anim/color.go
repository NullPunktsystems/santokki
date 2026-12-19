// SPDX-License-Identifier: Unlicense OR MIT

package anim

import (
	"image/color"
	"math"
	"time"

	"github.com/NullPunktsystems/santokki/io/input"
)

// Default color settle thresholds in normalized [0, 1] linear-light space.
// 1e-4 is well below 1/255 (~3.92e-3), guaranteeing exact 8-bit convergence.
const (
	defaultColorRestDisp = 1e-4
	defaultColorRestVel  = 1e-3
)

// SRGBToLinear converts a normalized sRGB channel value in [0, 1] to linear
// light intensity using the exact IEC 61966-2-1 transfer function.
func SRGBToLinear(c float64) float64 {
	c = clamp01(c)
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

// LinearToSRGB converts a normalized linear-light channel value in [0, 1] to
// sRGB using the exact IEC 61966-2-1 inverse transfer function.
func LinearToSRGB(l float64) float64 {
	l = clamp01(l)
	if l <= 0.0031308 {
		return 12.92 * l
	}
	return 1.055*math.Pow(l, 1.0/2.4) - 0.055
}

// LerpColorLinear interpolates between a and b at t in [0, 1] in linear-light
// RGB space (with linear alpha) to avoid dark sRGB gamma muddiness.
func LerpColorLinear(a, b color.NRGBA, t float64) color.NRGBA {
	t = clamp01(t)
	ar, ag, ab, aa := nrgbaToLinear(a)
	br, bg, bb, ba := nrgbaToLinear(b)
	return linearToNRGBA(
		ar+(br-ar)*t,
		ag+(bg-ag)*t,
		ab+(bb-ab)*t,
		aa+(ba-aa)*t,
	)
}

// ColorSpring is a zero-allocation, value-type 4-channel analytical spring
// operating in linear-light RGBA space (converting sRGB <-> linear on ingress
// and egress) for perceptually uniform Liquid Glass and UI color transitions.
type ColorSpring struct {
	R Spring
	G Spring
	B Spring
	A Spring
}

// NewColorSpring returns a settled ColorSpring initialized to initial.
func NewColorSpring(cfg SpringConfig, initial color.NRGBA) ColorSpring {
	cfg = normalizeColorConfig(cfg)
	r, g, b, a := nrgbaToLinear(initial)
	return ColorSpring{
		R: NewSpring(cfg, r),
		G: NewSpring(cfg, g),
		B: NewSpring(cfg, b),
		A: NewSpring(cfg, a),
	}
}

// Value returns the current sRGB color.NRGBA.
func (c *ColorSpring) Value() color.NRGBA {
	return linearToNRGBA(c.R.Value(), c.G.Value(), c.B.Value(), c.A.Value())
}

// Target returns the target sRGB color.NRGBA.
func (c *ColorSpring) Target() color.NRGBA {
	return linearToNRGBA(c.R.Target(), c.G.Target(), c.B.Target(), c.A.Target())
}

// Active reports whether any color channel is currently animating.
//
func (c *ColorSpring) Active() bool {
	return c.R.Active() || c.G.Active() || c.B.Active() || c.A.Active()
}

// Settled reports whether all color channels have settled at their target.
//
func (c *ColorSpring) Settled() bool {
	return !c.Active()
}

// SetTarget updates the target color in linear-light space while preserving
// each channel's in-flight velocity.
func (c *ColorSpring) SetTarget(target color.NRGBA) {
	r, g, b, a := nrgbaToLinear(target)
	c.R.SetTarget(r)
	c.G.SetTarget(g)
	c.B.SetTarget(b)
	c.A.SetTarget(a)
}

// Snap immediately sets the color, zeroes velocity, and settles all channels.
func (c *ColorSpring) Snap(col color.NRGBA) {
	r, g, b, a := nrgbaToLinear(col)
	c.R.Snap(r)
	c.G.Snap(g)
	c.B.Snap(b)
	c.A.Snap(a)
}

// Step advances all 4 channels analytically by dt seconds and returns the current color.
func (c *ColorSpring) Step(dt float64) color.NRGBA {
	return linearToNRGBA(
		c.R.Step(dt),
		c.G.Step(dt),
		c.B.Step(dt),
		c.A.Step(dt),
	)
}

// Advance steps all 4 channels using timestamp now and returns the current color.
func (c *ColorSpring) Advance(now time.Time) color.NRGBA {
	return linearToNRGBA(
		c.R.Advance(now),
		c.G.Advance(now),
		c.B.Advance(now),
		c.A.Advance(now),
	)
}

// Drive advances all 4 channels to now and schedules op.InvalidateCmd on src
// only while any channel remains active.
func (c *ColorSpring) Drive(now time.Time, src input.Source) color.NRGBA {
	col := c.Advance(now)
	InvalidateIf(src, c.Active())
	return col
}

func normalizeColorConfig(cfg SpringConfig) SpringConfig {
	if !isFinite(cfg.RestDisplacement) || cfg.RestDisplacement <= 0 {
		cfg.RestDisplacement = defaultColorRestDisp
	}
	if !isFinite(cfg.RestVelocity) || cfg.RestVelocity <= 0 {
		cfg.RestVelocity = defaultColorRestVel
	}
	return cfg
}

func nrgbaToLinear(c color.NRGBA) (r, g, b, a float64) {
	const inv255 = 1.0 / 255.0
	return SRGBToLinear(float64(c.R) * inv255),
		SRGBToLinear(float64(c.G) * inv255),
		SRGBToLinear(float64(c.B) * inv255),
		clamp01(float64(c.A) * inv255)
}

func linearToNRGBA(r, g, b, a float64) color.NRGBA {
	return color.NRGBA{
		R: unitToUint8(LinearToSRGB(r)),
		G: unitToUint8(LinearToSRGB(g)),
		B: unitToUint8(LinearToSRGB(b)),
		A: unitToUint8(clamp01(a)),
	}
}

//syubil:ensures finite(result) && result >= 0 && result <= 1
//syubil:no_nan
func clamp01(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0
	}
	if v >= 1 {
		return 1
	}
	return v
}

func unitToUint8(v float64) uint8 {
	v = clamp01(v)
	return uint8(math.Round(v * 255.0))
}
