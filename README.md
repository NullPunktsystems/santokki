<p align="center">
  <img src="assets/santokki.svg" alt="Santokki (산토끼)" width="220" />
</p>

<h1 align="center">Santokki (산토끼)</h1>

<p align="center">
  High-performance, industrial-grade Go UI toolkit forked from <a href="https://gioui.org">Gio</a> (<code>v0.10.3</code>) by Nullpunkt Systems.
  <br />
  Zero-copy GPU textures, 7-style optical Liquid Glass, 0-alloc telemetry text shaping, and solutions to Gio's top 10 open problems.
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-Apache_2.0-E86F3A.svg" alt="License: Apache-2.0" /></a>
  <img src="https://img.shields.io/badge/Go-1.24%2B-00ADD8.svg" alt="Go 1.24+" />
  <img src="https://img.shields.io/badge/Forked_From-Gio_v0.10.3-333333.svg" alt="Forked from Gio v0.10.3" />
</p>

<p align="center">
  <img src="assets/liquid_glass_styles_4k.png" alt="Santokki 7 Optical Liquid Glass Styles (4K)" width="100%" />
</p>

---

## Why Santokki?

Santokki preserves Gio's immediate-mode simplicity and cross-platform reach while removing the performance bottlenecks and missing desktop primitives required for high-frequency CAD, telemetry, and engineering applications:

- **7-Style Optical Liquid Glass (`liquidglass`):** Physically inspired refraction, squircle bevels, dual-angle specular rims, chromatic dispersion, and multi-pass Kawase frosted diffusion with AVX2/pure-Go CPU paths (`4K` at `2.45 ms`, `8K` at `7.07 ms`, `0 allocs/op`) plus 4-backend GPU split-draw shaders (Vulkan GLSL, OpenGL ES, Metal, Direct3D HLSL).
- **Zero-Copy External GPU Images (`op/paint.ExternalImageOp`, `gpu.ExternalTextureRegistry`):** Present external `VkImage`/`DMABUF` (Linux), `MTLTexture`/`IOSurface` (macOS/iOS), `ID3D11Texture2D`/DXGI (Windows), or OpenGL `GLuint` textures directly in `39.7 ns/op` (`0 allocs/op`), with automatic fence lifecycle tracking and software fallback.
- **Zero-Alloc Live Telemetry Text (`text/fastdigits`):** Shapes rapidly changing HUD coordinates, units, and engineering symbols (`±`, `µ`, `°`, `Ω`, `−`) in `1.28 us/op` and `0 allocs/op` (`18.7x` faster than HarfBuzz fallback on cache-missing strings).
- **Coalesced Live-HUD Invalidation (`app.Window.SetLiveHUDRate`):** Thread-safe atomic FPS/telemetry refresh rate control with zero idle goroutines when disabled (`hz <= 0`).
- **Optimized Clip & Op Recording (`op/clip`, `op/paint`, `internal/ops`):** Direct `Rect.Push` (`11.7 ns/op`), single-write contiguous `RRect.Path` (`260 ns/op`), `(*op.Ops).Reserve`, and monotonic `uint64` texture cache keys (`0 allocs/op`).
- **Top-10 Gio Open Problems Solved:** First-class accessibility tree, focus ring & traversal, global/scoped shortcuts, rich clipboard, drag-and-drop, 100k-row virtualized `DataGrid`, draggable `Splitter`, animated `Toast` queue, declarative `layout/ui` helpers, HiDPI pixel snapping (`unit.SnapPx`/`HairlinePx`), and window state persistence (`app.WindowState`).

---

## Feature Matrix

### 7 Built-In Optical Liquid Glass Styles (`liquidglass`)

| Style Preset | Optical Character | Typical Use Case |
| :--- | :--- | :--- |
| `StyleClear` | Crystal water-droplet lens, `0` blur, deep convex meniscus, high-contrast dual-angle rim | Floating pills, media controls, camera overlays |
| `StyleFrosted` | Creamy 5-pass optical Kawase satin diffusion, velvety legibility | Sidebars, inspector sheets, notification cards |
| `StyleDarkObsidian` | Smoked dark obsidian refraction with fiber-optic bright edge bleed | Dark-mode tool palettes, telemetry HUDs |
| `StyleTinted` | Adaptive color-tinted glass driven by custom `color.NRGBA` accent | Branded callouts, active state badges |
| `StylePrism` | High-dispersion chromatic aberration lens | Hero overlays, focal highlight cards |
| `StyleUltraThin` | Micro-bevel, minimal tint HUD glass | Tooltips, dense CAD viewport overlays |
| `StyleIndustrial` | Nullpunkt Precision Dark / Technical Daylight chrome with crisp `1px` specular hairline | Engineering panels, status bars, dock chrome |

