// SPDX-License-Identifier: Unlicense OR MIT

//go:build amd64

#include "textflag.h"

// func cpuPause()
// Executes x86 PAUSE to yield SMT pipeline resources cleanly during short spin-waits.
TEXT ·cpuPause(SB), NOSPLIT, $0-0
	PAUSE
	RET

// func cpuHasAVX512() bool
// Reports whether the CPU and OS support AVX-512F + AVX-512BW + AVX-512VL.
TEXT ·cpuHasAVX512(SB), NOSPLIT, $0-1
	// Check CPUID leaf 1: OSXSAVE (ECX bit 27) and AVX (ECX bit 28).
	MOVL $1, AX
	XORL CX, CX
	CPUID
	ANDL $0x18000000, CX
	CMPL CX, $0x18000000
	JNE no_avx512

	// Check XCR0: XMM (1), YMM (2), opmask (5), ZMM_Hi256 (6), Hi16_ZMM (7) = 0xE6.
	XORL CX, CX
	XGETBV
	ANDL $0xE6, AX
	CMPL AX, $0xE6
	JNE no_avx512

	// Check CPUID leaf 7 subleaf 0: AVX512F (EBX bit 16), AVX512BW (bit 30), AVX512VL (bit 31).
	MOVL $7, AX
	XORL CX, CX
	CPUID
	ANDL $0xC0010000, BX
	CMPL BX, $0xC0010000
	JNE no_avx512

	MOVB $1, ret+0(FP)
	RET

no_avx512:
	MOVB $0, ret+0(FP)
	RET

// Qword permutation indices [0, 2, 4, 6, 1, 3, 5, 7] for 512-bit horizontal pair packing.
DATA ·permQ02461357<>+0(SB)/8, $0
DATA ·permQ02461357<>+8(SB)/8, $2
DATA ·permQ02461357<>+16(SB)/8, $4
DATA ·permQ02461357<>+24(SB)/8, $6
DATA ·permQ02461357<>+32(SB)/8, $1
DATA ·permQ02461357<>+40(SB)/8, $3
DATA ·permQ02461357<>+48(SB)/8, $5
DATA ·permQ02461357<>+56(SB)/8, $7
GLOBL ·permQ02461357<>(SB), RODATA, $64

// func downsampleHalfAVX512(dst, r0, r1 *byte, nHalf int)
// Downsamples nHalf*2 pixels from r0 and r1 into nHalf pixels in dst (nHalf >= 16, multiple of 16).
TEXT ·downsampleHalfAVX512(SB), NOSPLIT, $0-32
	MOVQ dst+0(FP), DI
	MOVQ r0+8(FP), SI
	MOVQ r1+16(FP), DX
	MOVQ nHalf+24(FP), CX

	SHRQ $4, CX
	JZ done_ds512

	MOVL $0xFF000000, AX
	VPBROADCASTD AX, Z15
	VMOVDQU64 ·permQ02461357<>(SB), Z16

loop_ds512:
	PREFETCHT0 512(SI)
	PREFETCHT0 512(DX)

	VMOVDQU64 (SI), Z0
	VPAVGB (DX), Z0, Z0
	VMOVDQU64 64(SI), Z1
	VPAVGB 64(DX), Z1, Z1

	VSHUFPS $0x88, Z1, Z0, Z2
	VSHUFPS $0xDD, Z1, Z0, Z3
	VPAVGB Z3, Z2, Z2
	VPERMQ Z2, Z16, Z2
	VPORD Z15, Z2, Z2
	VMOVDQU64 Z2, (DI)

	ADDQ $128, SI
	ADDQ $128, DX
	ADDQ $64, DI
	DECQ CX
	JNZ loop_ds512

done_ds512:
	VZEROUPPER
	RET

