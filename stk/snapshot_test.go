// SPDX-License-Identifier: Apache-2.0

package stk_test

import (
	"image"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/NullPunktsystems/santokki/stk"
)

func buildSnapshotTestProject(t *testing.T) *stk.Project {
	t.Helper()
	fsys := fstest.MapFS{
		"theme.stk": &fstest.MapFile{
			Data: []byte(`--- style
topPill: radius=20 pad=4 glass=clear
panel: radius=8 pad=10 glass=frosted
---
`),
		},
		"main.stk": &fstest.MapFile{
			Data: []byte(`--- data
modeIdx: 0
showHidden: false
showPopover: false
showModal: false
sliderVal: 50.0
toggleVal: true
inputVal: Wing
---
--- ui
<zstack>
  <viewport id="main" />

  <overlay anchor="top-left" inset-x="10" inset-y="8">
    <glass class="topPill">
      <hstack gap="4" align="center">
        <button id="btn-file" ghost on:click="menu_file">File</button>
        <button id="btn-edit" ghost on:click="menu_edit">Edit</button>
        <button id="btn-disabled" disabled on:click="noop">Disabled</button>
      </hstack>
    </glass>
  </overlay>

  <overlay anchor="top-center" inset-y="8">
    <glass class="topPill">
      <segmented bind="modeIdx" items="Design, Studio, Simulate" on:change="switch_mode" />
    </glass>
  </overlay>

  <overlay anchor="top-right" inset-x="10" inset-y="8">
    <glass class="panel" width="240">
      <vstack gap="6">
        <h1>Inspector</h1>
        <accordion title="Geometry" open="true">
          <scroll height="180">
            <vstack gap="6">
              <slider label="Span" bind="sliderVal" min="0" max="100" step="1" />
              <toggle bind="toggleVal" />
              <input bind="inputVal" />
              <hstack gap="4">
                <iconbtn icon="cursor" on:click="pick_cursor" />
                <swatch on:click="pick_color" />
              </hstack>
            </vstack>
          </scroll>
        </accordion>
        <button if="showHidden" on:click="hidden_act">Hidden</button>
      </vstack>
    </glass>
  </overlay>

  <overlay anchor="bottom-left" inset-x="0" inset-y="0">
    <glass class="panel" width="1280">
      <hstack gap="12" justify="between" align="center">
        <hstack gap="8" align="center">
          <badge accent>UAV-1</badge>
          <text>Ready</text>
        </hstack>
        <hstack gap="8" align="center">
          <button ghost on:click="cycle_units">SI</button>
          <button ghost on:click="open_hub">Hub</button>
        </hstack>
      </hstack>
    </glass>
  </overlay>

  <popover open="showPopover" x="12" y="48" width="180">
    <vstack gap="4">
      <button full-width on:click="new_doc">New Document</button>
      <button full-width on:click="save_doc">Save</button>
    </vstack>
  </popover>

  <modal open="showModal" title="Confirm Export" width="320">
    <vstack gap="8">
      <text>Export current aircraft geometry?</text>
      <button primary on:click="confirm_export">Export</button>
    </vstack>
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

func findNodeByTagAndText(snap *stk.LayoutSnapshot, tag, text string) (stk.LayoutNodeSnapshot, bool) {
	for _, n := range snap.Nodes {
		if n.Tag == tag && n.Text == text {
			return n, true
		}
	}
	return stk.LayoutNodeSnapshot{}, false
}

func findNodeByID(snap *stk.LayoutSnapshot, id string) (stk.LayoutNodeSnapshot, bool) {
	for _, n := range snap.Nodes {
		if n.ID == id {
			return n, true
		}
	}
	return stk.LayoutNodeSnapshot{}, false
}

func TestStepFrameSnapshotHierarchyAndGeometry(t *testing.T) {
	t.Parallel()

	proj := buildSnapshotTestProject(t)
	a, err := stk.NewApp(stk.AppConfig{Project: proj})
	if err != nil {
		t.Fatalf("NewApp failed: %v", err)
	}
	defer a.Close()

	snap := a.StepFrameSnapshot(1280, 720, 1.0)
	if snap == nil {
		t.Fatal("expected non-nil LayoutSnapshot")
	}
	if snap.Width != 1280 || snap.Height != 720 {
		t.Fatalf("unexpected snapshot dimensions: %dx%d", snap.Width, snap.Height)
	}
	if len(snap.Nodes) == 0 {
		t.Fatal("expected populated Nodes slice")
	}

	// Viewport at ZLayer 0, not interactive.
	vp, ok := findNodeByID(snap, "main")
	if !ok {
		t.Fatal("expected viewport node with id=main")
	}
	if vp.Tag != "viewport" || vp.ZLayer != 0 || vp.Interactive {
		t.Fatalf("unexpected viewport node: %+v", vp)
	}
	if vp.Rect != image.Rect(0, 0, 1280, 720) {
		t.Fatalf("unexpected viewport rect: %v", vp.Rect)
	}

	// Hidden nodes (if="false", closed popover/modal) must not appear.
	if _, found := findNodeByTagAndText(snap, "button", "Hidden"); found {
		t.Fatal("hidden if='showHidden' button should not be recorded")
	}
	if _, found := findNodeByTagAndText(snap, "button", "New Document"); found {
		t.Fatal("closed popover button should not be recorded")
	}
	if _, found := findNodeByTagAndText(snap, "button", "Export"); found {
		t.Fatal("closed modal button should not be recorded")
	}

	// Overlay buttons at ZLayer 1, non-overlapping, with accurate ParentRect.
	fileBtn, ok := findNodeByID(snap, "btn-file")
	if !ok {
		t.Fatal("missing btn-file")
	}
	editBtn, ok := findNodeByID(snap, "btn-edit")
	if !ok {
		t.Fatal("missing btn-edit")
	}
	disabledBtn, ok := findNodeByID(snap, "btn-disabled")
	if !ok {
		t.Fatal("missing btn-disabled")
	}
	if !fileBtn.Interactive || !editBtn.Interactive {
		t.Fatalf("expected File and Edit buttons interactive: file=%v edit=%v", fileBtn.Interactive, editBtn.Interactive)
	}
	if disabledBtn.Interactive {
		t.Fatal("disabled button must not be marked Interactive")
	}
	if fileBtn.ZLayer != 1 || editBtn.ZLayer != 1 {
		t.Fatalf("expected overlay buttons at ZLayer=1, got file=%d edit=%d", fileBtn.ZLayer, editBtn.ZLayer)
	}
	if !fileBtn.Rect.Intersect(editBtn.Rect).Empty() {
		t.Fatalf("expected non-overlapping File (%v) and Edit (%v) buttons", fileBtn.Rect, editBtn.Rect)
	}
	if fileBtn.ParentIndex < 0 || fileBtn.ParentRect.Empty() {
		t.Fatalf("expected valid parent for btn-file: idx=%d rect=%v", fileBtn.ParentIndex, fileBtn.ParentRect)
	}

	// Status bar justify="between": right-hand buttons must be shifted near the right edge.
	siBtn, ok := findNodeByTagAndText(snap, "button", "SI")
	if !ok {
		t.Fatal("missing status bar SI button")
	}
	hubBtn, ok := findNodeByTagAndText(snap, "button", "Hub")
	if !ok {
		t.Fatal("missing status bar Hub button")
	}
	if siBtn.Rect.Min.X < 900 || hubBtn.Rect.Min.X <= siBtn.Rect.Max.X {
		t.Fatalf("expected justify=between shifted status buttons on right: SI=%v Hub=%v", siBtn.Rect, hubBtn.Rect)
	}

	// Segmented items must be recorded individually and non-overlapping.
	segDesign, ok := findNodeByTagAndText(snap, "segmented-item", "Design")
	if !ok {
		t.Fatal("missing segmented-item Design")
	}
	segStudio, ok := findNodeByTagAndText(snap, "segmented-item", "Studio")
	if !ok {
		t.Fatal("missing segmented-item Studio")
	}
	if !segDesign.Interactive || !segStudio.Interactive {
		t.Fatal("segmented items must be interactive")
	}
	if !segDesign.Rect.Intersect(segStudio.Rect).Empty() {
		t.Fatalf("segmented items overlap: %v vs %v", segDesign.Rect, segStudio.Rect)
	}
	if segDesign.Rect.Min.X < 400 {
		t.Fatalf("expected top-center segmented item centered, got %v", segDesign.Rect)
	}

	// Accordion header + scroll descendants.
	accHdr, ok := findNodeByTagAndText(snap, "accordion-header", "Geometry")
	if !ok {
		t.Fatal("missing accordion-header Geometry")
	}
	if !accHdr.Interactive || accHdr.ScrollableParent {
		t.Fatalf("unexpected accordion-header: %+v", accHdr)
	}
	slider, ok := findNodeByTagAndText(snap, "slider", "Span")
	if !ok {
		t.Fatal("missing slider Span")
	}
	if !slider.ScrollableParent || !slider.Interactive {
		t.Fatalf("expected slider inside <scroll> to have ScrollableParent=true, Interactive=true: %+v", slider)
	}

	// Open popover -> ZLayer 2, open modal -> ZLayer 3.
	st := a.State()
	st["showPopover"] = true
	st["showModal"] = true
	snap2 := a.StepFrameSnapshot(1280, 720, 1.0)

	popBtn, ok := findNodeByTagAndText(snap2, "button", "New Document")
	if !ok {
		t.Fatal("expected open popover button")
	}
	if popBtn.ZLayer != 2 {
		t.Fatalf("expected popover button ZLayer=2, got %d", popBtn.ZLayer)
	}
	modalBtn, ok := findNodeByTagAndText(snap2, "button", "Export")
	if !ok {
		t.Fatal("expected open modal button")
	}
	if modalBtn.ZLayer != 3 {
		t.Fatalf("expected modal button ZLayer=3, got %d", modalBtn.ZLayer)
	}
	if !strings.Contains(modalBtn.Path, "/modal[") {
		t.Fatalf("expected modal in path, got %q", modalBtn.Path)
	}
}

func TestStepFrameSnapshotTextMeasurement(t *testing.T) {
	t.Parallel()

	fsys := fstest.MapFS{
		"main.stk": &fstest.MapFile{
			Data: []byte(`--- ui
<vstack gap="8" pad="12">
  <button id="ok-btn" on:click="a">Save</button>
  <button id="narrow-btn" width="44" on:click="b">Very Long Truncated Label</button>
  <text id="wrap-txt" width="80">This is a deliberately long paragraph that should wrap across multiple lines cleanly.</text>
</vstack>
---
`),
		},
	}
	proj, err := stk.LoadFS(fsys, ".")
	if err != nil {
		t.Fatalf("LoadFS failed: %v", err)
	}
	a, err := stk.NewApp(stk.AppConfig{Project: proj})
	if err != nil {
		t.Fatalf("NewApp failed: %v", err)
	}
	defer a.Close()

	// Font shaping intentionally enabled (do NOT call DisableFontShaping).
	snap := a.StepFrameSnapshot(640, 480, 1.0)

	okBtn, ok := findNodeByID(snap, "ok-btn")
	if !ok {
		t.Fatal("missing ok-btn")
	}
	if okBtn.MeasuredTextW <= 0 || okBtn.InnerW <= 0 {
		t.Fatalf("expected positive text metrics on ok-btn: measured=%d inner=%d", okBtn.MeasuredTextW, okBtn.InnerW)
	}
	if okBtn.MeasuredTextW > okBtn.InnerW {
		t.Fatalf("expected ok-btn text to fit: measured=%d > inner=%d", okBtn.MeasuredTextW, okBtn.InnerW)
	}

	narrowBtn, ok := findNodeByID(snap, "narrow-btn")
	if !ok {
		t.Fatal("missing narrow-btn")
	}
	if narrowBtn.MeasuredTextW <= narrowBtn.InnerW {
		t.Fatalf("expected narrow-btn truncation to be detected: measured=%d inner=%d", narrowBtn.MeasuredTextW, narrowBtn.InnerW)
	}

	wrapTxt, ok := findNodeByID(snap, "wrap-txt")
	if !ok {
		t.Fatal("missing wrap-txt")
	}
	if !wrapTxt.TextWraps {
		t.Fatalf("expected multiline paragraph to set TextWraps=true: %+v", wrapTxt)
	}
}

func TestStepFrameZeroAllocInProduction(t *testing.T) {
	proj := buildTestFacadeProject(t)
	a, err := stk.NewApp(stk.AppConfig{Project: proj})
	if err != nil {
		t.Fatalf("NewApp failed: %v", err)
	}
	defer a.Close()
	a.DisableFontShaping()

	// Exercise StepFrameSnapshot first to verify the recorder is cleanly detached afterward.
	if snap := a.StepFrameSnapshot(1280, 720, 1.0); snap == nil || len(snap.Nodes) == 0 {
		t.Fatal("expected non-empty snapshot before zero-alloc check")
	}

	// Warm up op buffers and springs.
	for i := 0; i < 8; i++ {
		a.StepFrame(1280, 720, 1.0)
	}

	allocs := testing.AllocsPerRun(50, func() {
		a.StepFrame(1280, 720, 1.0)
	})
	if allocs != 0 {
		t.Fatalf("expected 0 allocs/frame in production StepFrame, got %.2f", allocs)
	}
}

func TestStepFrameSnapshotConcurrencyRace(t *testing.T) {
	t.Parallel()

	proj := buildSnapshotTestProject(t)
	a, err := stk.NewApp(stk.AppConfig{Project: proj})
	if err != nil {
		t.Fatalf("NewApp failed: %v", err)
	}
	defer a.Close()
	a.DisableFontShaping()

	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				if (i+id)%2 == 0 {
					snap := a.StepFrameSnapshot(1280, 720, 1.0)
					if snap == nil || len(snap.Nodes) == 0 {
						t.Errorf("worker %d iter %d: empty snapshot", id, i)
						return
					}
				} else {
					a.StepFrame(1280, 720, 1.0)
				}
				_ = a.FrameCount()
				_ = a.Screen()
			}
		}(g)
	}
	wg.Wait()
}
