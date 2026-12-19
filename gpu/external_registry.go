// SPDX-License-Identifier: Unlicense OR MIT

package gpu

import (
	"fmt"
	"image"
	"sync"
	"sync/atomic"

	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/paint"
)

// ExternalTextureID uniquely identifies a registered zero-copy external GPU
// texture (VkImage, DMABUF, GLuint, MTLTexture, IOSurface, ID3D11Texture2D, DXGI).
type ExternalTextureID uint64

// ExternalTextureEntry is an immutable snapshot of a registered external texture.
type ExternalTextureEntry struct {
	ID            ExternalTextureID
	Handle        paint.ExternalImageHandle
	Generation    uint64
	LastUsedFence uint64
	Retired       bool
	HasFallback   bool
}

type extRegSlot struct {
	id            ExternalTextureID
	op            paint.ExternalImageOp
	generation    uint64
	lastUsedFence atomic.Uint64
	retired       bool
	onRelease     func()
}

type retiredHandle struct {
	id            ExternalTextureID
	handle        paint.ExternalImageHandle
	lastUsedFence uint64
	onRelease     func()
}

// ExternalTextureRegistry manages zero-copy external GPU texture handles,
// monotonic generation tracking, GPU fence-deferred reclamation (preventing
// use-after-free while frames are in flight), and 0-alloc per-frame recording
// into op.Ops. Safe for concurrent use from render and UI goroutines.
type ExternalTextureRegistry struct {
	mu             sync.RWMutex
	entries        map[ExternalTextureID]*extRegSlot
	retired        []retiredHandle
	nextID         uint64
	currentFence   uint64
	completedFence uint64
	onRelease      func(id ExternalTextureID, handle paint.ExternalImageHandle)
}

// NewExternalTextureRegistry creates a registry with an optional onRelease
// callback invoked once a retired or replaced GPU handle's fence has completed.
func NewExternalTextureRegistry(onRelease func(id ExternalTextureID, handle paint.ExternalImageHandle)) *ExternalTextureRegistry {
	return &ExternalTextureRegistry{
		entries:   make(map[ExternalTextureID]*extRegSlot),
		onRelease: onRelease,
	}
}

func validateExternalInput(h paint.ExternalImageHandle, fallback *image.RGBA) error {
	if h.Valid() {
		return nil
	}
	if fallback != nil && !fallback.Bounds().Empty() {
		return nil
	}
	return fmt.Errorf("gpu: external texture requires either a valid native handle or non-empty fallback RGBA")
}

// Register binds id to handle (and optional software fallback) with initial
// Generation = 1 (or increments Generation if id is already registered).
func (r *ExternalTextureRegistry) Register(id ExternalTextureID, handle paint.ExternalImageHandle, fallback *image.RGBA) (uint64, error) {
	if id == 0 {
		return 0, fmt.Errorf("gpu: ExternalTextureID must be non-zero")
	}
	if err := validateExternalInput(handle, fallback); err != nil {
		return 0, err
	}

	r.mu.Lock()
	if r.entries == nil {
		r.entries = make(map[ExternalTextureID]*extRegSlot)
	}
	if slot, exists := r.entries[id]; exists {
		prevHandle := slot.op.Handle
		prevFence := slot.lastUsedFence.Load()
		prevSlotRelease := slot.onRelease
		slot.generation++
		handle.Generation = slot.generation
		slot.op.SetHandle(handle, fallback)
		slot.retired = false
		slot.onRelease = nil
		var immediateRelease bool
		if prevHandle.Valid() || prevSlotRelease != nil {
			if prevFence <= r.completedFence {
				immediateRelease = true
			} else {
				r.retired = append(r.retired, retiredHandle{
					id:            id,
					handle:        prevHandle,
					lastUsedFence: prevFence,
					onRelease:     prevSlotRelease,
				})
			}
		}
		cb := r.onRelease
		gen := slot.generation
		r.mu.Unlock()
		if immediateRelease {
			if cb != nil && prevHandle.Valid() {
				cb(id, prevHandle)
			}
			if prevSlotRelease != nil {
				prevSlotRelease()
			}
		}
		return gen, nil
	}

	handle.Generation = 1
	slot := &extRegSlot{
		id:         id,
		op:         paint.NewExternalImageOp(handle, fallback),
		generation: 1,
	}
	r.entries[id] = slot
	r.mu.Unlock()
	return 1, nil
}

// Update swaps the native handle / fallback for an already-registered id,
// bumping Generation in place (0 allocs on steady-state handle reuse) and
// deferring release of the previous handle until its GPU fence completes.
func (r *ExternalTextureRegistry) Update(id ExternalTextureID, handle paint.ExternalImageHandle, fallback *image.RGBA) (uint64, error) {
	if err := validateExternalInput(handle, fallback); err != nil {
		return 0, err
	}
	r.mu.Lock()
	slot, ok := r.entries[id]
	if !ok || slot.retired {
		r.mu.Unlock()
		return 0, fmt.Errorf("gpu: external texture %d is not registered", id)
	}
	prevHandle := slot.op.Handle
	prevFence := slot.lastUsedFence.Load()
	var prevSlotRelease func()
	slot.generation++
	handle.Generation = slot.generation
	slot.op.SetHandle(handle, fallback)

	var immediateRelease bool
	if prevHandle.Valid() && prevHandle != handle {
		prevSlotRelease = slot.onRelease
		slot.onRelease = nil
		if prevFence <= r.completedFence {
			immediateRelease = true
		} else {
			r.retired = append(r.retired, retiredHandle{
				id:            id,
				handle:        prevHandle,
				lastUsedFence: prevFence,
				onRelease:     prevSlotRelease,
			})
		}
	}
	cb := r.onRelease
	gen := slot.generation
	r.mu.Unlock()

	if immediateRelease {
		if cb != nil {
			cb(id, prevHandle)
		}
		if prevSlotRelease != nil {
			prevSlotRelease()
		}
	}
	return gen, nil
}

