// SPDX-License-Identifier: Unlicense OR MIT

package anim

import (
	"math"
	"time"

	"github.com/NullPunktsystems/santokki/io/input"
)

// CubicBezier represents a 1D timing curve with control points
// (0, 0), (X1, Y1), (X2, Y2), (1, 1), matching CSS / CoreAnimation CAMediaTimingFunction.
type CubicBezier struct {
	X1, Y1 float64
	X2, Y2 float64
}

// Standard UI and Apple CoreAnimation timing curves.
var (
	EaseLinear          = CubicBezier{X1: 0.0, Y1: 0.0, X2: 1.0, Y2: 1.0}
	EaseDefault         = CubicBezier{X1: 0.25, Y1: 0.1, X2: 0.25, Y2: 1.0}
	EaseIn              = CubicBezier{X1: 0.42, Y1: 0.0, X2: 1.0, Y2: 1.0}
	EaseOut             = CubicBezier{X1: 0.0, Y1: 0.0, X2: 0.58, Y2: 1.0}
	EaseInOut           = CubicBezier{X1: 0.42, Y1: 0.0, X2: 0.58, Y2: 1.0}
	EaseAppleStandard   = CubicBezier{X1: 0.25, Y1: 0.1, X2: 0.25, Y2: 1.0}
	EaseAppleDecelerate = CubicBezier{X1: 0.0, Y1: 0.0, X2: 0.2, Y2: 1.0}
	EaseAppleAccelerate = CubicBezier{X1: 0.4, Y1: 0.0, X2: 1.0, Y2: 1.0}
)

// Sample evaluates the cubic-bezier easing curve at normalized time x in [0, 1].
// Uses Newton-Raphson iteration with a guaranteed-convergent bisection fallback.
func (cb CubicBezier) Sample(x float64) float64 {
	if !isFinite(x) || x <= 0 {
		return 0
	}
	if x >= 1 {
		return 1
	}

	x1 := clamp01(cb.X1)
	x2 := clamp01(cb.X2)
	y1 := sanitizeFinite(cb.Y1, 0)
	y2 := sanitizeFinite(cb.Y2, 1)

	// Fast path for linear or zero-initialized CubicBezier.
	if (x1 == y1 && x2 == y2) || (x1 == 0 && y1 == 0 && x2 == 0 && y2 == 0) {
		return x
	}

	// Solve B_x(t) = x for t in [0, 1].
	// B_x(t) = ((ax*t + bx)*t + cx)*t
	cx := 3.0 * x1
	bx := 3.0*(x2-x1) - cx
	ax := 1.0 - cx - bx

	t := x
	const newtonEps = 1e-7
	for i := 0; i < 8; i++ {
		errX := ((ax*t+bx)*t+cx)*t - x
		if math.Abs(errX) < newtonEps {
			break
		}
		dx := (3.0*ax*t+2.0*bx)*t + cx
		if math.Abs(dx) < 1e-6 {
			break
		}
		if dx != 0 {
			next := t - errX/dx
			if next < 0 || next > 1 {
				break
			}
			t = next
		}
	}

	// Guaranteed convergence via bisection if Newton did not reach tolerance.
	errX := ((ax*t+bx)*t+cx)*t - x
	if math.Abs(errX) >= newtonEps {
		lo, hi := 0.0, 1.0
		t = x
		for i := 0; i < 24; i++ {
			cur := ((ax*t+bx)*t + cx) * t
			diff := cur - x
			if math.Abs(diff) < newtonEps {
				break
			}
			if diff < 0 {
				lo = t
			} else {
				hi = t
			}
			t = 0.5 * (lo + hi)
		}
	}

	cy := 3.0 * y1
	by := 3.0*(y2-y1) - cy
	ay := 1.0 - cy - by
	return sanitizeFinite(((ay*t+by)*t+cy)*t, x)
}

// Timeline is a zero-allocation, value-type deterministic animation clock
// driven by a CubicBezier curve with optional start delay and reversal support.
type Timeline struct {
	Duration float64     // Total active duration in seconds (> 0).
	Delay    float64     // Initial delay in seconds (>= 0).
	Curve    CubicBezier // Timing curve (zero value behaves as EaseLinear).

	elapsed  float64
	lastTime time.Time
	running  bool
	reversed bool
}

