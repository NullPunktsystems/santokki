// SPDX-License-Identifier: Unlicense OR MIT

package headless

import (
	"image"
	"image/color"
	"testing"

	"github.com/NullPunktsystems/santokki/internal/f32color"
	"github.com/NullPunktsystems/santokki/liquidglass"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
)

func TestHeadless(t *testing.T) {
	w, release := newTestWindow(t)
	defer release()

	sz := w.size
	col := color.NRGBA{A: 0xff, R: 0xca, G: 0xfe}
	var ops op.Ops
	paint.ColorOp{Color: col}.Add(&ops)
	// Paint only part of the screen to avoid the glClear optimization.
	paint.FillShape(&ops, col, clip.Rect(image.Rect(0, 0, sz.X-100, sz.Y-100)).Op())
	if err := w.Frame(&ops); err != nil {
		t.Fatal(err)
	}

	img := image.NewRGBA(image.Rectangle{Max: w.Size()})
	err := w.Screenshot(img)
	if err != nil {
		t.Fatal(err)
	}
	if isz := img.Bounds().Size(); isz != sz {
		t.Errorf("got %v screenshot, expected %v", isz, sz)
	}
	if got := img.RGBAAt(0, 0); got != f32color.NRGBAToRGBA(col) {
		t.Errorf("got color %v, expected %v", got, f32color.NRGBAToRGBA(col))
	}
}

func TestClipping(t *testing.T) {
	w, release := newTestWindow(t)
	defer release()

	col := color.NRGBA{A: 0xff, R: 0xca, G: 0xfe}
	col2 := color.NRGBA{A: 0xff, R: 0x00, G: 0xfe}
	var ops op.Ops
	paint.ColorOp{Color: col}.Add(&ops)
	clip.RRect{
		Rect: image.Rect(50, 50, 250, 250),
		SE:   75,
	}.Push(&ops)
	paint.PaintOp{}.Add(&ops)
	paint.ColorOp{Color: col2}.Add(&ops)
	clip.RRect{
		Rect: image.Rect(100, 100, 350, 350),
		NW:   75,
	}.Push(&ops)
	paint.PaintOp{}.Add(&ops)
	if err := w.Frame(&ops); err != nil {
		t.Fatal(err)
	}

	img := image.NewRGBA(image.Rectangle{Max: w.Size()})
	err := w.Screenshot(img)
	if err != nil {
		t.Fatal(err)
	}
	if *dumpImages {
		if err := saveImage("clip.png", img); err != nil {
			t.Fatal(err)
		}
	}
	var bg color.NRGBA
	tests := []struct {
		x, y  int
		color color.NRGBA
	}{
		{120, 120, col},
		{130, 130, col2},
		{210, 210, col2},
		{230, 230, bg},
	}
	for _, test := range tests {
		if got := img.RGBAAt(test.x, test.y); got != f32color.NRGBAToRGBA(test.color) {
			t.Errorf("(%d,%d): got color %v, expected %v", test.x, test.y, got, f32color.NRGBAToRGBA(test.color))
		}
	}
}

func TestDepth(t *testing.T) {
	w, release := newTestWindow(t)
	defer release()
	var ops op.Ops

	blue := color.NRGBA{B: 0xFF, A: 0xFF}
	paint.FillShape(&ops, blue, clip.Rect(image.Rect(0, 0, 50, 100)).Op())
	red := color.NRGBA{R: 0xFF, A: 0xFF}
	paint.FillShape(&ops, red, clip.Rect(image.Rect(0, 0, 100, 50)).Op())
	if err := w.Frame(&ops); err != nil {
		t.Fatal(err)
	}

	img := image.NewRGBA(image.Rectangle{Max: w.Size()})
	err := w.Screenshot(img)
	if err != nil {
		t.Fatal(err)
	}
	if *dumpImages {
		if err := saveImage("depth.png", img); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		x, y  int
		color color.NRGBA
	}{
		{25, 25, red},
		{75, 25, red},
		{25, 75, blue},
	}
	for _, test := range tests {
		if got := img.RGBAAt(test.x, test.y); got != f32color.NRGBAToRGBA(test.color) {
			t.Errorf("(%d,%d): got color %v, expected %v", test.x, test.y, got, f32color.NRGBAToRGBA(test.color))
		}
	}
}

