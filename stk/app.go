// SPDX-License-Identifier: Apache-2.0

package stk

import (
	"fmt"
	"image"
	"image/color"
	"sync"
	"time"

	"github.com/NullPunktsystems/santokki/app"
	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/font/gofont"
	"github.com/NullPunktsystems/santokki/gpu"
	"github.com/NullPunktsystems/santokki/io/event"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/io/system"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/text"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget/material"
)

// AppConfig configures a self-contained Santokki .stk application window.
// Every field uses pure Go and stk types; callers never import santokki/app,
// layout, op, gpu, io, widget, unit, f32, text, or font.
type AppConfig struct {
	Title          string
	WidthDp        float32
	HeightDp       float32
	Maximized      bool
	LightTheme     bool
	LiveHUDHz      float64
	PresentMailbox bool

	// Project is the multi-file .stk project to render (preferred).
	Project *Project
	// View is an optional single compiled .stk View used when Project is nil.
	View *View
	// InitialScreen selects the initial screen name within Project. If empty,
	// "main" or "shell" or the first sorted screen name is chosen automatically.
	InitialScreen string

	// OnStart is invoked once after App is constructed and before the first frame.
	OnStart func(a *App)
	// OnAction handles on:click actions emitted by any screen in the app.
	OnAction func(a *App, ev Event)
	// OnChange handles on:change / on:select events emitted by any screen.
	OnChange func(a *App, ev Event)
	// OnViewportRender supplies a live DMABUF or RGBA frame for each <viewport>.
	OnViewportRender func(a *App, id string, physW, physH int, pxPerDp float32) ViewportFrame
	// OnViewportPointer receives pointer press/release/move/drag/enter/leave events.
	OnViewportPointer func(a *App, id string, ev PointerEvent)
	// OnViewportScroll receives scroll events inside a <viewport>.
	OnViewportScroll func(a *App, id string, ev ScrollEvent)
	// OnViewportKey receives key press/release events routed to a <viewport>.
	OnViewportKey func(a *App, id string, ev KeyEvent)
	// OnKey receives global key press/release events from anywhere in the app
	// (when an <input> editor is not actively consuming them).
	OnKey func(a *App, ev KeyEvent)
	// OnClosing is optional; return false to abort a user-initiated window close.
	OnClosing func(a *App) bool
	// OnClose is invoked when the window is destroyed or Close() completes.
	OnClose func(a *App)
}

// App owns the Santokki window, op.Ops buffer, ExternalTextureRegistry,
// material theme, reactive state, and headless/live frame loop.
type App struct {
	mu       sync.RWMutex
	frameMu  sync.Mutex
	cfg      AppConfig
	win      *app.Window
	ops      op.Ops
	reg      *gpu.ExternalTextureRegistry
	theme    *material.Theme
	router   input.Router
	vpRT     *viewportRuntime
	state    State
	screen   string
	dark     bool
	frames   uint64
	closed   bool
	headless bool
	now          time.Time
	globalKeyFlt [1]event.Filter
}

// NewApp constructs an App from cfg without launching a native OS window.
// Call StepFrame / InjectPointer / InjectScroll / InjectKey for deterministic
// headless execution and tests, or use stk.Run(cfg) to launch a live OS window.
func NewApp(cfg AppConfig) (*App, error) {
	if cfg.Project == nil && cfg.View == nil {
		return nil, fmt.Errorf("stk: AppConfig requires a non-nil Project or View")
	}
	if cfg.WidthDp <= 0 {
		cfg.WidthDp = 1280
	}
	if cfg.HeightDp <= 0 {
		cfg.HeightDp = 800
	}

	screen := cfg.InitialScreen
	var st State
	if cfg.Project != nil {
		st = cfg.Project.State()
		if screen == "" {
			names := cfg.Project.ScreenNames()
			if cfg.Project.Screen("main") != nil {
				screen = "main"
			} else if cfg.Project.Screen("shell") != nil {
				screen = "shell"
			} else if len(names) > 0 {
				screen = names[0]
			}
		}
	} else if cfg.View != nil {
		st = cfg.View.Defaults()
	}

	th := newDefaultTheme(!cfg.LightTheme)
	reg := gpu.NewExternalTextureRegistry(nil)

	a := &App{
		cfg:      cfg,
		reg:      reg,
		theme:    th,
		state:    st,
		screen:   screen,
		dark:     !cfg.LightTheme,
		headless: true,
		now:      time.Unix(1, 0),
	}
	a.globalKeyFlt[0] = key.Filter{
		Optional: key.ModCtrl | key.ModCommand | key.ModShift | key.ModAlt | key.ModSuper,
	}

	rt := &viewportRuntime{
		app:       a,
		project:   cfg.Project,
		reg:       reg,
		onRender:  cfg.OnViewportRender,
		onPointer: cfg.OnViewportPointer,
		onScroll:  cfg.OnViewportScroll,
		onKey:     cfg.OnViewportKey,
	}
	if cfg.OnAction != nil {
		cb := cfg.OnAction
		rt.onAction = func(ev Event) { cb(a, ev) }
	}
	if cfg.OnChange != nil {
		cb := cfg.OnChange
		rt.onChange = func(ev Event) { cb(a, ev) }
	}
	a.vpRT = rt

	if cfg.Project != nil {
		cfg.Project.setViewportRuntime(rt)
	}
	if cfg.View != nil {
		cfg.View.vpRuntime = rt
	}
	return a, nil
}

