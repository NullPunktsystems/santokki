// SPDX-License-Identifier: Unlicense OR MIT

package gpu

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/gpu/internal/driver"
	"github.com/NullPunktsystems/santokki/internal/ops"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/paint"
)

type mockTex struct {
	external bool
	uploaded bool
	released bool
	width    int
	height   int
}

func (m *mockTex) ImplementsRenderTarget() {}

func (m *mockTex) Upload(offset, size image.Point, pixels []byte, stride int) {
	m.uploaded = true
}

func (m *mockTex) ReadPixels(src image.Rectangle, pixels []byte, stride int) error {
	return nil
}

func (m *mockTex) Release() {
	m.released = true
}

type mockDevice struct {
	driver.Device
	allowExternal bool
	importCalls   int
	newTexCalls   int
	lastDesc      driver.ExternalTextureDesc
}

func (d *mockDevice) NewTexture(format driver.TextureFormat, width, height int, minFilter, magFilter driver.TextureFilter, bindings driver.BufferBinding) (driver.Texture, error) {
	d.newTexCalls++
	return &mockTex{width: width, height: height}, nil
}

func (d *mockDevice) ImportExternalTexture(desc driver.ExternalTextureDesc) (driver.Texture, error) {
	d.importCalls++
	d.lastDesc = desc
	if !d.allowExternal {
		return nil, driver.ErrExternalTextureUnsupported
	}
	return &mockTex{external: true, width: desc.Width, height: desc.Height}, nil
}

func TestExternalImageOpZeroCopyAndFallback(t *testing.T) {
	fb := image.NewRGBA(image.Rect(0, 0, 32, 16))
	h := paint.ExternalImageHandle{
		Backend:    paint.ExternalBackendVulkan,
		VkImage:    0xfeedface,
		VkView:     0xcafebabe,
		Size:       image.Pt(1920, 1080),
		Format:     paint.ExternalFormatSRGBA,
		Generation: 1,
	}
	ext := paint.NewExternalImageOp(h, fb)

	var o op.Ops
	ext.Add(&o)
	var reader ops.Reader
	reader.Reset(&o.Internal)
	enc, ok := reader.Decode()
	if !ok {
		t.Fatal("failed to decode external image op")
	}
	data := decodeExternalImageOp(enc.Data, enc.Refs)
	if !data.external || data.size() != image.Pt(1920, 1080) {
		t.Fatalf("decoded data mismatch: %+v", data)
	}

	// 1. Zero-copy path when driver supports ExternalTextureImporter.
	dev := &mockDevice{allowExternal: true}
	r := &renderer{ctx: dev}
	cache := newTextureCache()
	tex1 := r.texHandle(cache, data).(*mockTex)
	if !tex1.external || tex1.uploaded || dev.importCalls != 1 || dev.newTexCalls != 0 {
		t.Fatalf("expected zero-copy external import without CPU upload: tex=%+v import=%d newTex=%d", tex1, dev.importCalls, dev.newTexCalls)
	}
	if dev.lastDesc.VkImage != 0xfeedface || dev.lastDesc.VkView != 0xcafebabe {
		t.Fatalf("unexpected imported desc: %+v", dev.lastDesc)
	}

	// Same generation hits cache (no re-import).
	tex1Again := r.texHandle(cache, data).(*mockTex)
	if tex1Again != tex1 || dev.importCalls != 1 {
		t.Fatalf("expected cache hit for same generation")
	}

	// Generation bump re-imports and evicts old entry on next cache.frame().
	cache.frame()
	data.generation = 2
	tex2 := r.texHandle(cache, data).(*mockTex)
	if tex2 == tex1 || dev.importCalls != 2 {
		t.Fatalf("expected re-import on generation bump")
	}
	cache.frame()
	if !tex1.released {
		t.Fatalf("expected evicted generation-1 external texture wrapper to be released")
	}
	cache.release()

	// 2. Software fallback path when driver returns ErrExternalTextureUnsupported.
	devFallback := &mockDevice{allowExternal: false}
	rFallback := &renderer{ctx: devFallback}
	cacheFallback := newTextureCache()
	texFB := rFallback.texHandle(cacheFallback, data).(*mockTex)
	if texFB.external || !texFB.uploaded || devFallback.newTexCalls != 1 {
		t.Fatalf("expected software fallback upload: tex=%+v newTex=%d", texFB, devFallback.newTexCalls)
	}
	if texFB.width != 32 || texFB.height != 16 {
		t.Fatalf("unexpected fallback size: %dx%d", texFB.width, texFB.height)
	}
	cacheFallback.release()
}

func TestGPUZeroViewportNoPanic(t *testing.T) {
	var g gpu
	if err := g.Frame(new(op.Ops), nil, image.Point{}); err != nil {
		t.Fatalf("zero viewport returned error: %v", err)
	}
	if err := g.Frame(new(op.Ops), nil, image.Pt(-10, 100)); err != nil {
		t.Fatalf("negative viewport returned error: %v", err)
	}
}
