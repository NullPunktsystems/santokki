// SPDX-License-Identifier: Apache-2.0

package stk_test

import (
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/stk"
	"github.com/NullPunktsystems/santokki/widget/material"
)

const inspectorSTK = `--- data
title: Flight Inspector
fuel: 100
activeTab: 0
showAdvanced: false
---

--- style
card: radius=4 pad=12 glass=obsidian
toolbar: gap=6 pad=8 glass=clear
---

--- ui
<glass class="card">
  <vstack gap="8">
    <hstack justify="between" align="center">
      <h2 bold>{{title}}</h2>
      <badge accent>{{fuel}}%</badge>
    </hstack>
    <tabs bind="activeTab" items="Props, Airfoil, Paint, Moving, Phys" />
    <divider />
    <text>**Status:** Ready (` + "`{{fuel}}%`" + ` fuel)</text>
    <slot name="viewport" />
    <hstack gap="8" if="showAdvanced">
      <slider bind="fuel" min="0" max="100" />
    </hstack>
    <hstack gap="8">
      <button primary on:click="save">Save</button>
      <button ghost on:click="cancel">Cancel</button>
    </hstack>
  </vstack>
</glass>
---
`

func newTestTheme() *material.Theme {
	th := material.NewTheme()
	th.Shaper = nil // Use fast metric fallback in unit/bench tests without bundled TTF.
	return th
}

func TestParseAndLayoutInspector(t *testing.T) {
	t.Parallel()

	view, err := stk.Parse(inspectorSTK)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if view.NodeCount() < 10 {
		t.Fatalf("expected >= 10 nodes, got %d", view.NodeCount())
	}

	defs := view.Defaults()
	if defs.String("title") != "Flight Inspector" || defs.Int("fuel") != 100 || defs.Bool("showAdvanced") {
		t.Fatalf("unexpected defaults: %+v", defs)
	}

	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(380, 640)),
	}
	th := newTestTheme()

	slotCalled := false
	slots := stk.Slots{
		"viewport": func(gtx layout.Context) layout.Dimensions {
			slotCalled = true
			return layout.Dimensions{Size: image.Pt(320, 180)}
		},
	}

	state := view.Defaults()
	state.Set("showAdvanced", true)
	dims := view.Layout(gtx, th, state, nil, slots)
	if !slotCalled {
		t.Fatal("expected <slot name=\"viewport\"/> to be invoked")
	}
	if dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("expected positive layout dimensions, got %v", dims.Size)
	}
}

func TestForLoopIfAndAllWidgets(t *testing.T) {
	t.Parallel()

	src := `--- data
items: [Alpha, Beta, Gamma]
enabled: true
level: 42
query: Mach 0.85
---
--- ui
<panel pad="8" gap="6">
  <h1 bold>Telemetry</h1>
  <h3 italic>Subsystems</h3>
  <zstack>
    <card pad="6">
      <text for="item in items">Item: **{{item}}**</text>
    </card>
  </zstack>
  <toggle bind="enabled" />
  <slider bind="level" min="0" max="100" />
  <input bind="query" placeholder="Search..." />
  <spacer height="8" />
  <scroll>
    <splitter ratio="0.4">
      <badge>Left</badge>
      <badge accent>Right</badge>
    </splitter>
  </scroll>
  <toast if="enabled">Synced</toast>
</panel>
---
`
	view := stk.MustParse(src)
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(420, 480)),
	}
	dims := view.Layout(gtx, newTestTheme(), view.Defaults(), nil, nil)
	if dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("unexpected dims: %v", dims.Size)
	}
}

func TestBindStruct(t *testing.T) {
	t.Parallel()

	type FlightCfg struct {
		Title        string  `stk:"title"`
		Fuel         float32 `stk:"fuel"`
		ActiveTab    int     `stk:"activeTab"`
		ShowAdvanced bool    `stk:"showAdvanced"`
		Ignored      string  `stk:"-"`
	}
	cfg := FlightCfg{
		Title:        "X-01",
		Fuel:         88.5,
		ActiveTab:    2,
		ShowAdvanced: true,
		Ignored:      "secret",
	}
	b, err := stk.BindStruct(&cfg)
	if err != nil {
		t.Fatalf("BindStruct failed: %v", err)
	}
	if b.State.String("title") != "X-01" || b.State.Float("fuel") != 88.5 || b.State.Int("activeTab") != 2 || !b.State.Bool("showAdvanced") {
		t.Fatalf("unexpected bound state: %+v", b.State)
	}
	if _, exists := b.State["Ignored"]; exists {
		t.Fatalf("expected stk:\"-\" field to be ignored")
	}

	b.State.Set("title", "X-02")
	b.State.Set("fuel", float32(64.0))
	b.State.Set("activeTab", 4)
	b.State.Set("showAdvanced", false)
	b.Push()

	if cfg.Title != "X-02" || cfg.Fuel != 64.0 || cfg.ActiveTab != 4 || cfg.ShowAdvanced {
		t.Fatalf("Push did not sync back to struct: %+v", cfg)
	}
}

