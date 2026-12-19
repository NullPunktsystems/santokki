// SPDX-License-Identifier: Apache-2.0

// Package shortcut provides a zero-allocation global and scoped keyboard
// shortcut and multi-stroke chord registry with cross-platform Primary
// (Cmd/Ctrl) normalization, conflict detection, and human-readable formatting.
package shortcut

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/NullPunktsystems/santokki/io/key"
)

// Scope identifies an active UI focus context (e.g. "viewport", "editor").
// ScopeGlobal matches when no more specific scope handles a chord.
type Scope string

// ScopeGlobal is the fallback scope checked after the active scope.
const ScopeGlobal Scope = ""

// Platform controls how ModPrimary is normalized and formatted.
type Platform uint8

const (
	// PlatformAuto selects macOS on darwin and Linux/Windows elsewhere.
	PlatformAuto Platform = iota
	PlatformMacOS
	PlatformLinux
	PlatformWindows
)

// CurrentPlatform returns the host Platform based on runtime.GOOS.
func CurrentPlatform() Platform {
	switch runtime.GOOS {
	case "darwin":
		return PlatformMacOS
	case "windows":
		return PlatformWindows
	default:
		return PlatformLinux
	}
}

func resolvePlatform(p Platform) Platform {
	if p == PlatformAuto {
		return CurrentPlatform()
	}
	return p
}

// Modifiers is a bitmask of shortcut modifier keys supporting the
// cross-platform ModPrimary modifier (Cmd on macOS, Ctrl on Linux/Windows).
type Modifiers uint32

const (
	ModNone    Modifiers = 0
	ModPrimary Modifiers = 1 << iota // Normalizes to ModCommand on macOS, ModCtrl elsewhere.
	ModCtrl
	ModCommand
	ModShift
	ModAlt
	ModSuper
)

// Normalize converts shortcut Modifiers to platform-resolved key.Modifiers.
func (m Modifiers) Normalize(p Platform) key.Modifiers {
	p = resolvePlatform(p)
	var out key.Modifiers
	if m&ModPrimary != 0 {
		if p == PlatformMacOS {
			out |= key.ModCommand
		} else {
			out |= key.ModCtrl
		}
	}
	if m&ModCtrl != 0 {
		out |= key.ModCtrl
	}
	if m&ModCommand != 0 {
		out |= key.ModCommand
	}
	if m&ModShift != 0 {
		out |= key.ModShift
	}
	if m&ModAlt != 0 {
		out |= key.ModAlt
	}
	if m&ModSuper != 0 {
		out |= key.ModSuper
	}
	return out
}

// FromKeyModifiers converts key.Modifiers directly into shortcut Modifiers.
func FromKeyModifiers(m key.Modifiers) Modifiers {
	var out Modifiers
	if m&key.ModCtrl != 0 {
		out |= ModCtrl
	}
	if m&key.ModCommand != 0 {
		out |= ModCommand
	}
	if m&key.ModShift != 0 {
		out |= ModShift
	}
	if m&key.ModAlt != 0 {
		out |= ModAlt
	}
	if m&key.ModSuper != 0 {
		out |= ModSuper
	}
	return out
}

// Stroke is a single key press combined with modifiers.
type Stroke struct {
	Modifiers Modifiers
	Key       key.Name
}

// IsZero reports whether the stroke has no key name.
func (s Stroke) IsZero() bool {
	return s.Key == ""
}

// Chord is a single-stroke shortcut or a two-stroke chord (e.g. Ctrl+K Ctrl+C).
type Chord struct {
	First  Stroke
	Second Stroke
}

// NewChord creates a single-stroke Chord.
func NewChord(mods Modifiers, name key.Name) Chord {
	return Chord{
		First: Stroke{Modifiers: mods, Key: name},
	}
}

// NewTwoChord creates a two-stroke Chord (First followed by Second).
func NewTwoChord(m1 Modifiers, k1 key.Name, m2 Modifiers, k2 key.Name) Chord {
	return Chord{
		First:  Stroke{Modifiers: m1, Key: k1},
		Second: Stroke{Modifiers: m2, Key: k2},
	}
}

// IsTwoStroke reports whether the chord requires two sequential keystrokes.
func (c Chord) IsTwoStroke() bool {
	return c.Second.Key != ""
}

// Binding associates a Chord in a Scope with an action ID and callback.
type Binding struct {
	ID          string
	Scope       Scope
	Chord       Chord
	Label       string
	Description string
	Handler     func()
}

// ErrConflict is returned (wrapped in *ConflictError) when registering a
// binding whose normalized chord collides with an existing binding in the
// same scope.
var ErrConflict = errors.New("shortcut: binding conflict")

