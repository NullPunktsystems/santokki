// SPDX-License-Identifier: Unlicense OR MIT

package gpu

import (
	"image"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/NullPunktsystems/santokki/internal/ops"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/paint"
)

func TestExternalTextureRegistryLifecycleFenceAndOpenGL(t *testing.T) {
	t.Parallel()

	var released []uint64
	var relMu sync.Mutex
	reg := NewExternalTextureRegistry(func(id ExternalTextureID, h paint.ExternalImageHandle) {
		relMu.Lock()
		released = append(released, h.VkImage+uint64(h.GLTexture))
		relMu.Unlock()
	})

	// 1. Register OpenGL GLuint external texture and verify decode roundtrip.
	glHandle := paint.ExternalImageHandle{
		Backend:   paint.ExternalBackendOpenGL,
		GLTexture: 42,
		Size:      image.Pt(1920, 1080),
		Format:    paint.ExternalFormatSRGBA,
	}
	if !glHandle.Valid() {
		t.Fatal("expected valid OpenGL ExternalImageHandle")
	}
	gen, err := reg.Register(1, glHandle, nil)
	if err != nil || gen != 1 {
		t.Fatalf("Register GL = (%d, %v), want (1, nil)", gen, err)
	}

	reg.BeginFrame(10)
	var o op.Ops
	if !reg.Record(1, &o) {
		t.Fatal("Record(1) returned false")
	}
	var reader ops.Reader
	reader.Reset(&o.Internal)
	enc, ok := reader.Decode()
	if !ok {
		t.Fatal("failed to decode recorded OpenGL external op")
	}
	decoded := decodeExternalImageOp(enc.Data, enc.Refs)
	if decoded.extDesc.GLTexture != 42 || decoded.extDesc.Width != 1920 || decoded.extDesc.Height != 1080 {
		t.Fatalf("decoded OpenGL desc mismatch: %+v", decoded.extDesc)
	}

	// 2. Retire while frame fence 10 is still in flight: MUST NOT release yet!
	if !reg.Retire(1) {
		t.Fatal("Retire(1) returned false")
	}
	if n := reg.SignalFence(9); n != 0 {
		t.Fatalf("SignalFence(9) reclaimed %d, want 0 (fence 10 still in flight)", n)
	}
	if reg.Record(1, &o) {
		t.Fatal("Record(1) succeeded after Retire")
	}

	// 3. GPU signals fence 10 -> retired handle is reclaimed exactly once.
	if n := reg.SignalFence(10); n != 1 {
		t.Fatalf("SignalFence(10) reclaimed %d, want 1", n)
	}
	relMu.Lock()
	if len(released) != 1 || released[0] != 42 {
		t.Fatalf("released = %v, want [42]", released)
	}
	relMu.Unlock()
}

func TestExternalTextureRegistryConcurrentRaceAndZeroAllocs(t *testing.T) {
	var releaseCount atomic.Int64
	reg := NewExternalTextureRegistry(func(id ExternalTextureID, h paint.ExternalImageHandle) {
		releaseCount.Add(1)
	})
	vkHandle := paint.ExternalImageHandle{
		Backend: paint.ExternalBackendVulkan,
		VkImage: 0xdeadbeef,
		Size:    image.Pt(1920, 1080),
	}
	if _, err := reg.Register(1, vkHandle, nil); err != nil {
		t.Fatalf("Register: %v", err)
	}

	// Steady-state Record must perform 0 heap allocations.
	var o op.Ops
	reg.BeginFrame(1)
	reg.Record(1, &o) // warm ops buffer
	if allocs := testing.AllocsPerRun(100, func() {
		o.Reset()
		reg.Record(1, &o)
	}); allocs != 0 {
		t.Fatalf("ExternalTextureRegistry.Record steady-state allocs = %.1f, want 0", allocs)
	}

	// Concurrent Register/Update/Record/Retire/SignalFence under -race.
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			var localOps op.Ops
			texID := ExternalTextureID(10 + id)
			for i := range 50 {
				h := paint.ExternalImageHandle{
					Backend: paint.ExternalBackendVulkan,
					VkImage: uint64(0x1000 + id*100 + i),
					Size:    image.Pt(1920, 1080),
				}
				_, _ = reg.Register(texID, h, nil)
				reg.BeginFrame(uint64(i + 1))
				localOps.Reset()
				reg.Record(texID, &localOps)
				if i%5 == 0 {
					reg.Retire(texID)
					reg.SignalFence(uint64(i + 1))
				}
			}
		}(g)
	}
	wg.Wait()
	reg.ReleaseAll()
}

