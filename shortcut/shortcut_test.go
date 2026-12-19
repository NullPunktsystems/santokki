// SPDX-License-Identifier: Apache-2.0

package shortcut

import (
	"errors"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/io/key"
)

func TestPrimaryNormalizationAndFormatting(t *testing.T) {
	chord := NewChord(ModPrimary|ModShift, "p")

	if got := FormatChord(chord, PlatformLinux); got != "Ctrl+Shift+P" {
		t.Fatalf("Linux label = %q, want %q", got, "Ctrl+Shift+P")
	}
	if got := FormatChord(chord, PlatformWindows); got != "Ctrl+Shift+P" {
		t.Fatalf("Windows label = %q, want %q", got, "Ctrl+Shift+P")
	}
	if got := FormatChord(chord, PlatformMacOS); got != "Cmd+Shift+P" {
		t.Fatalf("macOS label = %q, want %q", got, "Cmd+Shift+P")
	}

	two := NewTwoChord(ModPrimary, "k", ModPrimary, "c")
	if got := FormatChord(two, PlatformLinux); got != "Ctrl+K Ctrl+C" {
		t.Fatalf("two-stroke Linux label = %q, want %q", got, "Ctrl+K Ctrl+C")
	}
	if got := FormatChord(two, PlatformMacOS); got != "Cmd+K Cmd+C" {
		t.Fatalf("two-stroke macOS label = %q, want %q", got, "Cmd+K Cmd+C")
	}
}

func TestScopedResolutionAndFallback(t *testing.T) {
	reg := NewRegistry(PlatformLinux)
	var globalHits, viewportHits int

	if err := reg.Register(Binding{
		ID:      "global.save",
		Scope:   ScopeGlobal,
		Chord:   NewChord(ModPrimary, "S"),
		Handler: func() { globalHits++ },
	}); err != nil {
		t.Fatalf("register global: %v", err)
	}
	if err := reg.Register(Binding{
		ID:      "viewport.save",
		Scope:   "viewport",
		Chord:   NewChord(ModPrimary, "S"),
		Handler: func() { viewportHits++ },
	}); err != nil {
		t.Fatalf("register viewport: %v", err)
	}

	now := time.Unix(100, 0)
	ev := key.Event{Name: "S", Modifiers: key.ModCtrl, State: key.Press}

	// Active scope "viewport" shadows ScopeGlobal.
	b, res := reg.Dispatch("viewport", ev, now)
	if res != MatchTriggered || b.ID != "viewport.save" || viewportHits != 1 || globalHits != 0 {
		t.Fatalf("viewport dispatch = (%q, %v, vh=%d, gh=%d)", b.ID, res, viewportHits, globalHits)
	}

	// Unknown scope "inspector" falls back to ScopeGlobal.
	b, res = reg.Dispatch("inspector", ev, now)
	if res != MatchTriggered || b.ID != "global.save" || globalHits != 1 {
		t.Fatalf("fallback dispatch = (%q, %v, gh=%d)", b.ID, res, globalHits)
	}

	// Key release events are ignored.
	rel := key.Event{Name: "S", Modifiers: key.ModCtrl, State: key.Release}
	if _, res := reg.Dispatch("viewport", rel, now); res != MatchNone {
		t.Fatalf("release event should not match, got %v", res)
	}
}

