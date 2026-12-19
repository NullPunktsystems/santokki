// SPDX-License-Identifier: Unlicense OR MIT

// Package anim implements a zero-allocation, analytical spring physics and
// animation choreography engine for high-refresh (120-240Hz) UI and CAD motion.
package anim

import (
	"math"
	"time"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/op"
)

// Pre-boxed InvalidateCmd avoids a per-frame interface boxing allocation.
var invalidateNow input.Command = op.InvalidateCmd{}

// Default settle tolerances for 1D spring motion.
const (
	DefaultRestDisplacement = 1e-4
	DefaultRestVelocity     = 1e-4

	// criticalEpsilon defines the band around damping ratio 1.0 treated as
	// critically damped to avoid numerical cancellation in sqrt(|1 - zeta^2|).
	criticalEpsilon = 1e-6

	// expUnderflowCutoff is the decay exponent beyond which exp(-x) underflows
	// to 0 in IEEE-754 float64 (~709.78), preventing 0*Inf = NaN products.
	expUnderflowCutoff = 700.0
)

// SpringConfig parameterizes a damped harmonic oscillator:
//
//	m*x'' + c*x' + k*(x - target) = 0
//
// Zero-valued Mass defaults to 1.0. Zero-valued RestDisplacement and
// RestVelocity default to DefaultRestDisplacement and DefaultRestVelocity.
type SpringConfig struct {
	Stiffness        float64 // Spring constant k (> 0).
	Damping          float64 // Damping coefficient c (>= 0).
	Mass             float64 // Oscillator mass m (> 0; 0 defaults to 1).
	RestDisplacement float64 // Settle position threshold (0 defaults to 1e-4).
	RestVelocity     float64 // Settle velocity threshold (0 defaults to 1e-4).
}

// Apple-grade and CAD spring presets (Mass = 1).
var (
	// SpringSnappy provides crisp, responsive motion for buttons, toggles, and
	// interactive pills with a subtle natural settle.
	SpringSnappy = SpringConfig{
		Stiffness:        400,
		Damping:          32,
		Mass:             1,
		RestDisplacement: DefaultRestDisplacement,
		RestVelocity:     DefaultRestVelocity,
	}

	// SpringSmooth provides critically damped, zero-overshoot motion for sheets,
	// sidebars, and Liquid Glass surface transitions.
	SpringSmooth = SpringConfig{
		Stiffness:        220,
		Damping:          29.664793948382652, // 2*sqrt(220), zeta = 1.0
		Mass:             1,
		RestDisplacement: DefaultRestDisplacement,
		RestVelocity:     DefaultRestVelocity,
	}

	// SpringBouncy provides lively under-damped motion with expressive overshoot
	// for popovers, badges, and playful Liquid Glass feedback.
	SpringBouncy = SpringConfig{
		Stiffness:        350,
		Damping:          20,
		Mass:             1,
		RestDisplacement: DefaultRestDisplacement,
		RestVelocity:     DefaultRestVelocity,
	}

	// SpringGentle provides calm, low-frequency motion for ambient layout
	// shifts and large panel reveals.
	SpringGentle = SpringConfig{
		Stiffness:        120,
		Damping:          20,
		Mass:             1,
		RestDisplacement: DefaultRestDisplacement,
		RestVelocity:     DefaultRestVelocity,
	}

	// SpringCADCrisp provides ultra-fast, critically damped zero-overshoot
	// snapping tailored for CAD viewport cameras, gizmos, and inspectors.
	SpringCADCrisp = SpringConfig{
		Stiffness:        600,
		Damping:          48.98979485566356, // 2*sqrt(600), zeta = 1.0
		Mass:             1,
		RestDisplacement: DefaultRestDisplacement,
		RestVelocity:     DefaultRestVelocity,
	}
)

// SpringConfigFromResponse constructs a SpringConfig from perceptual response
// duration (in seconds, > 0) and damping ratio zeta (>= 0), matching Apple's
// response/dampingRatio spring parameterization (omega0 = 2*pi/response).
//
//syubil:no_nan
func SpringConfigFromResponse(response, dampingRatio float64) SpringConfig {
	if math.IsNaN(response) || math.IsInf(response, 0) || response < 1e-3 || response > 1e3 {
		return SpringSmooth
	}
	if response == 0 {
		return SpringSmooth
	}
	if math.IsNaN(dampingRatio) || math.IsInf(dampingRatio, 0) || dampingRatio < 0 || dampingRatio > 1e3 {
		dampingRatio = 1.0
	}
	omega0 := 6.283185307179586 / response
	stiffness := omega0 * omega0
	damping := 2.0 * dampingRatio * omega0
	return SpringConfig{
		Stiffness:        stiffness,
		Damping:          damping,
		Mass:             1,
		RestDisplacement: DefaultRestDisplacement,
		RestVelocity:     DefaultRestVelocity,
	}
}

