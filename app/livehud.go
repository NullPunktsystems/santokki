// SPDX-License-Identifier: Unlicense OR MIT

package app

import (
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/NullPunktsystems/santokki/op"
)

// LiveHUDCmd is an alias for [op.LiveHUDCmd] so callers can submit
// gtx.Execute(app.LiveHUDCmd{Hz: 10}) directly from UI code.
type LiveHUDCmd = op.LiveHUDCmd

const maxLiveHUDHz = 240.0

// liveHUDController manages a single coalesced background ticker goroutine for
// always-updating HUD/telemetry counters. When disabled (hz <= 0), no goroutine
// or timer exists and idle CPU usage is zero.
type liveHUDController struct {
	rateBits atomic.Uint64

	mu      sync.Mutex
	running bool
	closed  bool
	stopCh  chan struct{}
	doneCh  chan struct{}
	rateCh  chan float64
}

func sanitizeLiveHUDRate(hz float64) float64 {
	if math.IsNaN(hz) || hz <= 0 {
		return 0
	}
	if math.IsInf(hz, 1) || hz > maxLiveHUDHz {
		return maxLiveHUDHz
	}
	return hz
}

func liveHUDInterval(hz float64) time.Duration {
	if hz <= 0 {
		return 0
	}
	d := time.Duration(float64(time.Second) / hz)
	if d < time.Millisecond {
		return time.Millisecond
	}
	return d
}

func (c *liveHUDController) rate() float64 {
	return math.Float64frombits(c.rateBits.Load())
}

func (c *liveHUDController) setRate(hz float64, onTick func()) {
	hz = sanitizeLiveHUDRate(hz)
	c.rateBits.Store(math.Float64bits(hz))

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	if hz <= 0 {
		if !c.running {
			c.mu.Unlock()
			return
		}
		stopCh := c.stopCh
		doneCh := c.doneCh
		c.running = false
		c.stopCh = nil
		c.doneCh = nil
		c.rateCh = nil
		c.mu.Unlock()

		close(stopCh)
		<-doneCh
		return
	}

	if c.running {
		// Coalesce pending rate updates without blocking.
		select {
		case <-c.rateCh:
		default:
		}
		c.rateCh <- hz
		c.mu.Unlock()
		return
	}

	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	rateCh := make(chan float64, 1)
	c.running = true
	c.stopCh = stopCh
	c.doneCh = doneCh
	c.rateCh = rateCh
	c.mu.Unlock()

	go runLiveHUDTicker(hz, stopCh, doneCh, rateCh, onTick)
}

func (c *liveHUDController) close() {
	c.mu.Lock()
	c.closed = true
	c.rateBits.Store(0)
	if !c.running {
		c.mu.Unlock()
		return
	}
	stopCh := c.stopCh
	doneCh := c.doneCh
	c.running = false
	c.stopCh = nil
	c.doneCh = nil
	c.rateCh = nil
	c.mu.Unlock()

	close(stopCh)
	<-doneCh
}

func runLiveHUDTicker(initialHz float64, stopCh <-chan struct{}, doneCh chan<- struct{}, rateCh <-chan float64, onTick func()) {
	defer close(doneCh)
	ticker := time.NewTicker(liveHUDInterval(initialHz))
	defer ticker.Stop()

	for {
		select {
		case <-stopCh:
			return
		case newHz := <-rateCh:
			if newHz <= 0 {
				return
			}
			ticker.Reset(liveHUDInterval(newHz))
		case <-ticker.C:
			if onTick != nil {
				onTick()
			}
		}
	}
}

// SetLiveHUDRate configures a coalesced periodic frame invalidation rate (in Hz)
// for always-updating HUD/telemetry overlays (e.g., 2Hz–60Hz FPS counters).
//
// Passing hz <= 0 disables periodic invalidation and stops the ticker goroutine
// completely so idle CPU usage is zero. Values above 240 Hz are clamped to 240 Hz.
//
// SetLiveHUDRate is safe for concurrent use from any goroutine.
func (w *Window) SetLiveHUDRate(hz float64) {
	w.liveHUD.setRate(hz, w.Invalidate)
}

// LiveHUDRate returns the currently active live-HUD invalidation rate in Hz,
// or 0 if disabled.
//
// LiveHUDRate is safe for concurrent use.
func (w *Window) LiveHUDRate() float64 {
	return w.liveHUD.rate()
}
