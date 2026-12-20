// SPDX-License-Identifier: Unlicense OR MIT

//go:build ((linux && !android) || freebsd) && !nowayland

package app

import (
	"image"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/f32"
)

func TestWaylandPointerCoalescerHighPollingRate(t *testing.T) {
	t.Parallel()

	var c wlPointerCoalescer
	lastPos := f32.Pt(10, 20)

	// No pending motion -> flush returns false.
	if _, _, ok := c.flush(lastPos); ok {
		t.Fatal("flush on empty coalescer returned ok=true")
	}

	// Simulate an 8000Hz burst of 16 motion events within a single wl_pointer.frame.
	for i := 1; i <= 16; i++ {
		c.record(f32.Pt(float32(10+i), float32(20+i*2)), time.Duration(i)*time.Millisecond)
	}
	pos, ts, ok := c.flush(lastPos)
	if !ok {
		t.Fatal("expected coalesced motion event on flush")
	}
	wantPos := f32.Pt(26, 52)
	if pos != wantPos || ts != 16*time.Millisecond {
		t.Fatalf("coalesced = (%v, %v), want (%v, 16ms)", pos, ts, wantPos)
	}
	lastPos = pos

	// Second flush without new motion must be a no-op.
	if _, _, ok := c.flush(lastPos); ok {
		t.Fatal("expected second flush without motion to return false")
	}

	// Duplicate move to identical lastPos must be suppressed.
	c.record(lastPos, 17*time.Millisecond)
	if _, _, ok := c.flush(lastPos); ok {
		t.Fatal("duplicate move to identical position was not suppressed")
	}

	// Reset discards pending motion (e.g. on wl_pointer.leave).
	c.record(f32.Pt(100, 200), 18*time.Millisecond)
	c.reset()
	if _, _, ok := c.flush(lastPos); ok {
		t.Fatal("reset did not clear pending motion")
	}
}

func TestWaylandPointerCoalescerZeroAllocs(t *testing.T) {
	var c wlPointerCoalescer
	lastPos := f32.Pt(0, 0)
	if allocs := testing.AllocsPerRun(200, func() {
		c.record(f32.Pt(1, 1), time.Millisecond)
		c.record(f32.Pt(2, 2), 2*time.Millisecond)
		c.record(f32.Pt(3, 4), 3*time.Millisecond)
		if pos, _, ok := c.flush(lastPos); ok {
			lastPos = pos
		}
		lastPos = f32.Pt(0, 0)
	}); allocs != 0 {
		t.Fatalf("wlPointerCoalescer allocs = %.1f, want 0", allocs)
	}
}

func TestWaylandClampDamageRects(t *testing.T) {
	t.Parallel()

	bounds := image.Rect(0, 0, 1920, 1080)
	var buf [8]image.Rectangle

	// 1. Valid partial damage rects are canonicalized and clamped to surface bounds.
	in := []image.Rectangle{
		image.Rect(100, 100, 50, 50),        // non-canonical -> (50,50)-(100,100)
		image.Rect(-20, 10, 40, 60),         // partially outside left -> (0,10)-(40,60)
		image.Rect(2000, 2000, 2100, 2100),  // fully outside -> dropped
		image.Rect(1900, 1060, 2000, 1100),  // clamped to (1900,1060)-(1920,1080)
	}
	clamped, full := clampDamageRects(buf[:0], in, bounds, false)
	if full {
		t.Fatalf("expected partial damage (full=false), got full=true (%v)", clamped)
	}
	want := []image.Rectangle{
		image.Rect(50, 50, 100, 100),
		image.Rect(0, 10, 40, 60),
		image.Rect(1900, 1060, 1920, 1080),
	}
	if len(clamped) != len(want) {
		t.Fatalf("len(clamped) = %d, want %d (%v)", len(clamped), len(want), clamped)
	}
	for i := range want {
		if clamped[i] != want[i] {
			t.Fatalf("clamped[%d] = %v, want %v", i, clamped[i], want[i])
		}
	}

	// 2. forceFull (e.g. after resize/scale change) overrides partial rects.
	clamped, full = clampDamageRects(buf[:0], in, bounds, true)
	if !full || len(clamped) != 1 || clamped[0] != bounds {
		t.Fatalf("forceFull = (%v, %v), want ([%v], true)", clamped, full, bounds)
	}

	// 3. Empty or fully out-of-bounds rects fall back to full surface damage.
	clamped, full = clampDamageRects(buf[:0], []image.Rectangle{image.Rect(3000, 3000, 3100, 3100)}, bounds, false)
	if !full || len(clamped) != 1 || clamped[0] != bounds {
		t.Fatalf("out-of-bounds fallback = (%v, %v), want ([%v], true)", clamped, full, bounds)
	}
	clamped, full = clampDamageRects(buf[:0], nil, bounds, false)
	if !full || len(clamped) != 1 || clamped[0] != bounds {
		t.Fatalf("empty rects fallback = (%v, %v), want ([%v], true)", clamped, full, bounds)
	}
}

func TestWaylandFractionalScaleMath(t *testing.T) {
	t.Parallel()

	// Integer fallback (no wp_viewport).
	if sf := computeScaleFactor(2, 0, false); sf != 2 {
		t.Fatalf("integer scaleFactor = %v, want 2", sf)
	}
	if sz := computeScaledSize(image.Pt(1280, 720), 2, 0, false); sz != image.Pt(2560, 1440) {
		t.Fatalf("integer scaleSize = %v, want (2560, 1440)", sz)
	}

	// Fractional scale 1.3333x (160/120, matching Hyprland 2560x1440 @ 1.33).
	if sz := computeScaledSize(image.Pt(1920, 1080), 2, 160, true); sz != image.Pt(2560, 1440) {
		t.Fatalf("fractional 160/120 scaleSize(1920x1080) = %v, want (2560, 1440)", sz)
	}
	if un := computeUnscaledSize(image.Pt(2560, 1440), 2, 160, true); un != image.Pt(1920, 1080) {
		t.Fatalf("fractional 160/120 unscaleSize(2560x1440) = %v, want (1920, 1080)", un)
	}
}

func TestWaylandClampDamageRectsZeroAllocs(t *testing.T) {
	bounds := image.Rect(0, 0, 1920, 1080)
	in := []image.Rectangle{
		image.Rect(10, 20, 300, 400),
		image.Rect(500, 600, 900, 800),
	}
	var buf [8]image.Rectangle
	if allocs := testing.AllocsPerRun(200, func() {
		clamped, _ := clampDamageRects(buf[:0], in, bounds, false)
		if len(clamped) != 2 {
			t.Fatal("unexpected clamped length")
		}
	}); allocs != 0 {
		t.Fatalf("clampDamageRects allocs = %.1f, want 0", allocs)
	}
}