func TestLiveViewHotReload(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "panel.stk")
	if err := os.WriteFile(path, []byte("--- data\ntitle: V1\n---\n--- ui\n<text>{{title}}</text>\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	lv := stk.File(path)
	if lv.LastError() != nil || lv.View() == nil {
		t.Fatalf("initial load failed: %v", lv.LastError())
	}
	if lv.View().Defaults().String("title") != "V1" {
		t.Fatalf("expected V1, got %q", lv.View().Defaults().String("title"))
	}

	// Modify file with newer mtime -> triggers live reload.
	future := time.Now().Add(2 * time.Second)
	if err := os.WriteFile(path, []byte("--- data\ntitle: V2\n---\n--- ui\n<text>{{title}}</text>\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, future, future); err != nil {
		t.Fatal(err)
	}
	if !lv.Reload() {
		t.Fatal("expected Reload() == true after mtime change")
	}
	if lv.View().Defaults().String("title") != "V2" {
		t.Fatalf("expected V2 after hot-reload, got %q", lv.View().Defaults().String("title"))
	}

	// Syntax error keeps last valid View alive.
	future2 := future.Add(2 * time.Second)
	if err := os.WriteFile(path, []byte("--- ui\n<unknown_broken_tag>\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, future2, future2); err != nil {
		t.Fatal(err)
	}
	if lv.Reload() {
		t.Fatal("expected Reload() == false on parse error")
	}
	if lv.LastError() == nil {
		t.Fatal("expected non-nil LastError on invalid .stk")
	}
	if lv.View().Defaults().String("title") != "V2" {
		t.Fatal("expected last valid View to be preserved on error")
	}
}

func TestExampleInspectorFile(t *testing.T) {
	t.Parallel()

	lv := stk.File(filepath.Join("examples", "inspector.stk"))
	if lv.LastError() != nil || lv.View() == nil {
		t.Fatalf("failed to parse examples/inspector.stk: %v", lv.LastError())
	}
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Constraints: layout.Exact(image.Pt(360, 540))}
	dims := lv.Layout(gtx, newTestTheme(), lv.View().Defaults(), nil, nil)
	if dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("unexpected example dims: %v", dims.Size)
	}
}

func TestExampleGlassShowcaseFile(t *testing.T) {
	t.Parallel()

	lv := stk.File(filepath.Join("examples", "glass_showcase.stk"))
	if lv.LastError() != nil || lv.View() == nil {
		t.Fatalf("failed to parse examples/glass_showcase.stk: %v", lv.LastError())
	}
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Constraints: layout.Exact(image.Pt(1280, 800))}
	dims := lv.Layout(gtx, newTestTheme(), lv.View().Defaults(), nil, nil)
	if dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("unexpected glass showcase dims: %v", dims.Size)
	}
}

func TestNativeWidgetsCommandPaletteDataGridMenu(t *testing.T) {
	t.Parallel()

	src := `--- data
paletteOpen: true
menuOpen: true
selectedRow: 1
---
--- ui
<vstack gap="8">
  <datagrid columns="Name, Value, Unit" rows="rows" bind="selectedRow" />
  <commandpalette bind="paletteOpen" items="Open File, Save Blueprint, Toggle Glass" on:select="runCmd" />
  <menu bind="menuOpen" items="Cut, Copy, ---, Paste" on:click="menuAct" />
</vstack>
---
`
	v, err := stk.Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	schema := v.Schema()
	if len(schema.Actions) != 2 {
		t.Fatalf("expected 2 actions (menuAct, runCmd), got %v", schema.Actions)
	}
	state := v.Defaults()
	state["rows"] = [][]string{
		{"Lift", "12.4", "kN"},
		{"Drag", "1.1", "kN"},
	}
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Constraints: layout.Exact(image.Pt(960, 640))}
	dims := v.Layout(gtx, newTestTheme(), state, nil, nil)
	if dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("unexpected dims: %v", dims.Size)
	}
}

func FuzzParse(f *testing.F) {
	f.Add(inspectorSTK)
	f.Add("--- ui\n<glass style=\"obsidian\"><text>**hi** `{{x}}`</text></glass>\n---")
	f.Add("<vstack><button primary>OK</button></vstack>")
	f.Add("<broken")
	f.Add("")
	f.Fuzz(func(t *testing.T, src string) {
		v, err := stk.Parse(src)
		if err != nil || v == nil {
			return
		}
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Constraints: layout.Exact(image.Pt(320, 240)),
		}
		_ = v.Layout(gtx, newTestTheme(), v.Defaults(), nil, nil)
	})
}

func BenchmarkSTKLayoutInspector(b *testing.B) {
	view := stk.MustParse(inspectorSTK)
	state := view.Defaults()
	th := newTestTheme()
	var ops op.Ops
	ops.Reserve(16*1024, 64)
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(380, 640)),
	}
	slots := stk.Slots{
		"viewport": func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(320, 180)}
		},
	}

	// Warm up op buffers and internal scratch.
	view.Layout(gtx, th, state, nil, slots)

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		ops.Reset()
		view.Layout(gtx, th, state, nil, slots)
	}
}
