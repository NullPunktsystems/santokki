<p align="center">
  <img src="assets/santokki.svg" alt="Santokki (산토끼)" width="220" />
</p>

<h1 align="center">Santokki (산토끼)</h1>

<p align="center">
  High-performance fork of <a href="https://gioui.org">Gio</a> (based on upstream <code>v0.10.3</code>) by Nullpunkt Systems.
</p>

## Key Extensions Over Upstream Gio

1. **Zero-Copy External GPU Images (`op/paint.ExternalImageOp`, `gpu`)**
   - Cross-platform `paint.ExternalImageHandle` and `paint.ExternalImageOp` supporting Linux (`VkImage` / `VkImageView` and DMABUF fd), macOS (`MTLTexture` / IOSurface), and Windows (`ID3D11Texture2D` / DXGI shared handle).
   - Zero-copy Vulkan driver import via `driver.ExternalTextureImporter` with automatic software `Fallback` upload when unsupported (headless, OpenGL, or cross-API).
   - Inline binary op encoding with `0 allocs/op` per frame.

2. **Swapchain Presentation Mode & Damage-Rect Partial Present (`app`)**
   - `app.PresentModeOption(app.PresentFIFO | app.PresentMailbox)` for explicit vblank vs. low-latency mailbox swapchain selection (Vulkan and Wayland EGL).
   - Per-frame `(*app.Window).DamageRects(...)` wired to Wayland `wl_surface_damage_buffer` and EGL `eglSwapBuffersWithDamageKHR/EXT`, with safe full-frame fallback on unsupported backends.

3. **Coalesced Live-HUD Invalidation (`app`, `op`)**
   - `(*app.Window).SetLiveHUDRate(hz float64)` and `app.LiveHUDCmd` (`op.LiveHUDCmd`) for always-updating FPS/telemetry HUD overlays.
   - Thread-safe atomic rate control, coalesced invalidation, and zero idle goroutines or CPU usage when disabled (`hz <= 0`).

4. **Hot-Path Allocation Cuts (`op`, `internal/ops`, `op/paint`, `gpu`)**
   - Allocation-free `paint.NewImageOp(*image.RGBA)` via monotonic `uint64` texture cache keys (`0 allocs/op`, 1 fewer GC-scanned ref per image op).
   - Capacity-checked `ops.Ops` and `gpu` vertex-cache growth with `clear` memclr resets and `(*op.Ops).Reserve(dataBytes, refs)`.

## Usage (Drop-In Module Replace)

Santokki preserves `module gioui.org` for drop-in compatibility with existing Gio codebases:

```go
replace gioui.org => github.com/NullPunktsystems/santokki <commit-or-tag>
```

## Upstream Attribution & License

Santokki is forked from [Gio](https://gioui.org) (`https://git.sr.ht/~eliasnaur/gio`, tag `v0.10.3`) and retains upstream Gio's dual **Unlicense OR MIT** license (see [LICENSE](LICENSE)).
