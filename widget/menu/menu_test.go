// SPDX-License-Identifier: Unlicense OR MIT

package menu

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

func sampleItems() []Item {
	return []Item{
		{ID: "cut", Label: "Cut", Shortcut: "Ctrl+X"},
		{ID: "copy", Label: "Copy", Shortcut: "Ctrl+C"},
		{Separator: true},
		{ID: "paste", Label: "Paste", Shortcut: "Ctrl+V", Disabled: true},
		{
			ID:    "export",
			Label: "Export",
			Submenu: []Item{
				{ID: "export.step", Label: "STEP AP214", Shortcut: "Ctrl+E"},
				{Separator: true},
				{ID: "export.pdf", Label: "MIL-DTL-31000B PDF"},
			},
		},
		{ID: "delete", Label: "Delete", Shortcut: "Del"},
	}
}

func TestMenuKeyboardNavigationAndSubmenu(t *testing.T) {
	items := sampleItems()
	m := New()
	m.OpenAt(image.Pt(100, 120))

	// Down from 0 (Cut) -> 1 (Copy).
	m.HandleKey(key.Event{Name: key.NameDownArrow, State: key.Press}, items)
	if m.Selected != 1 {
		t.Fatalf("expected Selected=1, got %d", m.Selected)
	}

	// Down from 1 (Copy) skips separator (2) and disabled Paste (3) -> 4 (Export).
	m.HandleKey(key.Event{Name: key.NameDownArrow, State: key.Press}, items)
	if m.Selected != 4 {
		t.Fatalf("expected Selected=4 (Export), got %d", m.Selected)
	}

	// Right opens submenu.
	m.HandleKey(key.Event{Name: key.NameRightArrow, State: key.Press}, items)
	if !m.SubOpen || m.SubSelected != 0 {
		t.Fatalf("expected submenu open at 0, got open=%v sel=%d", m.SubOpen, m.SubSelected)
	}

	// Down inside submenu skips separator -> index 2 (PDF).
	m.HandleKey(key.Event{Name: key.NameDownArrow, State: key.Press}, items)
	if m.SubSelected != 2 {
		t.Fatalf("expected SubSelected=2, got %d", m.SubSelected)
	}

	// Enter executes submenu item and closes menu.
	got, ok := m.HandleKey(key.Event{Name: key.NameReturn, State: key.Press}, items)
	if !ok || got.ID != "export.pdf" {
		t.Fatalf("expected export.pdf, got (%+v, %v)", got, ok)
	}
	if m.Open || m.SubOpen {
		t.Fatal("expected menu and submenu to close after execution")
	}

	// Re-open, open submenu, press Left -> closes submenu only, Esc -> closes menu.
	m.OpenAt(image.Pt(10, 10))
	m.Selected = 4
	m.HandleKey(key.Event{Name: key.NameRightArrow, State: key.Press}, items)
	if !m.SubOpen {
		t.Fatal("expected submenu open")
	}
	m.HandleKey(key.Event{Name: key.NameLeftArrow, State: key.Press}, items)
	if m.SubOpen || !m.Open {
		t.Fatalf("expected Left to close submenu only, open=%v sub=%v", m.Open, m.SubOpen)
	}
	m.HandleKey(key.Event{Name: key.NameEscape, State: key.Press}, items)
	if m.Open {
		t.Fatal("expected Esc to close menu")
	}
}

func TestMenuFocusAndA11y(t *testing.T) {
	items := sampleItems()
	m := New()
	m.OpenAt(image.Pt(40, 40))
	m.Selected = 4
	m.SubOpen = true
	m.SubSelected = 0

	bounds := image.Rect(40, 40, 260, 240)
	fm := &focus.Manager{}
	fm.BeginFrame()
	m.RegisterFocus(fm, bounds)
	if fm.Focused() == nil {
		t.Fatal("expected menu to hold focus")
	}

	var col a11y.Collector
	col.Reset()
	m.EmitA11y(&col, bounds, items)
	snap := col.Snapshot()
	if len(snap.Nodes) < 8 {
		t.Fatalf("expected root menu + items + submenu + subitems, got %d nodes", len(snap.Nodes))
	}
	if snap.Nodes[0].Role != a11y.RoleMenu || !snap.Nodes[0].State.Has(a11y.StateModal) {
		t.Fatalf("expected modal menu root, got %+v", snap.Nodes[0])
	}
}

func build32Items() []Item {
	items := make([]Item, 32)
	for i := range items {
		if i%8 == 7 {
			items[i] = Item{Separator: true}
			continue
		}
		items[i] = Item{
			ID:       fmt.Sprintf("item.%02d", i),
			Label:    fmt.Sprintf("Action %02d", i),
			Shortcut: fmt.Sprintf("Ctrl+%d", i%10),
			Disabled: i%11 == 0 && i > 0,
		}
	}
	return items
}

func BenchmarkMenuLayout32Items(b *testing.B) {
	items := build32Items()
	m := New()
	m.GlassStyle = liquidglass.StyleDarkObsidian
	m.OpenAt(image.Pt(120, 80))

	var ops op.Ops
	ops.Reserve(64*1024, 128)
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1280, 720)),
	}
	renderRow := func(gtx layout.Context, item Item, selected bool, hasSubmenu bool) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}

	// Warm up ops backing buffer.
	_ = m.Layout(gtx, items, renderRow)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ops.Reset()
		_ = m.Layout(gtx, items, renderRow)
	}
}
