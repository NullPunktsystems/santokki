// SPDX-License-Identifier: Unlicense OR MIT

//go:build amd64

#include "textflag.h"

// func cpuHasAVX2() bool
TEXT ·cpuHasAVX2(SB), NOSPLIT, $0-1
	// Check CPUID leaf 1: OSXSAVE (ECX bit 27) and AVX (ECX bit 28).
	MOVL $1, AX
	XORL CX, CX
	CPUID
	ANDL $0x18000000, CX
	CMPL CX, $0x18000000
	JNE no_avx2

	// Check XCR0: XMM (bit 1) and YMM (bit 2) enabled by OS.
	XORL CX, CX
	XGETBV
	ANDL $6, AX
	CMPL AX, $6
	JNE no_avx2

	// Check CPUID leaf 7 subleaf 0: AVX2 (EBX bit 5).
	MOVL $7, AX
	XORL CX, CX
	CPUID
	TESTL $(1<<5), BX
	JZ no_avx2

	MOVB $1, ret+0(FP)
	RET

no_avx2:
	MOVB $0, ret+0(FP)
	RET

// func upsample2xEvenAVX2(dst, r0 *byte, nHalf int)
// Writes nHalf*2 full-res RGBA pixels from r0[0..nHalf] (caller ensures nHalf >= 8 and r0 has nHalf+1 pixels).
TEXT ·upsample2xEvenAVX2(SB), NOSPLIT, $0-24
	MOVQ dst+0(FP), DI
	MOVQ r0+8(FP), SI
	MOVQ nHalf+16(FP), CX

	MOVL $0xFF000000, AX
	VMOVD AX, X7
	VPBROADCASTD X7, Y7

	SHRQ $3, CX
	JZ done_even

loop_even:
	VMOVDQU (SI), Y0
	VMOVDQU 4(SI), Y1
	VPAVGB Y1, Y0, Y2
	VPOR Y7, Y0, Y0
	VPOR Y7, Y2, Y2

	VPUNPCKLDQ Y2, Y0, Y3
	VPUNPCKHDQ Y2, Y0, Y4
	VPERM2I128 $0x20, Y4, Y3, Y5
	VPERM2I128 $0x31, Y4, Y3, Y6

	VMOVDQU Y5, (DI)
	VMOVDQU Y6, 32(DI)

	ADDQ $32, SI
	ADDQ $64, DI
	DECQ CX
	JNZ loop_even

done_even:
	VZEROUPPER
	RET

// func upsample2xOddAVX2(dst, r0, r1 *byte, nHalf int)
// Writes nHalf*2 full-res RGBA pixels from r0[0..nHalf] and r1[0..nHalf] (caller ensures nHalf >= 8).
TEXT ·upsample2xOddAVX2(SB), NOSPLIT, $0-32
	MOVQ dst+0(FP), DI
	MOVQ r0+8(FP), SI
	MOVQ r1+16(FP), DX
	MOVQ nHalf+24(FP), CX

	MOVL $0xFF000000, AX
	VMOVD AX, X7
	VPBROADCASTD X7, Y7

	SHRQ $3, CX
	JZ done_odd

loop_odd:
	VMOVDQU (SI), Y0
	VPAVGB (DX), Y0, Y0
	VMOVDQU 4(SI), Y1
	VPAVGB 4(DX), Y1, Y1
	VPAVGB Y1, Y0, Y2
	VPOR Y7, Y0, Y0
	VPOR Y7, Y2, Y2

	VPUNPCKLDQ Y2, Y0, Y3
	VPUNPCKHDQ Y2, Y0, Y4
	VPERM2I128 $0x20, Y4, Y3, Y5
	VPERM2I128 $0x31, Y4, Y3, Y6

	VMOVDQU Y5, (DI)
	VMOVDQU Y6, 32(DI)

	ADDQ $32, SI
	ADDQ $32, DX
	ADDQ $64, DI
	DECQ CX
	JNZ loop_odd

done_odd:
	VZEROUPPER
	RET