### Top-10 Gio Open Problems Solved

| # | Problem Area | Santokki Package / API | Highlights |
| :-: | :--- | :--- | :--- |
| 1 | Accessibility tree & screen readers | `io/a11y` | Retained semantic tree collector (`11.60 us` / 500 nodes, `0 allocs/op`) |
| 2 | Keyboard focus traversal & focus rings | `io/focus` | Deterministic Tab/Shift-Tab order, focus scopes, trap support |
| 3 | Application & scoped keyboard shortcuts | `io/shortcut` | Cross-platform `Primary` (`Ctrl`/`Cmd`) chords, priority conflict resolution |
| 4 | Multi-format clipboard | `io/clipboard` | Typed text, HTML, PNG, and custom MIME payloads |
| 5 | Rich drag-and-drop | `io/dnd` | Typed payloads, hover target negotiation, visual drag previews |
| 6 | Virtualized 100k+ row tables | `widget/datagrid` | `O(visible)` rendering (`7.54 us/frame`, `0 allocs/op`), sticky headers, sort, resize, momentum |
| 7 | Resizable split panes & notifications | `widget/splitter`, `widget/toast` | Min-size clamped H/V splitter with double-click reset (`222.8 ns`); animated toast queue (`440.3 ns`, `0 allocs`) |
| 8 | Ergonomic layout composition | `layout/ui` | Zero-alloc fluent row/column/grid/padding helpers |
| 9 | Crisp HiDPI borders & hairlines | `unit.SnapPx`, `unit.HairlinePx` | Exact physical-pixel rounding without subpixel blur |
| 10 | Window geometry & swapchain control | `app.WindowState`, `app.PresentModeOption`, `Window.DamageRects` | Save/restore bounds, FIFO vs. Mailbox swapchain, Wayland/EGL damage-rect partial present |

---

## Quick Start

Import Santokki directly as `github.com/NullPunktsystems/santokki`:

```go
package main

import (
	"image"
	"image/color"

	"github.com/NullPunktsystems/santokki/app"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/liquidglass"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/widget/splitter"
)

func renderOverlay(gtx layout.Context, split *splitter.Split, glass *liquidglass.Engine, backdrop *image.RGBA) {
	// 1. Draggable split pane (0 allocs/frame steady-state)
	split.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{Size: gtx.Constraints.Max} },
		func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{Size: gtx.Constraints.Max} },
		nil,
	)

	// 2. Optical Liquid Glass card over any RGBA backdrop
	params := liquidglass.ParamsForStyle(liquidglass.StyleClear, true, 0.35, 18)
	out := image.NewRGBA(image.Rect(0, 0, 400, 60))
	glass.Render(out, backdrop, out.Bounds(), params)
	paint.NewImageOp(out).Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
}

func presentExternalTexture(ops *op.Ops, vkImage, vkView uint64, w, h int) {
	// 3. Zero-copy external GPU viewport frame (0 allocs/op)
	paint.ExternalImageOp{
		Handle: paint.ExternalImageHandle{
			Backend:     paint.BackendVulkan,
			VkImage:     vkImage,
			VkImageView: vkView,
			Width:       w,
			Height:      h,
		},
	}.Add(ops)
	paint.PaintOp{}.Add(ops)
}

func configureWindow(w *app.Window) {
	w.Option(app.Title("Santokki Industrial UI"), app.PresentModeOption(app.PresentMailbox))
	w.SetLiveHUDRate(60) // Coalesced 60 Hz HUD refresh; pass 0 to disable with zero idle CPU
	_ = color.NRGBA{R: 0xE8, G: 0x6F, B: 0x3A, A: 0xFF}
}
```

---

## Reproducible Benchmarks

