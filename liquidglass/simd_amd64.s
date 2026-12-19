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

// func upsample4xRowAVX2(dst, r0, r1 *byte, nQuarter, yMod int)
// Writes nQuarter*4 full-res RGBA pixels from quarter-res r0 and r1 (caller ensures nQuarter >= 8 and r0,r1 have nQuarter+1 pixels).
// yMod in {0,1,2,3}: 0=r0, 1=avg(r0,avg(r0,r1)), 2=avg(r0,r1), 3=avg(avg(r0,r1),r1).
// Uses exact VPAVGB quarter-step interpolation: [p0, avg(p0,m), m, avg(m,p1)] where m=avg(p0,p1).
TEXT ·upsample4xRowAVX2(SB), NOSPLIT, $0-40
	MOVQ dst+0(FP), DI
	MOVQ r0+8(FP), SI
	MOVQ r1+16(FP), DX
	MOVQ nQuarter+24(FP), CX
	MOVQ yMod+32(FP), R8

	MOVL $0xFF000000, AX
	VMOVD AX, X7
	VPBROADCASTD X7, Y7

	SHRQ $3, CX
	JZ done_up4

loop_up4:
	// Load 8 quarter-res pixels p0..p7 into Y0 and p1..p8 into Y1, vertically blended by yMod.
	VMOVDQU (SI), Y0
	VMOVDQU 4(SI), Y1
	TESTQ R8, R8
	JZ up4_horiz

	VMOVDQU (DX), Y2
	VMOVDQU 4(DX), Y3
	VPAVGB Y2, Y0, Y4       // mid0 = avg(r0, r1)
	VPAVGB Y3, Y1, Y5       // mid1 = avg(r0+1, r1+1)
	CMPQ R8, $2
	JE up4_use_mid
	CMPQ R8, $1
	JE up4_use_q1
	// yMod == 3: avg(mid, r1)
	VPAVGB Y2, Y4, Y0
	VPAVGB Y3, Y5, Y1
	JMP up4_horiz
up4_use_q1:
	// yMod == 1: avg(r0, mid)
	VPAVGB Y4, Y0, Y0
	VPAVGB Y5, Y1, Y1
	JMP up4_horiz
up4_use_mid:
	VMOVDQA Y4, Y0
	VMOVDQA Y5, Y1

up4_horiz:
	VPAVGB Y1, Y0, Y2       // m = avg(p0, p1)
	VPAVGB Y2, Y0, Y3       // q1 = avg(p0, m)
	VPAVGB Y1, Y2, Y4       // q3 = avg(m, p1)
	VPOR Y7, Y0, Y0
	VPOR Y7, Y3, Y3
	VPOR Y7, Y2, Y2
	VPOR Y7, Y4, Y4

	// Pair (p0, q1) and (m, q3):
	// First interleave 32-bit lanes:
	// Y5 = [p0.0, q1.0, p0.1, q1.1 | p0.4, q1.4, p0.5, q1.5]
	// Y6 = [p0.2, q1.2, p0.3, q1.3 | p0.6, q1.6, p0.7, q1.7]
	VPUNPCKLDQ Y3, Y0, Y5
	VPUNPCKHDQ Y3, Y0, Y6
	// Y8 = [m.0, q3.0, m.1, q3.1 | m.4, q3.4, m.5, q3.5]
	// Y9 = [m.2, q3.2, m.3, q3.3 | m.6, q3.6, m.7, q3.7]
	VPUNPCKLDQ Y4, Y2, Y8
	VPUNPCKHDQ Y4, Y2, Y9

	// Interleave 64-bit pairs to get 4-pixel groups [p0, q1, m, q3]:
	// Y10 = [grp0 | grp4], Y11 = [grp1 | grp5]
	VPUNPCKLQDQ Y8, Y5, Y10
	VPUNPCKHQDQ Y8, Y5, Y11
	// Y12 = [grp2 | grp6], Y13 = [grp3 | grp7]
	VPUNPCKLQDQ Y9, Y6, Y12
	VPUNPCKHQDQ Y9, Y6, Y13

	// Assemble contiguous 256-bit stores:
	// Store 0: [grp0, grp1]
	VPERM2I128 $0x20, Y11, Y10, Y0
	VMOVDQU Y0, (DI)
	// Store 1: [grp2, grp3]
	VPERM2I128 $0x20, Y13, Y12, Y1
	VMOVDQU Y1, 32(DI)
	// Store 2: [grp4, grp5]
	VPERM2I128 $0x31, Y11, Y10, Y2
	VMOVDQU Y2, 64(DI)
	// Store 3: [grp6, grp7]
	VPERM2I128 $0x31, Y13, Y12, Y3
	VMOVDQU Y3, 96(DI)

	ADDQ $32, SI
	ADDQ $32, DX
	ADDQ $128, DI
	DECQ CX
	JNZ loop_up4

