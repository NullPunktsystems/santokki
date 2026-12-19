// SPDX-License-Identifier: Unlicense OR MIT

package app

import (
	"image"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
)

func TestPresentModeOptions(t *testing.T) {
	var cfg Config
	var m unit.Metric
	PresentModeOption(PresentMailbox)(m, &cfg)
	if cfg.PresentMode != PresentMailbox || cfg.PresentMode.String() != "mailbox" {
		t.Fatalf("got %v (%q), want mailbox", cfg.PresentMode, cfg.PresentMode.String())
	}
	PresentFIFO.Option()(m, &cfg)
	if cfg.PresentMode != PresentFIFO || cfg.PresentMode.String() != "fifo" {
		t.Fatalf("got %v (%q), want fifo", cfg.PresentMode, cfg.PresentMode.String())
	}
	PresentDefault.Option()(m, &cfg)
	if cfg.PresentMode != PresentDefault || cfg.PresentMode.String() != "default" {
		t.Fatalf("got %v (%q), want default", cfg.PresentMode, cfg.PresentMode.String())
	}
}

func TestDamageRectsConcurrent(t *testing.T) {
	var w Window
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := range 200 {
				w.DamageRects(
					image.Rect(id*10, j, id*10+20, j+10),
					image.Rect(50, 50, 10, 10), // reversed, canonicalized
					image.Rectangle{},          // empty, filtered
				)
				_ = w.takeDamageRects()
			}
		}(i)
	}
	wg.Wait()

	w.DamageRects(image.Rect(100, 100, 20, 40), image.Rectangle{})
	got := w.takeDamageRects()
	if len(got) != 1 || got[0] != image.Rect(20, 40, 100, 100) {
		t.Fatalf("unexpected canonicalized damage rects: %v", got)
	}
	// Second take must be empty (auto-cleared after present).
	if again := w.takeDamageRects(); len(again) != 0 {
		t.Fatalf("expected empty damage rects after take, got %v", again)
	}
}

func TestLiveHUDControllerCoalescedAndRace(t *testing.T) {
	var ctrl liveHUDController
	var ticks atomic.Int64

	// Disabled by default, invalid values sanitize to 0.
	if ctrl.rate() != 0 {
		t.Fatalf("initial rate = %v, want 0", ctrl.rate())
	}
	ctrl.setRate(math.NaN(), func() { ticks.Add(1) })
	ctrl.setRate(-10, func() { ticks.Add(1) })
	if ctrl.rate() != 0 {
		t.Fatalf("sanitized rate = %v, want 0", ctrl.rate())
	}
	ctrl.setRate(math.Inf(1), func() { ticks.Add(1) })
	if ctrl.rate() != maxLiveHUDHz {
		t.Fatalf("clamped rate = %v, want %v", ctrl.rate(), maxLiveHUDHz)
	}

	// Concurrent rate updates under -race.
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			rates := []float64{60, 120, 0, 30, 100, 0, 80}
			for _, hz := range rates {
				ctrl.setRate(hz, func() { ticks.Add(1) })
				_ = ctrl.rate()
				time.Sleep(time.Millisecond)
			}
		}(i)
	}
	wg.Wait()

	// Enable at 100 Hz, confirm ticks arrive, then disable and verify zero idle ticks.
	ticks.Store(0)
	ctrl.setRate(100, func() { ticks.Add(1) })
	deadline := time.Now().Add(500 * time.Millisecond)
	for ticks.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if ticks.Load() < 2 {
		t.Fatalf("expected >=2 live-HUD ticks at 100Hz, got %d", ticks.Load())
	}

	ctrl.setRate(0, func() { ticks.Add(1) })
	afterDisable := ticks.Load()
	time.Sleep(40 * time.Millisecond)
	if ticks.Load() != afterDisable {
		t.Fatalf("ticks continued after disabling live-HUD: %d -> %d", afterDisable, ticks.Load())
	}

	// Close prevents any future goroutine spawn.
	ctrl.close()
	ctrl.setRate(60, func() { ticks.Add(1) })
	time.Sleep(30 * time.Millisecond)
	if ticks.Load() != afterDisable {
		t.Fatalf("ticks fired after close(): %d -> %d", afterDisable, ticks.Load())
	}
}

func TestLiveHUDCmdRouterIntegration(t *testing.T) {
	var r input.Router
	r.Source().Execute(LiveHUDCmd{Hz: 15})
	r.Frame(new(op.Ops))
	hz, ok := r.LiveHUDRate()
	if !ok || hz != 15 {
		t.Fatalf("LiveHUDRate() = (%v, %v), want (15, true)", hz, ok)
	}
	// Consumed once per frame.
	if _, ok := r.LiveHUDRate(); ok {
		t.Fatalf("expected LiveHUDRate to reset after read")
	}
}
