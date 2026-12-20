// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/santokki/liquidglass"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/paint"
)

func TestParseSize(t *testing.T) {
	pt, err := parseSize("1440x900")
	if err != nil {
		t.Fatalf("parseSize(1440x900) error: %v", err)
	}
	if pt != image.Pt(1440, 900) {
		t.Fatalf("got %v, want (1440,900)", pt)
	}
	for _, bad := range []string{"", "1440", "0x900", "-10x20", "99999x100", "abcxdef"} {
		if _, err := parseSize(bad); err == nil {
			t.Errorf("parseSize(%q) expected error, got nil", bad)
		}
	}
}

func TestRenderBackdropDarkLightAndPhase(t *testing.T) {
	dark0 := image.NewRGBA(image.Rect(0, 0, 128, 96))
	dark1 := image.NewRGBA(image.Rect(0, 0, 128, 96))
	light0 := image.NewRGBA(image.Rect(0, 0, 128, 96))

	RenderBackdrop(dark0, true, 0.0)
	RenderBackdrop(dark1, true, 0.5)
	RenderBackdrop(light0, false, 0.0)

	var darkLum, lightLum float64
	diffPhase := 0
	for i := 0; i < len(dark0.Pix); i += 4 {
		darkLum += float64(dark0.Pix[i]) + float64(dark0.Pix[i+1]) + float64(dark0.Pix[i+2])
		lightLum += float64(light0.Pix[i]) + float64(light0.Pix[i+1]) + float64(light0.Pix[i+2])
		if dark0.Pix[i] != dark1.Pix[i] || dark0.Pix[i+1] != dark1.Pix[i+1] {
			diffPhase++
		}
	}
	if lightLum <= darkLum*2.0 {
		t.Fatalf("expected light backdrop to be much brighter than dark (light=%.0f, dark=%.0f)", lightLum, darkLum)
	}
	if diffPhase == 0 {
		t.Fatalf("expected phase animation to move highlight across backdrop")
	}
}

func TestExtractGlassElementsAndCrop2x(t *testing.T) {
	var ops op.Ops
	viewport := image.Rect(0, 0, 800, 600)

	st1 := op.Offset(image.Pt(40, 60)).Push(&ops)
	lg1 := paint.NewLiquidGlassOp(image.Point{}, image.Pt(240, 120), liquidglass.ParamsForStyle(liquidglass.StyleClear, true, 0.25, 16))
	lg1.Add(&ops)
	paint.PaintOp{}.Add(&ops)
	st1.Pop()

	st2 := op.Offset(image.Pt(320, 180)).Push(&ops)
	lg2 := paint.NewLiquidGlassOp(image.Point{}, image.Pt(300, 200), liquidglass.ParamsForStyle(liquidglass.StyleFrosted, true, 0.25, 14))
	lg2.Add(&ops)
	paint.PaintOp{}.Add(&ops)
	st2.Pop()

	elems := ExtractGlassElements(&ops, viewport)
	if len(elems) != 2 {
		t.Fatalf("got %d glass elements, want 2", len(elems))
	}
	if elems[0].Rect != image.Rect(40, 60, 280, 180) {
		t.Errorf("elem[0].Rect = %v, want (40,60)-(280,180)", elems[0].Rect)
	}
	if elems[1].Rect != image.Rect(320, 180, 620, 380) {
		t.Errorf("elem[1].Rect = %v, want (320,180)-(620,380)", elems[1].Rect)
	}

	src := image.NewRGBA(viewport)
	RenderBackdrop(src, true, 0.0)
	cropImg, cropRect := CropAndScale2x(src, elems[0].Rect, 20)
	wantCrop := image.Rect(20, 40, 300, 200)
	if cropRect != wantCrop {
		t.Fatalf("cropRect = %v, want %v", cropRect, wantCrop)
	}
	if cropImg.Bounds().Dx() != wantCrop.Dx()*2 || cropImg.Bounds().Dy() != wantCrop.Dy()*2 {
		t.Fatalf("cropImg size = %v, want %dx%d", cropImg.Bounds().Size(), wantCrop.Dx()*2, wantCrop.Dy()*2)
	}

	// Small capsule (h <= 80px) must auto-select 4x nearest-neighbor zoom.
	pillRect := image.Rect(100, 20, 320, 56) // 220x36px capsule
	if z := resolveCropZoom(0, pillRect); z != 4 {
		t.Fatalf("resolveCropZoom(0, 220x36) = %d, want 4", z)
	}
	if z := resolveCropZoom(0, elems[1].Rect); z != 2 {
		t.Fatalf("resolveCropZoom(0, 300x200) = %d, want 2", z)
	}
	crop4x, cropRect4x := CropAndScaleNx(src, pillRect, 20, 4)
	if crop4x.Bounds().Dx() != cropRect4x.Dx()*4 || crop4x.Bounds().Dy() != cropRect4x.Dy()*4 {
		t.Fatalf("crop4x size = %v, want %dx%d", crop4x.Bounds().Size(), cropRect4x.Dx()*4, cropRect4x.Dy()*4)
	}
}

func TestHeadlessGPUEndToEndShowcase(t *testing.T) {
	rend, err := NewRenderer(640, 400)
	if err != nil {
		t.Skipf("headless GPU unavailable in this environment: %v", err)
	}
	rend.Release()

	outDir := t.TempDir()
	showcase := filepath.Join("..", "..", "stk", "examples", "glass_showcase.stk")
	if _, err := os.Stat(showcase); err != nil {
		t.Fatalf("showcase file missing: %v", err)
	}

	cfg := config{
		dir:      showcase,
		outDir:   outDir,
		sizeStr:  "640x400",
		backdrop: BackdropBoth,
		crops:    true,
		video:    false,
	}
	if err := run(context.Background(), cfg); err != nil {
		t.Fatalf("run(glass_showcase.stk) failed: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(outDir, "index.json"))
	if err != nil {
		t.Fatalf("read index.json: %v", err)
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal index.json: %v", err)
	}
	if len(m.Shots) != 2 {
		t.Fatalf("got %d shots, want 2 (dark + light)", len(m.Shots))
	}
	for _, shot := range m.Shots {
		f, err := os.Open(shot.Path)
		if err != nil {
			t.Fatalf("open %s: %v", shot.Path, err)
		}
		img, err := png.Decode(f)
		_ = f.Close()
		if err != nil {
			t.Fatalf("decode %s: %v", shot.Path, err)
		}
		if img.Bounds().Dx() != 640 || img.Bounds().Dy() != 400 {
			t.Errorf("%s bounds = %v, want 640x400", shot.Path, img.Bounds())
		}
		if len(shot.Crops) == 0 {
			t.Errorf("%s expected auto-extracted glass crops > 0", shot.Path)
		}
	}
}
