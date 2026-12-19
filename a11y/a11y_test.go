// SPDX-License-Identifier: Apache-2.0

package a11y

import (
	"image"
	"math"
	"testing"
	"time"
)

func buildGridGraph() *FocusGraph {
	g := NewFocusGraph(16)
	g.BeginFrame()
	// 2x2 grid of focusable buttons:
	//  [1] (0,0)-(100,40)     [2] (120,0)-(220,40)
	//  [3] (0,60)-(100,100)   [4] (120,60)-(220,100)
	g.Register(Node{ID: 1, Role: RoleButton, Label: "TopLeft", Bounds: Rect{0, 0, 100, 40}, State: StateFocusable})
	g.Register(Node{ID: 2, Role: RoleButton, Label: "TopRight", Bounds: Rect{120, 0, 220, 40}, State: StateFocusable})
	g.Register(Node{ID: 3, Role: RoleButton, Label: "BotLeft", Bounds: Rect{0, 60, 100, 100}, State: StateFocusable})
	g.Register(Node{ID: 4, Role: RoleButton, Label: "BotRight", Bounds: Rect{120, 60, 220, 100}, State: StateFocusable})
	// Disabled and hidden nodes must be skipped.
	g.Register(Node{ID: 5, Role: RoleButton, Label: "Disabled", Bounds: Rect{240, 0, 340, 40}, State: StateFocusable | StateDisabled})
	g.Register(Node{ID: 6, Role: RoleButton, Label: "Hidden", Bounds: Rect{240, 60, 340, 100}, State: StateFocusable | StateHidden})
	return g
}

func TestTabOrderAndShiftTabWrap(t *testing.T) {
	g := NewFocusGraph(8)
	g.BeginFrame()
	g.Register(Node{ID: 10, Role: RoleButton, TabIndex: 0, State: StateFocusable})
	g.Register(Node{ID: 20, Role: RoleButton, TabIndex: 2, State: StateFocusable})
	g.Register(Node{ID: 30, Role: RoleButton, TabIndex: 1, State: StateFocusable})
	g.Register(Node{ID: 40, Role: RoleButton, TabIndex: 0, State: StateFocusable})
	g.Register(Node{ID: 50, Role: RoleButton, TabIndex: -1, State: StateFocusable}) // programmatic-only, skipped in Tab

	// Expected Tab order: 30 (TabIndex 1), 20 (TabIndex 2), 10 (TabIndex 0), 40 (TabIndex 0), wrap -> 30.
	want := []NodeID{30, 20, 10, 40, 30}
	for i, w := range want {
		got, ok := g.FocusNext()
		if !ok || got != w {
			t.Fatalf("step %d FocusNext = (%d, %v), want (%d, true)", i, got, ok, w)
		}
	}

	// Shift+Tab wraps backward: 30 -> 40 -> 10.
	if got, ok := g.FocusPrev(); !ok || got != 40 {
		t.Fatalf("FocusPrev = (%d, %v), want (40, true)", got, ok)
	}
	if got, ok := g.FocusPrev(); !ok || got != 10 {
		t.Fatalf("FocusPrev = (%d, %v), want (10, true)", got, ok)
	}
}

func TestSpatialDirectionalNavigation(t *testing.T) {
	g := buildGridGraph()
	if !g.Focus(1) {
		t.Fatalf("Focus(1) failed")
	}

	if got, ok := g.FocusDirection(DirRight); !ok || got != 2 {
		t.Fatalf("DirRight from 1 = (%d, %v), want (2, true)", got, ok)
	}
	if got, ok := g.FocusDirection(DirDown); !ok || got != 4 {
		t.Fatalf("DirDown from 2 = (%d, %v), want (4, true)", got, ok)
	}
	if got, ok := g.FocusDirection(DirLeft); !ok || got != 3 {
		t.Fatalf("DirLeft from 4 = (%d, %v), want (3, true)", got, ok)
	}
	if got, ok := g.FocusDirection(DirUp); !ok || got != 1 {
		t.Fatalf("DirUp from 3 = (%d, %v), want (1, true)", got, ok)
	}

	// Moving past top edge returns (0, false) and keeps focus on 1.
	if got, ok := g.FocusDirection(DirUp); ok || got != 0 || g.Focused() != 1 {
		t.Fatalf("DirUp at top edge = (%d, %v, focused=%d), want (0, false, 1)", got, ok, g.Focused())
	}
}

