// SPDX-License-Identifier: Apache-2.0

package stk

import (
	"fmt"
	"image"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/widget/material"
)

const defaultReloadInterval = 200 * time.Millisecond

// ProjectSchema describes all screens and merged typed data/actions/bindings/slots
// discovered across a multi-file .stk Project. Used by cmd/stk-gen.
type ProjectSchema struct {
	Screens  []string
	Defaults State
	Actions  []string
	Bindings []string
	Slots    []string
}

// Project manages a multi-file directory or fs.FS of .stk screens and partials
// with shared `--- style` inheritance, compile-time `<include src="..." />`
// composition, shared State/backdrop propagation, and per-file mtime hot-reload.
type Project struct {
	mu           sync.RWMutex
	dir          string
	fsys         fs.FS
	root         string
	screens      map[string]*View
	screenPaths  map[string]string // screenName -> relPath
	rawFiles     map[string]string // relPath -> raw .stk content
	modTimes     map[string]time.Time
	includes     map[string]map[string]struct{} // relPath -> set of included relPaths
	sharedStyles map[string]StyleRule

	state       State
	binding     *StructBinding
	backdrop    *image.RGBA
	extBackdrop *paint.ExternalImageHandle
	vpRuntime   *viewportRuntime
	lastErr     error
	lastCheck   time.Time
}

// LoadDir discovers and compiles all **/*.stk files under dir on disk, enabling
// automatic per-file mtime hot-reload.
func LoadDir(dir string) (*Project, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, fmt.Errorf("stk: LoadDir requires a non-empty directory")
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("stk: resolve dir %q: %w", dir, err)
	}
	info, err := os.Stat(absDir)
	if err != nil {
		return nil, fmt.Errorf("stk: stat dir %q: %w", dir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("stk: %q is not a directory", dir)
	}
	p := &Project{
		dir:          absDir,
		screens:      make(map[string]*View),
		screenPaths:  make(map[string]string),
		rawFiles:     make(map[string]string),
		modTimes:     make(map[string]time.Time),
		includes:     make(map[string]map[string]struct{}),
		sharedStyles: make(map[string]StyleRule),
		state:        make(State),
	}
	if err := p.loadAllFromDisk(); err != nil {
		return nil, err
	}
	return p, nil
}

