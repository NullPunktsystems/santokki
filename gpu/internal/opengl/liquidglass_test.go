// SPDX-License-Identifier: Unlicense OR MIT

package opengl

import (
	"errors"
	"strings"
	"testing"

	"github.com/NullPunktsystems/santokki/gpu/internal/driver"
	"github.com/NullPunktsystems/santokki/liquidglass"
)

func TestAdaptGLES300Shader(t *testing.T) {
	t.Parallel()

	glesOut := adaptGLES300Shader(liquidglass.ShaderOpenGLESGLSL, true)
	if !strings.HasPrefix(glesOut, "#version 300 es") {
		t.Fatalf("GLES shader should keep #version 300 es header")
	}

	deskOut := adaptGLES300Shader(liquidglass.ShaderOpenGLESGLSL, false)
	if !strings.HasPrefix(deskOut, "#version 330 core") {
		t.Fatalf("desktop GL shader should rewrite to #version 330 core")
	}
	if strings.Contains(deskOut, "precision highp float;") {
		t.Fatalf("desktop GL shader should strip precision qualifier")
	}

	kawaseDesk := adaptGLES300Shader(dualKawaseFragGLES, false)
	if !strings.HasPrefix(kawaseDesk, "#version 330 core") {
		t.Fatalf("desktop Dual-Kawase shader should rewrite to #version 330 core")
	}

	interiorDesk := adaptGLES300Shader(liquidglass.ShaderInteriorOpenGLESGLSL, false)
	if !strings.HasPrefix(interiorDesk, "#version 330 core") {
		t.Fatalf("desktop interior shader should rewrite to #version 330 core")
	}
}

func TestSupportsGLES300Shaders(t *testing.T) {
	t.Parallel()

	cases := []struct {
		ver  [2]int
		gles bool
		want bool
	}{
		{[2]int{2, 0}, true, false},
		{[2]int{3, 0}, true, true},
		{[2]int{3, 2}, true, true},
		{[2]int{2, 1}, false, false},
		{[2]int{3, 2}, false, false},
		{[2]int{3, 3}, false, true},
		{[2]int{4, 6}, false, true},
	}
	for _, tc := range cases {
		if got := supportsGLES300Shaders(tc.ver, tc.gles); got != tc.want {
			t.Fatalf("supportsGLES300Shaders(%v, gles=%v) = %v, want %v", tc.ver, tc.gles, got, tc.want)
		}
	}
}

func TestBackendLiquidGlassNilSafe(t *testing.T) {
	t.Parallel()

	var nilB *Backend
	if nilB.LiquidGlassSupported() {
		t.Fatal("nil backend must report LiquidGlassSupported() == false")
	}
	if err := nilB.DrawLiquidGlass(driver.LiquidGlassPassDesc{}); !errors.Is(err, driver.ErrLiquidGlassUnsupported) {
		t.Fatalf("expected ErrLiquidGlassUnsupported, got %v", err)
	}

	uninit := &Backend{glver: [2]int{2, 0}, gles: true}
	if uninit.LiquidGlassSupported() {
		t.Fatal("GLES 2.0 backend without funcs must report LiquidGlassSupported() == false")
	}
}
