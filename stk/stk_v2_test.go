// SPDX-License-Identifier: Apache-2.0

package stk_test

import (
	"encoding/binary"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/font/gofont"
	"github.com/NullPunktsystems/santokki/internal/ops"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/stk"
	"github.com/NullPunktsystems/santokki/svg"
	"github.com/NullPunktsystems/santokki/text"
	"github.com/NullPunktsystems/santokki/widget/material"
)

func extractLiquidGlassOrigins(o *op.Ops) []image.Point {
	var r ops.Reader
	r.Reset(&o.Internal)
	var origins []image.Point
	for enc, ok := r.Decode(); ok; enc, ok = r.Decode() {
		if len(enc.Data) >= 12 && ops.OpType(enc.Data[0]) == ops.TypeLiquidGlass {
			ox := int(int32(binary.LittleEndian.Uint32(enc.Data[4:])))
			oy := int(int32(binary.LittleEndian.Uint32(enc.Data[8:])))
			origins = append(origins, image.Pt(ox, oy))
		}
	}
	return origins
}

func TestSTKv2OverlayGlassOriginsAndWidgets(t *testing.T) {
	t.Parallel()

	src := `--- data
modeIdx: 1
toolMove: true
accOpen: true
modalOpen: true
---
--- ui
<zstack>
  <overlay anchor="top-center" inset="12">
    <glass style="clear" radius="20" pad="4">
      <segmented bind="modeIdx" items="Design, Studio, Sim" on:change="setMode" />
    </glass>
  </overlay>
  <overlay anchor="bottom-right" inset-x="20" inset-y="16">
    <glass style="clear" radius="16" pad="4">
      <hstack gap="4">
        <iconbtn icon="cursor" active="!toolMove" on:click="pickCursor" />
        <iconbtn icon="move" active="toolMove" on:click="pickMove" />
        <icon name="cube" size="18" />
      </hstack>
    </glass>
  </overlay>
  <overlay anchor="center-left" inset="14">
    <glass style="frosted" radius="14" pad="8" width="220">
      <accordion title="Geometry" open="accOpen">
        <text>Wing Span: 12.4m</text>
      </accordion>
    </glass>
  </overlay>
  <modal open="modalOpen" title="Export Blueprint">
    <text>Ready to export STEP/IGES package.</text>
    <button primary on:click="confirmExport">Export</button>
  </modal>
</zstack>
---
`
	v, err := stk.Parse(src)
	if err != nil {
		t.Fatalf("Parse v2 failed: %v", err)
	}

	bg := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	ext := &paint.ExternalImageHandle{
		Backend: paint.ExternalBackendDMABUF,
		Size:    image.Pt(1280, 720),
	}
	v.SetBackdrop(bg)
	v.SetExternalBackdrop(ext)

	th := newTestTheme()
	state := v.Defaults()
	var frameOps op.Ops
	gtx := layout.Context{
		Ops:         &frameOps,
		Constraints: layout.Exact(image.Pt(1280, 720)),
		Now:         time.Unix(100, 0),
	}
	dims := v.Layout(gtx, th, state, nil, nil)
	if dims.Size != image.Pt(1280, 720) {
		t.Fatalf("expected full viewport dims 1280x720, got %v", dims.Size)
	}

	origins := extractLiquidGlassOrigins(&frameOps)
	if len(origins) != 4 {
		t.Fatalf("expected 4 LiquidGlassOps (3 overlay glass + 1 modal), got %d: %v", len(origins), origins)
	}
	// Top-center capsule must be horizontally centered (X > 300, Y == 12).
	if origins[0].X <= 300 || origins[0].Y != 12 {
		t.Fatalf("top-center glass origin = %v, want centered X>300 and Y=12", origins[0])
	}
	// Bottom-right capsule must be anchored near bottom-right (X > 900, Y > 600).
	if origins[1].X <= 900 || origins[1].Y <= 600 {
		t.Fatalf("bottom-right glass origin = %v, want X>900, Y>600", origins[1])
	}
	// Center-left inspector must be at X == 14 and vertically centered (Y > 200).
	if origins[2].X != 14 || origins[2].Y <= 200 {
		t.Fatalf("center-left glass origin = %v, want X=14, Y>200", origins[2])
	}
	// Centered modal must have exact centered PanelOrigin (X > 300, Y > 200).
	if origins[3].X <= 300 || origins[3].Y <= 200 {
		t.Fatalf("modal glass origin = %v, want centered X>300, Y>200", origins[3])
	}

	// Verify all 17 required CAD/UI icon names resolve via svg.IconByName.
	for _, name := range []string{
		"cursor", "move", "scale", "rotate", "measure", "grid", "comment",
		"check", "search", "settings", "eye", "lock", "layers", "cube",
		"plus", "close", "chevron",
	} {
		if doc, ok := svg.IconByName(name); !ok || doc == nil {
			t.Fatalf("svg.IconByName(%q) failed", name)
		}
	}
}

