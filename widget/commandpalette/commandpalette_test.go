// SPDX-License-Identifier: Unlicense OR MIT

package commandpalette

import (
	"fmt"
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/io/a11y"
	"github.com/NullPunktsystems/santokki/io/focus"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/liquidglass"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
)

func sampleCommands() []Command {
	return []Command{
		{ID: "file.open", Title: "Open File", Category: "File", Shortcut: "Ctrl+O", Keywords: "load browse"},
		{ID: "file.save", Title: "Save Blueprint", Category: "File", Shortcut: "Ctrl+S", Keywords: "export mil"},
		{ID: "view.glass", Title: "Toggle Liquid Glass", Category: "View", Shortcut: "Ctrl+G", Keywords: "optics refraction"},
		{ID: "sim.run", Title: "Run CFD Solver", Category: "Simulation", Shortcut: "F5", Keywords: "aero vlm"},
		{ID: "sim.disabled", Title: "Export Legacy CAD", Category: "Simulation", Disabled: true},
		{ID: "view.split", Title: "Split Viewport", Category: "View", Shortcut: "Ctrl+\\", Keywords: "pane"},
	}
}

func TestFuzzyScoreRanking(t *testing.T) {
	sExact, ok := FuzzyScore("Open File", "Open File")
	if !ok {
		t.Fatal("expected exact match")
	}
	sBoundary, ok := FuzzyScore("of", "Open File")
	if !ok {
		t.Fatal("expected boundary match")
	}
	sScattered, ok := FuzzyScore("of", "Toggle Liquid Glass Off")
	if !ok {
		t.Fatal("expected scattered match")
	}
	if sExact <= sBoundary {
		t.Fatalf("exact score %d should exceed boundary score %d", sExact, sBoundary)
	}
	if sBoundary <= sScattered {
		t.Fatalf("compact boundary score %d should exceed long scattered score %d", sBoundary, sScattered)
	}
	if _, ok := FuzzyScore("zzz", "Open File"); ok {
		t.Fatal("unexpected match for zzz")
	}
	// UTF-8 path check.
	if _, ok := FuzzyScore("산토", "산토끼 UI"); !ok {
		t.Fatal("expected UTF-8 fuzzy match")
	}
}

func TestKeyboardNavigationAndCtrlK(t *testing.T) {
	cmds := sampleCommands()
	p := New()

	// Ctrl+K opens palette.
	if _, ran := p.HandleKey(key.Event{Name: "K", Modifiers: key.ModCtrl, State: key.Press}, cmds); ran {
		t.Fatal("Ctrl+K should toggle, not execute")
	}
	if !p.Open {
		t.Fatal("expected palette to be open after Ctrl+K")
	}

	// Filter to "glass".
	p.SetQuery("glass")
	matches := p.Filter(cmds)
	if len(matches) != 1 || cmds[matches[0].Index].ID != "view.glass" {
		t.Fatalf("unexpected filter result: %+v", matches)
	}

	// Clear query and test Down/Up skipping disabled item.
	p.SetQuery("")
	p.Filter(cmds)
	p.Selected = 3 // sim.run (index 4 is disabled)
	p.HandleKey(key.Event{Name: key.NameDownArrow, State: key.Press}, cmds)
	if p.Selected != 5 {
		t.Fatalf("expected DownArrow to skip disabled index 4 and land on 5, got %d", p.Selected)
	}

	// Enter executes selected item and closes palette.
	got, ran := p.HandleKey(key.Event{Name: key.NameReturn, State: key.Press}, cmds)
	if !ran || got.ID != "view.split" {
		t.Fatalf("expected view.split execution, got (%+v, %v)", got, ran)
	}
	if p.Open {
		t.Fatal("expected palette to close after execution")
	}

	// Open again and press Escape.
	p.OpenPalette()
	p.HandleKey(key.Event{Name: key.NameEscape, State: key.Press}, cmds)
	if p.Open {
		t.Fatal("expected Escape to close palette")
	}
}

func TestFocusAndA11yHooks(t *testing.T) {
	cmds := sampleCommands()
	p := New()
	p.OpenPalette()
	p.SetQuery("file")
	p.Filter(cmds)

	fm := &focus.Manager{}
	fm.BeginFrame()
	bounds := image.Rect(100, 80, 660, 420)
	p.RegisterFocus(fm, bounds)
	if fm.Focused() == nil {
		t.Fatal("expected palette to hold focus while open")
	}

	var col a11y.Collector
	col.Reset()
	p.EmitA11y(&col, bounds, cmds)
	snap := col.Snapshot()
	if len(snap.Nodes) < 4 {
		t.Fatalf("expected dialog + textfield + list + items, got %d nodes", len(snap.Nodes))
	}
	if snap.Nodes[0].Role != a11y.RoleDialog || !snap.Nodes[0].State.Has(a11y.StateModal) {
		t.Fatalf("expected modal dialog root, got %+v", snap.Nodes[0])
	}
}

func TestLayoutLiquidGlassBackdrop(t *testing.T) {
	cmds := sampleCommands()
	p := New()
	p.GlassStyle = liquidglass.StylePrism
	p.OpenPalette()

	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1280, 720)),
	}
	rowsRendered := 0
	dims := p.Layout(gtx, cmds,
		func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 36)}
		},
		func(gtx layout.Context, cmd Command, selected bool) layout.Dimensions {
			rowsRendered++
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 32)}
		},
	)
	if dims.Size != image.Pt(1280, 720) {
		t.Fatalf("unexpected dims: %v", dims.Size)
	}
	if rowsRendered != len(cmds) {
		t.Fatalf("rendered %d rows, want %d", rowsRendered, len(cmds))
	}
}

func build1000Commands() []Command {
	cats := []string{"File", "Edit", "View", "CAD", "Aero", "Propulsion", "Stealth", "Export"}
	verbs := []string{"Open", "Save", "Toggle", "Inspect", "Optimize", "Analyze", "Render", "Export"}
	cmds := make([]Command, 1000)
	for i := range cmds {
		cat := cats[i%len(cats)]
		verb := verbs[(i/len(cats))%len(verbs)]
		cmds[i] = Command{
			ID:       fmt.Sprintf("cmd.%04d", i),
			Title:    fmt.Sprintf("%s %s Panel %d", verb, cat, i),
			Category: cat,
			Subtitle: fmt.Sprintf("Execute %s workflow #%d", cat, i),
			Keywords: "liquid glass blueprint solver",
		}
	}
	return cmds
}

func BenchmarkCommandPalette1000Items(b *testing.B) {
	cmds := build1000Commands()
	p := New()
	p.OpenPalette()
	p.SetQuery("opt aero")

	// Warm up backing slice capacity once.
	_ = p.Filter(cmds)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		matches := p.Filter(cmds)
		if len(matches) == 0 {
			b.Fatal("expected matches")
		}
	}
}