// BeginFrame advances the registry's active GPU submission fence.
func (r *ExternalTextureRegistry) BeginFrame(frameFence uint64) {
	r.mu.Lock()
	if frameFence > r.currentFence {
		r.currentFence = frameFence
	}
	r.mu.Unlock()
}

// Record encodes the zero-copy ExternalImageOp for id into o with 0 heap
// allocations and atomically pins the texture to the current GPU frame fence
// while holding the read lock (eliminating TOCTOU with concurrent Retire/Update).
func (r *ExternalTextureRegistry) Record(id ExternalTextureID, o *op.Ops) bool {
	if o == nil {
		return false
	}
	r.mu.RLock()
	slot, ok := r.entries[id]
	if !ok || slot.retired {
		r.mu.RUnlock()
		return false
	}
	extOp := slot.op
	curFence := r.currentFence
	for {
		prev := slot.lastUsedFence.Load()
		if curFence <= prev || slot.lastUsedFence.CompareAndSwap(prev, curFence) {
			break
		}
	}
	r.mu.RUnlock()

	extOp.Add(o)
	return true
}

// Retire marks id for deferred release once the GPU signals completion of
// its lastUsedFence. If the fence has already completed, it is released immediately.
func (r *ExternalTextureRegistry) Retire(id ExternalTextureID) bool {
	r.mu.Lock()
	slot, ok := r.entries[id]
	if !ok {
		r.mu.Unlock()
		return false
	}
	h := slot.op.Handle
	fence := slot.lastUsedFence.Load()
	slotRelease := slot.onRelease
	delete(r.entries, id)

	var immediate bool
	if h.Valid() || slotRelease != nil {
		if fence <= r.completedFence {
			immediate = true
		} else {
			r.retired = append(r.retired, retiredHandle{
				id:            id,
				handle:        h,
				lastUsedFence: fence,
				onRelease:     slotRelease,
			})
		}
	}
	cb := r.onRelease
	r.mu.Unlock()

	if immediate {
		if cb != nil && h.Valid() {
			cb(id, h)
		}
		if slotRelease != nil {
			slotRelease()
		}
	}
	return true
}

// SignalFence notifies the registry that the GPU has completed all work up to
// completedFence, invoking onRelease for every retired handle with
// lastUsedFence <= completedFence and returning the number reclaimed.
func (r *ExternalTextureRegistry) SignalFence(completedFence uint64) int {
	r.mu.Lock()
	if completedFence > r.completedFence {
		r.completedFence = completedFence
	}
	var toRelease []retiredHandle
	kept := r.retired[:0]
	for _, rh := range r.retired {
		if rh.lastUsedFence <= r.completedFence {
			toRelease = append(toRelease, rh)
		} else {
			kept = append(kept, rh)
		}
	}
	r.retired = kept
	cb := r.onRelease
	r.mu.Unlock()

	for _, rh := range toRelease {
		if cb != nil && rh.handle.Valid() {
			cb(rh.id, rh.handle)
		}
		if rh.onRelease != nil {
			rh.onRelease()
		}
	}
	return len(toRelease)
}

// Lookup returns a thread-safe snapshot of id if currently active.
func (r *ExternalTextureRegistry) Lookup(id ExternalTextureID) (ExternalTextureEntry, bool) {
	r.mu.RLock()
	slot, ok := r.entries[id]
	if !ok {
		r.mu.RUnlock()
		return ExternalTextureEntry{}, false
	}
	entry := ExternalTextureEntry{
		ID:            slot.id,
		Handle:        slot.op.Handle,
		Generation:    slot.generation,
		LastUsedFence: slot.lastUsedFence.Load(),
		Retired:       slot.retired,
		HasFallback:   slot.op.Fallback != nil,
	}
	r.mu.RUnlock()
	return entry, true
}

// ReleaseAll immediately releases all active and retired handles (for shutdown).
func (r *ExternalTextureRegistry) ReleaseAll() {
	r.mu.Lock()
	var toRelease []retiredHandle
	for id, slot := range r.entries {
		if slot.op.Handle.Valid() || slot.onRelease != nil {
			toRelease = append(toRelease, retiredHandle{
				id:        id,
				handle:    slot.op.Handle,
				onRelease: slot.onRelease,
			})
		}
	}
	clear(r.entries)
	toRelease = append(toRelease, r.retired...)
	r.retired = r.retired[:0]
	cb := r.onRelease
	r.mu.Unlock()

	for _, rh := range toRelease {
		if cb != nil && rh.handle.Valid() {
			cb(rh.id, rh.handle)
		}
		if rh.onRelease != nil {
			rh.onRelease()
		}
	}
}
