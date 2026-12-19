// SPDX-License-Identifier: Unlicense OR MIT

package app

import (
	"encoding/json"
	"image"
	"math"
)

// MonitorRect describes an attached display work area in virtual desktop pixels.
type MonitorRect struct {
	Name    string          `json:"name"`
	Bounds  image.Rectangle `json:"bounds"`
	Primary bool            `json:"primary,omitempty"`
}

// WindowState captures JSON-serializable window placement, mode, and monitor
// metadata for deterministic restore across restarts and display reconfigurations.
type WindowState struct {
	X          int     `json:"x"`
	Y          int     `json:"y"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	Maximized  bool    `json:"maximized,omitempty"`
	Fullscreen bool    `json:"fullscreen,omitempty"`
	Monitor    string  `json:"monitor,omitempty"`
	Scale      float32 `json:"scale,omitempty"`
}

// Bounds returns the window rectangle in virtual desktop pixels.
func (s WindowState) Bounds() image.Rectangle {
	return image.Rect(s.X, s.Y, s.X+max(0, s.Width), s.Y+max(0, s.Height))
}

// MarshalState encodes s as JSON after sanitizing non-finite Scale values.
func (s WindowState) MarshalState() ([]byte, error) {
	if math.IsNaN(float64(s.Scale)) || math.IsInf(float64(s.Scale), 0) || s.Scale < 0 {
		s.Scale = 0
	}
	return json.Marshal(s)
}

// UnmarshalWindowState decodes a JSON-serialized WindowState.
func UnmarshalWindowState(data []byte) (WindowState, error) {
	var s WindowState
	if err := json.Unmarshal(data, &s); err != nil {
		return WindowState{}, err
	}
	if math.IsNaN(float64(s.Scale)) || math.IsInf(float64(s.Scale), 0) || s.Scale < 0 {
		s.Scale = 0
	}
	return s, nil
}

// ClampToMonitors guarantees a restored WindowState is visible within an
// attached monitor work area (preventing stranded off-screen windows after
// unplugging an external display), enforces minSize, and caps dimensions to
// the target monitor bounds.
func (s WindowState) ClampToMonitors(monitors []MonitorRect, minSize image.Point) WindowState {
	minW := max(minSize.X, 1)
	minH := max(minSize.Y, 1)
	if s.Width < minW {
		s.Width = minW
	}
	if s.Height < minH {
		s.Height = minH
	}
	if len(monitors) == 0 {
		return s
	}

	target := selectTargetMonitor(s, monitors)
	tb := target.Bounds.Canon()
	if tb.Empty() {
		return s
	}

	if s.Width > tb.Dx() {
		s.Width = tb.Dx()
	}
	if s.Height > tb.Dy() {
		s.Height = tb.Dy()
	}

	maxX := tb.Max.X - s.Width
	maxY := tb.Max.Y - s.Height
	if s.X < tb.Min.X {
		s.X = tb.Min.X
	} else if s.X > maxX {
		s.X = maxX
	}
	if s.Y < tb.Min.Y {
		s.Y = tb.Min.Y
	} else if s.Y > maxY {
		s.Y = maxY
	}
	s.Monitor = target.Name
	return s
}

func selectTargetMonitor(s WindowState, monitors []MonitorRect) MonitorRect {
	// 1. Prefer the monitor with the largest visible overlap area with s.Bounds().
	wb := s.Bounds()
	bestIdx := -1
	bestArea := 0
	for i, m := range monitors {
		inter := wb.Intersect(m.Bounds.Canon())
		area := inter.Dx() * inter.Dy()
		if area > bestArea {
			bestArea = area
			bestIdx = i
		}
	}
	if bestIdx >= 0 {
		return monitors[bestIdx]
	}

	// 2. Fall back to matching saved monitor name if still attached.
	if s.Monitor != "" {
		for _, m := range monitors {
			if m.Name == s.Monitor {
				return m
			}
		}
	}

	// 3. Fall back to primary monitor, else first attached monitor.
	for _, m := range monitors {
		if m.Primary {
			return m
		}
	}
	return monitors[0]
}
