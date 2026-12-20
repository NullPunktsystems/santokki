// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/stk"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget/material"
)

// animPlan holds the discovered state keys to drive during 60 FPS spring
// transition video capture.
type animPlan struct {
	tabKeys  []string // integer tab/segmented/mode keys to cycle 0..3
	boolKeys []string // boolean modal/accordion/toast/toggle keys to toggle
}

func buildAnimPlan(schema stk.ProjectSchema) animPlan {
	var plan animPlan
	tabSeen := make(map[string]bool)
	boolSeen := make(map[string]bool)

	for k, v := range schema.Defaults {
		lk := strings.ToLower(k)
		switch v.(type) {
		case int, int64, int32:
			if strings.Contains(lk, "tab") || strings.Contains(lk, "seg") ||
				strings.Contains(lk, "mode") || strings.Contains(lk, "view") ||
				strings.Contains(lk, "panel") || strings.Contains(lk, "index") {
				tabSeen[k] = true
			}
		case bool:
			boolSeen[k] = true
		}
	}
	for _, b := range schema.Bindings {
		lb := strings.ToLower(b)
		if strings.Contains(lb, "tab") || strings.Contains(lb, "seg") || strings.Contains(lb, "mode") {
			if !tabSeen[b] {
				if _, ok := schema.Defaults[b].(bool); !ok {
					tabSeen[b] = true
				}
			}
		}
		if strings.Contains(lb, "modal") || strings.Contains(lb, "open") ||
			strings.Contains(lb, "accordion") || strings.Contains(lb, "show") ||
			strings.Contains(lb, "expand") {
			boolSeen[b] = true
		}
	}

	for k := range tabSeen {
		plan.tabKeys = append(plan.tabKeys, k)
	}
	for k := range boolSeen {
		plan.boolKeys = append(plan.boolKeys, k)
	}
	sort.Strings(plan.tabKeys)
	sort.Strings(plan.boolKeys)
	return plan
}

// RenderTransitionVideo renders frames at fps (default 60 FPS) while stepping
// real anim.Spring transitions (cycling <segmented>/<tabs>, toggling booleans
// for <accordion>/<modal>/overlays, and orbiting the bright backdrop highlight)
// and pipes raw RGBA frames directly into ffmpeg to produce an H.264 MP4.
func RenderTransitionVideo(
	ctx context.Context,
	rend Renderer,
	proj *stk.Project,
	screenName string,
	th *material.Theme,
	dark bool,
	outPath string,
	fps int,
	totalFrames int,
) error {
	if proj == nil {
		return fmt.Errorf("stk-snap: nil project")
	}
	if fps <= 0 {
		fps = 60
	}
	if totalFrames <= 0 {
		totalFrames = 150
	}
	ffmpegBin, err := exec.LookPath("ffmpeg")
	if err != nil {
		return fmt.Errorf("stk-snap: ffmpeg not found on PATH: %w", err)
	}

	sz := rend.Size()
	cmd := exec.CommandContext(
		ctx,
		ffmpegBin,
		"-y",
		"-loglevel", "error",
		"-f", "rawvideo",
		"-pixel_format", "rgba",
		"-video_size", fmt.Sprintf("%dx%d", sz.X, sz.Y),
		"-framerate", fmt.Sprintf("%d", fps),
		"-i", "pipe:0",
		"-c:v", "libx264",
		"-pix_fmt", "yuv420p",
		"-crf", "18",
		"-preset", "fast",
		"-movflags", "+faststart",
		outPath,
	)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("stk-snap: ffmpeg stdin pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("stk-snap: start ffmpeg: %w", err)
	}

	schema := proj.Schema()
	plan := buildAnimPlan(schema)

	// Save original state and restore after capture so subsequent renders stay clean.
	origState := make(stk.State, len(proj.State()))
	for k, v := range proj.State() {
		origState[k] = v
	}
	defer func() {
		st := proj.State()
		for k := range st {
			delete(st, k)
		}
		for k, v := range origState {
			st[k] = v
		}
	}()

	backdrop := image.NewRGBA(image.Rectangle{Max: sz})
	frameImg := image.NewRGBA(image.Rectangle{Max: sz})
	var ops op.Ops
	var router input.Router
	slots := defaultPlaceholderSlots(dark)

	fpsDur := time.Duration(fps)
	if fpsDur == 0 {
		return fmt.Errorf("stk-snap: invalid fps %d", fps)
	}
	frameDur := time.Second / fpsDur
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	stepInterval := max(totalFrames/4, 15)
	if stepInterval == 0 {
		return fmt.Errorf("stk-snap: invalid step interval")
	}
	totalFramesF := float64(totalFrames)
	if totalFramesF == 0 {
		return fmt.Errorf("stk-snap: invalid totalFrames %d", totalFrames)
	}
	invTotalFrames := 1.0 / totalFramesF
	var writeErr error

	for f := range totalFrames {
		phase := float64(f) * invTotalFrames
		RenderBackdrop(backdrop, dark, phase)
		proj.SetBackdrop(backdrop)

		// Step state keyframes to trigger real anim.Spring transitions.
		st := proj.State()
		tabStep := 0
		if stepInterval != 0 {
			tabStep = (f / stepInterval) % 4
		}
		for _, k := range plan.tabKeys {
			st[k] = tabStep
		}
		// Toggle boolean flags (accordion, modal, toast, advanced) cleanly across the clip.
		toggleOn := (f >= totalFrames/3 && f < (2*totalFrames)/3)
		for i, k := range plan.boolKeys {
			if i%2 == 0 {
				st[k] = toggleOn
			} else {
				st[k] = !toggleOn
			}
		}

		ops.Reset()
		// Paint full-screen backdrop first so real GPU FBO has vivid content behind glass.
		paint.NewImageOp(backdrop).Add(&ops)
		paint.PaintOp{}.Add(&ops)

		gtx := layout.Context{
			Ops:         &ops,
			Now:         now,
			Source:      router.Source(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(sz),
		}
		proj.Layout(gtx, screenName, th, nil, slots)
		router.Frame(&ops)

		if err := rend.Render(&ops, frameImg); err != nil {
			writeErr = fmt.Errorf("frame %d render: %w", f, err)
			break
		}
		if _, err := stdin.Write(frameImg.Pix); err != nil {
			writeErr = fmt.Errorf("frame %d pipe to ffmpeg: %w", f, err)
			break
		}
		now = now.Add(frameDur)
	}

	closeErr := stdin.Close()
	waitErr := cmd.Wait()
	if writeErr != nil {
		return writeErr
	}
	if waitErr != nil {
		return fmt.Errorf("stk-snap: ffmpeg failed: %w (%s)", waitErr, strings.TrimSpace(stderr.String()))
	}
	if closeErr != nil {
		return fmt.Errorf("stk-snap: close ffmpeg stdin: %w", closeErr)
	}
	return nil
}
