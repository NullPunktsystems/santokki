// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleSTK = `--- data
title: Flight Inspector
fuel: 100
activeTab: 0
paletteOpen: false
---

--- ui
<vstack gap="8">
  <h2 bold>{{title}}</h2>
  <tabs bind="activeTab" items="Props, Optics" />
  <slider bind="fuel" min="0" max="100" on:change="setFuel" />
  <slot name="viewport" />
  <commandpalette bind="paletteOpen" items="Open, Save" on:select="runCmd" />
  <button primary on:click="save">Save</button>
</vstack>
---
`

func TestGenerateValidSTK(t *testing.T) {
	code, err := Generate(sampleSTK, "ui", "inspector")
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	got := strings.Join(strings.Fields(string(code)), " ")
	for _, want := range []string{
		"package ui",
		"type InspectorState struct",
		"Title string",
		"Fuel int",
		"PaletteOpen bool",
		"func DefaultInspectorState() InspectorState",
		"func (s InspectorState) ToState() stk.State",
		"type InspectorActions struct",
		"Save func(stk.Event)",
		"SetFuel func(stk.Event)",
		"RunCmd func(stk.Event)",
		"type InspectorSlots struct",
		"Viewport layout.Widget",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("generated code missing %q:\n%s", want, string(code))
		}
	}
}

func TestGenerateRejectsInvalidSTK(t *testing.T) {
	if _, err := Generate("--- ui\n<nonexistent_widget />\n---", "ui", "Bad"); err == nil {
		t.Fatal("expected error for unknown tag")
	}
	if _, err := Generate("--- data\nx: 1\n---", "ui", "Empty"); err == nil {
		t.Fatal("expected error for empty UI section")
	}
}

func TestRunCheckAndWrite(t *testing.T) {
	dir := t.TempDir()
	inPath := filepath.Join(dir, "panel.stk")
	outPath := filepath.Join(dir, "panel_stk_gen.go")
	if err := os.WriteFile(inPath, []byte(sampleSTK), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := run(inPath, "", "ui", "", true, nil); err != nil {
		t.Fatalf("-check failed: %v", err)
	}
	if err := run(inPath, outPath, "ui", "Panel", false, nil); err != nil {
		t.Fatalf("generate failed: %v", err)
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read generated file: %v", err)
	}
	if !strings.Contains(string(data), "type PanelState struct") {
		t.Fatalf("unexpected generated output:\n%s", string(data))
	}
}

func TestGenerateProjectDirectory(t *testing.T) {
	dir := t.TempDir()
	screensDir := filepath.Join(dir, "screens")
	if err := os.MkdirAll(screensDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "theme.stk"), []byte("--- style\ncapsule: radius=18 pad=6 glass=clear\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "inspector.stk"), []byte("--- data\npart: Wing\n---\n--- ui\n<text>{{part}}</text>\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "shell.stk"), []byte("--- data\nmodeIdx: 0\n---\n--- ui\n<zstack><segmented bind=\"modeIdx\" items=\"Design, Studio\" on:change=\"switchMode\" /><include src=\"inspector.stk\" /></zstack>\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(screensDir, "design.stk"), []byte("--- ui\n<vstack><button primary on:click=\"buildMesh\">Build</button></vstack>\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Validate directory with trailing /... pattern.
	if err := run("", "", "ui", "", true, []string{dir + "/..."}); err != nil {
		t.Fatalf("-check dir/... failed: %v", err)
	}

	outPath := filepath.Join(dir, "ui_gen.go")
	if err := run(dir+"/...", outPath, "ui", "App", false, nil); err != nil {
		t.Fatalf("generate dir/... failed: %v", err)
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read generated project file: %v", err)
	}
	got := strings.Join(strings.Fields(string(data)), " ")
	for _, want := range []string{
		`AppScreenShell = "shell"`,
		`AppScreenScreensDesign = "screens/design"`,
		`AppActionSwitchMode = "switchMode"`,
		`AppActionBuildMesh = "buildMesh"`,
		`type AppState struct`,
		`type AppActions struct`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("generated project code missing %q:\n%s", want, string(data))
		}
	}
}
