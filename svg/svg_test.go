// SPDX-License-Identifier: Apache-2.0

package svg

import (
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
)

func evalCubic(p0, p1, p2, p3 f32.Point, t float64) (float64, float64) {
	u := 1 - t
	u2 := u * u
	t2 := t * t
	b0 := u2 * u
	b1 := 3 * u2 * t
	b2 := 3 * u * t2
	b3 := t2 * t
	x := b0*float64(p0.X) + b1*float64(p1.X) + b2*float64(p2.X) + b3*float64(p3.X)
	y := b0*float64(p0.Y) + b1*float64(p1.Y) + b2*float64(p2.Y) + b3*float64(p3.Y)
	return x, y
}

func TestPathAllCommands(t *testing.T) {
	d := "M 10 20 30 40 l 5 -5 H 50 h -10 V 60 v -10 " +
		"C 45 55 55 65 60 70 c 5 5 10 0 15 5 " +
		"S 85 80 90 85 s 5 10 10 5 " +
		"Q 105 95 110 100 q 5 5 10 0 " +
		"T 130 110 t 10 10 " +
		"A 20 10 30 01 160 120 a 15 15 0 10 10 10 Z"
	cp, err := CompilePath(d)
	if err != nil {
		t.Fatalf("CompilePath failed: %v", err)
	}
	if !cp.HasSegments() {
		t.Fatal("expected compiled path to have segments")
	}
	if cp.Bounds().Empty() {
		t.Fatalf("expected non-empty bounds, got %+v", cp.Bounds())
	}

	var ops op.Ops
	cp.DrawFill(&ops, color.NRGBA{R: 255, G: 128, B: 64, A: 255})
	cp.DrawStroke(&ops, color.NRGBA{R: 16, G: 32, B: 48, A: 255}, 2.0)
	_ = cp.Build(&ops, f32.AffineId().Scale(f32.Point{}, f32.Pt(2, 2)))
}

func TestPathCompactGrammarAndReflection(t *testing.T) {
	// Compact numbers: negative signs, leading decimals, scientific notation, compact arc flags.
	d := "M10-20L.5.5 1e1-1e1C1,2,3,4,5,6S7,8,9,10Q11,12,13,14T15,16A25,25 0 0150,25z"
	cp, err := CompilePath(d)
	if err != nil {
		t.Fatalf("CompilePath compact grammar failed: %v", err)
	}
	segs := cp.Segments()
	if len(segs) < 7 {
		t.Fatalf("expected >=7 segments, got %d", len(segs))
	}
	// Verify smooth cubic S reflected ctrl1 = 2*(5,6) - (3,4) = (7,8).
	var foundSmoothCube bool
	for _, s := range segs {
		if s.Kind == SegCubeTo && s.P2 == f32.Pt(9, 10) {
			if s.P0 != f32.Pt(7, 8) {
				t.Fatalf("smooth cubic reflection mismatch: got %v want (7,8)", s.P0)
			}
			foundSmoothCube = true
		}
	}
	if !foundSmoothCube {
		t.Fatal("missing expected smooth cubic segment")
	}
}