done_up4:
	VZEROUPPER
	RET

// func downsampleQuarterAVX2(dst, r0, r2 *byte, nQuarter int)
// Direct 4x4 fused AVX2 downsample using 2-row strided vertical average (r0, r2)
// and 4-pixel horizontal box average, cutting 4K/8K input DRAM bandwidth in half
// while preserving exact AVX2 / scalar bit parity (caller ensures nQuarter >= 8).
TEXT ·downsampleQuarterAVX2(SB), NOSPLIT, $0-32
	MOVQ dst+0(FP), DI
	MOVQ r0+8(FP), SI
	MOVQ r2+16(FP), DX
	MOVQ nQuarter+24(FP), CX

	MOVL $0xFF000000, AX
	VMOVD AX, X7
	VPBROADCASTD X7, Y7

	SHRQ $3, CX
	JZ done_ds4

loop_ds4:
	// Columns 0..7 -> vertical 2-row strided avg in Y0.
	VMOVDQU (SI), Y0
	VPAVGB (DX), Y0, Y0

	// Columns 8..15 -> vertical 2-row strided avg in Y2.
	VMOVDQU 32(SI), Y2
	VPAVGB 32(DX), Y2, Y2

	// Horizontal 2x reduce (0..15 -> 8 half-pixels in Y4).
	VSHUFPS $0x88, Y2, Y0, Y4
	VSHUFPS $0xDD, Y2, Y0, Y5
	VPAVGB Y5, Y4, Y4
	VPERMQ $0xD8, Y4, Y4

	// Columns 16..23 -> vertical 2-row strided avg in Y0.
	VMOVDQU 64(SI), Y0
	VPAVGB 64(DX), Y0, Y0

	// Columns 24..31 -> vertical 2-row strided avg in Y2.
	VMOVDQU 96(SI), Y2
	VPAVGB 96(DX), Y2, Y2

	// Horizontal 2x reduce (16..31 -> 8 half-pixels in Y6).
	VSHUFPS $0x88, Y2, Y0, Y6
	VSHUFPS $0xDD, Y2, Y0, Y5
	VPAVGB Y5, Y6, Y6
	VPERMQ $0xD8, Y6, Y6

	// Horizontal 2x reduce (16 half-pixels -> 8 quarter-pixels in Y0).
	VSHUFPS $0x88, Y6, Y4, Y0
	VSHUFPS $0xDD, Y6, Y4, Y1
	VPAVGB Y1, Y0, Y0
	VPERMQ $0xD8, Y0, Y0
	VPOR Y7, Y0, Y0
	VMOVDQU Y0, (DI)

	ADDQ $128, SI
	ADDQ $128, DX
	ADDQ $32, DI
	DECQ CX
	JNZ loop_ds4

done_ds4:
	VZEROUPPER
	RET

#define EMIT_4X_ROW(STORE_OP, DST_REG) \
	VPAVGB Y1, Y0, Y2; \
	VPAVGB Y2, Y0, Y3; \
	VPAVGB Y1, Y2, Y4; \
	VPOR Y15, Y0, Y0; \
	VPOR Y15, Y3, Y3; \
	VPOR Y15, Y2, Y2; \
	VPOR Y15, Y4, Y4; \
	VPUNPCKLDQ Y3, Y0, Y5; \
	VPUNPCKLDQ Y4, Y2, Y6; \
	VPUNPCKLQDQ Y6, Y5, Y7; \
	VPUNPCKHQDQ Y6, Y5, Y5; \
	VPERM2I128 $0x20, Y5, Y7, Y6; \
	VPERM2I128 $0x31, Y5, Y7, Y14; \
	STORE_OP Y6, (DST_REG); \
	VPUNPCKHDQ Y3, Y0, Y5; \
	VPUNPCKHDQ Y4, Y2, Y6; \
	VPUNPCKLQDQ Y6, Y5, Y7; \
	VPUNPCKHQDQ Y6, Y5, Y5; \
	VPERM2I128 $0x20, Y5, Y7, Y6; \
	STORE_OP Y6, 32(DST_REG); \
	STORE_OP Y14, 64(DST_REG); \
	VPERM2I128 $0x31, Y5, Y7, Y6; \
	STORE_OP Y6, 96(DST_REG)

