<p align="center">
  <img src="assets/santokki.svg" alt="Santokki (산토끼)" width="190" />
</p>

<h1 align="center">산토끼 (Santokki) - Ultra-fast GPU UI engine for Go</h1>

<p align="center">
  Zero-copy GPU viewports, physically-grounded 8K Liquid Glass, zero-allocation frame loops, and clean declarative UI on top of <a href="https://gioui.org">Gio</a> (<code>v0.10.3</code>).
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.24%2B-00ADD8.svg" alt="Go 1.24+" />
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-Apache_2.0-E86F3A.svg" alt="License: Apache 2.0" /></a>
  <img src="https://img.shields.io/badge/Steady--State-0_Allocs%2FFrame-1F9D55.svg" alt="0 Allocs/Frame" />
  <img src="https://img.shields.io/badge/8K_Liquid_Glass-0.27_ms_GPU_%7C_366_FPS_4K_CPU-2673E8.svg" alt="8K Liquid Glass" />
</p>

<p align="center">
  <img src="assets/liquid_glass_styles_4k.png" alt="Santokki 7 Physically-Grounded Optical Liquid Glass Styles (4K)" width="100%" />
</p>

---

## Why Santokki?

Santokki keeps Go's single-binary simplicity and cross-platform reach across Linux (Wayland/X11/Vulkan), macOS (Metal), Windows (Direct3D 11), and OpenGL ES while unlocking workstation-class rendering speed and modern desktop ergonomics:

- **7 Physically-Grounded Liquid Glass Styles (`liquidglass`):** Convex superelliptical dome normals, Snell's-law radial lens magnification, rim-only chromatic dispersion, Schlick Fresnel studio sheen, dual opposing catchlights, internal caustics, and multi-pass Dual-Kawase satin blur. Runs on Vulkan, OpenGL ES, Metal, and Direct3D 11 (`0.27 ms` at 8K Split-Draw on NVIDIA L4) with a bit-exact `0 allocs/op` AVX2 CPU engine (`366+ FPS` at 4K).
- **Zero-Copy External GPU Viewports (`op/paint.ExternalImageOp`, `gpu.ExternalTextureRegistry`):** Composite live `VkImage`/Linux `DMABUF`, `MTLTexture`/`IOSurface`, `ID3D11Texture2D`/`DXGI`, or OpenGL `GLuint` render targets directly in `39.7 ns/op` (`0 allocs/op`) with fence-safe lifetime tracking and automatic software fallback.
- **Zero-Alloc Declarative & Composable UI (`layout/ui`, `.stk`):** Replace deeply nested layout closures with clean `ui.VStack`, `ui.HStack`, `ui.Card`, and `ui.Split` combinators or zero-JSON `.stk` segmented views (`--- data`, `--- style`, `--- ui`) running at `0 allocs/frame`.
- **20x Faster Live Telemetry Text (`text/fastdigits`, `Window.SetLiveHUDRate`):** Shape rapidly updating coordinates, FPS counters, and engineering units (`±`, `µ`, `°`, `Ω`) in `1.28 us/op` (`0 allocs/op`) with coalesced refresh rates that consume zero idle CPU when paused.
- **Desktop Essentials Built In:** Accessibility tree (`io/a11y`), deterministic focus traversal (`io/focus`), chorded shortcuts (`io/shortcut`), multi-MIME clipboard (`io/clipboard`), typed drag-and-drop (`io/dnd`), 100k-row virtualized `widget/datagrid`, resizable `widget/splitter`, animated `widget/toast`, fractional-DPI pixel snapping (`unit.SnapPx`, `unit.HairlinePx`), and Wayland/EGL damage-rect partial presentation.

---

## Quick Start

Install Santokki in any Go `1.24+` module:

```bash
go get github.com/NullPunktsystems/santokki@latest
```

### 10-Line Go UI + Optical Liquid Glass

```go
func drawHUD(gtx layout.Context, glass *liquidglass.Engine, backdrop, dst *image.RGBA) layout.Dimensions {
	p := liquidglass.ParamsForStyle(liquidglass.StyleClear, true, 0.35, 22)
	dst = glass.Render(dst, backdrop, image.Pt(24, 24), image.Pt(420, 64), p) // 0 allocs/frame steady-state
	paint.NewImageOp(dst).Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)

	return ui.Pad(gtx, 16, func(gtx layout.Context) layout.Dimensions {
		return ui.HStack(gtx, 12, statusBadge, fpsReadout)
	})
}
```

### Zero-JSON `.stk` Declarative View Preview

Segmented `.stk` templates separate reactive data, reusable optical tokens, and clean markup without JSON boilerplate or callback pyramids:

```html
--- data
title: Flight Inspector
fuel: 100
activeTab: 0
status: Ready
---

--- style
card: radius=16 pad=12 glass=obsidian
---

--- ui
<glass class="card">
  <vstack gap="8">
    <hstack justify="between" align="center">
      <h2 bold>{{title}}</h2>
      <badge accent>{{fuel}}%</badge>
    </hstack>
    <tabs bind="activeTab" items="Props, Airfoil, Paint, Physics" />
    <divider />
    <text>**Status:** {{status}} (`{{fuel}}%` fuel)</text>
    <slot name="viewport" />
    <hstack gap="8">
      <button primary on:click="save">Apply</button>
      <button ghost on:click="reset">Reset</button>
    </hstack>
  </vstack>
</glass>
---
```