// NewTimeline returns a ready-to-start Timeline with durationSec seconds and curve.
func NewTimeline(durationSec float64, curve CubicBezier) Timeline {
	if !isFinite(durationSec) || durationSec < 0 {
		durationSec = 0
	}
	return Timeline{
		Duration: durationSec,
		Curve:    curve,
	}
}

// Start resets elapsed time to 0 and starts playing forward.
//
func (tl *Timeline) Start() {
	tl.elapsed = 0
	tl.lastTime = time.Time{}
	tl.reversed = false
	tl.running = true
}

// Reset stops the timeline and returns it to its initial position.
//
func (tl *Timeline) Reset() {
	tl.elapsed = 0
	tl.lastTime = time.Time{}
	tl.reversed = false
	tl.running = false
}

// Reverse flips playback direction from the current progress without jumping.
//
func (tl *Timeline) Reverse() {
	tl.reversed = !tl.reversed
	tl.lastTime = time.Time{}
	tl.running = true
}

// Step advances the timeline by dt seconds and returns the eased value.
func (tl *Timeline) Step(dt float64) float64 {
	if !tl.running {
		return tl.Value()
	}
	if math.IsNaN(dt) || dt <= 0 {
		return tl.Value()
	}

	dur := sanitizePositive(tl.Duration)
	delay := sanitizeNonNegative(tl.Delay)
	total := delay + dur

	if math.IsInf(dt, 1) || total <= 0 {
		if tl.reversed {
			tl.elapsed = 0
		} else {
			tl.elapsed = total
		}
		tl.running = false
		tl.lastTime = time.Time{}
		return tl.Value()
	}

	if tl.reversed {
		tl.elapsed -= dt
		if tl.elapsed <= 0 {
			tl.elapsed = 0
			tl.running = false
			tl.lastTime = time.Time{}
		}
	} else {
		tl.elapsed += dt
		if tl.elapsed >= total {
			tl.elapsed = total
			tl.running = false
			tl.lastTime = time.Time{}
		}
	}
	return tl.Value()
}

// Advance steps the timeline using timestamp now and returns the eased value.
func (tl *Timeline) Advance(now time.Time) float64 {
	if !tl.running {
		tl.lastTime = time.Time{}
		return tl.Value()
	}
	if tl.lastTime.IsZero() {
		tl.lastTime = now
		return tl.Value()
	}
	dt := now.Sub(tl.lastTime).Seconds()
	tl.lastTime = now
	return tl.Step(dt)
}

// Drive advances the timeline to now and schedules op.InvalidateCmd on src
// only while the timeline is running.
func (tl *Timeline) Drive(now time.Time, src input.Source) float64 {
	v := tl.Advance(now)
	InvalidateIf(src, tl.running)
	return v
}

// Progress returns the linear normalized progress in [0, 1].
func (tl *Timeline) Progress() float64 {
	dur := sanitizePositive(tl.Duration)
	delay := sanitizeNonNegative(tl.Delay)
	if dur <= 0 {
		if tl.reversed {
			return 0
		}
		if tl.elapsed >= delay && (tl.running || tl.elapsed > 0) {
			return 1
		}
		return 0
	}
	activeElapsed := tl.elapsed - delay
	if activeElapsed <= 0 {
		return 0
	}
	return clamp01(activeElapsed / dur)
}

// Value returns the eased curve output for the current progress.
func (tl *Timeline) Value() float64 {
	return tl.Curve.Sample(tl.Progress())
}

// Active reports whether the timeline is currently running.
//
func (tl *Timeline) Active() bool {
	return tl.running
}

// Done reports whether the timeline has finished running.
//
func (tl *Timeline) Done() bool {
	return !tl.running
}

// StaggerGroup is a zero-allocation, value-type choreography controller for
// Count items whose animations begin at staggered intervals (Delay + i*Stagger).
// Because item progress is computed analytically on demand from a single clock,
// StaggerGroup handles any number of items with O(1) memory and 0 allocations.
type StaggerGroup struct {
	Count    int         // Number of staggered items (>= 0).
	Duration float64     // Per-item animation duration in seconds (> 0).
	Stagger  float64     // Start-time offset between consecutive items in seconds (>= 0).
	Delay    float64     // Initial group delay before item 0 starts in seconds (>= 0).
	Curve    CubicBezier // Timing curve applied to each item.

	elapsed  float64
	lastTime time.Time
	running  bool
}

