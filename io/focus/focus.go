// SPDX-License-Identifier: Unlicense OR MIT

// Package focus provides deterministic Tab/Shift+Tab keyboard focus traversal,
// modal focus trapping, and focus-ring state for immediate-mode Santokki UIs.
package focus

import (
	"image"
	"sync"

	"github.com/NullPunktsystems/santokki/io/event"
	"github.com/NullPunktsystems/santokki/io/key"
)

// Entry describes a focusable widget registered during the current frame.
type Entry struct {
	Tag       event.Tag
	Bounds    image.Rectangle
	TabIndex  int
	Disabled  bool
	TrapScope int
}

// RingState describes the visual focus ring to render for the focused widget.
type RingState struct {
	Tag     event.Tag
	Bounds  image.Rectangle
	Visible bool
}

// Manager tracks per-frame focusable widgets, deterministic Tab/Shift+Tab
// ordering, modal focus traps, and keyboard focus-ring visibility.
// Steady-state frames perform 0 heap allocations. Safe for concurrent use.
type Manager struct {
	mu          sync.RWMutex
	entries     []Entry
	order       []int // sorted indices into entries
	trapStack   []int
	activeTrap  int
	focused     event.Tag
	ringVisible bool
	orderDirty  bool
}

// BeginFrame resets per-frame registration slices while preserving capacity
// and the currently focused tag across frames.
func (m *Manager) BeginFrame() {
	m.mu.Lock()
	m.entries = m.entries[:0]
	m.order = m.order[:0]
	m.trapStack = m.trapStack[:0]
	m.activeTrap = 0
	m.orderDirty = true
	m.mu.Unlock()
}

// Register registers a focusable widget in the current frame.
func (m *Manager) Register(tag event.Tag, bounds image.Rectangle, tabIndex int, disabled bool) {
	if tag == nil {
		return
	}
	m.mu.Lock()
	scope := 0
	if len(m.trapStack) > 0 {
		scope = m.trapStack[len(m.trapStack)-1]
	}
	m.entries = append(m.entries, Entry{
		Tag:       tag,
		Bounds:    bounds,
		TabIndex:  tabIndex,
		Disabled:  disabled,
		TrapScope: scope,
	})
	m.orderDirty = true
	m.mu.Unlock()
}

// PushTrap enters a modal focus trap scope (scopeID > 0). While any trap is
// registered in a frame, Tab/Shift+Tab cycles strictly within the topmost trap.
func (m *Manager) PushTrap(scopeID int) {
	if scopeID <= 0 {
		return
	}
	m.mu.Lock()
	m.trapStack = append(m.trapStack, scopeID)
	m.activeTrap = scopeID
	m.orderDirty = true
	m.mu.Unlock()
}

// PopTrap exits the current modal focus trap scope.
func (m *Manager) PopTrap() {
	m.mu.Lock()
	if len(m.trapStack) > 0 {
		m.trapStack = m.trapStack[:len(m.trapStack)-1]
	}
	m.mu.Unlock()
}

// Focus explicitly moves focus to tag. keyboard controls whether the focus
// ring should be drawn (true for Tab/keyboard, false for pointer click).
func (m *Manager) Focus(tag event.Tag, keyboard bool) {
	m.mu.Lock()
	m.focused = tag
	m.ringVisible = keyboard && tag != nil
	m.mu.Unlock()
}

// Blur clears focus and hides the focus ring.
func (m *Manager) Blur() {
	m.mu.Lock()
	m.focused = nil
	m.ringVisible = false
	m.mu.Unlock()
}

// Focused returns the currently focused tag, or nil.
func (m *Manager) Focused() event.Tag {
	m.mu.RLock()
	t := m.focused
	m.mu.RUnlock()
	return t
}

// IsFocused reports whether tag currently holds focus.
func (m *Manager) IsFocused(tag event.Tag) bool {
	if tag == nil {
		return false
	}
	m.mu.RLock()
	ok := m.focused == tag
	m.mu.RUnlock()
	return ok
}

