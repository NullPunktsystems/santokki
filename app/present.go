// SPDX-License-Identifier: Unlicense OR MIT

package app

import (
	"image"

	"github.com/NullPunktsystems/santokki/unit"
)

// PresentMode controls swapchain presentation synchronization and latency.
type PresentMode uint8

const (
	// PresentDefault lets the platform backend choose its default presentation mode.
	PresentDefault PresentMode = iota
	// PresentFIFO synchronizes presentation to display vblank (tear-free, lowest power).
	PresentFIFO
	// PresentMailbox uses non-blocking latest-frame replacement when supported by
	// the backend (lowest latency, tear-free), falling back safely to FIFO.
	PresentMailbox
)

// Option returns a Window Option that configures the swapchain presentation mode.
func (m PresentMode) Option() Option {
	return PresentModeOption(m)
}

// PresentModeOption configures the preferred swapchain PresentMode for a Window.
// Backends that do not support the requested mode fall back safely to their default.
func PresentModeOption(mode PresentMode) Option {
	return func(_ unit.Metric, cnf *Config) {
		cnf.PresentMode = mode
	}
}

// String returns the presentation mode name.
func (m PresentMode) String() string {
	switch m {
	case PresentDefault:
		return "default"
	case PresentFIFO:
		return "fifo"
	case PresentMailbox:
		return "mailbox"
	default:
		return ""
	}
}

// PresentMode returns the currently configured swapchain presentation mode.
// PresentMode is safe for concurrent use.
func (w *Window) PresentMode() PresentMode {
	return PresentMode(w.presentMode.Load())
}

// DamageRects records per-frame dirty damage rectangles (in pixel coordinates,
// top-left origin) for partial presentation on the next frame.
//
// Supported backends (Wayland wl_surface_damage_buffer and EGL
// eglSwapBuffersWithDamageKHR/EXT) submit only the specified damage regions;
// unsupported backends treat DamageRects as a safe no-op and present the full
// frame. The recorded damage rectangles are automatically cleared after each
// Present.
//
// DamageRects is safe for concurrent use.
func (w *Window) DamageRects(rects ...image.Rectangle) {
	w.damageMu.Lock()
	w.damageRects = w.damageRects[:0]
	for _, r := range rects {
		r = r.Canon()
		if !r.Empty() {
			w.damageRects = append(w.damageRects, r)
		}
	}
	w.damageMu.Unlock()
}

// ClearDamageRects clears any pending per-frame damage rectangles so the next
// Present submits a full-surface update.
//
// ClearDamageRects is safe for concurrent use.
func (w *Window) ClearDamageRects() {
	w.damageMu.Lock()
	w.damageRects = w.damageRects[:0]
	w.damageMu.Unlock()
}

// takeDamageRects copies and clears pending per-frame damage rectangles.
func (w *Window) takeDamageRects() []image.Rectangle {
	w.damageMu.Lock()
	defer w.damageMu.Unlock()
	if len(w.damageRects) == 0 {
		return nil
	}
	out := make([]image.Rectangle, len(w.damageRects))
	copy(out, w.damageRects)
	w.damageRects = w.damageRects[:0]
	return out
}
