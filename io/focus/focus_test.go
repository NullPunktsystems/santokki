// SPDX-License-Identifier: Unlicense OR MIT

package focus

import (
	"image"
	"sync"
	"testing"

	"github.com/NullPunktsystems/santokki/io/key"
)

func TestFocusTraversalOrderTrapAndRing(t *testing.T) {
	t.Parallel()

	var m Manager
	tagA, tagB, tagC, tagDisabled := new(int), new(int), new(int), new(int)

	m.BeginFrame()
	m.Register(tagA, image.Rect(0, 0, 100, 30), 0, false)
	m.Register(tagDisabled, image.Rect(0, 30, 100, 60), 1, true)
	m.Register(tagB, image.Rect(0, 60, 100, 90), 2, false)
	m.Register(tagC, image.Rect(0, 90, 100, 120), 1, false)

	// Positive TabIndex ascending first (tagC=1, tagB=2), then 0 (tagA). Disabled skipped.
	if got := m.Next(); got != tagC {
		t.Fatalf("1st Tab = %v, want tagC", got)
	}
	if ring := m.Ring(); !ring.Visible || ring.Tag != tagC || ring.Bounds != image.Rect(0, 90, 100, 120) {
		t.Fatalf("unexpected focus ring: %+v", ring)
	}
	if got := m.Next(); got != tagB {
		t.Fatalf("2nd Tab = %v, want tagB", got)
	}
	if got := m.Next(); got != tagA {
		t.Fatalf("3rd Tab = %v, want tagA", got)
	}
	if got := m.Next(); got != tagC {
		t.Fatalf("4th Tab wrap = %v, want tagC", got)
	}
	// Shift+Tab via HandleKey wraps backward to tagA.
	changed, got := m.HandleKey(key.Event{Name: key.NameTab, Modifiers: key.ModShift, State: key.Press})
	if !changed || got != tagA {
		t.Fatalf("Shift+Tab = (%v, %v), want (true, tagA)", changed, got)
	}

	// Pointer focus hides keyboard focus ring.
	m.Focus(tagB, false)
	if m.Ring().Visible {
		t.Fatalf("expected pointer focus to hide focus ring")
	}

	// Modal focus trap restricts Tab cycling strictly inside the dialog.
	dlg1, dlg2 := new(int), new(int)
	m.BeginFrame()
	m.Register(tagA, image.Rect(0, 0, 100, 30), 0, false)
	m.PushTrap(1)
	m.Register(dlg1, image.Rect(50, 50, 150, 80), 0, false)
	m.Register(dlg2, image.Rect(50, 90, 150, 120), 0, false)
	m.PopTrap()

	if got := m.Next(); got != dlg1 {
		t.Fatalf("trap 1st Tab = %v, want dlg1", got)
	}
	if got := m.Next(); got != dlg2 {
		t.Fatalf("trap 2nd Tab = %v, want dlg2", got)
	}
	if got := m.Next(); got != dlg1 {
		t.Fatalf("trap wrap = %v, want dlg1 (must not escape modal)", got)
	}
}

func TestFocusManagerConcurrentRaceAndZeroAllocs(t *testing.T) {
	var m Manager
	tags := [8]*int{}
	for i := range tags {
		tags[i] = new(int)
	}

	run := func() {
		m.BeginFrame()
		for i, tg := range tags {
			m.Register(tg, image.Rect(0, i*20, 100, i*20+20), 0, false)
		}
		m.Next()
		_ = m.Ring()
	}
	run()
	if allocs := testing.AllocsPerRun(50, run); allocs != 0 {
		t.Fatalf("focus Manager steady-state allocs = %.1f, want 0", allocs)
	}

	var wg sync.WaitGroup
	for g := range 4 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for range 100 {
				if id == 0 {
					m.BeginFrame()
					m.Register(tags[0], image.Rect(0, 0, 50, 20), 0, false)
					m.Register(tags[1], image.Rect(0, 20, 50, 40), 0, false)
				} else {
					m.Next()
					m.Prev()
					_ = m.Ring()
				}
			}
		}(g)
	}
	wg.Wait()
}