func TestEllipticalArcMath(t *testing.T) {
	// Unit circle centered at (0,0), radius 100: from (100,0) to (0,100) quarter arc.
	cp, err := CompilePath("M 100 0 A 100 100 0 0 1 0 100")
	if err != nil {
		t.Fatalf("arc compile failed: %v", err)
	}
	segs := cp.Segments()
	if len(segs) != 2 || segs[1].Kind != SegCubeTo {
		t.Fatalf("expected 1 MoveTo + 1 CubeTo for 90deg arc, got %d segments", len(segs))
	}
	p0 := segs[0].P0
	s := segs[1]
	for i := 0; i <= 10; i++ {
		u := float64(i) / 10.0
		x, y := evalCubic(p0, s.P0, s.P1, s.P2, u)
		r := math.Hypot(x, y)
		if math.Abs(r-100.0) > 0.05 {
			t.Fatalf("t=%.1f point (%.3f,%.3f) radius=%.4f, want 100±0.05", u, x, y, r)
		}
	}

	// Large-arc 270-degree sweep should produce 3 cubic segments and stay on radius 100.
	cpLarge, err := CompilePath("M 100 0 A 100 100 0 1 0 0 100")
	if err != nil {
		t.Fatalf("large arc compile failed: %v", err)
	}
	segsL := cpLarge.Segments()
	if len(segsL) != 4 {
		t.Fatalf("expected 1 MoveTo + 3 CubeTo for 270deg arc, got %d", len(segsL))
	}
	cur := segsL[0].P0
	for _, seg := range segsL[1:] {
		for i := 0; i <= 8; i++ {
			x, y := evalCubic(cur, seg.P0, seg.P1, seg.P2, float64(i)/8.0)
			if r := math.Hypot(x, y); math.Abs(r-100.0) > 0.05 {
				t.Fatalf("large arc radius drift: %.4f", r)
			}
		}
		cur = seg.P2
	}

	// Rotated ellipse (rx=60, ry=30, rot=45 deg) and undersized radius auto-scaling.
	cpRot, err := CompilePath("M 0 0 A 10 5 45 0 1 100 0")
	if err != nil {
		t.Fatalf("scaled rotated arc failed: %v", err)
	}
	last := cpRot.Segments()[len(cpRot.Segments())-1]
	if last.Kind != SegCubeTo || math.Abs(float64(last.P2.X-100)) > 1e-3 || math.Abs(float64(last.P2.Y)) > 1e-3 {
		t.Fatalf("scaled rotated arc endpoint mismatch: %+v", last)
	}

	// Degenerate zero-radius arc falls back to straight line.
	cpDeg, err := CompilePath("M 0 0 A 0 50 0 0 1 40 30")
	if err != nil {
		t.Fatalf("degenerate arc failed: %v", err)
	}
	if len(cpDeg.Segments()) != 2 || cpDeg.Segments()[1].Kind != SegLineTo || cpDeg.Segments()[1].P0 != f32.Pt(40, 30) {
		t.Fatalf("expected LineTo(40,30) for zero-radius arc, got %+v", cpDeg.Segments())
	}
}

func TestDocumentPrimitivesAndStyling(t *testing.T) {
	src := `<svg viewBox="0 0 100 100" xmlns="http://www.w3.org/2000/svg">
		<defs><path d="M 0 0 L 99 99"/></defs>
		<g fill="#ff0000" opacity="0.5" transform="translate(10, 5)">
			<rect x="0" y="0" width="20" height="10" rx="2"/>
			<circle cx="50" cy="50" r="15" fill="rgb(0, 128, 255)" stroke="#fff" stroke-width="2"/>
			<ellipse cx="20" cy="60" rx="8" ry="4" style="fill:#0f0;opacity:0.5"/>
			<line x1="0" y1="0" x2="10" y2="10" stroke="currentColor" stroke-width="1.5"/>
			<polyline points="0,0 10,5 20,0" fill="none" stroke="rgba(255,255,0,0.5)"/>
			<polygon points="30,30 40,30 35,40" fill="#112233cc"/>
		</g>
		<text x="50" y="90">ignored</text>
	</svg>`
	doc, err := ParseDocumentString(src)
	if err != nil {
		t.Fatalf("ParseDocumentString failed: %v", err)
	}
	if doc.ViewBox != (ViewBox{0, 0, 100, 100}) {
		t.Fatalf("unexpected viewBox: %+v", doc.ViewBox)
	}
	if len(doc.Shapes) != 6 {
		t.Fatalf("expected 6 shapes (defs/text ignored), got %d", len(doc.Shapes))
	}
	// Check rect inherited #ff0000 with opacity 0.5 -> A ~= 128.
	if !doc.Shapes[0].HasFill || doc.Shapes[0].FillColor.R != 255 || doc.Shapes[0].FillColor.A < 126 || doc.Shapes[0].FillColor.A > 129 {
		t.Fatalf("unexpected rect fill color: %+v", doc.Shapes[0].FillColor)
	}
	if !doc.Shapes[0].HasTransform {
		t.Fatal("expected inherited group transform on rect")
	}
	// Check line has currentColor stroke.
	if !doc.Shapes[3].HasStroke || !doc.Shapes[3].StrokeCurrentColor {
		t.Fatalf("expected currentColor stroke on line: %+v", doc.Shapes[3])
	}
}

