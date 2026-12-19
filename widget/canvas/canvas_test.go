// SPDX-License-Identifier: Apache-2.0

package canvas

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/liquidglass"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
)

func TestCameraCursorAnchoredZoomAndSnap(t *testing.T) {
	cam := NewCamera()
	cam.PanBy(f32.Pt(120, -40))
	cursor := f32.Pt(640, 360)
	before := cam.ScreenToWorld(cursor)

	cam.ZoomAt(cursor, 2.5)
	after := cam.ScreenToWorld(cursor)
	if math.Abs(float64(before.X-after.X)) > 1e-3 || math.Abs(float64(before.Y-after.Y)) > 1e-3 {
		t.Fatalf("cursor-anchored zoom drifted: before=%v after=%v", before, after)
	}

	// NaN safety check.
	cam.ZoomAt(f32.Pt(float32(math.NaN()), 10), float32(math.NaN()))
	if math.IsNaN(float64(cam.Zoom)) || cam.Zoom < cam.MinZoom || cam.Zoom > cam.MaxZoom {
		t.Fatalf("NaN zoom corrupted camera: %+v", cam)
	}

	cv := New()
	cv.SnapToGrid = true
	cv.GridSpacing = 32
	snapped := cv.Snap(f32.Pt(49, -17))
	if snapped != f32.Pt(64, -32) {
		t.Fatalf("Snap = %v, want (64, -32)", snapped)
	}
}

func TestRubberbandSelectAndDrag(t *testing.T) {
	cv := New()
	cv.SnapToGrid = true
	cv.GridSpacing = 16
	cv.Nodes = []Node{
		{ID: "n0", Pos: f32.Pt(100, 100), Size: f32.Pt(120, 60)},
		{ID: "n1", Pos: f32.Pt(500, 500), Size: f32.Pt(120, 60)},
	}
	cv.BeginSelect(f32.Pt(80, 80))
	selected := cv.UpdateSelect(f32.Pt(250, 200))
	cv.EndSelect()
	if selected != 1 || !cv.Nodes[0].Selected || cv.Nodes[1].Selected {
		t.Fatalf("unexpected rubberband selection: count=%d n0=%v n1=%v", selected, cv.Nodes[0].Selected, cv.Nodes[1].Selected)
	}

	cv.DragSelected(f32.Pt(32, 16))
	if cv.Nodes[0].Pos != f32.Pt(128, 112) {
		t.Fatalf("DragSelected pos = %v, want (128, 112)", cv.Nodes[0].Pos)
	}
}

func build500Nodes1000Wires() *Canvas {
	cv := New()
	cv.Nodes = make([]Node, 500)
	for i := range cv.Nodes {
		col := i % 25
		row := i / 25
		cv.Nodes[i] = Node{
			ID:            fmt.Sprintf("node.%03d", i),
			Title:         fmt.Sprintf("Stage %03d", i),
			Pos:           f32.Pt(float32(col)*220, float32(row)*120),
			Size:          f32.Pt(160, 72),
			Inputs:        []Port{{ID: "in", Offset: f32.Pt(0, 36)}},
			Outputs:       []Port{{ID: "out", Offset: f32.Pt(160, 36), IsOutput: true}},
			Selected:      i%17 == 0,
			GlassStyle:    liquidglass.StyleDarkObsidian,
			GlassBackdrop: i%5 == 0,
		}
	}
	cv.Wires = make([]Wire, 1000)
	for i := range cv.Wires {
		from := i % 499
		to := (from + 1 + (i/499)*24) % 500
		cv.Wires[i] = Wire{
			FromNode: from,
			FromPort: 0,
			ToNode:   to,
			ToPort:   0,
			Color:    color.NRGBA{R: 232, G: 111, B: 58, A: 200},
			Width:    1.5,
		}
	}
	return cv
}

func BenchmarkCanvas500Nodes1000Wires(b *testing.B) {
	cv := build500Nodes1000Wires()
	var ops op.Ops
	ops.Reserve(512*1024, 256)
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1920, 1080)),
	}
	renderNode := func(gtx layout.Context, idx int, node *Node) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}

	// Warm up ops backing buffer.
	_ = cv.Layout(gtx, renderNode)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ops.Reset()
		_ = cv.Layout(gtx, renderNode)
	}
}
