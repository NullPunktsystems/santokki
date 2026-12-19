// SPDX-License-Identifier: Unlicense OR MIT

//go:build !amd64

package liquidglass

var (
	useAVX2   = false
	useAVX512 = false
)

func cpuPause()                                                               {}
func downsampleHalfAVX512(dst, r0, r1 *byte, nHalf int)                       {}
func downsampleQuarterAVX512(dst, r0, r2 *byte, nQuarter int)                 {}
func kawaseRowAVX512(dst, rC, rMm, rMp, rPm, rPp *byte, n int)                {}
func upsample4xQuadAVX512(d0, d1, d2, d3, r0, r1 *byte, nQuarter, stream int) {}
func shadeBevelRowAVX512(dst *byte, n int, p *bevelShadeParams)                {}

func upsample2xEvenAVX2(dst, r0 *byte, nHalf int)                    {}
func upsample2xOddAVX2(dst, r0, r1 *byte, nHalf int)                 {}
func downsampleHalfAVX2(dst, r0, r1 *byte, nHalf int)                {}
func kawaseRowAVX2(dst, rC, rMm, rMp, rPm, rPp *byte, n int)                     {}
func tintRowAVX2(dst, src *byte, n int, c0_64, c1_64, tR_64, tG_64, tB_64 int32) {}
func upsample4xRowAVX2(dst, r0, r1 *byte, nQuarter, yMod int)              {}
func downsampleQuarterAVX2(dst, r0, r2 *byte, nQuarter int)                {}
func upsample4xQuadAVX2(d0, d1, d2, d3, r0, r1 *byte, nQuarter, stream int) {}
