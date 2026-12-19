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

4. **Built-In Industrial CAD UI (`theme`, `widget/material`)**
   - Default **Precision Dark** (`#131415` canvas, `#1A1C1E` surface, `#E86F3A` Signal Orange accent, `#111213` ContrastFg) and **Technical Daylight** (`#F2F1EC` canvas, `#FFFFFF` surface, `#B84316` accent, `#FFFFFF` ContrastFg).
   - Sharp `0-2dp` corner ceiling, `>=12sp` typography floor, and zero-Material-slop `theme.HRow`, `theme.CenteredLabel`, `theme.FillRect`, and `theme.BorderedRect` primitives.

5. **Hot-Path Allocation Cuts & Stability (`op`, `internal/ops`, `op/paint`, `layout`, `text`, `io/input`, `gpu`)**
   - Allocation-free `paint.NewImageOp(*image.RGBA)` via monotonic `uint64` texture cache keys (`0 B/op, 0 allocs/op`).
   - Capacity-checked `ops.Ops` and `gpu` vertex-cache growth with `clear` memclr resets, `(*op.Ops).Reserve`, state-deduplicated `gpu.drawOps`, single-line + hot-cache `text.Shaper`, and cached inverse-transform hit-testing in `io/input`.
   - Hardened against `NaN`/`Inf` transforms and metrics, singular matrix inversions, negative `RRect` radii, zero viewports, and timer leaks.

## Usage

Import Santokki directly as `github.com/NullPunktsystems/santokki`:

```go
import (
    "github.com/NullPunktsystems/santokki/app"
    "github.com/NullPunktsystems/santokki/op"
    "github.com/NullPunktsystems/santokki/op/paint"
    "github.com/NullPunktsystems/santokki/theme"
)
```

## License & Upstream Attribution

Santokki is licensed under the **Apache License, Version 2.0** (`Apache-2.0`, Copyright 2026 Nullpunkt Systems; see [LICENSE](LICENSE)).

Santokki is forked from [Gio](https://gioui.org) (`https://git.sr.ht/~eliasnaur/gio`, tag `v0.10.3`, licensed under `Unlicense OR MIT`). Upstream attribution and original license notices are preserved in [NOTICE](NOTICE).
