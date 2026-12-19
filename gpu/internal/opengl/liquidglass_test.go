// SPDX-License-Identifier: Unlicense OR MIT

package opengl

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/NullPunktsystems/santokki/gpu/internal/driver"
	"github.com/NullPunktsystems/santokki/internal/gl"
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

var uniformDeclRE = regexp.MustCompile(`(?m)^\s*uniform\s+\w+\s+(\w+)\s*;`)

func extractUniformNames(srcs ...string) []string {
	seen := make(map[string]struct{})
	var names []string
	for _, src := range srcs {
		for _, m := range uniformDeclRE.FindAllStringSubmatch(src, -1) {
			if _, ok := seen[m[1]]; !ok {
				seen[m[1]] = struct{}{}
				names = append(names, m[1])
			}
		}
	}
	slices.Sort(names)
	return names
}

// TestLiquidGlassCarbonC2ShaderUniformCoverage verifies 1:1 parity between all
// GLSL uniform declarations in the Carbon C2 convex-dome rim, Split-Draw
// interior, and Dual-Kawase blur shaders and the uniform locations bound and
// uploaded by opengl.Backend.
func TestLiquidGlassCarbonC2ShaderUniformCoverage(t *testing.T) {
	t.Parallel()

	programs := []struct {
		name      string
		vert      string
		frag      string
		boundLocs []string
	}{
		{
			name: "CarbonC2Rim",
			vert: liquidGlassVertGLES,
			frag: liquidglass.ShaderOpenGLESGLSL,
			boundLocs: []string{
				"uBackdrop",
				"uBackdropAndShape",
				"uDrawRect",
				"uLighting",
				"uOptics",
				"uOutputLinear",
				"uPanelOrigin",
				"uRectOriginAndSize",
				"uTintRGBA",
				"uViewport",
			},
		},
		{
			name: "SplitDrawInterior",
			vert: liquidGlassInteriorVertGLES,
			frag: liquidglass.ShaderInteriorOpenGLESGLSL,
			boundLocs: []string{
				"uDrawRect",
				"uOutputLinear",
				"uPreTintedBlur",
				"uUVRect",
				"uViewport",
			},
		},
		{
			name: "DualKawaseBlur",
			vert: kawaseVertGLES,
			frag: dualKawaseFragGLES,
			boundLocs: []string{
				"uFlipY",
				"uSrc",
				"uSrcLinear",
				"uSrcUVRect",
				"uTexelAndOffset",
				"uTintRGBA",
				"uVibrancy",
			},
		},
	}

	for _, prog := range programs {
		for _, gles := range []bool{true, false} {
			got := extractUniformNames(
				adaptGLES300Shader(prog.vert, gles),
				adaptGLES300Shader(prog.frag, gles),
			)
			want := slices.Clone(prog.boundLocs)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Fatalf("%s (gles=%v) uniform mismatch:\n shader declares: %v\n backend binds:   %v", prog.name, gles, got, want)
			}
		}
	}

	// Verify Carbon C2 convex-dome shader consumes packed SquircleN, Snell
	// refraction, Schlick Fresnel sheen, and internal caustic/meniscus terms.
	for _, marker := range []string{
		"uBackdropAndShape.w", // SquircleN
		"domeU",               // C2 convex-dome curvature profile
		"evalSnellOffset",     // Snell's law refraction + dispersion
		"grazingFresnel",      // Schlick Fresnel rim sheen
		"causticGlow",         // Internal focused caustic band
		"uTintRGBA",           // Style tint / accent RGBA
	} {
		if !strings.Contains(liquidglass.ShaderOpenGLESGLSL, marker) {
			t.Fatalf("Carbon C2 rim shader missing expected optical marker %q", marker)
		}
	}
}

func TestLiquidGlassAllUniformsValid(t *testing.T) {
	t.Parallel()

	valid := liquidGlassState{}
	loc := func(v int) gl.Uniform { return gl.Uniform{V: v} }
	valid.rimLocs.backdrop = loc(0)
	valid.rimLocs.drawRect = loc(1)
	valid.rimLocs.panelOrigin = loc(2)
	valid.rimLocs.rectOriginAndSize = loc(3)
	valid.rimLocs.backdropAndShape = loc(4)
	valid.rimLocs.optics = loc(5)
	valid.rimLocs.tintRGBA = loc(6)
	valid.rimLocs.lighting = loc(7)
	valid.rimLocs.viewport = loc(8)
	valid.interiorLocs.preTintedBlur = loc(9)
	valid.interiorLocs.drawRect = loc(10)
	valid.interiorLocs.uvRect = loc(11)
	valid.interiorLocs.viewport = loc(12)
	valid.kawaseLocs.src = loc(13)
	valid.kawaseLocs.texelAndOffset = loc(14)
	valid.kawaseLocs.tintRGBA = loc(15)
	valid.kawaseLocs.vibrancy = loc(16)
	valid.kawaseLocs.srcUVRect = loc(17)
	valid.kawaseLocs.flipY = loc(18)
	valid.rimLocs.outputLinear = loc(19)
	valid.interiorLocs.outputLinear = loc(20)
	valid.kawaseLocs.srcLinear = loc(21)

	if !valid.allUniformsValid() {
		t.Fatal("fully populated liquidGlassState must report allUniformsValid() == true")
	}

	// Missing any single uniform (OpenGL returns -1) must be rejected.
	invalid := valid
	invalid.rimLocs.backdropAndShape = gl.Uniform{V: -1}
	if invalid.allUniformsValid() {
		t.Fatal("liquidGlassState with missing uBackdropAndShape (-1) must fail allUniformsValid()")
	}
	invalid = valid
	invalid.kawaseLocs.vibrancy = gl.Uniform{V: -1}
	if invalid.allUniformsValid() {
		t.Fatal("liquidGlassState with missing uVibrancy (-1) must fail allUniformsValid()")
	}
}