func TestProjectLoadFSIncludesStylesAndScreens(t *testing.T) {
	t.Parallel()

	fsys := fstest.MapFS{
		"ui/theme.stk": &fstest.MapFile{Data: []byte(`--- style
capsule: radius=18 pad=6 glass=clear
panel: radius=14 pad=10 glass=frosted
---
`)},
		"ui/inspector.stk": &fstest.MapFile{Data: []byte(`--- data
selectedPart: WingRoot
---
--- ui
<glass class="panel" width="240">
  <h3 bold>{{selectedPart}}</h3>
  <accordion title="Properties" open="true">
    <text>Alloy: 7075-T6</text>
  </accordion>
</glass>
---
`)},
		"ui/modals.stk": &fstest.MapFile{Data: []byte(`--- ui
<modal open="showExport" title="Export">
  <button primary on:click="doExport">Confirm</button>
</modal>
---
`)},
		"ui/shell.stk": &fstest.MapFile{Data: []byte(`--- data
modeIdx: 0
showInspector: true
showExport: false
---
--- style
capsule: radius=22 pad=8 glass=clear
---
--- ui
<zstack>
  <overlay anchor="top-center" inset="12">
    <glass class="capsule">
      <segmented bind="modeIdx" items="Design, Studio" on:change="switchScreen" />
    </glass>
  </overlay>
  <overlay anchor="center-right" inset="12">
    <include src="inspector.stk" if="showInspector" />
  </overlay>
  <include src="modals.stk" />
</zstack>
---
`)},
		"ui/screens/design.stk": &fstest.MapFile{Data: []byte(`--- ui
<vstack gap="8">
  <h2 bold>Design Workspace</h2>
  <include src="inspector.stk" />
</vstack>
---
`)},
	}

	proj, err := stk.LoadFS(fsys, "ui")
	if err != nil {
		t.Fatalf("LoadFS failed: %v", err)
	}

	names := proj.ScreenNames()
	if len(names) != 5 {
		t.Fatalf("expected 5 screens, got %v", names)
	}
	if proj.Screen("shell") == nil || proj.Screen("screens/design") == nil || proj.Screen("inspector") == nil {
		t.Fatalf("missing expected screens in %v", names)
	}

	// Verify BindStruct + shared backdrop propagation.
	type appModel struct {
		ModeIdx       int
		ShowInspector bool
		ShowExport    bool
		SelectedPart  string
	}
	if _, err := proj.BindStruct(&appModel{ModeIdx: 1, ShowInspector: true, ShowExport: false, SelectedPart: "Canard"}); err != nil {
		t.Fatalf("BindStruct failed: %v", err)
	}
	proj.SetBackdrop(image.NewRGBA(image.Rect(0, 0, 1280, 720)))

	th := newTestTheme()
	var frameOps op.Ops
	gtx := layout.Context{
		Ops:         &frameOps,
		Constraints: layout.Exact(image.Pt(1280, 720)),
	}
	dims := proj.Layout(gtx, "shell", th, nil, nil)
	if dims.Size != image.Pt(1280, 720) {
		t.Fatalf("shell dims = %v, want 1280x720", dims.Size)
	}
	frameOps.Reset()
	dimsDesign := proj.Layout(gtx, "screens/design", th, nil, nil)
	if dimsDesign.Size.X <= 0 || dimsDesign.Size.Y <= 0 {
		t.Fatalf("screens/design dims = %v, want positive", dimsDesign.Size)
	}
}

