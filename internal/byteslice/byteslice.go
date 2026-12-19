// SPDX-License-Identifier: Unlicense OR MIT

// Package byteslice provides byte slice views of other Go values such as
// slices and structs.
package byteslice

import (
	"math"
	"unsafe"
)

// View returns a byte slice view of a value.
func View[T any](s *T) []byte {
	if s == nil {
		return nil
	}
	sz := unsafe.Sizeof(*s)
	if sz == 0 {
		return nil
	}
	if sz > uintptr(math.MaxInt) {
		panic("byteslice: value size overflows int")
	}
	return unsafe.Slice((*byte)(unsafe.Pointer(s)), sz)
}

// Slice returns a byte slice view of a slice.
func Slice[T any](s []T) []byte {
	if len(s) == 0 && cap(s) == 0 {
		return nil
	}
	var zero T
	sz := unsafe.Sizeof(zero)
	if sz == 0 {
		return nil
	}
	maxElems := uintptr(math.MaxInt) / sz
	if uintptr(cap(s)) > maxElems {
		panic("byteslice: slice capacity overflows int")
	}
	n := sz * uintptr(cap(s))
	if n > uintptr(math.MaxInt) {
		panic("byteslice: slice byte capacity overflows int")
	}
	res := unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(s))), n)
	return res[:sz*uintptr(len(s))]
}
