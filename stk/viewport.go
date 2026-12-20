// SPDX-License-Identifier: Apache-2.0

package stk

import (
	"image"
	"math"
	"time"

	"github.com/NullPunktsystems/santokki/gpu"
	"github.com/NullPunktsystems/santokki/io/event"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
)

// Standard Linux DRM FourCC pixel formats and format modifiers mirrored in
// pure Go so downstream callers never need to import santokki/gpu.
const (
	// DRMFormatABGR8888 is little-endian [R, G, B, A] 8-bit per channel ('AB24').
	DRMFormatABGR8888 uint32 = gpu.DRMFormatABGR8888
	// DRMFormatXBGR8888 is little-endian [R, G, B, X] 8-bit per channel ('XB24').
	DRMFormatXBGR8888 uint32 = gpu.DRMFormatXBGR8888
	// DRMFormatARGB8888 is little-endian [B, G, R, A] 8-bit per channel ('AR24').
	DRMFormatARGB8888 uint32 = gpu.DRMFormatARGB8888
	// DRMFormatXRGB8888 is little-endian [B, G, R, X] 8-bit per channel ('XR24').
	DRMFormatXRGB8888 uint32 = gpu.DRMFormatXRGB8888

	// DRMFormatModLinear indicates a linear (untiled) DMABUF plane layout.
	DRMFormatModLinear uint64 = gpu.DRMFormatModLinear
	// DRMFormatModInvalid indicates an unspecified/implicit DRM modifier.
	DRMFormatModInvalid uint64 = gpu.DRMFormatModInvalid
)

// DMABUFDesc describes a zero-copy Linux DMABUF texture backed by GPU memory.
// Callers populate this pure-Go struct without importing santokki/gpu.
type DMABUFDesc struct {
	FD        int
	Width     int
	Height    int
	Stride    int
	Offset    int
	FourCC    uint32
	Modifier  uint64
	SRGB      bool
	ResizeGen uint64
	// OnRelease is optional and invoked once after the GPU finishes all frames
	// referencing this DMABUF and it is retired or replaced.
	OnRelease func()
}

func (d DMABUFDesc) sameBinding(other DMABUFDesc) bool {
	return d.FD == other.FD &&
		d.Width == other.Width &&
		d.Height == other.Height &&
		d.Stride == other.Stride &&
		d.Offset == other.Offset &&
		d.FourCC == other.FourCC &&
		d.Modifier == other.Modifier &&
		d.SRGB == other.SRGB &&
		d.ResizeGen == other.ResizeGen
}

func (d DMABUFDesc) toGPU() gpu.ExternalDMABUF {
	return gpu.ExternalDMABUF{
		FD:       d.FD,
		Width:    d.Width,
		Height:   d.Height,
		Stride:   d.Stride,
		Offset:   d.Offset,
		FourCC:   d.FourCC,
		Modifier: d.Modifier,
		SRGB:     d.SRGB,
	}
}

// ViewportFrame is returned by AppConfig.OnViewportRender for each <viewport>
// node. Supply DMABUF for zero-copy GPU presentation, Image for zero-copy
// CPU/RGBA presentation, or both (DMABUF primary with RGBA software fallback).
type ViewportFrame struct {
	DMABUF  *DMABUFDesc
	Image   *image.RGBA
	Version uint64
}

// PointerKind identifies the phase of a viewport pointer event.
type PointerKind uint8

const (
	PointerCancel PointerKind = iota
	PointerPress
	PointerRelease
	PointerMove
	PointerDrag
	PointerEnter
	PointerLeave
	PointerPrimaryClick
	PointerSecondaryClick
	PointerDoubleClick
)

// CADAction classifies a viewport pointer drag gesture for CAD navigation.
type CADAction uint8

const (
	CADNone CADAction = iota
	CADOrbit
	CADPan
)

// MouseButtons is a bitmask of currently pressed mouse buttons.
type MouseButtons uint8

const (
	ButtonPrimary MouseButtons = 1 << iota
	ButtonSecondary
	ButtonTertiary
)

// Contain reports whether all buttons in b are set in m.
func (m MouseButtons) Contain(b MouseButtons) bool {
	return m&b == b
}

