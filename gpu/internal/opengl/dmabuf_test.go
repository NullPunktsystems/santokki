// SPDX-License-Identifier: Unlicense OR MIT

package opengl

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/santokki/gpu/internal/driver"
)

func TestDMABUFExtensionTokenMatching(t *testing.T) {
	t.Parallel()

	if hasExtToken("EGL_EXT_image_dma_buf_import_modifiers", "EGL_EXT_image_dma_buf_import") {
		t.Fatal("prefix extension must not match base extension token")
	}
	if !hasExtToken("EGL_KHR_image_base EGL_EXT_image_dma_buf_import EGL_EXT_image_dma_buf_import_modifiers", "EGL_EXT_image_dma_buf_import") {
		t.Fatal("expected exact token match for EGL_EXT_image_dma_buf_import")
	}
	if !hasExtToken("EGL_KHR_image_base\tEGL_EXT_image_dma_buf_import_modifiers\n", "EGL_EXT_image_dma_buf_import_modifiers") {
		t.Fatal("expected exact token match with whitespace delimiters")
	}
	if hasExtToken("", "EGL_EXT_image_dma_buf_import") {
		t.Fatal("empty extension string must not match")
	}
}

func TestDMABUFGracefulFallbackWhenExtensionAbsent(t *testing.T) {
	t.Parallel()

	// Without GL_OES_EGL_image, initDMABUFLoader must cleanly report unsupported.
	loader := initDMABUFLoader([]string{"GL_EXT_texture_sRGB", "GL_OES_standard_derivatives"})
	if loader.supported || loader.hasModifiers {
		t.Fatalf("expected unsupported loader without GL_OES_EGL_image, got %+v", loader)
	}

	b := &Backend{dmabuf: loader}
	if b.DMABUFSupported() {
		t.Fatal("DMABUFSupported() = true, want false")
	}
	if b.DMABUFModifiersSupported() {
		t.Fatal("DMABUFModifiersSupported() = true, want false")
	}

	validDesc := driver.ExternalTextureDesc{
		Backend:        driver.ExternalBackendDMABUF,
		DMABUFFD:       4,
		DMABUFOffset:   0,
		DMABUFFourCC:   0x34324241, // DRM_FORMAT_ABGR8888
		DMABUFModifier: 0,
		Width:          1920,
		Height:         1080,
		Stride:         1920 * 4,
	}

	tex, err := b.ImportExternalTexture(validDesc)
	if tex != nil {
		t.Fatalf("expected nil texture when unsupported, got %v", tex)
	}
	if !errors.Is(err, ErrUnsupported) {
		t.Fatalf("err = %v, want errors.Is(ErrUnsupported)", err)
	}
	if !errors.Is(err, driver.ErrExternalTextureUnsupported) {
		t.Fatalf("err = %v, want errors.Is(driver.ErrExternalTextureUnsupported)", err)
	}
	if !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("err = %v, want errors.Is(errors.ErrUnsupported)", err)
	}

	// Explicit modifier requested when EGL_EXT_image_dma_buf_import_modifiers is absent -> ErrUnsupported.
	bNoMod := &Backend{dmabuf: dmabufLoader{supported: true, hasModifiers: false}}
	modDesc := validDesc
	modDesc.DMABUFModifier = 0x0100000000000001
	if _, err := bNoMod.ImportExternalTexture(modDesc); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("modifier without modifier ext: err = %v, want ErrUnsupported", err)
	}

	// Non-DMABUF backend -> ErrUnsupported.
	vkDesc := validDesc
	vkDesc.Backend = driver.ExternalBackendVulkan
	if _, err := b.ImportExternalTexture(vkDesc); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("non-dmabuf backend: err = %v, want ErrUnsupported", err)
	}

	// Nil receiver -> ErrUnsupported (never panics).
	var nilBackend *Backend
	if _, err := nilBackend.ImportExternalTexture(validDesc); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("nil backend: err = %v, want ErrUnsupported", err)
	}
}

func TestDMABUFDescValidation(t *testing.T) {
	t.Parallel()

	base := driver.ExternalTextureDesc{
		Backend:      driver.ExternalBackendDMABUF,
		DMABUFFD:     3,
		DMABUFFourCC: 0x34324241,
		Width:        640,
		Height:       480,
		Stride:       640 * 4,
	}
	badCases := []struct {
		name   string
		mutate func(*driver.ExternalTextureDesc)
	}{
		{name: "neg_fd", mutate: func(d *driver.ExternalTextureDesc) { d.DMABUFFD = -1 }},
		{name: "zero_width", mutate: func(d *driver.ExternalTextureDesc) { d.Width = 0 }},
		{name: "zero_height", mutate: func(d *driver.ExternalTextureDesc) { d.Height = 0 }},
		{name: "short_stride", mutate: func(d *driver.ExternalTextureDesc) { d.Stride = d.Width*4 - 4 }},
		{name: "overflow_offset", mutate: func(d *driver.ExternalTextureDesc) { d.DMABUFOffset = math.MaxInt32 + 1 }},
		{name: "zero_fourcc", mutate: func(d *driver.ExternalTextureDesc) { d.DMABUFFourCC = 0 }},
	}

	b := &Backend{}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			d := base
			tc.mutate(&d)
			_, err := b.ImportExternalTexture(d)
			if err == nil {
				t.Fatalf("expected validation error for %s, got nil", tc.name)
			}
			if errors.Is(err, ErrUnsupported) {
				t.Fatalf("expected validation error before ErrUnsupported for %s, got %v", tc.name, err)
			}
		})
	}
}

func TestSoftwareSRGBDecodeShaderInjection(t *testing.T) {
	t.Parallel()

	blit150 := `#version 150

uniform sampler2D tex;

out vec4 fragColor;
in float opacity;
in vec2 vUV;

void main()
{
    fragColor = texture(tex, vUV) * opacity;
}
`
	got150 := injectSoftwareSRGBDecode(blit150, false)
	for _, want := range []string{"uniform float sk_decodeSRGB;", "sk_srgbToLinear3", "sk_sampleTex(vUV)"} {
		if !strings.Contains(got150, want) {
			t.Fatalf("GLSL 150 injected shader missing %q:\n%s", want, got150)
		}
	}

	blit100es := `#version 100
precision highp float;
precision highp int;

uniform mediump sampler2D tex;

varying highp float opacity;
varying highp vec2 vUV;

void main()
{
    gl_FragData[0] = texture2D(tex, vUV) * opacity;
}
`
	got100es := injectSoftwareSRGBDecode(blit100es, true)
	for _, want := range []string{"uniform highp float sk_decodeSRGB;", "sk_srgbToLinear3", "sk_sampleTex(vUV)"} {
		if !strings.Contains(got100es, want) {
			t.Fatalf("GLSL 100 ES injected shader missing %q:\n%s", want, got100es)
		}
	}

	// Non-texture shaders must pass through untouched.
	solid := "#version 150\nout vec4 fragColor;\nvoid main() { fragColor = vec4(1.0); }\n"
	if got := injectSoftwareSRGBDecode(solid, false); got != solid {
		t.Fatalf("non-texture shader was unexpectedly modified:\n%s", got)
	}
}
