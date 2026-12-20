// SPDX-License-Identifier: Apache-2.0

// Command stk-snap renders any .stk file or multi-file .stk project on
// Santokki's real headless GPU backend across dark and light CAD backdrops,
// auto-extracts 2x close-up PNG crops of every <glass>/<overlay> element from
// the recorded op.Ops stream, and optionally captures 60 FPS spring-animation
// MP4 videos via ffmpeg.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing/fstest"
	"time"

	"github.com/NullPunktsystems/santokki/font/gofont"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/stk"
	"github.com/NullPunktsystems/santokki/text"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget/material"
)

// Manifest is written to index.json inside the output directory.
type Manifest struct {
	Input       string         `json:"input"`
	Size        string         `json:"size"`
	Backdrop    string         `json:"backdrop"`
	GeneratedAt string         `json:"generated_at"`
	Shots       []ShotEntry    `json:"shots"`
	Videos      []VideoEntry   `json:"videos,omitempty"`
}

// ShotEntry describes one full-screen PNG and its extracted 2x element crops.
type ShotEntry struct {
	Screen   string      `json:"screen"`
	Theme    string      `json:"theme"`
	Path     string      `json:"path"`
	Width    int         `json:"width"`
	Height   int         `json:"height"`
	Crops    []CropEntry `json:"crops,omitempty"`
}

// CropEntry describes one auto-extracted zoomed close-up crop of a glass/overlay surface.
type CropEntry struct {
	Index      int             `json:"index"`
	Path       string          `json:"path"`
	Rect       image.Rectangle `json:"rect"`
	CropRect   image.Rectangle `json:"crop_rect"`
	Zoom       int             `json:"zoom"`
	BlurPasses uint8           `json:"blur_passes"`
}

// VideoEntry describes a captured 60 FPS transition MP4.
type VideoEntry struct {
	Screen string `json:"screen"`
	Theme  string `json:"theme"`
	Path   string `json:"path"`
	FPS    int    `json:"fps"`
	Frames int    `json:"frames"`
}

type config struct {
	dir      string
	outDir   string
	sizeStr  string
	backdrop BackdropMode
	crops    bool
	zoom     int
	video    bool
	fps      int
	frames   int
	screen   string
}

func main() {
	var cfg config
	var backdropStr string

	flag.StringVar(&cfg.dir, "dir", "", "Path to a .stk file or directory containing .stk screens (required)")
	flag.StringVar(&cfg.outDir, "out", "./stk_shots", "Output directory for PNGs, crops, MP4s, and index.json")
	flag.StringVar(&cfg.sizeStr, "size", "1440x900", "Viewport dimensions WxH")
	flag.StringVar(&backdropStr, "backdrop", "both", "Backdrop theme: dark, light, or both")
	flag.BoolVar(&cfg.crops, "crops", true, "Auto-extract zoomed close-up PNG crops of every <glass>/<overlay> element (4x for capsules h<=80px, 2x for panels)")
	flag.IntVar(&cfg.zoom, "zoom", 0, "Force nearest-neighbor crop zoom factor (0 = auto: 4x for capsules h<=80px, 2x for panels)")
	flag.BoolVar(&cfg.video, "video", true, "Render 60 FPS spring-animation transition videos via ffmpeg")
	flag.IntVar(&cfg.fps, "fps", 60, "Video framerate (FPS)")
	flag.IntVar(&cfg.frames, "frames", 150, "Number of video frames to render per theme")
	flag.StringVar(&cfg.screen, "screen", "", "Optional single screen name to render (default: all screens)")
	flag.Parse()

	if strings.TrimSpace(cfg.dir) == "" {
		dieMsg("stk-snap: --dir is required (path to a .stk file or directory)", true, 2)
	}
	cfg.backdrop = BackdropMode(strings.ToLower(strings.TrimSpace(backdropStr)))
	switch cfg.backdrop {
	case BackdropDark, BackdropLight, BackdropBoth:
	default:
		dieMsg("stk-snap: invalid --backdrop "+backdropStr+" (want dark, light, or both)", false, 2)
	}

	if err := run(context.Background(), cfg); err != nil {
		dieMsg("stk-snap: "+err.Error(), false, 1)
	}
}

func dieMsg(msg string, usage bool, code int) {
	if _, err := os.Stderr.WriteString(msg + "\n"); err != nil {
		os.Exit(code)
	}
	if usage {
		flag.Usage()
	}
	os.Exit(code)
}