// Modifiers is a bitmask of keyboard modifier keys.
type Modifiers uint32

const (
	ModCtrl Modifiers = 1 << iota
	ModCommand
	ModShift
	ModAlt
	ModSuper
)

// Contain reports whether all modifiers in sub are set in m.
func (m Modifiers) Contain(sub Modifiers) bool {
	return m&sub == sub
}

// PointerEvent describes a pointer interaction inside a <viewport> in exact
// viewport-local physical pixel coordinates.
type PointerEvent struct {
	Kind      PointerKind
	Action    CADAction
	X, Y      float32
	DX, DY    float32
	PhysW     int
	PhysH     int
	PxPerDp   float32
	Buttons   MouseButtons
	Button    MouseButtons
	Modifiers Modifiers
	IsDrag    bool
}

// ScrollEvent describes a mouse wheel or trackpad scroll inside a <viewport>.
type ScrollEvent struct {
	X, Y      float32
	DX, DY    float32
	PhysW     int
	PhysH     int
	PxPerDp   float32
	Modifiers Modifiers
}

// KeyEvent describes a keyboard press or release routed to a <viewport>.
type KeyEvent struct {
	Name      string
	Modifiers Modifiers
	Pressed   bool
}

type viewportRuntime struct {
	app       *App
	project   *Project
	reg       *gpu.ExternalTextureRegistry
	onAction  func(ev Event)
	onChange  func(ev Event)
	onRender  func(app *App, id string, physW, physH int, pxPerDp float32) ViewportFrame
	onPointer func(app *App, id string, ev PointerEvent)
	onScroll  func(app *App, id string, ev ScrollEvent)
	onKey     func(app *App, id string, ev KeyEvent)
}

type viewportState struct {
	tag       byte
	ptrFilter [1]event.Filter
	keyFilter [1]event.Filter

	lastX         float32
	lastY         float32
	hasLast       bool
	pressX        float32
	pressY        float32
	pressButtons  MouseButtons
	pressMods     Modifiers
	dragging      bool
	lastClickTime time.Time
	lastClickX    float32
	lastClickY    float32

	imgOp      paint.ImageOp
	lastImg    *image.RGBA
	lastImgVer uint64

	extTexID      gpu.ExternalTextureID
	lastDMABUF    DMABUFDesc
	lastDMABUFVer uint64
	hasDMABUF     bool
	extHandle     paint.ExternalImageHandle
	hasExtHandle  bool
}

func (vp *viewportState) initFilters() {
	vp.ptrFilter[0] = pointer.Filter{
		Target: &vp.tag,
		Kinds: pointer.Press | pointer.Release | pointer.Move | pointer.Drag |
			pointer.Enter | pointer.Leave | pointer.Cancel | pointer.Scroll,
		ScrollX: pointer.ScrollRange{Min: -math.MaxInt16, Max: math.MaxInt16},
		ScrollY: pointer.ScrollRange{Min: -math.MaxInt16, Max: math.MaxInt16},
	}
	vp.keyFilter[0] = key.Filter{
		Optional: key.ModCtrl | key.ModCommand | key.ModShift | key.ModAlt | key.ModSuper,
	}
}

func (v *View) dispatchAction(actions Actions, name string, ev Event) {
	if name == "" {
		return
	}
	if actions != nil {
		if fn, ok := actions[name]; ok && fn != nil {
			fn(ev)
			return
		}
	}
	if v.vpRuntime != nil && v.vpRuntime.onAction != nil {
		v.vpRuntime.onAction(ev)
	}
}

func (v *View) dispatchChange(actions Actions, name string, ev Event) {
	if actions != nil && name != "" {
		if fn, ok := actions[name]; ok && fn != nil {
			fn(ev)
			return
		}
	}
	if v.vpRuntime != nil && v.vpRuntime.onChange != nil && (name != "" || ev.Bind != "") {
		v.vpRuntime.onChange(ev)
	}
}

