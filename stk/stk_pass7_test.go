// SPDX-License-Identifier: Apache-2.0

package stk_test

import (
	"testing"

	"github.com/NullPunktsystems/santokki/stk"
)

func TestPopoverButtonClickFiresBeforeBackdropClose(t *testing.T) {
	t.Parallel()

	src := `--- data
showCtx: true
ctxX: 200
ctxY: 160
---
--- ui
<zstack>
  <viewport id="main" />
  <popover open="showCtx" x="{{ctxX}}" y="{{ctxY}}" width="200" onclose="close_ctx">
    <button class="treeRow" fullwidth onclick="fit_aircraft">Fit Aircraft</button>
    <button class="treeRow" fullwidth on:click="reset_cam">Reset Camera</button>
  </popover>
</zstack>
---
`
	v, err := stk.Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	var events []string
	var vpClicks int
	a, err := stk.NewApp(stk.AppConfig{
		View: v,
		OnAction: func(app *stk.App, ev stk.Event) {
			events = append(events, ev.Action)
		},
		OnViewportPointer: func(app *stk.App, id string, ev stk.PointerEvent) {
			if ev.Kind == stk.PointerPrimaryClick || ev.Kind == stk.PointerPress {
				vpClicks++
			}
		},
	})
	if err != nil {
		t.Fatalf("NewApp failed: %v", err)
	}
	a.DisableFontShaping()
	// Initial layout establishes hit regions for viewport, backdrop, popover card, and buttons.
	a.StepFrame(1280, 720, 1)

	// 1. Click first button ("Fit Aircraft") inside popover at (200+50, 160+6+12) = (250, 178).
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerPress, X: 250, Y: 178, Buttons: stk.ButtonPrimary})
	a.StepFrame(1280, 720, 1)
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerRelease, X: 250, Y: 178})
	a.StepFrame(1280, 720, 1)

	if len(events) != 1 || events[0] != "fit_aircraft" {
		t.Fatalf("after clicking first popover button: events = %v, want [fit_aircraft]", events)
	}
	if !a.State().Bool("showCtx") {
		t.Fatal("clicking popover button must NOT trigger backdrop close")
	}
	if vpClicks != 0 {
		t.Fatalf("clicking popover button leaked %d pointer events to underlying <viewport>", vpClicks)
	}

	// 2. Click second button ("Reset Camera") inside popover at (250, 204).
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerPress, X: 250, Y: 204, Buttons: stk.ButtonPrimary})
	a.StepFrame(1280, 720, 1)
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerRelease, X: 250, Y: 204})
	a.StepFrame(1280, 720, 1)

	if len(events) != 2 || events[1] != "reset_cam" {
		t.Fatalf("after clicking second popover button: events = %v, want [fit_aircraft reset_cam]", events)
	}
	if vpClicks != 0 {
		t.Fatalf("clicking second popover button leaked %d pointer events to underlying <viewport>", vpClicks)
	}

	// 3. Click on popover padding edge (202, 162) — must be absorbed by popover card.
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerPress, X: 202, Y: 162, Buttons: stk.ButtonPrimary})
	a.StepFrame(1280, 720, 1)
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerRelease, X: 202, Y: 162})
	a.StepFrame(1280, 720, 1)

	if !a.State().Bool("showCtx") {
		t.Fatal("clicking inside popover card padding must NOT close popover")
	}
	if vpClicks != 0 {
		t.Fatalf("clicking popover card padding leaked %d pointer events to <viewport>", vpClicks)
	}

	// 4. Click outside popover (50, 50) — must close popover and fire onclose.
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerPress, X: 50, Y: 50, Buttons: stk.ButtonPrimary})
	a.StepFrame(1280, 720, 1)
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerRelease, X: 50, Y: 50})
	a.StepFrame(1280, 720, 1)

	if a.State().Bool("showCtx") {
		t.Fatal("clicking outside popover must close it")
	}
	if len(events) != 3 || events[2] != "close_ctx" {
		t.Fatalf("after clicking outside popover: events = %v, want [fit_aircraft reset_cam close_ctx]", events)
	}
}

