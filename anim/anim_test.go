// SPDX-License-Identifier: Unlicense OR MIT

package anim

import (
	"image/color"
	"math"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/op"
)

func TestSpringExtremeDTStability(t *testing.T) {
	configs := []struct {
		name string
		cfg  SpringConfig
	}{
		{"Snappy", SpringSnappy},
		{"Smooth", SpringSmooth},
		{"Bouncy", SpringBouncy},
		{"Gentle", SpringGentle},
		{"CADCrisp", SpringCADCrisp},
		{"Overdamped", SpringConfig{Stiffness: 100, Damping: 40, Mass: 1}},
		{"ExtremeOverdamped", SpringConfig{Stiffness: 100, Damping: 1e5, Mass: 1}},
		{"Undamped", SpringConfig{Stiffness: 200, Damping: 0, Mass: 1}},
		{"ZeroStiffness", SpringConfig{Stiffness: 0, Damping: 10, Mass: 1}},
		{"NaNConfig", SpringConfig{Stiffness: math.NaN(), Damping: math.Inf(1), Mass: math.NaN()}},
	}

	extremeDTs := []float64{
		0,
		-1.0 / 60.0,
		1e-9, // 1ns
		1.0 / 1000.0,
		1.0 / 240.0,
		1.0 / 120.0,
		1.0 / 60.0,
		1.0 / 30.0,
		10.0,
		1e6,
		1e300,
		math.NaN(),
		math.Inf(1),
		math.Inf(-1),
	}

	for _, tc := range configs {
		t.Run(tc.name, func(t *testing.T) {
			for _, dt := range extremeDTs {
				s := NewSpring(tc.cfg, 0)
				s.SetTarget(100)
				v := s.Step(dt)
				if !isFinite(v) || !isFinite(s.Value()) || !isFinite(s.Velocity()) {
					t.Fatalf("dt=%v produced non-finite state: val=%v vel=%v", dt, s.Value(), s.Velocity())
				}
			}

			// Guard NaN/Inf setters.
			s := NewSpring(tc.cfg, math.NaN())
			if !isFinite(s.Value()) {
				t.Fatalf("NewSpring(NaN) produced non-finite value: %v", s.Value())
			}
			s.SetTarget(math.NaN())
			s.SetTarget(math.Inf(1))
			s.SetVelocity(math.NaN())
			s.SetVelocity(math.Inf(-1))
			s.Snap(math.Inf(1))
			if !isFinite(s.Value()) || !isFinite(s.Velocity()) || !isFinite(s.Target()) {
				t.Fatalf("non-finite setter corrupted spring state")
			}
		})
	}
}

func TestSpringAnalyticalFrameRateIndependence(t *testing.T) {
	regimes := []struct {
		name string
		cfg  SpringConfig
	}{
		{"Underdamped", SpringBouncy},
		{"CriticallyDamped", SpringSmooth},
		{"Overdamped", SpringConfig{Stiffness: 150, Damping: 35, Mass: 1}},
	}

	rates := []int{30, 60, 120, 240, 1000}
	const totalTime = 0.25

	for _, r := range regimes {
		t.Run(r.name, func(t *testing.T) {
			// Exact single-jump analytical reference at t = 0.25s.
			ref := NewSpring(r.cfg, 0)
			ref.SetTarget(200)
			ref.Step(totalTime)

			for _, hz := range rates {
				s := NewSpring(r.cfg, 0)
				s.SetTarget(200)
				steps := int(math.Round(totalTime * float64(hz)))
				dt := totalTime / float64(steps)
				for i := 0; i < steps; i++ {
					s.Step(dt)
				}
				if diff := math.Abs(s.Value() - ref.Value()); diff > 1e-9 {
					t.Errorf("%dHz pos drift=%e (got %v, want %v)", hz, diff, s.Value(), ref.Value())
				}
				if diff := math.Abs(s.Velocity() - ref.Velocity()); diff > 1e-8 {
					t.Errorf("%dHz vel drift=%e (got %v, want %v)", hz, diff, s.Velocity(), ref.Velocity())
				}
			}
		})
	}
}