Santokki ships a **100% pure-Go** benchmark runner (`cmd/santokki-bench`) that executes `go test -run=^$ -bench=. -benchmem` across all hot packages and emits a Markdown report:

```bash
go run ./cmd/santokki-bench
# Or customize iteration count and duration:
go run ./cmd/santokki-bench -count=3 -benchtime=300ms
```

### Verified Baseline Output

- **Command:** `go test -run=^$ -bench=. -benchmem -count=3 -benchtime=300ms ./liquidglass ./text ./op/clip ./op/paint ./gpu ./widget/datagrid ./widget/splitter ./widget/toast ./io/a11y ./io/focus ./io/shortcut ./layout/ui`
- **Host:** `AMD EPYC 7B12` (8 logical CPUs, `linux/amd64`, `go1.24.2`)

| Package | Benchmark | Mean Latency | B/op | allocs/op |
| :--- | :--- | ---: | ---: | ---: |
| `liquidglass` | `BenchmarkLiquidGlass_Region_400x60` | 434.34 us/op | 4 | 0 |
| `liquidglass` | `BenchmarkLiquidGlass_Panel_320x900` | 583.01 us/op | 0 | 0 |
| `liquidglass` | `BenchmarkLiquidGlass_Full1080p` | 1.02 ms/op | 0 | 0 |
| `liquidglass` | `BenchmarkLiquidGlass_Full4K` | 2.45 ms/op | 0 | 0 |
| `liquidglass` | `BenchmarkLiquidGlass_Full8K` | 7.07 ms/op | 0 | 0 |
| `text` | `BenchmarkShaperLiveTelemetry_HarfBuzzRef` | 23.97 us/op | 8329 | 41 |
| `text` | `BenchmarkShaperLiveTelemetry_FastDigits` | 1.28 us/op | 0 | 0 |
| `text` | `BenchmarkShaperHUDNumericRepeated` | 963.1 ns/op | 0 | 0 |
| `text` | `BenchmarkShaperCADTable24Cells` | 728.5 ns/op | 0 | 0 |
| `op/clip` | `BenchmarkClipRRectAndPath` | 7.51 us/op | 0 | 0 |
| `op/clip` | `BenchmarkClipRRect256` | 66.67 us/op | 0 | 0 |
| `op/clip` | `BenchmarkClipRect256` | 2.99 us/op | 0 | 0 |
| `op/paint` | `BenchmarkNewImageOpRGBA` | 31.1 ns/op | 0 | 0 |
| `op/paint` | `BenchmarkExternalImageOpAdd` | 29.4 ns/op | 0 | 0 |
| `op/paint` | `BenchmarkFillShape256Rects` | 7.73 us/op | 0 | 0 |
| `gpu` | `BenchmarkEncodeQuadTo` | 11.2 ns/op | 0 | 0 |
| `gpu` | `BenchmarkExternalImageOpRecord1080p` | 39.7 ns/op | 0 | 0 |
| `gpu` | `BenchmarkImageOpCPUCopy1080p` | 236.13 us/op | 0 | 0 |
| `gpu` | `BenchmarkImageOpCPUCopy4K` | 1.38 ms/op | 0 | 0 |
| `gpu` | `BenchmarkDrawOpsCollect200` | 84.26 us/op | 68 | 0 |
| `gpu` | `BenchmarkPacker` | 232.62 us/op | 21 | 0 |
| `widget/datagrid` | `BenchmarkDataGrid100kRows` | 7.54 us/op | 0 | 0 |
| `widget/splitter` | `BenchmarkSplitterLayout` | 222.8 ns/op | 0 | 0 |
| `widget/toast` | `BenchmarkToastQueueLayout` | 440.3 ns/op | 0 | 0 |
| `io/a11y` | `BenchmarkA11yCollect500Nodes` | 11.60 us/op | 0 | 0 |

---

## License & Upstream Attribution

Santokki is licensed under the **Apache License, Version 2.0** (`Apache-2.0`, Copyright 2026 Nullpunkt Systems; see [LICENSE](LICENSE)).

Santokki is forked from [Gio](https://gioui.org) (`https://git.sr.ht/~eliasnaur/gio`, tag `v0.10.3`, licensed under `Unlicense OR MIT`). Upstream attribution and original license notices are preserved in [NOTICE](NOTICE).