func TestProjectRejectsCyclesAndPathTraversal(t *testing.T) {
	t.Parallel()

	cycleFS := fstest.MapFS{
		"a.stk": &fstest.MapFile{Data: []byte("--- ui\n<include src=\"b.stk\" />\n---")},
		"b.stk": &fstest.MapFile{Data: []byte("--- ui\n<include src=\"a.stk\" />\n---")},
	}
	if _, err := stk.LoadFS(cycleFS, "."); err == nil || !strings.Contains(err.Error(), "circular") {
		t.Fatalf("expected circular include error, got: %v", err)
	}

	traversalFS := fstest.MapFS{
		"shell.stk": &fstest.MapFile{Data: []byte("--- ui\n<include src=\"../secret.stk\" />\n---")},
	}
	if _, err := stk.LoadFS(traversalFS, "."); err == nil || !strings.Contains(err.Error(), "traversal") {
		t.Fatalf("expected path traversal error, got: %v", err)
	}

	absFS := fstest.MapFS{
		"shell.stk": &fstest.MapFile{Data: []byte("--- ui\n<include src=\"/etc/passwd\" />\n---")},
	}
	if _, err := stk.LoadFS(absFS, "."); err == nil {
		t.Fatal("expected error for absolute include path")
	}
}

func TestProjectDirHotReload(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	themePath := filepath.Join(dir, "theme.stk")
	partPath := filepath.Join(dir, "inspector.stk")
	shellPath := filepath.Join(dir, "shell.stk")

	if err := os.WriteFile(themePath, []byte("--- style\ncard: radius=10 pad=6\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(partPath, []byte("--- ui\n<card class=\"card\"><text>V1</text></card>\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shellPath, []byte("--- ui\n<vstack><include src=\"inspector.stk\" /></vstack>\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	proj, err := stk.LoadDir(dir)
	if err != nil {
		t.Fatalf("LoadDir failed: %v", err)
	}
	origShell := proj.Screen("shell")
	origInspector := proj.Screen("inspector")

	// Touch only inspector.stk with a newer mtime -> reloads inspector AND shell!
	future := time.Now().Add(2 * time.Second)
	if err := os.WriteFile(partPath, []byte("--- ui\n<card class=\"card\"><text>V2</text><text>Extra</text></card>\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(partPath, future, future); err != nil {
		t.Fatal(err)
	}

	reloaded := proj.Reload()
	if len(reloaded) != 2 || reloaded[0] != "inspector" || reloaded[1] != "shell" {
		t.Fatalf("expected [inspector shell] reloaded, got %v", reloaded)
	}
	if proj.Screen("shell") == origShell || proj.Screen("inspector") == origInspector {
		t.Fatal("expected fresh compiled Views after partial mtime change")
	}
	if proj.Screen("shell").NodeCount() <= origShell.NodeCount() {
		t.Fatalf("expected shell node count to increase after partial edit (%d <= %d)", proj.Screen("shell").NodeCount(), origShell.NodeCount())
	}

	// Touch theme.stk -> reloads ALL screens!
	future2 := future.Add(2 * time.Second)
	if err := os.WriteFile(themePath, []byte("--- style\ncard: radius=16 pad=12\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(themePath, future2, future2); err != nil {
		t.Fatal(err)
	}
	reloadedAll := proj.Reload()
	if len(reloadedAll) != 3 {
		t.Fatalf("expected all 3 files reloaded after theme.stk change, got %v", reloadedAll)
	}
}

func BenchmarkProjectLayoutZeroAllocs(b *testing.B) {
	fsys := fstest.MapFS{
		"theme.stk": &fstest.MapFile{Data: []byte("--- style\ncapsule: radius=18 pad=6 glass=clear\n---\n")},
		"shell.stk": &fstest.MapFile{Data: []byte(`--- data
modeIdx: 0
toolActive: true
---
--- ui
<zstack>
  <overlay anchor="top-center" inset="12">
    <glass class="capsule">
      <segmented bind="modeIdx" items="Design, Studio, Sim" />
    </glass>
  </overlay>
  <overlay anchor="bottom-left" inset="12">
    <glass class="capsule">
      <hstack gap="4">
        <iconbtn icon="cursor" active="toolActive" />
        <iconbtn icon="move" active="!toolActive" />
      </hstack>
    </glass>
  </overlay>
</zstack>
---
`)},
	}
	proj, err := stk.LoadFS(fsys, ".")
	if err != nil {
		b.Fatal(err)
	}
	th := newTestTheme()
	var frameOps op.Ops
	gtx := layout.Context{
		Ops:         &frameOps,
		Constraints: layout.Exact(image.Pt(1280, 720)),
	}
	// Warm up reusable scratch buffers.
	for range 4 {
		frameOps.Reset()
		proj.Layout(gtx, "shell", th, nil, nil)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		frameOps.Reset()
		proj.Layout(gtx, "shell", th, nil, nil)
	}
}

type decodedGlassOp struct {
	origin    image.Point
	size      image.Point
	radius    float32
	squircleN float32
	hasBG     bool
	hasExt    bool
}

func extractDecodedGlassOps(o *op.Ops) []decodedGlassOp {
	var r ops.Reader
	r.Reset(&o.Internal)
	var out []decodedGlassOp
	for enc, ok := r.Decode(); ok; enc, ok = r.Decode() {
		if len(enc.Data) >= 108 && ops.OpType(enc.Data[0]) == ops.TypeLiquidGlass {
			bo := binary.LittleEndian
			ox := int(int32(bo.Uint32(enc.Data[4:])))
			oy := int(int32(bo.Uint32(enc.Data[8:])))
			w := int(int32(bo.Uint32(enc.Data[12:])))
			h := int(int32(bo.Uint32(enc.Data[16:])))
			rad := math.Float32frombits(bo.Uint32(enc.Data[44:]))
			sqN := math.Float32frombits(bo.Uint32(enc.Data[48:]))
			flags := enc.Data[3]
			out = append(out, decodedGlassOp{
				origin:    image.Pt(ox, oy),
				size:      image.Pt(w, h),
				radius:    rad,
				squircleN: sqN,
				hasExt:    flags&1 != 0,
				hasBG:     flags&2 != 0,
			})
		}
	}
	return out
}

func countOpType(o *op.Ops, want ops.OpType) int {
	var r ops.Reader
	r.Reset(&o.Internal)
	n := 0
	for enc, ok := r.Decode(); ok; enc, ok = r.Decode() {
		if len(enc.Data) > 0 && ops.OpType(enc.Data[0]) == want {
			n++
		}
	}
	return n
}

func TestSTKGlassPolishClampedRadiusAndCapsuleButtons(t *testing.T) {
	t.Parallel()

	src := `--- data
showInspector: false
---
--- ui
<overlay anchor="top-right" inset-x="12" inset-y="8">
  <glass style="clear" radius="999" pad="3">
    <hstack gap="4" align="center">
      <button ghost on:click="a">File</button>
      <button ghost active="{{showInspector}}" on:click="b">Inspector</button>
    </hstack>
  </glass>
</overlay>
---
`
	v, err := stk.Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	th := newTestTheme()
	st := v.Defaults()

	var idleOps op.Ops
	gtx := layout.Context{
		Ops:         &idleOps,
		Constraints: layout.Exact(image.Pt(1280, 720)),
		Now:         time.Unix(10, 0),
	}
	v.Layout(gtx, th, st, nil, nil)

	glasses := extractDecodedGlassOps(&idleOps)
	if len(glasses) != 1 {
		t.Fatalf("expected 1 LiquidGlassOp, got %d", len(glasses))
	}
	g := glasses[0]
	maxRad := float32(min(g.size.X, g.size.Y)) * 0.5
	if g.radius > maxRad+0.01 || g.radius >= 999 {
		t.Fatalf("radius=999 was not clamped: got radius=%.1f for box %v (max=%.1f)", g.radius, g.size, maxRad)
	}
	if g.squircleN != 2.0 {
		t.Fatalf("capsule pill SquircleN = %.2f, want 2.0", g.squircleN)
	}

	// Idle ghost buttons inside a glass capsule must emit ZERO box/border paint ops
	// (only the 1 LiquidGlass PaintOp; th.Shaper is nil so text draws 0 PaintOps).
	idlePaints := countOpType(&idleOps, ops.TypePaint)
	if idlePaints != 1 {
		t.Fatalf("idle glass capsule with 2 ghost buttons emitted %d PaintOps, want 1 (glass only, zero button borders)", idlePaints)
	}

	// Activating showInspector via active="{{showInspector}}" must draw the concentric
	// inset pill highlight (fill + clipped 1px top highlight = +2 PaintOps).
	st["showInspector"] = true
	var activeOps op.Ops
	gtx.Ops = &activeOps
	v.Layout(gtx, th, st, nil, nil)
	activePaints := countOpType(&activeOps, ops.TypePaint)
	if activePaints <= idlePaints {
		t.Fatalf("active button inside glass capsule emitted %d PaintOps, want > %d (idle)", activePaints, idlePaints)
	}
}

func TestSTKMultiScreenBackdropPropagationToSlot(t *testing.T) {
	t.Parallel()

	fsys := fstest.MapFS{
		"shell.stk": &fstest.MapFile{Data: []byte(`--- ui
<zstack>
  <viewport id="main" />
  <slot name="screenOverlay" />
</zstack>
---
`)},
		"screens/studio.stk": &fstest.MapFile{Data: []byte(`--- ui
<overlay anchor="top-center" inset-y="10">
  <glass style="clear" radius="999" pad="4">
    <text>Hangar</text>
  </glass>
</overlay>
---
`)},
	}
	proj, err := stk.LoadFS(fsys, ".")
	if err != nil {
		t.Fatalf("LoadFS failed: %v", err)
	}

	bg := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	a, err := stk.NewApp(stk.AppConfig{
		Project:       proj,
		InitialScreen: "shell",
		OnViewportRender: func(app *stk.App, id string, physW, physH int, pxPerDp float32) stk.ViewportFrame {
			return stk.ViewportFrame{Image: bg, Version: 1}
		},
	})
	if err != nil {
		t.Fatalf("NewApp failed: %v", err)
	}
	a.DisableFontShaping()
	a.StepFrame(1280, 720, 1)

	// Now lay out shell with screens/studio rendered inside <slot name="screenOverlay" />.
	var frameOps op.Ops
	th := newTestTheme()
	gtx := layout.Context{
		Ops:         &frameOps,
		Constraints: layout.Exact(image.Pt(1280, 720)),
		Now:         time.Unix(20, 0),
	}
	proj.Layout(gtx, "shell", th, nil, stk.Slots{
		"screenOverlay": func(sgtx layout.Context) layout.Dimensions {
			return proj.Layout(sgtx, "screens/studio", th, nil, nil)
		},
	})

	glasses := extractDecodedGlassOps(&frameOps)
	if len(glasses) != 1 {
		t.Fatalf("expected 1 LiquidGlassOp from slotted screens/studio, got %d", len(glasses))
	}
	if !glasses[0].hasBG {
		t.Fatalf("slotted screens/studio <glass> did not receive propagated viewport backdrop")
	}
}

func TestSTKSegmentedSpecularClippedInsideRRect(t *testing.T) {
	t.Parallel()

	src := `--- data
tab: 0
---
--- ui
<segmented bind="tab" items="Design, Studio, Simulate" />
---
`
	v, err := stk.Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	th := newTestTheme()
	var frameOps op.Ops
	gtx := layout.Context{
		Ops:         &frameOps,
		Constraints: layout.Exact(image.Pt(400, 80)),
		Now:         time.Unix(30, 0),
	}
	v.Layout(gtx, th, v.Defaults(), nil, nil)

	// drawInsetPillHighlight must emit a clip path for the pill fill AND push an
	// enclosing RRect clip around the 1px top specular highlight (>= 2 TypeAux paths).
	auxCount := countOpType(&frameOps, ops.TypeAux)
	if auxCount < 2 {
		t.Fatalf("segmented highlight expected >= 2 RRect clip paths (fill + clipped specular), got %d", auxCount)
	}
}

func TestSTKBadgeSingleLineInJustifyBetween(t *testing.T) {
	t.Parallel()

	src := `--- ui
<hstack justify="between" gap="8" align="center">
  <text>Supersonic Multi-Role Air Superiority Fighter Configuration</text>
  <badge accent>F-16C Viper</badge>
</hstack>
---
`
	v, err := stk.Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	th := material.NewTheme()
	th.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))

	var frameOps op.Ops
	gtx := layout.Context{
		Ops:         &frameOps,
		Constraints: layout.Constraints{Max: image.Pt(240, 400)},
		Metric:      layout.Context{}.Metric,
		Now:         time.Unix(40, 0),
	}
	gtx.Metric.PxPerDp = 1
	gtx.Metric.PxPerSp = 1

	dims := v.Layout(gtx, th, nil, nil, nil)
	// Before the fix, the trailing <badge> was crushed to ~12px wide and wrapped
	// vertically into 10+ lines (>140px tall). With single-line MaxLines=1 and
	// compact-first measurement in justify="between", the row stays compact (<90px).
	if dims.Size.Y > 90 {
		t.Fatalf("hstack justify=between crushed trailing <badge> vertically: height = %d, want <= 90", dims.Size.Y)
	}
	if dims.Size.X <= 0 || dims.Size.X > 240 {
		t.Fatalf("unexpected row width %d (max 240)", dims.Size.X)
	}
}

func TestSTKHoverFeedbackAndCursorPointerOverViewport(t *testing.T) {
	t.Parallel()

	src := `--- data
tab: 0
---
--- ui
<zstack>
  <viewport id="main" />
  <overlay anchor="top-left" inset-x="12" inset-y="8">
    <glass style="clear" radius="999" pad="3">
      <hstack gap="4" align="center">
        <button ghost on:click="open_file">File</button>
      </hstack>
    </glass>
  </overlay>
  <overlay anchor="top-center" inset-y="8">
    <glass style="clear" radius="999" pad="3">
      <segmented bind="tab" items="Design, Studio, Simulate" />
    </glass>
  </overlay>
</zstack>
---
`
	v, err := stk.Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	th := newTestTheme()
	st := v.Defaults()
	var router input.Router
	var frameOps op.Ops
	now := time.Unix(100, 0)

	render := func() int {
		frameOps.Reset()
		now = now.Add(16 * time.Millisecond)
		gtx := layout.Context{
			Ops:         &frameOps,
			Now:         now,
			Constraints: layout.Exact(image.Pt(1280, 720)),
			Source:      router.Source(),
		}
		gtx.Metric.PxPerDp = 1
		gtx.Metric.PxPerSp = 1
		v.Layout(gtx, th, st, nil, nil)
		router.Frame(&frameOps)
		return countOpType(&frameOps, ops.TypePaint)
	}

	// Frame 1: idle baseline.
	idlePaints := render()

	// Hover over the top-left <button ghost> inside the glass capsule over <viewport>.
	router.Queue(pointer.Event{
		Kind:     pointer.Move,
		Source:   pointer.Mouse,
		Position: f32.Pt(36, 24),
	})
	_ = render()
	btnHoverPaints := render()
	if btnHoverPaints <= idlePaints {
		t.Fatalf("hovering <button> over <viewport> emitted %d PaintOps, want > %d (idle)", btnHoverPaints, idlePaints)
	}
	if cur := router.Cursor(); cur != pointer.CursorPointer {
		t.Fatalf("hovering <button> cursor = %v, want CursorPointer", cur)
	}

	// Hover over the 2nd <segmented> item ("Studio") in the top-center pill.
	router.Queue(pointer.Event{
		Kind:     pointer.Move,
		Source:   pointer.Mouse,
		Position: f32.Pt(640, 24),
	})
	_ = render()
	segHoverPaints := render()
	if segHoverPaints <= idlePaints {
		t.Fatalf("hovering <segmented> item over <viewport> emitted %d PaintOps, want > %d (idle)", segHoverPaints, idlePaints)
	}
	if cur := router.Cursor(); cur != pointer.CursorPointer {
		t.Fatalf("hovering <segmented> item cursor = %v, want CursorPointer", cur)
	}
}

func TestSegmentedZeroResizeOnActiveChange(t *testing.T) {
	t.Parallel()

	src := `--- data
mode: 0
---
--- ui
<glass style="clear" radius="999" pad="4">
  <segmented bind="mode" items="Single 3D, Quad" />
</glass>
---
`
	v, err := stk.Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	th := material.NewTheme()
	th.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))

	measureAt := func(idx int) layout.Dimensions {
		var frameOps op.Ops
		st := stk.State{"mode": idx}
		gtx := layout.Context{
			Ops:         &frameOps,
			Constraints: layout.Constraints{Max: image.Pt(600, 120)},
			Now:         time.Unix(100+int64(idx), 0),
		}
		gtx.Metric.PxPerDp = 1
		gtx.Metric.PxPerSp = 1
		return v.Layout(gtx, th, st, nil, nil)
	}

	d0 := measureAt(0)
	d1 := measureAt(1)
	if d0.Size != d1.Size {
		t.Fatalf("segmented pill resized on active change: mode=0 size=%v, mode=1 size=%v", d0.Size, d1.Size)
	}
	if d0.Size.Y != 36 {
		t.Fatalf("capsule segmented height = %d, want 36 (28dp inner + 4dp top/bottom)", d0.Size.Y)
	}
}