// func downsampleQuarterAVX512(dst, r0, r2 *byte, nQuarter int)
// Direct 4x4 fused AVX-512 downsample: 64 full-res pixels (256B/row) -> 16 quarter-res pixels (64B) per iter.
TEXT ·downsampleQuarterAVX512(SB), NOSPLIT, $0-32
	MOVQ dst+0(FP), DI
	MOVQ r0+8(FP), SI
	MOVQ r2+16(FP), DX
	MOVQ nQuarter+24(FP), CX

	SHRQ $4, CX
	JZ done_ds4_512

	MOVL $0xFF000000, AX
	VPBROADCASTD AX, Z15
	VMOVDQU64 ·permQ02461357<>(SB), Z16

loop_ds4_512:
	PREFETCHT0 512(SI)
	PREFETCHT0 512(DX)

	// Columns 0..31 -> 16 half-pixels in Z4.
	VMOVDQU64 (SI), Z0
	VPAVGB (DX), Z0, Z0
	VMOVDQU64 64(SI), Z1
	VPAVGB 64(DX), Z1, Z1
	VSHUFPS $0x88, Z1, Z0, Z2
	VSHUFPS $0xDD, Z1, Z0, Z3
	VPAVGB Z3, Z2, Z2
	VPERMQ Z2, Z16, Z4

	// Columns 32..63 -> 16 half-pixels in Z5.
	VMOVDQU64 128(SI), Z0
	VPAVGB 128(DX), Z0, Z0
	VMOVDQU64 192(SI), Z1
	VPAVGB 192(DX), Z1, Z1
	VSHUFPS $0x88, Z1, Z0, Z2
	VSHUFPS $0xDD, Z1, Z0, Z3
	VPAVGB Z3, Z2, Z2
	VPERMQ Z2, Z16, Z5

	// Horizontal 2x reduce (32 half-pixels -> 16 quarter-pixels in Z0).
	VSHUFPS $0x88, Z5, Z4, Z0
	VSHUFPS $0xDD, Z5, Z4, Z1
	VPAVGB Z1, Z0, Z0
	VPERMQ Z0, Z16, Z0
	VPORD Z15, Z0, Z0
	VMOVDQU64 Z0, (DI)

	ADDQ $256, SI
	ADDQ $256, DX
	ADDQ $64, DI
	DECQ CX
	JNZ loop_ds4_512

done_ds4_512:
	VZEROUPPER
	RET

// func kawaseRowAVX512(dst, rC, rMm, rMp, rPm, rPp *byte, n int)
// 16-pixel (64-byte) Dual-Kawase blur pass using 512-bit VPAVGB.
TEXT ·kawaseRowAVX512(SB), NOSPLIT, $0-56
	MOVQ dst+0(FP), DI
	MOVQ rC+8(FP), SI
	MOVQ rMm+16(FP), R8
	MOVQ rMp+24(FP), R9
	MOVQ rPm+32(FP), R10
	MOVQ rPp+40(FP), R11
	MOVQ n+48(FP), CX

	SHRQ $4, CX
	JZ done_kw512

	MOVL $0xFF000000, AX
	VPBROADCASTD AX, Z15

loop_kw512:
	VMOVDQU64 (R8), Z0
	VPAVGB (R9), Z0, Z0
	VMOVDQU64 (R10), Z1
	VPAVGB (R11), Z1, Z1
	VPAVGB Z1, Z0, Z0
	VPAVGB (SI), Z0, Z0
	VPORD Z15, Z0, Z0
	VMOVDQU64 Z0, (DI)

	ADDQ $64, SI
	ADDQ $64, R8
	ADDQ $64, R9
	ADDQ $64, R10
	ADDQ $64, R11
	ADDQ $64, DI
	DECQ CX
	JNZ loop_kw512

done_kw512:
	VZEROUPPER
	RET