// Spring is a zero-allocation, value-type 1D analytical Hooke's Law spring.
// It integrates the exact closed-form ODE solution for under-damped,
// critically-damped, and over-damped regimes, making it unconditionally stable
// at any frame dt (30Hz, 60Hz, 120Hz, 240Hz, 1000Hz, or arbitrary time jumps).
type Spring struct {
	Config SpringConfig

	pos      float64
	vel      float64
	target   float64
	lastTime time.Time
	active   bool
}

// NewSpring returns a settled Spring initialized at initial with the given config.
func NewSpring(cfg SpringConfig, initial float64) Spring {
	v := sanitizeFinite(initial, 0)
	return Spring{
		Config: cfg,
		pos:    v,
		target: v,
	}
}

// Value returns the current spring position.
func (s *Spring) Value() float64 {
	return sanitizeFinite(s.pos, 0)
}

// Value32 returns the current spring position as float32.
func (s *Spring) Value32() float32 {
	return float32(sanitizeFinite(s.pos, 0))
}

// Target returns the current target position.
func (s *Spring) Target() float64 {
	return sanitizeFinite(s.target, 0)
}

// Velocity returns the current instantaneous velocity (units/second).
func (s *Spring) Velocity() float64 {
	return sanitizeFinite(s.vel, 0)
}

// Active reports whether the spring is currently in motion and requires
// subsequent frame updates. Once settled, Active returns false so callers can
// omit op.InvalidateCmd for 0% idle CPU usage.
//
func (s *Spring) Active() bool {
	return s.active
}

// Settled is the inverse of Active.
//
func (s *Spring) Settled() bool {
	return !s.active
}

// SetTarget updates the spring target while preserving current position and
// velocity (C1-continuous mid-flight interruption). Non-finite targets are ignored.
func (s *Spring) SetTarget(target float64) {
	if !isFinite(target) {
		return
	}
	s.pos = sanitizeFinite(s.pos, target)
	s.vel = sanitizeFinite(s.vel, 0)
	s.target = target
	restPos, restVel := s.restThresholds()
	if math.Abs(s.pos-s.target) <= restPos && math.Abs(s.vel) <= restVel {
		s.pos = target
		s.vel = 0
		s.active = false
		s.lastTime = time.Time{}
		return
	}
	s.active = true
}

// SetVelocity injects an instantaneous velocity impulse (units/second) and
// wakes the spring if the impulse exceeds the settle threshold.
func (s *Spring) SetVelocity(vel float64) {
	if !isFinite(vel) {
		return
	}
	s.pos = sanitizeFinite(s.pos, 0)
	s.target = sanitizeFinite(s.target, s.pos)
	s.vel = vel
	restPos, restVel := s.restThresholds()
	if math.Abs(s.pos-s.target) > restPos || math.Abs(s.vel) > restVel {
		s.active = true
	}
}

// Snap immediately moves the spring to value, zeroes velocity, and marks it settled.
func (s *Spring) Snap(value float64) {
	v := sanitizeFinite(value, 0)
	s.pos = v
	s.target = v
	s.vel = 0
	s.active = false
	s.lastTime = time.Time{}
}

