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

	// Stop any active ticker from the concurrent stress loop, then enable at 100 Hz
	// with a channel-backed callback (zero sleep-polling).
	ctrl.setRate(0, nil)
	ticks.Store(0)
	tickCh := make(chan struct{}, 8)
	onTick := func() {
		ticks.Add(1)
		select {
		case tickCh <- struct{}{}:
		default:
		}
	}
	ctrl.setRate(100, onTick)
	for i := range 2 {
		select {
		case <-tickCh:
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for live-HUD tick %d/2 at 100Hz", i+1)
		}
	}

	ctrl.setRate(0, onTick)
	if ctrl.rate() != 0 {
		t.Fatalf("rate after disable = %v, want 0", ctrl.rate())
	}
	// Drain any already-queued signal from before disable, then confirm no new ticks arrive.
	for {
		select {
		case <-tickCh:
		default:
			goto drained
		}
	}
drained:
	select {
	case <-tickCh:
		t.Fatalf("ticks continued after disabling live-HUD")
	case <-time.After(40 * time.Millisecond):
	}

	// Close prevents any future goroutine spawn and keeps rate() == 0.
	ctrl.close()
	ctrl.setRate(60, onTick)
	if ctrl.rate() != 0 {
		t.Fatalf("rate after close() + setRate(60) = %v, want 0", ctrl.rate())
	}
	select {
	case <-tickCh:
		t.Fatalf("ticks fired after close()")
	case <-time.After(30 * time.Millisecond):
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