// Conflict describes a collision between two bindings in the same scope.
type Conflict struct {
	ExistingID string
	NewID      string
	Scope      Scope
	Chord      Chord
}

// ConflictError wraps ErrConflict with structured Conflict details.
type ConflictError struct {
	Conflict Conflict
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("shortcut conflict in scope %q: %q collides with %q",
		e.Conflict.Scope, e.Conflict.NewID, e.Conflict.ExistingID)
}

func (e *ConflictError) Unwrap() error {
	return ErrConflict
}

// MatchResult describes the outcome of Registry.Dispatch.
type MatchResult uint8

const (
	// MatchNone indicates the key event did not match any binding.
	MatchNone MatchResult = iota
	// MatchPending indicates the first stroke of a two-stroke chord matched
	// and the registry is awaiting the second stroke.
	MatchPending
	// MatchTriggered indicates a binding matched and its Handler (if non-nil) ran.
	MatchTriggered
)

// DefaultChordTimeout is the maximum interval allowed between the first and
// second strokes of a two-stroke chord.
const DefaultChordTimeout = 1500 * time.Millisecond

type lookupKey struct {
	scope Scope
	mods  key.Modifiers
	name  key.Name
}

type twoLookupKey struct {
	scope Scope
	mods1 key.Modifiers
	name1 key.Name
	mods2 key.Modifiers
	name2 key.Name
}

// Registry stores global and scoped keyboard shortcuts and dispatches key
// events with zero heap allocations on lookup and dispatch.
type Registry struct {
	platform     Platform
	chordTimeout time.Duration

	bindings  []Binding
	singleIdx map[lookupKey]int
	chordIdx  map[twoLookupKey]int
	prefixIdx map[lookupKey]int // counts two-stroke chords starting with key

	pending      bool
	pendingScope Scope
	pendingMods  key.Modifiers
	pendingName  key.Name
	pendingAt    time.Time
}

// NewRegistry returns an initialized Registry for platform (use PlatformAuto
// for the current host OS).
func NewRegistry(platform Platform) *Registry {
	return &Registry{
		platform:     resolvePlatform(platform),
		chordTimeout: DefaultChordTimeout,
		singleIdx:    make(map[lookupKey]int, 32),
		chordIdx:     make(map[twoLookupKey]int, 16),
		prefixIdx:    make(map[lookupKey]int, 16),
	}
}

// Platform returns the resolved Platform used for normalization and formatting.
func (r *Registry) Platform() Platform {
	return r.platform
}

// SetChordTimeout configures the timeout for two-stroke chords.
// Non-positive durations revert to DefaultChordTimeout.
func (r *Registry) SetChordTimeout(d time.Duration) {
	if d <= 0 {
		r.chordTimeout = DefaultChordTimeout
		return
	}
	r.chordTimeout = d
}

// ClearPending cancels any in-progress two-stroke chord prefix.
func (r *Registry) ClearPending() {
	r.pending = false
	r.pendingScope = ScopeGlobal
	r.pendingMods = 0
	r.pendingName = ""
	r.pendingAt = time.Time{}
}

// HasPending reports whether the registry is waiting for the second stroke
// of a two-stroke chord.
func (r *Registry) HasPending() bool {
	return r.pending
}

// Register adds b to the registry after checking for same-scope conflicts
// (including prefix/single-stroke ambiguity).
func (r *Registry) Register(b Binding) error {
	if b.Chord.First.IsZero() {
		return errors.New("shortcut: empty first stroke")
	}
	m1 := b.Chord.First.Modifiers.Normalize(r.platform)
	k1 := normalizeKeyName(b.Chord.First.Key)

	if !b.Chord.IsTwoStroke() {
		lk := lookupKey{scope: b.Scope, mods: m1, name: k1}
		if idx, exists := r.singleIdx[lk]; exists {
			return &ConflictError{Conflict: Conflict{
				ExistingID: r.bindings[idx].ID,
				NewID:      b.ID,
				Scope:      b.Scope,
				Chord:      b.Chord,
			}}
		}
		if r.prefixIdx[lk] > 0 {
			existing := r.findPrefixOwner(b.Scope, m1, k1)
			return &ConflictError{Conflict: Conflict{
				ExistingID: existing,
				NewID:      b.ID,
				Scope:      b.Scope,
				Chord:      b.Chord,
			}}
		}
		idx := len(r.bindings)
		r.bindings = append(r.bindings, b)
		r.singleIdx[lk] = idx
		return nil
	}

	m2 := b.Chord.Second.Modifiers.Normalize(r.platform)
	k2 := normalizeKeyName(b.Chord.Second.Key)
	pk := lookupKey{scope: b.Scope, mods: m1, name: k1}
	if idx, exists := r.singleIdx[pk]; exists {
		return &ConflictError{Conflict: Conflict{
			ExistingID: r.bindings[idx].ID,
			NewID:      b.ID,
			Scope:      b.Scope,
			Chord:      b.Chord,
		}}
	}
	tk := twoLookupKey{scope: b.Scope, mods1: m1, name1: k1, mods2: m2, name2: k2}
	if idx, exists := r.chordIdx[tk]; exists {
		return &ConflictError{Conflict: Conflict{
			ExistingID: r.bindings[idx].ID,
			NewID:      b.ID,
			Scope:      b.Scope,
			Chord:      b.Chord,
		}}
	}

	idx := len(r.bindings)
	r.bindings = append(r.bindings, b)
	r.chordIdx[tk] = idx
	r.prefixIdx[pk]++
	return nil
}

