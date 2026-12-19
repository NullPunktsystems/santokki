// SPDX-License-Identifier: Unlicense OR MIT

package theme

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
)

func relLum(c color.NRGBA) float64 {
	lin := func(u uint8) float64 {
		v := float64(u) / 255.0
		if v <= 0.03928 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}

func contrastRatio(a, b color.NRGBA) float64 {
	la, lb := relLum(a), relLum(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func TestIndustrialPalettesAndContrast(t *testing.T) {
	dark := PrecisionDark()
	if dark.BgCanvas != hex(0x131415) || dark.BgPanel != hex(0x1A1C1E) || dark.AccentPrimary != hex(0xE86F3A) || dark.ContrastFg != hex(0x111213) {
		t.Fatalf("unexpected PrecisionDark tokens: %+v", dark)
	}
	if cr := contrastRatio(dark.AccentPrimary, dark.ContrastFg); cr < 6.0 {
		t.Fatalf("PrecisionDark AccentPrimary/ContrastFg contrast = %.2f, want >= 6.0 (AA+)", cr)
	}
	if cr := contrastRatio(dark.TextPrimary, dark.BgPanel); cr < 12.0 {
		t.Fatalf("PrecisionDark TextPrimary/BgPanel contrast = %.2f, want >= 12.0", cr)
	}

	light := TechnicalDaylight()
	if light.BgCanvas != hex(0xF2F1EC) || light.BgPanel != hex(0xFFFFFF) || light.AccentPrimary != hex(0xB84316) || light.ContrastFg != hex(0xFFFFFF) {
		t.Fatalf("unexpected TechnicalDaylight tokens: %+v", light)
	}
	if cr := contrastRatio(light.AccentPrimary, light.ContrastFg); cr < 5.4 {
		t.Fatalf("TechnicalDaylight AccentPrimary/ContrastFg contrast = %.2f, want >= 5.4 (AA+)", cr)
	}
}

func TestThemeToggleAndPrimitives(t *testing.T) {
	th := New()
	if !th.Dark || th.TextSize < MinTextSize || th.Radius > RadiusMax {
		t.Fatalf("unexpected default theme: Dark=%v TextSize=%v Radius=%v", th.Dark, th.TextSize, th.Radius)
	}
	th.Toggle()
	if th.Dark || th.Pal.BgCanvas != hex(0xF2F1EC) {
		t.Fatalf("Toggle() did not switch to TechnicalDaylight")
	}
	th.Toggle()
	if !th.Dark || th.Pal.BgCanvas != hex(0x131415) {
		t.Fatalf("second Toggle() did not return to PrecisionDark")
	}

	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(320, 28)),
	}
	// Label enforces >=12sp even if caller passes 8sp.
	lbl := Label(th, "FPS 144.0")
	lbl.TextSize = 8
	dims := CenteredLabel(gtx, th, 28, layout.W, lbl)
	if dims.Size.Y != 28 {
		t.Fatalf("CenteredLabel height = %d, want 28", dims.Size.Y)
	}

	rowDims := HRow(gtx, 28, layout.SpaceBetween,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if gtx.Constraints.Min.Y != 0 {
				t.Errorf("HRow child Min.Y = %d, want 0", gtx.Constraints.Min.Y)
			}
			return CenteredLabel(gtx, th, 28, layout.W, Label(th, "STATUS"))
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return CenteredLabel(gtx, th, 28, layout.E, Label(th, "NOMINAL"))
		}),
	)
	if rowDims.Size.Y != 28 {
		t.Fatalf("HRow height = %d, want 28", rowDims.Size.Y)
	}

	FillRect(gtx, image.Rect(0, 0, 100, 28), 16, th.Pal.BgElevated)
	BorderedRect(gtx, image.Rect(0, 0, 100, 28), 2, 1, th.Pal.BgPanel, th.Pal.BorderStrong)
	if d := Divider(gtx, layout.Horizontal, th.Pal.BorderSubtle); d.Size.Y != 1 {
		t.Fatalf("Horizontal Divider height = %d, want 1", d.Size.Y)
	}
	FocusRing(gtx, image.Rect(0, 0, 100, 28), RadiusMax, th.Pal.AccentPrimary)
	if b := StatusBadge(gtx, th, 22, "NOMINAL", th.Pal.BgElevated, th.Pal.TextPrimary); b.Size.Y != 22 || b.Size.X <= 0 {
		t.Fatalf("StatusBadge dims = %+v", b)
	}
}