func TestSpringEnergyConservationUndamped(t *testing.T) {
	cfg := SpringConfig{Stiffness: 250, Damping: 0, Mass: 2}
	s := NewSpring(cfg, 10)
	s.SetTarget(0)
	s.SetVelocity(15)

	energy := func(sp *Spring) float64 {
		u := sp.Value() - sp.Target()
		v := sp.Velocity()
		return 0.5*cfg.Stiffness*u*u + 0.5*cfg.Mass*v*v
	}

	e0 := energy(&s)
	for i := 0; i < 10000; i++ {
		s.Step(1.0 / 240.0)
	}
	e1 := energy(&s)
	relErr := math.Abs(e1-e0) / e0
	if relErr > 1e-9 {
		t.Fatalf("undamped energy drift too high: relErr=%e (e0=%v, e1=%v)", relErr, e0, e1)
	}
}

func TestSpringConvergenceAndNoOvershootCritical(t *testing.T) {
	for _, tc := range []struct {
		name string
		cfg  SpringConfig
	}{
		{"Smooth", SpringSmooth},
		{"CADCrisp", SpringCADCrisp},
		{"Overdamped", SpringConfig{Stiffness: 200, Damping: 40, Mass: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := NewSpring(tc.cfg, 0)
			s.SetTarget(100)
			prev := 0.0
			for i := 0; i < 1000 && s.Active(); i++ {
				v := s.Step(1.0 / 120.0)
				if v < prev-1e-9 {
					t.Fatalf("non-monotonic step %d: prev=%v cur=%v", i, prev, v)
				}
				if v > 100+1e-9 {
					t.Fatalf("overshoot detected at step %d: %v > 100", i, v)
				}
				prev = v
			}
			if s.Active() {
				t.Fatalf("spring failed to settle within 1000 frames: val=%v vel=%v", s.Value(), s.Velocity())
			}
			if s.Value() != 100 || s.Velocity() != 0 {
				t.Fatalf("settled spring not snapped: val=%v vel=%v", s.Value(), s.Velocity())
			}
		})
	}
}

func TestSpringMidFlightRetargetContinuity(t *testing.T) {
	s := NewSpring(SpringSnappy, 0)
	s.SetTarget(100)

	// Run partway through flight so velocity is strongly positive.
	for i := 0; i < 12; i++ {
		s.Step(1.0 / 120.0)
	}
	posBefore := s.Value()
	velBefore := s.Velocity()
	if velBefore <= 10 {
		t.Fatalf("expected strong positive velocity mid-flight, got %v", velBefore)
	}

	// Interrupt mid-flight back to 0.
	s.SetTarget(0)
	if s.Value() != posBefore {
		t.Fatalf("position jumped on SetTarget: before=%v after=%v", posBefore, s.Value())
	}
	if s.Velocity() != velBefore {
		t.Fatalf("velocity not preserved on SetTarget: before=%v after=%v", velBefore, s.Velocity())
	}

	// Over a tiny dt, positive momentum must continue carrying pos slightly forward
	// before spring restoring force decelerates and reverses it (C1 continuity).
	posNext := s.Step(1e-4)
	if posNext <= posBefore {
		t.Fatalf("expected C1 momentum carry-through, got posBefore=%v posNext=%v", posBefore, posNext)
	}

	// Eventually settles cleanly at new target 0.
	for i := 0; i < 1000 && s.Active(); i++ {
		s.Step(1.0 / 120.0)
	}
	if s.Active() || s.Value() != 0 || s.Velocity() != 0 {
		t.Fatalf("failed to settle after retarget: active=%v val=%v vel=%v", s.Active(), s.Value(), s.Velocity())
	}
}