func TestNoOps(t *testing.T) {
	w, release := newTestWindow(t)
	defer release()
	if err := w.Frame(nil); err != nil {
		t.Error(err)
	}
}

func TestLiquidGlassThinPillSRGBAndSplitDraw(t *testing.T) {
	w, release := newTestWindow(t)
	defer release()

	var ops op.Ops
	// Dark studio obsidian backdrop (#0B0E14) across the whole window.
	bgCol := color.NRGBA{R: 0x0B, G: 0x0E, B: 0x14, A: 0xFF}
	paint.FillShape(&ops, bgCol, clip.Rect(image.Rectangle{Max: w.Size()}).Op())

	// 1. Thin 220x34px dark-mode StyleClear pill at (60, 60): must NOT double-gamma
	// wash out #0B0E14 + rgba(18,22,30,0.42) into chalky #40+ grey, and outer
	// pixels >= 4px outside must remain untouched #0B0E14 without a wide white halo.
	pillOrigin := image.Pt(60, 60)
	pillSize := image.Pt(220, 34)
	pillParams := liquidglass.ParamsForStyle(liquidglass.StyleClear, true, 0.08, 17)
	offPill := op.Offset(pillOrigin).Push(&ops)
	lgPill := paint.NewLiquidGlassOp(image.Point{}, pillSize, pillParams)
	lgPill.Backdrop = image.NewRGBA(image.Rect(0, 0, 16, 16))
	lgPill.Add(&ops)
	paint.PaintOp{}.Add(&ops)
	offPill.Pop()

	// 2. Large 320x240px StyleFrosted modal at (60, 140) exercising Split-Draw
	// interior + 4 rim strips on sRGB FBO.
	modalOrigin := image.Pt(60, 140)
	modalSize := image.Pt(320, 240)
	modalParams := liquidglass.ParamsForStyle(liquidglass.StyleFrosted, true, 0.08, 16)
	offModal := op.Offset(modalOrigin).Push(&ops)
	lgModal := paint.NewLiquidGlassOp(image.Point{}, modalSize, modalParams)
	lgModal.Backdrop = image.NewRGBA(image.Rect(0, 0, 16, 16))
	lgModal.Add(&ops)
	paint.PaintOp{}.Add(&ops)
	offModal.Pop()

	if err := w.Frame(&ops); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rectangle{Max: w.Size()})
	if err := w.Screenshot(img); err != nil {
		t.Fatal(err)
	}

	// Pill interior center (170, 77): blend of #0B0E14 (11,14,20) and #12161E (18,22,30)
	// at alpha 0.42 is ~(14, 17, 24). Without sRGB output linearization this washed out to >60!
	pillCenter := img.RGBAAt(170, 77)
	if pillCenter.R > 32 || pillCenter.G > 36 || pillCenter.B > 46 {
		t.Fatalf("thin pill center double-gamma washed out on sRGB FBO: got %+v, want dark obsidian <= (32,36,46)", pillCenter)
	}

	// Modal Split-Draw interior center (220, 260) must match dark frosted obsidian without washout.
	modalCenter := img.RGBAAt(220, 260)
	if modalCenter.R > 36 || modalCenter.G > 40 || modalCenter.B > 52 {
		t.Fatalf("frosted modal Split-Draw interior double-gamma washed out: got %+v", modalCenter)
	}

	// Far outside pill (60+110, 52) must be exact backdrop #0B0E14 (zero wide halo).
	outside := img.RGBAAt(170, 52)
	if outside != f32color.NRGBAToRGBA(bgCol) {
		t.Fatalf("unexpected halo 8px above pill: got %+v, want %+v", outside, bgCol)
	}
}

func newTestWindow(t *testing.T) (*Window, func()) {
	t.Helper()
	sz := image.Point{X: 800, Y: 600}
	w, err := NewWindow(sz.X, sz.Y)
	if err != nil {
		t.Skipf("headless windows not supported: %v", err)
	}
	return w, func() {
		w.Release()
	}
}