func TestTransformAndDPIScaling(t *testing.T) {
	doc := MustIcon(IconCube)

	// Aspect-preserving centering for non-square target (80x40 on 24x24 viewBox).
	tr := doc.FitTransform(f32.Pt(80, 40))
	topLeft := tr.Transform(f32.Pt(0, 0))
	botRight := tr.Transform(f32.Pt(24, 24))
	if math.Abs(float64(topLeft.X-20)) > 1e-3 || math.Abs(float64(topLeft.Y-0)) > 1e-3 {
		t.Fatalf("expected centered topLeft (20,0), got %v", topLeft)
	}
	if math.Abs(float64(botRight.X-60)) > 1e-3 || math.Abs(float64(botRight.Y-40)) > 1e-3 {
		t.Fatalf("expected centered botRight (60,40), got %v", botRight)
	}

	// Verify HiDPI scaling via layout.Context.Metric (1x, 2x, 3x).
	for _, scale := range []float32{1.0, 2.0, 3.0} {
		var ops op.Ops
		gtx := layout.Context{
			Ops: &ops,
			Metric: unit.Metric{
				PxPerDp: scale,
				PxPerSp: scale,
			},
			Constraints: layout.Constraints{
				Max: image.Pt(256, 256),
			},
		}
		dim := doc.LayoutTinted(gtx, unit.Dp(24), color.NRGBA{R: 220, G: 220, B: 220, A: 255})
		want := int(math.Round(float64(24 * scale)))
		if dim.Size != image.Pt(want, want) {
			t.Fatalf("scale=%.1f: got layout size %v, want %v", scale, dim.Size, image.Pt(want, want))
		}
	}
}

