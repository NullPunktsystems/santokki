// SPDX-License-Identifier: Apache-2.0

package stk

import (
	"os"
	"sync"
	"time"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/widget/material"
)

// LiveView loads a .stk file from disk and automatically hot-reloads whenever
// the file's modification time changes. If a live edit has a syntax error,
// LiveView keeps rendering the last valid compiled View and exposes the error
// via LastError().
type LiveView struct {
	mu      sync.Mutex
	path    string
	modTime time.Time
	view    *View
	lastErr error
}

// File creates a LiveView backed by the .stk file at path.
func File(path string) *LiveView {
	lv := &LiveView{path: path}
	lv.Reload()
	return lv
}

// Reload checks the file's mtime and recompiles if changed. Returns true if
// a new View was compiled.
func (lv *LiveView) Reload() bool {
	if lv == nil || lv.path == "" {
		return false
	}
	lv.mu.Lock()
	defer lv.mu.Unlock()

	info, err := os.Stat(lv.path)
	if err != nil {
		lv.lastErr = err
		return false
	}
	if lv.view != nil && info.ModTime().Equal(lv.modTime) {
		return false
	}
	raw, err := os.ReadFile(lv.path)
	if err != nil {
		lv.lastErr = err
		return false
	}
	parsed, err := Parse(string(raw))
	if err != nil {
		lv.lastErr = err
		return false
	}
	lv.view = parsed
	lv.modTime = info.ModTime()
	lv.lastErr = nil
	return true
}

// View returns the currently active compiled View (may be nil if initial load failed).
func (lv *LiveView) View() *View {
	lv.mu.Lock()
	defer lv.mu.Unlock()
	return lv.view
}

// LastError returns the most recent file-read or parse error, if any.
func (lv *LiveView) LastError() error {
	lv.mu.Lock()
	defer lv.mu.Unlock()
	return lv.lastErr
}

// Layout checks for live file changes and renders the active View.
func (lv *LiveView) Layout(gtx layout.Context, th *material.Theme, state State, actions Actions, slots Slots) layout.Dimensions {
	lv.Reload()
	v := lv.View()
	if v == nil {
		return layout.Dimensions{}
	}
	return v.Layout(gtx, th, state, actions, slots)
}