func TestConflictDetection(t *testing.T) {
	reg := NewRegistry(PlatformMacOS)

	if err := reg.Register(Binding{
		ID:    "cmd.palette",
		Scope: ScopeGlobal,
		Chord: NewChord(ModPrimary|ModShift, "P"),
	}); err != nil {
		t.Fatalf("initial register failed: %v", err)
	}

	// Equivalent normalized chord on macOS (ModCommand == ModPrimary).
	err := reg.Register(Binding{
		ID:    "cmd.duplicate",
		Scope: ScopeGlobal,
		Chord: NewChord(ModCommand|ModShift, "p"),
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got %v", err)
	}
	var ce *ConflictError
	if !errors.As(err, &ce) || ce.Conflict.ExistingID != "cmd.palette" || ce.Conflict.NewID != "cmd.duplicate" {
		t.Fatalf("unexpected ConflictError: %#v", ce)
	}

	// Two-stroke chord whose prefix collides with existing single-stroke chord.
	err = reg.Register(Binding{
		ID:    "cmd.ambiguous",
		Scope: ScopeGlobal,
		Chord: NewTwoChord(ModPrimary|ModShift, "P", ModNone, "A"),
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected prefix collision ErrConflict, got %v", err)
	}

	// Unregister clears the slot so re-registration succeeds.
	if !reg.Unregister("cmd.palette") {
		t.Fatalf("Unregister returned false")
	}
	if err := reg.Register(Binding{
		ID:    "cmd.palette.v2",
		Scope: ScopeGlobal,
		Chord: NewChord(ModPrimary|ModShift, "P"),
	}); err != nil {
		t.Fatalf("re-register after Unregister failed: %v", err)
	}
}

func TestTwoStrokeChordDispatchAndTimeout(t *testing.T) {
	reg := NewRegistry(PlatformLinux)
	reg.SetChordTimeout(500 * time.Millisecond)

	triggered := 0
	if err := reg.Register(Binding{
		ID:      "editor.comment",
		Scope:   "editor",
		Chord:   NewTwoChord(ModPrimary, "K", ModPrimary, "C"),
		Handler: func() { triggered++ },
	}); err != nil {
		t.Fatalf("register chord: %v", err)
	}

	t0 := time.Unix(1000, 0)
	ev1 := key.Event{Name: "K", Modifiers: key.ModCtrl, State: key.Press}
	ev2 := key.Event{Name: "C", Modifiers: key.ModCtrl, State: key.Press}

	// First stroke puts registry into MatchPending.
	if _, res := reg.Dispatch("editor", ev1, t0); res != MatchPending || !reg.HasPending() {
		t.Fatalf("expected MatchPending, got %v (pending=%v)", res, reg.HasPending())
	}

	// Second stroke within timeout triggers the chord.
	b, res := reg.Dispatch("editor", ev2, t0.Add(200*time.Millisecond))
	if res != MatchTriggered || b.ID != "editor.comment" || triggered != 1 || reg.HasPending() {
		t.Fatalf("expected MatchTriggered, got (%q, %v, hits=%d)", b.ID, res, triggered)
	}

	// Timeout cancels pending chord.
	if _, res := reg.Dispatch("editor", ev1, t0); res != MatchPending {
		t.Fatalf("expected MatchPending, got %v", res)
	}
	if _, res := reg.Dispatch("editor", ev2, t0.Add(time.Second)); res != MatchNone || triggered != 1 {
		t.Fatalf("expired chord should not trigger, got %v (hits=%d)", res, triggered)
	}
}

func TestZeroAllocLookupAndDispatch(t *testing.T) {
	reg := NewRegistry(PlatformLinux)
	hits := 0
	_ = reg.Register(Binding{
		ID:      "palette",
		Scope:   ScopeGlobal,
		Chord:   NewChord(ModPrimary|ModShift, "P"),
		Handler: func() { hits++ },
	})
	_ = reg.Register(Binding{
		ID:      "viewport.reset",
		Scope:   "viewport",
		Chord:   NewChord(ModNone, "R"),
		Handler: func() { hits++ },
	})

	ev := key.Event{Name: "P", Modifiers: key.ModCtrl | key.ModShift, State: key.Press}
	now := time.Unix(500, 0)

	if allocs := testing.AllocsPerRun(100, func() {
		_, ok := reg.Lookup("viewport", key.ModCtrl|key.ModShift, "P")
		if !ok {
			t.Fatal("lookup miss")
		}
	}); allocs != 0 {
		t.Errorf("Lookup allocated %.0f times, want 0", allocs)
	}

	if allocs := testing.AllocsPerRun(100, func() {
		_, res := reg.Dispatch("viewport", ev, now)
		if res != MatchTriggered {
			t.Fatal("dispatch miss")
		}
	}); allocs != 0 {
		t.Errorf("Dispatch allocated %.0f times, want 0", allocs)
	}

	var buf [64]byte
	chord := NewChord(ModPrimary|ModShift, "P")
	if allocs := testing.AllocsPerRun(100, func() {
		_ = AppendChordLabel(buf[:0], chord, PlatformLinux)
	}); allocs != 0 {
		t.Errorf("AppendChordLabel allocated %.0f times, want 0", allocs)
	}
}

var (
	benchSinkBinding Binding
	benchSinkRes     MatchResult
)

func BenchmarkShortcutLookup(b *testing.B) {
	reg := NewRegistry(PlatformLinux)
	_ = reg.Register(Binding{ID: "palette", Scope: ScopeGlobal, Chord: NewChord(ModPrimary|ModShift, "P")})
	_ = reg.Register(Binding{ID: "save", Scope: ScopeGlobal, Chord: NewChord(ModPrimary, "S")})
	_ = reg.Register(Binding{ID: "zoom", Scope: "viewport", Chord: NewChord(ModPrimary, "Z")})

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchSinkBinding, _ = reg.Lookup("viewport", key.ModCtrl|key.ModShift, "P")
	}
}

func BenchmarkShortcutDispatch(b *testing.B) {
	reg := NewRegistry(PlatformLinux)
	_ = reg.Register(Binding{ID: "palette", Scope: ScopeGlobal, Chord: NewChord(ModPrimary|ModShift, "P")})
	_ = reg.Register(Binding{ID: "zoom", Scope: "viewport", Chord: NewChord(ModPrimary, "Z")})
	ev := key.Event{Name: "P", Modifiers: key.ModCtrl | key.ModShift, State: key.Press}
	now := time.Unix(1000, 0)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchSinkBinding, benchSinkRes = reg.Dispatch("viewport", ev, now)
	}
}
