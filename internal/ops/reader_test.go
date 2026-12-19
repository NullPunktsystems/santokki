// SPDX-License-Identifier: Unlicense OR MIT

package ops

import (
	"testing"
)

func TestReaderInlineStackAndZeroAllocDecode(t *testing.T) {
	var o Ops
	Reserve(&o, 4096, 64)

	// Build 20 nested macros (exceeds inline stackBuf[16] to verify seamless spill).
	var emitNested func(depth int)
	emitNested = func(depth int) {
		id := PushMacro(&o)
		startPC := PCFor(&o)
		mData := WriteRaw(&o, TypeMacroLen)
		mData[0] = byte(TypeMacro)
		if depth == 0 {
			p := WriteRaw(&o, TypePaintLen)
			p[0] = byte(TypePaint)
		} else {
			emitNested(depth - 1)
		}
		PopMacro(&o, id)
		FillMacro(&o, startPC)
		endPC := PCFor(&o)
		AddCall(&o, &o, startPC.Add(TypeMacro), endPC)
	}
	emitNested(20)

	var r Reader
	r.Reset(&o)
	paintCount := 0
	for {
		enc, ok := r.Decode()
		if !ok {
			break
		}
		if OpType(enc.Data[0]) == TypePaint {
			paintCount++
		}
	}
	if paintCount != 1 {
		t.Fatalf("nested macro decode: got %d Paint ops, want 1", paintCount)
	}

	// Verify 0 allocs/op decoding a 12-deep nested macro with a fresh Reader (inline stackBuf).
	var oSmall Ops
	Reserve(&oSmall, 1024, 32)
	var emitSmall func(depth int)
	emitSmall = func(depth int) {
		id := PushMacro(&oSmall)
		startPC := PCFor(&oSmall)
		mData := WriteRaw(&oSmall, TypeMacroLen)
		mData[0] = byte(TypeMacro)
		if depth == 0 {
			p := WriteRaw(&oSmall, TypePaintLen)
			p[0] = byte(TypePaint)
		} else {
			emitSmall(depth - 1)
		}
		PopMacro(&oSmall, id)
		FillMacro(&oSmall, startPC)
		endPC := PCFor(&oSmall)
		AddCall(&oSmall, &oSmall, startPC.Add(TypeMacro), endPC)
	}
	emitSmall(12)

	var rFast Reader
	allocs := testing.AllocsPerRun(100, func() {
		rFast.Reset(&oSmall)
		for {
			if _, ok := rFast.Decode(); !ok {
				break
			}
		}
	})
	if allocs != 0 {
		t.Fatalf("Reader.Decode 12-deep macro allocs/op = %.1f, want 0", allocs)
	}
}