func TestInteractiveSliderSwatchAndMarquee(t *testing.T) {
	t.Parallel()

	src := `--- data
wingspan: 10.0
liveryIdx: 0
boxOpen: true
boxX: 100
boxY: 80
boxW: 220
boxH: 140
---
--- ui
<zstack>
  <vstack width="240" pad="8" gap="8">
    <slider label="Wingspan" bind="wingspan" min="0" max="20" step="0.5" onchange="set_wingspan" />
    <hstack gap="8">
      <swatch color="#E86F3A" active="true" onclick="swatch_orange" />
      <swatch color="#2B6CB0" onclick="swatch_blue" />
    </hstack>
  </vstack>
  <marquee open="boxOpen" x="{{boxX}}" y="{{boxY}}" width="{{boxW}}" height="{{boxH}}" />
</zstack>
---
`
	v, err := stk.Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	var lastSlider float32
	sliderChanges := 0
	swatchClicks := []string{}
	a, err := stk.NewApp(stk.AppConfig{
		View: v,
		OnChange: func(app *stk.App, ev stk.Event) {
			if ev.Action == "set_wingspan" {
				if fv, ok := ev.Value.(float32); ok {
					lastSlider = fv
					sliderChanges++
				}
			}
		},
		OnAction: func(app *stk.App, ev stk.Event) {
			swatchClicks = append(swatchClicks, ev.Action)
		},
	})
	if err != nil {
		t.Fatalf("NewApp failed: %v", err)
	}
	a.DisableFontShaping()
	a.StepFrame(800, 600, 1)

	// Slider track sits below pad(8) + labelH(~18) => y ~ 36.
	// Width inside vstack pad=8 is 224 (x from 8 to 232). Click near right end (x=210, y=36).
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerPress, X: 210, Y: 36, Buttons: stk.ButtonPrimary})
	a.StepFrame(800, 600, 1)
	// Drag back near left (x=40, y=36).
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerDrag, X: 40, Y: 36, Buttons: stk.ButtonPrimary})
	a.StepFrame(800, 600, 1)
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerRelease, X: 40, Y: 36})
	a.StepFrame(800, 600, 1)

	if sliderChanges < 2 {
		t.Fatalf("expected >= 2 slider change events (press + drag), got %d (last=%v)", sliderChanges, lastSlider)
	}
	if lastSlider >= 10.0 || lastSlider < 0 {
		t.Fatalf("expected dragged slider value < 10.0, got %v", lastSlider)
	}
	if got := a.State().Float("wingspan"); got != lastSlider {
		t.Fatalf("state[wingspan] = %v, want %v", got, lastSlider)
	}

	// Click second swatch (blue) in hstack below slider:
	// pad(8) + labelH(18) + trackH(22) + gap(8) = 56; second swatch starts at 8 + 24 + 8 = 40.
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerPress, X: 52, Y: 68, Buttons: stk.ButtonPrimary})
	a.StepFrame(800, 600, 1)
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerRelease, X: 52, Y: 68})
	a.StepFrame(800, 600, 1)

	if len(swatchClicks) != 1 || swatchClicks[0] != "swatch_blue" {
		t.Fatalf("swatchClicks = %v, want [swatch_blue]", swatchClicks)
	}
}

func TestViewportModifiersOnClickAndDrag(t *testing.T) {
	t.Parallel()

	v, err := stk.Parse(`<viewport id="cad" />`)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	var gotShiftClick, gotCtrlClick, gotAltPan bool
	a, err := stk.NewApp(stk.AppConfig{
		View: v,
		OnViewportPointer: func(app *stk.App, id string, ev stk.PointerEvent) {
			if ev.Kind == stk.PointerPrimaryClick && ev.Modifiers.Contain(stk.ModShift) {
				gotShiftClick = true
			}
			if ev.Kind == stk.PointerPrimaryClick && ev.Modifiers.Contain(stk.ModCtrl) {
				gotCtrlClick = true
			}
			if ev.Kind == stk.PointerDrag && ev.Action == stk.CADPan && ev.Modifiers.Contain(stk.ModAlt) {
				gotAltPan = true
			}
		},
	})
	if err != nil {
		t.Fatalf("NewApp failed: %v", err)
	}
	a.DisableFontShaping()
	a.StepFrame(800, 600, 1)

	// Shift+Click (even if Shift released before mouse-up).
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerPress, X: 300, Y: 250, Buttons: stk.ButtonPrimary, Modifiers: stk.ModShift})
	a.StepFrame(800, 600, 1)
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerRelease, X: 301, Y: 250})
	a.StepFrame(800, 600, 1)
	if !gotShiftClick {
		t.Fatal("expected PointerPrimaryClick with ModShift on Shift+Click")
	}

	// Ctrl+Click.
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerPress, X: 320, Y: 250, Buttons: stk.ButtonPrimary, Modifiers: stk.ModCtrl})
	a.StepFrame(800, 600, 1)
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerRelease, X: 320, Y: 250, Modifiers: stk.ModCtrl})
	a.StepFrame(800, 600, 1)
	if !gotCtrlClick {
		t.Fatal("expected PointerPrimaryClick with ModCtrl on Ctrl+Click")
	}

	// Alt+Primary Drag => CADPan with ModAlt.
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerPress, X: 400, Y: 300, Buttons: stk.ButtonPrimary, Modifiers: stk.ModAlt})
	a.StepFrame(800, 600, 1)
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerDrag, X: 430, Y: 315, Buttons: stk.ButtonPrimary, Modifiers: stk.ModAlt})
	a.StepFrame(800, 600, 1)
	a.InjectPointer(stk.PointerEvent{Kind: stk.PointerRelease, X: 430, Y: 315})
	a.StepFrame(800, 600, 1)
	if !gotAltPan {
		t.Fatal("expected CADPan with ModAlt on Alt+Primary drag")
	}
}