// Unregister removes the binding with id and rebuilds indices. Returns true if removed.
func (r *Registry) Unregister(id string) bool {
	removed := false
	n := 0
	for i := range r.bindings {
		if r.bindings[i].ID == id {
			removed = true
			continue
		}
		r.bindings[n] = r.bindings[i]
		n++
	}
	if !removed {
		return false
	}
	for i := n; i < len(r.bindings); i++ {
		r.bindings[i] = Binding{}
	}
	r.bindings = r.bindings[:n]
	r.rebuildIndices()
	return true
}

// Len returns the number of registered bindings.
func (r *Registry) Len() int {
	return len(r.bindings)
}

// Lookup resolves a single-stroke shortcut in activeScope, falling back to
// ScopeGlobal. Zero heap allocations.
func (r *Registry) Lookup(activeScope Scope, mods key.Modifiers, name key.Name) (Binding, bool) {
	k := normalizeKeyName(name)
	if activeScope != ScopeGlobal {
		if idx, ok := r.singleIdx[lookupKey{scope: activeScope, mods: mods, name: k}]; ok {
			return r.bindings[idx], true
		}
	}
	if idx, ok := r.singleIdx[lookupKey{scope: ScopeGlobal, mods: mods, name: k}]; ok {
		return r.bindings[idx], true
	}
	return Binding{}, false
}

// Dispatch processes a key.Event in activeScope at timestamp now.
// Only key.Press events are dispatched. Zero heap allocations on every path.
func (r *Registry) Dispatch(activeScope Scope, ev key.Event, now time.Time) (Binding, MatchResult) {
	if ev.State != key.Press || ev.Name == "" {
		return Binding{}, MatchNone
	}
	k := normalizeKeyName(ev.Name)

	// Check pending two-stroke chord first.
	if r.pending {
		expired := !r.pendingAt.IsZero() && !now.IsZero() && now.Sub(r.pendingAt) > r.chordTimeout
		if !expired {
			m1, n1 := r.pendingMods, r.pendingName
			r.ClearPending()
			if activeScope != ScopeGlobal {
				tk := twoLookupKey{scope: activeScope, mods1: m1, name1: n1, mods2: ev.Modifiers, name2: k}
				if idx, ok := r.chordIdx[tk]; ok {
					b := r.bindings[idx]
					if b.Handler != nil {
						b.Handler()
					}
					return b, MatchTriggered
				}
			}
			tk := twoLookupKey{scope: ScopeGlobal, mods1: m1, name1: n1, mods2: ev.Modifiers, name2: k}
			if idx, ok := r.chordIdx[tk]; ok {
				b := r.bindings[idx]
				if b.Handler != nil {
					b.Handler()
				}
				return b, MatchTriggered
			}
			return Binding{}, MatchNone
		}
		r.ClearPending()
	}

	// Check single-stroke exact scope first.
	if activeScope != ScopeGlobal {
		lk := lookupKey{scope: activeScope, mods: ev.Modifiers, name: k}
		if idx, ok := r.singleIdx[lk]; ok {
			b := r.bindings[idx]
			if b.Handler != nil {
				b.Handler()
			}
			return b, MatchTriggered
		}
		if r.prefixIdx[lk] > 0 {
			r.pending = true
			r.pendingScope = activeScope
			r.pendingMods = ev.Modifiers
			r.pendingName = k
			r.pendingAt = now
			return Binding{}, MatchPending
		}
	}

	// Fall back to ScopeGlobal.
	glk := lookupKey{scope: ScopeGlobal, mods: ev.Modifiers, name: k}
	if idx, ok := r.singleIdx[glk]; ok {
		b := r.bindings[idx]
		if b.Handler != nil {
			b.Handler()
		}
		return b, MatchTriggered
	}
	if r.prefixIdx[glk] > 0 {
		r.pending = true
		r.pendingScope = ScopeGlobal
		r.pendingMods = ev.Modifiers
		r.pendingName = k
		r.pendingAt = now
		return Binding{}, MatchPending
	}

	return Binding{}, MatchNone
}