func run(ctx context.Context, cfg config) error {
	size, err := parseSize(cfg.sizeStr)
	if err != nil {
		return err
	}
	proj, err := loadProjectOrFile(cfg.dir)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(cfg.outDir, 0o755); err != nil {
		return fmt.Errorf("create output dir %q: %w", cfg.outDir, err)
	}

	rend, err := NewRenderer(size.X, size.Y)
	if err != nil {
		return err
	}
	defer rend.Release()

	screens := selectScreens(proj, cfg.screen)
	if len(screens) == 0 {
		return fmt.Errorf("no renderable .stk screens found in %q", cfg.dir)
	}

	themes := resolveThemes(cfg.backdrop)
	manifest := Manifest{
		Input:       cfg.dir,
		Size:        fmt.Sprintf("%dx%d", size.X, size.Y),
		Backdrop:    string(cfg.backdrop),
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
	}

	backdropImg := image.NewRGBA(image.Rectangle{Max: size})
	frameImg := image.NewRGBA(image.Rectangle{Max: size})
	var ops op.Ops

	for _, isDark := range themes {
		themeName := "light"
		if isDark {
			themeName = "dark"
		}
		th := newSnapTheme(isDark)
		RenderBackdrop(backdropImg, isDark, 0.12)
		proj.SetBackdrop(backdropImg)
		slots := defaultPlaceholderSlots(isDark)

		for _, sc := range screens {
			var router input.Router
			ops.Reset()
			paint.NewImageOp(backdropImg).Add(&ops)
			paint.PaintOp{}.Add(&ops)

			gtx := layout.Context{
				Ops:         &ops,
				Now:         time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
				Source:      router.Source(),
				Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
				Constraints: layout.Exact(size),
			}
			proj.Layout(gtx, sc, th, nil, slots)
			router.Frame(&ops)

			if err := rend.Render(&ops, frameImg); err != nil {
				return fmt.Errorf("render screen %q (%s): %w", sc, themeName, err)
			}

			safeName := sanitizeFileName(sc)
			shotName := fmt.Sprintf("%s_%s.png", safeName, themeName)
			shotPath := filepath.Join(cfg.outDir, shotName)
			if err := writePNG(shotPath, frameImg); err != nil {
				return err
			}

			entry := ShotEntry{
				Screen: sc,
				Theme:  themeName,
				Path:   shotPath,
				Width:  size.X,
				Height: size.Y,
			}

			if cfg.crops {
				elems := ExtractGlassElements(&ops, image.Rectangle{Max: size})
				if len(elems) > 0 {
					cropDir := filepath.Join(cfg.outDir, "crops")
					if err := os.MkdirAll(cropDir, 0o755); err != nil {
						return fmt.Errorf("create crops dir: %w", err)
					}
					for _, el := range elems {
						zoom := resolveCropZoom(cfg.zoom, el.Rect)
						cropImg, cropRect := CropAndScaleNx(frameImg, el.Rect, 20, zoom)
						suffix := ""
						if zoom >= 4 {
							suffix = fmt.Sprintf("_%dx", zoom)
						}
						cropName := fmt.Sprintf("%s_%s_glass_%02d%s.png", safeName, themeName, el.Index, suffix)
						cropPath := filepath.Join(cropDir, cropName)
						if err := writePNG(cropPath, cropImg); err != nil {
							return err
						}
						entry.Crops = append(entry.Crops, CropEntry{
							Index:      el.Index,
							Path:       cropPath,
							Rect:       el.Rect,
							CropRect:   cropRect,
							Zoom:       zoom,
							BlurPasses: el.BlurPasses,
						})
					}
				}
			}

			manifest.Shots = append(manifest.Shots, entry)
			fmt.Printf("rendered %s (%d glass crops)\n", shotPath, len(entry.Crops))
		}

		if cfg.video && len(screens) > 0 {
			videoScreen := pickVideoScreen(proj, screens)
			vidName := fmt.Sprintf("transitions_%s.mp4", themeName)
			vidPath := filepath.Join(cfg.outDir, vidName)
			if err := RenderTransitionVideo(ctx, rend, proj, videoScreen, th, isDark, vidPath, cfg.fps, cfg.frames); err != nil {
				return fmt.Errorf("render video %s: %w", vidName, err)
			}
			manifest.Videos = append(manifest.Videos, VideoEntry{
				Screen: videoScreen,
				Theme:  themeName,
				Path:   vidPath,
				FPS:    cfg.fps,
				Frames: cfg.frames,
			})
			fmt.Printf("recorded %s (%d frames @ %d fps, screen=%s)\n", vidPath, cfg.frames, cfg.fps, videoScreen)
		}
	}

	manifestPath := filepath.Join(cfg.outDir, "index.json")
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal index.json: %w", err)
	}
	if err := os.WriteFile(manifestPath, append(raw, '\n'), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", manifestPath, err)
	}
	fmt.Printf("manifest written to %s (%d shots, %d videos)\n", manifestPath, len(manifest.Shots), len(manifest.Videos))
	return nil
}

func parseSize(s string) (image.Point, error) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(s)), "x")
	if len(parts) != 2 {
		return image.Point{}, fmt.Errorf("invalid --size %q (expected WxH, e.g. 1440x900)", s)
	}
	w, err := strconv.Atoi(parts[0])
	if err != nil || w <= 0 || w > 8192 {
		return image.Point{}, fmt.Errorf("invalid width in --size %q", s)
	}
	h, err := strconv.Atoi(parts[1])
	if err != nil || h <= 0 || h > 8192 {
		return image.Point{}, fmt.Errorf("invalid height in --size %q", s)
	}
	return image.Pt(w, h), nil
}