func TestExternalTextureRegistryNoEarlyReleaseOnConcurrentRecordRetire(t *testing.T) {
	t.Parallel()

	// Regression test for TOCTOU between Record() and Retire()/SignalFence():
	// if Record() observes frameFence F and returns true, onRelease MUST NOT
	// fire while completedFence < F.
	for iter := range 200 {
		fence := uint64(iter + 2)
		var releasedEarly atomic.Bool
		var completedFence atomic.Uint64
		completedFence.Store(fence - 1)

		reg := NewExternalTextureRegistry(func(id ExternalTextureID, h paint.ExternalImageHandle) {
			if completedFence.Load() < fence {
				releasedEarly.Store(true)
			}
		})
		h := paint.ExternalImageHandle{
			Backend: paint.ExternalBackendVulkan,
			VkImage: uint64(0x5000 + iter),
			Size:    image.Pt(1920, 1080),
		}
		if _, err := reg.Register(1, h, nil); err != nil {
			t.Fatalf("Register: %v", err)
		}
		reg.SignalFence(fence - 1)
		reg.BeginFrame(fence)

		var recorded atomic.Bool
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			var o op.Ops
			if reg.Record(1, &o) {
				recorded.Store(true)
			}
		}()
		go func() {
			defer wg.Done()
			reg.Retire(1)
			reg.SignalFence(fence - 1)
		}()
		wg.Wait()

		if recorded.Load() && releasedEarly.Load() {
			t.Fatalf("iter %d: TOCTOU early release while fence %d was in flight", iter, fence)
		}
		completedFence.Store(fence)
		reg.SignalFence(fence)
	}
}

func BenchmarkExternalImageOpRecord1080p(b *testing.B) {
	reg := NewExternalTextureRegistry(nil)
	h := paint.ExternalImageHandle{
		Backend: paint.ExternalBackendVulkan,
		VkImage: 0xfeedface,
		VkView:  0xcafebabe,
		Size:    image.Pt(1920, 1080),
		Format:  paint.ExternalFormatSRGBA,
	}
	_, _ = reg.Register(1, h, nil)
	reg.BeginFrame(1)
	var o op.Ops
	reg.Record(1, &o)

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		o.Reset()
		reg.Record(1, &o)
	}
}

func BenchmarkImageOpCPUCopy1080p(b *testing.B) {
	// Baseline: CPU-side 1080p RGBA frame copy (8.29 MB/frame) required by traditional ImageOp.
	src := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	dst := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	var o op.Ops
	opImg := paint.NewImageOp(dst)
	opImg.Add(&o)

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		o.Reset()
		copy(dst.Pix, src.Pix)
		opImg.Add(&o)
	}
}

func BenchmarkImageOpCPUCopy4K(b *testing.B) {
	// Baseline: CPU-side 4K RGBA frame copy (33.18 MB/frame) required by traditional ImageOp.
	src := image.NewRGBA(image.Rect(0, 0, 3840, 2160))
	dst := image.NewRGBA(image.Rect(0, 0, 3840, 2160))
	var o op.Ops
	opImg := paint.NewImageOp(dst)
	opImg.Add(&o)

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		o.Reset()
		copy(dst.Pix, src.Pix)
		opImg.Add(&o)
	}
}
