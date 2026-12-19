// SPDX-License-Identifier: Unlicense OR MIT

package f32_test

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/santokki/f32"
)

func TestAffineShearWithOffset(t *testing.T) {
	// Translating by (10, 0) then shearing Y by 45 degrees (tan = 1) must map
	// origin (0,0) -> (10, 10), i.e. oy = ox*tan(ry) + oy = 10*1 + 0 = 10.
	// Previously f32.Affine2D.shear computed a.f*ty + a.f (= 0), losing ox*ty!
	a := f32.AffineId().Offset(f32.Pt(10, 0)).Shear(f32.Point{}, 0, math.Pi/4)
	got := a.Transform(f32.Pt(0, 0))
	if math.Abs(float64(got.X-10)) > 1e-4 || math.Abs(float64(got.Y-10)) > 1e-4 {
		t.Fatalf("Shear(Offset(10,0), 0, pi/4).Transform(0,0) = %v, want (10, 10)", got)
	}
}

func TestAffineInvertSingularAndNaN(t *testing.T) {
	cases := []struct {
		name string
		a    f32.Affine2D
	}{
		{"zero_scale", f32.NewAffine2D(0, 0, 5, 0, 0, 7)},
		{"singular_rows", f32.NewAffine2D(2, 4, 1, 1, 2, 3)},
		{"nan_offset", f32.AffineId().Offset(f32.Pt(float32(math.NaN()), 0))},
		{"inf_scale", f32.NewAffine2D(float32(math.Inf(1)), 0, 0, 0, 1, 0)},
	}
	for _, tc := range cases {
		inv := tc.a.Invert()
		sx, hx, ox, hy, sy, oy := inv.Elems()
		for _, v := range []float32{sx, hx, ox, hy, sy, oy} {
			if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
				t.Errorf("%s: Invert() produced non-finite element %v in %v", tc.name, v, inv)
			}
		}
		if inv != f32.AffineId() {
			t.Errorf("%s: Invert() = %v, want identity", tc.name, inv)
		}
	}
}
