// SPDX-License-Identifier: Unlicense OR MIT

//go:build amd64

package liquidglass

var (
	useAVX2   = cpuHasAVX2()
	useAVX512 = cpuHasAVX512()
)

//go:noescape
func cpuPause()

//go:noescape
func cpuHasAVX2() bool

//go:noescape
func cpuHasAVX512() bool

//go:noescape
func downsampleHalfAVX512(dst, r0, r1 *byte, nHalf int)

//go:noescape
func downsampleQuarterAVX512(dst, r0, r2 *byte, nQuarter int)

//go:noescape
func kawaseRowAVX512(dst, rC, rMm, rMp, rPm, rPp *byte, n int)

//go:noescape
func upsample4xQuadAVX512(d0, d1, d2, d3, r0, r1 *byte, nQuarter, stream int)

//go:noescape
func shadeBevelRowAVX512(dst *byte, n int, p *bevelShadeParams)

//go:noescape
func upsample2xEvenAVX2(dst, r0 *byte, nHalf int)

//go:noescape
func upsample2xOddAVX2(dst, r0, r1 *byte, nHalf int)

//go:noescape
func downsampleHalfAVX2(dst, r0, r1 *byte, nHalf int)

//go:noescape
func kawaseRowAVX2(dst, rC, rMm, rMp, rPm, rPp *byte, n int)

//go:noescape
func tintRowAVX2(dst, src *byte, n int, c0_64, c1_64, tR_64, tG_64, tB_64 int32)

//go:noescape
func upsample4xRowAVX2(dst, r0, r1 *byte, nQuarter, yMod int)

//go:noescape
func downsampleQuarterAVX2(dst, r0, r2 *byte, nQuarter int)

//go:noescape
func upsample4xQuadAVX2(d0, d1, d2, d3, r0, r1 *byte, nQuarter, stream int)