// func upsample4xQuadAVX2(d0, d1, d2, d3, r0, r1 *byte, nQuarter, stream int)
// Fused 4-row 4x upsample: loads quarter-res rows r0, r1 ONCE and emits 4
// consecutive full-res rows (yMod=0,1,2,3) in one pass. When stream != 0
// (caller guarantees d0..d3 are 32-byte aligned), uses non-temporal VMOVNTDQ
// streaming stores + SFENCE to eliminate Read-For-Ownership DRAM traffic on 4K/8K.
TEXT ·upsample4xQuadAVX2(SB), NOSPLIT, $0-64
	MOVQ d0+0(FP), R8
	MOVQ d1+8(FP), R9
	MOVQ d2+16(FP), R10
	MOVQ d3+24(FP), R11
	MOVQ r0+32(FP), SI
	MOVQ r1+40(FP), DX
	MOVQ nQuarter+48(FP), CX
	MOVQ stream+56(FP), DI

	MOVL $0xFF000000, AX
	VMOVD AX, X15
	VPBROADCASTD X15, Y15

	SHRQ $3, CX
	JZ done_q4

	TESTQ DI, DI
	JNZ loop_q4_stream

loop_q4_cached:
	VMOVDQU (SI), Y8
	VMOVDQU 4(SI), Y9
	VMOVDQU (DX), Y10
	VMOVDQU 4(DX), Y11
	VPAVGB Y10, Y8, Y12
	VPAVGB Y11, Y9, Y13

	// Row 0 (yMod = 0): r0
	VMOVDQA Y8, Y0
	VMOVDQA Y9, Y1
	EMIT_4X_ROW(VMOVDQU, R8)

	// Row 1 (yMod = 1): avg(r0, mid)
	VPAVGB Y12, Y8, Y0
	VPAVGB Y13, Y9, Y1
	EMIT_4X_ROW(VMOVDQU, R9)

	// Row 2 (yMod = 2): mid
	VMOVDQA Y12, Y0
	VMOVDQA Y13, Y1
	EMIT_4X_ROW(VMOVDQU, R10)

	// Row 3 (yMod = 3): avg(mid, r1)
	VPAVGB Y10, Y12, Y0
	VPAVGB Y11, Y13, Y1
	EMIT_4X_ROW(VMOVDQU, R11)

	ADDQ $32, SI
	ADDQ $32, DX
	ADDQ $128, R8
	ADDQ $128, R9
	ADDQ $128, R10
	ADDQ $128, R11
	DECQ CX
	JNZ loop_q4_cached

	VZEROUPPER
	RET

loop_q4_stream:
	VMOVDQU (SI), Y8
	VMOVDQU 4(SI), Y9
	VMOVDQU (DX), Y10
	VMOVDQU 4(DX), Y11
	VPAVGB Y10, Y8, Y12
	VPAVGB Y11, Y9, Y13

	// Row 0 (yMod = 0): r0
	VMOVDQA Y8, Y0
	VMOVDQA Y9, Y1
	EMIT_4X_ROW(VMOVNTDQ, R8)

	// Row 1 (yMod = 1): avg(r0, mid)
	VPAVGB Y12, Y8, Y0
	VPAVGB Y13, Y9, Y1
	EMIT_4X_ROW(VMOVNTDQ, R9)

	// Row 2 (yMod = 2): mid
	VMOVDQA Y12, Y0
	VMOVDQA Y13, Y1
	EMIT_4X_ROW(VMOVNTDQ, R10)

	// Row 3 (yMod = 3): avg(mid, r1)
	VPAVGB Y10, Y12, Y0
	VPAVGB Y11, Y13, Y1
	EMIT_4X_ROW(VMOVNTDQ, R11)

	ADDQ $32, SI
	ADDQ $32, DX
	ADDQ $128, R8
	ADDQ $128, R9
	ADDQ $128, R10
	ADDQ $128, R11
	DECQ CX
	JNZ loop_q4_stream

	SFENCE
done_q4:
	VZEROUPPER
	RET
