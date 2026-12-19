// SPDX-License-Identifier: Unlicense OR MIT

package gpu

import (
	"math"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/NullPunktsystems/santokki/internal/ops"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/paint"
)

func TestExternalDMABUFValidation(t *testing.T) {
	t.Parallel()

	validBase := ExternalDMABUF{
		FD:       7,
		Width:    1920,
		Height:   1080,
		Stride:   1920 * 4,
		Offset:   0,
		FourCC:   DRMFormatABGR8888,
		Modifier: DRMFormatModLinear,
	}

	cases := []struct {
		name    string
		mutate  func(d *ExternalDMABUF)
		wantErr bool
	}{
		{name: "valid_abgr8888_linear", mutate: func(d *ExternalDMABUF) {}},
		{name: "valid_argb8888_offset_mod", mutate: func(d *ExternalDMABUF) {
			d.FD = 0
			d.FourCC = DRMFormatARGB8888
			d.Offset = 4096
			d.Stride = 1920*4 + 256
			d.Modifier = 0x0100000000000001
		}},
		{name: "valid_xbgr8888_invalid_mod", mutate: func(d *ExternalDMABUF) {
			d.FourCC = DRMFormatXBGR8888
			d.Modifier = DRMFormatModInvalid
		}},
		{name: "valid_xrgb8888", mutate: func(d *ExternalDMABUF) {
			d.FourCC = DRMFormatXRGB8888
		}},
		{name: "neg_fd", mutate: func(d *ExternalDMABUF) { d.FD = -1 }, wantErr: true},
		{name: "huge_fd", mutate: func(d *ExternalDMABUF) { d.FD = math.MaxInt32 + 1 }, wantErr: true},
		{name: "zero_width", mutate: func(d *ExternalDMABUF) { d.Width = 0 }, wantErr: true},
		{name: "neg_height", mutate: func(d *ExternalDMABUF) { d.Height = -10 }, wantErr: true},
		{name: "oversize_dim", mutate: func(d *ExternalDMABUF) { d.Width = maxExternalDMABUFDim + 1; d.Stride = d.Width * 4 }, wantErr: true},
		{name: "stride_too_small", mutate: func(d *ExternalDMABUF) { d.Stride = d.Width*4 - 1 }, wantErr: true},
		{name: "stride_zero", mutate: func(d *ExternalDMABUF) { d.Stride = 0 }, wantErr: true},
		{name: "stride_overflow_int32", mutate: func(d *ExternalDMABUF) { d.Stride = math.MaxInt32 + 1 }, wantErr: true},
		{name: "neg_offset", mutate: func(d *ExternalDMABUF) { d.Offset = -4 }, wantErr: true},
		{name: "offset_overflow_int32", mutate: func(d *ExternalDMABUF) { d.Offset = math.MaxInt32 + 1 }, wantErr: true},
		{name: "zero_fourcc", mutate: func(d *ExternalDMABUF) { d.FourCC = 0 }, wantErr: true},
		{name: "unknown_fourcc", mutate: func(d *ExternalDMABUF) { d.FourCC = 0xdeadbeef }, wantErr: true},
	}

	reg := NewExternalTextureRegistry(nil)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := validBase
			tc.mutate(&d)
			err := d.Validate()
			if (err != nil) != tc.wantErr {
				t.Fatalf("Validate() err = %v, wantErr = %v", err, tc.wantErr)
			}
			id, regErr := reg.RegisterDMABUF(d, nil)
			if (regErr != nil) != tc.wantErr {
				t.Fatalf("RegisterDMABUF() err = %v, wantErr = %v", regErr, tc.wantErr)
			}
			if !tc.wantErr && id == 0 {
				t.Fatalf("RegisterDMABUF() returned id=0")
			}
		})
	}
	reg.ReleaseAll()
}

