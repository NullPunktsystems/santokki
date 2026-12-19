// SPDX-License-Identifier: Unlicense OR MIT

package chart

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
)

func TestRingSeriesOverflowAndNaNGuards(t *testing.T) {
	s := NewRingSeries("Mach", color.NRGBA{R: 232, G: 111, B: 58, A: 255}, 4)
	s.Push(0, 1.0)
	s.Push(1, math.NaN())
	s.Push(2, math.Inf(1))
	s.Push(3, 4.0)
	s.Push(4, 2.5) // overwrites (0, 1.0)

	if s.Len() != 4 {
		t.Fatalf("Len() = %d, want 4", s.Len())
	}
	pt0, ok := s.At(0)
	if !ok || pt0.X != 1 {
		t.Fatalf("oldest sample = (%+v, %v), want X=1", pt0, ok)
	}
	b := s.ComputeBounds()
	if !b.Valid || b.MinY != 2.5 || b.MaxY != 4.0 {
		t.Fatalf("unexpected bounds ignoring NaN/Inf: %+v", b)
	}
}

func TestSparklineAndScatterPlotLayout(t *testing.T) {
	s := NewRingSeries("CL", color.NRGBA{R: 80, G: 200, B: 120, A: 255}, 32)
	for i := 0; i < 32; i++ {
		s.Push(float64(i), math.Sin(float64(i)*0.2))
	}
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(240, 64)),
	}
	sp := &Sparkline{Series: s}
	if dims := sp.Layout(gtx); dims.Size != image.Pt(240, 64) {
		t.Fatalf("unexpected sparkline dims: %v", dims.Size)
	}

	ops.Reset()
	sc := &ScatterPlot{Series: []*RingSeries{s}}
	if dims := sc.Layout(gtx); dims.Size != image.Pt(240, 64) {
		t.Fatalf("unexpected scatter dims: %v", dims.Size)
	}
}

func BenchmarkLineChart10kPoints(b *testing.B) {
	s := NewRingSeries("Telemetry", color.NRGBA{R: 232, G: 111, B: 58, A: 255}, 10000)
	for i := 0; i < 10000; i++ {
		x := float64(i) * 0.001
		s.Push(x, math.Sin(x*6.28318)+0.25*math.Cos(x*31.4))
	}
	lc := NewLineChart(s)
	lc.ShowTooltip = true
	lc.TooltipPos = image.Pt(420, 180)

	var ops op.Ops
	ops.Reserve(128*1024, 128)
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(960, 320)),
	}
	tooltip := func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}

	// Warm up backing buffers once.
	_ = lc.Layout(gtx, tooltip)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ops.Reset()
		_ = lc.Layout(gtx, tooltip)
	}
}
