// SPDX-License-Identifier: Unlicense OR MIT

package app

import (
	"image"
	"math"
	"testing"
)

func TestWindowStateJSONAndOffScreenClamping(t *testing.T) {
	t.Parallel()

	orig := WindowState{
		X:         2400,
		Y:         120,
		Width:     1600,
		Height:    900,
		Maximized: true,
		Monitor:   "DP-2",
		Scale:     1.5,
	}
	raw, err := orig.MarshalState()
	if err != nil {
		t.Fatalf("MarshalState: %v", err)
	}
	got, err := UnmarshalWindowState(raw)
	if err != nil {
		t.Fatalf("UnmarshalWindowState: %v", err)
	}
	if got != orig {
		t.Fatalf("roundtrip mismatch: got %+v, want %+v", got, orig)
	}

	// Unplug external monitor DP-2 -> window at X=2400 must clamp back onto primary eDP-1!
	monitors := []MonitorRect{
		{Name: "eDP-1", Bounds: image.Rect(0, 0, 1920, 1080), Primary: true},
	}
	clamped := got.ClampToMonitors(monitors, image.Pt(640, 480))
	if clamped.Monitor != "eDP-1" {
		t.Fatalf("clamped Monitor = %q, want eDP-1", clamped.Monitor)
	}
	if !clamped.Bounds().In(monitors[0].Bounds) {
		t.Fatalf("clamped bounds %v outside primary monitor %v", clamped.Bounds(), monitors[0].Bounds)
	}

	// Oversized + negative/NaN scale safety.
	huge := WindowState{X: -500, Y: -200, Width: 5000, Height: 4000, Scale: float32(math.NaN())}
	if _, err := huge.MarshalState(); err != nil {
		t.Fatalf("MarshalState(NaN): %v", err)
	}
	cHuge := huge.ClampToMonitors(monitors, image.Pt(320, 240))
	if cHuge.Bounds() != monitors[0].Bounds {
		t.Fatalf("oversized clamp = %v, want %v", cHuge.Bounds(), monitors[0].Bounds)
	}
}
