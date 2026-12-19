// SPDX-License-Identifier: Unlicense OR MIT

package anim

import (
	"time"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/io/input"
)

// Spring2D is a zero-allocation, value-type 2D analytical spring for animating
// screen positions, widget sizes, camera pan offsets, and Liquid Glass surfaces.
type Spring2D struct {
	X Spring
	Y Spring
}

// NewSpring2D returns a settled Spring2D initialized at initial with cfg on both axes.
func NewSpring2D(cfg SpringConfig, initial f32.Point) Spring2D {
	return Spring2D{
		X: NewSpring(cfg, float64(initial.X)),
		Y: NewSpring(cfg, float64(initial.Y)),
	}
}

// Value returns the current 2D position/size.
func (s *Spring2D) Value() f32.Point {
	return f32.Point{
		X: s.X.Value32(),
		Y: s.Y.Value32(),
	}
}

// Target returns the current 2D target.
func (s *Spring2D) Target() f32.Point {
	return f32.Point{
		X: float32(s.X.Target()),
		Y: float32(s.Y.Target()),
	}
}

// Velocity returns the current 2D velocity vector (units/second).
func (s *Spring2D) Velocity() f32.Point {
	return f32.Point{
		X: float32(s.X.Velocity()),
		Y: float32(s.Y.Velocity()),
	}
}

// Active reports whether either axis is currently in motion.
//
func (s *Spring2D) Active() bool {
	return s.X.Active() || s.Y.Active()
}

// Settled reports whether both axes have settled at their targets.
//
func (s *Spring2D) Settled() bool {
	return !s.Active()
}

// SetTarget updates the 2D target while preserving per-axis velocity.
func (s *Spring2D) SetTarget(target f32.Point) {
	s.X.SetTarget(float64(target.X))
	s.Y.SetTarget(float64(target.Y))
}

// SetVelocity injects a 2D velocity impulse (units/second).
func (s *Spring2D) SetVelocity(vel f32.Point) {
	s.X.SetVelocity(float64(vel.X))
	s.Y.SetVelocity(float64(vel.Y))
}

// Snap immediately moves both axes to pos, zeroes velocity, and settles the spring.
func (s *Spring2D) Snap(pos f32.Point) {
	s.X.Snap(float64(pos.X))
	s.Y.Snap(float64(pos.Y))
}

// Step advances both axes analytically by dt seconds and returns the new 2D value.
func (s *Spring2D) Step(dt float64) f32.Point {
	return f32.Point{
		X: float32(s.X.Step(dt)),
		Y: float32(s.Y.Step(dt)),
	}
}

// Advance steps both axes using timestamp now and returns the new 2D value.
func (s *Spring2D) Advance(now time.Time) f32.Point {
	return f32.Point{
		X: float32(s.X.Advance(now)),
		Y: float32(s.Y.Advance(now)),
	}
}

// Drive advances both axes to now and emits op.InvalidateCmd on src only while
// at least one axis remains active.
func (s *Spring2D) Drive(now time.Time, src input.Source) f32.Point {
	val := s.Advance(now)
	InvalidateIf(src, s.Active())
	return val
}