// func downsampleHalfAVX2(dst, r0, r1 *byte, nHalf int)
// Downsamples nHalf*2 pixels from r0 and r1 into nHalf pixels in dst (caller ensures nHalf >= 8).
TEXT ·downsampleHalfAVX2(SB), NOSPLIT, $0-32
	MOVQ dst+0(FP), DI
	MOVQ r0+8(FP), SI
	MOVQ r1+16(FP), DX
	MOVQ nHalf+24(FP), CX

	MOVL $0xFF000000, AX
	VMOVD AX, X7
	VPBROADCASTD X7, Y7

	SHRQ $3, CX
	JZ done_ds

loop_ds:
	// First 8 full-res pixels (4 pairs) -> vertical avg in Y0.
	VMOVDQU (SI), Y0
	VPAVGB (DX), Y0, Y0
	// Next 8 full-res pixels (4 pairs) -> vertical avg in Y1.
	VMOVDQU 32(SI), Y1
	VPAVGB 32(DX), Y1, Y1

	// Gather even-index pixels [0,2,4,6] and odd-index pixels [1,3,5,7] per 128-bit lane.
	// Using VSHUFPS on 32-bit RGBA lanes: $0x88 selects [0,2] from src1 and [0,2] from src2.
	VSHUFPS $0x88, Y1, Y0, Y2 // evens: [Y0.0, Y0.2, Y1.0, Y1.2 | Y0.4, Y0.6, Y1.4, Y1.6]
	VSHUFPS $0xDD, Y1, Y0, Y3 // odds:  [Y0.1, Y0.3, Y1.1, Y1.3 | Y0.5, Y0.7, Y1.5, Y1.7]
	VPAVGB Y3, Y2, Y2         // horizontal avg of pairs!
	// Reorder 64-bit chunks: [0,1, 4,5, 2,3, 6,7] -> VPERMQ $0xD8 gives [0,1, 2,3, 4,5, 6,7]!
	VPERMQ $0xD8, Y2, Y2
	VPOR Y7, Y2, Y2
	VMOVDQU Y2, (DI)

	ADDQ $64, SI
	ADDQ $64, DX
	ADDQ $32, DI
	DECQ CX
	JNZ loop_ds

done_ds:
	VZEROUPPER
	RET

// func kawaseRowAVX2(dst, rC, rMm, rMp, rPm, rPp *byte, n int)
// Computes 8-pixel Dual-Kawase blur pass using VPAVGB: avg(rC, avg(avg(rMm,rMp), avg(rPm,rPp))).
TEXT ·kawaseRowAVX2(SB), NOSPLIT, $0-56
	MOVQ dst+0(FP), DI
	MOVQ rC+8(FP), SI
	MOVQ rMm+16(FP), R8
	MOVQ rMp+24(FP), R9
	MOVQ rPm+32(FP), R10
	MOVQ rPp+40(FP), R11
	MOVQ n+48(FP), CX

	MOVL $0xFF000000, AX
	VMOVD AX, X7
	VPBROADCASTD X7, Y7

	SHRQ $3, CX
	JZ done_kw

loop_kw:
	VMOVDQU (R8), Y0
	VPAVGB (R9), Y0, Y0
	VMOVDQU (R10), Y1
	VPAVGB (R11), Y1, Y1
	VPAVGB Y1, Y0, Y0
	VPAVGB (SI), Y0, Y0
	VPOR Y7, Y0, Y0
	VMOVDQU Y0, (DI)

	ADDQ $32, SI
	ADDQ $32, R8
	ADDQ $32, R9
	ADDQ $32, R10
	ADDQ $32, R11
	ADDQ $32, DI
	DECQ CX
	JNZ loop_kw

done_kw:
	VZEROUPPER
	RET

// Data constants for tintRowAVX2 (aligned 16-byte tables).
DATA ·lumaWeights16<>+0(SB)/2, $54
DATA ·lumaWeights16<>+2(SB)/2, $183
DATA ·lumaWeights16<>+4(SB)/2, $19
DATA ·lumaWeights16<>+6(SB)/2, $0
DATA ·lumaWeights16<>+8(SB)/2, $54
DATA ·lumaWeights16<>+10(SB)/2, $183
DATA ·lumaWeights16<>+12(SB)/2, $19
DATA ·lumaWeights16<>+14(SB)/2, $0
GLOBL ·lumaWeights16<>(SB), RODATA, $16