func TestExternalTextureRegistryRegisterDMABUFLifecycleAndDecode(t *testing.T) {
	t.Parallel()

	var regReleased atomic.Int32
	reg := NewExternalTextureRegistry(func(id ExternalTextureID, h paint.ExternalImageHandle) {
		regReleased.Add(1)
	})

	var slotReleased atomic.Int32
	desc := ExternalDMABUF{
		FD:       11,
		Width:    1280,
		Height:   720,
		Stride:   5120 + 64,
		Offset:   256,
		FourCC:   DRMFormatARGB8888,
		Modifier: 0x0200000000000005,
	}
	id, err := reg.RegisterDMABUF(desc, func() {
		slotReleased.Add(1)
	})
	if err != nil || id == 0 {
		t.Fatalf("RegisterDMABUF = (%d, %v), want non-zero id and nil err", id, err)
	}

	entry, ok := reg.Lookup(id)
	if !ok {
		t.Fatalf("Lookup(%d) = false", id)
	}
	if entry.Handle.Backend != paint.ExternalBackendDMABUF || entry.Handle.DMABUFFD != 11 ||
		entry.Handle.DMABUFOffset != 256 || entry.Handle.DMABUFFourCC != DRMFormatARGB8888 ||
		entry.Handle.DMABUFModifier != 0x0200000000000005 || entry.Handle.Format != paint.ExternalFormatBGRA8 {
		t.Fatalf("Lookup handle mismatch: %+v", entry.Handle)
	}

	reg.BeginFrame(5)
	var o op.Ops
	if !reg.Record(id, &o) {
		t.Fatalf("Record(%d) = false", id)
	}
	var reader ops.Reader
	reader.Reset(&o.Internal)
	enc, ok := reader.Decode()
	if !ok {
		t.Fatal("failed to decode DMABUF ExternalImageOp")
	}
	decoded := decodeExternalImageOp(enc.Data, enc.Refs)
	if decoded.extDesc.DMABUFFD != 11 ||
		decoded.extDesc.Width != 1280 ||
		decoded.extDesc.Height != 720 ||
		decoded.extDesc.Stride != 5184 ||
		decoded.extDesc.DMABUFOffset != 256 ||
		decoded.extDesc.DMABUFFourCC != DRMFormatARGB8888 ||
		decoded.extDesc.DMABUFModifier != 0x0200000000000005 {
		t.Fatalf("decoded DMABUF desc mismatch: %+v", decoded.extDesc)
	}

	// Retire while fence 5 is still in flight: neither callback may fire yet.
	if !reg.Retire(id) {
		t.Fatalf("Retire(%d) = false", id)
	}
	if n := reg.SignalFence(4); n != 0 {
		t.Fatalf("SignalFence(4) = %d, want 0", n)
	}
	if slotReleased.Load() != 0 || regReleased.Load() != 0 {
		t.Fatalf("early release before fence 5 completed: slot=%d reg=%d", slotReleased.Load(), regReleased.Load())
	}

	// GPU completes fence 5 -> both callbacks fire exactly once.
	if n := reg.SignalFence(5); n != 1 {
		t.Fatalf("SignalFence(5) = %d, want 1", n)
	}
	if slotReleased.Load() != 1 || regReleased.Load() != 1 {
		t.Fatalf("expected 1 release each, got slot=%d reg=%d", slotReleased.Load(), regReleased.Load())
	}
	// Idempotent on subsequent fences / ReleaseAll.
	reg.SignalFence(6)
	reg.ReleaseAll()
	if slotReleased.Load() != 1 || regReleased.Load() != 1 {
		t.Fatalf("double release detected: slot=%d reg=%d", slotReleased.Load(), regReleased.Load())
	}

	// Verify SRGB opt-in maps DMABUF handle format to ExternalFormatSRGBA.
	srgbDesc := desc
	srgbDesc.SRGB = true
	srgbHandle, err := srgbDesc.Handle()
	if err != nil {
		t.Fatalf("SRGB DMABUF Handle() error: %v", err)
	}
	if srgbHandle.Format != paint.ExternalFormatSRGBA {
		t.Fatalf("SRGB DMABUF Format = %v, want ExternalFormatSRGBA", srgbHandle.Format)
	}
}

