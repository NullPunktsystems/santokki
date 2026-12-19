// SPDX-License-Identifier: Unlicense OR MIT

package shortcut

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/NullPunktsystems/santokki/io/key"
)

func TestDispatcherRoutingScopesAndConflicts(t *testing.T) {
	t.Parallel()

	d := NewDispatcher()
	var saveCount, exportCount, scopedSave atomic.Int32

	if err := d.Register(Binding{
		ID:      "file.save",
		Chord:   Chord{Modifiers: key.ModCtrl, Name: "s"},
		Handler: func() { saveCount.Add(1) },
	}); err != nil {
		t.Fatalf("Register file.save: %v", err)
	}

	// Duplicate global Ctrl+S must report ConflictError.
	err := d.Register(Binding{
		ID:    "file.save.dup",
		Chord: Chord{Modifiers: key.ModCtrl, Name: "S"},
	})
	var ce *ConflictError
	if !errors.As(err, &ce) || ce.Conflict.ExistingID != "file.save" {
		t.Fatalf("expected ConflictError for duplicate Ctrl+S, got %v", err)
	}
	if len(d.Conflicts()) != 1 {
		t.Fatalf("conflicts = %d, want 1", len(d.Conflicts()))
	}

	// Same chord in a different scope is allowed and shadows global when active.
	if err := d.Register(Binding{
		ID:      "editor.save",
		Scope:   "editor",
		Chord:   Chord{Modifiers: key.ModCtrl, Name: "S"},
		Handler: func() { scopedSave.Add(1) },
	}); err != nil {
		t.Fatalf("Register scoped editor.save: %v", err)
	}
	if err := d.Register(Binding{
		ID:      "file.export",
		Chord:   Chord{Modifiers: key.ModCtrl | key.ModShift, Name: "E"},
		Handler: func() { exportCount.Add(1) },
	}); err != nil {
		t.Fatalf("Register file.export: %v", err)
	}

	// Global dispatch.
	ok, id := d.Dispatch(key.Event{Name: "S", Modifiers: key.ModCtrl, State: key.Press})
	if !ok || id != "file.save" || saveCount.Load() != 1 {
		t.Fatalf("global Ctrl+S = (%v, %q, count=%d)", ok, id, saveCount.Load())
	}

	// Scoped dispatch overrides global, falls back to global for unbound chords.
	d.SetActiveScope("editor")
	ok, id = d.Dispatch(key.Event{Name: "S", Modifiers: key.ModCtrl, State: key.Press})
	if !ok || id != "editor.save" || scopedSave.Load() != 1 {
		t.Fatalf("scoped Ctrl+S = (%v, %q, count=%d)", ok, id, scopedSave.Load())
	}
	ok, id = d.Dispatch(key.Event{Name: "E", Modifiers: key.ModCtrl | key.ModShift, State: key.Press})
	if !ok || id != "file.export" || exportCount.Load() != 1 {
		t.Fatalf("fallback Ctrl+Shift+E = (%v, %q, count=%d)", ok, id, exportCount.Load())
	}

	// Key release events must never trigger shortcuts.
	if ok, _ := d.Dispatch(key.Event{Name: "S", Modifiers: key.ModCtrl, State: key.Release}); ok {
		t.Fatalf("release event must not dispatch shortcut")
	}

	if got := (Chord{Modifiers: key.ModCtrl | key.ModShift, Name: "s"}).String(); got != "Ctrl+Shift+S" {
		t.Fatalf("Chord.String = %q, want Ctrl+Shift+S", got)
	}
}

func TestDispatcherZeroAllocsAndRace(t *testing.T) {
	d := NewDispatcher()
	_ = d.Register(Binding{ID: "save", Chord: Chord{Modifiers: key.ModCtrl, Name: "S"}})
	ev := key.Event{Name: "S", Modifiers: key.ModCtrl, State: key.Press}
	if allocs := testing.AllocsPerRun(100, func() {
		_, _ = d.Dispatch(ev)
	}); allocs != 0 {
		t.Fatalf("Dispatch allocs = %.1f, want 0", allocs)
	}

	var wg sync.WaitGroup
	for g := range 4 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for range 100 {
				if id == 0 {
					d.SetActiveScope("cad")
					d.SetActiveScope("")
				} else {
					_, _ = d.Dispatch(ev)
				}
			}
		}(g)
	}
	wg.Wait()
}