func (v *View) layoutViewport(gtx layout.Context, n *Node) layout.Dimensions {
	if n == nil || n.ViewportIdx < 0 || int(n.ViewportIdx) >= len(v.viewports) {
		return layout.Dimensions{}
	}
	size := gtx.Constraints.Max
	if size.X <= 0 || size.Y <= 0 {
		return layout.Dimensions{}
	}
	physW, physH := size.X, size.Y
	pxPerDp := gtx.Metric.PxPerDp
	if pxPerDp <= 0 {
		pxPerDp = 1
	}

	vp := &v.viewports[n.ViewportIdx]
	id := n.ID
	if id == "" {
		id = "main"
	}

	area := clip.Rect(image.Rectangle{Max: size}).Push(gtx.Ops)
	event.Op(gtx.Ops, &vp.tag)

	rt := v.vpRuntime
	// Drain pointer and scroll events with 0 heap allocations.
	for {
		ev, ok := gtx.Event(vp.ptrFilter[:]...)
		if !ok {
			break
		}
		pe, isPtr := ev.(pointer.Event)
		if !isPtr {
			continue
		}
		if pe.Kind == pointer.Scroll {
			if rt != nil && rt.onScroll != nil {
				rt.onScroll(rt.app, id, ScrollEvent{
					X:         pe.Position.X,
					Y:         pe.Position.Y,
					DX:        pe.Scroll.X,
					DY:        pe.Scroll.Y,
					PhysW:     physW,
					PhysH:     physH,
					PxPerDp:   pxPerDp,
					Modifiers: fromKeyModifiers(pe.Modifiers),
				})
			}
			continue
		}
		var dx, dy float32
		if vp.hasLast && pe.Kind != pointer.Enter && pe.Kind != pointer.Cancel {
			dx = pe.Position.X - vp.lastX
			dy = pe.Position.Y - vp.lastY
		}
		if pe.Kind == pointer.Leave || pe.Kind == pointer.Cancel {
			vp.hasLast = false
		} else {
			vp.lastX = pe.Position.X
			vp.lastY = pe.Position.Y
			vp.hasLast = true
		}
		btns := fromPointerButtons(pe.Buttons)
		mods := fromKeyModifiers(pe.Modifiers)
		kind := fromPointerKind(pe.Kind)
		var cadAct CADAction

		switch pe.Kind {
		case pointer.Press:
			vp.pressX = pe.Position.X
			vp.pressY = pe.Position.Y
			vp.pressButtons = btns
			vp.pressMods = mods
			vp.dragging = false
		case pointer.Drag:
			ddx := pe.Position.X - vp.pressX
			ddy := pe.Position.Y - vp.pressY
			if ddx*ddx+ddy*ddy > 16 { // > 4px drag threshold
				vp.dragging = true
			}
			activeBtns := btns
			if activeBtns == 0 {
				activeBtns = vp.pressButtons
			}
			dragMods := mods
			if dragMods == 0 {
				dragMods = vp.pressMods
			}
			if activeBtns.Contain(ButtonTertiary) || (activeBtns.Contain(ButtonPrimary) && (dragMods.Contain(ModShift) || dragMods.Contain(ModAlt))) {
				cadAct = CADPan
			} else if activeBtns.Contain(ButtonPrimary) || activeBtns.Contain(ButtonSecondary) {
				cadAct = CADOrbit
			}
		case pointer.Cancel:
			vp.dragging = false
			vp.pressButtons = 0
			vp.pressMods = 0
		}

		evMods := mods
		if (pe.Kind == pointer.Drag || pe.Kind == pointer.Release) && evMods == 0 {
			evMods = vp.pressMods
		}

		if rt != nil && rt.onPointer != nil {
			rt.onPointer(rt.app, id, PointerEvent{
				Kind:      kind,
				Action:    cadAct,
				X:         pe.Position.X,
				Y:         pe.Position.Y,
				DX:        dx,
				DY:        dy,
				PhysW:     physW,
				PhysH:     physH,
				PxPerDp:   pxPerDp,
				Buttons:   btns,
				Button:    vp.pressButtons,
				Modifiers: evMods,
				IsDrag:    vp.dragging,
			})
			// Emit high-level click events when pointer releases within <= 4px of press.
			if pe.Kind == pointer.Release && !vp.dragging && vp.pressButtons != 0 {
				clickMods := mods | vp.pressMods
				if vp.pressButtons.Contain(ButtonSecondary) {
					rt.onPointer(rt.app, id, PointerEvent{
						Kind:      PointerSecondaryClick,
						X:         pe.Position.X,
						Y:         pe.Position.Y,
						PhysW:     physW,
						PhysH:     physH,
						PxPerDp:   pxPerDp,
						Buttons:   vp.pressButtons,
						Button:    ButtonSecondary,
						Modifiers: clickMods,
					})
				} else if vp.pressButtons.Contain(ButtonPrimary) {
					clickKind := PointerPrimaryClick
					if !vp.lastClickTime.IsZero() && !gtx.Now.IsZero() && gtx.Now.Sub(vp.lastClickTime) <= 350*time.Millisecond {
						cdx := pe.Position.X - vp.lastClickX
						cdy := pe.Position.Y - vp.lastClickY
						if cdx*cdx+cdy*cdy <= 36 {
							clickKind = PointerDoubleClick
						}
					}
					vp.lastClickTime = gtx.Now
					vp.lastClickX = pe.Position.X
					vp.lastClickY = pe.Position.Y
					rt.onPointer(rt.app, id, PointerEvent{
						Kind:      clickKind,
						X:         pe.Position.X,
						Y:         pe.Position.Y,
						PhysW:     physW,
						PhysH:     physH,
						PxPerDp:   pxPerDp,
						Buttons:   vp.pressButtons,
						Button:    ButtonPrimary,
						Modifiers: clickMods,
					})
				}
			}
		}
		if pe.Kind == pointer.Release {
			vp.dragging = false
			vp.pressButtons = 0
			vp.pressMods = 0
		}
	}

	if rt != nil && rt.onKey != nil {
		for {
			ev, ok := gtx.Event(vp.keyFilter[:]...)
			if !ok {
				break
			}
			if ke, isKey := ev.(key.Event); isKey {
				rt.onKey(rt.app, id, KeyEvent{
					Name:      string(ke.Name),
					Modifiers: fromKeyModifiers(ke.Modifiers),
					Pressed:   ke.State == key.Press,
				})
			}
		}
	}

	// Render live frame and automatically publish live DMABUF/RGBA backdrop to
	// every <glass> and <modal> node in this View and Project.
	if rt != nil && rt.onRender != nil {
		frame := rt.onRender(rt.app, id, physW, physH, pxPerDp)
		v.presentViewportFrame(gtx, rt, vp, frame)
	}

	area.Pop()
	return layout.Dimensions{Size: size}
}