#define EMIT_4X_ROW_512(STORE_OP, DST_REG) \
	VPAVGB Z1, Z0, Z2; \
	VPAVGB Z2, Z0, Z3; \
	VPAVGB Z1, Z2, Z4; \
	VPORD Z15, Z0, Z0; \
	VPORD Z15, Z3, Z3; \
	VPORD Z15, Z2, Z2; \
	VPORD Z15, Z4, Z4; \
	VPUNPCKLDQ Z3, Z0, Z5; \
	VPUNPCKLDQ Z4, Z2, Z6; \
	VPUNPCKLQDQ Z6, Z5, Z7; \
	VPUNPCKHQDQ Z6, Z5, Z5; \
	VPUNPCKHDQ Z3, Z0, Z6; \
	VPUNPCKHDQ Z4, Z2, Z4; \
	VPUNPCKLQDQ Z4, Z6, Z2; \
	VPUNPCKHQDQ Z4, Z6, Z3; \
	VSHUFI64X2 $0x44, Z5, Z7, Z16; \
	VSHUFI64X2 $0xEE, Z5, Z7, Z17; \
	VSHUFI64X2 $0x44, Z3, Z2, Z18; \
	VSHUFI64X2 $0xEE, Z3, Z2, Z19; \
	VSHUFI64X2 $0x88, Z18, Z16, Z0; \
	STORE_OP Z0, (DST_REG); \
	VSHUFI64X2 $0xDD, Z18, Z16, Z1; \
	STORE_OP Z1, 64(DST_REG); \
	VSHUFI64X2 $0x88, Z19, Z17, Z2; \
	STORE_OP Z2, 128(DST_REG); \
	VSHUFI64X2 $0xDD, Z19, Z17, Z3; \
	STORE_OP Z3, 192(DST_REG)

// func upsample4xQuadAVX512(d0, d1, d2, d3, r0, r1 *byte, nQuarter, stream int)
// Fused 4-row 4x upsample in 512-bit ZMM: 16 quarter-pixels -> 64 full-res pixels (256B = 4 full 64B cache lines) per row.
// When stream != 0 (caller ensures d0..d3 are 64-byte aligned), emits 64-byte VMOVNTDQ ZMM streaming stores + SFENCE.
TEXT ·upsample4xQuadAVX512(SB), NOSPLIT, $0-64
	MOVQ d0+0(FP), R8
	MOVQ d1+8(FP), R9
	MOVQ d2+16(FP), R10
	MOVQ d3+24(FP), R11
	MOVQ r0+32(FP), SI
	MOVQ r1+40(FP), DX
	MOVQ nQuarter+48(FP), CX
	MOVQ stream+56(FP), DI

	SHRQ $4, CX
	JZ done_q4_512

	MOVL $0xFF000000, AX
	VPBROADCASTD AX, Z15

	TESTQ DI, DI
	JNZ loop_q4_512_stream

loop_q4_512_cached:
	VMOVDQU64 (SI), Z8
	VMOVDQU64 4(SI), Z9
	VMOVDQU64 (DX), Z10
	VMOVDQU64 4(DX), Z11
	VPAVGB Z10, Z8, Z12
	VPAVGB Z11, Z9, Z13

	// Row 0 (yMod = 0): r0
	VMOVDQA64 Z8, Z0
	VMOVDQA64 Z9, Z1
	EMIT_4X_ROW_512(VMOVDQU64, R8)

	// Row 1 (yMod = 1): avg(r0, mid)
	VPAVGB Z12, Z8, Z0
	VPAVGB Z13, Z9, Z1
	EMIT_4X_ROW_512(VMOVDQU64, R9)

	// Row 2 (yMod = 2): mid
	VMOVDQA64 Z12, Z0
	VMOVDQA64 Z13, Z1
	EMIT_4X_ROW_512(VMOVDQU64, R10)

	// Row 3 (yMod = 3): avg(mid, r1)
	VPAVGB Z10, Z12, Z0
	VPAVGB Z11, Z13, Z1
	EMIT_4X_ROW_512(VMOVDQU64, R11)

	ADDQ $64, SI
	ADDQ $64, DX
	ADDQ $256, R8
	ADDQ $256, R9
	ADDQ $256, R10
	ADDQ $256, R11
	DECQ CX
	JNZ loop_q4_512_cached

	VZEROUPPER
	RET