func TestSpringDriveIdleZeroInvalidations(t *testing.T) {
	var r input.Router
	var ops op.Ops
	s := NewSpring(SpringCADCrisp, 0)
	now := time.Unix(1000, 0)

	// Idle spring must emit zero invalidations.
	r.Frame(&ops)
	s.Drive(now, r.Source())
	if _, wakeup := r.WakeupTime(); wakeup {
		t.Fatalf("idle spring scheduled unexpected wakeup")
	}

	s.SetTarget(100)
	activeFrames := 0
	wakeups := 0
	for i := 0; i < 500; i++ {
		now = now.Add(time.Second / 120)
		r.Frame(&ops)
		s.Drive(now, r.Source())
		_, hasWakeup := r.WakeupTime()
		if hasWakeup {
			wakeups++
		}
		if s.Active() {
			activeFrames++
		} else {
			break
		}
	}
	if s.Active() {
		t.Fatalf("spring did not settle")
	}
	if wakeups != activeFrames {
		t.Fatalf("wakeups=%d != active frames=%d", wakeups, activeFrames)
	}

	// Subsequent Drive calls after settling must emit zero invalidations.
	for i := 0; i < 10; i++ {
		now = now.Add(time.Second / 120)
		r.Frame(&ops)
		s.Drive(now, r.Source())
		if _, hasWakeup := r.WakeupTime(); hasWakeup {
			t.Fatalf("settled spring emitted extra invalidation on frame %d", i)
		}
	}
}

func TestSpringConfigFromResponse(t *testing.T) {
	cfg := SpringConfigFromResponse(0.3, 1.0)
	s := NewSpring(cfg, 0)
	s.SetTarget(1)
	for i := 0; i < 500 && s.Active(); i++ {
		s.Step(1.0 / 120.0)
	}
	if s.Active() || s.Value() != 1 {
		t.Fatalf("response spring failed to settle: active=%v val=%v", s.Active(), s.Value())
	}

	// Guard invalid params.
	bad := SpringConfigFromResponse(math.NaN(), -5)
	if !isFinite(bad.Stiffness) || !isFinite(bad.Damping) || bad.Stiffness <= 0 {
		t.Fatalf("invalid SpringConfigFromResponse fallback: %+v", bad)
	}
}

func TestSpring2D(t *testing.T) {
	var r input.Router
	var ops op.Ops
	s := NewSpring2D(SpringSnappy, f32.Pt(10, 20))
	if s.Active() {
		t.Fatalf("newly created Spring2D should be settled")
	}
	s.SetTarget(f32.Pt(300, -150))
	if !s.Active() {
		t.Fatalf("Spring2D should be active after SetTarget")
	}

	now := time.Unix(2000, 0)
	wakeups := 0
	for i := 0; i < 600 && s.Active(); i++ {
		now = now.Add(time.Second / 120)
		r.Frame(&ops)
		s.Drive(now, r.Source())
		if _, ok := r.WakeupTime(); ok {
			wakeups++
		}
	}
	if s.Active() {
		t.Fatalf("Spring2D failed to settle: val=%v vel=%v", s.Value(), s.Velocity())
	}
	got := s.Value()
	if got.X != 300 || got.Y != -150 {
		t.Fatalf("Spring2D settled at %v, want (300,-150)", got)
	}
	if wakeups == 0 {
		t.Fatalf("expected invalidations while Spring2D was active")
	}
}

func TestColorSpringPerceptualLinear(t *testing.T) {
	// Linear midpoint between pure red (255,0,0) and pure green (0,255,0):
	// linear 0.5 -> sRGB ~0.7353 -> uint8(188), avoiding dark muddy (128,128,0).
	red := color.NRGBA{R: 255, G: 0, B: 0, A: 255}
	green := color.NRGBA{R: 0, G: 255, B: 0, A: 255}
	mid := LerpColorLinear(red, green, 0.5)
	if mid.R < 185 || mid.R > 190 || mid.G < 185 || mid.G > 190 || mid.B != 0 || mid.A != 255 {
		t.Fatalf("unexpected linear midpoint: got %+v, want ~NRGBA{188,188,0,255}", mid)
	}

	// Round-trip sRGB <-> linear across all 256 8-bit values.
	for i := 0; i < 256; i++ {
		srgb := float64(i) / 255.0
		rt := LinearToSRGB(SRGBToLinear(srgb))
		if uint8(math.Round(rt*255.0)) != uint8(i) {
			t.Fatalf("sRGB round-trip failed for %d: got %v", i, rt*255.0)
		}
	}

	// ColorSpring convergence.
	cs := NewColorSpring(SpringSmooth, red)
	cs.SetTarget(green)
	for i := 0; i < 600 && cs.Active(); i++ {
		cs.Step(1.0 / 120.0)
	}
	if cs.Active() {
		t.Fatalf("ColorSpring failed to settle")
	}
	if cs.Value() != green {
		t.Fatalf("ColorSpring settled at %+v, want %+v", cs.Value(), green)
	}
}

