// SPDX-License-Identifier: Unlicense OR MIT

package paint_test

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/internal/ops"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/paint"
)

func TestExternalImageHandleValid(t *testing.T) {
	sz := image.Pt(1920, 1080)
	cases := []struct {
		name  string
		h     paint.ExternalImageHandle
		valid bool
	}{
		{
			name:  "empty",
			h:     paint.ExternalImageHandle{},
			valid: false,
		},
		{
			name:  "vulkan_valid",
			h:     paint.ExternalImageHandle{Backend: paint.ExternalBackendVulkan, VkImage: 0xdeadbeef, Size: sz},
			valid: true,
		},
		{
			name:  "vulkan_zero_size",
			h:     paint.ExternalImageHandle{Backend: paint.ExternalBackendVulkan, VkImage: 0xdeadbeef},
			valid: false,
		},
		{
			name:  "dmabuf_valid",
			h:     paint.ExternalImageHandle{Backend: paint.ExternalBackendDMABUF, DMABUFFD: 7, Size: sz},
			valid: true,
		},
		{
			name:  "dmabuf_neg_fd",
			h:     paint.ExternalImageHandle{Backend: paint.ExternalBackendDMABUF, DMABUFFD: -1, Size: sz},
			valid: false,
		},
		{
			name:  "metal_valid",
			h:     paint.ExternalImageHandle{Backend: paint.ExternalBackendMetal, MTLTexture: 0x1234, Size: sz},
			valid: true,
		},
		{
			name:  "iosurface_valid",
			h:     paint.ExternalImageHandle{Backend: paint.ExternalBackendIOSurface, IOSurface: 0x5678, Size: sz},
			valid: true,
		},
		{
			name:  "d3d11_valid",
			h:     paint.ExternalImageHandle{Backend: paint.ExternalBackendD3D11, D3D11Texture: 0x9abc, Size: sz},
			valid: true,
		},
		{
			name:  "dxgi_valid",
			h:     paint.ExternalImageHandle{Backend: paint.ExternalBackendDXGI, DXGIHandle: 0xdef0, Size: sz},
			valid: true,
		},
	}
	for _, tc := range cases {
		if got := tc.h.Valid(); got != tc.valid {
			t.Errorf("%s: Valid() = %v, want %v", tc.name, got, tc.valid)
		}
	}
}

func TestExternalImageOpRecord(t *testing.T) {
	var o op.Ops
	fb := image.NewRGBA(image.Rect(0, 0, 64, 32))
	h := paint.ExternalImageHandle{
		Backend:    paint.ExternalBackendVulkan,
		VkImage:    0x1122334455667788,
		VkView:     0x8877665544332211,
		Size:       image.Pt(1920, 1080),
		Format:     paint.ExternalFormatBGRA8,
		Generation: 42,
	}
	ext := paint.NewExternalImageOp(h, fb)
	ext.Filter = paint.FilterNearest
	if got := ext.Size(); got != image.Pt(1920, 1080) {
		t.Fatalf("Size() = %v, want (1920,1080)", got)
	}
	ext.Add(&o)

	var r ops.Reader
	r.Reset(&o.Internal)
	enc, ok := r.Decode()
	if !ok {
		t.Fatal("expected encoded TypeExternalImage op")
	}
	if ops.OpType(enc.Data[0]) != ops.TypeExternalImage {
		t.Fatalf("got op type %v, want TypeExternalImage", ops.OpType(enc.Data[0]))
	}
	if len(enc.Data) != ops.TypeExternalImageLen {
		t.Fatalf("len(Data) = %d, want %d", len(enc.Data), ops.TypeExternalImageLen)
	}
	if len(enc.Refs) != 1 || enc.Refs[0] != fb {
		t.Fatalf("unexpected refs: %#v", enc.Refs)
	}
}

func TestExternalImageOpRecordDMABUFZeroAllocs(t *testing.T) {
	ext := paint.NewExternalImageOp(paint.ExternalImageHandle{
		Backend:        paint.ExternalBackendDMABUF,
		DMABUFFD:       7,
		DMABUFOffset:   512,
		DMABUFFourCC:   0x34324241,
		DMABUFModifier: 0x0100000000000002,
		Size:           image.Pt(1920, 1080),
		Stride:         1920 * 4,
		Format:         paint.ExternalFormatRGBA8,
		Generation:     1,
	}, nil)
	var o op.Ops
	ext.Add(&o)
	if allocs := testing.AllocsPerRun(100, func() {
		o.Reset()
		ext.Add(&o)
	}); allocs != 0 {
		t.Fatalf("DMABUF ExternalImageOp.Add allocs = %.1f, want 0", allocs)
	}
}

func BenchmarkNewImageOpRGBA(b *testing.B) {
	img := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	var o op.Ops
	o.Reserve(4096, 64)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		o.Reset()
		opImg := paint.NewImageOp(img)
		opImg.Add(&o)
	}
}

func BenchmarkExternalImageOpAdd(b *testing.B) {
	fb := image.NewRGBA(image.Rect(0, 0, 16, 16))
	ext := paint.NewExternalImageOp(paint.ExternalImageHandle{
		Backend:    paint.ExternalBackendVulkan,
		VkImage:    0xabcdef01,
		Size:       image.Pt(3840, 2160),
		Format:     paint.ExternalFormatSRGBA,
		Generation: 1,
	}, fb)
	var o op.Ops
	o.Reserve(4096, 64)
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		o.Reset()
		ext.Handle.Generation = uint64(i + 1)
		ext.Add(&o)
	}
}