// Ring returns the visual focus ring state for the currently focused widget.
func (m *Manager) Ring() RingState {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.focused == nil || !m.ringVisible {
		return RingState{}
	}
	for i := range m.entries {
		if m.entries[i].Tag == m.focused && !m.entries[i].Disabled {
			return RingState{
				Tag:     m.focused,
				Bounds:  m.entries[i].Bounds,
				Visible: true,
			}
		}
	}
	return RingState{}
}

// rebuildOrderLocked computes deterministic Tab traversal order without allocations:
// positive TabIndex ascending first, then TabIndex==0 in registration order.
// Entries with TabIndex < 0 or Disabled or outside activeTrap are skipped.
func (m *Manager) rebuildOrderLocked() {
	if !m.orderDirty {
		return
	}
	m.order = m.order[:0]
	for i := range m.entries {
		e := &m.entries[i]
		if e.Disabled || e.TabIndex < 0 {
			continue
		}
		if m.activeTrap > 0 && e.TrapScope != m.activeTrap {
			continue
		}
		m.order = append(m.order, i)
	}
	// Stable insertion sort (0 allocs; fast for typical UI focus counts).
	for i := 1; i < len(m.order); i++ {
		idx := m.order[i]
		ti := m.entries[idx].TabIndex
		j := i - 1
		for j >= 0 {
			tj := m.entries[m.order[j]].TabIndex
			if !tabLess(ti, tj) {
				break
			}
			m.order[j+1] = m.order[j]
			j--
		}
		m.order[j+1] = idx
	}
	m.orderDirty = false
}

// tabLess orders positive TabIndex values before 0, and smaller positive values first.
func tabLess(a, b int) bool {
	if a > 0 && b > 0 {
		return a < b
	}
	return a > 0 && b == 0
}

func (m *Manager) stepLocked(delta int) event.Tag {
	m.rebuildOrderLocked()
	n := len(m.order)
	if n == 0 {
		m.focused = nil
		m.ringVisible = false
		return nil
	}
	curPos := -1
	for i, idx := range m.order {
		if m.entries[idx].Tag == m.focused {
			curPos = i
			break
		}
	}
	var nextPos int
	if curPos < 0 {
		if delta >= 0 {
			nextPos = 0
		} else {
			nextPos = n - 1
		}
	} else {
		nextPos = (curPos + delta) % n
		if nextPos < 0 {
			nextPos += n
		}
	}
	m.focused = m.entries[m.order[nextPos]].Tag
	m.ringVisible = true
	return m.focused
}

// Next advances focus to the next focusable widget (Tab).
func (m *Manager) Next() event.Tag {
	m.mu.Lock()
	t := m.stepLocked(+1)
	m.mu.Unlock()
	return t
}

// Prev moves focus to the previous focusable widget (Shift+Tab).
func (m *Manager) Prev() event.Tag {
	m.mu.Lock()
	t := m.stepLocked(-1)
	m.mu.Unlock()
	return t
}

// HandleKey processes Tab and Shift+Tab key press events, updating focus and
// returning (true, newFocusedTag) if focus changed.
func (m *Manager) HandleKey(ev key.Event) (changed bool, focused event.Tag) {
	if ev.State != key.Press || ev.Name != key.NameTab {
		return false, m.Focused()
	}
	if ev.Modifiers.Contain(key.ModCtrl) || ev.Modifiers.Contain(key.ModAlt) || ev.Modifiers.Contain(key.ModSuper) {
		return false, m.Focused()
	}
	m.mu.Lock()
	prev := m.focused
	var next event.Tag
	if ev.Modifiers.Contain(key.ModShift) {
		next = m.stepLocked(-1)
	} else {
		next = m.stepLocked(+1)
	}
	m.mu.Unlock()
	return next != prev || next != nil, next
}