// LoadFS discovers and compiles all **/*.stk files under root inside fsys
// (for example, an embed.FS).
func LoadFS(fsys fs.FS, root string) (*Project, error) {
	if fsys == nil {
		return nil, fmt.Errorf("stk: LoadFS requires a non-nil fs.FS")
	}
	cleanRoot := path.Clean(strings.ReplaceAll(root, "\\", "/"))
	if cleanRoot == "" || cleanRoot == "/" {
		cleanRoot = "."
	}
	p := &Project{
		fsys:         fsys,
		root:         cleanRoot,
		screens:      make(map[string]*View),
		screenPaths:  make(map[string]string),
		rawFiles:     make(map[string]string),
		modTimes:     make(map[string]time.Time),
		includes:     make(map[string]map[string]struct{}),
		sharedStyles: make(map[string]StyleRule),
		state:        make(State),
	}
	if err := p.loadAllFromFS(); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *Project) loadAllFromDisk() error {
	rawFiles := make(map[string]string)
	modTimes := make(map[string]time.Time)

	err := filepath.WalkDir(p.dir, func(fullPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if !strings.EqualFold(filepath.Ext(d.Name()), ".stk") {
			return nil
		}
		rel, err := filepath.Rel(p.dir, fullPath)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(fullPath)
		if err != nil {
			return err
		}
		rawFiles[rel] = string(data)
		modTimes[rel] = info.ModTime()
		return nil
	})
	if err != nil {
		return fmt.Errorf("stk: walk %q: %w", p.dir, err)
	}
	if len(rawFiles) == 0 {
		return fmt.Errorf("stk: no .stk files found in %q", p.dir)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.rawFiles = rawFiles
	p.modTimes = modTimes
	return p.compileAllLocked()
}

func (p *Project) loadAllFromFS() error {
	rawFiles := make(map[string]string)
	err := fs.WalkDir(p.fsys, p.root, func(fullPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if !strings.EqualFold(path.Ext(d.Name()), ".stk") {
			return nil
		}
		rel := fullPath
		if p.root != "." {
			rel = strings.TrimPrefix(fullPath, p.root+"/")
		}
		rel = path.Clean(rel)
		data, err := fs.ReadFile(p.fsys, fullPath)
		if err != nil {
			return err
		}
		rawFiles[rel] = string(data)
		return nil
	})
	if err != nil {
		return fmt.Errorf("stk: walk fs %q: %w", p.root, err)
	}
	if len(rawFiles) == 0 {
		return fmt.Errorf("stk: no .stk files found in fs root %q", p.root)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.rawFiles = rawFiles
	return p.compileAllLocked()
}

func screenNameFromRel(rel string) string {
	return strings.TrimSuffix(rel, path.Ext(rel))
}

func isStyleProviderFile(rel string) bool {
	base := strings.ToLower(path.Base(rel))
	return base == "theme.stk" || base == "styles.stk"
}

func (p *Project) rebuildSharedStylesLocked() {
	styles := make(map[string]StyleRule)
	keys := make([]string, 0, len(p.rawFiles))
	for rel := range p.rawFiles {
		keys = append(keys, rel)
	}
	sort.Strings(keys)

	// Pass 1: general .stk files export their --- style blocks.
	for _, rel := range keys {
		if isStyleProviderFile(rel) {
			continue
		}
		sections, err := splitSections(p.rawFiles[rel])
		if err != nil {
			continue
		}
		if sSec, ok := sections["style"]; ok {
			parseStyleSection(sSec, styles)
		}
	}
	// Pass 2: theme.stk / styles.stk take canonical project-level precedence
	// (while each file's own local --- style still overrides during compileFileLocked).
	for _, rel := range keys {
		if !isStyleProviderFile(rel) {
			continue
		}
		sections, err := splitSections(p.rawFiles[rel])
		if err != nil {
			continue
		}
		if sSec, ok := sections["style"]; ok {
			parseStyleSection(sSec, styles)
		}
	}
	p.sharedStyles = styles
}

func (p *Project) compileAllLocked() error {
	p.rebuildSharedStylesLocked()

	keys := make([]string, 0, len(p.rawFiles))
	for rel := range p.rawFiles {
		keys = append(keys, rel)
	}
	sort.Strings(keys)

	nextScreens := make(map[string]*View, len(keys))
	nextPaths := make(map[string]string, len(keys))
	nextIncludes := make(map[string]map[string]struct{}, len(keys))

	for _, rel := range keys {
		v, deps, err := p.compileFileLocked(rel)
		if err != nil {
			return err
		}
		name := screenNameFromRel(rel)
		nextScreens[name] = v
		nextPaths[name] = rel
		nextIncludes[rel] = deps
		for k, val := range v.defaults {
			if _, exists := p.state[k]; !exists {
				p.state[k] = val
			}
		}
	}
	p.screens = nextScreens
	p.screenPaths = nextPaths
	p.includes = nextIncludes
	p.lastErr = nil
	return nil
}

func (p *Project) compileFileLocked(rel string) (*View, map[string]struct{}, error) {
	raw, ok := p.rawFiles[rel]
	if !ok {
		return nil, nil, fmt.Errorf("stk: file %q not found in project", rel)
	}
	deps := make(map[string]struct{})
	resolve := func(incSrc string) (string, string, error) {
		target, err := resolveProjectInclude(rel, incSrc, p.rawFiles)
		if err != nil {
			return "", "", err
		}
		deps[target] = struct{}{}
		return target, p.rawFiles[target], nil
	}

	sections, err := splitSections(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("stk: parse %s: %w", rel, err)
	}

	v := &View{
		defaults:    make(State),
		styles:      make(map[string]StyleRule, len(p.sharedStyles)),
		nodes:       make([]Node, 1, 32),
		scratch:     make([]byte, 0, 256),
		backdrop:    p.backdrop,
		extBackdrop: p.extBackdrop,
		vpRuntime:   p.vpRuntime,
	}
	for k, rule := range p.sharedStyles {
		v.styles[k] = rule
	}
	v.nodes[0] = Node{Kind: TagRoot, FirstChild: -1, NextSibling: -1}

	if dataSec, ok := sections["data"]; ok {
		parseDataSection(dataSec, v.defaults)
	}
	// Local file --- style overrides shared project styles.
	if styleSec, ok := sections["style"]; ok {
		parseStyleSection(styleSec, v.styles)
	}
	if uiSec, ok := sections["ui"]; ok {
		if err := v.parseUISectionWithIncludes(uiSec, resolve, []string{rel}); err != nil {
			return nil, nil, fmt.Errorf("stk: compile %s: %w", rel, err)
		}
	} else if len(sections) == 0 && strings.Contains(raw, "<") {
		if err := v.parseUISectionWithIncludes(raw, resolve, []string{rel}); err != nil {
			return nil, nil, fmt.Errorf("stk: compile %s: %w", rel, err)
		}
	}

	v.allocateWidgetPool()
	return v, deps, nil
}

// resolveProjectInclude validates incSrc against path traversal and resolves it
// against the project's known .stk files.
func resolveProjectInclude(currentRel, incSrc string, files map[string]string) (string, error) {
	src := strings.TrimSpace(incSrc)
	if src == "" {
		return "", fmt.Errorf("stk: empty <include> src in %s", currentRel)
	}
	if strings.Contains(src, "\\") || strings.HasPrefix(src, "/") || strings.Contains(src, ":") {
		return "", fmt.Errorf("stk: invalid <include> path %q (absolute or unsafe path rejected)", incSrc)
	}
	for _, seg := range strings.Split(src, "/") {
		if seg == ".." {
			return "", fmt.Errorf("stk: path traversal rejected in <include src=%q>", incSrc)
		}
	}
	if !strings.EqualFold(path.Ext(src), ".stk") {
		src += ".stk"
	}

	// 1. Try relative to current file's directory.
	curDir := path.Dir(currentRel)
	if curDir != "." && curDir != "" {
		cand := path.Clean(path.Join(curDir, src))
		if !strings.HasPrefix(cand, "../") && cand != ".." {
			if _, ok := files[cand]; ok {
				return cand, nil
			}
		}
	}
	// 2. Try relative to project root.
	rootCand := path.Clean(src)
	if strings.HasPrefix(rootCand, "../") || rootCand == ".." || strings.HasPrefix(rootCand, "/") {
		return "", fmt.Errorf("stk: path traversal rejected in <include src=%q>", incSrc)
	}
	if _, ok := files[rootCand]; ok {
		return rootCand, nil
	}
	return "", fmt.Errorf("stk: <include src=%q> not found in project (from %s)", incSrc, currentRel)
}

func scanDiskSTKStats(dir string) map[string]time.Time {
	stats := make(map[string]time.Time)
	_ = filepath.WalkDir(dir, func(fullPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return nil
		}
		if !strings.EqualFold(filepath.Ext(d.Name()), ".stk") {
			return nil
		}
		rel, err := filepath.Rel(dir, fullPath)
		if err != nil {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		stats[filepath.ToSlash(rel)] = info.ModTime()
		return nil
	})
	return stats
}

// Reload checks per-file mtimes on disk (for LoadDir projects) and recompiles
// ONLY changed .stk files plus any screens that <include> them (or all screens
// if theme.stk / styles.stk changed). Returns the list of reloaded screen names.
func (p *Project) Reload() []string {
	if p == nil || p.dir == "" {
		return nil
	}
	diskStats := scanDiskSTKStats(p.dir)

	p.mu.Lock()
	defer p.mu.Unlock()

	changed := make(map[string]bool)
	themeChanged := false

	for rel, mt := range diskStats {
		prevMT, existed := p.modTimes[rel]
		if !existed || !mt.Equal(prevMT) {
			data, err := os.ReadFile(filepath.Join(p.dir, filepath.FromSlash(rel)))
			if err != nil {
				p.lastErr = err
				continue
			}
			p.rawFiles[rel] = string(data)
			p.modTimes[rel] = mt
			changed[rel] = true
			if isStyleProviderFile(rel) {
				themeChanged = true
			}
		}
	}

	// Detect deleted files.
	for rel := range p.rawFiles {
		if _, ok := diskStats[rel]; !ok {
			delete(p.rawFiles, rel)
			delete(p.modTimes, rel)
			delete(p.includes, rel)
			name := screenNameFromRel(rel)
			delete(p.screens, name)
			delete(p.screenPaths, name)
			if isStyleProviderFile(rel) {
				themeChanged = true
			}
		}
	}

	if len(changed) == 0 && !themeChanged {
		return nil
	}

	if themeChanged {
		if err := p.compileAllLocked(); err != nil {
			p.lastErr = err
			return nil
		}
		names := make([]string, 0, len(p.screens))
		for k := range p.screens {
			names = append(names, k)
		}
		sort.Strings(names)
		return names
	}

	// Rebuild shared styles in case a changed file modified a --- style block.
	p.rebuildSharedStylesLocked()

	// Transitive closure: reload changed files and any screen that <include>s them.
	toRecompile := make(map[string]bool, len(changed))
	for rel := range changed {
		toRecompile[rel] = true
	}
	progress := true
	for progress {
		progress = false
		for rel, deps := range p.includes {
			if toRecompile[rel] {
				continue
			}
			for dep := range deps {
				if toRecompile[dep] {
					toRecompile[rel] = true
					progress = true
					break
				}
			}
		}
	}

	reloaded := make([]string, 0, len(toRecompile))
	for rel := range toRecompile {
		v, deps, err := p.compileFileLocked(rel)
		if err != nil {
			p.lastErr = err
			continue
		}
		name := screenNameFromRel(rel)
		p.screens[name] = v
		p.screenPaths[name] = rel
		p.includes[rel] = deps
		reloaded = append(reloaded, name)
	}
	sort.Strings(reloaded)
	if len(reloaded) > 0 {
		p.lastErr = nil
	}
	return reloaded
}

// Screen returns the compiled *View for screenName (e.g. "shell", "screens/design").
func (p *Project) Screen(name string) *View {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.screens[name]
}

// ScreenNames returns a sorted list of all screen names in the project.
func (p *Project) ScreenNames() []string {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	names := make([]string, 0, len(p.screens))
	for k := range p.screens {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

// LastError returns the most recent hot-reload or compile error, if any.
func (p *Project) LastError() error {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.lastErr
}

// State returns the shared reactive State map across all screens in the project.
func (p *Project) State() State {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.state
}

// SetState replaces the project's shared reactive State map.
func (p *Project) SetState(s State) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if s == nil {
		s = make(State)
	}
	p.state = s
}

// BindStruct binds a Go struct pointer to the project's shared State via
// stk.BindStruct and returns the active *StructBinding.
func (p *Project) BindStruct(ptr any) (*StructBinding, error) {
	if p == nil {
		return nil, fmt.Errorf("stk: nil Project")
	}
	b, err := BindStruct(ptr)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.binding = b
	p.state = b.State
	return b, nil
}

// SetBackdrop sets a software RGBA backdrop shared across all project screens.
func (p *Project) SetBackdrop(img *image.RGBA) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.backdrop = img
	for _, v := range p.screens {
		v.SetBackdrop(img)
	}
}

func (p *Project) currentBackdrop() *image.RGBA {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	img := p.backdrop
	p.mu.RUnlock()
	return img
}

// SetExternalBackdrop sets a zero-copy external GPU texture handle shared
// across all project screens.
func (p *Project) SetExternalBackdrop(handle *paint.ExternalImageHandle) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.extBackdrop = handle
	for _, v := range p.screens {
		v.SetExternalBackdrop(handle)
	}
}

func (p *Project) currentExternalBackdrop() *paint.ExternalImageHandle {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	h := p.extBackdrop
	p.mu.RUnlock()
	return h
}

func (p *Project) setViewportRuntime(rt *viewportRuntime) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.vpRuntime = rt
	for _, v := range p.screens {
		v.vpRuntime = rt
	}
}

