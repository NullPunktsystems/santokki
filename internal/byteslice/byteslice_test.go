// SPDX-License-Identifier: Unlicense OR MIT

package byteslice

import (
	"testing"
	"unsafe"
)

func TestView(t *testing.T) {
	if got := View[uint32](nil); got != nil {
		t.Fatalf("View(nil) = %v, want nil", got)
	}

	var empty struct{}
	if got := View(&empty); got != nil {
		t.Fatalf("View(&struct{}{}) = %v, want nil", got)
	}

	v := uint32(0x11223344)
	b := View(&v)
	if uintptr(len(b)) != unsafe.Sizeof(v) {
		t.Fatalf("len(View(&v)) = %d, want %d", len(b), unsafe.Sizeof(v))
	}
	b[0] = 0xAA
	if v == 0x11223344 {
		t.Fatalf("mutating View did not alias original value")
	}
}

func TestSlice(t *testing.T) {
	if got := Slice[uint32](nil); got != nil {
		t.Fatalf("Slice(nil) = %v, want nil", got)
	}

	if got := Slice([]uint32{}); got != nil {
		t.Fatalf("Slice([]uint32{}) = %v, want nil", got)
	}

	z := make([]struct{}, 4)
	if got := Slice(z); got != nil {
		t.Fatalf("Slice([]struct{}) = %v, want nil", got)
	}

	s := make([]uint32, 2, 5)
	s[0] = 1
	s[1] = 2
	b := Slice(s)
	elemSize := int(unsafe.Sizeof(uint32(0)))
	if len(b) != 2*elemSize || cap(b) != 5*elemSize {
		t.Fatalf("Slice len/cap = %d/%d, want %d/%d", len(b), cap(b), 2*elemSize, 5*elemSize)
	}
	b[0] = 0xFF
	if s[0] == 1 {
		t.Fatalf("mutating Slice did not alias original slice")
	}
}
