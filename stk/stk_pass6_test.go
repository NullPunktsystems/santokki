// SPDX-License-Identifier: Apache-2.0

package stk_test

import (
	"image"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/stk"
)

func TestParseXMLEntities(t *testing.T) {
	t.Parallel()

	src := `--- ui
<modal open="true" title="Hardware &amp; Systems Catalog">
  <text>Use &lt;Shift&gt; + Drag &amp; &quot;Quotes&quot;</text>
  <button primary on:click="save_quit">Save &amp; Quit</button>
</modal>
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
		Constraints: layout.Exact(image.Pt(1280, 720)),
		Now:         time.Unix(10, 0),
	}
	dims := v.Layout(gtx, th, nil, nil, nil)
	if dims.Size != image.Pt(1280, 720) {
		t.Fatalf("modal dims = %v, want 1280x720", dims.Size)
	}
	btnView, err := stk.Parse(`<button on:click="ok">Save &amp; Quit &lt;1&gt;</button>`)
	if err != nil {
		t.Fatalf("Parse button failed: %v", err)
	}
	var bOps op.Ops
	bgtx := layout.Context{
		Ops:         &bOps,
		Constraints: layout.Constraints{Max: image.Pt(400, 100)},
	}
	bDims := btnView.Layout(bgtx, th, nil, nil, nil)
	plainView, _ := stk.Parse(`<button on:click="ok">Save & Quit (1)</button>`)
	var pOps op.Ops
	bgtx.Ops = &pOps
	pDims := plainView.Layout(bgtx, th, nil, nil, nil)
	if bDims.Size.X != pDims.Size.X {
		t.Fatalf("XML entities were not decoded: decoded button width=%d, expected 15-char width=%d", bDims.Size.X, pDims.Size.X)
	}
}

func TestModalClosesOnEscapeKey(t *testing.T) {
	t.Parallel()

	src := `--- data
showModal: true
---
--- ui
<modal open="showModal" title="Confirm Quit" onclose="modal_closed">
  <text>Unsaved changes will be lost.</text>
</modal>
---
`
	v, err := stk.Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	th := newTestTheme()
	st := v.Defaults()
	closedCount := 0
	actions := stk.Actions{
		"modal_closed": func(ev stk.Event) { closedCount++ },
	}
	var router input.Router
	var frameOps op.Ops
	now := time.Unix(50, 0)

	step := func() {
		frameOps.Reset()
		now = now.Add(16 * time.Millisecond)
		gtx := layout.Context{
			Ops:         &frameOps,
			Now:         now,
			Constraints: layout.Exact(image.Pt(1280, 720)),
			Source:      router.Source(),
		}
		v.Layout(gtx, th, st, actions, nil)
		router.Frame(&frameOps)
	}

	step()
	if !st.Bool("showModal") {
		t.Fatal("modal should remain open before Escape")
	}

	router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	step()
	if st.Bool("showModal") {
		t.Fatal("modal must close immediately on Escape key")
	}
	if closedCount != 1 {
		t.Fatalf("onclose callback count = %d, want 1", closedCount)
	}
}

func TestModalDeadCenterInViewport(t *testing.T) {
	t.Parallel()

	src := `--- ui
<zstack>
  <modal open="true" width="360" title="Hardware &amp; Systems Catalog">
    <text>Select a subsystem.</text>
  </modal>
  <overlay align="center">
    <glass width="360" radius="16" pad="12">
      <text>Centered Overlay</text>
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
	var frameOps op.Ops
	gtx := layout.Context{
		Ops:         &frameOps,
		Constraints: layout.Exact(image.Pt(1280, 720)),
		Now:         time.Unix(60, 0),
	}
	gtx.Metric.PxPerDp = 1
	gtx.Metric.PxPerSp = 1
	v.Layout(gtx, th, nil, nil, nil)

	glasses := extractDecodedGlassOps(&frameOps)
	if len(glasses) != 2 {
		t.Fatalf("expected 2 LiquidGlassOps (modal + overlay align=center), got %d", len(glasses))
	}
	for i, g := range glasses {
		wantX := (1280 - g.size.X) / 2
		wantY := (720 - g.size.Y) / 2
		if g.origin.X != wantX || g.origin.Y != wantY {
			t.Fatalf("glass[%d] origin = %v (size=%v), want dead-center (%d, %d)", i, g.origin, g.size, wantX, wantY)
		}
	}
}

