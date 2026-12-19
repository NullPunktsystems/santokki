// SPDX-License-Identifier: Unlicense OR MIT

package liquidglass

import (
	"image"
	"math"
	"testing"
)

func TestAdaptiveParams(t *testing.T) {
	darkLow := AdaptiveParams(true, 0.0, 20)
	darkHigh := AdaptiveParams(true, 1.0, 20)
	if darkHigh.Tint.A <= darkLow.Tint.A {
		t.Fatalf("expected deeper smoked tint on bright backdrop: low=%d high=%d", darkLow.Tint.A, darkHigh.Tint.A)
	}
	if darkLow.SpecularStrength <= darkHigh.SpecularStrength {
		t.Fatalf("expected crisper specular rim on dark backdrop: low=%v high=%v", darkLow.SpecularStrength, darkHigh.SpecularStrength)
	}

	lightLow := AdaptiveParams(false, 0.0, 20)
	lightHigh := AdaptiveParams(false, 1.0, 20)
	if lightLow.Tint.A <= lightHigh.Tint.A {
		t.Fatalf("expected stronger daylight contrast tint on dark backdrop: low=%d high=%d", lightLow.Tint.A, lightHigh.Tint.A)
	}

	// NaN/Inf backdrop luminance must sanitize cleanly.
	nanP := AdaptiveParams(true, float32(math.NaN()), 16).Sanitize(image.Pt(200, 60))
	if math.IsNaN(float64(nanP.SpecularStrength)) || math.IsNaN(float64(nanP.Dispersion)) {
		t.Fatalf("AdaptiveParams(NaN) produced non-finite fields: %+v", nanP)
	}
}
