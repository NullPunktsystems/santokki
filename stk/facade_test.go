// SPDX-License-Identifier: Apache-2.0

package stk_test

import (
	"go/parser"
	"go/token"
	"image"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"github.com/NullPunktsystems/santokki/stk"
)

func buildTestFacadeProject(t *testing.T) *stk.Project {
	t.Helper()
	fsys := fstest.MapFS{
		"theme.stk": &fstest.MapFile{
			Data: []byte(`--- style
hud-pill: radius=20 pad=4 glass=clear
hud-panel: radius=14 pad=8 glass=frosted
---
`),
		},
		"partials/toolbar.stk": &fstest.MapFile{
			Data: []byte(`--- ui
<glass class="hud-pill">
  <hstack gap="4">
    <iconbtn icon="cursor" active="!toolMove" on:click="pickCursor" />
    <iconbtn icon="move" active="toolMove" on:click="pickMove" />
  </hstack>
</glass>
---
`),
		},
		"main.stk": &fstest.MapFile{
			Data: []byte(`--- data
modeIdx: 0
toolMove: false
modalOpen: false
---
--- ui
<zstack>
  <viewport id="main" />
  <overlay anchor="top-center" inset="12">
    <glass class="hud-pill">
      <segmented bind="modeIdx" items="Design, Studio, Sim" on:change="setMode" />
    </glass>
  </overlay>
  <overlay anchor="bottom-right" inset="16">
    <include src="partials/toolbar.stk" />
  </overlay>
  <modal open="modalOpen" title="Export Package">
    <text>Ready to export CAD package.</text>
    <button primary on:click="confirmExport">Export</button>
  </modal>
</zstack>
---
`),
		},
	}
	proj, err := stk.LoadFS(fsys, ".")
	if err != nil {
		t.Fatalf("LoadFS failed: %v", err)
	}
	return proj
}

func TestFacadeImportsOnlySTK(t *testing.T) {
	t.Parallel()

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "facade_test.go", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatalf("parse facade_test.go imports: %v", err)
	}
	for _, imp := range file.Imports {
		if stk.IsForbiddenSubpackageImport(imp.Path.Value) {
			t.Fatalf("facade_test.go must import ONLY %s, found forbidden import %s", stk.FacadeImportPath, imp.Path.Value)
		}
	}

	if stk.IsForbiddenSubpackageImport(stk.FacadeImportPath) {
		t.Fatalf("expected %s to be allowed", stk.FacadeImportPath)
	}
	for _, bad := range []string{
		"github.com/NullPunktsystems/santokki/app",
		"github.com/NullPunktsystems/santokki/layout",
		"github.com/NullPunktsystems/santokki/op",
		"github.com/NullPunktsystems/santokki/op/paint",
		"github.com/NullPunktsystems/santokki/gpu",
		"github.com/NullPunktsystems/santokki/io/pointer",
		"github.com/NullPunktsystems/santokki/liquidglass",
		"github.com/NullPunktsystems/santokki/unit",
	} {
		if !stk.IsForbiddenSubpackageImport(bad) {
			t.Fatalf("expected %s to be flagged as forbidden", bad)
		}
	}
}