func loadProjectOrFile(target string) (*stk.Project, error) {
	info, err := os.Stat(target)
	if err != nil {
		return nil, fmt.Errorf("stat %q: %w", target, err)
	}
	if info.IsDir() {
		return stk.LoadDir(target)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return nil, fmt.Errorf("read %q: %w", target, err)
	}
	name := filepath.Base(target)
	if !strings.EqualFold(filepath.Ext(name), ".stk") {
		name += ".stk"
	}
	memFS := fstest.MapFS{
		name: &fstest.MapFile{Data: data},
	}
	return stk.LoadFS(memFS, ".")
}

func selectScreens(proj *stk.Project, filter string) []string {
	if proj == nil {
		return nil
	}
	all := proj.ScreenNames()
	if strings.TrimSpace(filter) != "" {
		for _, name := range all {
			if name == filter {
				return []string{name}
			}
		}
		return nil
	}
	out := make([]string, 0, len(all))
	for _, name := range all {
		base := strings.ToLower(filepath.Base(name))
		// Skip pure style-provider partials that contain no UI nodes.
		if base == "theme" || base == "styles" {
			if v := proj.Screen(name); v == nil || v.NodeCount() <= 1 {
				continue
			}
		}
		if v := proj.Screen(name); v != nil && v.NodeCount() > 1 {
			out = append(out, name)
		}
	}
	return out
}

func pickVideoScreen(proj *stk.Project, screens []string) string {
	if proj == nil || len(screens) == 0 {
		return ""
	}
	// Prefer a screen with tabs/segmented/glass showcase or shell/main, else first screen.
	best := screens[0]
	bestScore := -1
	for _, name := range screens {
		v := proj.Screen(name)
		if v == nil {
			continue
		}
		score := v.NodeCount()
		lname := strings.ToLower(name)
		if strings.Contains(lname, "showcase") || strings.Contains(lname, "shell") || strings.Contains(lname, "main") {
			score += 500
		}
		if score > bestScore {
			bestScore = score
			best = name
		}
	}
	return best
}

func resolveCropZoom(override int, rect image.Rectangle) int {
	if override >= 1 && override <= 8 {
		return override
	}
	if rect.Dy() <= 80 {
		return 4
	}
	return 2
}

func resolveThemes(mode BackdropMode) []bool {
	switch mode {
	case BackdropDark:
		return []bool{true}
	case BackdropLight:
		return []bool{false}
	default:
		return []bool{true, false}
	}
}

func newSnapTheme(dark bool) *material.Theme {
	th := material.NewTheme()
	th.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	if dark {
		th.Palette = material.Palette{
			Bg:         color.NRGBA{R: 0x10, G: 0x12, B: 0x16, A: 0xFF},
			Fg:         color.NRGBA{R: 0xEC, G: 0xEF, B: 0xF4, A: 0xFF},
			ContrastBg: color.NRGBA{R: 0xD9, G: 0x77, B: 0x57, A: 0xFF},
			ContrastFg: color.NRGBA{R: 0x10, G: 0x12, B: 0x16, A: 0xFF},
		}
	} else {
		th.Palette = material.Palette{
			Bg:         color.NRGBA{R: 0xF4, G: 0xF5, B: 0xF7, A: 0xFF},
			Fg:         color.NRGBA{R: 0x14, G: 0x17, B: 0x1D, A: 0xFF},
			ContrastBg: color.NRGBA{R: 0xC8, G: 0x5A, B: 0x3A, A: 0xFF},
			ContrastFg: color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF},
		}
	}
	return th
}

func defaultPlaceholderSlots(dark bool) stk.Slots {
	// Provide a clean transparent viewport slot so <slot name="viewport"/> lets
	// the procedural 3D hero backdrop shine straight through.
	return stk.Slots{
		"viewport": func(gtx layout.Context) layout.Dimensions {
			sz := image.Pt(gtx.Constraints.Max.X, min(gtx.Constraints.Max.Y, gtx.Dp(220)))
			if sz.X <= 0 {
				sz.X = gtx.Dp(320)
			}
			borderCol := color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x26}
			if !dark {
				borderCol = color.NRGBA{R: 0x0F, G: 0x17, B: 0x2A, A: 0x26}
			}
			r := image.Rectangle{Max: sz}
			paint.FillShape(gtx.Ops, borderCol, clip.Stroke{
				Path:  clip.UniformRRect(r, 8).Path(gtx.Ops),
				Width: 1,
			}.Op())
			return layout.Dimensions{Size: sz}
		},
	}
}

func sanitizeFileName(name string) string {
	r := strings.NewReplacer("/", "_", "\\", "_", " ", "_", ":", "_")
	return r.Replace(strings.TrimSpace(name))
}

func writePNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if encErr := enc.Encode(f, img); encErr != nil {
		if closeErr := f.Close(); closeErr != nil {
			return fmt.Errorf("encode png %s: %w (close: %v)", path, encErr, closeErr)
		}
		return fmt.Errorf("encode png %s: %w", path, encErr)
	}
	if closeErr := f.Close(); closeErr != nil {
		return fmt.Errorf("close %s: %w", path, closeErr)
	}
	return nil
}