// Run launches a native Santokki window for cfg, runs the event/frame loop until
// the window closes, and returns any fatal window error. Run blocks the calling
// main goroutine (calling app.Main internally).
func Run(cfg AppConfig) error {
	a, err := NewApp(cfg)
	if err != nil {
		return err
	}
	a.headless = false

	w := new(app.Window)
	opts := make([]app.Option, 0, 4)
	if cfg.Title != "" {
		opts = append(opts, app.Title(cfg.Title))
	}
	if cfg.Maximized {
		opts = append(opts, app.Maximized.Option())
	} else {
		opts = append(opts, app.Size(unit.Dp(cfg.WidthDp), unit.Dp(cfg.HeightDp)))
	}
	if cfg.PresentMailbox {
		opts = append(opts, app.PresentMailbox.Option())
	}
	w.Option(opts...)
	if cfg.LiveHUDHz > 0 {
		w.SetLiveHUDRate(cfg.LiveHUDHz)
	}

	a.mu.Lock()
	a.win = w
	a.mu.Unlock()

	if cfg.OnStart != nil {
		cfg.OnStart(a)
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- a.runWindowLoop(w)
	}()

	app.Main()
	return <-errCh
}

func (a *App) finishClose() {
	a.mu.Lock()
	alreadyClosed := a.closed
	a.closed = true
	a.mu.Unlock()
	if a.reg != nil {
		a.reg.ReleaseAll()
	}
	if !alreadyClosed && a.cfg.OnClose != nil {
		a.cfg.OnClose(a)
	}
}

func (a *App) runWindowLoop(w *app.Window) error {
	defer a.finishClose()

	for {
		switch e := w.Event().(type) {
		case *app.ClosingEvent:
			if a.cfg.OnClosing != nil && !a.cfg.OnClosing(a) {
				e.Abort()
			}
		case app.DestroyEvent:
			return e.Err
		case app.FrameEvent:
			gtx := app.NewContext(&a.ops, e)
			a.renderContext(gtx)
			e.Frame(gtx.Ops)
			a.mu.RLock()
			f := a.frames
			a.mu.RUnlock()
			if a.reg != nil && f > 0 {
				a.reg.SignalFence(f)
			}
		}
	}
}

func (a *App) renderContext(gtx layout.Context) {
	a.renderContextWithSnapshot(gtx, nil)
}

func (a *App) renderContextWithSnapshot(gtx layout.Context, rec *snapshotRecorder) {
	a.mu.Lock()
	a.frames++
	frameNum := a.frames
	screen := a.screen
	th := a.theme
	st := a.state
	a.mu.Unlock()

	if a.reg != nil {
		a.reg.BeginFrame(frameNum)
	}

	if a.cfg.Project != nil {
		a.cfg.Project.layoutWithSnapshot(gtx, screen, th, nil, nil, rec)
	} else if a.cfg.View != nil {
		a.cfg.View.layoutWithSnapshot(gtx, th, st, nil, nil, rec)
	}

	if a.cfg.OnKey != nil {
		for {
			ev, ok := gtx.Event(a.globalKeyFlt[:]...)
			if !ok {
				break
			}
			if ke, isKey := ev.(key.Event); isKey {
				a.cfg.OnKey(a, KeyEvent{
					Name:      string(ke.Name),
					Modifiers: fromKeyModifiers(ke.Modifiers),
					Pressed:   ke.State == key.Press,
				})
			}
		}
	}
}

// StepFrame executes one full deterministic headless frame (layout, viewport
// rendering, DMABUF/RGBA backdrop propagation, and input routing) with 0 heap
// allocations in steady state.
func (a *App) StepFrame(physW, physH int, pxPerDp float32) {
	a.stepFrameInternal(physW, physH, pxPerDp, nil)
}