loop_q4_512_stream:
	VMOVDQU64 (SI), Z8
	VMOVDQU64 4(SI), Z9
	VMOVDQU64 (DX), Z10
	VMOVDQU64 4(DX), Z11
	VPAVGB Z10, Z8, Z12
	VPAVGB Z11, Z9, Z13

	// Row 0 (yMod = 0): r0
	VMOVDQA64 Z8, Z0
	VMOVDQA64 Z9, Z1
	EMIT_4X_ROW_512(VMOVNTDQ, R8)

	// Row 1 (yMod = 1): avg(r0, mid)
	VPAVGB Z12, Z8, Z0
	VPAVGB Z13, Z9, Z1
	EMIT_4X_ROW_512(VMOVNTDQ, R9)

	// Row 2 (yMod = 2): mid
	VMOVDQA64 Z12, Z0
	VMOVDQA64 Z13, Z1
	EMIT_4X_ROW_512(VMOVNTDQ, R10)

	// Row 3 (yMod = 3): avg(mid, r1)
	VPAVGB Z10, Z12, Z0
	VPAVGB Z11, Z13, Z1
	EMIT_4X_ROW_512(VMOVNTDQ, R11)

	ADDQ $64, SI
	ADDQ $64, DX
	ADDQ $256, R8
	ADDQ $256, R9
	ADDQ $256, R10
	ADDQ $256, R11
	DECQ CX
	JNZ loop_q4_512_stream

	SFENCE
done_q4_512:
	VZEROUPPER
	RET

// Ramp [0, 1, 2, ..., 15] as 16 x uint32 for AVX-512 spatial dithering x coordinates.
DATA ·ramp16d<>+0(SB)/4, $0
DATA ·ramp16d<>+4(SB)/4, $1
DATA ·ramp16d<>+8(SB)/4, $2
DATA ·ramp16d<>+12(SB)/4, $3
DATA ·ramp16d<>+16(SB)/4, $4
DATA ·ramp16d<>+20(SB)/4, $5
DATA ·ramp16d<>+24(SB)/4, $6
DATA ·ramp16d<>+28(SB)/4, $7
DATA ·ramp16d<>+32(SB)/4, $8
DATA ·ramp16d<>+36(SB)/4, $9
DATA ·ramp16d<>+40(SB)/4, $10
DATA ·ramp16d<>+44(SB)/4, $11
DATA ·ramp16d<>+48(SB)/4, $12
DATA ·ramp16d<>+52(SB)/4, $13
DATA ·ramp16d<>+56(SB)/4, $14
DATA ·ramp16d<>+60(SB)/4, $15
GLOBL ·ramp16d<>(SB), RODATA, $64