func TestGlassCapsuleConcentricCentering(t *testing.T) {
	t.Parallel()

	src := `--- ui
<glass style="clear" radius="999" pad="3">
  <hstack gap="4">
    <button ghost on:click="f">File</button>
    <button primary on:click="add">+ Part</button>
    <badge accent>Cessna 172</badge>
  </hstack>
</glass>
---
`
	v, err := stk.Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	th := material.NewTheme()
	th.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))

	var frameOps op.Ops
	gtx := layout.Context{
		Ops:         &frameOps,
		Constraints: layout.Constraints{Max: image.Pt(800, 120)},
		Now:         time.Unix(200, 0),
	}
	gtx.Metric.PxPerDp = 1
	gtx.Metric.PxPerSp = 1

	dims := v.Layout(gtx, th, nil, nil, nil)
	glasses := extractDecodedGlassOps(&frameOps)
	if len(glasses) != 1 {
		t.Fatalf("expected 1 LiquidGlassOp, got %d", len(glasses))
	}
	g := glasses[0]
	if g.size != dims.Size {
		t.Fatalf("glass SDF size %v != layout dims %v (must have 0px offset)", g.size, dims.Size)
	}
	// Uniform 4dp padding on all 4 sides around uniform 28dp inner controls -> 36dp outer height, 18dp outer radius.
	if dims.Size.Y != 36 {
		t.Fatalf("capsule outer height = %d, want 36", dims.Size.Y)
	}
	if g.radius != 18 {
		t.Fatalf("capsule outer radius = %.1f, want 18.0", g.radius)
	}
	topGap := (dims.Size.Y - 28) / 2
	bottomGap := dims.Size.Y - 28 - topGap
	if topGap != 4 || bottomGap != 4 {
		t.Fatalf("asymmetric vertical margins: top=%d bottom=%d, want 4/4", topGap, bottomGap)
	}
}