// Broadcasts word 0 (luma0) to words 0..3 and word 1 (luma1) to words 4..7 within each 128-bit lane.
DATA ·shufLuma16<>+0(SB)/8, $0x0100010001000100
DATA ·shufLuma16<>+8(SB)/8, $0x0302030203020302
GLOBL ·shufLuma16<>(SB), RODATA, $16

// func tintRowAVX2(dst, src *byte, n int, c0_64, c1_64, tR_64, tG_64, tB_64 int32)
// Applies vibrancy + optical tint to n RGBA pixels (4 pixels/iter) in 16-bit AVX2 SIMD.
TEXT ·tintRowAVX2(SB), NOSPLIT, $0-44
	MOVQ dst+0(FP), DI
	MOVQ src+8(FP), SI
	MOVQ n+16(FP), CX

	SHRQ $2, CX
	JZ done_tint

	// Y2 = lumaWeights16 broadcast to both 128-bit lanes.
	VBROADCASTI128 ·lumaWeights16<>(SB), Y2
	// Y3 = shufLuma16 broadcast to both 128-bit lanes.
	VBROADCASTI128 ·shufLuma16<>(SB), Y3

	// Y4 = broadcast c0_64 (int16)
	MOVL c0_64+24(FP), AX
	VMOVD AX, X4
	VPBROADCASTW X4, Y4

	// Y5 = broadcast c1_64 (int16)
	MOVL c1_64+28(FP), AX
	VMOVD AX, X5
	VPBROADCASTW X5, Y5

	// Y6 = [tR+32, tG+32, tB+32, 0] (int16) broadcast across all 4 pixel slots.
	MOVL tR_64+32(FP), AX
	ADDL $32, AX
	ANDL $0xFFFF, AX
	MOVL tG_64+36(FP), DX
	ADDL $32, DX
	SHLL $16, DX
	ORL DX, AX
	MOVL tB_64+40(FP), R8
	ADDL $32, R8
	ANDL $0xFFFF, R8
	SHLQ $32, R8
	ORQ R8, AX
	VMOVQ AX, X6
	VPBROADCASTQ X6, Y6

	// X7 = alpha 0xFF000000 broadcast.
	MOVL $0xFF000000, AX
	VMOVD AX, X7
	VPBROADCASTD X7, X7

loop_tint:
	VPMOVZXBW (SI), Y0          // 4 RGBA pixels -> 16 uint16 lanes
	VPMULLW Y2, Y0, Y1          // [54*R, 183*G, 19*B, 0, ...]
	VPHADDW Y1, Y1, Y1          // [54*R+183*G, 19*B, ...]
	VPHADDW Y1, Y1, Y1          // [L0, L1, ...]
	VPSRLW $8, Y1, Y1           // [luma0, luma1, ...]
	VPSHUFB Y3, Y1, Y1          // broadcast [luma0 x4, luma1 x4 | luma2 x4, luma3 x4]

	VPMULLW Y4, Y1, Y1          // luma * c0_64
	VPMULLW Y5, Y0, Y0          // rgb * c1_64
	VPADDW Y1, Y0, Y0           // rgb*c1_64 + luma*c0_64
	VPADDW Y6, Y0, Y0           // + tint_64 + 32
	VPSRAW $6, Y0, Y0           // >> 6
	VPACKUSWB Y0, Y0, Y0        // hardware clamp [0..255] -> 8 bytes per lane
	VPERMQ $0xD8, Y0, Y0        // gather low 8 bytes of each lane into X0 (16 bytes)
	VPOR X7, X0, X0             // alpha = 0xFF
	VMOVDQU X0, (DI)

	ADDQ $16, SI
	ADDQ $16, DI
	DECQ CX
	JNZ loop_tint

done_tint:
	VZEROUPPER
	RET
