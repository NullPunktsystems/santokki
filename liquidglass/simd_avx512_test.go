// SPDX-License-Identifier: Unlicense OR MIT

package liquidglass

import (
	"bytes"
	"image"
	"image/color"
	"testing"
)

func TestAVX512ScalarParity(t *testing.T) {
	if !useAVX512 {
		t.Skip("CPU does not support AVX-512F/BW/VL")
	}
	origAVX2 := useAVX2
	origAVX512 := useAVX512
	defer func() {
		useAVX2 = origAVX2
		useAVX512 = origAVX512
	}()

	bg := image.NewRGBA(image.Rect(0, 0, 512, 320))
	for y := 0; y < 320; y++ {
		for x := 0; x < 512; x++ {
			off := bg.PixOffset(x, y)
			bg.Pix[off] = uint8((x*3 + y*5) & 0xFF)
			bg.Pix[off+1] = uint8((x*7 + y*2 + 41) & 0xFF)
			bg.Pix[off+2] = uint8((x*11 + y*13 + 97) & 0xFF)
			bg.Pix[off+3] = 255
		}
	}

	cases := []struct {
		name   string
		origin image.Point
		size   image.Point
		params Params
	}{
		{"clear_400x60", image.Pt(40, 40), image.Pt(400, 60), DefaultParams(true, true, color.NRGBA{}, 16)},
		{"frosted_360x220", image.Pt(32, 32), image.Pt(360, 220), DefaultParams(true, false, color.NRGBA{}, 20)},
		{"daylight_400x200", image.Pt(24, 24), image.Pt(400, 200), DefaultParams(false, false, color.NRGBA{}, 18)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useAVX2 = false
			useAVX512 = false
			engScalar := NewEngine()
			outScalar := engScalar.Render(nil, bg, tc.origin, tc.size, tc.params)

			useAVX2 = true
			useAVX512 = true
			eng512 := NewEngine()
			out512 := eng512.Render(nil, bg, tc.origin, tc.size, tc.params)

			if !bytes.Equal(outScalar.Pix, out512.Pix) {
				for i := range outScalar.Pix {
					if outScalar.Pix[i] != out512.Pix[i] {
						px := i / 4
						t.Fatalf("AVX-512 vs scalar mismatch at pixel (%d,%d) ch=%d: scalar=%d avx512=%d",
							px%tc.size.X, px/tc.size.X, i%4, outScalar.Pix[i], out512.Pix[i])
					}
				}
			}
		})
	}
}