func TestBuiltinIconsAndSantokkiLogoParity(t *testing.T) {
	required := []IconID{
		IconPlay, IconPause, IconSearch, IconFolder, IconFile,
		IconChevron, IconClose, IconCheck, IconWarning, IconSettings,
		IconEye, IconLock, IconGrid, IconCube, IconLayers, IconPlus,
	}
	ids := AllIconIDs()
	if len(ids) < 16 {
		t.Fatalf("expected at least 16 built-in icons, got %d", len(ids))
	}
	var ops op.Ops
	for _, id := range required {
		ic, ok := Icon(id)
		if !ok || ic == nil {
			t.Fatalf("missing required built-in icon %q", id)
		}
		if len(ic.Shapes) == 0 {
			t.Fatalf("icon %q compiled with zero shapes", id)
		}
		ic.DrawTinted(&ops, f32.Pt(24, 24), color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	}

	// Verify native SantokkiLogo() and SantokkiMark().
	logo := SantokkiLogo()
	mark := SantokkiMark()
	if logo.ViewBox != (ViewBox{0, 0, 500, 500}) || len(logo.Shapes) != 5 {
		t.Fatalf("unexpected SantokkiLogo: viewBox=%+v shapes=%d", logo.ViewBox, len(logo.Shapes))
	}
	if mark.ViewBox != (ViewBox{0, 0, 500, 500}) || len(mark.Shapes) != 4 {
		t.Fatalf("unexpected SantokkiMark: viewBox=%+v shapes=%d", mark.ViewBox, len(mark.Shapes))
	}

	// Verify disk assets/santokki.svg parses cleanly and matches SantokkiLogo() 1:1.
	assetPath := filepath.Join("..", "assets", "santokki.svg")
	raw, err := os.ReadFile(assetPath)
	if err != nil {
		t.Fatalf("failed to read %s: %v", assetPath, err)
	}
	diskDoc, err := ParseDocument(raw)
	if err != nil {
		t.Fatalf("ParseDocument(assets/santokki.svg) failed: %v", err)
	}
	if diskDoc.ViewBox != logo.ViewBox || len(diskDoc.Shapes) != len(logo.Shapes) {
		t.Fatalf("disk santokki.svg mismatch: disk=(%+v,%d) builtin=(%+v,%d)",
			diskDoc.ViewBox, len(diskDoc.Shapes), logo.ViewBox, len(logo.Shapes))
	}
	for i := range diskDoc.Shapes {
		if len(diskDoc.Shapes[i].Path.Segments()) != len(logo.Shapes[i].Path.Segments()) {
			t.Fatalf("shape %d segment count mismatch: disk=%d builtin=%d",
				i, len(diskDoc.Shapes[i].Path.Segments()), len(logo.Shapes[i].Path.Segments()))
		}
	}
}

func TestMalformedSVGAndPathHardening(t *testing.T) {
	badPaths := []string{
		"10 20",
		"M NaN 10",
		"M 0 Inf",
		"M 0 -Inf",
		"M 0 1e309",
		"M 0 1e40",
		"M 10",
		"L 10 20 30",
		"C 1 2 3 4 5",
		"A 10 10 0 2 1 20 20",
		"A 10 10 0 0 1 20",
		"M 0 0 Q 1 2 3",
		"X 10 20",
		"M .. 10",
	}
	for _, p := range badPaths {
		if _, err := CompilePath(p); err == nil {
			t.Errorf("expected error for malformed path %q, got nil", p)
		}
	}

	deepNesting := "<svg viewBox=\"0 0 10 10\">" +
		strings.Repeat("<g>", MaxNestingDepth+5) +
		`<rect width="1" height="1"/>` +
		strings.Repeat("</g>", MaxNestingDepth+5) +
		"</svg>"

	badDocs := []string{
		"",
		"not xml at all",
		"<html><body>hi</body></html>",
		`<svg viewBox="0 0 0 10"></svg>`,
		`<svg viewBox="0 0 -5 10"></svg>`,
		`<svg viewBox="NaN 0 10 10"></svg>`,
		`<svg viewBox="0 0 10 10"><path d="M 0 NaN"/></svg>`,
		`<svg viewBox="0 0 10 10"><rect width="10" height="10" fill="#zzzzzz"/></svg>`,
		`<svg viewBox="0 0 10 10"><rect width="10" height="10" transform="rotate(10, 20)"/></svg>`,
		`<svg viewBox="0 0 10 10"><rect width="10" height="10" transform="skewEvil(10)"/></svg>`,
		`<svg viewBox="0 0 10 10"><rect width="10" height="10" transform="translate(10"/></svg>`,
		`<svg viewBox="0 0 10 10"><polygon points="1,2,3"/></svg>`,
		deepNesting,
	}
	for i, src := range badDocs {
		if _, err := ParseDocumentString(src); err == nil {
			t.Errorf("case %d: expected error for malformed SVG, got nil", i)
		}
	}

	// Benign edge cases: empty path d, zero-size shapes, negative rx/ry, opacity clamping.
	benign := `<svg viewBox="0 0 24 24">
		<path d=""/>
		<rect x="0" y="0" width="0" height="10"/>
		<circle cx="5" cy="5" r="-2"/>
		<line x1="1" y1="1" x2="1" y2="1" stroke="#000"/>
		<rect x="1" y="1" width="10" height="10" rx="-3" ry="99" opacity="2.5"/>
	</svg>`
	doc, err := ParseDocumentString(benign)
	if err != nil {
		t.Fatalf("benign edge SVG failed: %v", err)
	}
	if len(doc.Shapes) != 1 {
		t.Fatalf("expected 1 valid shape from benign edge SVG, got %d", len(doc.Shapes))
	}
}

func TestConcurrentDrawRace(t *testing.T) {
	logo := SantokkiLogo()
	icon := MustIcon(IconSettings)

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			var ops op.Ops
			ops.Reserve(16*1024, 64)
			for i := 0; i < 50; i++ {
				ops.Reset()
				logo.Draw(&ops, f32.Pt(128, 128))
				icon.DrawTinted(&ops, f32.Pt(24, 24), color.NRGBA{R: 255, G: 255, B: 255, A: 255})
				icon.DrawWithCurrentColor(&ops, f32.Pt(32, 32), color.NRGBA{R: 200, G: 100, B: 50, A: 255})
			}
		}(g)
	}
	wg.Wait()
}

