// SPDX-License-Identifier: Unlicense OR MIT

package widget_test

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"
)

func BenchmarkClickableLayout32(b *testing.B) {
	var r input.Router
	var o op.Ops
	o.Reserve(32*1024, 256)
	clicks := make([]widget.Clickable, 32)
	leaf := func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(120, 28)}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		o.Reset()
		gtx := layout.Context{
			Ops:         &o,
			Source:      r.Source(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(120, 28)),
		}
		for i := range clicks {
			clicks[i].Layout(gtx, leaf)
		}
		r.Frame(&o)
	}
}