func TestFacadeViewportDMABUFAndEvents(t *testing.T) {
	t.Parallel()

	proj := buildTestFacadeProject(t)
	rgbaFallback := image.NewRGBA(image.Rect(0, 0, 1280, 720))

	var (
		renderCalls  int
		lastPhysW    int
		lastPhysH    int
		lastPxPerDp  float32
		lastID       string
		dmabufGen    uint64 = 1
		frameVer     uint64 = 1
		releasedFD1  atomic.Int32
		ptrEvents    []stk.PointerEvent
		scrollEvents []stk.ScrollEvent
		keyEvents    []stk.KeyEvent
		actionEvents []stk.Event
		changeEvents []stk.Event
		closedCalled atomic.Bool
	)

	dmabuf1 := stk.DMABUFDesc{
		FD:        42,
		Width:     1280,
		Height:    720,
		Stride:    1280 * 4,
		Offset:    0,
		FourCC:    stk.DRMFormatABGR8888,
		Modifier:  stk.DRMFormatModLinear,
		SRGB:      true,
		ResizeGen: 1,
		OnRelease: func() { releasedFD1.Add(1) },
	}
	dmabuf2 := stk.DMABUFDesc{
		FD:        43,
		Width:     1280,
		Height:    720,
		Stride:    1280 * 4,
		Offset:    0,
		FourCC:    stk.DRMFormatABGR8888,
		Modifier:  stk.DRMFormatModLinear,
		SRGB:      true,
		ResizeGen: 2,
	}

	app, err := stk.NewApp(stk.AppConfig{
		Title:         "Facade Test",
		WidthDp:       1280,
		HeightDp:      720,
		Project:       proj,
		InitialScreen: "main",
		OnAction: func(a *stk.App, ev stk.Event) {
			actionEvents = append(actionEvents, ev)
		},
		OnChange: func(a *stk.App, ev stk.Event) {
			changeEvents = append(changeEvents, ev)
		},
		OnViewportRender: func(a *stk.App, id string, physW, physH int, pxPerDp float32) stk.ViewportFrame {
			renderCalls++
			lastID = id
			lastPhysW = physW
			lastPhysH = physH
			lastPxPerDp = pxPerDp
			desc := &dmabuf1
			if dmabufGen == 2 {
				desc = &dmabuf2
			}
			return stk.ViewportFrame{
				DMABUF:  desc,
				Image:   rgbaFallback,
				Version: frameVer,
			}
		},
		OnViewportPointer: func(a *stk.App, id string, ev stk.PointerEvent) {
			ptrEvents = append(ptrEvents, ev)
		},
		OnViewportScroll: func(a *stk.App, id string, ev stk.ScrollEvent) {
			scrollEvents = append(scrollEvents, ev)
		},
		OnViewportKey: func(a *stk.App, id string, ev stk.KeyEvent) {
			keyEvents = append(keyEvents, ev)
		},
		OnClose: func(a *stk.App) {
			closedCalled.Store(true)
		},
	})
	if err != nil {
		t.Fatalf("NewApp failed: %v", err)
	}
	app.DisableFontShaping()

	// Frame 1: registers DMABUF, publishes live DMABUF + RGBA backdrop to <glass>.
	app.StepFrame(1280, 720, 2.0)
	if renderCalls != 1 || lastID != "main" || lastPhysW != 1280 || lastPhysH != 720 || lastPxPerDp != 2.0 {
		t.Fatalf("unexpected render callback args: calls=%d id=%q size=%dx%d scale=%v", renderCalls, lastID, lastPhysW, lastPhysH, lastPxPerDp)
	}
	if !app.HasExternalBackdrop() {
		t.Fatalf("expected live DMABUF external backdrop to be published to <glass> nodes")
	}
	if !app.HasRGBABackdrop() {
		t.Fatalf("expected live RGBA backdrop to be published to <glass> nodes")
	}

	// Inject pointer press + drag + release, scroll, and key events into the viewport center.
	app.InjectPointer(stk.PointerEvent{
		Kind:      stk.PointerPress,
		X:         640,
		Y:         360,
		Buttons:   stk.ButtonPrimary,
		Modifiers: stk.ModShift,
	})
	app.InjectPointer(stk.PointerEvent{
		Kind:      stk.PointerDrag,
		X:         660,
		Y:         375,
		Buttons:   stk.ButtonPrimary,
		Modifiers: stk.ModShift,
	})
	app.InjectPointer(stk.PointerEvent{
		Kind: stk.PointerRelease,
		X:    660,
		Y:    375,
	})
	app.InjectScroll(stk.ScrollEvent{
		X:         640,
		Y:         360,
		DX:        0,
		DY:        -120,
		Modifiers: stk.ModCtrl,
	})
	app.InjectKey(stk.KeyEvent{
		Name:      "R",
		Modifiers: stk.ModCtrl,
		Pressed:   true,
	})

	frameVer = 2
	app.StepFrame(1280, 720, 2.0)

	if len(ptrEvents) < 3 {
		t.Fatalf("expected >= 3 pointer events (press/drag/release), got %d: %+v", len(ptrEvents), ptrEvents)
	}
	var sawDrag bool
	for _, pe := range ptrEvents {
		if pe.Kind == stk.PointerDrag {
			sawDrag = true
			if pe.DX != 20 || pe.DY != 15 {
				t.Fatalf("drag delta = (%v,%v), want (20,15)", pe.DX, pe.DY)
			}
			if !pe.Buttons.Contain(stk.ButtonPrimary) || !pe.Modifiers.Contain(stk.ModShift) {
				t.Fatalf("unexpected drag buttons/mods: %+v", pe)
			}
			if pe.PhysW != 1280 || pe.PhysH != 720 || pe.PxPerDp != 2.0 {
				t.Fatalf("unexpected viewport metrics in pointer event: %+v", pe)
			}
		}
	}
	if !sawDrag {
		t.Fatalf("missing drag event in %+v", ptrEvents)
	}
	if len(scrollEvents) != 1 || scrollEvents[0].DY != -120 || !scrollEvents[0].Modifiers.Contain(stk.ModCtrl) {
		t.Fatalf("unexpected scroll events: %+v", scrollEvents)
	}
	if len(keyEvents) != 1 || keyEvents[0].Name != "R" || !keyEvents[0].Pressed || !keyEvents[0].Modifiers.Contain(stk.ModCtrl) {
		t.Fatalf("unexpected key events: %+v", keyEvents)
	}

	// Swap to DMABUF gen 2 and verify gen 1's OnRelease fires after fence completion.
	dmabufGen = 2
	frameVer = 3
	app.StepFrame(1280, 720, 2.0)
	if releasedFD1.Load() != 1 {
		t.Fatalf("expected dmabuf1 OnRelease to fire once after resize swap, got %d", releasedFD1.Load())
	}

	// Open modal and verify state + layout render cleanly.
	app.State().Set("modalOpen", true)
	app.StepFrame(1280, 720, 2.0)

	// Click bottom-right toolbar iconbtn to verify OnAction routing.
	// Bottom-right overlay is inset 16dp (=32px at 2.0 scale) from (1280,720).
	app.State().Set("modalOpen", false)
	app.StepFrame(1280, 720, 2.0)
	app.InjectPointer(stk.PointerEvent{Kind: stk.PointerPress, X: 1215, Y: 650, Buttons: stk.ButtonPrimary})
	app.InjectPointer(stk.PointerEvent{Kind: stk.PointerRelease, X: 1215, Y: 650})
	app.StepFrame(1280, 720, 2.0)
	if len(actionEvents) == 0 {
		t.Fatalf("expected OnAction to fire when clicking toolbar <iconbtn>")
	}

	// Click top-center segmented pill ("Studio" / "Sim") to verify OnChange routing.
	// Top-center overlay is inset 12dp (=24px at 2.0 scale) from Y=0, centered around X=640.
	app.InjectPointer(stk.PointerEvent{Kind: stk.PointerPress, X: 640, Y: 55, Buttons: stk.ButtonPrimary})
	app.InjectPointer(stk.PointerEvent{Kind: stk.PointerRelease, X: 640, Y: 55})
	app.StepFrame(1280, 720, 2.0)
	if len(changeEvents) == 0 || changeEvents[0].Action != "setMode" {
		t.Fatalf("expected OnChange(setMode) when clicking <segmented>, got %+v", changeEvents)
	}

	// Verify concurrent control calls are race-free.
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			app.SetTitle("Updated Title")
			app.SetSize(1440, 900)
			app.SetLiveHUDRate(30)
			_ = app.LiveHUDRate()
			app.SetDarkTheme(false)
			app.SetDarkTheme(true)
			app.Invalidate()
			_ = app.FrameCount()
		}()
	}
	wg.Wait()

	app.Close()
	if !closedCalled.Load() {
		t.Fatalf("expected OnClose callback to fire on Close()")
	}
}