func TestCubicBezierAndTimeline(t *testing.T) {
	curves := []CubicBezier{
		EaseLinear,
		EaseDefault,
		EaseIn,
		EaseOut,
		EaseInOut,
		EaseAppleStandard,
		EaseAppleDecelerate,
		EaseAppleAccelerate,
		{X1: 0.34, Y1: 1.56, X2: 0.64, Y2: 1.0}, // overshoot curve
	}
	for _, c := range curves {
		if c.Sample(0) != 0 || c.Sample(1) != 1 {
			t.Fatalf("curve %+v endpoints invalid: (0)=%v (1)=%v", c, c.Sample(0), c.Sample(1))
		}
		if c.Sample(math.NaN()) != 0 || c.Sample(-1) != 0 || c.Sample(2) != 1 {
			t.Fatalf("curve %+v out-of-range clamping failed", c)
		}
		mid := c.Sample(0.5)
		if !isFinite(mid) {
			t.Fatalf("curve %+v produced non-finite midpoint", c)
		}
	}

	tl := NewTimeline(0.5, EaseAppleStandard)
	tl.Delay = 0.1
	tl.Start()

	if tl.Step(0.05) != 0 || tl.Progress() != 0 {
		t.Fatalf("timeline should remain at 0 during delay")
	}
	vHalf := tl.Step(0.30) // elapsed = 0.35 -> 0.25 into 0.5 duration -> progress 0.5
	if math.Abs(tl.Progress()-0.5) > 1e-9 {
		t.Fatalf("expected progress 0.5, got %v", tl.Progress())
	}
	if vHalf <= 0.5 {
		t.Fatalf("EaseAppleStandard at 0.5 should be > 0.5, got %v", vHalf)
	}

	// Reverse mid-flight back to 0.
	tl.Reverse()
	tl.Step(1.0)
	if tl.Active() || tl.Progress() != 0 || tl.Value() != 0 {
		t.Fatalf("reversed timeline failed to return to 0: active=%v prog=%v val=%v", tl.Active(), tl.Progress(), tl.Value())
	}
}

func TestStaggerGroup(t *testing.T) {
	sg := NewStaggerGroup(4, 0.2, 0.05, EaseAppleDecelerate)
	sg.Delay = 0.1
	// TotalDuration = 0.1 + 3*0.05 + 0.2 = 0.45
	if math.Abs(sg.TotalDuration()-0.45) > 1e-9 {
		t.Fatalf("TotalDuration=%v, want 0.45", sg.TotalDuration())
	}

	sg.Start()
	sg.Step(0.15) // item 0 at 0.05/0.2 = 0.25, item 1 at start, items 2,3 at 0.
	if math.Abs(sg.ProgressAt(0)-0.25) > 1e-9 {
		t.Fatalf("item 0 progress=%v, want 0.25", sg.ProgressAt(0))
	}
	if sg.ProgressAt(1) != 0 || sg.ProgressAt(2) != 0 || sg.ProgressAt(-1) != 0 || sg.ProgressAt(99) != 0 {
		t.Fatalf("unexpected stagger progress at t=0.15")
	}
	sg.Step(0.02) // t=0.17: items 0 and 1 active, item 2 starts at 0.20
	if !sg.ItemActive(0) || !sg.ItemActive(1) || sg.ItemActive(2) {
		t.Fatalf("unexpected ItemActive flags at t=0.17")
	}

	sg.Step(1.0)
	if sg.Active() || !sg.Done() {
		t.Fatalf("StaggerGroup should be done after 1.15s")
	}
	for i := 0; i < 4; i++ {
		if sg.ValueAt(i) != 1 {
			t.Fatalf("item %d ValueAt=%v, want 1", i, sg.ValueAt(i))
		}
	}
}