func (v *View) presentViewportFrame(gtx layout.Context, rt *viewportRuntime, vp *viewportState, frame ViewportFrame) {
	if rt == nil || vp == nil {
		return
	}
	if frame.DMABUF != nil && frame.DMABUF.FD >= 0 && rt.reg != nil {
		desc := *frame.DMABUF
		if !vp.hasDMABUF || !vp.lastDMABUF.sameBinding(desc) {
			if vp.extTexID != 0 {
				rt.reg.Retire(vp.extTexID)
				vp.extTexID = 0
			}
			gpuDesc := desc.toGPU()
			texID, err := rt.reg.RegisterDMABUF(gpuDesc, desc.OnRelease)
			if err == nil {
				vp.extTexID = texID
				vp.lastDMABUF = desc
				vp.lastDMABUFVer = frame.Version
				vp.hasDMABUF = true
				if h, hErr := gpuDesc.Handle(); hErr == nil {
					h.Generation = 1
					vp.extHandle = h
					vp.hasExtHandle = true
				}
			}
		} else if frame.Version != vp.lastDMABUFVer && vp.extTexID != 0 && vp.hasExtHandle {
			if gen, err := rt.reg.Update(vp.extTexID, vp.extHandle, frame.Image); err == nil {
				vp.extHandle.Generation = gen
				vp.lastDMABUFVer = frame.Version
			}
		}

		if vp.extTexID != 0 && rt.reg.Record(vp.extTexID, gtx.Ops) {
			paint.PaintOp{}.Add(gtx.Ops)
			if vp.hasExtHandle {
				v.publishExternalBackdrop(rt, &vp.extHandle)
			}
			if frame.Image != nil && !frame.Image.Bounds().Empty() {
				v.publishRGBABackdrop(rt, frame.Image)
			}
			return
		}
	}

	if frame.Image != nil && !frame.Image.Bounds().Empty() {
		if vp.lastImg != frame.Image {
			vp.imgOp = paint.NewImageOpNoCopy(frame.Image)
			vp.lastImg = frame.Image
			vp.lastImgVer = frame.Version
		} else if frame.Version != vp.lastImgVer {
			vp.imgOp.Invalidate()
			vp.lastImgVer = frame.Version
		}
		vp.imgOp.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		v.publishExternalBackdrop(rt, nil)
		v.publishRGBABackdrop(rt, frame.Image)
	}
}