func TestZeroAllocDraw(t *testing.T) {
	logo := SantokkiLogo()
	icon := MustIcon(IconCube)
	path := MustCompilePath("M 0 0 L 20 0 A 10 10 0 0 1 30 10 C 30 20 10 25 0 20 Z")

	var ops op.Ops
	ops.Reserve(32*1024, 128)
	col := color.NRGBA{R: 240, G: 240, B: 240, A: 255}
	tr := f32.AffineId().Scale(f32.Point{}, f32.Pt(2, 2))

	// Warm up op.Ops once.
	ops.Reset()
	logo.Draw(&ops, f32.Pt(128, 128))
	icon.DrawTinted(&ops, f32.Pt(24, 24), col)
	path.DrawFillTransformed(&ops, tr, col)
	path.DrawStrokeTransformed(&ops, tr, col, 2)

	if allocs := testing.AllocsPerRun(100, func() {
		ops.Reset()
		path.DrawFillTransformed(&ops, tr, col)
	}); allocs != 0 {
		t.Fatalf("CompiledPath.DrawFillTransformed allocated %.1f allocs/run, want 0", allocs)
	}

	if allocs := testing.AllocsPerRun(100, func() {
		ops.Reset()
		icon.DrawTinted(&ops, f32.Pt(24, 24), col)
	}); allocs != 0 {
		t.Fatalf("Document.DrawTinted allocated %.1f allocs/run, want 0", allocs)
	}

	if allocs := testing.AllocsPerRun(100, func() {
		ops.Reset()
		logo.Draw(&ops, f32.Pt(128, 128))
	}); allocs != 0 {
		t.Fatalf("SantokkiLogo.Draw allocated %.1f allocs/run, want 0", allocs)
	}
}

func BenchmarkCompiledPathDrawFill(b *testing.B) {
	cp := MustCompilePath("M 0 0 L 20 0 A 10 10 0 0 1 30 10 C 30 20 10 25 0 20 Z")
	var ops op.Ops
	ops.Reserve(16*1024, 64)
	col := color.NRGBA{R: 255, G: 120, B: 40, A: 255}
	tr := f32.AffineId().Scale(f32.Point{}, f32.Pt(2, 2))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ops.Reset()
		cp.DrawFillTransformed(&ops, tr, col)
	}
}

func BenchmarkIconDrawTinted(b *testing.B) {
	ic := MustIcon(IconSettings)
	var ops op.Ops
	ops.Reserve(16*1024, 64)
	col := color.NRGBA{R: 230, G: 230, B: 230, A: 255}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ops.Reset()
		ic.DrawTinted(&ops, f32.Pt(24, 24), col)
	}
}

func BenchmarkSantokkiLogoDraw(b *testing.B) {
	logo := SantokkiLogo()
	var ops op.Ops
	ops.Reserve(32*1024, 128)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ops.Reset()
		logo.Draw(&ops, f32.Pt(256, 256))
	}
}
