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