// NewStaggerGroup constructs a StaggerGroup for count items.
func NewStaggerGroup(count int, itemDurationSec, staggerSec float64, curve CubicBezier) StaggerGroup {
	if count < 0 {
		count = 0
	}
	return StaggerGroup{
		Count:    count,
		Duration: sanitizeNonNegative(itemDurationSec),
		Stagger:  sanitizeNonNegative(staggerSec),
		Curve:    curve,
	}
}

// TotalDuration returns the total time from t=0 until the final item completes.
func (sg *StaggerGroup) TotalDuration() float64 {
	if sg.Count <= 0 {
		return sanitizeNonNegative(sg.Delay)
	}
	delay := sanitizeNonNegative(sg.Delay)
	dur := sanitizeNonNegative(sg.Duration)
	stagger := sanitizeNonNegative(sg.Stagger)
	return delay + float64(sg.Count-1)*stagger + dur
}

// Start resets the group clock to 0 and starts choreography playback.
//
func (sg *StaggerGroup) Start() {
	sg.elapsed = 0
	sg.lastTime = time.Time{}
	sg.running = sg.Count > 0
}

// Reset stops the group and resets elapsed time to 0.
//
func (sg *StaggerGroup) Reset() {
	sg.elapsed = 0
	sg.lastTime = time.Time{}
	sg.running = false
}

// Step advances the group clock by dt seconds and reports whether it remains active.
func (sg *StaggerGroup) Step(dt float64) bool {
	if !sg.running {
		return false
	}
	if math.IsNaN(dt) || dt <= 0 {
		return sg.running
	}
	total := sg.TotalDuration()
	if math.IsInf(dt, 1) || total <= 0 {
		sg.elapsed = total
		sg.running = false
		sg.lastTime = time.Time{}
		return false
	}
	sg.elapsed += dt
	if sg.elapsed >= total {
		sg.elapsed = total
		sg.running = false
		sg.lastTime = time.Time{}
	}
	return sg.running
}

// Advance steps the group clock using timestamp now and reports whether it remains active.
func (sg *StaggerGroup) Advance(now time.Time) bool {
	if !sg.running {
		sg.lastTime = time.Time{}
		return false
	}
	if sg.lastTime.IsZero() {
		sg.lastTime = now
		return true
	}
	dt := now.Sub(sg.lastTime).Seconds()
	sg.lastTime = now
	return sg.Step(dt)
}

// Drive advances the group clock to now and schedules op.InvalidateCmd on src
// only while the group remains active.
func (sg *StaggerGroup) Drive(now time.Time, src input.Source) bool {
	active := sg.Advance(now)
	InvalidateIf(src, active)
	return active
}

// ProgressAt returns the linear normalized progress in [0, 1] for item index.
// Out-of-range indices safely return 0.
func (sg *StaggerGroup) ProgressAt(index int) float64 {
	if index < 0 || index >= sg.Count {
		return 0
	}
	delay := sanitizeNonNegative(sg.Delay)
	stagger := sanitizeNonNegative(sg.Stagger)
	dur := sanitizePositive(sg.Duration)
	start := delay + float64(index)*stagger
	local := sg.elapsed - start
	if local <= 0 {
		return 0
	}
	if dur <= 0 {
		return 1
	}
	return clamp01(local / dur)
}

// ValueAt returns the eased curve value for item index.
func (sg *StaggerGroup) ValueAt(index int) float64 {
	return sg.Curve.Sample(sg.ProgressAt(index))
}

// ItemActive reports whether item index is currently between its start and end times.
//
func (sg *StaggerGroup) ItemActive(index int) bool {
	if !sg.running || index < 0 || index >= sg.Count {
		return false
	}
	delay := sanitizeNonNegative(sg.Delay)
	stagger := sanitizeNonNegative(sg.Stagger)
	dur := sanitizeNonNegative(sg.Duration)
	start := delay + float64(index)*stagger
	return sg.elapsed >= start && sg.elapsed < start+dur
}

// Active reports whether the stagger group is still running.
//
func (sg *StaggerGroup) Active() bool {
	return sg.running
}

// Done reports whether all items in the stagger group have completed.
//
func (sg *StaggerGroup) Done() bool {
	return !sg.running
}

//syubil:ensures finite(result) && result >= 0
//syubil:no_nan
func sanitizeNonNegative(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	return v
}

//syubil:ensures finite(result) && result >= 0
//syubil:no_nan
func sanitizePositive(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0
	}
	return v
}