func TestZeroAllocations(t *testing.T) {
	var src input.Source
	now := time.Unix(3000, 0)

	s := NewSpring(SpringSnappy, 0)
	s.SetTarget(100)
	if allocs := testing.AllocsPerRun(100, func() {
		now = now.Add(time.Millisecond)
		s.Drive(now, src)
		if !s.Active() {
			s.SetTarget(100 - s.Target())
		}
	}); allocs != 0 {
		t.Errorf("Spring.Drive allocated %.0f times, want 0", allocs)
	}

	s2 := NewSpring2D(SpringBouncy, f32.Pt(0, 0))
	s2.SetTarget(f32.Pt(100, 200))
	if allocs := testing.AllocsPerRun(100, func() {
		now = now.Add(time.Millisecond)
		s2.Drive(now, src)
		if !s2.Active() {
			s2.SetTarget(f32.Pt(100-s2.Target().X, 200-s2.Target().Y))
		}
	}); allocs != 0 {
		t.Errorf("Spring2D.Drive allocated %.0f times, want 0", allocs)
	}

	cs := NewColorSpring(SpringSmooth, color.NRGBA{R: 255, A: 255})
	cs.SetTarget(color.NRGBA{G: 255, A: 255})
	if allocs := testing.AllocsPerRun(100, func() {
		now = now.Add(time.Millisecond)
		cs.Drive(now, src)
		if !cs.Active() {
			cs.SetTarget(color.NRGBA{B: 255, A: 255})
		}
	}); allocs != 0 {
		t.Errorf("ColorSpring.Drive allocated %.0f times, want 0", allocs)
	}

	tl := NewTimeline(0.3, EaseAppleStandard)
	tl.Start()
	if allocs := testing.AllocsPerRun(100, func() {
		now = now.Add(time.Millisecond)
		tl.Drive(now, src)
		if !tl.Active() {
			tl.Start()
		}
	}); allocs != 0 {
		t.Errorf("Timeline.Drive allocated %.0f times, want 0", allocs)
	}

	sg := NewStaggerGroup(8, 0.25, 0.03, EaseAppleDecelerate)
	sg.Start()
	if allocs := testing.AllocsPerRun(100, func() {
		now = now.Add(time.Millisecond)
		sg.Drive(now, src)
		_ = sg.ValueAt(3)
		if !sg.Active() {
			sg.Start()
		}
	}); allocs != 0 {
		t.Errorf("StaggerGroup.Drive allocated %.0f times, want 0", allocs)
	}
}

var (
	benchSinkF64   float64
	benchSinkPt    f32.Point
	benchSinkColor color.NRGBA
)

func BenchmarkSpringStep(b *testing.B) {
	s := NewSpring(SpringSnappy, 0)
	s.SetTarget(100)
	const dt = 1.0 / 240.0
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !s.Active() {
			s.SetTarget(100 - s.Target())
		}
		benchSinkF64 = s.Step(dt)
	}
}

func BenchmarkSpring2DStep(b *testing.B) {
	s := NewSpring2D(SpringSnappy, f32.Pt(0, 0))
	s.SetTarget(f32.Pt(100, 200))
	const dt = 1.0 / 240.0
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !s.Active() {
			s.SetTarget(f32.Pt(100-s.Target().X, 200-s.Target().Y))
		}
		benchSinkPt = s.Step(dt)
	}
}

func BenchmarkColorSpringStep(b *testing.B) {
	cs := NewColorSpring(SpringSmooth, color.NRGBA{R: 255, G: 64, B: 32, A: 255})
	cs.SetTarget(color.NRGBA{R: 32, G: 192, B: 255, A: 255})
	const dt = 1.0 / 240.0
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !cs.Active() {
			if cs.Target().R == 32 {
				cs.SetTarget(color.NRGBA{R: 255, G: 64, B: 32, A: 255})
			} else {
				cs.SetTarget(color.NRGBA{R: 32, G: 192, B: 255, A: 255})
			}
		}
		benchSinkColor = cs.Step(dt)
	}
}

func BenchmarkTimelineStep(b *testing.B) {
	tl := NewTimeline(0.35, EaseAppleStandard)
	tl.Start()
	const dt = 1.0 / 240.0
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !tl.Active() {
			tl.Start()
		}
		benchSinkF64 = tl.Step(dt)
	}
}

func BenchmarkStaggerGroupStep(b *testing.B) {
	sg := NewStaggerGroup(16, 0.3, 0.025, EaseAppleDecelerate)
	sg.Start()
	const dt = 1.0 / 240.0
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !sg.Active() {
			sg.Start()
		}
		sg.Step(dt)
		benchSinkF64 = sg.ValueAt(i & 15)
	}
}