func TestPopoverAndViewportCADInteractions(t *testing.T) {
	t.Parallel()

	src := `--- data
showCtx: true
ctxX: 1250
ctxY: 700
---
--- ui
<zstack>
  <viewport id="main" />
  <popover open="showCtx" x="{{ctxX}}" y="{{ctxY}}" width="200" onclose="close_ctx">
    <button class="treeRow" fullwidth on:click="fit">Fit Aircraft</button>
    <button class="treeRow" fullwidth on:click="reset">Reset Camera</button>
  </popover>
</zstack>
---
`
	v, err := stk.Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	var gotPan, gotOrbit, gotRightClick, gotGlobalKey bool
	a, err := stk.NewApp(stk.AppConfig{
		View: v,
		OnViewportPointer: func(app *stk.App, id string, ev stk.PointerEvent) {
			if ev.Action == stk.CADPan {
				gotPan = true
			}
			if ev.Action == stk.CADOrbit {
				gotOrbit = true
			}
			if ev.Kind == stk.PointerSecondaryClick {
				gotRightClick = true
			}
		},
		OnKey: func(app *stk.App, ev stk.KeyEvent) {
			if ev.Pressed && ev.Name == "F" {
				gotGlobalKey = true
			}
		},
	})
	if err != nil {
		t.Fatalf("NewApp failed: %v", err)
	}
	a.DisableFontShaping()
	a.StepFrame(1280, 720, 1)

	// Escape closes popover first.
	a.InjectKey(stk.KeyEvent{Name: string(key.NameEscape), Pressed: true})
	a.StepFrame(1280, 720, 1)
	if a.State().Bool("showCtx") {
		t.Fatal("popover must close on Escape key")
	}

	// Shift + Primary drag => CADPan.
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerPress, X: 400, Y: 300, Buttons: stk.ButtonPrimary, Modifiers: stk.ModShift})
	a.StepFrame(1280, 720, 1)
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerDrag, X: 430, Y: 320, Buttons: stk.ButtonPrimary, Modifiers: stk.ModShift})
	a.StepFrame(1280, 720, 1)
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerRelease, X: 430, Y: 320})
	a.StepFrame(1280, 720, 1)
	if !gotPan {
		t.Fatal("expected CADPan on Shift+Primary drag")
	}

	// Primary drag without Shift => CADOrbit.
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerPress, X: 400, Y: 300, Buttons: stk.ButtonPrimary})
	a.StepFrame(1280, 720, 1)
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerDrag, X: 440, Y: 310, Buttons: stk.ButtonPrimary})
	a.StepFrame(1280, 720, 1)
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerRelease, X: 440, Y: 310})
	a.StepFrame(1280, 720, 1)
	if !gotOrbit {
		t.Fatal("expected CADOrbit on Primary drag")
	}

	// Secondary click (<= 4px move) => PointerSecondaryClick.
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerPress, X: 500, Y: 350, Buttons: stk.ButtonSecondary})
	a.StepFrame(1280, 720, 1)
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerRelease, X: 501, Y: 351})
	a.StepFrame(1280, 720, 1)
	if !gotRightClick {
		t.Fatal("expected PointerSecondaryClick on right-click without drag")
	}

	// Global key event ('F').
	a.InjectKey(stk.KeyEvent{Name: "F", Pressed: true})
	a.StepFrame(1280, 720, 1)
	if !gotGlobalKey {
		t.Fatal("expected AppConfig.OnKey to receive global key event")
	}
}