// FormatLabel returns a human-readable platform label for chord
// (e.g. "Ctrl+Shift+P" on Linux/Windows, "Cmd+Shift+P" on macOS).
func (r *Registry) FormatLabel(c Chord) string {
	return FormatChord(c, r.platform)
}

// FormatChord formats a single- or two-stroke Chord for platform p.
func FormatChord(c Chord, p Platform) string {
	var buf [64]byte
	out := AppendChordLabel(buf[:0], c, p)
	return string(out)
}

// FormatStroke formats a single Stroke for platform p.
func FormatStroke(s Stroke, p Platform) string {
	var buf [32]byte
	out := appendStrokeLabel(buf[:0], s, resolvePlatform(p))
	return string(out)
}

// AppendChordLabel appends a human-readable label for c to dst without
// allocating when dst has sufficient capacity.
func AppendChordLabel(dst []byte, c Chord, p Platform) []byte {
	rp := resolvePlatform(p)
	dst = appendStrokeLabel(dst, c.First, rp)
	if c.IsTwoStroke() {
		dst = append(dst, ' ')
		dst = appendStrokeLabel(dst, c.Second, rp)
	}
	return dst
}

func appendStrokeLabel(dst []byte, s Stroke, p Platform) []byte {
	mods := s.Modifiers.Normalize(p)
	if mods&key.ModCtrl != 0 {
		dst = append(dst, "Ctrl+"...)
	}
	if mods&key.ModCommand != 0 {
		dst = append(dst, "Cmd+"...)
	}
	if mods&key.ModAlt != 0 {
		if p == PlatformMacOS {
			dst = append(dst, "Option+"...)
		} else {
			dst = append(dst, "Alt+"...)
		}
	}
	if mods&key.ModShift != 0 {
		dst = append(dst, "Shift+"...)
	}
	if mods&key.ModSuper != 0 {
		if p == PlatformWindows {
			dst = append(dst, "Win+"...)
		} else {
			dst = append(dst, "Super+"...)
		}
	}
	dst = append(dst, string(normalizeKeyName(s.Key))...)
	return dst
}

func (r *Registry) findPrefixOwner(scope Scope, mods key.Modifiers, name key.Name) string {
	for i := range r.bindings {
		b := &r.bindings[i]
		if b.Scope == scope && b.Chord.IsTwoStroke() {
			if b.Chord.First.Modifiers.Normalize(r.platform) == mods &&
				normalizeKeyName(b.Chord.First.Key) == name {
				return b.ID
			}
		}
	}
	return ""
}

func (r *Registry) rebuildIndices() {
	clear(r.singleIdx)
	clear(r.chordIdx)
	clear(r.prefixIdx)
	for i := range r.bindings {
		b := &r.bindings[i]
		m1 := b.Chord.First.Modifiers.Normalize(r.platform)
		k1 := normalizeKeyName(b.Chord.First.Key)
		if !b.Chord.IsTwoStroke() {
			r.singleIdx[lookupKey{scope: b.Scope, mods: m1, name: k1}] = i
		} else {
			m2 := b.Chord.Second.Modifiers.Normalize(r.platform)
			k2 := normalizeKeyName(b.Chord.Second.Key)
			r.chordIdx[twoLookupKey{scope: b.Scope, mods1: m1, name1: k1, mods2: m2, name2: k2}] = i
			r.prefixIdx[lookupKey{scope: b.Scope, mods: m1, name: k1}]++
		}
	}
}

// normalizeKeyName uppercases single ASCII lowercase letters without allocating
// when the name is already uppercase (as produced by santokki's key events).
func normalizeKeyName(name key.Name) key.Name {
	if len(name) == 1 {
		c := name[0]
		if c >= 'a' && c <= 'z' {
			return asciiUpperNames[c-'a']
		}
		return name
	}
	// Multi-byte or special names (e.g. "Return", "Space", "F1"): return as-is
	// unless all lowercase ASCII letters would need normalization.
	if strings.EqualFold(string(name), "esc") {
		return key.NameEscape
	}
	return name
}

// Pre-allocated single-letter uppercase key.Name table ensures zero allocations
// even when callers pass lowercase letters like "p" or "s".
var asciiUpperNames = [26]key.Name{
	"A", "B", "C", "D", "E", "F", "G", "H", "I", "J", "K", "L", "M",
	"N", "O", "P", "Q", "R", "S", "T", "U", "V", "W", "X", "Y", "Z",
}
