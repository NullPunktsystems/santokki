// SPDX-License-Identifier: Unlicense OR MIT

package paint

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/op"
)

func TestNewImageOpNoCopyAndInvalidate(t *testing.T) {
	if z := NewImageOpNoCopy(nil); z.Size() != (image.Point{}) || z.Generation() != 0 {
		t.Fatalf("expected zero ImageOp for nil src, got %+v", z)
	}
	var nilOp *ImageOp
	nilOp.Invalidate() // must not panic

	img := image.NewRGBA(image.Rect(0, 0, 64, 32))
	img.Pix[0] = 42
	opImg := NewImageOpNoCopy(img)
	if opImg.Size() != image.Pt(64, 32) {
		t.Fatalf("unexpected size: %v", opImg.Size())
	}
	if opImg.Generation() != 1 {
		t.Fatalf("initial generation = %d, want 1", opImg.Generation())
	}
	// Mutating img.Pix directly must be visible (zero pixel deep copy).
	img.Pix[0] = 99
	if opImg.src.Pix[0] != 99 {
		t.Fatalf("expected zero-copy backing reference, got %d", opImg.src.Pix[0])
	}

	opImg.Invalidate()
	if opImg.Generation() != 2 {
		t.Fatalf("generation after Invalidate = %d, want 2", opImg.Generation())
	}

	var o op.Ops
	opImg.Add(&o)
	allocs := testing.AllocsPerRun(50, func() {
		o.Reset()
		opImg.Invalidate()
		opImg.Add(&o)
	})
	if allocs > 0 {
		t.Fatalf("NewImageOpNoCopy steady-state Invalidate+Add allocs = %.1f, want 0", allocs)
	}
}

func BenchmarkNewImageOpNoCopyInvalidate(b *testing.B) {
	img := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	opImg := NewImageOpNoCopy(img)
	var o op.Ops
	o.Reserve(1024, 16)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		o.Reset()
		opImg.Invalidate()
		opImg.Add(&o)
	}
}
