// SPDX-License-Identifier: Unlicense OR MIT

// Package shortcut provides a zero-allocation global and scoped keyboard chord
// dispatcher (Ctrl/Cmd/Alt/Shift + Key) with deterministic conflict detection.
package shortcut

import (
	"fmt"
	"strings"
	"sync"

	"github.com/NullPunktsystems/santokki/io/key"
)

// Chord represents a normalized modifier + key combination.
type Chord struct {
	Modifiers key.Modifiers
	Name      key.Name
}

// Normalize canonicalizes key names (uppercase ASCII letters) and masks
// modifiers to Ctrl/Command/Shift/Alt/Super.
func (c Chord) Normalize() Chord {
	const mask = key.ModCtrl | key.ModCommand | key.ModShift | key.ModAlt | key.ModSuper
	name := c.Name
	if len(name) == 1 && name[0] >= 'a' && name[0] <= 'z' {
		name = key.Name(strings.ToUpper(string(name)))
	}
	return Chord{
		Modifiers: c.Modifiers & mask,
		Name:      name,
	}
}

// String formats a human-readable chord label such as "Ctrl+Shift+S".
func (c Chord) String() string {
	nc := c.Normalize()
	var parts []string
	if nc.Modifiers.Contain(key.ModCtrl) {
		parts = append(parts, "Ctrl")
	}
	if nc.Modifiers.Contain(key.ModCommand) {
		parts = append(parts, "Cmd")
	}
	if nc.Modifiers.Contain(key.ModAlt) {
		parts = append(parts, "Alt")
	}
	if nc.Modifiers.Contain(key.ModShift) {
		parts = append(parts, "Shift")
	}
	if nc.Modifiers.Contain(key.ModSuper) {
		parts = append(parts, "Super")
	}
	if nc.Name != "" {
		parts = append(parts, string(nc.Name))
	}
	return strings.Join(parts, "+")
}

// Binding associates a Chord and optional Scope ("" = global) with a handler.
type Binding struct {
	ID          string
	Chord       Chord
	Scope       string
	Description string
	Handler     func()
}

// Conflict records a duplicate (Scope, Chord) registration attempt.
type Conflict struct {
	Chord      Chord
	Scope      string
	ExistingID string
	NewID      string
}

// ConflictError is returned by Register when a chord conflicts in the same scope.
type ConflictError struct {
	Conflict Conflict
}

func (e *ConflictError) Error() string {
	scope := e.Conflict.Scope
	if scope == "" {
		scope = "global"
	}
	return fmt.Sprintf("shortcut conflict in scope %q for %s: %q already registered (new: %q)",
		scope, e.Conflict.Chord.String(), e.Conflict.ExistingID, e.Conflict.NewID)
}

type lookupKey struct {
	scope string
	chord Chord
}

// Dispatcher routes key press events to registered global and active-scope
// shortcut handlers with O(1) lookup, 0 allocs/dispatch, and conflict detection.
// Safe for concurrent use.
type Dispatcher struct {
	mu          sync.RWMutex
	byKey       map[lookupKey]Binding
	byID        map[string]lookupKey
	conflicts   []Conflict
	activeScope string
}

// NewDispatcher constructs an empty shortcut Dispatcher.
func NewDispatcher() *Dispatcher {
	return &Dispatcher{
		byKey: make(map[lookupKey]Binding),
		byID:  make(map[string]lookupKey),
	}
}

// Register adds a shortcut binding. Returns *ConflictError if the same
// normalized Chord is already registered in the same Scope.
func (d *Dispatcher) Register(b Binding) error {
	if b.ID == "" {
		return fmt.Errorf("shortcut binding ID must not be empty")
	}
	b.Chord = b.Chord.Normalize()
	if b.Chord.Name == "" {
		return fmt.Errorf("shortcut binding %q key name must not be empty", b.ID)
	}
	k := lookupKey{scope: b.Scope, chord: b.Chord}

	d.mu.Lock()
	defer d.mu.Unlock()
	if d.byKey == nil {
		d.byKey = make(map[lookupKey]Binding)
		d.byID = make(map[string]lookupKey)
	}
	if prevKey, exists := d.byID[b.ID]; exists {
		delete(d.byKey, prevKey)
		delete(d.byID, b.ID)
	}
	if existing, taken := d.byKey[k]; taken {
		c := Conflict{
			Chord:      b.Chord,
			Scope:      b.Scope,
			ExistingID: existing.ID,
			NewID:      b.ID,
		}
		d.conflicts = append(d.conflicts, c)
		return &ConflictError{Conflict: c}
	}
	d.byKey[k] = b
	d.byID[b.ID] = k
	return nil
}

// Unregister removes a binding by ID.
func (d *Dispatcher) Unregister(id string) {
	d.mu.Lock()
	if k, ok := d.byID[id]; ok {
		delete(d.byKey, k)
		delete(d.byID, id)
	}
	d.mu.Unlock()
}

// SetActiveScope sets the active contextual scope checked before global bindings.
func (d *Dispatcher) SetActiveScope(scope string) {
	d.mu.Lock()
	d.activeScope = scope
	d.mu.Unlock()
}

// Conflicts returns a copy of all recorded shortcut conflicts.
func (d *Dispatcher) Conflicts() []Conflict {
	d.mu.RLock()
	out := make([]Conflict, len(d.conflicts))
	copy(out, d.conflicts)
	d.mu.RUnlock()
	return out
}

// Dispatch matches a key press event against the active scope first, then the
// global scope (""), invoking the matched handler outside the lock.
// Performs 0 heap allocations.
func (d *Dispatcher) Dispatch(ev key.Event) (matched bool, id string) {
	if ev.State != key.Press || ev.Name == "" {
		return false, ""
	}
	chord := Chord{Modifiers: ev.Modifiers, Name: ev.Name}.Normalize()

	d.mu.RLock()
	var b Binding
	var ok bool
	if d.activeScope != "" {
		b, ok = d.byKey[lookupKey{scope: d.activeScope, chord: chord}]
	}
	if !ok {
		b, ok = d.byKey[lookupKey{scope: "", chord: chord}]
	}
	d.mu.RUnlock()

	if !ok {
		return false, ""
	}
	if b.Handler != nil {
		b.Handler()
	}
	return true, b.ID
}