// Step advances the spring analytically by dt seconds and returns the new value.
// Non-positive, NaN, or non-finite dt values are handled safely without corrupting
// state: dt <= 0 or NaN is a no-op; +Inf snaps directly to the target (for damped
// springs).
func (s *Spring) Step(dt float64) float64 {
	s.pos = sanitizeFinite(s.pos, 0)
	s.target = sanitizeFinite(s.target, s.pos)
	s.vel = sanitizeFinite(s.vel, 0)

	if !s.active {
		return s.pos
	}
	if math.IsNaN(dt) || dt <= 0 {
		return s.pos
	}

	k, c, m := s.normalizedParams()
	restPos, restVel := s.restThresholds()

	// Degenerate zero-stiffness spring cannot pull toward target; snap cleanly.
	if k <= 0 {
		s.pos = s.target
		s.vel = 0
		s.active = false
		s.lastTime = time.Time{}
		return s.pos
	}

	// +Inf dt: any positively damped spring has fully converged to target.
	if math.IsInf(dt, 1) {
		if c > 0 {
			s.pos = s.target
			s.vel = 0
			s.active = false
			s.lastTime = time.Time{}
		}
		return s.pos
	}

	if m <= 0 {
		m = 1.0
	}
	if m == 0 {
		return s.pos
	}
	u0 := s.pos - s.target
	v0 := s.vel

	omega0 := math.Sqrt(math.Max(0, k/m))
	critDenom := 2.0 * math.Sqrt(math.Max(0, k*m))
	if critDenom == 0 {
		s.pos = s.target
		s.vel = 0
		s.active = false
		s.lastTime = time.Time{}
		return s.pos
	}
	zeta := c / critDenom

	var u, v float64

	switch {
	case zeta < 1.0-criticalEpsilon:
		// Under-damped (including undamped zeta == 0).
		decay := zeta * omega0 * dt
		if decay > expUnderflowCutoff {
			u = 0
			v = 0
		} else {
			omegaD := omega0 * math.Sqrt(math.Max(0, 1.0-zeta*zeta))
			phase := omegaD * dt
			if omegaD != 0 && isFinite(phase) {
				expTerm := math.Exp(-decay)
				sinP, cosP := math.Sincos(phase)
				a := u0
				b := (v0 + zeta*omega0*u0) / omegaD
				u = expTerm * (a*cosP + b*sinP)
				v = expTerm * ((b*omegaD-a*zeta*omega0)*cosP - (a*omegaD+b*zeta*omega0)*sinP)
			} else if c == 0 {
				u = u0
				v = v0
			}
		}

	case zeta <= 1.0+criticalEpsilon:
		// Critically damped.
		decay := omega0 * dt
		if decay > expUnderflowCutoff {
			u = 0
			v = 0
		} else {
			expTerm := math.Exp(-decay)
			b := v0 + omega0*u0
			u = expTerm * (u0 + b*dt)
			v = expTerm * (v0 - omega0*b*dt)
		}

	default:
		// Over-damped (zeta > 1): rationalize r1 to avoid catastrophic cancellation.
		sqrtTerm := math.Sqrt(math.Max(0, zeta*zeta-1.0))
		gamma := omega0 * sqrtTerm
		sum := zeta + sqrtTerm
		twoGamma := 2.0 * gamma
		if sum != 0 {
			r1 := -omega0 / sum
			r2 := -omega0 * sum

			d1 := r1 * dt
			if d1 >= -expUnderflowCutoff && twoGamma != 0 {
				e1 := math.Exp(d1)
				var e2 float64
				d2 := r2 * dt
				if d2 >= -expUnderflowCutoff {
					e2 = math.Exp(d2)
				}
				c2 := (r1*u0 - v0) / twoGamma
				c1 := u0 - c2
				u = c1*e1 + c2*e2
				v = c1*r1*e1 + c2*r2*e2
			}
		}
	}

	if !isFinite(u) || !isFinite(v) {
		s.pos = s.target
		s.vel = 0
		s.active = false
		s.lastTime = time.Time{}
		return s.pos
	}

	s.pos = s.target + u
	s.vel = v

	if c > 0 && math.Abs(u) <= restPos && math.Abs(v) <= restVel {
		s.pos = s.target
		s.vel = 0
		s.active = false
		s.lastTime = time.Time{}
	}

	return s.pos
}

// Advance steps the spring using the wall-clock timestamp now (typically gtx.Now).
// On the first frame after activation, it anchors lastTime without jumping.
func (s *Spring) Advance(now time.Time) float64 {
	if !s.active {
		s.lastTime = time.Time{}
		return s.Value()
	}
	if s.lastTime.IsZero() {
		s.lastTime = now
		return s.Value()
	}
	dt := now.Sub(s.lastTime).Seconds()
	s.lastTime = now
	return s.Step(dt)
}

// Drive advances the spring to now and schedules an immediate op.InvalidateCmd
// on src if and only if the spring remains active (0% idle CPU when settled).
func (s *Spring) Drive(now time.Time, src input.Source) float64 {
	val := s.Advance(now)
	InvalidateIf(src, s.active)
	return val
}

// InvalidateIf schedules an immediate redraw on src using a pre-boxed
// op.InvalidateCmd (zero heap allocations) only when active is true.
//
func InvalidateIf(src input.Source, active bool) bool {
	if active {
		src.Execute(invalidateNow)
		return true
	}
	return false
}

func (s *Spring) normalizedParams() (k, c, m float64) {
	k = s.Config.Stiffness
	if !isFinite(k) || k <= 0 {
		k = 0
	}
	c = s.Config.Damping
	if !isFinite(c) || c < 0 {
		c = 0
	}
	m = s.Config.Mass
	if !isFinite(m) || m <= 0 {
		m = 1.0
	}
	return k, c, m
}

func (s *Spring) restThresholds() (pos, vel float64) {
	pos = s.Config.RestDisplacement
	if !isFinite(pos) || pos <= 0 {
		pos = DefaultRestDisplacement
	}
	vel = s.Config.RestVelocity
	if !isFinite(vel) || vel <= 0 {
		vel = DefaultRestVelocity
	}
	return pos, vel
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

//syubil:requires finite(fallback)
//syubil:ensures finite(result)
//syubil:no_nan
func sanitizeFinite(v, fallback float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fallback
	}
	return v
}