// func shadeBevelRowAVX512(dst *byte, n int, p *bevelShadeParams)
// Shades n RGBA pixels (multiple of 16) in-place in 512-bit AVX-512F ZMM with
// 0-byte bit-identical parity to shadeBevelSample.
TEXT ·shadeBevelRowAVX512(SB), NOSPLIT, $0-24
	MOVQ dst+0(FP), DI
	MOVQ n+8(FP), CX
	MOVQ p+16(FP), SI

	SHRQ $4, CX
	JZ done_sb512

	// Constants:
	// Z15 = 0xFF, Z16 = 0, Z17 = 54, Z18 = 183, Z19 = 19
	MOVL $255, AX
	VPBROADCASTD AX, Z15
	VPXORD Z16, Z16, Z16
	MOVL $54, AX
	VPBROADCASTD AX, Z17
	MOVL $183, AX
	VPBROADCASTD AX, Z18
	MOVL $19, AX
	VPBROADCASTD AX, Z19

	// Z20 = xVec = x0 + [0..15], Z21 = 16, Z22 = 0x9E3779B1, Z23 = yHash
	VPBROADCASTD 4(SI), Z20
	VPADDD ·ramp16d<>(SB), Z20, Z20
	MOVL $16, AX
	VPBROADCASTD AX, Z21
	MOVL $0x9E3779B1, AX
	VPBROADCASTD AX, Z22
	VPBROADCASTD 0(SI), Z23

	// Z24 = vib256, Z25 = ia, Z26 = tR, Z27 = tG, Z28 = tB
	VPBROADCASTD 8(SI), Z24
	VPBROADCASTD 20(SI), Z25
	VPBROADCASTD 24(SI), Z26
	VPBROADCASTD 28(SI), Z27
	VPBROADCASTD 32(SI), Z28

	// Z29 = cm, Z30 = 128, Z31 = alphaMask (0xFF000000 or cov<<24)
	VPBROADCASTD 36(SI), Z29
	MOVL $128, AX
	VPBROADCASTD AX, Z30
	MOVL 56(SI), AX
	SHLL $24, AX
	VPBROADCASTD AX, Z31

	// Flags in GP registers:
	// R8 = hasVib, R9 = ta, R10 = hasCaustic, R11 = hasRim, R12 = lumaLUT, R13 = cov, R14 = needDith
	MOVL 12(SI), R8
	MOVL 16(SI), R9
	MOVL 40(SI), R10
	MOVL 52(SI), R11
	MOVQ 64(SI), R12
	MOVL 56(SI), R13
	MOVL R10, R14
	ORL R11, R14

loop_sb512:
	VMOVDQU64 (DI), Z0
	VPANDD Z15, Z0, Z1         // R
	VPSRLD $8, Z0, Z2
	VPANDD Z15, Z2, Z2         // G
	VPSRLD $16, Z0, Z3
	VPANDD Z15, Z3, Z3         // B

	// luma = (54*R + 183*G + 19*B) >> 8 -> Z4
	VPMULLD Z17, Z1, Z4
	VPMULLD Z18, Z2, Z6
	VPADDD Z6, Z4, Z4
	VPMULLD Z19, Z3, Z6
	VPADDD Z6, Z4, Z4
	VPSRLD $8, Z4, Z4

	// dith -> Z5 (128 if !needDith, else spatial hash)
	VMOVDQA64 Z30, Z5
	TESTL R14, R14
	JZ sb_after_dith
	VPMULLD Z22, Z20, Z5
	VPXORD Z23, Z5, Z5
	VPSRLD $15, Z5, Z6
	VPXORD Z6, Z5, Z5
	VPANDD Z15, Z5, Z5
sb_after_dith:
	VPADDD Z21, Z20, Z20       // xVec += 16

	// Vibrancy:
	TESTL R8, R8
	JZ sb_after_vib
	VPSUBD Z4, Z1, Z6
	VPMULLD Z24, Z6, Z6
	VPADDD Z5, Z6, Z6
	VPSRAD $8, Z6, Z6
	VPADDD Z4, Z6, Z1
	VPMAXSD Z16, Z1, Z1
	VPMINSD Z15, Z1, Z1

	VPSUBD Z4, Z2, Z6
	VPMULLD Z24, Z6, Z6
	VPADDD Z5, Z6, Z6
	VPSRAD $8, Z6, Z6
	VPADDD Z4, Z6, Z2
	VPMAXSD Z16, Z2, Z2
	VPMINSD Z15, Z2, Z2

	VPSUBD Z4, Z3, Z6
	VPMULLD Z24, Z6, Z6
	VPADDD Z5, Z6, Z6
	VPSRAD $8, Z6, Z6
	VPADDD Z4, Z6, Z3
	VPMAXSD Z16, Z3, Z3
	VPMINSD Z15, Z3, Z3
sb_after_vib:

	// Tint:
	TESTL R9, R9
	JZ sb_after_tint
	VPMULLD Z25, Z1, Z1
	VPADDD Z26, Z1, Z1
	VPADDD Z5, Z1, Z1
	VPSRLD $8, Z1, Z1

	VPMULLD Z25, Z2, Z2
	VPADDD Z27, Z2, Z2
	VPADDD Z5, Z2, Z2
	VPSRLD $8, Z2, Z2

	VPMULLD Z25, Z3, Z3
	VPADDD Z28, Z3, Z3
	VPADDD Z5, Z3, Z3
	VPSRLD $8, Z3, Z3