---

## 7 Optical Liquid Glass Styles

| Style Preset | Optical Profile | Ideal Surface |
| :--- | :--- | :--- |
| `StyleClear` | Convex water-droplet lens (`0` blur, `44px` dome magnification, dual-angle specular rim) | Floating pills, media controls, camera & viewport HUDs |
| `StyleFrosted` | Silky 5-pass Dual-Kawase subsurface satin diffusion (`1.44x` chroma vibrancy) | Inspector cards, sidebars, notification sheets |
| `StyleDarkObsidian` | Deep smoked black crystal (~70% obsidian core) with fiber-optic neon rim bleed | Dark-mode palettes, floating prompts, modal cards |
| `StyleTinted` | Translucent dichroic colored crystal driven by custom `color.NRGBA` accent | Branded callouts, active state cards, status badges |
| `StylePrism` | High-dispersion optical flint lens (`IOR 1.78`, continuous RGB spectrum split) | Hero focal cards, optical badges |
| `StyleUltraThin` | Gossamer `11px` micro-meniscus veil with 1-pass optical mist | Dense viewport telemetry bars, tooltips |
| `StyleIndustrial` | Machined `<= 2px` chamfered smoked-quartz glass with `1px` HiDPI specular hairline | Precision CAD panels, docks, instrument tables |

---

## Benchmarks

Run the pure-Go benchmark harness locally across all hot packages:

```bash
go run ./cmd/santokki-bench -count=3 -benchtime=300ms
```

### GPU & Zero-Copy Highlights

| Workload | Backend | Latency / Throughput | Allocations |
| :--- | :--- | ---: | ---: |
| Liquid Glass 8K (`7680x4320`) Split-Draw | NVIDIA L4 GPU | `0.2669 ms` (`3,746 FPS`) | `0 allocs/frame` |
| Liquid Glass 8K (`7680x4320`) Split-Draw | NVIDIA T4 GPU | `0.6997 ms` (`1,429 FPS`) | `0 allocs/frame` |
| External GPU Viewport Present (`1080p`..`4K`) | Vulkan / DMABUF / Metal / D3D11 | `39.7 ns/op` | `0 B/op`, `0 allocs/op` |

### CPU Suite (`cmd/santokki-bench`)

Measured via `go test -run=^$ -bench=. -benchmem -count=3 -benchtime=300ms` (`linux/amd64`, AVX2 enabled):

| Package | Benchmark | Mean Latency | B/op | allocs/op |
| :--- | :--- | ---: | ---: | ---: |
| `liquidglass` | `BenchmarkLiquidGlass_Region_400x60` | `355.9 us/op` | `0` | `0` |
| `liquidglass` | `BenchmarkLiquidGlass_Panel_320x900` | `583.0 us/op` | `0` | `0` |
| `liquidglass` | `BenchmarkLiquidGlass_Full1080p` | `1.02 ms/op` | `0` | `0` |
| `liquidglass` | `BenchmarkLiquidGlass_Full4K` | `2.45 ms/op` (`408 FPS`) | `0` | `0` |
| `liquidglass` | `BenchmarkLiquidGlass_Full8K` | `7.07 ms/op` (`141 FPS`) | `0` | `0` |
| `text` | `BenchmarkShaperLiveTelemetry_FastDigits` | `1.28 us/op` (`18.7x` vs HarfBuzz) | `0` | `0` |
| `text` | `BenchmarkShaperCADTable24Cells` | `728.5 ns/op` | `0` | `0` |
| `op/clip` | `BenchmarkClipRect256` | `2.99 us/op` | `0` | `0` |
| `op/paint` | `BenchmarkExternalImageOpAdd` | `29.4 ns/op` | `0` | `0` |
| `gpu` | `BenchmarkExternalImageOpRecord1080p` | `39.7 ns/op` | `0` | `0` |
| `widget/datagrid` | `BenchmarkDataGrid100kRows` | `7.54 us/op` | `0` | `0` |
| `widget/splitter` | `BenchmarkSplitterLayout` | `222.8 ns/op` | `0` | `0` |
| `widget/toast` | `BenchmarkToastQueueLayout` | `440.3 ns/op` | `0` | `0` |
| `io/a11y` | `BenchmarkA11yCollect500Nodes` | `11.60 us/op` | `0` | `0` |

---

## License & Attribution

Santokki is licensed under the **Apache License, Version 2.0** (`Apache-2.0`, Copyright 2026 Nullpunkt Systems; see [LICENSE](LICENSE)).

Forked from [Gio](https://gioui.org) (`https://git.sr.ht/~eliasnaur/gio`, tag `v0.10.3`, licensed under `Unlicense OR MIT`). Upstream attribution and original notices are preserved in [NOTICE](NOTICE).