func TestExternalTextureRegistryDMABUFConcurrentAndZeroAllocs(t *testing.T) {
	reg := NewExternalTextureRegistry(nil)
	desc := ExternalDMABUF{
		FD:       9,
		Width:    1920,
		Height:   1080,
		Stride:   1920 * 4,
		Offset:   0,
		FourCC:   DRMFormatABGR8888,
		Modifier: DRMFormatModLinear,
	}
	id, err := reg.RegisterDMABUF(desc, nil)
	if err != nil {
		t.Fatalf("RegisterDMABUF: %v", err)
	}

	// Steady-state Record must perform 0 heap allocations.
	var o op.Ops
	reg.BeginFrame(1)
	reg.Record(id, &o)
	if allocs := testing.AllocsPerRun(100, func() {
		o.Reset()
		reg.Record(id, &o)
	}); allocs != 0 {
		t.Fatalf("RegisterDMABUF steady-state Record allocs = %.1f, want 0", allocs)
	}

	// Concurrent RegisterDMABUF / BeginFrame / Record / Retire / SignalFence under -race.
	const workers = 4
	const perWorker = 40
	var released atomic.Int64
	var wg sync.WaitGroup
	for g := range workers {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			var localOps op.Ops
			for i := range perWorker {
				d := ExternalDMABUF{
					FD:       100 + worker*perWorker + i,
					Width:    640,
					Height:   480,
					Stride:   640 * 4,
					FourCC:   DRMFormatABGR8888,
					Modifier: DRMFormatModLinear,
				}
				tid, err := reg.RegisterDMABUF(d, func() {
					released.Add(1)
				})
				if err != nil {
					t.Errorf("RegisterDMABUF failed: %v", err)
					return
				}
				fence := uint64(i + 2)
				reg.BeginFrame(fence)
				localOps.Reset()
				reg.Record(tid, &localOps)
				reg.Retire(tid)
				if i%3 == 0 {
					reg.SignalFence(fence)
				}
			}
		}(g)
	}
	wg.Wait()
	reg.ReleaseAll()

	want := int64(workers * perWorker)
	if got := released.Load(); got != want {
		t.Fatalf("released DMABUF callbacks = %d, want %d", got, want)
	}
}

func TestExternalDMABUFGracefulFallbackWithoutDriverSupport(t *testing.T) {
	t.Parallel()

	reg := NewExternalTextureRegistry(nil)
	id, err := reg.RegisterDMABUF(ExternalDMABUF{
		FD:       5,
		Width:    256,
		Height:   128,
		Stride:   256 * 4,
		FourCC:   DRMFormatABGR8888,
		Modifier: DRMFormatModLinear,
	}, nil)
	if err != nil {
		t.Fatalf("RegisterDMABUF: %v", err)
	}
	reg.BeginFrame(1)
	var o op.Ops
	if !reg.Record(id, &o) {
		t.Fatal("Record returned false")
	}
	var reader ops.Reader
	reader.Reset(&o.Internal)
	enc, ok := reader.Decode()
	if !ok {
		t.Fatal("failed to decode op")
	}
	data := decodeExternalImageOp(enc.Data, enc.Refs)

	// Driver returns ErrExternalTextureUnsupported -> renderer falls back cleanly
	// to a 1x1 transparent placeholder (no software fallback attached) without panic.
	dev := &mockDevice{allowExternal: false}
	r := &renderer{ctx: dev}
	cache := newTextureCache()
	tex := r.texHandle(cache, data).(*mockTex)
	if dev.importCalls != 1 {
		t.Fatalf("expected 1 ImportExternalTexture call, got %d", dev.importCalls)
	}
	if tex.external || dev.newTexCalls != 1 || tex.width != 1 || tex.height != 1 {
		t.Fatalf("expected 1x1 fallback placeholder, got tex=%+v newTexCalls=%d", tex, dev.newTexCalls)
	}
	cache.release()
	reg.ReleaseAll()
}

func BenchmarkExternalDMABUFRecord1080p(b *testing.B) {
	reg := NewExternalTextureRegistry(nil)
	id, err := reg.RegisterDMABUF(ExternalDMABUF{
		FD:       12,
		Width:    1920,
		Height:   1080,
		Stride:   1920 * 4,
		FourCC:   DRMFormatABGR8888,
		Modifier: DRMFormatModLinear,
	}, nil)
	if err != nil {
		b.Fatal(err)
	}
	reg.BeginFrame(1)
	var o op.Ops
	reg.Record(id, &o)

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		o.Reset()
		reg.Record(id, &o)
	}
}
