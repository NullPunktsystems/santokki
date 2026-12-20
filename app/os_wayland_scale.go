// SPDX-License-Identifier: Unlicense OR MIT

//go:build ((linux && !android) || freebsd) && !nowayland

package app

import (
	"bytes"
	"image"
	"math"
	"os/exec"
	"strconv"
	"unsafe"
)

/*
#include <wayland-client.h>
#include "wayland_fractional_scale.h"
#include "wayland_viewporter.h"

extern const struct wp_fractional_scale_v1_listener gio_fractional_scale_listener;
*/
import "C"

func computeScaleFactor(scale, fracScale120 int, hasViewport bool) float32 {
	if fracScale120 > 0 && hasViewport {
		return float32(fracScale120) / 120.0
	}
	if scale > 0 {
		return float32(scale)
	}
	return 1
}

func computeScaledSize(logical image.Point, scale, fracScale120 int, hasViewport bool) image.Point {
	if fracScale120 > 0 && hasViewport {
		return image.Pt(
			int(math.Round(float64(logical.X)*float64(fracScale120)/120.0)),
			int(math.Round(float64(logical.Y)*float64(fracScale120)/120.0)),
		)
	}
	s := max(1, scale)
	return logical.Mul(s)
}

func computeUnscaledSize(phys image.Point, scale, fracScale120 int, hasViewport bool) image.Point {
	if fracScale120 > 0 && hasViewport {
		return image.Pt(
			int(math.Round(float64(phys.X)*120.0/float64(fracScale120))),
			int(math.Round(float64(phys.Y)*120.0/float64(fracScale120))),
		)
	}
	if scale > 0 {
		return phys.Div(scale)
	}
	return phys
}

func (w *window) scaleFactor() float32 {
	return computeScaleFactor(w.scale, w.fracScale120, w.viewport != nil)
}

func (w *window) scaleSize(logical image.Point) image.Point {
	return computeScaledSize(logical, w.scale, w.fracScale120, w.viewport != nil)
}

func (w *window) unscaleSize(phys image.Point) image.Point {
	return computeUnscaledSize(phys, w.scale, w.fracScale120, w.viewport != nil)
}

func (w *window) syncViewport() {
	if w.surf == nil {
		return
	}
	if w.fracScale120 > 0 && w.viewport != nil {
		C.wl_surface_set_buffer_scale(w.surf, 1)
		if w.size.X > 0 && w.size.Y > 0 {
			C.wp_viewport_set_destination(w.viewport, C.int32_t(w.size.X), C.int32_t(w.size.Y))
		}
	} else if w.scale > 0 {
		C.wl_surface_set_buffer_scale(w.surf, C.int32_t(w.scale))
	}
}

func (w *window) attachFractionalScale(d *wlDisplay) {
	if d == nil || d.fracScaleMgr == nil || d.viewporter == nil || w.surf == nil {
		return
	}
	w.viewport = C.wp_viewporter_get_viewport(d.viewporter, w.surf)
	w.fracScale = C.wp_fractional_scale_manager_v1_get_fractional_scale(d.fracScaleMgr, w.surf)
	if w.fracScale != nil {
		C.wp_fractional_scale_v1_add_listener(w.fracScale, &C.gio_fractional_scale_listener, unsafe.Pointer(w.surf))
	}
}

func (w *window) destroyFractionalScale() {
	if w.fracScale != nil {
		C.wp_fractional_scale_v1_destroy(w.fracScale)
		w.fracScale = nil
	}
	if w.viewport != nil {
		C.wp_viewport_destroy(w.viewport)
		w.viewport = nil
	}
}

func (d *wlDisplay) destroyFractionalScaleGlobals() {
	if d.fracScaleMgr != nil {
		C.wp_fractional_scale_manager_v1_destroy(d.fracScaleMgr)
		d.fracScaleMgr = nil
	}
	if d.viewporter != nil {
		C.wp_viewporter_destroy(d.viewporter)
		d.viewporter = nil
	}
}

// detectUIScale reports the system UI scale, or 1.0 if it fails.
func detectUIScale() float32 {
	// TODO: What about other window environments?
	out, err := exec.Command("gsettings", "get", "org.gnome.desktop.interface", "text-scaling-factor").Output()
	if err != nil {
		return 1.0
	}
	scale, err := strconv.ParseFloat(string(bytes.TrimSpace(out)), 32)
	if err != nil {
		return 1.0
	}
	return float32(scale)
}

// fromFixed converts a Wayland wl_fixed_t 23.8 number to float32.
func fromFixed(v C.wl_fixed_t) float32 {
	// Convert to float64 to avoid overflow.
	// From wayland-util.h.
	b := ((1023 + 44) << 52) + (1 << 51) + uint64(v)
	f := math.Float64frombits(b) - (3 << 43)
	return float32(f)
}

//export gio_onFractionalScalePreferred
func gio_onFractionalScalePreferred(data unsafe.Pointer, fs *C.struct_wp_fractional_scale_v1, scale120 C.uint32_t) {
	w := callbackLoad(data).(*window)
	if scale120 == 0 || int(scale120) == w.fracScale120 {
		return
	}
	w.fracScale120 = int(scale120)
	w.fullDamage = true
	w.syncViewport()
	w.draw(true)
}
