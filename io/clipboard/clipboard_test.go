// SPDX-License-Identifier: Unlicense OR MIT

package clipboard

import (
	"bytes"
	"sync"
	"testing"
)

func TestPayloadMultiMIMEAndNegotiation(t *testing.T) {
	t.Parallel()

	p := NewPayload()
	p.SetText("Wing Span 2.4m")
	p.SetHTML("<b>Wing Span 2.4m</b>")
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x01}
	if err := p.SetPNG(pngBytes); err != nil {
		t.Fatalf("SetPNG: %v", err)
	}
	if err := p.SetPNG([]byte("not-a-png")); err == nil {
		t.Fatalf("expected invalid PNG error")
	}
	p.SetURIs([]string{"file:///tmp/model.step", "file:///tmp/board.kicad_pcb"})

	if txt, ok := p.Text(); !ok || txt != "Wing Span 2.4m" {
		t.Fatalf("Text() = (%q, %v)", txt, ok)
	}
	if html, ok := p.HTML(); !ok || html != "<b>Wing Span 2.4m</b>" {
		t.Fatalf("HTML() = (%q, %v)", html, ok)
	}
	if gotPNG, ok := p.PNG(); !ok || !bytes.Equal(gotPNG, pngBytes) {
		t.Fatalf("PNG() mismatch")
	}
	if uris, ok := p.URIs(); !ok || len(uris) != 2 || uris[0] != "file:///tmp/model.step" {
		t.Fatalf("URIs() = (%v, %v)", uris, ok)
	}

	mime, data, ok := p.Negotiate("application/pdf", "text/html", "text/plain")
	if !ok || mime != MIMETextHTML || string(data) != "<b>Wing Span 2.4m</b>" {
		t.Fatalf("Negotiate = (%q, %q, %v)", mime, string(data), ok)
	}
}

func TestStoreConcurrentRaceAndCloning(t *testing.T) {
	t.Parallel()

	var store Store
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for range 100 {
				p := NewPayload()
				p.SetText("hello")
				store.Write(p)
				got := store.Read()
				if b, ok := got.Get(MIMETextPlain); ok && len(b) > 0 {
					b[0] = 'X' // mutate caller's slice; must not race with store
				}
			}
		}(g)
	}
	wg.Wait()
	store.Clear()
	if _, ok := store.Read().Text(); ok {
		t.Fatalf("expected empty store after Clear")
	}
}