// Layout renders screenName using the project's shared State and backdrop with
// 0 heap allocations per steady-state frame. For LoadDir projects, live mtime
// hot-reload checks are throttled to once per 200ms when gtx.Now advances.
func (p *Project) Layout(gtx layout.Context, screenName string, th *material.Theme, actions Actions, slots Slots) layout.Dimensions {
	return p.layoutWithSnapshot(gtx, screenName, th, actions, slots, nil)
}

func (p *Project) layoutWithSnapshot(gtx layout.Context, screenName string, th *material.Theme, actions Actions, slots Slots, rec *snapshotRecorder) layout.Dimensions {
	if p == nil {
		return layout.Dimensions{}
	}
	if p.dir != "" && !gtx.Now.IsZero() && gtx.Now.Sub(p.lastCheck) >= defaultReloadInterval {
		p.lastCheck = gtx.Now
		p.Reload()
	}
	p.mu.RLock()
	v := p.screens[screenName]
	st := p.state
	p.mu.RUnlock()
	if v == nil {
		return layout.Dimensions{}
	}
	return v.layoutWithSnapshot(gtx, th, st, actions, slots, rec)
}

// Schema aggregates sorted screen names and merged Defaults, Actions, Bindings,
// and Slots across every screen in the project.
func (p *Project) Schema() ProjectSchema {
	if p == nil {
		return ProjectSchema{}
	}
	p.mu.RLock()
	defer p.mu.RUnlock()

	screens := make([]string, 0, len(p.screens))
	for k := range p.screens {
		screens = append(screens, k)
	}
	sort.Strings(screens)

	defaults := make(State)
	actSet := make(map[string]struct{})
	bindSet := make(map[string]struct{})
	slotSet := make(map[string]struct{})

	for _, name := range screens {
		sc := p.screens[name].Schema()
		for k, val := range sc.Defaults {
			if _, exists := defaults[k]; !exists {
				defaults[k] = val
			}
		}
		for _, a := range sc.Actions {
			actSet[a] = struct{}{}
		}
		for _, b := range sc.Bindings {
			bindSet[b] = struct{}{}
		}
		for _, s := range sc.Slots {
			slotSet[s] = struct{}{}
		}
	}

	toSorted := func(m map[string]struct{}) []string {
		out := make([]string, 0, len(m))
		for k := range m {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}

	return ProjectSchema{
		Screens:  screens,
		Defaults: defaults,
		Actions:  toSorted(actSet),
		Bindings: toSorted(bindSet),
		Slots:    toSorted(slotSet),
	}
}
