// SPDX-License-Identifier: Unlicense OR MIT

package dnd

import (
	"testing"

	"github.com/NullPunktsystems/santokki/f32"
)

func TestNormalizeURIListAndValidation(t *testing.T) {
	t.Parallel()

	raw := "# comment line\r\nfile:///home/user/My%20Wing.step\r\nfile://localhost/tmp/pcb.kicad_pcb\r\n"
	ev, err := NormalizeURIList(raw, f32.Pt(120, 80), DropCopy, DropPolicy{
		AllowedMIMEs: []string{"model/step", "application/x-kicad-pcb"},
	})
	if err != nil {
		t.Fatalf("NormalizeURIList: %v", err)
	}
	if len(ev.Files) != 2 {
		t.Fatalf("files = %d, want 2", len(ev.Files))
	}
	if ev.Files[0].Path != "/home/user/My Wing.step" || ev.Files[0].MIME != "model/step" {
		t.Fatalf("file[0] = %+v", ev.Files[0])
	}
	if ev.Files[1].Path != "/tmp/pcb.kicad_pcb" || ev.Files[1].MIME != "application/x-kicad-pcb" {
		t.Fatalf("file[1] = %+v", ev.Files[1])
	}

	// Reject traversal, null byte, non-file scheme, remote host, and disallowed MIME.
	badCases := []string{
		"file:///home/user/../../etc/passwd",
		"file:///tmp/bad\x00.step",
		"https://example.com/evil.step",
		"file://evil-host/share/file.step",
		"relative/path.step",
	}
	for _, tc := range badCases {
		if _, err := NormalizeURIList(tc, f32.Point{}, DropCopy, DropPolicy{}); err == nil {
			t.Errorf("expected error for %q, got nil", tc)
		}
	}
	if _, err := NormalizeURIList("file:///tmp/a.png", f32.Point{}, DropCopy, DropPolicy{
		AllowedMIMEs: []string{"model/step"},
	}); err == nil {
		t.Errorf("expected disallowed MIME error")
	}
}