// StepFrameSnapshot executes one full deterministic headless frame and returns
// a read-only LayoutSnapshot of every visible layout node, control bounds,
// Z-layer, interactivity, and single-line text width metrics.
func (a *App) StepFrameSnapshot(physW, physH int, pxPerDp float32) *LayoutSnapshot {
	if a == nil || physW <= 0 || physH <= 0 {
		return nil
	}
	rec := newSnapshotRecorder(physW, physH)
	a.stepFrameInternal(physW, physH, pxPerDp, rec)
	return &rec.snap
}

func (a *App) stepFrameInternal(physW, physH int, pxPerDp float32, rec *snapshotRecorder) {
	if a == nil || physW <= 0 || physH <= 0 {
		return
	}
	if pxPerDp <= 0 {
		pxPerDp = 1
	}
	a.frameMu.Lock()
	defer a.frameMu.Unlock()

	a.ops.Reset()
	a.now = a.now.Add(16 * time.Millisecond)
	gtx := layout.Context{
		Ops:         &a.ops,
		Now:         a.now,
		Metric:      unit.Metric{PxPerDp: pxPerDp, PxPerSp: pxPerDp},
		Constraints: layout.Exact(image.Pt(physW, physH)),
		Source:      a.router.Source(),
	}
	a.renderContextWithSnapshot(gtx, rec)
	a.router.Frame(&a.ops)
	a.mu.RLock()
	f := a.frames
	a.mu.RUnlock()
	if a.reg != nil && f > 0 {
		a.reg.SignalFence(f)
	}
}

// DisableFontShaping disables TTF font shaping on a headless App (useful for
// deterministic 0-alloc unit benchmarks where system/bundled fonts are not needed).
func (a *App) DisableFontShaping() {
	if a == nil {
		return
	}
	a.mu.Lock()
	if a.theme != nil {
		a.theme.Shaper = nil
	}
	a.mu.Unlock()
}

// InjectPointer queues a pure-Go PointerEvent into the App's input router for
// delivery on the next StepFrame call.
func (a *App) InjectPointer(ev PointerEvent) {
	if a == nil {
		return
	}
	kind := toPointerKind(ev.Kind)
	// Santokki's input.Router synthesizes pointer.Drag from pointer.Move events
	// while a pointer is pressed.
	if kind == pointer.Drag {
		kind = pointer.Move
	}
	a.router.Queue(pointer.Event{
		Kind:      kind,
		Source:    pointer.Mouse,
		Position:  f32.Pt(ev.X, ev.Y),
		Buttons:   toPointerButtons(ev.Buttons),
		Modifiers: toKeyModifiers(ev.Modifiers),
	})
}

// InjectScroll queues a pure-Go ScrollEvent into the App's input router for
// delivery on the next StepFrame call.
func (a *App) InjectScroll(ev ScrollEvent) {
	if a == nil {
		return
	}
	a.router.Queue(pointer.Event{
		Kind:      pointer.Scroll,
		Source:    pointer.Mouse,
		Position:  f32.Pt(ev.X, ev.Y),
		Scroll:    f32.Pt(ev.DX, ev.DY),
		Modifiers: toKeyModifiers(ev.Modifiers),
	})
}

// InjectKey queues a pure-Go KeyEvent into the App's input router for delivery
// on the next StepFrame call.
func (a *App) InjectKey(ev KeyEvent) {
	if a == nil {
		return
	}
	st := key.Release
	if ev.Pressed {
		st = key.Press
	}
	a.router.Queue(key.Event{
		Name:      key.Name(ev.Name),
		Modifiers: toKeyModifiers(ev.Modifiers),
		State:     st,
	})
}

