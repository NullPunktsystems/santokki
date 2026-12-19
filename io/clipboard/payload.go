// SPDX-License-Identifier: Unlicense OR MIT

package clipboard

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"sync"
)

const (
	MIMETextPlain   = "text/plain"
	MIMETextHTML    = "text/html"
	MIMEImagePNG    = "image/png"
	MIMETextURIList = "text/uri-list"
)

// MaxPayloadBytes bounds any single MIME representation to prevent unbounded memory use.
const MaxPayloadBytes = 64 << 20 // 64 MiB

// Payload holds one or more MIME representations of a clipboard item.
type Payload struct {
	items map[string][]byte
}

// NewPayload creates an empty multi-MIME clipboard payload.
func NewPayload() Payload {
	return Payload{items: make(map[string][]byte)}
}

func normalizeMIME(mime string) string {
	mime = strings.TrimSpace(strings.ToLower(mime))
	if idx := strings.IndexByte(mime, ';'); idx >= 0 {
		mime = strings.TrimSpace(mime[:idx])
	}
	return mime
}

// Set stores a defensive copy of data under the normalized MIME type.
func (p *Payload) Set(mime string, data []byte) error {
	nm := normalizeMIME(mime)
	if nm == "" || !strings.Contains(nm, "/") {
		return fmt.Errorf("invalid MIME type %q", mime)
	}
	if len(data) > MaxPayloadBytes {
		return fmt.Errorf("clipboard payload for %q exceeds %d bytes", nm, MaxPayloadBytes)
	}
	if p.items == nil {
		p.items = make(map[string][]byte)
	}
	cp := make([]byte, len(data))
	copy(cp, data)
	p.items[nm] = cp
	return nil
}

// SetText stores UTF-8 plain text under text/plain.
func (p *Payload) SetText(s string) {
	_ = p.Set(MIMETextPlain, []byte(s))
}

// SetHTML stores HTML markup under text/html.
func (p *Payload) SetHTML(s string) {
	_ = p.Set(MIMETextHTML, []byte(s))
}

// SetPNG validates the PNG signature and stores PNG bytes under image/png.
func (p *Payload) SetPNG(data []byte) error {
	pngSig := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	if len(data) < len(pngSig) || !bytes.Equal(data[:len(pngSig)], pngSig) {
		return fmt.Errorf("invalid PNG signature")
	}
	return p.Set(MIMEImagePNG, data)
}

// SetURIs encodes file/resource URIs as RFC 2483 text/uri-list.
func (p *Payload) SetURIs(uris []string) {
	var b strings.Builder
	for _, u := range uris {
		u = strings.TrimSpace(u)
		if u == "" || strings.ContainsAny(u, "\r\n\x00") {
			continue
		}
		b.WriteString(u)
		b.WriteString("\r\n")
	}
	_ = p.Set(MIMETextURIList, []byte(b.String()))
}

// Get returns a defensive copy of the bytes for mime, if present.
func (p Payload) Get(mime string) ([]byte, bool) {
	raw, ok := p.items[normalizeMIME(mime)]
	if !ok {
		return nil, false
	}
	cp := make([]byte, len(raw))
	copy(cp, raw)
	return cp, true
}

// Text returns the text/plain representation, if present.
func (p Payload) Text() (string, bool) {
	raw, ok := p.items[MIMETextPlain]
	if !ok {
		return "", false
	}
	return string(raw), true
}

// HTML returns the text/html representation, if present.
func (p Payload) HTML() (string, bool) {
	raw, ok := p.items[MIMETextHTML]
	if !ok {
		return "", false
	}
	return string(raw), true
}

// PNG returns a copy of the image/png representation, if present.
func (p Payload) PNG() ([]byte, bool) {
	return p.Get(MIMEImagePNG)
}

// URIs decodes the text/uri-list entries, ignoring empty lines and '#' comments.
func (p Payload) URIs() ([]string, bool) {
	raw, ok := p.items[MIMETextURIList]
	if !ok {
		return nil, false
	}
	var out []string
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out, true
}

// MIMEs returns a sorted list of available MIME types in p.
func (p Payload) MIMEs() []string {
	out := make([]string, 0, len(p.items))
	for k := range p.items {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// Negotiate returns the first matching representation from preferred MIME order.
func (p Payload) Negotiate(preferred ...string) (mime string, data []byte, ok bool) {
	for _, want := range preferred {
		nm := normalizeMIME(want)
		if raw, found := p.items[nm]; found {
			cp := make([]byte, len(raw))
			copy(cp, raw)
			return nm, cp, true
		}
	}
	return "", nil, false
}

// Clone returns a deep copy of p.
func (p Payload) Clone() Payload {
	out := Payload{items: make(map[string][]byte, len(p.items))}
	for k, v := range p.items {
		cp := make([]byte, len(v))
		copy(cp, v)
		out.items[k] = cp
	}
	return out
}

// Store is a thread-safe multi-MIME clipboard store.
type Store struct {
	mu      sync.RWMutex
	current Payload
}

// Write replaces the current clipboard payload with a deep copy of p.
func (s *Store) Write(p Payload) {
	cp := p.Clone()
	s.mu.Lock()
	s.current = cp
	s.mu.Unlock()
}

// Read returns a deep copy of the current clipboard payload.
func (s *Store) Read() Payload {
	s.mu.RLock()
	cp := s.current.Clone()
	s.mu.RUnlock()
	return cp
}

// Clear empties the clipboard store.
func (s *Store) Clear() {
	s.mu.Lock()
	s.current = Payload{}
	s.mu.Unlock()
}