func (v *View) publishExternalBackdrop(rt *viewportRuntime, handle *paint.ExternalImageHandle) {
	needProjectSync := rt != nil && rt.project != nil && rt.project.currentExternalBackdrop() != handle
	if v.extBackdrop == handle && !needProjectSync {
		return
	}
	v.extBackdrop = handle
	if rt == nil {
		return
	}
	if rt.project != nil {
		rt.project.SetExternalBackdrop(handle)
	}
}

func (v *View) publishRGBABackdrop(rt *viewportRuntime, img *image.RGBA) {
	needProjectSync := rt != nil && rt.project != nil && rt.project.currentBackdrop() != img
	if v.backdrop == img && !needProjectSync {
		return
	}
	v.backdrop = img
	if rt == nil {
		return
	}
	if rt.project != nil {
		rt.project.SetBackdrop(img)
	}
}

func fromPointerKind(k pointer.Kind) PointerKind {
	switch k {
	case pointer.Press:
		return PointerPress
	case pointer.Release:
		return PointerRelease
	case pointer.Move:
		return PointerMove
	case pointer.Drag:
		return PointerDrag
	case pointer.Enter:
		return PointerEnter
	case pointer.Leave:
		return PointerLeave
	default:
		return PointerCancel
	}
}

func toPointerKind(k PointerKind) pointer.Kind {
	switch k {
	case PointerPress:
		return pointer.Press
	case PointerRelease:
		return pointer.Release
	case PointerMove:
		return pointer.Move
	case PointerDrag:
		return pointer.Drag
	case PointerEnter:
		return pointer.Enter
	case PointerLeave:
		return pointer.Leave
	default:
		return pointer.Cancel
	}
}

func fromPointerButtons(b pointer.Buttons) MouseButtons {
	var out MouseButtons
	if b.Contain(pointer.ButtonPrimary) {
		out |= ButtonPrimary
	}
	if b.Contain(pointer.ButtonSecondary) {
		out |= ButtonSecondary
	}
	if b.Contain(pointer.ButtonTertiary) {
		out |= ButtonTertiary
	}
	return out
}

func toPointerButtons(b MouseButtons) pointer.Buttons {
	var out pointer.Buttons
	if b.Contain(ButtonPrimary) {
		out |= pointer.ButtonPrimary
	}
	if b.Contain(ButtonSecondary) {
		out |= pointer.ButtonSecondary
	}
	if b.Contain(ButtonTertiary) {
		out |= pointer.ButtonTertiary
	}
	return out
}

func fromKeyModifiers(m key.Modifiers) Modifiers {
	var out Modifiers
	if m.Contain(key.ModCtrl) {
		out |= ModCtrl
	}
	if m.Contain(key.ModCommand) {
		out |= ModCommand
	}
	if m.Contain(key.ModShift) {
		out |= ModShift
	}
	if m.Contain(key.ModAlt) {
		out |= ModAlt
	}
	if m.Contain(key.ModSuper) {
		out |= ModSuper
	}
	return out
}

func toKeyModifiers(m Modifiers) key.Modifiers {
	var out key.Modifiers
	if m.Contain(ModCtrl) {
		out |= key.ModCtrl
	}
	if m.Contain(ModCommand) {
		out |= key.ModCommand
	}
	if m.Contain(ModShift) {
		out |= key.ModShift
	}
	if m.Contain(ModAlt) {
		out |= key.ModAlt
	}
	if m.Contain(ModSuper) {
		out |= key.ModSuper
	}
	return out
}