// State returns the App's shared reactive State map.
func (a *App) State() State {
	if a == nil {
		return nil
	}
	if a.cfg.Project != nil {
		return a.cfg.Project.State()
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.state
}

// Project returns the App's .stk Project, or nil if running a single View.
func (a *App) Project() *Project {
	if a == nil {
		return nil
	}
	return a.cfg.Project
}

// Screen returns the currently active screen name.
func (a *App) Screen() string {
	if a == nil {
		return ""
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.screen
}

// SetScreen switches the active screen name and triggers a window redraw.
func (a *App) SetScreen(name string) {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.screen = name
	w := a.win
	a.mu.Unlock()
	if w != nil {
		w.Invalidate()
	}
}

// SetTitle updates the window title.
func (a *App) SetTitle(title string) {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.cfg.Title = title
	w := a.win
	a.mu.Unlock()
	if w != nil {
		w.Option(app.Title(title))
	}
}

// SetSize resizes the window in device-independent pixels (dp).
func (a *App) SetSize(widthDp, heightDp float32) {
	if a == nil || widthDp <= 0 || heightDp <= 0 {
		return
	}
	a.mu.Lock()
	a.cfg.WidthDp = widthDp
	a.cfg.HeightDp = heightDp
	w := a.win
	a.mu.Unlock()
	if w != nil {
		w.Option(app.Size(unit.Dp(widthDp), unit.Dp(heightDp)))
	}
}

// Maximize maximizes the native window.
func (a *App) Maximize() {
	if a == nil {
		return
	}
	a.mu.RLock()
	w := a.win
	a.mu.RUnlock()
	if w != nil {
		w.Option(app.Maximized.Option())
	}
}

// SetLiveHUDRate configures a coalesced periodic invalidation rate (Hz) for
// live telemetry HUDs. Pass hz <= 0 to disable periodic invalidation.
func (a *App) SetLiveHUDRate(hz float64) {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.cfg.LiveHUDHz = hz
	w := a.win
	a.mu.Unlock()
	if w != nil {
		w.SetLiveHUDRate(hz)
	}
}

// LiveHUDRate returns the currently configured live HUD invalidation rate (Hz).
func (a *App) LiveHUDRate() float64 {
	if a == nil {
		return 0
	}
	a.mu.RLock()
	w := a.win
	hz := a.cfg.LiveHUDHz
	a.mu.RUnlock()
	if w != nil {
		return w.LiveHUDRate()
	}
	return hz
}

// SetDarkTheme switches the App between Precision Dark (dark=true) and
// Technical Daylight (dark=false) palettes and invalidates the window.
func (a *App) SetDarkTheme(dark bool) {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.dark = dark
	applyThemePalette(a.theme, dark)
	w := a.win
	a.mu.Unlock()
	if w != nil {
		w.Invalidate()
	}
}

// Invalidate requests a redraw on the native window. Safe from any goroutine.
func (a *App) Invalidate() {
	if a == nil {
		return
	}
	a.mu.RLock()
	w := a.win
	a.mu.RUnlock()
	if w != nil {
		w.Invalidate()
	}
}

// Close requests graceful window closure (or releases headless resources).
func (a *App) Close() {
	if a == nil {
		return
	}
	a.mu.Lock()
	w := a.win
	if w == nil {
		alreadyClosed := a.closed
		a.closed = true
		a.mu.Unlock()
		if a.reg != nil {
			a.reg.ReleaseAll()
		}
		if !alreadyClosed && a.cfg.OnClose != nil {
			a.cfg.OnClose(a)
		}
		return
	}
	a.mu.Unlock()
	w.Perform(system.ActionClose)
}

// FrameCount returns the total number of frames rendered by this App.
func (a *App) FrameCount() uint64 {
	if a == nil {
		return 0
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.frames
}

// HasExternalBackdrop reports whether the active screen currently has a live
// zero-copy external GPU (DMABUF) backdrop published to its <glass> nodes.
func (a *App) HasExternalBackdrop() bool {
	if a == nil {
		return false
	}
	v := a.activeView()
	return v != nil && v.extBackdrop != nil
}

// HasRGBABackdrop reports whether the active screen currently has a live RGBA
// backdrop image published to its <glass> nodes.
func (a *App) HasRGBABackdrop() bool {
	if a == nil {
		return false
	}
	v := a.activeView()
	return v != nil && v.backdrop != nil
}

func (a *App) activeView() *View {
	if a.cfg.Project != nil {
		a.mu.RLock()
		sc := a.screen
		a.mu.RUnlock()
		return a.cfg.Project.Screen(sc)
	}
	return a.cfg.View
}

func newDefaultTheme(dark bool) *material.Theme {
	th := material.NewTheme()
	th.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	applyThemePalette(th, dark)
	return th
}

func applyThemePalette(th *material.Theme, dark bool) {
	if th == nil {
		return
	}
	if dark {
		th.Palette = material.Palette{
			Bg:         color.NRGBA{R: 0x10, G: 0x12, B: 0x16, A: 0xFF},
			Fg:         color.NRGBA{R: 0xEC, G: 0xEF, B: 0xF4, A: 0xFF},
			ContrastBg: color.NRGBA{R: 0xD9, G: 0x77, B: 0x57, A: 0xFF},
			ContrastFg: color.NRGBA{R: 0x10, G: 0x12, B: 0x16, A: 0xFF},
		}
		return
	}
	th.Palette = material.Palette{
		Bg:         color.NRGBA{R: 0xF4, G: 0xF5, B: 0xF7, A: 0xFF},
		Fg:         color.NRGBA{R: 0x14, G: 0x17, B: 0x1D, A: 0xFF},
		ContrastBg: color.NRGBA{R: 0xC8, G: 0x5A, B: 0x3A, A: 0xFF},
		ContrastFg: color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF},
	}
}
