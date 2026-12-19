// SPDX-License-Identifier: Unlicense OR MIT

// Package dnd implements drag-and-drop FileDropEvent normalization, RFC 2483
// text/uri-list parsing, path traversal hygiene, and MIME type validation.
package dnd

import (
	"fmt"
	"net/url"
	"path"
	"path/filepath"
	"strings"

	"github.com/NullPunktsystems/santokki/f32"
)

// DropAction describes the OS drag-and-drop operation semantics.
type DropAction uint8

const (
	DropCopy DropAction = iota
	DropMove
	DropLink
)

// FileEntry is a validated, normalized dropped file record.
type FileEntry struct {
	URI  string
	Path string
	Ext  string
	MIME string
}

// FileDropEvent carries normalized file drop coordinates, action, and files.
type FileDropEvent struct {
	Position f32.Point
	Action   DropAction
	Files    []FileEntry
}

// DropPolicy configures security and MIME validation for dropped files.
type DropPolicy struct {
	// MaxFiles caps the number of accepted files (defaults to 256 when <= 0).
	MaxFiles int
	// AllowedMIMEs restricts accepted MIME types when non-empty.
	AllowedMIMEs []string
	// AllowRelative permits non-absolute paths (false by default for security).
	AllowRelative bool
}

var extMIME = map[string]string{
	".txt":       "text/plain",
	".md":        "text/markdown",
	".json":      "application/json",
	".csv":       "text/csv",
	".xml":       "application/xml",
	".html":      "text/html",
	".htm":       "text/html",
	".png":       "image/png",
	".jpg":       "image/jpeg",
	".jpeg":      "image/jpeg",
	".webp":      "image/webp",
	".svg":       "image/svg+xml",
	".pdf":       "application/pdf",
	".step":      "model/step",
	".stp":       "model/step",
	".iges":      "model/iges",
	".igs":       "model/iges",
	".stl":       "model/stl",
	".obj":       "model/obj",
	".dxf":       "image/vnd.dxf",
	".gbr":       "application/vnd.gerber",
	".kicad_pcb": "application/x-kicad-pcb",
	".np-board":  "application/x-nullpunkt-board",
	".aperture":  "application/x-nullpunkt-aperture",
}

// DetectMIME infers a canonical MIME type from a file path's extension.
func DetectMIME(p string) string {
	ext := strings.ToLower(path.Ext(filepath.ToSlash(p)))
	if m, ok := extMIME[ext]; ok {
		return m
	}
	return "application/octet-stream"
}

// NormalizeURIList parses an RFC 2483 text/uri-list payload (such as X11/Wayland
// Xdnd/wl_data_offer drops) into a validated FileDropEvent.
// Rejects null bytes, non-file:// schemes, parent-traversal segments (".."),
// relative paths (unless policy.AllowRelative), and disallowed MIME types.
func NormalizeURIList(raw string, pos f32.Point, action DropAction, policy DropPolicy) (FileDropEvent, error) {
	maxFiles := policy.MaxFiles
	if maxFiles <= 0 {
		maxFiles = 256
	}
	var allowed map[string]struct{}
	if len(policy.AllowedMIMEs) > 0 {
		allowed = make(map[string]struct{}, len(policy.AllowedMIMEs))
		for _, m := range policy.AllowedMIMEs {
			allowed[strings.ToLower(strings.TrimSpace(m))] = struct{}{}
		}
	}

	ev := FileDropEvent{
		Position: pos,
		Action:   action,
	}

	lines := strings.Split(raw, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if len(ev.Files) >= maxFiles {
			return FileDropEvent{}, fmt.Errorf("file drop exceeds maximum of %d files", maxFiles)
		}
		entry, err := parseAndValidateFileURI(line, policy.AllowRelative, allowed)
		if err != nil {
			return FileDropEvent{}, err
		}
		ev.Files = append(ev.Files, entry)
	}
	return ev, nil
}

func parseAndValidateFileURI(rawURI string, allowRelative bool, allowed map[string]struct{}) (FileEntry, error) {
	if strings.ContainsRune(rawURI, 0) {
		return FileEntry{}, fmt.Errorf("invalid file URI: contains null byte")
	}
	var decodedPath string
	if strings.Contains(rawURI, "://") {
		u, err := url.Parse(rawURI)
		if err != nil {
			return FileEntry{}, fmt.Errorf("malformed file URI %q: %w", rawURI, err)
		}
		if !strings.EqualFold(u.Scheme, "file") {
			return FileEntry{}, fmt.Errorf("unsupported drop URI scheme %q", u.Scheme)
		}
		if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
			return FileEntry{}, fmt.Errorf("remote file URI host %q rejected", u.Host)
		}
		p, err := url.PathUnescape(u.EscapedPath())
		if err != nil {
			return FileEntry{}, fmt.Errorf("unescape file URI %q: %w", rawURI, err)
		}
		decodedPath = p
	} else {
		decodedPath = rawURI
	}

	if strings.ContainsRune(decodedPath, 0) {
		return FileEntry{}, fmt.Errorf("invalid file path: contains null byte")
	}
	slash := filepath.ToSlash(decodedPath)
	for _, seg := range strings.Split(slash, "/") {
		if seg == ".." {
			return FileEntry{}, fmt.Errorf("path traversal segment '..' rejected in %q", decodedPath)
		}
	}
	cleaned := path.Clean(slash)
	if !allowRelative && !strings.HasPrefix(cleaned, "/") {
		return FileEntry{}, fmt.Errorf("relative drop path %q rejected", decodedPath)
	}

	mime := DetectMIME(cleaned)
	if allowed != nil {
		if _, ok := allowed[mime]; !ok {
			return FileEntry{}, fmt.Errorf("disallowed drop MIME type %q for %q", mime, cleaned)
		}
	}

	return FileEntry{
		URI:  rawURI,
		Path: filepath.FromSlash(cleaned),
		Ext:  strings.ToLower(path.Ext(cleaned)),
		MIME: mime,
	}, nil
}