sb_after_tint:

	// Caustic:
	TESTL R10, R10
	JZ sb_after_caustic
	VPSRLD $1, Z5, Z6          // d7 = dith >> 1
	VPMULLD Z29, Z1, Z1
	VPADDD Z6, Z1, Z1
	VPSRLD $7, Z1, Z1
	VPMINSD Z15, Z1, Z1

	VPMULLD Z29, Z2, Z2
	VPADDD Z6, Z2, Z2
	VPSRLD $7, Z2, Z2
	VPMINSD Z15, Z2, Z2

	VPMULLD Z29, Z3, Z3
	VPADDD Z6, Z3, Z3
	VPSRLD $7, Z3, Z3
	VPMINSD Z15, Z3, Z3
sb_after_caustic:

	// Rim lighting:
	TESTL R11, R11
	JZ sb_after_rim
	VPBROADCASTD 44(SI), Z7    // rim = rimAmb
	MOVL 48(SI), AX
	TESTL AX, AX
	JZ sb_rim_apply
	VPBROADCASTD AX, Z8        // rimAdapt
	KXNORW K1, K1, K1
	VPGATHERDD (R12)(Z4*4), K1, Z6
	VPMULLD Z8, Z6, Z6
	VPADDD Z30, Z6, Z6
	VPSRLD $8, Z6, Z6
	VPADDD Z6, Z7, Z7          // rim += (rimAdapt*lut + 128) >> 8
sb_rim_apply:
	MOVL $72, AX
	VPBROADCASTD AX, Z8
	MOVL $184, AX
	VPBROADCASTD AX, Z9

	VPMULLD Z8, Z1, Z6
	VPSRLD $8, Z6, Z6
	VPADDD Z9, Z6, Z6
	VPMULLD Z7, Z6, Z6
	VPADDD Z5, Z6, Z6
	VPSRLD $8, Z6, Z6
	VPADDD Z6, Z1, Z1
	VPMINSD Z15, Z1, Z1

	VPMULLD Z8, Z2, Z6
	VPSRLD $8, Z6, Z6
	VPADDD Z9, Z6, Z6
	VPMULLD Z7, Z6, Z6
	VPADDD Z5, Z6, Z6
	VPSRLD $8, Z6, Z6
	VPADDD Z6, Z2, Z2
	VPMINSD Z15, Z2, Z2

	VPMULLD Z8, Z3, Z6
	VPSRLD $8, Z6, Z6
	VPADDD Z9, Z6, Z6
	VPMULLD Z7, Z6, Z6
	VPADDD Z5, Z6, Z6
	VPSRLD $8, Z6, Z6
	VPADDD Z6, Z3, Z3
	VPMINSD Z15, Z3, Z3
sb_after_rim:

	// Coverage premultiply if cov != 255:
	CMPL R13, $255
	JE sb_pack
	VPBROADCASTD R13, Z6
	VPMULLD Z6, Z1, Z1
	VPADDD Z30, Z1, Z1
	VPSRLD $8, Z1, Z1
	VPMULLD Z6, Z2, Z2
	VPADDD Z30, Z2, Z2
	VPSRLD $8, Z2, Z2
	VPMULLD Z6, Z3, Z3
	VPADDD Z30, Z3, Z3
	VPSRLD $8, Z3, Z3

sb_pack:
	VPSLLD $8, Z2, Z2
	VPSLLD $16, Z3, Z3
	VPORD Z2, Z1, Z1
	VPORD Z3, Z1, Z1
	VPORD Z31, Z1, Z1
	VMOVDQU64 Z1, (DI)

	ADDQ $64, DI
	DECQ CX
	JNZ loop_sb512

done_sb512:
	VZEROUPPER
	RET