func TestModalFocusTrapStack(t *testing.T) {
	g := NewFocusGraph(16)
	g.BeginFrame()
	g.Register(Node{ID: 1, Role: RoleWindow, Bounds: FromImageRect(image.Rect(0, 0, 800, 600))})
	g.Register(Node{ID: 2, ParentID: 1, Role: RoleButton, Label: "MainBtn", Bounds: Rect{10, 10, 90, 40}, State: StateFocusable})
	g.Register(Node{ID: 100, ParentID: 1, Role: RoleDialog, Label: "ConfirmModal", State: StateModal})
	g.Register(Node{ID: 101, ParentID: 100, Role: RoleButton, Label: "Cancel", Bounds: Rect{200, 200, 280, 230}, State: StateFocusable})
	g.Register(Node{ID: 102, ParentID: 100, Role: RoleButton, Label: "OK", Bounds: Rect{300, 200, 380, 230}, State: StateFocusable})

	if !g.Focus(2) {
		t.Fatalf("Focus(2) failed")
	}

	// Activate modal trap on dialog 100: focus enters 101 and cannot escape to 2.
	if !g.PushTrap(100) || g.TrapDepth() != 1 || g.Focused() != 101 {
		t.Fatalf("PushTrap failed: depth=%d focused=%d", g.TrapDepth(), g.Focused())
	}
	if g.Focus(2) {
		t.Fatalf("Focus(2) outside active modal trap should be rejected")
	}

	// Tab cycles strictly between 101 and 102.
	if got, _ := g.FocusNext(); got != 102 {
		t.Fatalf("trap FocusNext = %d, want 102", got)
	}
	if got, _ := g.FocusNext(); got != 101 {
		t.Fatalf("trap FocusNext wrap = %d, want 101", got)
	}

	// PopTrap restores focus to MainBtn (2).
	restored, ok := g.PopTrap()
	if !ok || restored != 2 || g.Focused() != 2 || g.TrapDepth() != 0 {
		t.Fatalf("PopTrap = (%d, %v, focused=%d, depth=%d)", restored, ok, g.Focused(), g.TrapDepth())
	}
}

func TestLiveRegionPoliteAndAssertivePreemption(t *testing.T) {
	var lr LiveRegion
	t0 := time.Unix(500, 0)

	lr.Announce(PolitenessPolite, "Saved draft", t0)
	lr.Announce(PolitenessPolite, "Exporting mesh", t0.Add(time.Second))
	lr.Announce(PolitenessAssertive, "Error: invalid geometry", t0.Add(2*time.Second))

	if lr.Pending() != 3 {
		t.Fatalf("Pending = %d, want 3", lr.Pending())
	}

	// Assertive message preempts Polite messages.
	a1, ok := lr.Next()
	if !ok || a1.Politeness != PolitenessAssertive || a1.Text != "Error: invalid geometry" {
		t.Fatalf("first Next = (%+v, %v), want assertive error", a1, ok)
	}
	a2, ok := lr.Next()
	if !ok || a2.Text != "Saved draft" {
		t.Fatalf("second Next = (%+v, %v), want Saved draft", a2, ok)
	}
	a3, ok := lr.Next()
	if !ok || a3.Text != "Exporting mesh" {
		t.Fatalf("third Next = (%+v, %v), want Exporting mesh", a3, ok)
	}
	if _, ok := lr.Next(); ok {
		t.Fatalf("empty LiveRegion should return ok=false")
	}
}

func TestSpatialScoreNaNSafety(t *testing.T) {
	if s := spatialScore(math.NaN(), 10); math.IsNaN(s) || math.IsInf(s, 0) || s < 0 {
		t.Fatalf("spatialScore(NaN) = %v", s)
	}
	if s := spatialScore(10, math.Inf(1)); math.IsNaN(s) || math.IsInf(s, 0) || s < 0 {
		t.Fatalf("spatialScore(Inf) = %v", s)
	}
}

func TestZeroAllocNavigation(t *testing.T) {
	g := buildGridGraph()
	g.Focus(1)

	if allocs := testing.AllocsPerRun(100, func() {
		g.FocusNext()
		g.FocusPrev()
		g.FocusDirection(DirRight)
		g.FocusDirection(DirDown)
		g.FocusDirection(DirLeft)
		g.FocusDirection(DirUp)
	}); allocs != 0 {
		t.Errorf("FocusGraph navigation allocated %.0f times, want 0", allocs)
	}

	now := time.Unix(1000, 0)
	if allocs := testing.AllocsPerRun(100, func() {
		g.LiveRegion.Announce(PolitenessPolite, "Ready", now)
		g.LiveRegion.Next()
	}); allocs != 0 {
		t.Errorf("LiveRegion Announce/Next allocated %.0f times, want 0", allocs)
	}
}

var benchSinkNode NodeID

func BenchmarkFocusNext(b *testing.B) {
	g := buildGridGraph()
	g.Focus(1)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchSinkNode, _ = g.FocusNext()
	}
}

func BenchmarkFocusDirection(b *testing.B) {
	g := buildGridGraph()
	g.Focus(1)
	dirs := [4]Direction{DirRight, DirDown, DirLeft, DirUp}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchSinkNode, _ = g.FocusDirection(dirs[i&3])
	}
}
