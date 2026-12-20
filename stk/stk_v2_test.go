// SPDX-License-Identifier: Apache-2.0

package stk_test

import (
	"encoding/binary"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/NullPunktsystems/santokki/internal/ops"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/stk"
	"github.com/NullPunktsystems/santokki/svg"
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