func TestFacadeZeroAllocsPerFrame(t *testing.T) {
	proj := buildTestFacadeProject(t)
	rgba := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	dmabuf := stk.DMABUFDesc{
		FD:        7,
		Width:     1280,
		Height:    720,
		Stride:    1280 * 4,
		Offset:    0,
		FourCC:    stk.DRMFormatABGR8888,
		Modifier:  stk.DRMFormatModLinear,
		SRGB:      true,
		ResizeGen: 1,
	}

	useDMABUF := false
	var ver uint64 = 1
	app, err := stk.NewApp(stk.AppConfig{
		Project:       proj,
		InitialScreen: "main",
		OnViewportRender: func(a *stk.App, id string, physW, physH int, pxPerDp float32) stk.ViewportFrame {
			if useDMABUF {
				return stk.ViewportFrame{DMABUF: &dmabuf, Version: ver}
			}
			return stk.ViewportFrame{Image: rgba, Version: ver}
		},
	})
	if err != nil {
		t.Fatalf("NewApp failed: %v", err)
	}
	app.DisableFontShaping()
	defer app.Close()

	// Warm up RGBA path.
	for range 5 {
		app.StepFrame(1280, 720, 1.0)
	}
	rgbaAllocs := testing.AllocsPerRun(50, func() {
		ver++
		app.StepFrame(1280, 720, 1.0)
	})
	if rgbaAllocs > 0 {
		t.Fatalf("RGBA steady-state StepFrame allocs = %.1f, want 0", rgbaAllocs)
	}

	// Warm up DMABUF path.
	useDMABUF = true
	for range 5 {
		app.StepFrame(1280, 720, 1.0)
	}
	dmabufAllocs := testing.AllocsPerRun(50, func() {
		ver++
		app.StepFrame(1280, 720, 1.0)
	})
	if dmabufAllocs > 0 {
		t.Fatalf("DMABUF steady-state StepFrame allocs = %.1f, want 0", dmabufAllocs)
	}
}
